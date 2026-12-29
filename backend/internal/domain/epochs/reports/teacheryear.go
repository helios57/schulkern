package reports

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The students of a teacher in a school year (slice 2G.6; REQ-CUST-ACAD-026; UJ-16.S27, E14; boards Modules and CoachReports): one row per
// student with an enrolment in one of her offerings, with the modules of each epoch and their status and comment, or the feedback on a level
// that has feedback; every teacher and the school admin read each teacher's.

// yearRow is an enrolment of the list.
type yearRow struct {
	student, external, offering, epoch string
	code, title                        string
	status, comment                    string
	withdrawn                          bool
	general, personal                  string
}

// yearList is the whole list of a teacher before it is cut into answers.
type yearList struct {
	head     *epochsv1.TeacherYear // without students and texts
	students []*epochsv1.YearStudent
	external map[string]string // the ID in the other system, by student
	general  map[string]string // the general part of the feedback, by offering
	// label names what the list covers: "2026/27", "2026/27, E2" for its second epoch.
	label string
}

type teacherYearRequest interface {
	GetTeacherUserId() string
	GetYearId() string
	GetEpochId() string
	GetOffset() int32
}

// teacherChoices are the staff who teach an offering of the year, by name; the caller is among them when she teaches.
func teacherChoices(ctx context.Context, db catalog.DB, year string) ([]*epochsv1.YearTeacher, error) {
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name FROM users u
		WHERE EXISTS (SELECT 1 FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		              WHERE t.user_id = u.user_id AND e.academic_year_id = $1::uuid AND o.status <> 'DRAFT')
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, year)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.YearTeacher, error) {
		var t epochsv1.YearTeacher
		return &t, r.Scan(&t.UserId, &t.Name)
	})
}

func (s *Service) teacherYear(ctx context.Context, p session.Principal, req teacherYearRequest) (*yearList, error) {
	teacher, epoch := req.GetTeacherUserId(), req.GetEpochId()
	if teacher != "" && !isUUID(teacher) {
		return nil, status.Error(codes.InvalidArgument, "teacher_user_id")
	}
	if epoch != "" && !isUUID(epoch) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	if req.GetOffset() < 0 {
		return nil, status.Error(codes.InvalidArgument, "offset")
	}
	now := s.clock.Now()
	year, epochs, err := yearByRequest(ctx, s.db, now, req.GetYearId())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.TeacherYear{YearId: year.ID, YearFirst: catalog.DateProto(year.First), YearLast: catalog.DateProto(year.Last)}
	all := &yearList{head: out, external: map[string]string{}, general: map[string]string{},
		label: printouts.YearName(out.YearFirst, out.YearLast, "/")}
	for _, e := range epochs {
		out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
	}
	if epoch != "" {
		at := slices.IndexFunc(epochs, func(e catalog.Epoch) bool { return e.ID == epoch })
		if at < 0 {
			return nil, status.Error(codes.NotFound, "epoch")
		}
		all.label = all.label + ", E" + strconv.Itoa(epochs[at].Number)
		epochs = epochs[at : at+1]
	}
	if out.Teachers, err = teacherChoices(ctx, s.db, year.ID); err != nil {
		return nil, err
	}
	at := slices.IndexFunc(out.Teachers, func(t *epochsv1.YearTeacher) bool { return t.UserId == cmp.Or(teacher, p.UserID) })
	if at < 0 && teacher == "" && p.Roles.Has(authz.RoleSchoolAdmin) && len(out.Teachers) > 0 {
		at = 0
	}
	if at < 0 {
		if teacher == "" {
			return all, nil // she teaches nothing this year
		}
		return nil, status.Error(codes.NotFound, "teacher")
	}
	out.Teacher = out.Teachers[at]
	rows, err := s.db.Query(ctx, `
		SELECT pl.student_id::text, coalesce(st.external_id, ''), o.offering_id::text, pl.epoch_id::text, m.code, m.title || coalesce(' · ' || o.group_label, ''),
		       coalesce(mc.status, ''),
		       coalesce(mc.comment, ''), en.status = 'CANCELLED', coalesce(fb.general_text, ''), coalesce(fe.text, '')
		FROM module_offering_teachers t
		JOIN module_offerings o ON o.offering_id = t.offering_id
		JOIN modules m ON m.module_id = o.module_id AND `+modules.LivedKind+` <> 'STUDY_TIME'
		JOIN enrolments en ON en.offering_id = o.offering_id
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN epochs e ON e.epoch_id = pl.epoch_id
		JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id AND en.status = 'CONFIRMED'
		LEFT JOIN offering_feedback fb ON fb.offering_id = o.offering_id
		LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		WHERE t.user_id = $1::uuid AND e.academic_year_id = $2::uuid AND ($3 = '' OR e.epoch_id::text = $3) AND NOT en.trial
		  AND (en.status = 'CONFIRMED' OR (en.status = 'CANCELLED' AND en.cancel_reason = 'WITHDRAWN'))
		ORDER BY e.number, m.title COLLATE "und-x-icu", o.group_label, en.created_at`, out.Teacher.UserId, year.ID, epoch)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x yearRow, err error) {
		return x, r.Scan(&x.student, &x.external, &x.offering, &x.epoch, &x.code, &x.title, &x.status, &x.comment, &x.withdrawn, &x.general, &x.personal)
	})
	if err != nil {
		return nil, err
	}
	var students []string
	of := map[string][]yearRow{}
	for _, x := range list {
		if of[x.student] == nil {
			students = append(students, x.student)
		}
		of[x.student] = append(of[x.student], x)
		all.external[x.student] = x.external
	}
	heads, err := headsOf(ctx, s.db, now, year.First, year.Last, students)
	if err != nil {
		return nil, err
	}
	modes := map[string]evaluation.Modes{}
	for _, e := range epochs {
		if modes[e.ID], err = evaluation.ModesIn(ctx, s.db, now, e, students...); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(students, func(a, b string) int {
		return cmp.Or(cmp.Compare(heads[a].class, heads[b].class), cmp.Compare(strings.ToLower(heads[a].name), strings.ToLower(heads[b].name)))
	})
	for _, id := range students {
		h := heads[id]
		row := &epochsv1.YearStudent{StudentId: id, Name: h.name, ClassName: h.class, CoachName: h.coach}
		for _, x := range of[id] {
			m := &epochsv1.YearModule{EpochId: x.epoch, OfferingId: x.offering, Code: x.code, Title: x.title, Withdrawn: x.withdrawn, Feedback: modes[x.epoch].Feedback(id)}
			switch {
			case x.withdrawn:
			case m.Feedback:
				m.Comment = x.personal
				if x.general != "" {
					all.general[x.offering] = x.general
				}
			default:
				m.Status, m.Comment = completions.StatusOf(x.status), x.comment
			}
			row.Modules = append(row.Modules, m)
		}
		all.students = append(all.students, row)
	}
	out.Total = int32(len(all.students))
	return all, nil
}

// page are the students from the offset on that fit into one answer, at least one, with the general texts of their offerings.
func (l *yearList) page(offset int) *epochsv1.TeacherYear {
	out := l.head
	size := proto.Size(out)
	for i := min(offset, len(l.students)); i < len(l.students); i++ {
		st := l.students[i]
		var texts []*epochsv1.OfferingText
		more := proto.Size(st) + 8
		for _, m := range st.Modules {
			text := l.general[m.OfferingId]
			known := func(t *epochsv1.OfferingText) bool { return t.OfferingId == m.OfferingId }
			if !m.Feedback || text == "" || slices.ContainsFunc(out.GeneralTexts, known) || slices.ContainsFunc(texts, known) {
				continue
			}
			texts = append(texts, &epochsv1.OfferingText{OfferingId: m.OfferingId, Text: text})
			more += proto.Size(texts[len(texts)-1]) + 8
		}
		if len(out.Students) > 0 && size+more > maxPDF {
			out.Next = int32(i)
			break
		}
		size += more
		out.Students, out.GeneralTexts = append(out.Students, st), append(out.GeneralTexts, texts...)
	}
	return out
}

// ListTeacherYear lists the students of a teacher in a school year. See the contract in reports.proto.
func (s *Service) ListTeacherYear(ctx context.Context, req *epochsv1.ListTeacherYearRequest) (*epochsv1.ListTeacherYearResponse, error) {
	p, err := caller(ctx, authz.ActionSchoolStatistics)
	if err != nil {
		return nil, err
	}
	list, err := s.teacherYear(ctx, p, req)
	if err != nil {
		return nil, s.done("reading the students of a teacher", err)
	}
	return &epochsv1.ListTeacherYearResponse{Year: list.page(int(req.GetOffset()))}, nil
}

// csvColumns is the head of the CSV; general_feedback is filled in once per offering, in its first row.
var csvColumns = []string{"external_id", "name", "class", "coach", "epoch", "module_code", "status", "comment", "feedback", "general_feedback"}

// rows are the lines of the CSV by student.
func (l *yearList) rows() [][][]string {
	numbers := map[string]string{}
	for _, e := range l.head.Epochs {
		numbers[e.Id] = strconv.Itoa(int(e.Number))
	}
	told := map[string]bool{}
	out := make([][][]string, len(l.students))
	for i, st := range l.students {
		for _, m := range st.Modules {
			comment, personal, general := m.Comment, "", ""
			state := strings.TrimPrefix(m.Status.String(), "COMPLETION_STATUS_")
			switch {
			case m.Withdrawn:
				state = "WITHDRAWN"
			case m.Feedback:
				state, comment, personal = "FEEDBACK", "", m.Comment
				if !told[m.OfferingId] {
					general, told[m.OfferingId] = l.general[m.OfferingId], true
				}
			case state == "UNSPECIFIED":
				state = "OPEN"
			}
			out[i] = append(out[i], []string{l.external[st.StudentId], st.Name, st.ClassName, st.CoachName, numbers[m.EpochId], m.Code, state, comment, personal, general})
		}
	}
	return out
}

// ExportTeacherYear is the list as a CSV, or the part of it that fits. See the contract in reports.proto.
func (s *Service) ExportTeacherYear(ctx context.Context, req *epochsv1.ExportTeacherYearRequest) (*epochsv1.ExportTeacherYearResponse, error) {
	p, err := caller(ctx, authz.ActionSchoolStatistics)
	if err != nil {
		return nil, err
	}
	list, err := s.teacherYear(ctx, p, req)
	if err != nil {
		return nil, s.done("reading the students of a teacher", err)
	}
	rows, offset := list.rows(), int(req.GetOffset())
	total := 0
	for _, r := range rows {
		total += len(r)
	}
	out := &epochsv1.ExportTeacherYearResponse{File: &epochsv1.ExportFile{ContentType: "text/csv; charset=utf-8",
		FileName: "schuelerinnen-und-schueler-" + printouts.YearName(list.head.YearFirst, list.head.YearLast, "-") + ".csv"}}
	if e := slices.IndexFunc(list.head.Epochs, func(e *epochsv1.Epoch) bool { return e.Id == req.GetEpochId() }); e >= 0 {
		out.File.FileName = "schuelerinnen-und-schueler-epoche-" + strconv.Itoa(int(list.head.Epochs[e].Number)) + ".csv"
	}
	// The head of the columns with the byte order mark opens every piece WriteCSV writes; only the first part keeps it.
	head, err := adapters.WriteCSV(csvColumns, nil)
	if err != nil {
		return nil, s.done("writing the file", err)
	}
	if offset == 0 {
		out.File.Data = head
	}
	for i := min(offset, len(rows)); i < len(rows); i++ {
		piece, err := adapters.WriteCSV(csvColumns, rows[i])
		if err != nil {
			return nil, s.done("writing the file", err)
		}
		piece = piece[len(head):]
		if out.File.Rows > 0 && len(out.File.Data)+len(piece) > maxPDF {
			out.Next = int32(i)
			break
		}
		out.File.Data, out.File.Rows = append(out.File.Data, piece...), out.File.Rows+int32(len(rows[i]))
	}
	if list.head.Teacher != nil {
		// One download is one entry of the audit trail, however many parts it has. A later part writes it when the first one was not asked
		// for just before: nobody reads the list without a trace.
		what, known := "teacher-year="+list.label, false
		if offset > 0 {
			if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_audit_log WHERE action = $1 AND subject_id = $2::uuid AND after_value = $3
				AND actor_user_id = $4::uuid AND at > $5)`, string(audit.ReportExported), list.head.Teacher.UserId, what, p.UserID,
				s.clock.Now().Add(-time.Hour)).Scan(&known); err != nil {
				return nil, s.done("reading the audit trail", err)
			}
		}
		if known {
			return out, nil
		}
		if err := audit.Append(ctx, s.db, s.clock.Now(), audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ReportExported,
			SubjectKind: audit.KindStaff, SubjectID: list.head.Teacher.UserId, Field: "report", After: what}); err != nil {
			return nil, s.done("writing the audit row", err)
		}
	}
	return out, nil
}
