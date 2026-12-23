package yearreport

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// What the family reads of a finished report, and when it is told (YEAR-REPORT §6, §7; slice 6B.3; UJ-02.S94, E87, E88).

func itoa(n int) string { return strconv.Itoa(n) }

// The notices about a finished report: subject the child, related the school year, Params.Subject its name. No text, no writer.
const (
	KindReady     = "learning.year_report_ready"
	KindCorrected = "learning.year_report_corrected"
)

// JobVisible tells the families on the first day they read their reports.
const JobVisible = "learning.year_report_visible"

// visibleHour is when they are told on that day.
const visibleHour = 7

// freshDays is for how long a report is marked *Neu*.
const freshDays = 14

// familiesOf are the people who are told about the finished report of each student and read it: the guardians with custody or academic view and
// the student with an own login, as far as their account is active. Somebody who is entered for information only reads it without being told.
func familiesOf(ctx context.Context, db Querier, today time.Time, students ...string) (map[string][]person, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, u.user_id::text, u.first_name || ' ' || u.last_name FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND u.status = 'ACTIVE'
		UNION SELECT s.student_id::text, u.user_id::text, u.first_name || ' ' || u.last_name FROM students s JOIN users u USING (user_id)
		WHERE s.student_id = ANY($1::uuid[]) AND u.status = 'ACTIVE' ORDER BY 1, 3, 2`, students, iso(today))
	if err != nil {
		return nil, err
	}
	out := map[string][]person{}
	var student string
	p := person{active: true}
	_, err = pgx.ForEachRow(rows, []any{&student, &p.id, &p.name}, func() error { out[student] = append(out[student], p); return nil })
	return out, err
}

// enqueueVisible queues the job of a day; one job tells every family whose day it is.
func enqueueVisible(ctx context.Context, db jobs.DB, now, on time.Time) error {
	at := time.Date(on.Year(), on.Month(), on.Day(), visibleHour, 0, 0, 0, now.Location())
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: feature, Kind: JobVisible, RunAt: at, IdempotencyKey: JobVisible + ":" + iso(on)})
}

// feature is the name of the feature in the jobs table (learning.Name, which imports this package).
const feature = "learning"

// tellVisible tells the families of the reports whose day has come and that nobody told yet; reportID limits it to one. A report under
// correction is skipped: until the correction is finished it counts as not finished.
func tellVisible(ctx context.Context, tx pgx.Tx, now time.Time, actor, reportID string) error {
	today := dayOf(now)
	rows, err := tx.Query(ctx, `
		SELECT r.report_id::text, v.version, r.student_id::text, r.academic_year_id::text, y.name, r.row_version,
		       EXISTS (SELECT 1 FROM year_report_versions o WHERE o.report_id = r.report_id AND o.told_at IS NOT NULL)
		FROM year_report_versions v JOIN year_reports r USING (report_id) JOIN academic_years y USING (academic_year_id)
		WHERE v.told_at IS NULL AND v.visible_from <= $1::date AND r.state = 'FINISHED' AND ($2 = '' OR r.report_id = NULLIF($2, '')::uuid)
		  AND v.version = (SELECT max(o.version) FROM year_report_versions o WHERE o.report_id = r.report_id)
		ORDER BY r.report_id FOR UPDATE OF v`, iso(today), reportID)
	if err != nil {
		return err
	}
	type due struct {
		Report                  string
		Version                 int
		Student, Year, YearName string
		RowVersion              int64
		Corrected               bool
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	if err != nil || len(all) == 0 {
		return err
	}
	students := make([]string, len(all))
	for i, d := range all {
		students[i] = d.Student
	}
	families, err := familiesOf(ctx, tx, today, students...)
	if err != nil {
		return err
	}
	batch := notify.NewBatch(actor, now)
	for _, d := range all {
		kind := KindReady
		if d.Corrected {
			kind = KindCorrected
		}
		family := families[d.Student]
		ids := make([]string, len(family))
		scopes := make([]string, len(family))
		for i, f := range family {
			ids[i], scopes[i] = f.id, events.UserScope(f.id)
		}
		if len(ids) > 0 {
			if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: d.Student, RelatedID: d.Year,
				Params: notify.Params{Subject: d.YearName}}, ids...); err != nil {
				return err
			}
			payload, err := proto.Marshal(&learningv1.YearReportChanged{StudentId: d.Student, AcademicYearId: d.Year})
			if err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventReport, EntityID: d.Student, RowVersion: d.RowVersion, Payload: payload}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE year_report_versions SET told_at = $3 WHERE report_id = $1::uuid AND version = $2`, d.Report, d.Version, now); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// waiting counts the finished reports of a template that no family was told about, and the children among them with somebody who will be.
func waiting(ctx context.Context, db Querier, today time.Time, templateID string) (reports, families int, err error) {
	rows, err := db.Query(ctx, `
		SELECT r.student_id::text FROM year_reports r JOIN year_report_versions v USING (report_id) WHERE r.template_id = $1::uuid AND r.state = 'FINISHED' AND v.told_at IS NULL
		  AND v.version = (SELECT max(o.version) FROM year_report_versions o WHERE o.report_id = r.report_id)`, templateID)
	if err != nil {
		return 0, 0, err
	}
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(students) == 0 {
		return 0, 0, err
	}
	told, err := familiesOf(ctx, db, today, students...)
	return len(students), len(told), err
}

// RunVisible is the handler of JobVisible. Run twice it tells nobody twice.
func (s *Reports) RunVisible(ctx context.Context, _ jobs.Job) error {
	now := s.Clock.Now()
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return tellVisible(ctx, tx, now, "", "") })
	return jobs.Classify("database", err)
}

// reader is what a person of the family may read.
type reader struct {
	own      string
	guardian map[string]authz.GuardianRights
}

func readerOf(ctx context.Context, db Querier, p session.Principal, today time.Time) (reader, error) {
	var r reader
	err := db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&r.own)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return r, err
	}
	rel, err := people.GuardianRelations(ctx, db, today, p.UserID)
	r.guardian = rel.Guardian
	return r, err
}

// reads reports whether she reads the finished reports of a child, and whether for information only.
func (r reader) reads(studentID string) (ok, infoOnly bool) {
	if studentID != "" && studentID == r.own {
		return true, false
	}
	g := r.guardian[studentID]
	full := g.Custody || g.AcademicView
	return full || g.InfoOnly, !full && g.InfoOnly
}

func (r reader) children() []string {
	var out []string
	if r.own != "" {
		out = append(out, r.own)
	}
	for id := range r.guardian {
		if ok, _ := r.reads(id); ok && id != r.own {
			out = append(out, id)
		}
	}
	return out
}

// finishedOf is a finished version the family may read, with its report.
type finishedOf struct {
	student, first, year, yearName string
	yearFirst                      time.Time
	all                            []version
	version                        version
	earlier                        bool
}

// loadFinished reads what the family of these children may read on a day: per report its versions whose day has come, the last one first,
// the newest school year first.
func loadFinished(ctx context.Context, db Querier, today time.Time, students []string) ([]finishedOf, error) {
	if len(students) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
		SELECT r.report_id::text, r.student_id::text, s.first_name, r.academic_year_id::text, y.name, lower(y.period)
		FROM year_reports r JOIN students s USING (student_id) JOIN academic_years y USING (academic_year_id)
		WHERE r.student_id = ANY($1::uuid[]) AND EXISTS (SELECT 1 FROM year_report_versions v WHERE v.report_id = r.report_id AND v.visible_from <= $2::date)
		ORDER BY y.period DESC, s.first_name, r.student_id`, students, iso(today))
	if err != nil {
		return nil, err
	}
	type found struct {
		Report, Student, First, Year, YearName string
		YearFirst                              time.Time
	}
	reports, err := pgx.CollectRows(rows, pgx.RowToStructByPos[found])
	if err != nil || len(reports) == 0 {
		return nil, err
	}
	ids := make([]string, len(reports))
	for i, r := range reports {
		ids[i] = r.Report
	}
	versions, err := loadVersions(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	var out []finishedOf
	for _, r := range reports {
		earlier := false
		for _, v := range slices.Backward(versions[r.Report]) {
			if !v.readable(today) {
				continue
			}
			out = append(out, finishedOf{student: r.Student, first: r.First, year: r.Year, yearName: r.YearName, yearFirst: r.YearFirst, all: versions[r.Report], version: v, earlier: earlier})
			earlier = true
		}
	}
	return out, nil
}

func (f finishedOf) proto(r reader, today time.Time) *learningv1.FamilyYearReport {
	_, info := r.reads(f.student)
	return &learningv1.FamilyYearReport{StudentId: f.student, FirstName: f.first, AcademicYearId: f.year, YearName: f.yearName, Title: f.version.content.GetTemplateTitle(),
		Version: versionProto(f.version, f.all, false), Earlier: f.earlier, InfoOnly: info, Fresh: !f.earlier && today.Sub(*f.version.visible) < freshDays*24*time.Hour}
}

// ListMyYearReports lists the finished reports of the caller's children, or her own.
func (s *Reports) ListMyYearReports(ctx context.Context, _ *learningv1.ListMyYearReportsRequest) (*learningv1.ListMyYearReportsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.ListMyYearReportsResponse{}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		r, err := readerOf(ctx, tx, p, today)
		if err != nil {
			return err
		}
		all, err := loadFinished(ctx, tx, today, r.children())
		for _, f := range all {
			out.Reports = append(out.Reports, f.proto(r, today))
		}
		return err
	})
	if err != nil {
		return nil, s.done("listing the finished reports", err)
	}
	return out, nil
}

// versionOf finds a version among those the family may read, by the number it has for them; 0 is the last one.
func versionOf(all []finishedOf, yearID string, number int32) (finishedOf, bool) {
	i := slices.IndexFunc(all, func(f finishedOf) bool {
		return f.year == yearID && (number == 0 || forFamily(f.all, f.version.number) == int(number))
	})
	if i < 0 {
		return finishedOf{}, false
	}
	return all[i], true
}

// GetFinishedYearReport reads a finished report as the family may read it.
func (s *Reports) GetFinishedYearReport(ctx context.Context, req *learningv1.GetFinishedYearReportRequest) (*learningv1.GetFinishedYearReportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, bad("student_id")
	}
	out := &learningv1.GetFinishedYearReportResponse{}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		r, err := readerOf(ctx, tx, p, today)
		if err != nil {
			return err
		}
		if ok, _ := r.reads(req.GetStudentId()); !ok {
			return errDenied
		}
		all, err := loadFinished(ctx, tx, today, []string{req.GetStudentId()})
		if err != nil {
			return err
		}
		f, ok := versionOf(all, req.GetAcademicYearId(), req.GetVersion())
		if !ok {
			return errDenied
		}
		c := f.version.content
		out.Title, out.YearName, out.SchoolName, out.Language, out.Sections = c.GetTitle(), c.GetYearName(), c.GetSchoolName(), c.GetLanguage(), readText(c)
		out.YearLine, out.Overview = yearLine(c), c.GetOverview()
		out.Report = f.proto(r, today)
		for _, o := range all {
			if o.year != f.year || o.version.number != f.version.number {
				out.Others = append(out.Others, o.proto(r, today))
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.done("reading a finished report", err)
	}
	return out, nil
}

// partSize is how much of a file one answer carries (the transport's limit is 256 KiB).
const partSize = 192 << 10

// part cuts a part out of a file.
func (s base) part(name, sha string, offset int32) (*learningv1.YearReportFilePart, error) {
	data, err := s.Blobs.Get(sha)
	if err != nil {
		return nil, err
	}
	if offset < 0 || int(offset) > len(data) {
		return nil, bad("offset")
	}
	end := min(int(offset)+partSize, len(data))
	return &learningv1.YearReportFilePart{FileName: name, Data: data[offset:end], Size: int32(len(data)), Sha256: sha}, nil
}

// GetYearReportFile reads the PDF of a finished report, for the staff that read it and for the family from its day on.
func (s *Reports) GetYearReportFile(ctx context.Context, req *learningv1.GetYearReportFileRequest) (*learningv1.GetYearReportFileResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, bad("student_id")
	}
	p = p.InView(req.GetView())
	out, year := &learningv1.GetYearReportFileResponse{}, ""
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		v, err := s.fileOf(ctx, tx, p, now, req)
		if err != nil {
			return err
		}
		year = v.content.GetYearName()
		out.Part, err = s.part(fileName(v.content.GetTitle(), year), v.pdf, req.GetOffset())
		return err
	})
	if err == nil && req.GetOffset() == 0 && p.Roles.Has(authz.RoleSchoolAdmin) {
		// As for the other reports of a student: the school admin hands it over, for example to a guardian who is only informed.
		err = audit.Append(ctx, s.Pool, s.Clock.Now(), audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ReportExported, SubjectKind: audit.KindStudent,
			SubjectID: req.GetStudentId(), RelatedID: req.GetAcademicYearId(), Field: "report", After: "year-report=" + strings.ReplaceAll(year, "/", "-")})
	}
	if err != nil {
		return nil, s.done("reading a PDF", err)
	}
	return out, nil
}

// fileOf finds the version whose PDF the caller may read.
func (s *Reports) fileOf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *learningv1.GetYearReportFileRequest) (version, error) {
	today := dayOf(now)
	var r reader
	// The two count the versions differently, so a call is one or the other: whoever is both names the view.
	if p.Roles&(authz.RoleTeacher|authz.RoleCareStaff|authz.Office) == 0 {
		var err error
		if r, err = readerOf(ctx, tx, p, today); err != nil {
			return version{}, err
		}
	}
	if ok, _ := r.reads(req.GetStudentId()); ok {
		all, err := loadFinished(ctx, tx, today, []string{req.GetStudentId()})
		if err != nil {
			return version{}, err
		}
		if f, ok := versionOf(all, req.GetAcademicYearId(), req.GetVersion()); ok {
			return f.version, nil
		}
	}
	if p.Roles&(authz.RoleTeacher|authz.RoleCareStaff|authz.Office) == 0 {
		return version{}, errDenied
	}
	v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
	if err != nil {
		return version{}, err
	}
	if !v.readsFinished {
		return version{}, errDenied
	}
	versions := v.child.report.versions
	for _, x := range slices.Backward(versions) {
		if req.GetVersion() == 0 || int(req.GetVersion()) == x.number {
			return x, nil
		}
	}
	return version{}, errDenied
}

// The page a notice opens: the report itself for the family.
const pathFamily = "/documents/year-reports/"

// Renderers are the texts of the notices, listed only while the reader may see the child.
func Renderers() map[string]notify.Renderer {
	text := func(what, own i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearReport, nil), Link: "/"}
			if v.Student == nil {
				return t
			}
			t.Link = pathFamily + v.Student.ID + "/" + v.RelatedID
			key := what
			if v.Student.Sight.Own {
				key = own
			}
			t.What = i18n.T(l, key, map[string]string{"student": v.Student.FirstName, "year": v.Params.Subject})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindReady:      text(i18n.NoticeYearReportReady, i18n.NoticeYearReportReadyOwn),
		KindCorrected:  text(i18n.NoticeYearReportCorrected, i18n.NoticeYearReportCorrectedOwn),
		KindOpens:      ownWork(pathOpen, i18n.NoticeYearReportOpensOne, i18n.NoticeYearReportOpens),
		KindDue:        ownWork(pathOpen, i18n.NoticeYearReportDueOne, i18n.NoticeYearReportDue),
		KindDueReading: ownWork("/year-reports", i18n.NoticeYearReportDueReadingOne, i18n.NoticeYearReportDueReading),
		KindDueFinish:  ownWork(pathOpen, i18n.NoticeYearReportDueFinishOne, i18n.NoticeYearReportDueFinish),
		KindHandedOn:   aboutReport(i18n.NoticeYearReportHandedOnOne, i18n.NoticeYearReportHandedOnOne, i18n.NoticeYearReportHandedOn),
		KindRead:       aboutReport(i18n.NoticeYearReportReadNone, i18n.NoticeYearReportReadOne, i18n.NoticeYearReportRead),
		KindReminded:   ownWork(pathOpen, i18n.NoticeYearReportReminded, i18n.NoticeYearReportReminded),
	}
}

// RegisterTopics names the topic of the neutral emails: never which child, never a text.
func RegisterTopics() {
	notify.RegisterTopic(KindReady, i18n.NoticeTopicYearReport)
	notify.RegisterTopic(KindCorrected, i18n.NoticeTopicYearReport)
	for _, kind := range []string{KindReminded, KindOpens, KindDue, KindDueReading, KindDueFinish, KindHandedOn, KindRead} {
		notify.RegisterTopic(kind, i18n.NoticeTopicYearReport)
	}
}
