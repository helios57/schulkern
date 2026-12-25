package meals

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The lunch and the half-days (REQ-CUST-ACAD-005, ADR-24; UJ-03.E19): when a half-day or the midday of a meal weekday falls away, the child may go home before
// lunch or not come at all. Nobody but the family and the office can tell, so the subscription stays as it is: the preview of the change
// names the weekdays, and an approved change tells both what they have to decide.

// HalfDays is what the feature tells about a change of the half-days (halfdays.Effects) and does when one is approved (halfdays.Follower).
type HalfDays struct{}

// withMidday stands in Params.Before of the notice in a school whose day has a midday: its text names it.
const withMidday = "midday"

// touched are the weekdays on which the student has a coming meal in the weeks of the change, and those of them that lose a half-day
// or, in a school that has one, the midday.
func touched(ctx context.Context, db querier, now time.Time, c halfdays.Change) (meals, hit Weekdays, midday bool, err error) {
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return 0, 0, false, err
	}
	midday = parts.HasMidday()
	r, err := readRules(ctx, db, false)
	if err != nil {
		return 0, 0, midday, err
	}
	open := r.openDay(now)
	st, err := readState(ctx, db, c.StudentID, r, dayOf(now))
	if err != nil {
		return 0, 0, midday, err
	}
	for _, w := range c.Weeks {
		var lost Weekdays
		for _, h := range (w.Before &^ w.After).Days() {
			lost |= 1 << (h.Weekday - 1)
		}
		if midday {
			lost |= Weekdays(w.BeforeMiddays &^ w.AfterMiddays)
		}
		for _, y := range st.calendar.Years {
			for d := later(later(w.From, open), y.From); d.Before(w.To) && !d.After(y.To); d = d.AddDate(0, 0, 1) {
				if v := st.dayFor(d); !v.Has || v.CancelledAt != nil {
					continue
				}
				on := Weekdays(1 << (isoWeekday(d) - 1))
				meals |= on
				hit |= on & lost
			}
		}
	}
	return meals, hit, midday, nil
}

// HalfDayEffects is one line for a student who has lunch: the weekdays on which a half-day or the midday falls away, or that nothing changes.
func (HalfDays) HalfDayEffects(ctx context.Context, db halfdays.Querier, now time.Time, c halfdays.Change) ([]halfdays.Effect, error) {
	meals, hit, midday, err := touched(ctx, db, now, c)
	if err != nil || meals == 0 {
		return nil, err
	}
	text, days := i18n.HalfDaysMealsStay, meals
	if hit != 0 {
		text, days = i18n.HalfDaysMealsHit, hit
		if midday {
			text = i18n.HalfDaysMealsHitMidday
		}
	}
	return []halfdays.Effect{{Kind: halfdays.EffectMeals, Title: i18n.T(c.Locale, i18n.NoticeTopicMeals, nil),
		Text: i18n.T(c.Locale, text, map[string]string{"days": weekdayNames(c.Locale, weekdayList(days))})}}, nil
}

// HalfDaysChanged tells the guardians who keep the lunch and the office which weekdays an approved change leaves to decide.
func (HalfDays) HalfDaysChanged(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c halfdays.Change) error {
	if err := announceList(ctx, tx, now); err != nil {
		return err
	}
	_, hit, midday, err := touched(ctx, tx, now, c)
	if err != nil || hit == 0 {
		return err
	}
	booking, _, err := guardians(ctx, tx, c.StudentID, dayOf(now))
	if err != nil {
		return err
	}
	// The new half-days say where the child is planned to be: whom a pickup restriction names is not told.
	silent, err := unaware(ctx, tx, now, c.StudentID, c.From(), c.To().AddDate(0, 0, -1))
	if err != nil {
		return err
	}
	booking = slices.DeleteFunc(booking, func(g guardian) bool { return slices.Contains(silent, g.UserID) })
	staff, err := office(ctx, tx, now)
	if err != nil {
		return err
	}
	params := notify.Params{After: weekdayList(hit), Subject: iso(c.From())}
	if midday {
		params.Before = withMidday
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindHalfDays, SubjectKind: notify.SubjectStudent, SubjectID: c.StudentID,
		Params: params}, append(ids(booking), staff...)...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}
