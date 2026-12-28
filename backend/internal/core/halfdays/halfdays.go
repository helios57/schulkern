// Package halfdays is the week in ten half-days, Monday to Friday, morning and afternoon (REQ-CUST-ACAD-003), and what the
// features tell each other about it through core (ADR-24, synchronous needs): Presence (which half-days a student attends;
// implemented by schedules, default: all), Effects (what a change of the half-days touches; implemented by the features it
// touches, default: nothing) and Terms (on which day an epoch starts; implemented by epochs, default: unknown). An approved change is a
// fact: every Follower handles it in the transaction of the approval. Core declares the needs and knows no feature.
package halfdays

import (
	"context"
	"errors"
	"math/bits"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Count is the number of half-days of a week.
const Count = 10

// Mask is a set of half-days. Bit 0 is Monday morning, bit 4 Friday morning, bit 5 Monday afternoon, bit 9 Friday afternoon.
type Mask uint16

// All is the full week: what a student attends while nothing else is known.
const All Mask = 1<<Count - 1

// ErrMask is the error of a text that is no week of ten half-days.
var ErrMask = errors.New("halfdays: ten characters 0 or 1 are expected")

// Parse reads the stored form (bit(10)): ten characters, Monday to Friday morning, then Monday to Friday afternoon.
func Parse(s string) (Mask, error) {
	if len(s) != Count {
		return 0, ErrMask
	}
	var m Mask
	for i := range Count {
		switch s[i] {
		case '1':
			m |= 1 << i
		case '0':
		default:
			return 0, ErrMask
		}
	}
	return m, nil
}

// String is the stored form of m.
func (m Mask) String() string {
	var b [Count]byte
	for i := range b {
		b[i] = '0'
		if m&(1<<i) != 0 {
			b[i] = '1'
		}
	}
	return string(b[:])
}

// Len is the number of half-days in m.
func (m Mask) Len() int { return bits.OnesCount16(uint16(m & All)) }

// HalfDay is one half-day: Weekday 1 (Monday) to 5 (Friday).
type HalfDay struct {
	Weekday   int
	Afternoon bool
}

// Mask is the set that holds only d; empty for a day outside Monday to Friday.
func (d HalfDay) Mask() Mask {
	if d.Weekday < 1 || d.Weekday > 5 {
		return 0
	}
	i := d.Weekday - 1
	if d.Afternoon {
		i += 5
	}
	return 1 << i
}

// Days lists the half-days of m as people read a week: Monday morning, Monday afternoon, Tuesday morning, …
func (m Mask) Days() []HalfDay {
	var out []HalfDay
	for day := 1; day <= 5; day++ {
		for _, afternoon := range []bool{false, true} {
			if d := (HalfDay{Weekday: day, Afternoon: afternoon}); m&d.Mask() != 0 {
				out = append(out, d)
			}
		}
	}
	return out
}

// BeforeNoon tells whether a window that starts then belongs to the morning, for a line between the two halves of a day.
func BeforeNoon(starts, noon string) bool { return starts < noon }

// Touched are the half-days a block of a weekday lies in, with the school's *Mittag* (settings.ReadNoon) as the one border: what starts before
// it touches the morning, what ends after it the afternoon; empty without a weekday or a time. Times are "HH:MM" and compare as text.
func Touched(weekday int, starts, ends, noon string) Mask {
	if starts == "" || ends == "" {
		return 0
	}
	var m Mask
	if starts < noon {
		m |= HalfDay{Weekday: weekday}.Mask()
	}
	if ends > noon {
		m |= HalfDay{Weekday: weekday, Afternoon: true}.Mask()
	}
	return m
}

var dayKeys = [...]i18n.Key{i18n.ExportDay1, i18n.ExportDay2, i18n.ExportDay3, i18n.ExportDay4, i18n.ExportDay5}

// Name is a half-day in a language: "Fr Vormittag".
func (d HalfDay) Name(l i18n.Locale) string {
	if d.Mask() == 0 {
		return ""
	}
	half := i18n.HalfDayMorning
	if d.Afternoon {
		half = i18n.HalfDayAfternoon
	}
	return i18n.T(l, half, map[string]string{"day": i18n.T(l, dayKeys[d.Weekday-1], nil)})
}

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Period is a stretch of days in which a student attends the same half-days; To is exclusive.
type Period struct {
	From, To time.Time
	Attends  Mask
	// Added are the middays that were added to days with one half-day; Attends.Middays(Added) are all of them.
	Added Middays
}

// Presence tells which half-days students attend (ADR-24).
type Presence interface {
	// Attended returns the known periods of each student that overlap [from, to), in order. A student or a day without a
	// period attends every half-day.
	Attended(ctx context.Context, db Querier, students []string, from, to time.Time) (map[string][]Period, error)
}

// Week is a stretch of days [From, To) under a change, with the half-days without and with it.
type Week struct {
	From, To      time.Time
	Before, After Mask
	// BeforeMiddays and AfterMiddays are the weekdays on which she is there at midday (Mask.Middays).
	BeforeMiddays, AfterMiddays Middays
}

// Change is a wished change of a student's half-days, for the preview.
type Change struct {
	StudentID string
	// Weeks are the stretches from the first day of the change to the end of the enrolment, in order and without a gap, at least one. A change from the form of the
	// families goes on into the enrolments after it, with the days between them left out:
	// a timetable that is approved for later days is a stretch of its own, so what a feature says holds for all of them.
	Weeks  []Week
	Locale i18n.Locale
	// Reader is the account that reads the preview (HalfDayEffects).
	Reader string
}

// From is the first day of the change.
func (c Change) From() time.Time { return c.Weeks[0].From }

// To is the day after the last one.
func (c Change) To() time.Time { return c.Weeks[len(c.Weeks)-1].To }

// The kinds of effects: the page picks the icon by it.
const (
	EffectModules = "modules"
	EffectMeals   = "meals"
	EffectBus     = "bus"
)

// Effect is one line of the preview, already in the reader's language (as a notice is): the feature that owns it writes it,
// so the page loads no code of that feature.
type Effect struct {
	Kind, Title, Text string
}

// Effects tells what a change of the half-days touches in a feature: the modules outside them (epochs), the monthly fee
// (finance, the FeePreview of ADR-24), the lunches (meals), the trips (bus).
type Effects interface {
	HalfDayEffects(ctx context.Context, db Querier, now time.Time, c Change) ([]Effect, error)
}

// Follower is a feature that has something to do when a change of the half-days is approved, such as telling the people concerned. It runs in
// the transaction of the approval: an error takes the approval back.
type Follower interface {
	HalfDaysChanged(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c Change) error
}

// Terms knows the epochs of the school year.
type Terms interface {
	// NextEpochStart is the first day on or after day on which an epoch starts; ok is false when none is known.
	NextEpochStart(ctx context.Context, db Querier, day time.Time) (start time.Time, ok bool, err error)
	// Epochs are those of the released school years that touch the days from first to last, by their first day.
	Epochs(ctx context.Context, db Querier, first, last time.Time) ([]Epoch, error)
}

// Epoch is one with its number in the school year and its days, both included.
type Epoch struct {
	ID          string
	Number      int
	First, Last time.Time
}

// Hooks are what the enabled features registered, once at start (feature.Registrar); read-only afterwards. The zero value
// and nil are the defaults.
type Hooks struct {
	presence Presence
	effects  []Effects
	follows  []Follower
	terms    Terms
}

// SetPresence registers the feature that keeps the half-days.
func (h *Hooks) SetPresence(p Presence) { h.presence = p }

// AddEffects registers a feature that a change of the half-days touches.
func (h *Hooks) AddEffects(e Effects) { h.effects = append(h.effects, e) }

// AddFollower registers a feature that handles an approved change.
func (h *Hooks) AddFollower(f Follower) { h.follows = append(h.follows, f) }

// SetTerms registers the feature that keeps the epochs.
func (h *Hooks) SetTerms(t Terms) { h.terms = t }

// Epochs are those of the days from first to last (Terms); without a feature that keeps them there are none.
func (h *Hooks) Epochs(ctx context.Context, db Querier, first, last time.Time) ([]Epoch, error) {
	if h == nil || h.terms == nil {
		return nil, nil
	}
	return h.terms.Epochs(ctx, db, first, last)
}

// Attended is Presence; without a feature that keeps the half-days nothing is known and everyone attends all of them.
func (h *Hooks) Attended(ctx context.Context, db Querier, students []string, from, to time.Time) (map[string][]Period, error) {
	if h == nil || h.presence == nil || len(students) == 0 {
		return nil, nil
	}
	return h.presence.Attended(ctx, db, students, from, to)
}

// AtSchool tells on which half-days of a school day the student is at school by her week (people.WeekAttendance): both while nothing is known.
func (h *Hooks) AtSchool(ctx context.Context, db people.Querier, studentID string, day time.Time) (morning, afternoon bool, err error) {
	known, err := h.Attended(ctx, db, []string{studentID}, day, day.AddDate(0, 0, 1))
	if err != nil {
		return false, false, err
	}
	attends := All
	for _, p := range known[studentID] {
		attends = p.Attends
	}
	weekday := int(day.Weekday())
	return attends&HalfDay{Weekday: weekday}.Mask() != 0, attends&HalfDay{Weekday: weekday, Afternoon: true}.Mask() != 0, nil
}

// HalfDayEffects are the lines of every registered feature, in the order of the features. They say where and when the child is somewhere, so a
// guardian whom a pickup restriction names on one of the days or from a later one on reads none of them (REQ-CUST-SAFE-012), whatever feature writes them.
func (h *Hooks) HalfDayEffects(ctx context.Context, db Querier, now time.Time, c Change) ([]Effect, error) {
	if h == nil || len(h.effects) == 0 {
		return nil, nil
	}
	if c.Reader == "" {
		return nil, errors.New("halfdays: a preview without its reader")
	}
	named, err := people.RestrictedFor(ctx, db, people.Days{From: c.From(), To: c.To()}.Coming(now.In(clock.Zurich)), c.Reader)
	if err != nil || named[c.StudentID] {
		return nil, err
	}
	var out []Effect
	for _, e := range h.effects {
		lines, err := e.HalfDayEffects(ctx, db, now, c)
		if err != nil {
			return nil, err
		}
		out = append(out, lines...)
	}
	return out, nil
}

// HalfDaysChanged runs every registered Follower, in the order of the features.
func (h *Hooks) HalfDaysChanged(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c Change) error {
	if h == nil {
		return nil
	}
	for _, f := range h.follows {
		if err := f.HalfDaysChanged(ctx, tx, now, actor, c); err != nil {
			return err
		}
	}
	return nil
}

// HasTerms reports whether a feature keeps epochs.
func (h *Hooks) HasTerms() bool { return h != nil && h.terms != nil }

// NextEpochStart is Terms; ok is false while no feature keeps epochs.
func (h *Hooks) NextEpochStart(ctx context.Context, db Querier, day time.Time) (time.Time, bool, error) {
	if !h.HasTerms() {
		return time.Time{}, false, nil
	}
	return h.terms.NextEpochStart(ctx, db, day)
}
