package evaluation

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The year summary of an offering's module (slice 2F.13; REQ-CUST-ACAD-052; UJ-16.S54, E44; boards TeacherModule and CoachPlans): for a
// child on *Rückmeldung, im Jahresbericht* one text per module and school year, written by a teacher of the module from the first day of
// the year's last epoch to the year's last day, changed by the coach too, and printed in the *Jahresbericht*.

// SummaryEventType is the live event of a year summary saved: the office and every teacher, the student's ID only.
const SummaryEventType = "schulkern.epochs.v1.YearSummaryChanged"

// MaxSummary is the longest year summary, in characters.
const MaxSummary = 1000

// summaryFacts are what the rights and the time of a year summary depend on.
type summaryFacts struct {
	student, module, year string
	title                 string
	yearDays              catalog.Year
	// from is the first day it can be written: that of the year's last epoch.
	from time.Time
	mode string
	// taken: the summary has its field in the year report, and is written only there.
	taken bool
	// writes: the caller teaches an offering of the module in the year, is the student's coach (or her deputy) or the school admin.
	writes bool
}

// open tells whether the summary can be written on the day.
func (f summaryFacts) open(today time.Time) bool {
	return !f.from.IsZero() && !today.Before(f.from) && !today.After(f.yearDays.Last)
}

// summaryOf reads the facts of a student's summary of a module in a school year; NOT_FOUND "summary" for a module or a year that does
// not exist and for a module the student did not attend that year.
func (s *Service) summaryOf(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, student, module, year string) (summaryFacts, error) {
	f := summaryFacts{student: student, module: module, year: year}
	y, ok, err := catalog.YearByID(ctx, db, year)
	if err != nil {
		return f, err
	}
	if !ok {
		return f, status.Error(codes.NotFound, "summary")
	}
	f.yearDays = y
	var attended, teaches bool
	err = db.QueryRow(ctx, `
		SELECT m.title,
		       EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id
		               JOIN epochs e ON e.epoch_id = o.epoch_id WHERE o.module_id = m.module_id AND e.academic_year_id = $2::uuid AND pl.student_id = $3::uuid
		               AND en.status = 'CONFIRMED' AND NOT en.trial),
		       EXISTS (SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id JOIN module_offering_teachers t ON t.offering_id = o.offering_id
		               WHERE o.module_id = m.module_id AND e.academic_year_id = $2::uuid AND o.status = 'RELEASED' AND t.user_id = $4::uuid)
		FROM modules m WHERE m.module_id = $1::uuid`, module, year, student, p.UserID).Scan(&f.title, &attended, &teaches)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !attended) {
		// Someone who may not write any learns nothing about who attended what.
		return f, status.Error(codes.NotFound, "summary")
	}
	if err != nil {
		return f, err
	}
	f.writes = teaches || p.Roles.Has(authz.RoleSchoolAdmin)
	if !f.writes {
		r, err := people.CoachRelations(ctx, db, catalog.Day(now), p.UserID, student)
		if err != nil {
			return f, err
		}
		f.writes = r.CoachOf(student)
	}
	list, err := catalog.List(ctx, db, year)
	if err != nil {
		return f, err
	}
	for _, e := range list {
		if e.First.After(f.from) {
			f.from = e.First
		}
	}
	if f.mode, err = yearMode(ctx, db, now, y, f.from, student); err != nil {
		return f, err
	}
	taken, err := s.people.TakesOver(ctx, db, now, year, []string{student})
	f.taken = taken[student][module]
	return f, err
}

// has reports whether the student has a year summary: her level prints it, or her year report has a field for it.
func (f summaryFacts) has() bool { return f.mode == ModeYearReport || f.taken }

// yearMode is the evaluation that decides on the year summary of a student: that of the last epoch of the year and the days after it, for
// one who left before that of her last level in the year.
func yearMode(ctx context.Context, db catalog.DB, now time.Time, y catalog.Year, from time.Time, student string) (string, error) {
	today := catalog.Day(now)
	modes, err := modesOn(ctx, db, y.First, from, within(today, from, y.Last), today, student)
	return modes.Of(student), err
}

// summaryProto reads the summary as the screens show it.
func summaryProto(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, f summaryFacts) (*epochsv1.YearSummary, error) {
	out := &epochsv1.YearSummary{StudentId: f.student, ModuleId: f.module, AcademicYearId: f.year, Title: f.title,
		LastDay: catalog.DateProto(f.yearDays.Last), CanEdit: f.writes && f.open(catalog.Day(now)) && !f.taken, InYearReport: f.writes && f.taken}
	if !f.from.IsZero() && !f.taken {
		out.FirstDay = catalog.DateProto(f.from)
	}
	err := db.QueryRow(ctx, `
		SELECT ys.text, coalesce(w.first_name || ' ' || w.last_name, ''), coalesce(u.first_name || ' ' || u.last_name, ''),
		       coalesce(ys.updated_by <> $4::uuid, false), ys.written_by IS DISTINCT FROM ys.updated_by, ys.row_version
		FROM year_summaries ys LEFT JOIN users w ON w.user_id = ys.written_by LEFT JOIN users u ON u.user_id = ys.updated_by
		WHERE ys.student_id = $1::uuid AND ys.module_id = $2::uuid AND ys.academic_year_id = $3::uuid`, f.student, f.module, f.year, p.UserID).
		Scan(&out.Text, &out.WrittenByName, &out.UpdatedByName, &out.Informs, &out.Changed, &out.RowVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT e.number, m.title || coalesce(' · ' || o.group_label, ''), coalesce(fb.general_text, ''), coalesce(fe.text, ''), o.offering_id::text
		FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id JOIN epochs e ON e.epoch_id = o.epoch_id
		LEFT JOIN offering_feedback fb ON fb.offering_id = o.offering_id LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		WHERE pl.student_id = $1::uuid AND o.module_id = $2::uuid AND e.academic_year_id = $3::uuid AND lower(e.active_period) <= $4::date
		ORDER BY e.number, o.offering_id`, f.student, f.module, f.year, dayText(catalog.Day(now)))
	if err != nil {
		return nil, err
	}
	out.Epochs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.EpochFeedback, error) {
		var e epochsv1.EpochFeedback
		return &e, r.Scan(&e.EpochNumber, &e.Title, &e.GeneralText, &e.Text, &e.OfferingId)
	})
	return out, err
}

// GetYearSummary reads the year summary of a participant of an offering. See the contract in evaluation.proto.
func (s *Service) GetYearSummary(ctx context.Context, req *epochsv1.GetYearSummaryRequest) (*epochsv1.GetYearSummaryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionStudentPlansRead); err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	now := s.clock.Now()
	o, err := offeringOf(ctx, s.pool, p, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	f, err := s.summaryOf(ctx, s.pool, p, now, req.GetStudentId(), o.module, o.epoch.YearID)
	if err != nil {
		return nil, s.done("reading the year summary", err)
	}
	if !f.has() {
		return nil, status.Error(codes.FailedPrecondition, "no_year_summary")
	}
	out, err := summaryProto(ctx, s.pool, p, now, f)
	if err != nil {
		return nil, s.done("reading the year summary", err)
	}
	return &epochsv1.GetYearSummaryResponse{Summary: out}, nil
}

// summariesOf reads the written summaries of a student in the school year of an epoch, by title; none unless her level prints them.
func (s *Service) summariesOf(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, student, year string) ([]*epochsv1.YearSummary, error) {
	rows, err := db.Query(ctx, `SELECT ys.module_id::text FROM year_summaries ys JOIN modules m ON m.module_id = ys.module_id
		WHERE ys.student_id = $1::uuid AND ys.academic_year_id = $2::uuid AND ys.text <> '' ORDER BY m.title COLLATE "und-x-icu", ys.module_id`, student, year)
	if err != nil {
		return nil, err
	}
	modules, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var out []*epochsv1.YearSummary
	for _, m := range modules {
		f, err := s.summaryOf(ctx, db, p, now, student, m, year)
		if status.Code(err) == codes.NotFound {
			continue // she does not attend the module any more
		}
		if err != nil {
			return nil, err
		}
		if !f.has() {
			continue
		}
		y, err := summaryProto(ctx, db, p, now, f)
		if err != nil {
			return nil, err
		}
		out = append(out, y)
	}
	return out, nil
}

// SaveYearSummary saves a year summary. See the contract in evaluation.proto.
func (s *Service) SaveYearSummary(ctx context.Context, req *epochsv1.SaveYearSummaryRequest) (*epochsv1.SaveYearSummaryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionCompletionRecord); err != nil {
		return nil, err
	}
	for _, id := range []struct{ name, value string }{{"student_id", req.GetStudentId()}, {"module_id", req.GetModuleId()}, {"academic_year_id", req.GetAcademicYearId()}} {
		if !isUUID(id.value) {
			return nil, status.Error(codes.InvalidArgument, id.name)
		}
	}
	text := strings.TrimSpace(req.GetText())
	if utf8.RuneCountInString(text) > MaxSummary {
		return nil, status.Error(codes.InvalidArgument, "text")
	}
	out := &epochsv1.SaveYearSummaryResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearSummary", out, func(tx pgx.Tx, now time.Time) error {
		f, err := s.summaryOf(ctx, tx, p, now, req.GetStudentId(), req.GetModuleId(), req.GetAcademicYearId())
		if err != nil {
			return err
		}
		switch {
		case !f.writes:
			return status.Error(codes.PermissionDenied, "summary")
		case f.taken:
			return status.Error(codes.FailedPrecondition, "in_year_report")
		case f.mode != ModeYearReport:
			return status.Error(codes.FailedPrecondition, "no_year_summary")
		case !f.open(catalog.Day(now)):
			return status.Error(codes.FailedPrecondition, "summary_closed")
		}
		// The teacher and the coach write one after the other, so each is told of what the other changed.
		was, last, version, err := lockSummary(ctx, tx, f)
		if err != nil {
			return err
		}
		if was != text {
			if req.GetRowVersion() != version {
				return status.Error(codes.Aborted, "stale")
			}
			if err := writeSummary(ctx, tx, p.UserID, now, f, text, last); err != nil {
				return err
			}
		}
		out.Summary, err = summaryProto(ctx, tx, p, now, f)
		return err
	})
	if err != nil {
		return nil, s.done("saving the year summary", err)
	}
	return out, nil
}

// lockSummary reads a summary with its last writer and its version, for whoever is about to write it.
func lockSummary(ctx context.Context, tx pgx.Tx, f summaryFacts) (text, last string, version int64, err error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('summary:' || $1 || $2 || $3))`, f.student, f.module, f.year); err != nil {
		return "", "", 0, err
	}
	err = tx.QueryRow(ctx, `SELECT text, coalesce(updated_by::text, ''), row_version FROM year_summaries
		WHERE student_id = $1::uuid AND module_id = $2::uuid AND academic_year_id = $3::uuid`, f.student, f.module, f.year).Scan(&text, &last, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return text, last, version, err
}

// writeSummary writes the text, tells its last writer when another person changed it, and sends the live event. The family is never told.
func writeSummary(ctx context.Context, tx pgx.Tx, by string, now time.Time, f summaryFacts, text, last string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO year_summaries (student_id, module_id, academic_year_id, text, written_by, updated_by, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::uuid, $5::uuid, $6)
		ON CONFLICT (student_id, module_id, academic_year_id) DO UPDATE SET text = EXCLUDED.text, updated_by = EXCLUDED.updated_by,
		       updated_at = EXCLUDED.updated_at, row_version = year_summaries.row_version + 1`, f.student, f.module, f.year, text, by, now); err != nil {
		return err
	}
	if last != "" && last != by {
		var name, offering string
		// The link of a teacher leads to her latest offering of the module, that of a coach to the plan of the coachee.
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid),
			       coalesce((SELECT o.offering_id::text FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			                 JOIN module_offering_teachers t ON t.offering_id = o.offering_id AND t.user_id = $2::uuid
			                 WHERE o.module_id = $3::uuid AND e.academic_year_id = $4::uuid AND o.status = 'RELEASED'
			                 ORDER BY e.number DESC, o.offering_id LIMIT 1), '')`, by, last, f.module, f.year).Scan(&name, &offering); err != nil {
			return err
		}
		b := notify.NewBatch(by, now)
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindYearSummaryChanged, SubjectKind: notify.SubjectStudent, SubjectID: f.student, RelatedID: offering,
			Params: notify.Params{Before: f.title, Subject: name}}, last); err != nil {
			return err
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
	}
	payload, err := proto.Marshal(&epochsv1.YearSummaryChanged{StudentId: f.student})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers}, Type: SummaryEventType,
		EntityID: f.student, RowVersion: now.UnixMicro(), Payload: payload})
}
