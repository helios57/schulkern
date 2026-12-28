package plans

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The children a copy of offerings takes along (issue #559; REQ-CUST-ACAD-104; DATA-MODEL §4, "Children Taken Along With a Copy", the table of
// the states). Before the release they stand in taken_along, which nothing else of the epochs reads; the release enrols them as the office does,
// quiet for their families until the coach confirms the plan.

const (
	// KindTakenAlong tells a coach once per copy: related the epoch, Params.Before its number, After how many of her children come along, Subject
	// how many do not. No child is named.
	KindTakenAlong = "epochs.taken_along"
	// KindTakenDropped tells a coach once per release whose children did not come along after all: related the epoch, Before the title of the
	// offering, After how many.
	KindTakenDropped = "epochs.taken_dropped"

	// EpochCopyEventType is the live event of the copies and their children (scopes office and teachers): the epoch's ID alone.
	EpochCopyEventType = "schulkern.epochs.v1.EpochCopyChanged"
)

// The states and reasons of taken_along.
const (
	takenListed   = "LISTED"
	takenRemoved  = "REMOVED"
	takenDropped  = "DROPPED"
	takenEnrolled = "ENROLLED"

	notLeft      = "LEFT"
	notGrid      = "OTHER_GRID"
	notHalfDay   = "HALF_DAY"
	notGrade     = "GRADE"
	notClash     = "CLASH"
	notLevel     = "LEVEL"
	notSeries    = "SERIES"
	notConfirmed = "PLAN_CONFIRMED"
)

// verdict is whether a child comes along: reason is empty, or why not; for HALF_DAY with the half-day.
type verdict struct {
	reason    string
	weekday   int
	afternoon bool
}

// checker asks for the children of drafts of one epoch whether they come along, through the questions everybody else asks. The day is today, or
// the first day of the epoch when that is later.
type checker struct {
	s     *Service
	tx    pgx.Tx
	now   time.Time
	epoch catalog.Epoch
	day   time.Time
	parts settings.Parts
	off   []span
	// held are the modules of a child in the epoch: those of her plan, and those taken along so far.
	held map[string][]choice
}

func (s *Service) newChecker(ctx context.Context, tx pgx.Tx, now time.Time, epochID string) (*checker, error) {
	c := &checker{s: s, tx: tx, now: now, held: map[string][]choice{}}
	var err error
	if c.epoch, err = catalog.Find(ctx, tx, epochID); err != nil {
		return nil, err
	}
	c.day = catalog.Day(now)
	if c.day.Before(c.epoch.First) {
		c.day = c.epoch.First
	}
	if c.day.After(c.epoch.Last) {
		c.day = c.epoch.Last
	}
	if c.parts, err = settings.ReadParts(ctx, tx); err != nil {
		return nil, err
	}
	c.off, err = holidays(ctx, tx)
	return c, err
}

// check judges the children for one offering. listed counts what other drafts of the epoch take along as a module at that time too; a child who
// comes along holds the offering for the next question.
func (c *checker) check(ctx context.Context, offeringID string, students []string, listed bool) (map[string]verdict, error) {
	out := make(map[string]verdict, len(students))
	if len(students) == 0 {
		return out, nil
	}
	day := c.day.Format(time.DateOnly)
	var module string
	var whole, graded bool
	if err := c.tx.QueryRow(ctx, `
		SELECT o.module_id::text, coalesce(s.whole_year, false), EXISTS (SELECT 1 FROM module_rules r WHERE r.module_id = o.module_id AND r.kind = 'GRADE_RANGE')
		FROM module_offerings o LEFT JOIN offering_series s ON s.series_id = o.series_id WHERE o.offering_id = $1::uuid`, offeringID).Scan(&module, &whole, &graded); err != nil {
		return nil, err
	}
	me, err := choiceOf(ctx, c.tx, offeringID)
	if err != nil {
		return nil, err
	}
	rows, err := c.tx.Query(ctx, `
		SELECT st.student_id::text, a.student_id IS NOT NULL, coalesce(pl.state = 'CONFIRMED', false), coalesce(pl.plan_id::text, ''),
		       g.level_id IS NOT NULL OR EXISTS (SELECT 1 FROM level_enrolment_rules r WHERE r.copy_enrolments
		                                         AND r.level_id = student_level_id(st.student_id, $3::date, lower(e.active_period))),
		       student_sees_offering(st.student_id, o.offering_id, $4::date) AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = st.student_id)
		FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id JOIN time_grids g ON g.time_grid_id = o.grid_id
		JOIN students st ON st.student_id = ANY($2::uuid[])
		LEFT JOIN LATERAL (SELECT x.student_id FROM attending_stays($4::date) x WHERE x.student_id = st.student_id AND x.period @> $3::date LIMIT 1) a ON true
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = o.epoch_id
		WHERE o.offering_id = $1::uuid`, offeringID, students, day, catalog.Day(c.now).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	plans := map[string]string{}
	var id, plan string
	var there, confirmed, level, sees bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &there, &confirmed, &plan, &level, &sees}, func() error {
		plans[id] = plan
		v := verdict{}
		switch {
		case whole:
			v.reason = notSeries
		case !there:
			v.reason = notLeft
		case confirmed:
			v.reason = notConfirmed
		case !level:
			v.reason = notLevel
		case !sees:
			v.reason = notGrid
		}
		out[id] = v
		return nil
	}); err != nil {
		return nil, err
	}
	end := c.epoch.Last.AddDate(0, 0, 1)
	known, err := c.s.halfDays.Attended(ctx, c.tx, students, c.day, end)
	if err != nil {
		return nil, err
	}
	for _, id := range students {
		v, ok := out[id]
		if !ok || v.reason != "" {
			continue
		}
		if v, err = c.fits(ctx, id, plans[id], module, graded, me, known[id], end, listed); err != nil {
			return nil, err
		}
		if out[id] = v; v.reason == "" {
			c.held[id] = append(c.held[id], me)
		}
	}
	return out, nil
}

// fits judges the grade, the half-day and the time of a child who is at the school and sees the offering.
func (c *checker) fits(ctx context.Context, student, plan, module string, graded bool, me choice, known []halfdays.Period, end time.Time, listed bool) (verdict, error) {
	if graded {
		rules, err := rulesFor(ctx, c.tx, student, module, c.epoch, c.day)
		if err != nil {
			return verdict{}, err
		}
		if slices.ContainsFunc(rules, func(r *epochsv1.RuleCheck) bool {
			return r.GetRule().GetKind() == epochsv1.RuleKind_RULE_KIND_GRADE_RANGE && !r.GetMet()
		}) {
			return verdict{reason: notGrade}, nil
		}
	}
	if me.weekday != 0 && me.starts != "" {
		b := block{weekday: me.weekday, starts: me.starts, ends: me.ends}
		if days := missed(b, c.parts, c.day, end, known, c.off).Days(); len(days) > 0 {
			return verdict{reason: notHalfDay, weekday: days[0].Weekday, afternoon: days[0].Afternoon}, nil
		}
	}
	held, read := c.held[student]
	if !read {
		if plan != "" {
			all, err := readChoices(ctx, c.tx, plan, false)
			if err != nil {
				return verdict{}, err
			}
			held = slices.DeleteFunc(all, func(x choice) bool { return x.status == Rejected })
		}
		if listed {
			rows, err := c.tx.Query(ctx, `SELECT t.offering_id::text FROM taken_along t JOIN module_offerings o ON o.offering_id = t.offering_id
				WHERE t.student_id = $1::uuid AND t.state = 'LISTED' AND o.epoch_id = $2::uuid AND o.status = 'DRAFT'`, student, c.epoch.ID)
			if err != nil {
				return verdict{}, err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return verdict{}, err
			}
			for _, id := range ids {
				other, err := choiceOf(ctx, c.tx, id)
				if err != nil {
					return verdict{}, err
				}
				held = append(held, other)
			}
		}
		c.held[student] = held
	}
	if slices.ContainsFunc(held, me.takes) {
		return verdict{reason: notClash}, nil
	}
	return verdict{}, nil
}

// countedAlong is how many children of a coach come along, and how many do not.
type countedAlong struct{ taken, not int }

// tellCoaches tells each coach once, never the actor: how many of her children come along (or, at a release, do not).
func (s *Service) tellCoaches(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, epochID, before string, of map[string]*countedAlong) error {
	coaches := make([]string, 0, len(of))
	for c := range of {
		coaches = append(coaches, c)
	}
	slices.Sort(coaches)
	b := notify.NewBatch(actor, now)
	for _, c := range coaches {
		prm := notify.Params{Before: before, After: strconv.Itoa(of[c].taken), Subject: strconv.Itoa(of[c].not)}
		if kind == KindTakenDropped {
			prm = notify.Params{Before: before, After: strconv.Itoa(of[c].not)}
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: c, RelatedID: epochID, Params: prm}, c); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// count adds a child to the numbers of her coach, as far as the coach finds her in the list (GetTakenAlong): not her own child, nor one a pickup
// restriction keeps from her. One without a coach stands in the list alone.
func (s *Service) count(ctx context.Context, tx pgx.Tx, now time.Time, of map[string]*countedAlong, student string, taken bool) error {
	coach, err := coachOf(ctx, tx, student, now)
	if err != nil || coach == "" {
		return err
	}
	if unlisted, err := unlistedFor(ctx, tx, now, coach); err != nil || unlisted[student] {
		return err
	}
	if of[coach] == nil {
		of[coach] = &countedAlong{}
	}
	if taken {
		of[coach].taken++
	} else {
		of[coach].not++
	}
	return nil
}

// unlistedFor are the children the list leaves out for a member of the staff.
func unlistedFor(ctx context.Context, tx pgx.Tx, now time.Time, user string) (map[string]bool, error) {
	out, err := people.OwnChildren(ctx, tx, catalog.Day(now), user)
	if err != nil {
		return nil, err
	}
	kept, err := people.RestrictedFor(ctx, tx, people.Days{From: catalog.Day(now)}, user)
	maps.Copy(out, kept)
	return out, err
}

// TakeAlong lists the children of the sources beside the drafts copied from them (offerings.Places): the confirmed enrolments, without trials, of
// every offering whose level copies enrolments. Each coach is told once. The numbers are those of the list the person reads afterwards: without the
// children it leaves out for her.
func (s *Service) TakeAlong(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, epochID string, copied []offerings.Copied) (taken, not int, err error) {
	c, err := s.newChecker(ctx, tx, now, epochID)
	if err != nil {
		return 0, 0, err
	}
	if current, err := inCurrentYear(ctx, tx, now, c.epoch); err != nil {
		return 0, 0, err
	} else if !current {
		return 0, 0, status.Error(codes.FailedPrecondition, "other_year")
	}
	unlisted, err := unlistedFor(ctx, tx, now, p.UserID)
	if err != nil {
		return 0, 0, err
	}
	coaches := map[string]*countedAlong{}
	for _, x := range copied {
		// The children of a whole-year series are in every epoch of it already: they are not taken along a second time.
		rows, err := tx.Query(ctx, `
			SELECT pl.student_id::text FROM module_offerings o JOIN enrolments en ON en.offering_id = o.offering_id JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN students st ON st.student_id = pl.student_id
			WHERE o.offering_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.trial AND grid_copies_enrolments(o.grid_id)
			  AND NOT EXISTS (SELECT 1 FROM offering_series se JOIN module_offerings m ON m.series_id = se.series_id
			                  WHERE se.series_id = o.series_id AND se.whole_year AND m.epoch_id = $2::uuid AND m.status <> 'CANCELLED')
			ORDER BY st.last_name, st.first_name, st.student_id`, x.From, epochID)
		if err != nil {
			return 0, 0, err
		}
		students, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return 0, 0, err
		}
		verdicts, err := c.check(ctx, x.To, students, true)
		if err != nil {
			return 0, 0, err
		}
		for _, id := range students {
			v := verdicts[id]
			if err := setTaken(ctx, tx, now, p.UserID, x.To, id, takenListed, v); err != nil {
				return 0, 0, err
			}
			switch {
			case unlisted[id]:
			case v.reason == "":
				taken++
			default:
				not++
			}
			if err := s.count(ctx, tx, now, coaches, id, v.reason == ""); err != nil {
				return 0, 0, err
			}
		}
	}
	if err := s.tellCoaches(ctx, tx, now, p.UserID, KindTakenAlong, epochID, strconv.Itoa(c.epoch.Number), coaches); err != nil {
		return 0, 0, err
	}
	return taken, not, copyChanged(ctx, tx, now, epochID)
}

// setTaken writes the row of a child: the state, or DROPPED with why not.
func setTaken(ctx context.Context, tx pgx.Tx, now time.Time, by, offeringID, student, state string, v verdict) error {
	var weekday, afternoon any
	if v.reason != "" {
		state = takenDropped
	}
	if v.weekday != 0 {
		weekday, afternoon = v.weekday, v.afternoon
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO taken_along (offering_id, student_id, state, reason, weekday, afternoon, changed_by, changed_at)
		VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, ''), $5, $6, $7::uuid, $8)
		ON CONFLICT (offering_id, student_id) DO UPDATE SET state = EXCLUDED.state, reason = EXCLUDED.reason, weekday = EXCLUDED.weekday,
		       afternoon = EXCLUDED.afternoon, changed_by = EXCLUDED.changed_by, changed_at = EXCLUDED.changed_at`,
		offeringID, student, state, v.reason, weekday, afternoon, by, now)
	return err
}

// copyChanged sends the live event of the copies and their children to the staff; an empty epoch stands for the named persons.
func copyChanged(ctx context.Context, tx pgx.Tx, now time.Time, epochID string) error {
	// A message of one string always marshals.
	payload, _ := proto.Marshal(&epochsv1.EpochCopyChanged{EpochId: epochID})
	entity := epochID
	if entity == "" {
		entity = audit.SchoolID
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers}, Type: EpochCopyEventType, EntityID: entity,
		RowVersion: now.UnixMicro(), Payload: payload})
}

// lockTaken lets the changes of the children of one draft, and its release, run one after the other.
func lockTaken(ctx context.Context, tx pgx.Tx, offeringID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('taken:' || $1::uuid::text))`, offeringID)
	return err
}

// LockTaken locks the plans of the children a draft takes along before the draft itself is locked (offerings.Places; the lock order of lock.go).
func (s *Service) LockTaken(ctx context.Context, tx pgx.Tx, offeringID string) error {
	if err := lockTaken(ctx, tx, offeringID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		SELECT 1 FROM epoch_plans pl JOIN module_offerings o ON o.epoch_id = pl.epoch_id AND o.offering_id = $1::uuid
		JOIN taken_along t ON t.offering_id = o.offering_id AND t.student_id = pl.student_id AND t.state = 'LISTED'
		ORDER BY pl.student_id FOR UPDATE OF pl`, offeringID)
	return err
}

// EnrolTaken enrols the children of a draft that the transaction has just released (offerings.Places). Each is checked again; who does not come
// along any more is dropped, and her coach is told how many. The others are enrolled as the office enrols several students, without a word to
// anybody: they are quiet until the coach confirms the plan. An enrolment with a warning needs the reason of the release: without one the
// children concerned are held and nothing may stay written.
func (s *Service) EnrolTaken(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, offeringID, reason string) (out offerings.TakenResult, err error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text FROM taken_along WHERE offering_id = $1::uuid AND state = 'LISTED' ORDER BY student_id`, offeringID)
	if err != nil {
		return out, err
	}
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(students) == 0 {
		return out, err
	}
	var epochID, title string
	if err := tx.QueryRow(ctx, `SELECT o.epoch_id::text, m.title || coalesce(' · ' || o.group_label, '') FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid`, offeringID).Scan(&epochID, &title); err != nil {
		return out, err
	}
	c, err := s.newChecker(ctx, tx, now, epochID)
	if err != nil {
		return out, err
	}
	verdicts, err := c.check(ctx, offeringID, students, false)
	if err != nil {
		return out, err
	}
	var come []string
	for _, id := range students {
		if verdicts[id].reason == "" {
			come = append(come, id)
		}
	}
	a := &AdminService{s: s}
	results := map[string]*epochsv1.StudentEnrolResult{}
	if len(come) > 0 {
		var preview, run epochsv1.EnrolStudentsResponse
		if err := a.enrolRun(ctx, tx, p, now, offeringID, come, reason, runMode{preview: true, quiet: true}, &preview); err != nil && !errors.Is(err, errPreview) {
			return out, err
		}
		if reason == "" {
			kept := people.KeptBack(ctx)
			own, err := people.OwnChildren(ctx, tx, catalog.Day(now), p.UserID)
			if err != nil {
				return out, err
			}
			for _, r := range preview.Results {
				if len(r.Warnings) == 0 {
					continue
				}
				w := &epochsv1.TakenWarning{Warnings: r.Warnings}
				if !slices.Contains(kept, r.StudentId) && !own[r.StudentId] {
					w.Name = r.Name
				}
				out.Held = append(out.Held, w)
			}
			if len(out.Held) > 0 {
				return out, nil
			}
		}
		if err := a.enrolRun(ctx, tx, p, now, offeringID, come, reason, runMode{quiet: true}, &run); err != nil {
			return out, err
		}
		for _, r := range run.Results {
			results[r.StudentId] = r
		}
	}
	coaches := map[string]*countedAlong{}
	for _, id := range students {
		v := verdicts[id]
		if r := results[id]; r != nil && v.reason == "" {
			switch r.Skipped {
			case SkipNotEnrolled, SkipOtherYear:
				v.reason = notLeft
			case SkipOtherGrid, SkipLockedGrid:
				v.reason = notGrid
			}
		}
		if err := setTaken(ctx, tx, now, p.UserID, offeringID, id, takenEnrolled, v); err != nil {
			return out, err
		}
		if v.reason != "" {
			out.Dropped++
			if err := s.count(ctx, tx, now, coaches, id, false); err != nil {
				return out, err
			}
			continue
		}
		out.Enrolled++
		// Her plan changed for the staff alone; the family hears when the coach confirms it.
		coach, err := coachOf(ctx, tx, id, now)
		if err != nil {
			return out, err
		}
		scopes := []string{events.ScopeOffice}
		if coach != "" {
			scopes = append(scopes, events.UserScope(coach))
		}
		if err := planChanged(ctx, tx, now, scopes, id); err != nil {
			return out, err
		}
	}
	if err := s.tellCoaches(ctx, tx, now, p.UserID, KindTakenDropped, epochID, title, coaches); err != nil {
		return out, err
	}
	return out, copyChanged(ctx, tx, now, epochID)
}

// isQuiet tells whether the enrolment of the student in the offering came with a copy and her family does not see it yet.
func isQuiet(ctx context.Context, tx pgx.Tx, student, offering string) (quiet bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid AND en.quiet)`, student, offering).Scan(&quiet)
	return quiet, err
}

// stillQuiet is what becomes of quiet when a statement on enrolments enrols a student in an offering she has a row for: a row that is cancelled or was
// rejected is taken up for a new enrolment, which her family sees; one that still runs stays what it was. The undo of a removal puts the row back as it
// was and does not ask.
const stillQuiet = `(enrolments.quiet AND enrolments.status NOT IN ('CANCELLED', 'REJECTED'))`

// planOpen is a part of quiet when an undo brings an enrolment back: in a plan the coach confirmed meanwhile the family sees every module.
const planOpen = `NOT EXISTS (SELECT 1 FROM epoch_plans pl WHERE pl.plan_id = enrolments.plan_id AND pl.state = 'CONFIRMED')`

// acceptClashes keeps what the coach accepts by confirming a plan although something in it is at the time of an enrolment that came with a copy: the
// warning, as with any clash she accepts, and that it was she.
func acceptClashes(ctx context.Context, tx pgx.Tx, now time.Time, by, student, planID string, plan *epochsv1.Plan) error {
	for _, en := range plan.Enrolments {
		if len(en.ClashesWith) == 0 {
			continue
		}
		accepted, err := acceptedNow(ctx, tx, now, student, planID, en.Id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET warnings = CASE WHEN $4 = ANY(warnings) THEN warnings ELSE warnings || $4::text END, accepted_causes = $5,
			       decided_by = $2::uuid, decided_at = $3, updated_at = $3, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid AND status <> 'PENDING'`, en.Id, by, now, WarnClash, accepted); err != nil {
			return err
		}
	}
	return nil
}
