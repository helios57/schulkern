package meals

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// A child who changes her site (REQ-CUST-OPS-003): a subscription whose site nobody chose follows the student's class. From the day of the
// change it goes on at the new site as another subscription, so what was eaten and billed before stays where it was.

// notServed are the weekdays of the subscription on which its site serves no lunch from the day on: the office talks to the family.
func notServed(r rules, s subscription, day time.Time) Weekdays {
	return s.Weekdays &^ r.served(s.Site, later(day, s.First))
}

// stay is the site of the student's class for a time.
type stay struct {
	From time.Time
	Site string
}

// follow moves the locked student's subscriptions to the site of her class from the first open day on, as far as the enrolments say it.
// The office is told once per move.
func follow(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules) error {
	if len(r.Sites) < 2 {
		return nil
	}
	open := r.openDay(now)
	rows, err := tx.Query(ctx, `
		SELECT greatest(lower(e.active_period), $2::date), coalesce(c.site_id::text, '')
		FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.student_id = $1::uuid AND (upper_inf(e.active_period) OR upper(e.active_period) > $2::date) ORDER BY lower(e.active_period)`, studentID, iso(open))
	if err != nil {
		return err
	}
	stays, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stay])
	if err != nil {
		return err
	}
	for _, at := range stays {
		site := r.place(at.Site)
		// The state is read again after each move: a move ends one subscription and starts another.
		st, err := readState(ctx, tx, studentID, r, dayOf(now))
		if err != nil {
			return err
		}
		for _, s := range st.subscriptions {
			from := later(at.From, s.First)
			if s.Chosen || s.Site == site || (s.Last != nil && s.Last.Before(from)) || !covers(stays, at, from) {
				continue
			}
			moved := s
			moved.First, moved.Site = from, site
			if err := st.stop(ctx, tx, s, from.AddDate(0, 0, -1)); err != nil {
				return err
			}
			if err := insert(ctx, tx, now, "", &moved); err != nil {
				return err
			}
			if err := tellOffice(ctx, tx, now, studentID, r, moved); err != nil {
				return err
			}
			if err := announceFrom(ctx, tx, now, studentID, moved); err != nil {
				return err
			}
		}
		for _, o := range st.overrides {
			if o.Extra && !o.Day.Before(at.From) && covers(stays, at, o.Day) && o.Site != site {
				if s, ok := st.current(o.Day); ok && s.Chosen {
					continue
				}
				if _, err := tx.Exec(ctx, `UPDATE meal_day_overrides SET site_id = NULLIF($2, '')::uuid, row_version = row_version + 1 WHERE override_id = $1::uuid`, o.ID, site); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// covers reports whether the stay is the one that holds the day: the last that has begun.
func covers(stays []stay, at stay, day time.Time) bool {
	last := stays[0]
	for _, s := range stays {
		if !s.From.After(day) {
			last = s
		}
	}
	return last == at
}

// office are the accounts of the secretary and the school admin.
func office(ctx context.Context, db querier, now time.Time) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.Office), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// tellOffice tells the office that a child eats at another site from a day on, and which of her weekdays has no lunch there.
func tellOffice(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, s subscription) error {
	staff, err := office(ctx, tx, now)
	if err != nil {
		return err
	}
	to, _ := r.site(s.Site)
	batch := notify.NewBatch("", now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindMoved, SubjectKind: notify.SubjectStudent, SubjectID: studentID,
		Params: notify.Params{After: to.Name, Subject: iso(s.First), Before: weekdayList(notServed(r, s, s.First))}}, staff...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}
