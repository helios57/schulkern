// Package presence answers one question for every feature: is a child expected at the school on this day and half-day, or not, and since when
// does the school know (ADR-24, synchronous needs; REQ-CUST-OPS-002, REQ-CUST-SAFE-001). The roll call, the care, the bus, the evacuation
// list and the day sheet ask here, so none of them reads another feature's tables and all of them agree.
//
// Core knows the school days (Monday to Friday inside a school year, without the holidays) and who is enrolled. What takes a child away comes
// from the enabled features: absences registers the reported absences as a Source; a late arrival, an early pickup and an excursion join as
// spans of the day with their slices. Which half-days a child attends at all comes from the feature that keeps the half-days (SetAttends), and
// where the morning ends from the setting *Mittag*.
// Everything is asked with the instant of the injected clock.
//
// The package also declares the fact StudentAbsenceChanged and what the features say about an absence before it is saved (Effects).
package presence

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Times of day are "HH:MM" and compare as text.
const (
	dayStart = "00:00"
	dayEnd   = "24:00"
)

// border is where the school's day parts into morning and afternoon: the setting *Mittag*, one time for every weekday.
func border(ctx context.Context, db Querier) (string, error) {
	at, err := settings.ReadNoon(ctx, db)
	if err != nil {
		return "", fmt.Errorf("presence: %w", err)
	}
	return at, nil
}

// Halves are the half-days of one day.
type Halves struct{ Morning, Afternoon bool }

// None and Whole are the two ends.
var (
	None  = Halves{}
	Whole = Halves{Morning: true, Afternoon: true}
)

// And, Or and Without combine two sets.
func (h Halves) And(o Halves) Halves {
	return Halves{h.Morning && o.Morning, h.Afternoon && o.Afternoon}
}

// Or is the union.
func (h Halves) Or(o Halves) Halves {
	return Halves{h.Morning || o.Morning, h.Afternoon || o.Afternoon}
}

// Without is h without the half-days of o.
func (h Halves) Without(o Halves) Halves {
	return Halves{h.Morning && !o.Morning, h.Afternoon && !o.Afternoon}
}

// Why says why a child is not expected.
type Why int

// The reasons, the one that weighs most first: a child who has left is not absent.
const (
	// Expected: she is expected.
	Expected Why = iota
	// NotEnrolled: she is not (or no longer) at the school on that day.
	NotEnrolled
	// NoSchool: a weekend, a holiday, or between two school years.
	NoSchool
	// NotHerHalfDay: school, but she does not attend this half-day.
	NotHerHalfDay
	// Absent: reported absent, and that report counts.
	Absent
	// OutWithSchool: away with the school (an excursion): expected there, not here.
	OutWithSchool
)

// Span takes a child away for a part of a day: whole half-days, or From inclusive, Until exclusive, "HH:MM".
type Span struct {
	StudentID   string
	Day         time.Time
	Halves      Halves
	From, Until string
	Why         Why
	// Since is when the school learned it.
	Since time.Time
}

// bounded is the span with its times: whole half-days meet at the border.
func (s Span) bounded(border string) Span {
	switch s.Halves {
	case Whole:
		s.From, s.Until = dayStart, dayEnd
	case Halves{Morning: true}:
		s.From, s.Until = dayStart, border
	case Halves{Afternoon: true}:
		s.From, s.Until = border, dayEnd
	}
	return s
}

// Source is a feature that takes children away for a part of a day.
type Source interface {
	// Away are the spans of the days from first to last for these students, in any order; they may overlap.
	Away(ctx context.Context, db Querier, first, last time.Time, students []string) ([]Span, error)
}

// Attends reads which half-days the students attend from first to last; the answer knows it for every one of them and every day.
type Attends func(ctx context.Context, db Querier, students []string, first, last time.Time) (func(student string, day time.Time) Halves, error)

// Half is a child on one half-day.
type Half struct {
	// Why is Expected, or why she is not.
	Why Why
	// Since is when the school learned of it, for Absent and OutWithSchool.
	Since time.Time
	// From and Until narrow an expected half-day: she comes at From (a late arrival), or leaves at Until (an early pickup); "" for the whole.
	From, Until string
}

// Expected reports whether she is expected for the half-day or a part of it.
func (h Half) Expected() bool { return h.Why == Expected }

// Day is a child on one day.
type Day struct{ Morning, Afternoon Half }

// AwayOn are the half-days on which she is away for the reason.
func (d Day) AwayOn(why Why) Halves { return Halves{d.Morning.Why == why, d.Afternoon.Why == why} }

// Absent reports whether she is reported absent and expected on neither half-day.
func (d Day) Absent() bool {
	return !d.Morning.Expected() && !d.Afternoon.Expected() && d.AwayOn(Absent) != None
}

// Hooks are what the enabled features registered, once at start (feature.Registrar); read-only afterwards. The zero value and nil know
// only core's facts.
type Hooks struct {
	sources []Source
	effects []Effects
	attends Attends
	middays Middays
	lunch   Lunch
}

// AddSource registers a feature that takes children away.
func (h *Hooks) AddSource(s Source) { h.sources = append(h.sources, s) }

// SetAttends sets where the half-days come from (ByWeek).
func (h *Hooks) SetAttends(a Attends) { h.attends = a }

// ByWeek reads the half-days from the feature that keeps them (halfdays.Presence): there a week is a mask, here each day has its two halves.
// A day about which nothing is known counts whole.
func ByWeek(h *halfdays.Hooks) Attends {
	return func(ctx context.Context, db Querier, students []string, first, last time.Time) (func(string, time.Time) Halves, error) {
		known, err := h.Attended(ctx, db, students, first, last.AddDate(0, 0, 1))
		if err != nil {
			return nil, fmt.Errorf("presence: reading the half-days: %w", err)
		}
		return func(student string, day time.Time) Halves {
			for _, p := range known[student] {
				if !day.Before(p.From) && day.Before(p.To) {
					on := func(afternoon bool) bool {
						return p.Attends&halfdays.HalfDay{Weekday: int(day.Weekday()), Afternoon: afternoon}.Mask() != 0
					}
					return Halves{Morning: on(false), Afternoon: on(true)}
				}
			}
			return Whole
		}, nil
	}
}

// SchoolDays are the days from first to last on which the school is open: Monday to Friday inside a school year, without the holidays.
func SchoolDays(ctx context.Context, db Querier, first, last time.Time) ([]time.Time, error) {
	rows, err := db.Query(ctx, `SELECT d FROM school_days($1::date, $2::date) d ORDER BY 1`, iso(first), iso(last))
	if err != nil {
		return nil, fmt.Errorf("presence: reading the school days: %w", err)
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return nil, fmt.Errorf("presence: reading the school days: %w", err)
	}
	return days, nil
}

// enrolledOn are those of the days, in order, on which the student is at the school as it is known on the first of them (attending_stays): also in a new
// school year whose classes are not entered yet.
func enrolledOn(ctx context.Context, db Querier, student string, days []time.Time) ([]time.Time, error) {
	rows, err := db.Query(ctx, `
		SELECT d FROM unnest($2::date[]) d WHERE EXISTS (
			SELECT 1 FROM attending_stays((SELECT min(x) FROM unnest($2::date[]) x)) WHERE student_id = $1::uuid AND period @> d) ORDER BY d`, student, days)
	if err != nil {
		return nil, fmt.Errorf("presence: reading the enrolments: %w", err)
	}
	if days, err = pgx.CollectRows(rows, pgx.RowTo[time.Time]); err != nil {
		return nil, fmt.Errorf("presence: reading the enrolments: %w", err)
	}
	return days, nil
}

// On tells for each student whether she is expected on the day. Every student asked for is in the answer.
func (h *Hooks) On(ctx context.Context, db Querier, day time.Time, students []string) (map[string]Day, error) {
	r, err := h.read(ctx, db, day, students)
	return r.days, err
}

// Slot is a school day with the half-days that the child attends.
type Slot struct {
	Day    time.Time
	Halves Halves
}

// SlotsOf are the school days from first to last on which the student is enrolled and attends a half-day: the days an absence can be about.
func (h *Hooks) SlotsOf(ctx context.Context, db Querier, student string, first, last time.Time) ([]Slot, error) {
	days, err := SchoolDays(ctx, db, first, last)
	if err != nil {
		return nil, err
	}
	return h.SlotsOn(ctx, db, student, days)
}

// SlotsOn are those of the days, in order, on which the student is enrolled and attends a half-day, whether the school is open or not.
func (h *Hooks) SlotsOn(ctx context.Context, db Querier, student string, days []time.Time) ([]Slot, error) {
	days, err := enrolledOn(ctx, db, student, days)
	if err != nil || len(days) == 0 {
		return nil, err
	}
	attends := func(string, time.Time) Halves { return Whole }
	if h != nil && h.attends != nil {
		if attends, err = h.attends(ctx, db, []string{student}, days[0], days[len(days)-1]); err != nil {
			return nil, err
		}
	}
	out := make([]Slot, 0, len(days))
	for _, d := range days {
		if halves := attends(student, d); halves != None {
			out = append(out, Slot{d, halves})
		}
	}
	return out, nil
}

// AbsentOn tells on which of the days, in order, the student is reported absent for every half-day that she attends.
func (h *Hooks) AbsentOn(ctx context.Context, db Querier, student string, days []time.Time) (map[time.Time]bool, error) {
	out := map[time.Time]bool{}
	if h == nil || len(h.sources) == 0 || len(days) == 0 {
		return out, nil
	}
	slots, err := h.SlotsOn(ctx, db, student, days)
	if err != nil {
		return nil, err
	}
	noon, err := border(ctx, db)
	if err != nil {
		return nil, err
	}
	spans := map[time.Time][]Span{}
	for _, s := range h.sources {
		list, err := s.Away(ctx, db, days[0], days[len(days)-1], []string{student})
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			spans[x.Day] = append(spans[x.Day], x.bounded(noon))
		}
	}
	for _, x := range slots {
		d := Day{half(x.Halves.Morning, spans[x.Day], dayStart, noon), half(x.Halves.Afternoon, spans[x.Day], noon, dayEnd)}
		out[x.Day] = d.Absent()
	}
	return out, nil
}

// NextDay is the first day from today on that an absence can be about: today until its last lesson is over, else the next school day of the
// child. ok is false when none is known within a year.
func (h *Hooks) NextDay(ctx context.Context, db Querier, student string, now time.Time) (day time.Time, ok bool, err error) {
	from, err := notOver(ctx, db, now)
	if err != nil {
		return from, false, err
	}
	slots, err := h.SlotsOf(ctx, db, student, from, from.AddDate(1, 0, 0))
	if err != nil || len(slots) == 0 {
		return from, false, err
	}
	return slots[0].Day, true, nil
}

// NextSchoolDay is NextDay of the school, whichever half-days a child attends.
func NextSchoolDay(ctx context.Context, db Querier, now time.Time) (day time.Time, ok bool, err error) {
	from, err := notOver(ctx, db, now)
	if err != nil {
		return from, false, err
	}
	days, err := SchoolDays(ctx, db, from, from.AddDate(1, 0, 0))
	if err != nil || len(days) == 0 {
		return from, false, err
	}
	return days[0], true, nil
}

// notOver is today until the last lesson of the school is over, else tomorrow.
func notOver(ctx context.Context, db Querier, now time.Time) (time.Time, error) {
	z := now.In(clock.Zurich)
	from := time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
	var over bool
	if err := db.QueryRow(ctx, `
		SELECT coalesce((SELECT max(ends_at) <= $2::time FROM time_windows WHERE grid_id = default_time_grid_id() AND weekday = extract(isodow FROM $1::date)), false)`,
		iso(from), z.Format("15:04")).Scan(&over); err != nil {
		return from, fmt.Errorf("presence: reading the time windows: %w", err)
	}
	if over {
		from = from.AddDate(0, 0, 1)
	}
	return from, nil
}

// Now tells for each student whether she is expected at this instant, on the half-day it lies in.
func (h *Hooks) Now(ctx context.Context, db Querier, now time.Time, students []string) (map[string]Half, error) {
	z := now.In(clock.Zurich)
	at := z.Format("15:04")
	r, err := h.read(ctx, db, time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC), students)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Half, len(r.days))
	for id, d := range r.days {
		half := d.Morning
		if at >= r.border {
			half = d.Afternoon
		}
		if half.Expected() {
			if s, ok := weightiest(r.spans[id], func(s Span) bool { return s.From <= at && at < s.Until }); ok {
				half.Why, half.Since = s.Why, s.Since
			}
		}
		out[id] = half
	}
	return out, nil
}

// reading is what read found for one day.
type reading struct {
	border string
	spans  map[string][]Span
	// timed are those of the spans that have times of their own, not whole half-days.
	timed map[string][]Span
	days  map[string]Day
}

func (h *Hooks) read(ctx context.Context, db Querier, day time.Time, students []string) (r reading, err error) {
	r = reading{border: settings.DefaultNoon, spans: map[string][]Span{}, timed: map[string][]Span{}, days: make(map[string]Day, len(students))}
	if len(students) == 0 {
		return r, nil
	}
	open, err := SchoolDays(ctx, db, day, day)
	if err != nil {
		return r, err
	}
	rows, err := db.Query(ctx, `SELECT DISTINCT student_id::text FROM attending_stays($2::date) WHERE student_id = ANY($1::uuid[]) AND period @> $2::date`, students, iso(day))
	if err != nil {
		return r, fmt.Errorf("presence: reading the enrolments: %w", err)
	}
	enrolled, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return r, fmt.Errorf("presence: reading the enrolments: %w", err)
	}
	attends := func(string, time.Time) Halves { return Whole }
	if h != nil && len(open) > 0 && len(enrolled) > 0 {
		if r.border, err = border(ctx, db); err != nil {
			return r, err
		}
		if h.attends != nil {
			if attends, err = h.attends(ctx, db, enrolled, day, day); err != nil {
				return r, err
			}
		}
		for _, s := range h.sources {
			list, err := s.Away(ctx, db, day, day, enrolled)
			if err != nil {
				return r, err
			}
			for _, x := range list {
				r.spans[x.StudentID] = append(r.spans[x.StudentID], x.bounded(r.border))
				if x.Halves == None {
					r.timed[x.StudentID] = append(r.timed[x.StudentID], x)
				}
			}
		}
	}
	for _, id := range students {
		switch {
		case !slices.Contains(enrolled, id):
			r.days[id] = Day{Half{Why: NotEnrolled}, Half{Why: NotEnrolled}}
			delete(r.spans, id)
		case len(open) == 0:
			r.days[id] = Day{Half{Why: NoSchool}, Half{Why: NoSchool}}
		default:
			has := attends(id, day)
			r.days[id] = Day{half(has.Morning, r.spans[id], dayStart, r.border), half(has.Afternoon, r.spans[id], r.border, dayEnd)}
		}
	}
	return r, nil
}

// weightiest is the span that says most among those that fit: the reason that weighs most (Why), of two alike the one the school has known
// longest. A child who is ill this morning is ill, although she was entered for a trip weeks ago.
func weightiest(spans []Span, fits func(Span) bool) (best Span, ok bool) {
	for _, s := range spans {
		if fits(s) && (!ok || s.Why < best.Why || (s.Why == best.Why && s.Since.Before(best.Since))) {
			best, ok = s, true
		}
	}
	return best, ok
}

// half joins the spans of a child inside one half-day [from, until). Together they may cover it, or its beginning or its end; a gap in the
// middle (the dentist from nine to ten) leaves her expected, and Now knows of it.
func half(attends bool, spans []Span, from, until string) Half {
	if !attends {
		return Half{Why: NotHerHalfDay}
	}
	if s, ok := weightiest(spans, func(s Span) bool { return s.From <= from && s.Until >= until }); ok {
		return Half{Why: s.Why, Since: s.Since}
	}
	// Several that cover it only together: the reason that weighs most, and the school knows all of it since the last of them.
	start, end := from, until
	h := Half{Why: OutWithSchool}
	used := func(s Span) {
		h.Why = min(h.Why, s.Why)
		if s.Since.After(h.Since) {
			h.Since = s.Since
		}
	}
	for moved := true; moved && start < end; {
		moved = false
		for _, s := range spans {
			if s.From <= start && s.Until > start {
				start, moved = s.Until, true
				used(s)
			}
			if s.Until >= end && s.From < end {
				end, moved = s.From, true
				used(s)
			}
		}
	}
	if start >= end {
		return h
	}
	h = Half{}
	if start > from {
		h.From = start
	}
	if end < until {
		h.Until = end
	}
	return h
}

func iso(t time.Time) string { return t.Format(time.DateOnly) }

// FactAbsenceChanged is the name of the fact that a child's absences changed (REALTIME-AND-TRANSPORT §2).
const FactAbsenceChanged = "StudentAbsenceChanged"

// AbsenceChanged is that fact: the school days on which she is absent for other half-days than before. It carries neither the category nor
// the note nor who reported it; a handler that needs more has no right to it. The handlers run in the reporting transaction.
type AbsenceChanged struct {
	StudentID string
	// Days are in order, each with a difference.
	Days []DayChange
	// ActorUserID made the change, for what a handler writes in her name.
	ActorUserID string
	// At is the instant of the change.
	At time.Time
}

// DayChange is one day before and after.
type DayChange struct {
	Day           time.Time
	Before, After Halves
}

// FactName implements feature.Fact.
func (AbsenceChanged) FactName() string { return FactAbsenceChanged }

// FactAbsencesFollow is the name of AbsencesFollow.
const FactAbsencesFollow = "AbsencesFollow"

// AbsencesFollow comes before the AbsenceChanged of several children in one transaction: a feature that an absence touches locks now what it needs of
// all of them, so it never waits for one child while it holds another.
type AbsencesFollow struct{ StudentIDs []string }

// FactName implements feature.Fact.
func (AbsencesFollow) FactName() string { return FactAbsencesFollow }

// AbsencePlan is an absence that somebody is about to report, on the school days it counts for.
type AbsencePlan struct {
	StudentID string
	Days      []DayChange
	Locale    i18n.Locale
	// Reader is the account that reads the lines (AbsenceEffects).
	Reader string
}

// Effect is one line of what follows by itself, already in the reader's language, as a notice is: the feature that owns it writes it, so the
// page loads no code of that feature.
type Effect struct {
	Title, Text string
	// Warning is what she should know before she reports (the cutoff of the lunch has passed); "" for none.
	Warning string
	// ToDo tells that nothing follows by itself: the Warning is what the family still has to do (telling the bus).
	ToDo bool
}

// Effects is a feature that an absence touches.
type Effects interface {
	AbsenceEffects(ctx context.Context, db Querier, now time.Time, p AbsencePlan) ([]Effect, error)
}

// AddEffects registers a feature that an absence touches.
func (h *Hooks) AddEffects(e Effects) { h.effects = append(h.effects, e) }

// AbsenceEffects are the lines of every registered feature, in the order of the features. A guardian whom a pickup restriction names on one of the
// days or from a later one on reads none of them (REQ-CUST-SAFE-012), whatever feature writes them.
func (h *Hooks) AbsenceEffects(ctx context.Context, db Querier, now time.Time, p AbsencePlan) ([]Effect, error) {
	if h == nil || len(h.effects) == 0 {
		return nil, nil
	}
	if p.Reader == "" {
		return nil, errors.New("presence: a preview without its reader")
	}
	if len(p.Days) == 0 {
		return nil, nil
	}
	named, err := people.RestrictedFor(ctx, db, people.Days{From: p.Days[0].Day, To: p.Days[len(p.Days)-1].Day.AddDate(0, 0, 1)}.Coming(now.In(clock.Zurich)), p.Reader)
	if err != nil || named[p.StudentID] {
		return nil, err
	}
	var out []Effect
	for _, e := range h.effects {
		lines, err := e.AbsenceEffects(ctx, db, now, p)
		if err != nil {
			return nil, err
		}
		out = append(out, lines...)
	}
	return out, nil
}
