package plans

// The printouts of a student's plan (slice 2E.5; REQ-CUST-ACAD-023; UJ-16.S29, E13, UJ-15.S34, E23): the week plan, the module
// catalogue and the week overview of a coach as A4 PDFs. They read what the screens read, through the same rules, and write
// nothing: no history row, no notice.

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// maxPDF is the largest file one answer carries (the transport's payload limit is 256 KiB).
var maxPDF = 240 << 10

// printable is the student whose plan the caller may print: whoever reads her plan (the student, her guardians, her coach, the
// office), and every teacher and the school admin for a student enrolled today (ADR-27), as GetWeekGrid.
func (s *Service) printable(ctx context.Context, p session.Principal, requested string) (string, error) {
	now := s.clock.Now()
	student, err := readStudent(ctx, s.pool, now, p, requested)
	if status.Code(err) == codes.PermissionDenied {
		var ok bool
		if ok, err = teacherReads(ctx, s.pool, now, p, requested); err == nil && !ok {
			err = status.Error(codes.PermissionDenied, "student")
		}
		student = requested
	}
	return student, err
}

// file wraps a PDF as the answer, refusing one over the transport's limit.
func file(name string, data []byte, rows int) (*epochsv1.ExportFile, error) {
	if len(data) > maxPDF {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	return &epochsv1.ExportFile{FileName: name, ContentType: "application/pdf", Data: data, Rows: int32(rows)}, nil
}

// GetWeekPlanPdf is the week plan of a student as an A4 PDF.
func (s *Service) GetWeekPlanPdf(ctx context.Context, req *epochsv1.GetWeekPlanPdfRequest) (*epochsv1.GetWeekPlanPdfResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := s.printable(ctx, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	now := s.clock.Now()
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	coaching, err := s.coachingSeen(ctx, p, now, student, e)
	if err != nil {
		return nil, s.done("reading the coaching appointments", err)
	}
	view, err := planView(ctx, s.pool, now, student, e, coaching)
	if err != nil {
		return nil, s.done("reading the plan", err)
	}
	pc, err := printouts.LoadContext(ctx, s.pool, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	if pc.Completions, err = completionStates(ctx, s.pool, now, e, view); err != nil {
		return nil, s.done("reading the completions", err)
	}
	pc.Coaching = map[string][]*epochsv1.CoachingAppointment{student: coaching}
	if pc.Texts, pc.Week, err = s.printedTexts(ctx, p, now, e, req.GetWeek(), student); err != nil {
		return nil, s.done("reading the texts", err)
	}
	data, err := printouts.WeekPlan(pc, e, view)
	if err != nil {
		return nil, s.done("writing the PDF", err)
	}
	f, err := file("epochenplan-epoche-"+strconv.Itoa(e.Number)+".pdf", data, 1)
	if err != nil {
		return nil, err
	}
	return &epochsv1.GetWeekPlanPdfResponse{File: f}, nil
}

// completionStates reads the completion of the confirmed enrolments of the plans (slice 2F.1, UJ-15.S31): from the first day of the
// closing week the week plan shows each module as completed, not completed or still open. Nil before that day.
func completionStates(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, views ...*epochsv1.GetCoacheePlanResponse) (map[string]string, error) {
	if catalog.Day(now).Before(e.ClosingFirst) {
		return nil, nil
	}
	var ids []string
	for _, v := range views {
		for _, en := range v.GetPlan().GetEnrolments() {
			ids = append(ids, en.Id)
		}
	}
	out := map[string]string{}
	// Study time has no sheet, and a student on a feedback level has no completions (slices 2F.10, 2F.12): nothing is printed for them.
	students := make([]string, len(views))
	for i, v := range views {
		students[i] = v.StudentId
	}
	modes, err := evaluation.ModesIn(ctx, db, now, e, students...)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT en.enrolment_id::text, pl.student_id::text,
		       CASE WHEN `+modules.LivedKind+` = 'STUDY_TIME' THEN $2 WHEN mc.status = 'COMPLETED' AND mc.upgrades IS NULL AND mc.retake_on IS NOT NULL
		            THEN 'COMPLETED_UPGRADE' ELSE coalesce(mc.status, '') END
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		WHERE en.enrolment_id = ANY($1::uuid[])`, ids, printouts.NoCompletion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, student, st string
		if err := rows.Scan(&id, &student, &st); err != nil {
			return nil, err
		}
		if modes.Feedback(student) {
			st = printouts.NoCompletion
		}
		out[id] = st
	}
	return out, rows.Err()
}

// GetCataloguePdf is the module catalogue of an epoch, as the student sees it, as an A4 PDF.
func (s *Service) GetCataloguePdf(ctx context.Context, req *epochsv1.GetCataloguePdfRequest) (*epochsv1.GetCataloguePdfResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := s.printable(ctx, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	now := s.clock.Now()
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	list, err := releasedOfferings(ctx, s.pool, e.ID, student, catalog.Day(now))
	if err != nil {
		return nil, s.done("listing the offerings", err)
	}
	texts, err := moduleTexts(ctx, s.pool, list)
	if err != nil {
		return nil, s.done("reading the modules", err)
	}
	pc, err := printouts.LoadContext(ctx, s.pool, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	data, err := printouts.Catalogue(pc, e, list, texts)
	if err != nil {
		return nil, s.done("writing the PDF", err)
	}
	f, err := file("modulkatalog-epoche-"+strconv.Itoa(e.Number)+".pdf", data, len(list))
	if err != nil {
		return nil, err
	}
	return &epochsv1.GetCataloguePdfResponse{File: f}, nil
}

// moduleTexts reads the description and the learning goals of the modules of the offerings.
func moduleTexts(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, list []*epochsv1.Offering) (map[string]printouts.Texts, error) {
	ids := make([]string, 0, len(list))
	for _, o := range list {
		ids = append(ids, o.ModuleId)
	}
	rows, err := db.Query(ctx, `SELECT module_id::text, description, learning_goals FROM modules WHERE module_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]printouts.Texts{}
	for rows.Next() {
		var id string
		var t printouts.Texts
		if err := rows.Scan(&id, &t.Description, &t.Goals); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// GetWeekOverviewPdf is the week overview of a coach as an A4 PDF: every teacher and the school admin read it for any coach.
func (c *CoachService) GetWeekOverviewPdf(ctx context.Context, req *epochsv1.GetWeekOverviewPdfRequest) (*epochsv1.GetWeekOverviewPdfResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	coach := req.GetCoachUserId()
	if coach == "" {
		coach = p.UserID
	}
	if !isUUID(coach) {
		return nil, status.Error(codes.InvalidArgument, "coach_user_id")
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return nil, err
	}
	s := c.s
	now := s.clock.Now()
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, coach).Scan(&name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "coach")
		}
		return nil, s.done("finding the coach", err)
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	coachees, err := c.coacheesOf(ctx, coach, e.ID, now)
	if err != nil {
		return nil, s.done("listing the coachees", err)
	}
	// A search that finds nobody is no request for everybody, nor for an empty paper.
	if coachees = lists.Found(search, coachees, (*epochsv1.Coachee).GetStudentId); search.On() && len(coachees) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "empty")
	}
	ids := make([]string, len(coachees))
	for i, x := range coachees {
		ids[i] = x.StudentId
	}
	coaching, err := coachingCards(ctx, s.pool, e, ids)
	if err != nil {
		return nil, s.done("reading the coaching appointments", err)
	}
	views := make([]*epochsv1.GetCoacheePlanResponse, len(coachees))
	for i, x := range coachees {
		if views[i], err = planView(ctx, s.pool, now, x.StudentId, e, coaching[x.StudentId]); err != nil {
			return nil, s.done("reading the plan", err)
		}
	}
	pc, err := printouts.LoadContext(ctx, s.pool, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	if pc.Completions, err = completionStates(ctx, s.pool, now, e, views...); err != nil {
		return nil, s.done("reading the completions", err)
	}
	pc.Coaching, pc.Search = coaching, search.Line(pc.Locale)
	if pc.Texts, pc.Week, err = s.printedTexts(ctx, p, now, e, nil, ids...); err != nil {
		return nil, s.done("reading the texts", err)
	}
	data, err := printouts.WeekOverview(pc, e, name, coachees, views)
	if err != nil {
		return nil, s.done("writing the PDF", err)
	}
	f, err := file("wochenuebersicht-epoche-"+strconv.Itoa(e.Number)+".pdf", data, len(coachees))
	if err != nil {
		return nil, err
	}
	return &epochsv1.GetWeekOverviewPdfResponse{File: f}, nil
}
