package meals

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The lunch of a child who is reported absent (REQ-CUST-OPS-002, -003, ADR-24; UJ-03.S2, E4, E6). When she is away for every half-day of a day at
// which she is at the school, her lunch is cancelled as if somebody had done it by hand: she leaves the kitchen's count at once, a meal of a
// subscription stays billed until finance waives it, and a single one is taken off the bill when the day is over, if the cutoff was kept. When
// she is expected again the lunch is back. On a day that she misses in part nobody but the family knows whether she eats, so it stays, and the
// report says so. Nobody gets a message of it: whoever has to know reads the absence.

// Absences is what the lunch knows and says of the absences.
type Absences struct{ Presence *presence.Hooks }

// whole reports whether the halves are all that she attends on the day.
func whole(away presence.Halves, s presence.Slot) bool {
	return s.Halves != presence.None && s.Halves.Without(away) == presence.None
}

// AbsenceChanged is the handler of the fact, in its transaction: the lunch of the days follows, also of days that are over.
func (s *Service) AbsenceChanged(ctx context.Context, tx pgx.Tx, fact feature.Fact) error {
	f := fact.(presence.AbsenceChanged)
	r, err := readRules(ctx, tx, true)
	if err != nil {
		return err
	}
	if err := lockStudent(ctx, tx, f.StudentID); err != nil {
		return err
	}
	st, err := readState(ctx, tx, f.StudentID, r, dayOf(f.At))
	if err != nil {
		return err
	}
	slots, err := s.absences.slots(ctx, tx, f.StudentID, f.Days)
	if err != nil {
		return err
	}
	var days []time.Time
	away := map[time.Time]bool{}
	for _, d := range f.Days {
		days = append(days, d.Day)
		away[d.Day] = whole(d.After, slots[d.Day])
	}
	changed, err := st.absent(ctx, tx, f.At, f.ActorUserID, days, away)
	if err != nil {
		return err
	}
	if len(changed) == 0 {
		// No lunch of hers changes, but who sits at the table does: she may bring her own food.
		return announceList(ctx, tx, f.At)
	}
	if _, err := s.settle(ctx, tx, f.At, st.id, r, f.ActorUserID, time.Time{}); err != nil {
		return err
	}
	first, last := changed[0], changed[len(changed)-1]
	silent, err := unaware(ctx, tx, f.At, st.id, first, last)
	if err != nil {
		return err
	}
	return announce(ctx, tx, f.At, st.id, first, last, silent...)
}

// AbsencesFollow is the handler of the fact before many: the lunches of all these children first, then their lines at once.
func (s *Service) AbsencesFollow(ctx context.Context, tx pgx.Tx, fact feature.Fact) error {
	if _, err := readRules(ctx, tx, true); err != nil {
		return err
	}
	return holdLunches(ctx, tx, fact.(presence.AbsencesFollow).StudentIDs)
}

// follow brings the lunch of the locked student from today on in line with who is absent (core/presence): also one that was booked after the
// report is taken away, and comes back with her.
func (a Absences) follow(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, actor string) (bool, error) {
	if a.Presence == nil {
		return false, nil
	}
	st, err := readState(ctx, tx, studentID, r, dayOf(now))
	if err != nil {
		return false, err
	}
	var days []time.Time
	for _, y := range st.calendar.Years {
		for d := later(st.today, y.From); !d.After(y.To); d = d.AddDate(0, 0, 1) {
			if _, has := st.meal(d); has || st.overrides[iso(d)].AbsentAt != nil {
				days = append(days, d)
			}
		}
	}
	away, err := a.Presence.AbsentOn(ctx, tx, studentID, days)
	if err != nil {
		return false, err
	}
	changed, err := st.absent(ctx, tx, now, actor, days, away)
	return len(changed) > 0, err
}

// absent writes on which of the days she is away, and nothing else: what somebody decided by hand stays as it is. A waiver that rests on the absence
// keeps it: the meal was credited, so it does not come back before the office signs her in again. It returns the days on which the lunch changed, in the order given.
func (st *state) absent(ctx context.Context, tx pgx.Tx, now time.Time, actor string, days []time.Time, away map[time.Time]bool) (changed []time.Time, err error) {
	for _, day := range days {
		o := st.overrides[iso(day)]
		_, has := st.meal(day)
		switch {
		case away[day] && has && o.AbsentAt == nil:
			_, err = tx.Exec(ctx, `
				INSERT INTO meal_day_overrides (student_id, meal_date, absent_at, absent_late, changed_by) VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid)
				ON CONFLICT (student_id, meal_date) DO UPDATE SET absent_at = EXCLUDED.absent_at, absent_late = EXCLUDED.absent_late, row_version = meal_day_overrides.row_version + 1`,
				st.id, day, now, st.rules.closed(day, now), actor)
		case o.AbsentAt != nil && o.Waived && o.HandAt == nil:
			if o.AbsenceOver == !away[day] {
				continue
			}
			_, err = tx.Exec(ctx, `UPDATE meal_day_overrides SET absence_over = $2, row_version = row_version + 1 WHERE override_id = $1::uuid`, o.ID, !away[day])
		case away[day] || o.AbsentAt == nil:
			continue
		case o.Extra || o.HandAt != nil:
			_, err = tx.Exec(ctx, `UPDATE meal_day_overrides SET absent_at = NULL, absent_late = false, absence_over = false, row_version = row_version + 1 WHERE override_id = $1::uuid`, o.ID)
		default:
			err = forget(ctx, tx, o)
		}
		if err != nil {
			return nil, err
		}
		if o.HandAt == nil {
			changed = append(changed, day)
		}
	}
	return changed, nil
}

// A guardian whom a pickup restriction names learns nothing of where the child is (REQ-CUST-SAFE-012). For her today and every coming day look as
// planned, as if no absence existed: the lunch and what she may do about it (dayFor), the bill, what she is told and the live events. From the day
// after on she reads what is true, because then it no longer says where the child is, and she may pay for it. A restriction that begins after a day
// holds for that day too, from today on; one that ends before it does not.

// unaware are the guardians who hear nothing of an absence on the days, nobody once they are over.
func unaware(ctx context.Context, db querier, now time.Time, studentID string, first, last time.Time) ([]string, error) {
	today := dayOf(now)
	if last.Before(today) {
		return nil, nil
	}
	booking, billing, err := guardians(ctx, db, studentID, today)
	if err != nil {
		return nil, err
	}
	var out []string
	var all []string // also those who are Kept: they are the ones
	for _, g := range append(booking, billing...) {
		all = append(all, g.UserID)
	}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(all))) {
		named, err := people.RestrictedFor(ctx, db, people.Days{From: later(first, today)}, id)
		if err != nil {
			return nil, err
		}
		if named[studentID] {
			out = append(out, id)
		}
	}
	return out, nil
}

// readFor reads the lunch of a student for the caller: hidden are the days whose absence she must not learn of (dayFor).
func readFor(ctx context.Context, db querier, c caller, studentID string, r rules, today time.Time) (*state, error) {
	st, err := readState(ctx, db, studentID, r, today)
	if err != nil || c.staff {
		return st, err
	}
	st.hidden = map[string]bool{}
	if err := st.hideTakenBack(ctx, db, c.UserID, today); err != nil {
		return nil, err
	}
	for day, o := range st.overrides {
		// A waiver that waits speaks of an absence, also when that was withdrawn since.
		if (o.AbsentAt == nil && !o.Waits) || o.Day.Before(today) {
			continue
		}
		named, err := people.RestrictedFor(ctx, db, people.Days{From: o.Day}, c.UserID)
		if err != nil {
			return nil, err
		}
		if st.hidden[day] = named[st.id]; !named[st.id] || o.HandAt != nil {
			continue
		}
		// A waiver that came before the restriction is on the bill already.
		st.lines = slices.DeleteFunc(st.lines, func(l line) bool { return l.Kind == LineGoodwill && l.Service.From.Equal(o.Day) })
	}
	return st, nil
}

// hideTakenBack leaves out the credits for days from today on that were taken back, each with the line that did it, for whom a restriction names on that
// day or from a later one on: they speak of an absence that was withdrawn.
func (st *state) hideTakenBack(ctx context.Context, db querier, account string, today time.Time) error {
	gone := map[string]bool{}
	for _, credit := range st.lines {
		if credit.Kind != LineGoodwill || credit.Service.From.Before(today) {
			continue
		}
		back := slices.IndexFunc(st.lines, func(l line) bool {
			return !gone[l.ID] && l.Unit == -credit.Unit && l.Quantity == 1 && l.Service == credit.Service && l.Account == credit.Account && l.Kind == LineAdjustment
		})
		if back < 0 {
			continue
		}
		named, err := people.RestrictedFor(ctx, db, people.Days{From: credit.Service.From}, account)
		if err != nil {
			return err
		}
		if named[st.id] {
			gone[credit.ID], gone[st.lines[back].ID] = true, true
		}
	}
	st.lines = slices.DeleteFunc(st.lines, func(l line) bool { return gone[l.ID] })
	return nil
}

// lunchDay is one day of the lunch as somebody reads it, and what she may do about it.
type lunchDay struct {
	meal
	Day         time.Time
	Has         bool // there is a meal, cancelled or not
	CancelledAt *time.Time
	Late        bool
	Waived      bool
	// Absent: the child is reported absent; the way back is the absence. Over: she was, and the meal was credited meanwhile.
	Absent, Over bool
}

// dayFor is the day as the reader of the state reads it, the one place that says so: the pages, the buttons and the commands ask it. What was decided
// by hand and the absence are two facts. Whoever may know both reads the day as it is: cancelled since the first of them. For whom the absence is
// hidden there is only what was decided by hand, whatever else the row says.
func (st *state) dayFor(day time.Time) lunchDay {
	o := st.overrides[iso(day)]
	v := lunchDay{Day: day, CancelledAt: o.HandAt, Late: o.HandLate, Waived: o.Waived}
	v.meal, v.Has = st.meal(day)
	if st.hidden[iso(day)] {
		v.Waived = o.Waived && !o.Waits && o.HandAt != nil
		return v
	}
	v.Absent, v.Over = o.AbsentAt != nil && !o.AbsenceOver, o.AbsenceOver
	if o.AbsentAt != nil && (o.HandAt == nil || o.AbsentAt.Before(*o.HandAt)) {
		v.CancelledAt, v.Late = o.AbsentAt, o.AbsentLate
	}
	return v
}

// mayCancel refuses what the reader cannot cancel.
func (v lunchDay) mayCancel(today time.Time) error {
	switch {
	case v.Day.Before(today):
		return refused("day_past")
	case !v.Has:
		return refused("no_meal")
	}
	return nil
}

// maySignIn refuses what the reader cannot sign in again, or add when there is no meal.
func (v lunchDay) maySignIn(c caller, r rules, now time.Time) error {
	switch {
	case v.Day.Before(dayOf(now)):
		return refused("day_past")
	case !c.staff && r.closed(v.Day, now):
		return refused("after_cutoff")
	case v.Over && c.staff:
		return nil // the credit is taken back with it (ADR-23)
	case v.Waived && !c.billing:
		return errAskOffice
	case v.Waived:
		return refused("already_waived")
	case v.Absent:
		return refused("absent")
	}
	return nil
}

// errAskOffice answers who does not pay: she learns nothing of the waiver.
var errAskOffice = refused("ask_office")

// slots are the half-days of the days at which she is at the school, whether they are school days or not.
func (a Absences) slots(ctx context.Context, db querier, studentID string, days []presence.DayChange) (map[time.Time]presence.Slot, error) {
	list := make([]time.Time, 0, len(days))
	for _, d := range days {
		list = append(list, d.Day)
	}
	found, err := a.Presence.SlotsOn(ctx, db, studentID, list)
	out := make(map[time.Time]presence.Slot, len(found))
	for _, s := range found {
		out[s.Day] = s
	}
	return out, err
}

// AbsenceEffects says before a report on which days the lunch goes, on which it stays for the family to decide, and that the cutoff of today has
// passed.
func (a Absences) AbsenceEffects(ctx context.Context, db presence.Querier, now time.Time, p presence.AbsencePlan) ([]presence.Effect, error) {
	r, err := readRules(ctx, db, false)
	if err != nil {
		return nil, err
	}
	st, err := readState(ctx, db, p.StudentID, r, dayOf(now))
	if err != nil {
		return nil, err
	}
	slots, err := a.slots(ctx, db, p.StudentID, p.Days)
	if err != nil {
		return nil, err
	}
	var gone, stays []string
	late := false
	for _, d := range p.Days {
		// Without a preview the lines are asked for after the report: then its own mark is there already.
		o := st.overrides[iso(d.Day)]
		if _, has := st.meal(d.Day); !has || o.HandAt != nil || d.After == d.Before {
			continue
		}
		if name := shortDay(p.Locale, iso(d.Day)); whole(d.After, slots[d.Day]) {
			gone = append(gone, name)
			late = late || r.closed(d.Day, now)
		} else {
			stays = append(stays, name)
		}
	}
	if len(gone)+len(stays) == 0 {
		return nil, nil
	}
	var text []string
	for _, x := range []struct {
		key  i18n.Key
		days []string
	}{{i18n.MealsAbsent, gone}, {i18n.MealsAbsentStays, stays}} {
		if len(x.days) > 0 {
			text = append(text, i18n.T(p.Locale, x.key, map[string]string{"days": dayList(p.Locale, x.days)}))
		}
	}
	out := presence.Effect{Title: i18n.T(p.Locale, i18n.NoticeTopicMeals, nil), Text: strings.Join(text, " ")}
	if late {
		out.Warning = i18n.T(p.Locale, i18n.MealsAbsentLate, map[string]string{"time": r.Cutoff})
	}
	return []presence.Effect{out}, nil
}

// dayList names the days, of more than six the first five and how many more there are.
func dayList(l i18n.Locale, days []string) string {
	const shown = 5
	if len(days) <= shown+1 {
		return strings.Join(days, ", ")
	}
	return i18n.T(l, i18n.MealsMoreDays, map[string]string{"days": strings.Join(days[:shown], ", "), "n": strconv.Itoa(len(days) - shown)})
}

// atSchool leaves out the children who are absent for all of the day, also those whose lunch was booked after the report: the kitchen cooks for
// whoever is expected (core/presence).
func (a Absences) atSchool(ctx context.Context, db querier, day time.Time, guests []guest) ([]guest, error) {
	var students []string
	for _, g := range guests {
		if g.StudentID != "" {
			students = append(students, g.StudentID)
		}
	}
	known, err := a.Presence.On(ctx, db, day, students)
	return slices.DeleteFunc(guests, func(g guest) bool { return known[g.StudentID].Absent() }), err
}
