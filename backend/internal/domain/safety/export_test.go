package safety

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Reported is what follows an absence that was reported or withdrawn just now, with the absences that the source knows.
func Reported(ctx context.Context, pool *pgxpool.Pool, calls *RollCalls, source presence.Source, f presence.AbsenceChanged) error {
	hooks := &presence.Hooks{}
	hooks.AddSource(source)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := reported(ctx, tx, hooks, f); err != nil {
			return err
		}
		return calls.expected(ctx, tx, f.At, f.StudentID)
	})
}

// Expected is what follows when a child is expected otherwise than before.
func Expected(ctx context.Context, pool *pgxpool.Pool, calls *RollCalls, now time.Time, student string) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return calls.expected(ctx, tx, now, student) }))
}

// HalfDaysChanged is what follows changed half-days of a student.
func HalfDaysChanged(ctx context.Context, pool *pgxpool.Pool, calls *RollCalls, now time.Time, student string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return follower{calls}.HalfDaysChanged(ctx, tx, now, "", halfdays.Change{StudentID: student})
	})
}

// Word is a statement of the tables of the verdict; times are "HH:MM" of one day.
type Word struct {
	What    byte // P seen, M missing, O taken back, D the end of the list, C a case is closed, E a case after an alarm
	Half    settings.Part
	At      string
	Who     string
	Decides bool
	Arrived string
	Held    string // of D
	Outcome string // of C
	Comes   string // when it reaches the school
}

// Known are the facts of a child on a day beside what was said, and how the list of a half-day looks at her.
type Known struct {
	Doubt, Noon   bool
	Rest          string
	Ticking       bool
	Excused, Trip bool
	Await         onsite.Await
	Been, Back    bool
}

// Verdict is everything that the one function says of a child on the list of a half-day.
type Verdict struct {
	State           safetyv1.RollCallState
	Result          string
	Open            bool // a case is open at the end of the day
	Source, Since   string
	Had, Lacks      string // who contradict each other
	Lacking, Doubt  bool
	Answered, Found string
}

var (
	wordKinds  = map[byte]wordKind{'E': wordAlarm, 'P': wordTick, 'M': wordTick, 'O': wordTick, 'D': wordDone, 'C': wordClosed}
	wordStates = map[byte]state{'P': statePresent, 'M': stateMissing, 'O': stateOpen}
)

func wordsFrom(list []Word) (out []word) {
	out = make([]word, 0, len(list))
	for i, x := range list {
		out = append(out, word{kind: wordKinds[x.What], half: x.Half, arrived: x.Arrived, decides: x.Decides, held: x.Held, outcome: x.Outcome,
			tick: tick{id: string(rune('a' + i)), state: wordStates[x.What], by: x.Who, userID: x.Who, tapped: clockOn(x.At)}})
	}
	return out
}

func clockOn(hhmm string) time.Time {
	at, err := time.Parse("15:04", hhmm)
	if err != nil {
		panic(err)
	}
	return midnight.Add(at.Sub(at.Truncate(24 * time.Hour)))
}

var midnight = time.Date(2027, 1, 12, 0, 0, 0, 0, clock.Zurich)

// Judge asks the one place that decides who is missing.
func Judge(k Known, list []Word, half settings.Part) Verdict { return Hear(k, list).Judge(half) }

// Heard is a day of a child with what was said of her.
type Heard struct {
	k   Known
	f   facts
	day moment // now
}

// Hear takes everything that was said of a child on a day.
func Hear(k Known, list []Word) Heard {
	f := facts{words: wordsFrom(list), doubt: k.Doubt, noon: k.Noon, rest: k.Rest}
	_, day := replay(f)
	return Heard{k, f, day}
}

// Judge is what the list of a half-day says.
func (h Heard) Judge(half settings.Part) (out Verdict) {
	k, pm := h.k, h.day
	m := onList(h.f, half)
	v := view{done: m.done != nil, ticking: k.Ticking, excused: k.Excused, trip: k.Trip, await: k.Await, been: k.Been, back: k.Back}
	out.State, out.Lacking, out.Doubt = m.state(v), m.lacking(v), m.doubt
	if m.done != nil {
		out.Result = m.result("")
	}
	if c := pm.case_; c != nil {
		out.Open, out.Source, out.Since = true, c.source, clockOf(c.first.tapped)
	}
	if m.had != nil {
		out.Had, out.Lacks = m.had.userID, m.lacks.userID
	}
	if a := m.answered(); a != nil {
		out.Answered = a.outcome
	}
	if pm.found != nil {
		out.Found = clockOf(pm.found.tapped)
	}
	return out
}

// Case is an open case of the walk.
type Case struct {
	Alarm bool
	Since string
}

// Over says which of the open cases of a child end by what was said of her, and whether another one stays.
func (h Heard) Over(open []Case) (left []Case, ended []Case, stays bool) {
	day := h.day
	if day.found == nil {
		return open, nil, true
	}
	var cases []*missingCase
	of := map[*missingCase]Case{}
	for _, c := range open {
		m := &missingCase{source: map[bool]string{true: sourceEvacuation, false: sourceRollCall}[c.Alarm], since: clockOn(c.Since)}
		cases, of[m] = append(cases, m), c
	}
	ends, stays := over(cases, day.found.tapped, &day)
	for _, m := range cases {
		if slices.Contains(ends, m) {
			ended = append(ended, of[m])
		} else {
			left = append(left, of[m])
		}
	}
	return left, ended, stays
}

// MissingText is what a stored notice about a child says.
func MissingText(payload []byte, first, last string) string {
	p, err := notify.ParseParams(payload)
	if err != nil {
		return err.Error()
	}
	return renderMissing(i18n.DeCH, notify.View{RelatedID: "x", Params: p, Student: &notify.Student{FirstName: first, LastName: last}}).What
}
