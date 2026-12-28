// Package completions serves schulkern.epochs.v1.CompletionService (slice 2F.1, changed in 2F.9; REQ-CUST-ACAD-018; UJ-16.E6, E7, S50,
// S51, UJ-02.E9): the completion sheet of each participant of an offering with one of six statuses, a comment, the percents of the
// tests and the assignments and any number of upgrades, recorded by the offering's teachers and the school admin as each value is
// entered. A participant without a row is *Offen*. A late entry is normal: it needs no reason, and saving tells nobody; only
// *Bitte abmelden* sends one notice to the student's coach (and her deputy), and the entry that completes a student's epoch the one
// notice of the epoch (package evaluation, slice 2F.10).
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
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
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
	pool catalog.Conn
	// db is what the reads use: the pool, or a database that fails in a test.
	db    catalog.DB
	clock clock.Clock
	log   *slog.Logger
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
	return dbfail.Internal(s.log, "completions", what, err)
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
		CanRecord: admin || f.teaches, ReadOnly: !admin && !f.teaches}
	if f.pass != nil {
		v := int32(*f.pass)
		out.PassPercent = &v
	}
	found, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, en.individual_goals, mc.enrolment_id IS NOT NULL,
		       st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), coalesce(mc.status, ''), coalesce(mc.comment, ''),
		       mc.tests_percent, mc.tasks_percent,
		       coalesce(u.first_name || ' ' || u.last_name, ''), mc.recorded_at, coalesce(mc.row_version, 0),
		       mc.assessed_on, mc.required_percent, `+upgradeCols+`, mc.goal_ratings, sr.payload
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
		offering, dateText(evaluation.DayIn(e, now)))
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(found, func(r pgx.CollectableRow) (*epochsv1.CompletionRow, error) {
		var row epochsv1.CompletionRow
		var st string
		var tests, tasks, required *int16
		var at, assessed *time.Time
		var stored, reflected []byte
		var own []string
		var recorded bool
		sh := sheet{}
		if err := r.Scan(&row.EnrolmentId, &own, &recorded, &row.StudentId, &row.Name, &row.ClassName, &st, &row.Comment, &tests, &tasks, &row.RecordedByName, &at, &row.RowVersion,
			&assessed, &required, &sh.raw, &sh.has, &sh.retakeOn, &sh.retakePct, &stored, &reflected); err != nil {
			return nil, err
		}
		sh.status = st
		if required != nil {
			v := int32(*required)
			row.RequiredPercent = &v
		}
		if assessed != nil {
			row.AssessedOn = localDate(*assessed)
		}
		goals := f.goals
		if own != nil {
			goals = own
		}
		row.Individual, row.GoalsOpen = own != nil, !recorded
		row.Goals = goalsOf(stored, goals)
		applySelf(row.Goals, reflected)
		shown, ups, err := sh.read()
		if err != nil {
			return nil, err
		}
		row.Status, row.Upgrades = statusOf(shown), ups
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
	if err != nil {
		return nil, err
	}
	// A participant on a feedback level has no sheet (slice 2F.12; REQ-CUST-ACAD-051): she is in the tab *Rückmeldung*.
	students := make([]string, len(all))
	for i, r := range all {
		students[i] = r.StudentId
	}
	modes, err := evaluation.ModesIn(ctx, db, now, e, students...)
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		if !modes.Feedback(r.StudentId) {
			out.Rows = append(out.Rows, r)
		}
	}
	return out, nil
}

// refuseFeedbackLevel answers FAILED_PRECONDITION "feedback_level" when one of the students gets a feedback in the epoch instead of a
// completion.
func refuseFeedbackLevel(ctx context.Context, db catalog.DB, now time.Time, epochID string, students ...string) error {
	e, err := catalog.Find(ctx, db, epochID)
	if err != nil {
		return err
	}
	modes, err := evaluation.ModesIn(ctx, db, now, e, students...)
	if err != nil {
		return err
	}
	for _, s := range students {
		if modes.Feedback(s) {
			return status.Error(codes.FailedPrecondition, "feedback_level")
		}
	}
	return nil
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
	if err := refuseFeedbackLevel(ctx, s.db, s.clock.Now(), f.epochID, req.GetStudentId()); err != nil {
		return nil, s.done("reading the evaluation of a student", err)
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
			if err := people.AskAgain(ctx, tx); err != nil {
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

// saved is what a participant's completion holds, in the form the screens use (a sheet of the previous binary mapped by sheet.read).
type saved struct {
	status, comment string
	tests, tasks    *int32
	// The sheet: the date as text ("" for none), the percents, the upgrades and the ratings as stored.
	assessed string
	required *int32
	upgrades []*epochsv1.Upgrade
	ratings  []byte
}

func equalPercent(a, b *int32) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func (a saved) same(b saved) bool {
	if a.status != b.status || a.comment != b.comment || !equalPercent(a.tests, b.tests) || !equalPercent(a.tasks, b.tasks) ||
		a.assessed != b.assessed || !equalPercent(a.required, b.required) || !bytes.Equal(a.ratings, b.ratings) || len(a.upgrades) != len(b.upgrades) {
		return false
	}
	for i := range a.upgrades {
		if !proto.Equal(a.upgrades[i], b.upgrades[i]) {
			return false
		}
	}
	return true
}

// participant is one confirmed, non-trial participant of the offering with what is saved of her sheet.
type participant struct {
	enrolment, plan string
	goals           []string
	current         *saved
	// version is that of the saved sheet, 0 for none.
	version int64
}

// participants reads the participants of the offering by student, with their saved sheets (nil for none).
func participants(ctx context.Context, tx pgx.Tx, offering string) (map[string]participant, error) {
	people := map[string]participant{}
	found, err := tx.Query(ctx, `
		SELECT pl.student_id::text, en.enrolment_id::text, pl.plan_id::text, coalesce(mc.status, ''), coalesce(mc.comment, ''), mc.tests_percent, mc.tasks_percent,
		       coalesce(mc.assessed_on::text, ''), mc.required_percent, `+upgradeCols+`, mc.goal_ratings, coalesce(en.individual_goals, m.learning_goals),
		       coalesce(mc.row_version, 0)
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.trial`, offering)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	for found.Next() {
		var student, enrolment, plan string
		var cur saved
		var goals []string
		var version int64
		var tests, tasks, required *int16
		sh := sheet{}
		if err := found.Scan(&student, &enrolment, &plan, &sh.status, &cur.comment, &tests, &tasks, &cur.assessed, &required,
			&sh.raw, &sh.has, &sh.retakeOn, &sh.retakePct, &cur.ratings, &goals, &version); err != nil {
			return nil, err
		}
		var err error
		if cur.status, cur.upgrades, err = sh.read(); err != nil {
			return nil, err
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
		pt := participant{enrolment: enrolment, plan: plan, goals: goals, version: version}
		if cur.status != "" {
			pt.current = &cur
		}
		people[student] = pt
	}
	return people, found.Err()
}

// percentOK tells whether a percent is unset or inside 0–100.
func percentOK(v *int32) bool { return v == nil || (*v >= 0 && *v <= 100) }

// upgradesOf checks the upgrades of an entry against the assessment date of the sheet. An upgrade with an error is not saved: the
// one saved at its position stays, and without one it is left out; the errors name its position.
func upgradesOf(list []*epochsv1.Upgrade, assessed string, current []*epochsv1.Upgrade, bad func(field, code string, index int)) []*epochsv1.Upgrade {
	if len(list) > maxUpgrades {
		bad("upgrades", "too_many", 0)
		return current
	}
	out := make([]*epochsv1.Upgrade, 0, len(list))
	for i, u := range list {
		on, okDate := dayOf(u.GetOn())
		okPercent := percentOK(u.Percent)
		before := okDate && on != "" && assessed != "" && on < assessed
		switch {
		case !okDate:
			bad("upgrade_on", "invalid", i)
		case before:
			bad("upgrade_on", "before_assessment", i)
		}
		if !okPercent {
			bad("upgrade_percent", "range", i)
		}
		switch {
		case okDate && !before && okPercent:
			out = append(out, &epochsv1.Upgrade{On: u.GetOn(), Percent: u.Percent})
		case i < len(current):
			out = append(out, current[i])
		}
	}
	return out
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
		if _, ok := storedStatus(e.GetStatus()); ok == e.GetClear() || (e.GetClear() && e.GetStatus() != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED) {
			return nil, status.Error(codes.InvalidArgument, "status")
		}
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
		// The plans of the students first, in the order of their IDs (lock.go of plans): of two entries that complete a student's epoch
		// at the same moment the second one sees the first (slice 2F.10), and no removal runs in between.
		ids := make([]string, 0, len(entries))
		for id := range seen {
			ids = append(ids, id)
		}
		if _, err := tx.Exec(ctx, `
			SELECT 1 FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id
			WHERE en.offering_id = $1::uuid AND pl.student_id = ANY($2::uuid[]) ORDER BY pl.plan_id FOR UPDATE OF pl`, offering, ids); err != nil {
			return err
		}
		people, err := participants(ctx, tx, offering)
		if err != nil {
			return err
		}
		if err := refuseFeedbackLevel(ctx, tx, now, f.epochID, ids...); err != nil {
			return err
		}
		type change struct {
			student, enrolment, plan, was string
			now                           saved
			raw                           []byte
			// clear takes the sheet back: its row goes, and the participant is open again.
			clear bool
		}
		var changes []change
		for _, en := range entries {
			student, errs := en.GetStudentId(), len(out.Errors)
			bad := func(field, code string, index int) {
				out.Errors = append(out.Errors, &epochsv1.CompletionEntryError{StudentId: student, Field: field, Code: code, Index: int32(index)})
			}
			pt, ok := people[student]
			if !ok {
				bad("student", "not_participant", 0)
				continue
			}
			stale := en.RowVersion != nil && en.GetRowVersion() != pt.version
			if en.GetClear() {
				switch {
				case pt.current == nil:
				case stale:
					bad("sheet", "stale", 0)
				default:
					changes = append(changes, change{student: student, enrolment: pt.enrolment, plan: pt.plan, clear: true})
				}
				continue
			}
			// A value with an error is not saved: the one saved before stays, and the other values of the entry are saved.
			before := saved{}
			if pt.current != nil {
				before = *pt.current
			}
			name, _ := storedStatus(en.GetStatus())
			next := saved{status: name, comment: strings.TrimSpace(en.GetComment()), tests: en.TestsPercent, tasks: en.AssignmentsPercent,
				required: en.RequiredPercent}
			if utf8.RuneCountInString(next.comment) > maxText {
				bad("comment", "too_long", 0)
				next.comment = before.comment
			}
			for _, v := range []struct {
				field string
				value **int32
				saved *int32
			}{{"tests_percent", &next.tests, before.tests}, {"assignments_percent", &next.tasks, before.tasks},
				{"required_percent", &next.required, before.required}} {
				if !percentOK(*v.value) {
					bad(v.field, "range", 0)
					*v.value = v.saved
				}
			}
			assessed, okA := dayOf(en.AssessedOn)
			if !okA {
				bad("assessed_on", "invalid", 0)
				assessed = before.assessed
			}
			next.assessed = assessed
			next.upgrades = upgradesOf(en.GetUpgrades(), assessed, before.upgrades, bad)
			switch ratings, err := ratingsOf(pt.current, pt.goals, en.GoalLevels); {
			case errors.Is(err, errTooManyLevels):
				// The ratings are not saved; the goals are still copied with the first save, and a saved sheet keeps its ratings.
				bad("goal_levels", "range", 0)
				if next.ratings, err = ratingsOf(pt.current, pt.goals, nil); err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				next.ratings = ratings
			}
			if pt.current != nil && pt.current.same(next) {
				continue
			}
			if stale {
				// Another person saved the sheet since this row was opened: nothing of the entry is saved, the other entries are.
				out.Errors = out.Errors[:errs]
				bad("sheet", "stale", 0)
				continue
			}
			raw, err := marshalUpgrades(next.upgrades)
			if err != nil {
				return err
			}
			c := change{student: student, enrolment: pt.enrolment, plan: pt.plan, now: next, raw: raw}
			if pt.current != nil {
				c.was = pt.current.status
			}
			changes = append(changes, c)
		}
		batch := notify.NewBatch(p.UserID, now)
		scopes := []string{events.ScopeOffice, events.ScopeTeachers}
		for _, c := range changes {
			// The second attempt columns and late_reason of a sheet of the previous binary stay as they are; upgrades is the truth now. A new
			// sheet starts with a version of its own, so one that is taken back and written again never looks like the first one.
			if c.clear {
				if _, err := tx.Exec(ctx, `DELETE FROM module_completions WHERE enrolment_id = $1::uuid`, c.enrolment); err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `
				INSERT INTO module_completions (enrolment_id, status, comment, tests_percent, tasks_percent, recorded_by, recorded_at,
				       assessed_on, required_percent, upgrades, goal_ratings, row_version)
				VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid, $7, NULLIF($8, '')::date, $9, $10, $11, $12)
				ON CONFLICT (enrolment_id) DO UPDATE SET status = EXCLUDED.status, comment = EXCLUDED.comment, tests_percent = EXCLUDED.tests_percent,
				       tasks_percent = EXCLUDED.tasks_percent, recorded_by = EXCLUDED.recorded_by, recorded_at = EXCLUDED.recorded_at,
				       assessed_on = EXCLUDED.assessed_on, required_percent = EXCLUDED.required_percent, upgrades = EXCLUDED.upgrades,
				       goal_ratings = EXCLUDED.goal_ratings, row_version = module_completions.row_version + 1`,
				c.enrolment, c.now.status, c.now.comment, c.now.tests, c.now.tasks, p.UserID, now,
				c.now.assessed, c.now.required, c.raw, c.now.ratings, now.UnixMicro()); err != nil {
				return err
			}
			circle, err := catalog.EnrolledCircle(ctx, tx, catalog.Day(now), c.student, offering)
			if err != nil {
				return err
			}
			for _, u := range circle {
				if sc := events.UserScope(u); !contains(scopes, sc) {
					scopes = append(scopes, sc)
				}
			}
			if c.now.status == RemovalRequested && c.was != RemovalRequested {
				if err := s.askRemoval(ctx, tx, batch, p, now, c.student, offering, f.epochID, f.title, c.now.comment); err != nil {
					return err
				}
			}
		}
		// An entry that completes the epoch of a student tells her and her coach once (slice 2F.10); a single entry tells nobody.
		for _, c := range changes {
			if err := evaluation.Settle(ctx, tx, batch, now, c.plan); err != nil {
				return err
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
	if kept, named := people.Again(ctx); named && out.Completions != nil {
		if out.Completions, err = s.savedView(kept, p, req.GetOfferingId()); err != nil {
			return nil, s.done("recording the completions", err)
		}
	}
	return out, nil
}

// savedView reads the completions of an offering once more, for an answer without the children who are kept from the caller (people.Again).
func (s *Service) savedView(ctx context.Context, p session.Principal, offering string) (*epochsv1.GetCompletionsResponse, error) {
	f, err := facts(ctx, s.db, p, offering)
	if err != nil {
		return nil, err
	}
	return view(ctx, s.db, p, s.clock.Now(), offering, f)
}

// askRemoval tells the student's coach (catalog.CoachFor: in the summer the one at the end of the school year) and her deputy of the day at this student that a teacher asks to take the student out of the module
// (*Bitte abmelden*, slice 2F.9; UJ-16.S50); never the person who set the status. The family is not told: it hears of the removal
// when the coach acts. The to-do *Abmelden* of the coach follows from the saved status.
func (s *Service) askRemoval(ctx context.Context, tx pgx.Tx, batch *notify.Batch, p session.Principal, now time.Time, student, offering, epoch, title, comment string) error {
	var teacher string
	coach, err := catalog.CoachFor(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	deputy, err := people.DeputyFor(ctx, tx, catalog.Day(now), coach, student)
	if err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&teacher); err != nil {
		return err
	}
	var to []string
	for _, u := range []string{coach, deputy} {
		if u != "" && !contains(to, u) {
			to = append(to, u)
		}
	}
	if len(to) == 0 {
		return nil
	}
	_, err = batch.Add(ctx, tx, notify.Notice{Kind: KindRemovalRequested, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offering,
		Params: notify.Params{Before: title, After: epoch, Subject: teacher, Message: comment}}, to...)
	return err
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
