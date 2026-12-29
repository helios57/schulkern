// Package covers keeps what the school decided about a lesson of a day (lesson_covers): it is dropped, or somebody stands in for one person who holds it. The
// school admin decides about a usual offering whose teacher is at a special day (REQ-CUST-ACAD-114), the office enters a substitute on the view *Team*
// (REQ-CUST-GOV-102). What counts is asked at every read, of the views lesson_drops and lesson_substitutes. A dropped lesson stays dropped until the school admin
// takes it back, also when nobody is at a special day then any more, because the children were told so; a substitute who does not fit any more counts nowhere, the
// lesson is open again, and nobody is told before the next decision.
package covers

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the live event of a change of a special day (scopes: the office and the teachers, the whole school for a released one).
const EventType = "schulkern.epochs.v1.SpecialDaysChanged"

// The notices of a decision of a special day: about a child whose usual offering is dropped on a day, or takes place after all; and about the reader's own
// account, who stands in for whom.
const (
	KindDropped = "epochs.special_dropped"
	KindCover   = "epochs.special_cover"
)

// What a notice says of a decision (Params.After).
const (
	Gone = "gone"
	On   = "on"
)

// Day is a special day.
type Day struct {
	ID, Epoch   string
	First, Last time.Time
	Released    bool
}

// Lesson is a usual offering on a day of a special day, with what holds there now.
type Lesson struct {
	offering, title string
	day             time.Time
	starts, ends    string
	teachers        []string
	// away are those of them who are at a special day then. students are the children it goes on for.
	away, students []string
	// Dropped, or Substitute stands in for all who are away ("" for nobody, or not for all of them).
	Dropped    bool
	Substitute string
	// Left: somebody was to stand in by a decision of a special day that does not fit any more.
	Left bool
	// standIns are whoever stands in by a decision of a special day.
	standIns []string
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

// Scopes are the accounts of whoever was entered to stand in at a lesson from a day on: the live event of a change of the lesson reaches her too, because she
// need be no teacher. Whether she still stands in is asked when her page reads again.
func Scopes(ctx context.Context, db catalog.DB, from time.Time, lesson string) ([]string, error) {
	return all(ctx, db, func(r pgx.CollectableRow) (string, error) {
		var user string
		err := r.Scan(&user)
		return events.UserScope(user), err
	}, `SELECT DISTINCT m.user_id::text FROM lesson_covers c JOIN staff_members m ON m.member_id = c.member_id
		WHERE $1::uuid IN (c.offering_id, c.appointment_id) AND c.day >= $2::date AND m.user_id IS NOT NULL ORDER BY 1`, lesson, command.ISO(from))
}

// Hold makes two people who decide about the same lesson of a day at the same time wait for each other; the second one sees what the first one decided.
func Hold(ctx context.Context, db catalog.DB, lesson string, on time.Time) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('lesson_cover:' || $1 || $2))`, lesson, command.ISO(on))
	return err
}

// Of reads a usual offering on a day; pgx.ErrNoRows for one that is not there.
func Of(ctx context.Context, db catalog.DB, offering string, on time.Time) (*Lesson, error) {
	l := &Lesson{offering: offering, day: on}
	if err := db.QueryRow(ctx, `
		SELECT l.title, coalesce(to_char(l.starts_at, 'HH24:MI'), ''), coalesce(to_char(l.ends_at, 'HH24:MI'), ''),
		       ARRAY(SELECT t.user_id::text FROM module_offering_teachers t WHERE t.offering_id = l.lesson_id ORDER BY 1),
		       ARRAY(SELECT t.user_id::text FROM module_offering_teachers t WHERE t.offering_id = l.lesson_id AND special_day_clash(l.lesson_id, t.user_id, $2::date) IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		             WHERE en.offering_id = l.lesson_id AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, $2::date) IS NULL ORDER BY 1),
		       EXISTS (SELECT 1 FROM lesson_drops d WHERE d.offering_id = l.lesson_id AND d.day = $2::date),
		       (SELECT count(*) FROM lesson_covers c WHERE c.offering_id = l.lesson_id AND c.day = $2::date AND c.special AND c.member_id IS NOT NULL)
		           > (SELECT count(*) FROM lesson_substitutes s WHERE s.lesson_id = l.lesson_id AND s.day = $2::date AND s.special)
		FROM lesson_details(ARRAY[$1::uuid]) l`, offering, command.ISO(on)).
		Scan(&l.title, &l.starts, &l.ends, &l.teachers, &l.away, &l.students, &l.Dropped, &l.Left); err != nil {
		return nil, err
	}
	list, err := all(ctx, db, pgx.RowTo[string], `SELECT person_id::text FROM lesson_substitutes WHERE lesson_id = $1::uuid AND day = $2::date AND special`, offering, command.ISO(on))
	if err != nil {
		return nil, err
	}
	covered := len(list)
	slices.Sort(list)
	if l.standIns = slices.Compact(list); len(l.standIns) == 1 && covered >= len(l.away) {
		l.Substitute = l.standIns[0]
	}
	return l, nil
}

// Partly tells that somebody stands in, but not for all who are away.
func (l *Lesson) Partly() bool { return len(l.standIns) > 0 && l.Substitute == "" }

// Former is somebody who was to stand in at a lesson, by a row that a new decision replaced: whether it still fitted or not, she was told, at the time of the
// row. Special: by a decision of a special day.
type Former struct {
	Person, Name, Starts, Ends string
	Special                    bool
}

// Replace removes the rows of a lesson of a day that a new decision takes the place of, and answers with whoever was to stand in by them, each once: every row
// (all), those of a special day (special), and those for the people replaced now and for whoever does not hold the lesson any more. A lesson that is dropped stays so but
// for the first two.
func Replace(ctx context.Context, db catalog.DB, lesson string, on time.Time, everything, special bool, replaced []string) ([]Former, error) {
	return all(ctx, db, pgx.RowToStructByPos[Former], `
		WITH gone AS (DELETE FROM lesson_covers c WHERE $1::uuid IN (c.offering_id, c.appointment_id) AND c.day = $2::date
		              AND ($3 OR $4 AND c.special OR cardinality($5::uuid[]) > 0 AND c.replaced_id IS NOT NULL AND NOT EXISTS (
		                  SELECT 1 FROM staff_members r WHERE r.member_id = c.replaced_id AND coalesce(r.user_id, r.member_id) <> ALL($5::uuid[]) AND r.user_id IN (
		                      SELECT t.user_id FROM module_offering_teachers t WHERE t.offering_id = $1::uuid
		                      UNION ALL SELECT a.coach_user_id FROM coaching_appointments a WHERE a.appointment_id = $1::uuid)))
		              RETURNING c.member_id, c.starts_at, c.ends_at, c.special)
		SELECT DISTINCT ON (1) coalesce(m.user_id, m.member_id)::text, coalesce(u.first_name || ' ' || u.last_name, m.first_name || ' ' || m.last_name, ''),
		       coalesce(to_char(g.starts_at, 'HH24:MI'), ''), coalesce(to_char(g.ends_at, 'HH24:MI'), ''), g.special
		FROM gone g JOIN staff_members m ON m.member_id = g.member_id LEFT JOIN users u ON u.user_id = m.user_id ORDER BY 1, g.special DESC, 3`,
		lesson, command.ISO(on), everything, special, append([]string{}, replaced...))
}

// Decide stores what the school admin decided about it: dropped, because of a special day, somebody who stands in for all who are away, or neither. It takes the
// place of what was decided before, also of an entry of the view *Team* for somebody it is about, and tells whom the change concerns.
func (l *Lesson) Decide(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, actor string, dropped bool, specialDay, substitute string) error {
	var replaced []string
	if substitute != "" {
		replaced = l.away
	}
	before, err := Replace(ctx, tx, l.offering, l.day, dropped, true, replaced)
	if err != nil {
		return err
	}
	const insert = `INSERT INTO lesson_covers (day, offering_id, special_day_id, replaced_id, member_id, special, starts_at, ends_at, entered_by, entered_at)
		VALUES ($1::date, $2::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, true, NULLIF($6, '')::time, NULLIF($7, '')::time, $8::uuid, $9)`
	if dropped {
		if _, err := tx.Exec(ctx, insert, command.ISO(l.day), l.offering, specialDay, "", "", l.starts, l.ends, actor, now); err != nil {
			return err
		}
	}
	name := ""
	if substitute != "" {
		who, err := onsite.Member(ctx, tx, substitute, now)
		if err != nil {
			return err
		}
		name = who.First + " " + who.Last
		for _, id := range l.away {
			replaced, err := onsite.Member(ctx, tx, id, now)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, insert, command.ISO(l.day), l.offering, "", replaced.MemberID, who.MemberID, l.starts, l.ends, actor, now); err != nil {
				return err
			}
		}
	}
	return l.tell(ctx, tx, now, b, dropped, substitute, name, before)
}

// tell tells the children of a dropped offering and their coaches, never their parents, and that it takes place after all; whoever stands in and the teachers of
// the offering, and whoever was to stand in that she does not any more, at the time she was told. Whoever stands in for somebody else there goes on, and hears
// nothing.
func (l *Lesson) tell(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch, dropped bool, substitute, name string, before []Former) error {
	if l.Dropped != dropped {
		after := On
		if dropped {
			after = ""
		}
		if err := l.toChildren(ctx, db, now, b, after); err != nil {
			return err
		}
	}
	still, err := all(ctx, db, pgx.RowTo[string], `SELECT person_id::text FROM lesson_substitutes WHERE lesson_id = $1::uuid AND day = $2::date`, l.offering, command.ISO(l.day))
	if err != nil {
		return err
	}
	for _, x := range before {
		if x.Person == substitute || slices.Contains(still, x.Person) {
			continue
		}
		if x.Special {
			err = l.toTeachers(ctx, db, b, Gone, x)
		} else {
			err = Entry{Title: l.title, Day: l.day, Starts: x.Starts, Ends: x.Ends}.Tell(ctx, db, b, EnteredOut, x.Person)
		}
		if err != nil {
			return err
		}
	}
	if substitute == "" {
		return nil
	}
	return l.toTeachers(ctx, db, b, "", Former{Person: substitute, Name: name, Starts: l.starts, Ends: l.ends})
}

func (l *Lesson) toTeachers(ctx context.Context, db catalog.DB, b *notify.Batch, after string, x Former) error {
	users := append(slices.Clone(l.teachers), x.Person)
	slices.Sort(users)
	_, err := b.Add(ctx, db, notify.Notice{Kind: KindCover, SubjectKind: notify.SubjectAccount,
		Params: notify.Params{Subject: l.title, From: l.day.Format("02.01.2006"), Before: x.Starts + "–" + x.Ends, Message: x.Name, After: after}}, slices.Compact(users)...)
	return err
}

func (l *Lesson) toChildren(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch, after string) error {
	for _, id := range l.students {
		// The day decides who her coach is, and who stands in for the coach.
		who, err := Coaches(ctx, db, l.day, id)
		if err != nil {
			return err
		}
		own, err := all(ctx, db, pgx.RowTo[string], `SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL`, id)
		if err != nil {
			return err
		}
		// Of an enrolment that came with a copy the family hears nothing until her plan is confirmed.
		circle, err := catalog.EnrolledCircle(ctx, db, command.Today(now), id, l.offering)
		if err != nil {
			return err
		}
		own = slices.DeleteFunc(own, func(u string) bool { return !slices.Contains(circle, u) })
		if _, err := b.Add(ctx, db, notify.Notice{Kind: KindDropped, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: l.offering,
			Params: notify.Params{Subject: l.title, From: l.day.Format("02.01.2006"), Before: l.starts + "–" + l.ends, After: after}}, append(own, who...)...); err != nil {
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
// other children, or have no child and are not covered by the special day (UJ-17.S233), and every one that is dropped because of it. Somebody stands in once she does
// for every teacher who is away. reason_gone: it is dropped, and none of its teachers is at a special day then any more, so the only decision left is to take it back.
func Clashes(ctx context.Context, db catalog.DB, d Day) ([]*epochsv1.SpecialClash, error) {
	return all(ctx, db, func(r pgx.CollectableRow) (*epochsv1.SpecialClash, error) {
		var c epochsv1.SpecialClash
		var on time.Time
		err := r.Scan(&c.OfferingId, &on, &c.Title, &c.StartsAt, &c.EndsAt, &c.TeacherNames, &c.Children, &c.Dropped, &c.ReasonGone, &c.SubstituteId, &c.SubstituteName)
		c.Date = command.WireDay(on)
		return &c, err
	}, `
		WITH busy AS (
		    SELECT o.offering_id, x.day, array_agg(DISTINCT u.first_name || ' ' || u.last_name) AS names, array_agg(DISTINCT u.user_id) AS ids, false AS gone
		    FROM special_offerings so JOIN special_offering_days x ON x.offering_id = so.offering_id JOIN special_offering_teachers st ON st.offering_id = so.offering_id
		    JOIN users u ON u.user_id = st.user_id JOIN module_offering_teachers t ON t.user_id = st.user_id
		    JOIN module_offerings o ON o.offering_id = t.offering_id AND o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM x.day)
		    JOIN epochs e ON e.epoch_id = o.epoch_id AND e.active_period @> x.day
		    JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON l.starts_at < so.ends_at AND so.starts_at < l.ends_at
		    WHERE so.special_day_id = $1::uuid GROUP BY o.offering_id, x.day
		    UNION ALL
		    SELECT o.offering_id, c.day, ARRAY(SELECT u.first_name || ' ' || u.last_name FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id
		                                       WHERE t.offering_id = o.offering_id ORDER BY 1), ARRAY[]::uuid[], true
		    FROM lesson_covers c JOIN lesson_drops p ON p.offering_id = c.offering_id AND p.day = c.day JOIN module_offerings o ON o.offering_id = c.offering_id
		    WHERE c.special_day_id = $1::uuid AND special_day_clash(c.offering_id, NULL, c.day) IS NULL),
		list AS (
		    SELECT b.*, (SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		                 WHERE en.offering_id = b.offering_id AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, b.day) IS NULL
		                   AND special_day_rank($1::uuid, pl.student_id, b.day) IS NULL)::integer AS children,
		           EXISTS (SELECT 1 FROM lesson_drops c WHERE c.offering_id = b.offering_id AND c.day = b.day) AS dropped
		    FROM busy b)
		SELECT o.offering_id::text, o.day, l.title, coalesce(to_char(l.starts_at, 'HH24:MI'), ''), coalesce(to_char(l.ends_at, 'HH24:MI'), ''), o.names, o.children,
		       o.dropped, o.gone, coalesce(s.user_id::text, ''), coalesce(s.first_name || ' ' || s.last_name, '')
		FROM list o JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON true
		LEFT JOIN LATERAL (SELECT min(c.person_id::text)::uuid AS person FROM lesson_substitutes c WHERE c.lesson_id = o.offering_id AND c.day = o.day AND c.special
		                   AND c.replaced_id = ANY(o.ids) HAVING count(*) = cardinality(o.ids) AND count(DISTINCT c.person_id) = 1) b ON true
		LEFT JOIN users s ON s.user_id = b.person
		WHERE o.children > 0 OR o.dropped OR NOT special_day_covers($1::uuid, o.offering_id)
		      AND NOT EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED') ORDER BY o.day, l.starts_at, l.title COLLATE "und-x-icu", o.offering_id`, d.ID, d.Epoch)
}
