// Package completions serves schulkern.epochs.v1.CompletionService (slice 2F.1; REQ-CUST-ACAD-018, REQ-CUST-GOV-021; UJ-16.E6, E7,
// UJ-02.E9): the completion of each participant of an offering, COMPLETED or NOT_COMPLETED with a comment and the percents of the
// tests and the assignments, recorded by the offering's teachers and the school admin. A participant without a row is *Offen*.
// Recording after the closing week of the epoch needs a reason (stored with the completion and written to the audit trail), never
// more: it warns, it does not block (ADR-23). Each completion saved tells the student, her guardians and her coach.
package completions

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the live event of a completion recorded or changed.
const EventType = "schulkern.epochs.v1.CompletionsChanged"

// The limits of a request.
const (
	maxEntries = 200
	maxText    = 500
)

// The stored states.
const (
	Completed    = "COMPLETED"
	NotCompleted = "NOT_COMPLETED"
)

// Service implements CompletionService.
type Service struct {
	epochsv1.UnimplementedCompletionServiceServer
	pool *pgxpool.Pool
	// db is what the reads use: the pool, or a database that fails in a test.
	db    catalog.DB
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, db: pool, clock: c, log: log}
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func dateText(t time.Time) string { return t.Format(time.DateOnly) }

func localDate(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// done turns an error of the database into INTERNAL and keeps a status as it is.
func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	s.log.Error("completions: "+what+" failed", "class", "database")
	return status.Error(codes.Internal, "internal")
}

func statusOf(s string) epochsv1.CompletionStatus {
	switch s {
	case Completed:
		return epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED
	case NotCompleted:
		return epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED
	}
	return epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED
}

// offeringFacts are what the rights and the closing week depend on, and what the sheet shows: the module's learning goals as they
// are today and the offering's pass mark.
type offeringFacts struct {
	epochID, title string
	teaches        bool
	goals          []string
	pass           *int16
}

// facts reads a released offering and whether the caller teaches it; NOT_FOUND "offering" for any other.
func facts(ctx context.Context, db catalog.DB, p session.Principal, offering string) (offeringFacts, error) {
	var f offeringFacts
	err := db.QueryRow(ctx, `
		SELECT o.epoch_id::text, m.title || coalesce(' · ' || o.group_label, ''),
		       EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $2::uuid),
		       m.learning_goals, o.pass_percent
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'`, offering, p.UserID).Scan(&f.epochID, &f.title, &f.teaches, &f.goals, &f.pass)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, status.Error(codes.NotFound, "offering")
	}
	return f, err
}

// view is GetCompletions: the epoch, the rows and what the caller may do.
func view(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, offering string, f offeringFacts) (*epochsv1.GetCompletionsResponse, error) {
	e, err := catalog.Find(ctx, db, f.epochID)
	if err != nil {
		return nil, err
	}
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	out := &epochsv1.GetCompletionsResponse{OfferingId: offering, Epoch: catalog.EpochProto(e, now),
		ClosingPassed: catalog.Day(now).After(e.ClosingLast), CanRecord: admin || f.teaches, ReadOnly: !admin && !f.teaches}
	if f.pass != nil {
		v := int32(*f.pass)
		out.PassPercent = &v
	}
	found, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, en.individual_goals, mc.enrolment_id IS NOT NULL,
		       st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), coalesce(mc.status, ''), coalesce(mc.comment, ''),
		       mc.tests_percent, mc.tasks_percent, coalesce(mc.late_reason, ''),
		       coalesce(u.first_name || ' ' || u.last_name, ''), mc.recorded_at,
		       mc.assessed_on, mc.required_percent, mc.retake_on, mc.retake_percent, mc.goal_ratings, sr.payload
		FROM enrolments en
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		LEFT JOIN self_reflections sr ON sr.enrolment_id = en.enrolment_id
		LEFT JOIN users u ON u.user_id = mc.recorded_by
		WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.trial
		ORDER BY c.name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`,
		offering, dateText(catalog.Day(now)))
	if err != nil {
		return nil, err
	}
	out.Rows, err = pgx.CollectRows(found, func(r pgx.CollectableRow) (*epochsv1.CompletionRow, error) {
		var row epochsv1.CompletionRow
		var st string
		var tests, tasks, required, retakePct *int16
		var at, assessed, retake *time.Time
		var stored, reflected []byte
		var own []string
		var recorded bool
		if err := r.Scan(&row.EnrolmentId, &own, &recorded, &row.StudentId, &row.Name, &row.ClassName, &st, &row.Comment, &tests, &tasks, &row.LateReason, &row.RecordedByName, &at,
			&assessed, &required, &retake, &retakePct, &stored, &reflected); err != nil {
			return nil, err
		}
		if required != nil {
			v := int32(*required)
			row.RequiredPercent = &v
		}
		if retakePct != nil {
			v := int32(*retakePct)
			row.RetakePercent = &v
		}
		if assessed != nil {
			row.AssessedOn = localDate(*assessed)
		}
		if retake != nil {
			row.RetakeOn = localDate(*retake)
		}
		goals := f.goals
		if own != nil {
			goals = own
		}
		row.Individual, row.GoalsOpen = own != nil, !recorded
		row.Goals = goalsOf(stored, goals)
		applySelf(row.Goals, reflected)
		row.Status = statusOf(st)
		if tests != nil {
			v := int32(*tests)
			row.TestsPercent = &v
		}
		if tasks != nil {
			v := int32(*tasks)
			row.AssignmentsPercent = &v
		}
		if at != nil {
			row.RecordedOn = localDate(catalog.Day(*at))
		}
		return &row, nil
	})
	return out, err
}

// goalsOf is the learning goals of a sheet: the saved ones with their rating, else the module's current goals, unrated.
func goalsOf(stored []byte, current []string) []*epochsv1.GoalRating {
	if len(stored) > 0 {
		var s epochsv1.StoredGoalRatings
		if proto.Unmarshal(stored, &s) == nil {
			return s.Goals
		}
	}
	out := make([]*epochsv1.GoalRating, 0, len(current))
	for _, g := range current {
		out = append(out, &epochsv1.GoalRating{Text: g})
	}
	return out
}

// dayOf is the date of a LocalDate as text: "" for none, ok false for a date that does not exist.
func dayOf(d *commonv1.LocalDate) (text string, ok bool) {
	if d == nil {
		return "", true
	}
	t := time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, time.UTC)
	if t.Year() != int(d.Year) || int(t.Month()) != int(d.Month) || t.Day() != int(d.Day) {
		return "", false
	}
	return dateText(t), true
}

// GetCompletionSheet reads the sheet of one participant. See the contract in completions.proto.
func (s *Service) GetCompletionSheet(ctx context.Context, req *epochsv1.GetCompletionSheetRequest) (*epochsv1.GetCompletionSheetResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionStudentPlansRead) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	f, err := facts(ctx, s.db, p, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	v, err := view(ctx, s.db, p, s.clock.Now(), req.GetOfferingId(), f)
	if err != nil {
		return nil, s.done("reading the completions", err)
	}
	for _, r := range v.Rows {
		if r.StudentId == req.GetStudentId() {
			return &epochsv1.GetCompletionSheetResponse{OfferingId: v.OfferingId, Row: r, PassPercent: v.PassPercent, CanRecord: v.CanRecord, ReadOnly: v.ReadOnly}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "student")
}

// GetCompletions lists the completions of an offering. See the contract in completions.proto.
func (s *Service) GetCompletions(ctx context.Context, req *epochsv1.GetCompletionsRequest) (*epochsv1.GetCompletionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionStudentPlansRead) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	f, err := facts(ctx, s.db, p, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	out, err := view(ctx, s.db, p, s.clock.Now(), req.GetOfferingId(), f)
	if err != nil {
		return nil, s.done("reading the completions", err)
	}
	return out, nil
}

// command runs do once per idempotency key in one transaction and stores the answer.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return catalog.Retried(func() error {
		proto.Reset(out)
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
				return err
			}
			var stored []byte
			var owner, storedMethod string
			err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
				Scan(&stored, &owner, &storedMethod)
			if err == nil {
				if owner != p.UserID || storedMethod != method {
					return status.Error(codes.InvalidArgument, "idempotency_key")
				}
				return proto.Unmarshal(stored, out)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := do(tx, now); err != nil {
				return err
			}
			response, err := proto.Marshal(out)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
				key, p.UserID, method, response, now)
			return err
		})
	})
}

// saved is what a participant's completion holds.
type saved struct {
	status, comment, late string
	tests, tasks          *int32
	// The sheet: dates as text ("" for none), the percents, and the ratings as stored.
	assessed, retake  string
	required, retakeP *int32
	ratings           []byte
}

func equalPercent(a, b *int32) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func (a saved) same(b saved) bool {
	return a.status == b.status && a.comment == b.comment && equalPercent(a.tests, b.tests) && equalPercent(a.tasks, b.tasks) &&
		a.assessed == b.assessed && a.retake == b.retake && equalPercent(a.required, b.required) && equalPercent(a.retakeP, b.retakeP) &&
		bytes.Equal(a.ratings, b.ratings)
}

// RecordCompletions records the completions of some participants. See the contract in completions.proto.
func (s *Service) RecordCompletions(ctx context.Context, req *epochsv1.RecordCompletionsRequest) (*epochsv1.RecordCompletionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionCompletionRecord) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	offering := req.GetOfferingId()
	if !isUUID(offering) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	entries := req.GetEntries()
	if len(entries) == 0 || len(entries) > maxEntries {
		return nil, status.Error(codes.InvalidArgument, "entries")
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !isUUID(e.GetStudentId()) || seen[e.GetStudentId()] {
			return nil, status.Error(codes.InvalidArgument, "entries")
		}
		seen[e.GetStudentId()] = true
		if e.GetStatus() != epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED && e.GetStatus() != epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED {
			return nil, status.Error(codes.InvalidArgument, "status")
		}
	}
	reason := strings.TrimSpace(req.GetReason())
	if utf8.RuneCountInString(reason) > maxText {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	out := &epochsv1.RecordCompletionsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RecordCompletions", out, func(tx pgx.Tx, now time.Time) error {
		f, err := facts(ctx, tx, p, offering)
		if err != nil {
			return err
		}
		if !p.Roles.Has(authz.RoleSchoolAdmin) && !f.teaches {
			return status.Error(codes.PermissionDenied, "offering")
		}
		// Two teachers of one offering record one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completions:' || $1))`, offering); err != nil {
			return err
		}
		e, err := catalog.Find(ctx, tx, f.epochID)
		if err != nil {
			return err
		}
		late := catalog.Day(now).After(e.ClosingLast)
		type participant struct {
			enrolment string
			goals     []string
			current   *saved
		}
		people := map[string]participant{}
		found, err := tx.Query(ctx, `
			SELECT pl.student_id::text, en.enrolment_id::text, coalesce(mc.status, ''), coalesce(mc.comment, ''), mc.tests_percent, mc.tasks_percent,
			       coalesce(mc.late_reason, ''), coalesce(mc.assessed_on::text, ''), mc.required_percent, coalesce(mc.retake_on::text, ''),
			       mc.retake_percent, mc.goal_ratings, coalesce(en.individual_goals, m.learning_goals)
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
			LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
			WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.trial`, offering)
		if err != nil {
			return err
		}
		for found.Next() {
			var student, enrolment string
			var cur saved
			var goals []string
			var tests, tasks, required, retakeP *int16
			if err := found.Scan(&student, &enrolment, &cur.status, &cur.comment, &tests, &tasks, &cur.late, &cur.assessed, &required, &cur.retake,
				&retakeP, &cur.ratings, &goals); err != nil {
				found.Close()
				return err
			}
			if tests != nil {
				v := int32(*tests)
				cur.tests = &v
			}
			if tasks != nil {
				v := int32(*tasks)
				cur.tasks = &v
			}
			if required != nil {
				v := int32(*required)
				cur.required = &v
			}
			if retakeP != nil {
				v := int32(*retakeP)
				cur.retakeP = &v
			}
			pt := participant{enrolment: enrolment, goals: goals}
			if cur.status != "" {
				pt.current = &cur
			}
			people[student] = pt
		}
		found.Close()
		if err := found.Err(); err != nil {
			return err
		}
		type change struct {
			student, enrolment, was string
			now                     saved
		}
		var changes []change
		for _, en := range entries {
			bad := func(field, code string) {
				out.Errors = append(out.Errors, &epochsv1.CompletionEntryError{StudentId: en.GetStudentId(), Field: field, Code: code})
			}
			pt, ok := people[en.GetStudentId()]
			if !ok {
				bad("student", "not_participant")
				continue
			}
			comment := strings.TrimSpace(en.GetComment())
			valid := true
			if utf8.RuneCountInString(comment) > maxText {
				bad("comment", "too_long")
				valid = false
			}
			if v := en.TestsPercent; v != nil && (*v < 0 || *v > 100) {
				bad("tests_percent", "range")
				valid = false
			}
			if v := en.AssignmentsPercent; v != nil && (*v < 0 || *v > 100) {
				bad("assignments_percent", "range")
				valid = false
			}
			if v := en.RequiredPercent; v != nil && (*v < 0 || *v > 100) {
				bad("required_percent", "range")
				valid = false
			}
			if v := en.RetakePercent; v != nil && (*v < 0 || *v > 100) {
				bad("retake_percent", "range")
				valid = false
			}
			assessed, okA := dayOf(en.AssessedOn)
			retake, okR := dayOf(en.RetakeOn)
			switch {
			case !okA:
				bad("assessed_on", "invalid")
				valid = false
			case !okR:
				bad("retake_on", "invalid")
				valid = false
			case retake == "" && en.RetakePercent != nil:
				bad("retake_on", "missing")
				valid = false
			case retake != "" && assessed != "" && retake < assessed:
				bad("retake_on", "before_assessment")
				valid = false
			}
			next := saved{status: Completed, comment: comment, tests: en.TestsPercent, tasks: en.AssignmentsPercent,
				assessed: assessed, retake: retake, required: en.RequiredPercent, retakeP: en.RetakePercent}
			switch ratings, err := ratingsOf(pt.current, pt.goals, en.GoalLevels); {
			case errors.Is(err, errTooManyLevels):
				bad("goal_levels", "range")
				valid = false
			case err != nil:
				return err
			default:
				next.ratings = ratings
			}
			if !valid {
				continue
			}
			if en.GetStatus() == epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED {
				next.status = NotCompleted
			}
			c := change{student: en.GetStudentId(), enrolment: pt.enrolment, now: next}
			if pt.current != nil {
				if pt.current.same(next) {
					continue
				}
				c.was = pt.current.status
			}
			changes = append(changes, c)
		}
		if len(changes) > 0 && late && reason == "" {
			return status.Error(codes.FailedPrecondition, "closing_week_passed")
		}
		batch := notify.NewBatch(p.UserID, now)
		scopes := []string{events.ScopeOffice, events.ScopeTeachers}
		for _, c := range changes {
			lateReason := ""
			if late {
				lateReason = reason
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO module_completions (enrolment_id, status, comment, tests_percent, tasks_percent, late_reason, recorded_by, recorded_at,
				       assessed_on, required_percent, retake_on, retake_percent, goal_ratings)
				VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($6, ''), $7::uuid, $8, NULLIF($9, '')::date, $10, NULLIF($11, '')::date, $12, $13)
				ON CONFLICT (enrolment_id) DO UPDATE SET status = EXCLUDED.status, comment = EXCLUDED.comment, tests_percent = EXCLUDED.tests_percent,
				       tasks_percent = EXCLUDED.tasks_percent, late_reason = EXCLUDED.late_reason, recorded_by = EXCLUDED.recorded_by,
				       recorded_at = EXCLUDED.recorded_at, assessed_on = EXCLUDED.assessed_on, required_percent = EXCLUDED.required_percent,
				       retake_on = EXCLUDED.retake_on, retake_percent = EXCLUDED.retake_percent, goal_ratings = EXCLUDED.goal_ratings,
				       row_version = module_completions.row_version + 1`,
				c.enrolment, c.now.status, c.now.comment, c.now.tests, c.now.tasks, lateReason, p.UserID, now,
				c.now.assessed, c.now.required, c.now.retake, c.now.retakeP, c.now.ratings); err != nil {
				return err
			}
			if late {
				if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.CompletionRecordedLate,
					SubjectKind: audit.KindStudent, SubjectID: c.student, RelatedID: offering, Field: "CLOSING_WEEK_PASSED", After: f.title,
					Reason: reason, Override: true}); err != nil {
					return err
				}
			}
			circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), c.student)
			if err != nil {
				return err
			}
			kind := KindRecorded
			if c.was != "" {
				kind = KindChanged
			}
			// Params: Before the offering's title, After the new status, Message the status before ("" for a first recording).
			if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: c.student, RelatedID: offering,
				Params: notify.Params{Before: f.title, After: c.now.status, Message: c.was}}, circle...); err != nil {
				return err
			}
			for _, u := range circle {
				if sc := events.UserScope(u); !contains(scopes, sc) {
					scopes = append(scopes, sc)
				}
			}
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		if len(changes) > 0 {
			payload, err := proto.Marshal(&epochsv1.CompletionsChanged{OfferingId: offering})
			if err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: offering, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
				return err
			}
		}
		out.Saved = int32(len(changes))
		out.Completions, err = view(ctx, tx, p, now, offering, f)
		return err
	})
	if err != nil {
		return nil, s.done("recording the completions", err)
	}
	return out, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// errTooManyLevels is an entry that rates more goals than the sheet has.
var errTooManyLevels = errors.New("more levels than goals")

// ratingsOf is what the sheet stores of the learning goals. The text is copied once, when the sheet is first saved with goals (the
// module's goals of that day), and stays as it was after that, so a later edit of the module changes no saved sheet; the levels
// come from the entry. An entry without levels keeps the saved ratings; an existing sheet that holds none stays without.
func ratingsOf(current *saved, moduleGoals []string, levels []epochsv1.GoalLevel) ([]byte, error) {
	var goals []*epochsv1.GoalRating
	switch {
	case current != nil && len(current.ratings) > 0:
		var kept epochsv1.StoredGoalRatings
		if err := proto.Unmarshal(current.ratings, &kept); err != nil {
			return nil, err
		}
		goals = kept.Goals
	case current == nil || len(levels) > 0:
		goals = goalsOf(nil, moduleGoals)
	default:
		return nil, nil
	}
	if len(levels) > len(goals) {
		return nil, errTooManyLevels
	}
	if len(goals) == 0 {
		return nil, nil
	}
	if len(levels) > 0 {
		for i := range goals {
			goals[i].Level = epochsv1.GoalLevel_GOAL_LEVEL_UNSPECIFIED
			if i < len(levels) {
				goals[i].Level = levels[i]
			}
		}
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(&epochsv1.StoredGoalRatings{Goals: goals})
}
