// Package covers keeps the decisions about usual offerings on the days of a special day (offering_covers; REQ-CUST-ACAD-114): dropped, held by somebody
// else, or kept. It alone writes them, and Settle alone says whether one still fits: once, in the last step of the transaction of a change, against what the
// whole transaction leaves. A change of one thing settles as its last step (a special day, its offerings, the times of a grid, the days of an epoch, a
// substitute who is no teacher any more). Usual offerings change several at once and in steps, so the one function that announces a change (offerings.changed)
// only notes it (Follow), and the end of the command, or of the hand-over after its last unit, settles (Finish).
//
// The lock order: the usual offerings, then the special days, each in the order of their IDs.
package covers

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the live event of a change of a special day (scopes: the office and the teachers, the whole school for a released one).
const EventType = "schulkern.epochs.v1.SpecialDaysChanged"

// The notices of a decision: about a child whose usual offering is dropped on a day, or takes place after all; and about the reader's own account, who
// stands in for whom.
const (
	KindDropped = "epochs.special_dropped"
	KindCover   = "epochs.special_cover"
	// KindOpen: whoever stood in has left, and the school admin decides again.
	KindOpen = "epochs.special_open"
)

// The decisions.
const (
	Dropped    = "DROPPED"
	Substitute = "SUBSTITUTE"
	Kept       = "KEPT"
)

// What a notice says of a decision (Params.After).
const (
	Gone       = "gone"
	On         = "on"
	ToldKept   = "kept"
	ToldUnkept = "unkept"
)

// Day is a special day.
type Day struct {
	ID, Epoch   string
	First, Last time.Time
	Released    bool
}

// Cover is a decision about an offering of the epoch on a day.
type Cover struct {
	Special, Decision, Substitute string
	offering, title, name         string
	day                           time.Time
	// starts and ends are the time it had when it was last told, "" for none.
	starts, ends string
	teachers     []string
	// lesson: the offering still has a lesson on the day. students are the children it goes on for.
	lesson bool
	// left: who stands in is no teacher of the school any more on the day, or her account is locked.
	left     bool
	students []string
}

func all[T any](ctx context.Context, db catalog.DB, scan func(pgx.CollectableRow) (T, error), sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// Changed tells the open pages that something of a special day is another now: the event says nothing but that.
func Changed(ctx context.Context, db catalog.DB, now time.Time, d Day) error {
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	if d.Released {
		scopes = append(scopes, events.ScopeSchool)
	}
	return events.Append(ctx, db, now, events.New{Scopes: scopes, Type: EventType, EntityID: d.ID})
}

// TeachesSQL: the account u is one of a teacher on the day c.day.
var TeachesSQL = fmt.Sprintf(`roles_at(u.user_id, u.roles, (c.day + time '12:00') AT TIME ZONE 'Europe/Zurich') & %d <> 0`, authz.RoleTeacher)

var selectCovers = `
	SELECT c.special_day_id::text, c.decision, coalesce(c.substitute_id::text, ''), c.offering_id::text, l.title, coalesce(u.first_name || ' ' || u.last_name, ''), c.day,
	       coalesce(to_char(c.starts_at, 'HH24:MI'), ''), coalesce(to_char(c.ends_at, 'HH24:MI'), ''),
	       ARRAY(SELECT t.user_id::text FROM module_offering_teachers t WHERE t.offering_id = c.offering_id ORDER BY 1),
	       o.status = 'RELEASED' AND coalesce(o.weekday = extract(isodow FROM c.day), false) AND e.active_period @> c.day,
	       u.user_id IS NOT NULL AND (u.status = 'LOCKED' OR NOT (` + TeachesSQL + `)),
	       ARRAY(SELECT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
	             WHERE en.offering_id = c.offering_id AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, c.day) IS NULL ORDER BY 1)
	FROM offering_covers c JOIN module_offerings o ON o.offering_id = c.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
	JOIN LATERAL lesson_details(ARRAY[c.offering_id]) l ON true LEFT JOIN users u ON u.user_id = c.substitute_id `

func scanCover(r pgx.CollectableRow) (c Cover, err error) {
	return c, r.Scan(&c.Special, &c.Decision, &c.Substitute, &c.offering, &c.title, &c.name, &c.day, &c.starts, &c.ends, &c.teachers, &c.lesson, &c.left, &c.students)
}

// Of is the decision about an offering on a day, whichever special day it was made on; nil without one.
func Of(ctx context.Context, db catalog.DB, offering string, on time.Time) (*Cover, error) {
	list, err := all(ctx, db, scanCover, selectCovers+`WHERE c.offering_id = $1::uuid AND c.day = $2::date`, offering, command.ISO(on))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Decide stores a decision about a clash of a special day, and none for "".
func Decide(ctx context.Context, db catalog.DB, now time.Time, actor, special string, x *epochsv1.SpecialClash, on time.Time, decision, substitute string) error {
	if err := forget(ctx, db, x.OfferingId, on); err != nil || decision == "" {
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO offering_covers (offering_id, day, special_day_id, decision, substitute_id, starts_at, ends_at, decided_by, decided_at)
		VALUES ($1::uuid, $2::date, $3::uuid, $4, NULLIF($5, '')::uuid, NULLIF($6, '')::time, NULLIF($7, '')::time, $8::uuid, $9)`,
		x.OfferingId, command.ISO(on), special, decision, substitute, x.StartsAt, x.EndsAt, actor, now)
	return err
}

func forget(ctx context.Context, db catalog.DB, offering string, on time.Time) error {
	_, err := db.Exec(ctx, `DELETE FROM offering_covers WHERE offering_id = $1::uuid AND day = $2::date`, offering, command.ISO(on))
	return err
}

// Tell tells whom a new decision concerns: the children of a dropped offering and their coaches, never their parents; the substitute and the teachers when
// somebody stands in; the teachers when it is kept.
func (c Cover) Tell(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	switch c.Decision {
	case Kept:
		return c.toTeachers(ctx, db, b, ToldKept)
	case Substitute:
		return c.toTeachers(ctx, db, b, "", c.Substitute)
	}
	return c.toChildren(ctx, db, now, b, "")
}

// Withdrawn tells the same people that the school admin took a decision back.
func (c Cover) Withdrawn(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	switch c.Decision {
	case Kept:
		return c.toTeachers(ctx, db, b, ToldUnkept)
	case Substitute:
		return c.toTeachers(ctx, db, b, Gone, c.Substitute)
	}
	return c.toChildren(ctx, db, now, b, On)
}

// over tells them that a decision went by itself. An offering that was kept takes place as before, or its own change says what became of it; so does the
// change of a dropped one that has no lesson on the day any more.
func (c Cover) over(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	if c.Decision == Kept || c.Decision == Dropped && !c.lesson {
		return nil
	}
	return c.Withdrawn(ctx, db, now, b)
}

func (c Cover) time() string { return c.starts + "–" + c.ends }

func (c Cover) toTeachers(ctx context.Context, db catalog.DB, b *notify.Batch, after string, more ...string) error {
	users := slices.Concat(c.teachers, more)
	slices.Sort(users)
	return c.add(ctx, db, b, after, slices.Compact(users)...)
}

func (c Cover) add(ctx context.Context, db catalog.DB, b *notify.Batch, after string, users ...string) error {
	_, err := b.Add(ctx, db, notify.Notice{Kind: KindCover, SubjectKind: notify.SubjectAccount,
		Params: notify.Params{Subject: c.title, From: c.day.Format("02.01.2006"), Before: c.time(), Message: c.name, After: after}}, users...)
	return err
}

func (c Cover) toChildren(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch, after string) error {
	for _, id := range c.students {
		// The day decides who her coach is, and who stands in for the coach.
		who, err := Coaches(ctx, db, c.day, id)
		if err != nil {
			return err
		}
		own, err := all(ctx, db, pgx.RowTo[string], `SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL`, id)
		if err != nil {
			return err
		}
		// An enrolment that came with a copy is unseen by the family until her plan is confirmed.
		circle, err := catalog.EnrolledCircle(ctx, db, command.Today(now), id, c.offering)
		if err != nil {
			return err
		}
		own = slices.DeleteFunc(own, func(u string) bool { return !slices.Contains(circle, u) })
		if _, err := b.Add(ctx, db, notify.Notice{Kind: KindDropped, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: c.offering,
			Params: notify.Params{Subject: c.title, From: c.day.Format("02.01.2006"), Before: c.time(), After: after}}, append(own, who...)...); err != nil {
			return err
		}
	}
	return nil
}

// Coaches are the coach of a child on a day and whoever stands in for the coach.
func Coaches(ctx context.Context, db catalog.DB, on time.Time, student string) ([]string, error) {
	return all(ctx, db, pgx.RowTo[string], `SELECT DISTINCT x::text FROM (SELECT `+catalog.CoachSQL("$1::uuid", "$2::date")+` AS c) k,
		LATERAL unnest(ARRAY[k.c, coach_deputy_for(k.c, $1::uuid, $2::date)]) x WHERE x IS NOT NULL ORDER BY 1`, student, command.ISO(on))
}

// Clashes are what the school admin decides about: the offerings of the epoch that a teacher of this special day holds at the same time while they go on for
// other children or for nobody else (UJ-17.S233), and those without children that the special day covers.
func Clashes(ctx context.Context, db catalog.DB, d Day) ([]*epochsv1.SpecialClash, error) {
	return all(ctx, db, func(r pgx.CollectableRow) (*epochsv1.SpecialClash, error) {
		var c epochsv1.SpecialClash
		var on time.Time
		var decision string
		err := r.Scan(&c.OfferingId, &on, &c.Title, &c.StartsAt, &c.EndsAt, &c.TeacherNames, &c.Children, &c.Covered, &decision, &c.SubstituteId, &c.SubstituteName)
		c.Date, c.Dropped, c.Kept = command.WireDay(on), decision == Dropped, decision == Kept
		return &c, err
	}, `
		WITH busy AS (
		    SELECT o.offering_id, x.day, array_agg(DISTINCT u.first_name || ' ' || u.last_name) AS names
		    FROM special_offerings so JOIN special_offering_days x ON x.offering_id = so.offering_id JOIN special_offering_teachers st ON st.offering_id = so.offering_id
		    JOIN users u ON u.user_id = st.user_id JOIN module_offering_teachers t ON t.user_id = st.user_id
		    JOIN module_offerings o ON o.offering_id = t.offering_id AND o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM x.day)
		    JOIN epochs e ON e.epoch_id = o.epoch_id AND e.active_period @> x.day
		    JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON l.starts_at < so.ends_at AND so.starts_at < l.ends_at
		    WHERE so.special_day_id = $1::uuid GROUP BY o.offering_id, x.day),
		empty AS (
		    SELECT o.offering_id, g::date AS day, special_day_covers($1::uuid, o.offering_id) AS covered
		    FROM generate_series($3::date, $4::date, interval '1 day') g JOIN module_offerings o ON o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM g)
		    JOIN epochs e ON e.epoch_id = o.epoch_id AND e.active_period @> g::date
		    WHERE NOT EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED')),
		list AS (
		    SELECT offering_id, day, coalesce(b.names, '{}') AS names, e.offering_id IS NOT NULL AS without, coalesce(e.covered, false) AS covered,
		           (SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		            WHERE en.offering_id = b.offering_id AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, b.day) IS NULL
		              AND special_day_rank($1::uuid, pl.student_id, b.day) IS NULL)::integer AS children
		    FROM busy b FULL JOIN (SELECT * FROM empty) e USING (offering_id, day) WHERE b.names IS NOT NULL OR e.covered)
		SELECT o.offering_id::text, o.day, l.title, coalesce(to_char(l.starts_at, 'HH24:MI'), ''), coalesce(to_char(l.ends_at, 'HH24:MI'), ''), o.names, o.children, o.covered,
		       coalesce(c.decision, ''), coalesce(b.user_id::text, ''), coalesce(s.first_name || ' ' || s.last_name, '')
		FROM list o JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON true
		LEFT JOIN offering_covers c ON c.offering_id = o.offering_id AND c.day = o.day
		LEFT JOIN offering_substitutes b ON b.offering_id = o.offering_id AND b.day = o.day LEFT JOIN users s ON s.user_id = b.user_id
		WHERE o.children > 0 OR o.without ORDER BY o.day, l.starts_at, l.title COLLATE "und-x-icu", o.offering_id`, d.ID, d.Epoch, command.ISO(d.First), command.ISO(d.Last))
}

// fits is the clash of a special day that a decision is about; nil when it has none any more: the offering has no lesson on the day or at another time,
// nobody is away for whom the substitute stands in, or the special day does not cover what was kept.
func (c Cover) fits(list []*epochsv1.SpecialClash) *epochsv1.SpecialClash {
	for _, x := range list {
		on, _ := command.Day(x.Date)
		if x.OfferingId != c.offering || !on.Equal(c.day) {
			continue
		}
		if c.Decision == Substitute && (len(x.TeacherNames) == 0 || slices.Contains(c.teachers, c.Substitute)) || c.Decision == Kept && !x.Covered {
			return nil
		}
		return x
	}
	return nil
}

const selectDays = `SELECT special_day_id::text, epoch_id::text, first_day, last_day, released_at IS NOT NULL FROM special_days `

func scanDay(r pgx.CollectableRow) (d Day, err error) {
	return d, r.Scan(&d.ID, &d.Epoch, &d.First, &d.Last, &d.Released)
}

// adopted gives a decision that does not fit its special day to another released one of that day that it fits.
func (c Cover) adopted(ctx context.Context, db catalog.DB, now time.Time) (bool, error) {
	days, err := all(ctx, db, scanDay, selectDays+`WHERE released_at IS NOT NULL AND $1::date BETWEEN first_day AND last_day AND special_day_id <> $2::uuid ORDER BY special_day_id`,
		command.ISO(c.day), c.Special)
	if err != nil {
		return false, err
	}
	for _, d := range days {
		list, err := Clashes(ctx, db, d)
		if err != nil {
			return false, err
		}
		if c.fits(list) == nil {
			continue
		}
		if _, err := db.Exec(ctx, `UPDATE offering_covers SET special_day_id = $3::uuid WHERE offering_id = $1::uuid AND day = $2::date`, c.offering, command.ISO(c.day), d.ID); err != nil {
			return false, err
		}
		return true, Changed(ctx, db, now, d)
	}
	return false, nil
}

// Settle takes back the decisions of a special day from today on that do not fit any more, and tells whom they concerned; a substitute hears of a new
// time. It tells whether anything changed. The special day is locked.
func Settle(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch, d Day) (bool, error) {
	list, err := coming(ctx, db, now, d)
	if err != nil || len(list) == 0 {
		return false, err
	}
	clashes, err := Clashes(ctx, db, d)
	if err != nil {
		return false, err
	}
	changed := false
	for _, c := range list {
		x := c.fits(clashes)
		if x != nil && !c.left && x.StartsAt == c.starts && x.EndsAt == c.ends {
			continue
		}
		changed = true
		switch {
		case x == nil:
			err = c.end(ctx, db, now, b)
		case c.left:
			err = c.open(ctx, db, now, b)
		default:
			err = c.moved(ctx, db, b, x)
		}
		if err != nil {
			return false, err
		}
	}
	return changed, nil
}

// moved keeps a decision about an offering that has another time now. Its teachers and children hear of the time from the offering itself.
func (c Cover) moved(ctx context.Context, db catalog.DB, b *notify.Batch, x *epochsv1.SpecialClash) error {
	c.starts, c.ends = x.StartsAt, x.EndsAt
	if _, err := db.Exec(ctx, `UPDATE offering_covers SET starts_at = NULLIF($3, '')::time, ends_at = NULLIF($4, '')::time WHERE offering_id = $1::uuid AND day = $2::date`,
		c.offering, command.ISO(c.day), c.starts, c.ends); err != nil || c.Decision != Substitute {
		return err
	}
	return c.add(ctx, db, b, "", c.Substitute)
}

// open ends a decision whose substitute has left: the school admin, who decides again, and the teachers hear.
func (c Cover) open(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	if err := forget(ctx, db, c.offering, c.day); err != nil {
		return err
	}
	users, err := all(ctx, db, pgx.RowTo[string], `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $1) & $2 <> 0 AND status <> 'LOCKED' ORDER BY user_id`,
		now, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return err
	}
	users = append(users, c.teachers...)
	slices.Sort(users)
	_, err = b.Add(ctx, db, notify.Notice{Kind: KindOpen, SubjectKind: notify.SubjectAccount, RelatedID: c.Special,
		Params: notify.Params{Subject: c.title, From: c.day.Format("02.01.2006"), Before: c.time(), Message: c.name}}, slices.Compact(users)...)
	return err
}

func coming(ctx context.Context, db catalog.DB, now time.Time, d Day) ([]Cover, error) {
	return all(ctx, db, scanCover, selectCovers+`WHERE c.special_day_id = $1::uuid AND c.day >= $2::date ORDER BY c.day, c.offering_id`, d.ID, command.ISO(command.Today(now)))
}

func (c Cover) end(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	if ok, err := c.adopted(ctx, db, now); err != nil || ok {
		return err
	}
	if err := forget(ctx, db, c.offering, c.day); err != nil {
		return err
	}
	return c.over(ctx, db, now, b)
}

// Leave ends the decisions of a special day that is about to be deleted.
func Leave(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch, d Day) error {
	list, err := coming(ctx, db, now, d)
	if err != nil {
		return err
	}
	for _, c := range list {
		if err := c.end(ctx, db, now, b); err != nil {
			return err
		}
	}
	return nil
}

// noted is the setting of the transaction that says Finish has something to settle. It goes with the savepoint of a part that is undone.
const noted = "schulkern.covers_changed"

// Follow notes in the transaction that a usual offering changed. An offering nobody decided about needs nothing: whoever decides holds the offering (Hold), so
// a decision made at this moment is seen here, or it sees the change.
func Follow(ctx context.Context, db catalog.DB, now time.Time, offering string) error {
	_, err := db.Exec(ctx, `SELECT set_config($1, 'yes', true) WHERE EXISTS (SELECT 1 FROM offering_covers WHERE offering_id = $2::uuid AND day >= $3::date)
		OR EXISTS (SELECT 1 FROM day_substitutions WHERE offering_id = $2::uuid AND day >= $3::date)`,
		noted, offering, command.ISO(command.Today(now)))
	return err
}

// FollowDay notes that the teachers of a special day changed in a step of a hand-over. The special day is locked, so no decision is made at this moment.
func FollowDay(ctx context.Context, db catalog.DB, now time.Time, special string) error {
	_, err := db.Exec(ctx, `SELECT set_config($1, 'yes', true) WHERE EXISTS (SELECT 1 FROM offering_covers WHERE special_day_id = $2::uuid AND day >= $3::date)`,
		noted, special, command.ISO(command.Today(now)))
	return err
}

// Finish is the last step of a transaction that changes usual offerings: it settles what Follow noted.
func Finish(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	var changed bool
	if err := db.QueryRow(ctx, `SELECT coalesce(current_setting($1, true), '') = 'yes'`, noted).Scan(&changed); err != nil || !changed {
		return err
	}
	if _, err := db.Exec(ctx, `SELECT set_config($1, '', true)`, noted); err != nil {
		return err
	}
	return SettleAll(ctx, db, now, b)
}

// SettleAll settles the special days that are not over, and then the entries of the view *Team* (SettleDays).
func SettleAll(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	days, err := all(ctx, db, scanDay, selectDays+`WHERE last_day >= $1::date ORDER BY special_day_id FOR UPDATE`, command.ISO(command.Today(now)))
	if err != nil {
		return err
	}
	for _, d := range days {
		moved, err := Settle(ctx, db, now, b, d)
		if err != nil {
			return err
		}
		if moved {
			if err := Changed(ctx, db, now, d); err != nil {
				return err
			}
		}
	}
	return SettleDays(ctx, db, now, b)
}

// SettleNow is SettleAll as the last step of the change of one thing, with the notices of its own.
func SettleNow(ctx context.Context, db catalog.DB, now time.Time, actor string) error {
	b := notify.NewBatch(actor, now)
	if err := SettleAll(ctx, db, now, b); err != nil {
		return err
	}
	return b.Close(ctx, db)
}

// Hold holds a usual offering and then the special days of a day for a decision: a change of them, or another decision about the offering, waits.
func Hold(ctx context.Context, db catalog.DB, offering string, on time.Time) error {
	if _, err := db.Exec(ctx, `SELECT 1 FROM module_offerings WHERE offering_id = NULLIF($1, '')::uuid FOR NO KEY UPDATE`, offering); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `SELECT 1 FROM special_days WHERE $1::date BETWEEN first_day AND last_day ORDER BY special_day_id FOR UPDATE`, command.ISO(on))
	return err
}
