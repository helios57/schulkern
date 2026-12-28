package covers

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// The other way to stand in: the entry of the view *Team* for one person at one lesson of a day (day_substitutions, REQ-CUST-GOV-102). The page enters it
// (daysheet.SaveSubstitute); whether it still fits is judged here, at the same moments as the decisions of a special day. Both are read through the one view
// lesson_substitutes.

// TeamEventType is the live event of a change of the view *Team*, without any detail.
const TeamEventType = "schulkern.epochs.v1.TeamDayChanged"

// KindSubstitute is the notice about an entry of the view *Team* (PROFILES §3, *Changes and who is informed*), about the reader's own account:
// Params.Subject the title, "" for a coaching, Before the day and the time as "2027-01-11|10:25–11:10"; After EnteredIn to whoever stands in, EnteredOut to
// whoever does not any more, and EnteredGone to the office when whoever stood in (Params.Message) works at the school no more, so the lesson is open again. It
// names neither a reason nor a child, nor whom she stands in for.
const KindSubstitute = "epochs.substitute"

// What a notice of KindSubstitute says (Params.After).
const (
	EnteredIn   = "in"
	EnteredOut  = "out"
	EnteredGone = "gone"
)

// Entry is somebody who stands in for one person at a lesson of a day by an entry of the view *Team*.
type Entry struct {
	id, lesson, person, name string
	// User is her account, "" without a login. Title is "" for a coaching.
	User, Title  string
	Day          time.Time
	Starts, Ends string
	from, until  string // the time the lesson has now
	fits         bool
}

// Tell writes the notice about the entry.
func (e Entry) Tell(ctx context.Context, db catalog.DB, b *notify.Batch, after string, users ...string) error {
	p := notify.Params{Subject: e.Title, Before: command.ISO(e.Day) + "|" + e.Starts + "–" + e.Ends, After: after}
	if after == EnteredGone {
		p.Message = e.name
	}
	for _, u := range users {
		if u == "" {
			continue
		}
		if _, err := b.Add(ctx, db, notify.Notice{Kind: KindSubstitute, SubjectKind: notify.SubjectAccount, SubjectID: u, Params: p}, u); err != nil {
			return err
		}
	}
	return nil
}

// entries are the entries from today on, locked. One fits while its lesson takes place on the day (an offering that is released, on that weekday, in the
// epoch of the day and not dropped by a decision; a coaching that holds then) and no decision of a special day says who stands in for the same person.
const entries = `
	SELECT s.substitution_id::text, coalesce(s.offering_id, s.appointment_id)::text, coalesce(m.user_id, m.member_id)::text, coalesce(m.user_id::text, ''),
	       coalesce(u.first_name || ' ' || u.last_name, m.first_name || ' ' || m.last_name), coalesce(l.title, ''), s.day,
	       coalesce(to_char(s.starts_at, 'HH24:MI'), ''), coalesce(to_char(s.ends_at, 'HH24:MI'), ''),
	       coalesce(to_char(coalesce(l.starts_at, a.starts_at, w.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(l.ends_at, a.ends_at, w.ends_at), 'HH24:MI'), ''),
	       coalesce(CASE WHEN s.offering_id IS NULL THEN a.weekday = extract(isodow FROM s.day) AND a.first_day <= s.day AND (a.last_day IS NULL OR a.last_day >= s.day)
	                ELSE o.status = 'RELEASED' AND o.weekday = extract(isodow FROM s.day) AND e.active_period @> s.day
	                     AND NOT EXISTS (SELECT 1 FROM offering_covers c WHERE c.offering_id = s.offering_id AND c.day = s.day AND c.decision = 'DROPPED')
	                     AND EXISTS (SELECT 1 FROM lesson_substitutes x WHERE x.lesson_id = s.offering_id AND x.day = s.day AND NOT x.special
	                                 AND x.replaced_id = coalesce(r.user_id, r.member_id)) END, false)
	FROM day_substitutions s JOIN staff_members m ON m.member_id = s.member_id JOIN staff_members r ON r.member_id = s.replaced_id LEFT JOIN users u ON u.user_id = m.user_id
	LEFT JOIN module_offerings o ON o.offering_id = s.offering_id LEFT JOIN epochs e ON e.epoch_id = o.epoch_id LEFT JOIN LATERAL lesson_details(ARRAY[s.offering_id]) l ON true
	LEFT JOIN coaching_appointments a ON a.appointment_id = s.appointment_id LEFT JOIN time_windows w ON w.time_window_id = a.window_id
	WHERE s.day >= $1::date ORDER BY s.substitution_id FOR UPDATE OF s`

func scanEntry(r pgx.CollectableRow) (e Entry, err error) {
	return e, r.Scan(&e.id, &e.lesson, &e.person, &e.User, &e.name, &e.Title, &e.Day, &e.Starts, &e.Ends, &e.from, &e.until, &e.fits)
}

// SettleDays ends the entries from today on that do not fit any more: whoever stood in hears of it, and of a new time of the lesson; when she does not work at
// the school on the day any more (she has left, her role has ended, her account is locked), the lesson is open again and the office hears.
func SettleDays(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
	list, err := all(ctx, db, scanEntry, entries, command.ISO(command.Today(now)))
	if err != nil || len(list) == 0 {
		return err
	}
	works := map[time.Time]map[string]bool{}
	changed := false
	for _, e := range list {
		if works[e.Day] == nil {
			staff, err := onsite.WorkersOn(ctx, db, e.Day)
			if err != nil {
				return err
			}
			works[e.Day] = map[string]bool{}
			for _, w := range staff {
				works[e.Day][w.ID] = true
			}
		}
		here := works[e.Day][e.person]
		if here && e.fits && e.from == e.Starts && e.until == e.Ends {
			continue
		}
		changed = true
		if here && e.fits {
			_, err = db.Exec(ctx, `UPDATE day_substitutions SET starts_at = nullif($2, '')::time, ends_at = nullif($3, '')::time WHERE substitution_id = $1::uuid`, e.id, e.from, e.until)
			e.Starts, e.Ends = e.from, e.until
		} else {
			_, err = db.Exec(ctx, `DELETE FROM day_substitutions WHERE substitution_id = $1::uuid`, e.id)
		}
		if err != nil {
			return err
		}
		switch {
		case here && e.fits:
			err = e.Tell(ctx, db, b, EnteredIn, e.User)
		case here:
			err = e.Tell(ctx, db, b, EnteredOut, e.User)
		case e.fits:
			var office []string
			if office, err = all(ctx, db, pgx.RowTo[string], `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $1) & $2 <> 0 AND status = 'ACTIVE' ORDER BY user_id`,
				now, int32(authz.Office)); err == nil {
				err = e.Tell(ctx, db, b, EnteredGone, office...)
			}
		}
		if err != nil {
			return err
		}
	}
	if !changed {
		return nil
	}
	return yearparts.ToStaff(ctx, db, now, TeamEventType)
}

// EndCoaching ends the entries of a coaching that is about to be deleted.
func EndCoaching(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch, appointment string) error {
	list, err := all(ctx, db, scanEntry, entries, command.ISO(command.Today(now)))
	if err != nil {
		return err
	}
	for _, e := range list {
		if e.lesson != appointment {
			continue
		}
		if err := e.Tell(ctx, db, b, EnteredOut, e.User); err != nil {
			return err
		}
	}
	return nil
}
