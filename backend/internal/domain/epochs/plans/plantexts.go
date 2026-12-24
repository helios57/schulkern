package plans

// The student's own text in a module of her week plan (issue #426; REQ-CUST-ACAD-086; UJ-02.S104 to S106, E104): what she works on in the
// study time, for every week of the epoch or for one week. She and her coach write it; her guardians and the teachers of the offering read
// it, nobody else. It is no enrolment: the plan keeps its state, also a confirmed one, and nobody is told.

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// MaxPlanText is the longest text, in characters.
const MaxPlanText = 80

// PlanTextService implements PlanTextService on the feature's plans.
type PlanTextService struct {
	epochsv1.UnimplementedPlanTextServiceServer
	s *Service
}

// NewPlanTextService returns the service.
func NewPlanTextService(s *Service) *PlanTextService { return &PlanTextService{s: s} }

// planText is the text field of one enrolment: the text of every week, and those of single weeks by their Monday (2006-01-02).
type planText struct {
	enrolment, text string
	weeks           map[string]string
}

// in is the text of a week: its own, else the one of the epoch.
func (t planText) in(week time.Time) string {
	if own, ok := t.weeks[week.Format(time.DateOnly)]; ok {
		return own
	}
	return t.text
}

func (t planText) proto() *epochsv1.PlanText {
	out := &epochsv1.PlanText{EnrolmentId: t.enrolment, Text: t.text}
	for _, w := range slices.Sorted(maps.Keys(t.weeks)) {
		day, _ := time.Parse(time.DateOnly, w) // written by textsOf
		out.Weeks = append(out.Weeks, &epochsv1.PlanWeekText{Week: catalog.DateProto(day), Text: t.weeks[w]})
	}
	return out
}

// standsToTexts tells what the caller may do with the texts of a student: write them (she herself, her coach and the coach's deputy) and
// read all of them (also her guardians). A teacher of an offering reads only the ones of that offering (textsOf).
func standsToTexts(ctx context.Context, db people.Querier, now time.Time, p session.Principal, student string) (reads, writes bool, err error) {
	r, w, err := textRights(ctx, db, now, p, []string{student})
	return r[student], w[student], err
}

// textRights answers standsToTexts for several students at once.
func textRights(ctx context.Context, db people.Querier, now time.Time, p session.Principal, students []string) (reads, writes map[string]bool, err error) {
	reads, writes = map[string]bool{}, map[string]bool{}
	if p.Roles.Has(authz.RoleStudentOS) {
		own, err := stringsOf(ctx, db, `SELECT s::text FROM unnest($1::text[]) s WHERE s::uuid = (SELECT student_id FROM students WHERE user_id = $2::uuid)`, students, p.UserID)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range own {
			reads[id], writes[id] = true, true
		}
	}
	if p.Roles.Has(authz.RoleTeacher) {
		rel, err := people.CoachRelations(ctx, db, catalog.Day(now), p.UserID, students...)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range students {
			if rel.CoachOf(id) {
				reads[id], writes[id] = true, true
			}
		}
	}
	if p.Roles.Has(authz.RoleGuardian) {
		rel, err := people.GuardianRelations(ctx, db, catalog.Day(now), p.UserID)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range students {
			reads[id] = reads[id] || rel.GuardianOf(id)
		}
	}
	return reads, writes, nil
}

// textsOf reads the text fields of the students' plans of an epoch: one for each active enrolment in an offering whose Art has a text. Of a
// student in `reads` all of them, else those of the offerings the caller teaches.
func textsOf(ctx context.Context, db catalog.DB, p session.Principal, students []string, epoch string, reads map[string]bool) ([]planText, error) {
	all := []string{}
	for id, ok := range reads {
		if ok {
			all = append(all, id)
		}
	}
	teacher := ""
	if p.Roles.Has(authz.RoleTeacher) {
		teacher = p.UserID
	}
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, coalesce(to_char(t.week_start, 'YYYY-MM-DD'), ''), coalesce(t.text, '')
		FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED')
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN plan_texts t ON t.enrolment_id = en.enrolment_id
		WHERE pl.student_id = ANY($1::uuid[]) AND pl.epoch_id = $2::uuid AND `+kinds.OwnText+`
		  AND (pl.student_id = ANY($3::uuid[]) OR EXISTS (SELECT 1 FROM module_offering_teachers x WHERE x.offering_id = o.offering_id AND x.user_id = nullif($4, '')::uuid))
		ORDER BY en.created_at, en.enrolment_id, t.week_start NULLS FIRST`, students, epoch, all, teacher)
	if err != nil {
		return nil, err
	}
	var out []planText
	var enrolment, week, text string
	_, err = pgx.ForEachRow(rows, []any{&enrolment, &week, &text}, func() error {
		if n := len(out); n == 0 || out[n-1].enrolment != enrolment {
			out = append(out, planText{enrolment: enrolment, weeks: map[string]string{}})
		}
		t := &out[len(out)-1]
		if week == "" {
			t.text = text
		} else {
			t.weeks[week] = text
		}
		return nil
	})
	return out, err
}

// weekShown is the week a view shows first: the one of today, before the epoch its first, after it its last.
func weekShown(weeks []time.Time, today time.Time) time.Time {
	var out time.Time
	for i, w := range weeks {
		if i == 0 || !w.After(today) {
			out = w
		}
	}
	return out
}

// printedTexts are the texts a printed week plan shows, by enrolment: those the reader may read, of the week asked for (nil: the one shown
// first), which is returned when there is a text field at all.
func (s *Service) printedTexts(ctx context.Context, p session.Principal, now time.Time, e catalog.Epoch, asked *commonv1.LocalDate, students ...string) (map[string]string, time.Time, error) {
	weeks, err := offerings.SchoolWeeks(ctx, s.pool, e.ID)
	if err != nil {
		return nil, time.Time{}, err
	}
	week := weekShown(weeks, catalog.Day(now))
	if asked != nil {
		i := slices.IndexFunc(weeks, func(w time.Time) bool { return sameDay(w, asked) })
		if i < 0 {
			return nil, time.Time{}, status.Error(codes.InvalidArgument, "week")
		}
		week = weeks[i]
	}
	out := map[string]string{}
	reads, _, err := textRights(ctx, s.pool, now, p, students)
	if err != nil {
		return nil, time.Time{}, err
	}
	texts, err := textsOf(ctx, s.pool, p, students, e.ID, reads)
	if err != nil {
		return nil, time.Time{}, err
	}
	for _, t := range texts {
		out[t.enrolment] = t.in(week)
	}
	return out, week, nil
}

func sameDay(d time.Time, l *commonv1.LocalDate) bool {
	return d.Year() == int(l.GetYear()) && int32(d.Month()) == l.GetMonth() && int32(d.Day()) == l.GetDay()
}

// ListPlanTexts returns the texts of a student's plan. See the contract in plan_texts.proto.
func (t *PlanTextService) ListPlanTexts(ctx context.Context, req *epochsv1.ListPlanTextsRequest) (*epochsv1.ListPlanTextsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	s, now := t.s, t.s.clock.Now()
	student, err := s.printable(ctx, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	reads, writes, err := standsToTexts(ctx, s.pool, now, p, student)
	if err != nil {
		return nil, s.done("reading the right to the texts", err)
	}
	texts, err := textsOf(ctx, s.pool, p, []string{student}, e.ID, map[string]bool{student: reads})
	if err != nil {
		return nil, s.done("reading the texts", err)
	}
	weeks, err := offerings.SchoolWeeks(ctx, s.pool, e.ID)
	if err != nil {
		return nil, s.done("reading the weeks", err)
	}
	out := &epochsv1.ListPlanTextsResponse{CanWrite: writes && e.StatusAt(now).State != catalog.Done}
	for _, x := range texts {
		out.Texts = append(out.Texts, x.proto())
	}
	for _, w := range weeks {
		out.Weeks = append(out.Weeks, catalog.DateProto(w))
	}
	if len(weeks) > 0 {
		out.Week = catalog.DateProto(weekShown(weeks, catalog.Day(now)))
	}
	return out, nil
}

// SavePlanText saves one text. See the contract in plan_texts.proto.
func (t *PlanTextService) SavePlanText(ctx context.Context, req *epochsv1.SavePlanTextRequest) (*epochsv1.SavePlanTextResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(req.GetText())
	if utf8.RuneCountInString(text) > MaxPlanText {
		return nil, status.Error(codes.InvalidArgument, "text")
	}
	s := t.s
	out := &epochsv1.SavePlanTextResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SavePlanText", out, func(tx pgx.Tx, now time.Time) error {
		student, err := readStudent(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if _, writes, err := standsToTexts(ctx, tx, now, p, student); err != nil {
			return err
		} else if !writes {
			return status.Error(codes.PermissionDenied, "student")
		}
		var epoch, offering string
		var has bool
		if !isUUID(req.GetEnrolmentId()) {
			return status.Error(codes.NotFound, "enrolment")
		}
		// The enrolment is held, so two texts of one field are saved one after the other.
		err = tx.QueryRow(ctx, `
			SELECT pl.epoch_id::text, o.offering_id::text, `+kinds.OwnText+`
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
			WHERE en.enrolment_id = $1::uuid AND pl.student_id = $2::uuid AND en.status NOT IN ('CANCELLED', 'REJECTED') FOR UPDATE OF en`,
			req.GetEnrolmentId(), student).Scan(&epoch, &offering, &has)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "enrolment")
		}
		if err != nil {
			return err
		}
		if !has {
			return status.Error(codes.FailedPrecondition, "no_text")
		}
		e, err := epochByID(ctx, tx, now, epoch)
		if err != nil {
			return err
		}
		if e.StatusAt(now).State == catalog.Done {
			return status.Error(codes.FailedPrecondition, "epoch_over")
		}
		week := ""
		if named := cmp.Or(req.GetWeek(), req.GetInsteadOfWeek()); named != nil {
			weeks, err := offerings.SchoolWeeks(ctx, tx, epoch)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(weeks, func(w time.Time) bool { return sameDay(w, named) })
			if i < 0 || req.GetWeek() != nil && req.GetInsteadOfWeek() != nil {
				return status.Error(codes.InvalidArgument, "week")
			}
			week = weeks[i].Format(time.DateOnly)
		}
		if req.GetInsteadOfWeek() != nil {
			// The text of the epoch takes the place of the one this week had.
			if _, err := tx.Exec(ctx, `DELETE FROM plan_texts WHERE enrolment_id = $1::uuid AND week_start = $2::date`, req.GetEnrolmentId(), week); err != nil {
				return err
			}
			week = ""
		}
		if text == "" {
			_, err = tx.Exec(ctx, `DELETE FROM plan_texts WHERE enrolment_id = $1::uuid AND week_start IS NOT DISTINCT FROM nullif($2, '')::date`, req.GetEnrolmentId(), week)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO plan_texts (enrolment_id, week_start, text, updated_by, updated_at) VALUES ($1::uuid, nullif($2, '')::date, $3, $4::uuid, $5)
				ON CONFLICT ON CONSTRAINT plan_texts_week_key DO UPDATE SET text = EXCLUDED.text, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`,
				req.GetEnrolmentId(), week, text, p.UserID, now)
		}
		if err != nil {
			return err
		}
		texts, err := textsOf(ctx, tx, p, []string{student}, epoch, map[string]bool{student: true})
		if err != nil {
			return err
		}
		for _, x := range texts {
			if x.enrolment == req.GetEnrolmentId() {
				out.Text = x.proto()
			}
		}
		return textChanged(ctx, tx, now, student)
	})
	if err != nil {
		return nil, s.done("saving a text", err)
	}
	return out, nil
}

// textChanged sends the live event of the plan to the student's circle; every teacher gets it too (planChangedFor). It names the student
// alone, never the text.
func textChanged(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	scopes := make([]string, 0, len(circle))
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	return planChangedFor(ctx, tx, now, scopes, student)
}

// ListOfferingTexts returns what the participants of an offering wrote. See the contract in plan_texts.proto.
func (t *PlanTextService) ListOfferingTexts(ctx context.Context, req *epochsv1.ListOfferingTextsRequest) (*epochsv1.ListOfferingTextsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	s := t.s
	var epoch string
	var teaches, has bool
	err = s.pool.QueryRow(ctx, `
		SELECT o.epoch_id::text, EXISTS (SELECT 1 FROM module_offering_teachers x WHERE x.offering_id = o.offering_id AND x.user_id = $2::uuid), `+kinds.OwnText+`
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'`,
		req.GetOfferingId(), p.UserID).Scan(&epoch, &teaches, &has)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "offering")
	}
	if err != nil {
		return nil, s.done("finding the offering", err)
	}
	if !teaches || !p.Roles.Has(authz.RoleTeacher) {
		return nil, status.Error(codes.PermissionDenied, "offering")
	}
	out := &epochsv1.ListOfferingTextsResponse{}
	if !has {
		return out, nil
	}
	weeks, err := offerings.SchoolWeeks(ctx, s.pool, epoch)
	if err != nil {
		return nil, s.done("reading the weeks", err)
	}
	if len(weeks) == 0 {
		return out, nil
	}
	week := weekShown(weeks, catalog.Day(s.clock.Now()))
	out.Week = catalog.DateProto(week)
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (pl.student_id) pl.student_id::text, t.text
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN plan_texts t ON t.enrolment_id = en.enrolment_id
		WHERE en.offering_id = $1::uuid AND en.status NOT IN ('CANCELLED', 'REJECTED') AND (t.week_start IS NULL OR t.week_start = $2::date)
		ORDER BY pl.student_id, t.week_start NULLS LAST`, req.GetOfferingId(), week.Format(time.DateOnly))
	if err != nil {
		return nil, s.done("reading the texts", err)
	}
	if out.Texts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.ParticipantText, error) {
		var x epochsv1.ParticipantText
		return &x, r.Scan(&x.StudentId, &x.Text)
	}); err != nil {
		return nil, s.done("reading the texts", err)
	}
	return out, nil
}
