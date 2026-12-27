package safety_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Two people differ before the end of the list: both words stand beside the child, the list is not finished before somebody says which holds, and when it comes to
// light only after the end she stays missing and the team is reminded at once (R3), in whatever order the ticks arrive. The last word of one person counts alone.
func TestRollCall_twoDiffer(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	emma := s.id("Emma Vogel")
	s.must(s.mark(daniel, said(s.julia, isHere, 7*time.Minute), said(emma, isHere, 7*time.Minute)))
	s.must(s.mark(petra, said(s.julia, isMissing, 5*time.Minute)))
	s.must(s.mark(daniel, said(emma, isMissing, 5*time.Minute)))
	if e := s.row(petra, emma); e.State != isMissing || e.MissedBy != "" {
		t.Errorf("Daniel corrects himself: %v", e)
	}
	e := s.row(karin, s.julia)
	if e.State != isMissing || e.SeenBy != "Daniel Ryser" || e.Seen != "08:03" || e.MissedBy != "Petra Lang" || e.Missed != "08:05" || len(e.Marks) != 2 {
		t.Fatalf("Daniel has seen her, Petra misses her: %v", e)
	}
	s.everybody(daniel)
	for _, missing := range [][]string{{emma}, {emma, s.julia}} {
		want(t, "the end before somebody has decided", s.finish(daniel, missing...), codes.Aborted, "stale")
	}
	s.must(s.mark(karin, decide(s.julia, isMissing)))
	s.must(s.finish(daniel, emma, s.julia))
	if e := s.row(karin, s.julia); e.State != isMissing || e.MissedBy != "" {
		t.Errorf("decided: %v", e)
	}

	for _, first := range []safetyv1.RollCallState{isHere, isMissing} {
		s := newCheckIn(t, true, false)
		s.everybody(daniel, s.julia)
		here := func() { s.must(s.mark(daniel, said(s.julia, isHere, s.clock.Now().Sub(s.on("08:03"))))) }
		lacks := func() { s.must(s.mark(petra, said(s.julia, isMissing, s.clock.Now().Sub(s.on("08:05"))))) }
		if first == isHere {
			here()
			s.must(s.finish(daniel))
		} else {
			lacks()
			s.must(s.finish(daniel, s.julia))
		}
		s.at(12, "08:20")
		if first == isHere {
			lacks()
		} else {
			here()
		}
		s.hears("parents", "Katrin", "Urs")
		if e, c := s.row(karin, s.julia), s.open(karin); e.State != isMissing || e.MissedBy != "Petra Lang" || c == nil || c.DecidePart != morning || len(c.Said) != 2 || c.Said[0].By != "Daniel Ryser" {
			t.Errorf("%v first: %v, the case %v", first, e, c)
		} else if mine, _ := s.read(katrin, c.Id); len(mine.GetSaid()) != 0 || mine.GetDecidePart() != 0 {
			t.Errorf("her mother reads who has seen her and who not: %v", mine)
		}
		if s.open(daniel) == nil || s.open(petra) == nil || s.row(daniel, s.julia).CaseId == "" || s.row(petra, s.julia).CaseId == "" {
			t.Errorf("%v first: one of the team does not read the case about which she decides", first)
		}
		if c := s.open(karin); c.OpenedBy != map[bool]string{true: "Petra Lang", false: "Daniel Ryser"}[first == isHere] {
			t.Errorf("%v first: reported by %q", first, c.OpenedBy)
		}
		if got := s.heard("closed"); len(got) != 0 {
			t.Errorf("%v first: %v hear that she is found", first, got)
		}
		s.forget()
		s.due()
		if got := s.reminded(); !slices.Contains(got, "Daniel") || !slices.Contains(got, "Petra") {
			t.Errorf("%v first: two differ, and %v hear it", first, got)
		}
		s.must(s.mark(karin, decide(s.julia, first)))
		if gone := s.open(karin) != nil; gone != (first == isMissing) || s.row(karin, s.julia).MissedBy != "" {
			t.Errorf("%v first: decided so: %v", first, s.row(karin, s.julia))
		}
		s.forget()
		s.at(12, "08:35")
		s.due()
		if got := s.reminded(); len(got) != 0 {
			t.Errorf("%v first: decided, and %v are reminded", first, got)
		}
	}
}

func decide(student string, state safetyv1.RollCallState) *safetyv1.RollCallMark {
	m := said(student, state, 0)
	m.Decides = true
	return m
}

// A decision on the page of the case names what it answers, so it is later also when both are of the same instant.
func TestRollCall_decidedAtTheSameInstant(t *testing.T) {
	t.Parallel()
	for range 8 { // the IDs are random
		s := newCheckIn(t, true, false)
		s.everybody(daniel)
		s.must(s.mark(daniel, said(s.julia, isHere, 0)))
		s.must(s.finish(daniel))
		s.at(12, "08:20")
		s.must(s.mark(daniel, said(s.julia, isHere, time.Minute)))
		s.must(s.mark(petra, said(s.julia, isMissing, 0)))
		c := s.open(daniel)
		if c == nil || c.DecidePart != morning {
			t.Fatalf("two differ: %v", c)
		}
		m := decide(s.julia, isHere)
		for _, x := range c.Said {
			m.Replaces = append(m.Replaces, x.Id)
		}
		s.must(s.mark(daniel, m))
		if left := s.open(karin); left != nil {
			t.Fatalf("decided, and her case is open: %v", left.Said)
		}
	}
}

// A tick that names itself, one that nobody knows or one that comes later in the call is refused, and the list still opens (blocker 2 of the review).
func TestRollCall_replacesOnlyWhatIsKnown(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	own, a, b := said(s.julia, isHere, 0), said(s.julia, isHere, 0), said(s.julia, isMissing, 0)
	own.Replaces, a.Replaces, b.Replaces = []string{own.Id}, []string{b.Id}, []string{a.Id}
	for name, marks := range map[string][]*safetyv1.RollCallMark{"itself": {own}, "each other": {a, b}, "nobody knows it": {said(s.julia, isHere, 0, key())}} {
		want(t, name, s.mark(daniel, marks...), codes.InvalidArgument, "replaces")
	}
	open := decide(s.julia, isOpen)
	want(t, "nothing is decided", s.mark(daniel, open), codes.InvalidArgument, "decides")
	if e := s.row(daniel, s.julia); e.State != isOpen || len(e.Marks) != 0 {
		t.Errorf("%v", e)
	}
	// Two taps of a slow device in one call: the second one is later, although its clock says the same.
	first := said(s.julia, isMissing, time.Minute)
	s.must(s.mark(daniel, first, said(s.julia, isHere, 2*time.Minute, first.Id)))
	if e := s.row(daniel, s.julia); e.State != isHere {
		t.Errorf("the answer to a tick is later than it: %v", e)
	}
}

// Late, and then gone (blocker 1 of the review): the office hears it at once, and the list keeps that she came late.
func TestRollCall_lateThenGone(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.everybody(daniel, s.julia)
	s.must(s.finish(daniel, s.julia))
	s.at(12, "10:10")
	s.must(s.mark(daniel, said(s.julia, isHere, 0)))
	s.at(12, "10:20")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	if c := s.open(karin); c == nil || c.Source != safetyv1.MissingSource_MISSING_SOURCE_GONE || c.Escalated != "10:20" {
		t.Errorf("late, then gone: %v", c)
	}
	if got := s.result(s.julia); got != "LATE" {
		t.Errorf("the list says %q", got)
	}
}

// Somebody ticks or finishes while the reminder waits for its turn (blocker 4 of the review): it says what holds then, and plans the next look from that.
func TestRollCall_remindedOfWhatHolds(t *testing.T) {
	t.Parallel()
	during := func(s *checkIn, what func() error) {
		t.Helper()
		ctx := t.Context()
		hold, err := s.pool.Begin(ctx)
		s.must(err)
		defer func() { _ = hold.Rollback(ctx) }()
		if _, err := hold.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('safety.roll_calls'))`); err != nil {
			t.Fatal(err)
		}
		waiting := func(n string) {
			testfx.Eventually(t, "they wait for the list", func() bool {
				return s.text(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == n
			})
		}
		done := make(chan error, 1)
		go func() { done <- what() }()
		waiting("1")
		looked := make(chan struct{})
		go func() { defer close(looked); s.due() }()
		waiting("2")
		s.must(hold.Commit(ctx))
		s.must(<-done)
		<-looked
	}
	start := func() *checkIn {
		s := newCheckIn(t, false, false)
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		s.forget()
		s.at(12, "08:15")
		return s
	}

	s := start()
	during(s, func() error { return s.mark(daniel, said(s.julia, isHere, 0)) })
	if got := s.reminded(); len(got) != 0 {
		t.Errorf("a: she was ticked meanwhile, and %v are reminded", got)
	}

	s = start()
	during(s, func() error { return s.finish(daniel, s.julia) })
	if got := s.reminded(); len(got) != 0 {
		t.Errorf("b: the list is finished and her parents are alarmed, and %v are reminded", got)
	}

	s = start()
	s.must(s.mark(daniel, said(s.julia, isHere, 0)))
	during(s, func() error { return s.mark(daniel, said(s.id("Emma Vogel"), isMissing, 0)) })
	s.forget()
	s.at(12, "08:21")
	s.due()
	if got := s.reminded(); !slices.Contains(got, "Daniel") {
		t.Errorf("c: another child was marked while the look found nothing, and only %v hear it", got)
	}

	// The deadline itself.
	s = start()
	s.must(s.mark(daniel, said(s.julia, isHere, 0)))
	s.exec(`DELETE FROM background_jobs`)
	s.run(s.rolls.PlanDay, "")
	s.at(12, "08:30")
	during(s, func() error { return s.finish(daniel) })
	if got := s.reminded(); slices.Contains(got, "Daniel") {
		t.Errorf("the list was finished at its deadline, and %v are reminded", got)
	}
}

// Who was there in the morning and is not there after noon (R6): gone when she stays at the school over noon, else she did not arrive and her parents have their time.
func TestRollCall_afterNoon(t *testing.T) {
	t.Parallel()
	for _, stays := range []bool{false, true} {
		s := newCheckIn(t, true, false)
		s.everybody(daniel)
		s.must(s.finish(daniel))
		if stays {
			s.presence.SetLunch(func(context.Context, presence.Querier, time.Time, []string) (map[string]bool, error) {
				return map[string]bool{s.julia: true}, nil
			})
		}
		s.at(12, "13:40")
		s.half = afternoon
		s.everybody(daniel, s.julia)
		s.must(s.finish(daniel, s.julia))
		c, source := s.open(karin), safetyv1.MissingSource_MISSING_SOURCE_ROLL_CALL
		if stays {
			source = safetyv1.MissingSource_MISSING_SOURCE_GONE
		}
		if c == nil || c.Source != source || (c.Escalated != "") != stays || (c.WindowEnds != "") == stays {
			t.Errorf("she stays over noon %t: %v", stays, c)
		}
	}
}

// Nobody has ticked her in the morning, the level has no deadline: the team is reminded in the afternoon, once for the list, until it is finished (R8).
func TestRollCall_doubtOfTheMorning(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.exec(`UPDATE roll_call_rules SET morning_due = '', afternoon_due = ''`)
	s.exec(`DELETE FROM background_jobs`)
	s.run(s.rolls.PlanDay, "")
	s.everybody(daniel, s.julia)
	s.at(12, "13:59")
	s.due()
	s.hears("parents")
	if got := s.reminded(); !slices.Contains(got, "Daniel") {
		t.Errorf("nobody knows of her since the morning, and only %v hear it", got)
	}
	s.half = afternoon
	s.everybody(daniel, s.julia)
	s.must(s.finish(daniel, s.julia))
	s.forget()
	s.at(12, "14:20")
	s.due()
	if got := s.reminded(); len(got) != 0 {
		t.Errorf("finished, and %v are reminded", got)
	}
}

func (s *checkIn) on(at string) time.Time {
	s.t.Helper()
	out, err := time.ParseInLocation("2006-01-02 15:04", s.clock.Now().Format(time.DateOnly)+" "+at, s.clock.Now().Location())
	s.must(err)
	return out
}

// Who was seen by nobody in the morning is not there in the afternoon by default: she stayed open, or was marked missing on a list that nobody finished (review C3).
func TestRollCall_nobodySawHerInTheMorning(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	emma := s.id("Emma Vogel")
	s.absent.list = []presence.Span{{StudentID: emma, Day: tuesday, From: "07:30", Until: "10:00", Why: presence.Absent}}
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	s.at(12, "13:40")
	s.half = afternoon
	if s.row(daniel, s.julia).State != isOpen || s.row(daniel, emma).State != isOpen {
		t.Errorf("nobody finished the morning: Julia %v, Emma %v", s.row(daniel, s.julia).State, s.row(daniel, emma).State)
	}
	want(t, "the end without a look at them", s.finish(daniel), codes.Aborted, "stale")
	s.must(s.finish(daniel, s.julia, emma))
	s.hears("parents", "Katrin", "Markus", "Silvia", "Urs")
}

// A report after the end always opens a case, also about a child whom nobody expects at the moment: then the team decides whether the parents are alarmed. A mark
// from before the end about a child who comes later alarms nobody (review C2).
func TestRollCall_reportedWhileExcused(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	emma, marco := s.id("Emma Vogel"), s.id("Marco Bieri")
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, From: "10:00", Until: "10:30", Why: presence.Absent}, {StudentID: emma, Day: tuesday, From: "11:00", Until: "12:00", Why: presence.Absent},
		{StudentID: marco, Day: tuesday, From: "07:30", Until: "11:30", Why: presence.Absent}}
	s.everybody(daniel, marco)
	s.must(s.finish(daniel))
	s.at(12, "10:20")
	s.must(s.mark(petra, said(marco, isMissing, 2*time.Hour+15*time.Minute)))
	if e := s.row(daniel, marco); e.State != isOpen || e.CaseId != "" || !e.AwayNow {
		t.Errorf("marked at 08:05 although he comes at 11:30: %v", e)
	}
	s.must(s.mark(daniel, said(s.julia, isMissing, 0, s.row(daniel, s.julia).Marks...)))
	c := s.open(karin)
	if c == nil || c.StudentId != s.julia || !c.ParentsWait || s.row(daniel, s.julia).State != isMissing {
		t.Fatalf("reported while she is away until 10:30: %v", c)
	}
	s.hears("parents")
	s.hears("opened", "Claudia", "Karin", "Petra") // Daniel has reported it himself
	s.must(s.tell(daniel, c.Id))
	s.hears("parents", "Katrin", "Urs")
	s.at(12, "11:05")
	s.must(s.mark(daniel, said(emma, isMissing, 0, s.row(daniel, emma).Marks...)))
	if e := s.row(daniel, emma); e.State != isMissing || !e.ParentsWait {
		t.Errorf("reported after she was to be fetched: %v", e)
	}
}

// The case is closed because her absence was reported, and then the absence is taken back: somebody is reminded (review C2). One that was closed with where she is
// reminds nobody, and stands beside her name in the afternoon (review C7).
func TestRollCall_closedCases(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.lostAt(12, "08:10")
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
	fact := func() {
		t.Helper()
		s.must(safety.Reported(context.Background(), s.pool, s.rolls, s.absent, presence.AbsenceChanged{StudentID: s.julia, ActorUserID: s.id("Katrin Widmer"), At: s.clock.Now()}))
	}
	s.at(12, "08:12")
	fact()
	if s.open(karin) != nil || s.row(daniel, s.julia).State != isExcused {
		t.Fatalf("reported absent: %v", s.row(daniel, s.julia))
	}
	s.absent.list = nil
	s.at(12, "09:00")
	fact()
	s.due()
	if e := s.row(daniel, s.julia); e.State != isOpen || len(s.reminded()) == 0 {
		t.Errorf("the absence was taken back: %v, %v hear it", e, s.reminded())
	}

	s = newCheckIn(t, false, false)
	c := s.lostAt(12, "08:10")
	s.at(12, "08:20")
	s.must(second(s.missing.CloseMissingCase(s.as(karin), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id, Outcome: safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED, Note: "krank"})))
	s.at(12, "08:40")
	s.due()
	if e := s.row(daniel, s.julia); e.State != isOpen || e.Answer != safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED || e.Answered != "08:20" || len(s.reminded()) != 0 {
		t.Errorf("excused on the phone: %v, %v hear it", e, s.reminded())
	}
	s.half = afternoon
	s.at(12, "13:40")
	if e := s.row(daniel, s.julia); e.State != isOpen || e.Answered != "08:20" {
		t.Errorf("in the afternoon: %v", e)
	}
	s.must(s.mark(daniel, said(s.julia, isHere, 0)))
	if e := s.row(daniel, s.julia); e.State != isHere || e.Answered != "" {
		t.Errorf("she has come: %v", e)
	}

	// Found: on the finished list she is there.
	s.half = morning
	c = s.lostAt(13, "08:10")
	s.must(second(s.missing.CloseMissingCase(s.as(karin), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id})))
	if e := s.row(daniel, s.julia); e.State != isHere {
		t.Errorf("found: %v", e)
	}
}

// A phone without a network has "missing since" and "is here again" and sends them later (review of round 3): together they alarm nobody, one after the other the
// second ends the case and whoever was alarmed hears it. What a second person missed before the case was closed opens no other and stands on it.
func TestRollCall_outOfADeadSpot(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"GONE", "ROLL_CALL"} {
		start := func() *checkIn {
			s := newCheckIn(t, true, false)
			if source == "ROLL_CALL" { // she is excused when the list ends, and expected later
				s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
			}
			s.everybody(daniel)
			s.must(s.finish(daniel))
			s.absent.list = nil
			s.at(12, "10:50")
			return s
		}
		s := start()
		gone := said(s.julia, isMissing, 30*time.Minute)
		s.must(s.mark(daniel, gone, said(s.julia, isHere, 10*time.Minute, gone.Id)))
		if e := s.row(daniel, s.julia); e.State != isHere || s.open(karin) != nil {
			t.Errorf("%s, both in one call: %v", source, e)
		}
		s.hears("parents")

		s = start()
		gone = said(s.julia, isMissing, 10*time.Minute)
		s.must(s.mark(daniel, gone))
		c := s.open(karin)
		if c == nil || c.Since != "10:40" {
			t.Fatalf("%s, the report alone: %v", source, c)
		}
		s.at(12, "10:55")
		s.must(s.mark(petra, said(s.julia, isMissing, 20*time.Minute))) // before that report nobody knew of: it is the same case
		s.must(s.mark(daniel, said(s.julia, isHere, 11*time.Minute, gone.Id)))
		if e := s.row(daniel, s.julia); e.State != isHere || s.open(karin) != nil {
			t.Errorf("%s, one after the other: %v", source, e)
		}
		s.hears("parents", "Katrin", "Urs")
		if got := s.heard("closed"); !slices.Contains(got, "Katrin") || !slices.Contains(got, "Urs") {
			t.Errorf("%s: %v hear that she is found", source, got)
		}
		if got := s.text(`SELECT string_agg(source, ',') FROM missing_child_cases`); got != source {
			t.Errorf("the cases: %s, want one %s", got, source)
		}
	}

	for _, how := range []safetyv1.MissingOutcome{safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED, safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND} {
		s := newCheckIn(t, false, false)
		s.must(s.finish(daniel))
		s.at(12, "10:20")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		c := s.open(karin)
		s.at(12, "10:30")
		s.must(second(s.missing.CloseMissingCase(s.as(karin), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id, Outcome: how})))
		s.forget()
		s.at(12, "10:50")
		s.must(s.mark(petra, said(s.julia, isMissing, 25*time.Minute)))
		s.hears("parents")
		if s.open(karin) != nil {
			t.Errorf("%v: a report from before the closing opens another case", how)
		}
		got, err := s.read(karin, c.Id)
		s.must(err)
		if len(got.Said) != 2 || got.Said[1].By != "Petra Lang" || got.Said[1].Clock != "10:25" {
			t.Errorf("%v: the case says %v", how, got.Said)
		}
		if mine, _ := s.read(katrin, c.Id); len(mine.GetSaid()) != 0 {
			t.Errorf("her mother reads who else had missed her: %v", mine)
		}
		s.must(s.mark(petra, said(s.julia, isMissing, 5*time.Minute)))
		if s.open(karin) == nil {
			t.Errorf("%v: a report from after the closing opens none", how)
		}
	}

	// What was missed in the morning arrives when she has been seen in the afternoon.
	s := newCheckIn(t, false, false)
	s.must(s.finish(daniel))
	s.at(12, "13:40")
	s.half = afternoon
	s.must(s.mark(daniel, said(s.julia, isHere, 0)))
	s.half = morning
	s.must(s.mark(petra, said(s.julia, isMissing, 2*time.Hour+40*time.Minute)))
	s.hears("parents")
	if e := s.row(petra, s.julia); e.State != isHere || s.open(karin) != nil {
		t.Errorf("seen in the afternoon already: %v", e)
	}
}

// While the police looks for a child a sighting only stands on her case, and a later report takes it off: calling the police off does not close the case then.
func TestRollCall_seenAndGoneAgain(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	c := s.lostAt(12, "08:10")
	s.must(s.police(karin, c.Id, true))
	s.at(12, "08:40")
	s.must(s.mark(daniel, said(s.julia, isHere, 5*time.Minute, s.row(daniel, s.julia).Marks...)))
	if got := s.open(karin); got == nil || got.Seen.GetClock() != "08:35" {
		t.Fatalf("seen while the police looks for her: %v", got)
	}
	s.at(12, "08:50")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0, s.row(daniel, s.julia).Marks...)))
	if got := s.open(karin); got == nil || got.Seen != nil {
		t.Errorf("gone again: %v", got)
	}
	s.at(12, "08:55")
	s.must(s.mark(daniel, said(s.julia, isHere, 0, s.row(daniel, s.julia).Marks...)))
	if got := s.open(karin); got == nil || got.Seen.GetClock() != "08:55" {
		t.Fatalf("seen again: %v", got)
	}
	s.at(12, "08:56")
	s.must(s.mark(daniel, said(s.julia, isOpen, 0, s.row(daniel, s.julia).Marks...)))
	if got := s.open(karin); got == nil || got.Seen != nil {
		t.Errorf("that sighting is taken back: %v", got)
	}
	s.must(s.police(karin, c.Id, false))
	if s.open(karin) == nil {
		t.Error("the police is called off, and nobody looks for her any more")
	}
}

// Marked missing, and nobody finishes the list (review K2): the team hears it after the take-over time, then the school admins too, also where the level has no
// deadline, until the list is finished or the mark is taken back. An excuse for the last hour answers nothing about the hours before it (K1).
func TestRollCall_markedOnAnOpenList(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.exec(`UPDATE roll_call_rules SET morning_due = ''`)
	s.exec(`DELETE FROM background_jobs`)
	mark := said(s.julia, isMissing, 0)
	s.must(s.mark(daniel, mark))
	s.due()
	if got := s.reminded(); len(got) != 0 {
		t.Errorf("while the team is still ticking: %v", got)
	}
	s.at(12, "08:15")
	s.due()
	if got := s.reminded(); !slices.Equal(got, []string{"Andrea", "Claudia", "Daniel", "Petra"}) {
		t.Errorf("after the take-over time: %v", got)
	}
	s.at(12, "08:20")
	s.due()
	if got := s.reminded(); !slices.Contains(got, "Karin") {
		t.Errorf("after another one: %v", got)
	}
	s.hears("parents")
	s.must(s.mark(daniel, said(s.julia, isHere, 0, mark.Id)))
	s.forget()
	for _, at := range []string{"08:25", "08:40"} {
		s.at(12, at)
		s.due()
	}
	if got := s.reminded(); len(got) != 0 {
		t.Errorf("she is there: %v", got)
	}
	s.must(s.mark(daniel, said(s.julia, isMissing, 0, s.row(daniel, s.julia).Marks...)))
	s.at(12, "08:45")
	s.due()
	if len(s.reminded()) == 0 {
		t.Error("marked again, and nobody hears it")
	}
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, From: "11:00", Until: "12:00", Why: presence.Absent}}
	s.at(12, "13:40")
	s.half = afternoon
	if e := s.row(daniel, s.julia); e.State != isOpen {
		t.Errorf("marked missing at eight, excused from eleven to twelve, and in the afternoon she is there by default: %v", e)
	}
}

// Everything ends (review C5, C6): an absence for its day closes a case of yesterday, leaving the school every one; the parents have no card of an old case while
// the child is excused or there is no school; and nobody is called at night.
func TestRollCall_everythingEnds(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, true)
	ctx := context.Background()
	c := s.lostAt(12, "08:10")
	s.must(s.tell(petra, c.Id))
	cards := func() int {
		t.Helper()
		out, err := s.missing.ListOpenCases(s.as(katrin), &safetyv1.ListOpenCasesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return len(out.Cases)
	}
	s.at(13, "09:00")
	if cards() != 1 {
		t.Error("an old case of a child who is expected is no card of her mother")
	}
	wednesday := tuesday.AddDate(0, 0, 1)
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: wednesday, Halves: presence.Whole, Why: presence.Absent}}
	if cards() != 0 || s.open(karin) == nil {
		t.Error("she is excused today: the card of her mother stands, or the office does not see the case any more")
	}
	s.absent.list = nil
	s.at(16, "09:00") // Saturday
	if cards() != 0 || s.open(karin) == nil {
		t.Error("no school today: the card of her mother stands, or the office does not see the case any more")
	}
	s.must(s.police(karin, c.Id, true))
	if cards() != 1 {
		t.Error("the police looks for her, and on a Saturday her mother has no card")
	}
	s.must(s.police(karin, c.Id, false))
	s.at(13, "09:00")
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
	s.must(safety.Reported(ctx, s.pool, s.rolls, s.absent, presence.AbsenceChanged{StudentID: s.julia, ActorUserID: s.id("Katrin Widmer"), At: s.clock.Now()}))
	if s.open(karin) != nil {
		t.Error("the absence of yesterday was entered, and the case of yesterday stays open")
	}
	s.absent.list = nil

	// One who was there and is gone too.
	s.at(13, "09:02")
	s.must(s.finish(daniel))
	s.at(13, "09:10")
	s.must(s.mark(daniel, said(s.id("Emma Vogel"), isMissing, 0)))
	if got := s.text(`SELECT string_agg(source, ',') FROM missing_child_cases WHERE closed_at IS NULL`); got != "GONE" {
		t.Fatalf("the open cases: %s, want one GONE", got)
	}
	s.absent.list = []presence.Span{{StudentID: s.id("Emma Vogel"), Day: wednesday, Halves: presence.Whole, Why: presence.Absent}}
	s.must(safety.Reported(ctx, s.pool, s.rolls, s.absent, presence.AbsenceChanged{StudentID: s.id("Emma Vogel"), ActorUserID: s.id("Karin Tobler"), At: s.clock.Now()}))
	if s.open(karin) != nil {
		t.Error("missing since, her absence was entered, and the case stays open")
	}
	s.absent.list = nil

	c = s.lostAt(14, "09:10")
	s.forget()
	s.at(14, "20:00")
	s.run(s.missing.Undecided, c.Id)
	if got := s.heard("undecided"); len(got) != 0 {
		t.Errorf("called in the evening: %v", got)
	}
	if next := s.text(`SELECT to_char(max(run_at) AT TIME ZONE 'Europe/Zurich', 'DD HH24:MI') FROM background_jobs WHERE kind = $1`, safety.JobUndecided); next != "15 07:30" {
		t.Errorf("it goes on at %s", next)
	}
	s.at(15, "07:30")
	s.run(s.missing.Undecided, c.Id)
	if len(s.heard("undecided")) == 0 {
		t.Error("nobody is called on the next morning")
	}

	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-15') WHERE student_id = $1::uuid`, s.julia)
	s.at(16, "00:05")
	s.run(s.rolls.PlanDay, "")
	if s.open(karin) != nil {
		t.Error("she has left the school, and her case stays open")
	}
	if got, _ := s.read(karin, c.Id); got.GetOutcome() != safetyv1.MissingOutcome_MISSING_OUTCOME_LEFT {
		t.Errorf("the case of a child who has left: %v", got)
	}
}

// reminded are the people with a reminder about a list.
func (s *checkIn) reminded() []string {
	s.t.Helper()
	return s.column(`SELECT DISTINCT u.first_name FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 ORDER BY 1`, safety.KindRollCall)
}

// due runs the jobs of the check-in that are due now, as the runner does.
func (s *checkIn) due() {
	s.t.Helper()
	for kind, run := range map[string]func(context.Context, jobs.Job) error{safety.JobRollDue: s.rolls.Due, safety.JobWindow: s.missing.Silent, safety.JobUndecided: s.missing.Undecided} {
		for _, x := range s.column(`DELETE FROM background_jobs WHERE kind = $1 AND run_at <= $2 RETURNING convert_from(payload, 'UTF8')`, kind, s.clock.Now()) {
			s.run(run, x)
		}
	}
}

func (s *checkIn) forget() { s.exec(`DELETE FROM notifications`) }

// lostAt marks Julia missing by default and finishes the list; it returns her case.
func (s *checkIn) lostAt(day int, at string) *safetyv1.MissingCase {
	s.t.Helper()
	s.at(day, at)
	s.must(s.mark(daniel, said(s.julia, isMissing, 0, s.row(daniel, s.julia).Marks...)))
	s.must(s.finish(daniel, s.julia))
	list, err := s.missing.ListOpenCases(s.as(karin), &safetyv1.ListOpenCasesRequest{})
	if err != nil || len(list.Cases) != 1 {
		s.t.Fatalf("her case: %v, %v", list, err)
	}
	return list.Cases[0]
}

// A case that nobody closed yesterday swallows no alarm: it ends as replaced, and her parents are asked again (review B1). By default she is not there either.
func TestRollCall_aCaseOfYesterday(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	old := s.lostAt(12, "08:10")
	s.must(s.police(karin, old.Id, true))
	s.forget()
	s.at(13, "08:10")
	if e := s.row(daniel, s.julia); e.State != isOpen || e.CaseId != old.Id {
		t.Errorf("the next morning nobody knows whether she is back: %v", e)
	}
	c := s.lostAt(13, "08:10")
	if c.Id == old.Id || c.Since != "08:10" || c.Police == "" {
		t.Errorf("a new case, for which the police goes on: %v", c)
	}
	s.hears("parents", "Katrin", "Urs")
	if got, _ := s.read(karin, old.Id); got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_REPLACED {
		t.Errorf("the old one: %v", got)
	}
}

// Only somebody who has seen her since closes the case: neither a tick from before, whichever arrives first, nor one on the list of the morning about the
// afternoon (review B2).
func TestRollCall_oldTicks(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	emma := s.id("Emma Vogel")
	s.everybody(daniel)
	s.must(s.finish(daniel))
	s.at(12, "10:20")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0, s.row(daniel, s.julia).Marks...)))
	s.at(12, "10:30")
	s.must(s.mark(petra, said(s.julia, isHere, 2*time.Hour+25*time.Minute)))
	if e := s.row(karin, s.julia); e.State != isMissing || e.CaseId == "" {
		t.Errorf("a tick from 08:05 finds her: %v", e)
	}
	// Petra's old tick about Emma arrives first, and Daniel does not know it.
	known := s.row(daniel, emma).Marks
	s.must(s.mark(petra, said(emma, isHere, 2*time.Hour+25*time.Minute)))
	s.at(12, "10:35")
	s.must(s.mark(daniel, said(emma, isMissing, 0, known...)))
	if e := s.row(karin, emma); e.State != isMissing || e.CaseId == "" {
		t.Errorf("gone, with an old tick of a colleague beside it: %v", e)
	}
	s.at(12, "10:40")
	s.must(s.mark(petra, said(emma, isHere, 0, s.row(petra, emma).Marks...)))
	s.must(s.mark(petra, said(s.julia, isHere, 0, s.row(petra, s.julia).Marks...)))
	if s.open(karin) != nil {
		t.Error("whoever has been seen again is still missing")
	}

	s.at(12, "13:40")
	s.half = afternoon
	s.everybody(daniel, s.julia)
	s.must(s.finish(daniel, s.julia))
	s.half = morning
	s.at(12, "13:50")
	s.must(s.mark(petra, said(s.julia, isHere, 0, s.row(petra, s.julia).Marks...)))
	if s.open(karin) == nil {
		t.Error("a tick on the list of the morning closes the case of the afternoon")
	}
}

// Once somebody has decided that the parents are told, they have their time, and then the office is called, again and again until somebody takes the case
// (review B3). About a child who is gone nobody waits.
func TestRollCall_toldAndSilent(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	s.everybody(petra, s.julia)
	s.must(s.finish(petra, s.julia))
	c := s.open(karin)
	s.at(12, "08:15")
	s.due()
	s.hears("undecided", "Claudia", "Daniel", "Karin", "Petra")
	s.at(12, "08:16")
	s.must(s.tell(petra, c.Id))
	if got := s.open(karin); got.WindowEnds != "08:31" || got.Escalated != "" {
		t.Errorf("told by the team: %v", got)
	}
	s.at(12, "08:31")
	s.due()
	s.hears("escalated", "Andrea", "Claudia", "Daniel", "Karin", "Petra")
	s.at(12, "08:36")
	s.due()
	if got := s.heard("escalated"); len(got) != 10 {
		t.Errorf("nobody takes the case: %v hear it", got)
	}
	s.must(second(s.missing.TakeMissingCase(s.as(andrea), &safetyv1.TakeMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id})))
	s.at(12, "08:41")
	s.due()
	if got := s.heard("escalated"); len(got) != 10 {
		t.Errorf("after somebody has taken it: %v hear it", got)
	}
	emma := s.id("Emma Vogel")
	s.at(12, "10:20")
	s.must(s.mark(petra, said(emma, isMissing, 0, s.row(petra, emma).Marks...)))
	i := s.row(petra, emma).CaseId
	s.must(s.tell(petra, i))
	if got, _ := s.read(karin, i); got.Escalated != "10:20" {
		t.Errorf("gone, and the parents told: %v", got)
	}
}

// A child who is missing since the morning is missing on the list of the afternoon until somebody ticks her, which closes the case at once; and where somebody said
// on the phone that she is at home, nothing but a tick says that she has come (review B4).
func TestRollCall_theAfternoon(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	c := s.lostAt(12, "08:10")
	s.at(12, "13:20")
	s.half = afternoon
	if e := s.row(daniel, s.julia); e.State != isMissing || e.CaseId != c.Id {
		t.Errorf("before the afternoon is finished: %v", e)
	}
	want(t, "the end of the afternoon without her", s.finish(daniel), codes.Aborted, "stale")
	s.must(s.mark(petra, said(s.julia, isHere, 0)))
	if e := s.row(daniel, s.julia); s.open(karin) != nil || e.State != isHere {
		t.Errorf("ticked in the afternoon: %v", e)
	}
	s.half = morning
	c = s.lostAt(13, "08:10")
	s.must(second(s.missing.CloseMissingCase(s.as(karin), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id, Outcome: safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED, Note: "krank"})))
	s.at(13, "13:20")
	s.half = afternoon
	if e := s.row(daniel, s.julia); e.State != isOpen {
		t.Errorf("at home since the morning, by default there in the afternoon: %v", e)
	}
}

// Whoever is expected again after the end of the list, or has only just been enrolled, is not forgotten: the team is reminded at once, and after the take-over time
// the school admins too, until somebody says something (review B5, M4).
func TestRollCall_expectedAgain(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
	s.everybody(daniel)
	s.must(s.finish(daniel))
	s.at(12, "09:00")
	s.absent.list = nil
	s.must(safety.Reported(context.Background(), s.pool, s.rolls, s.absent, presence.AbsenceChanged{StudentID: s.julia, ActorUserID: s.id("Katrin Widmer"), At: s.clock.Now()}))
	s.due()
	if got := s.reminded(); !slices.Equal(got, []string{"Andrea", "Claudia", "Daniel", "Petra"}) {
		t.Errorf("the absence was withdrawn: %v hear it", got)
	}
	s.at(12, "09:05")
	s.due()
	if got := s.reminded(); !slices.Contains(got, "Karin") {
		t.Errorf("after the take-over time: %v", got)
	}
	s.forget()
	s.at(12, "09:10")
	s.due()
	if len(s.reminded()) == 0 {
		t.Error("nobody has done anything, and nobody is reminded any more")
	}
	s.must(s.mark(daniel, said(s.julia, isHere, 0)))
	s.forget()
	s.at(12, "09:15")
	s.due()
	if got := s.reminded(); len(got) != 0 {
		t.Errorf("she is there: %v hear it", got)
	}
	// Leo changes to the class of this level after the lists were finished: the next look finds him.
	leo := s.id("Leo Keller")
	s.exec(`UPDATE student_enrollments SET class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> '2027-01-12'::date) WHERE student_id = $2::uuid`, s.julia, leo)
	s.at(12, "09:30")
	s.due()
	if s.row(daniel, leo).State != isOpen || len(s.reminded()) == 0 {
		t.Errorf("a new child: %v, %v hear it", s.row(daniel, leo), s.reminded())
	}
	s.forget()
	s.must(safety.HalfDaysChanged(context.Background(), s.pool, s.rolls, s.clock.Now(), leo))
	s.due()
	if len(s.reminded()) == 0 {
		t.Error("a half-day was added, and nobody hears of it before the next look")
	}
}

// Nobody is alarmed about a child who is excused for the time (review B6); whoever comes then is not late (M3).
func TestRollCall_excusedForATime(t *testing.T) {
	t.Parallel()
	span := func(id, from, until string) presence.Span {
		return presence.Span{StudentID: id, Day: tuesday, From: from, Until: until, Why: presence.Absent}
	}
	s := newCheckIn(t, false, false)
	emma, marco := s.id("Emma Vogel"), s.id("Marco Bieri")
	s.absent.list = []presence.Span{span(s.julia, "07:30", "10:00"), span(emma, "08:00", "09:00"), span(marco, "07:30", "10:00")}
	s.must(s.mark(daniel, said(s.julia, isMissing, 0), said(emma, isMissing, 0)))
	if e := s.row(daniel, s.julia); e.State != isOpen || e.From != "10:00" {
		t.Errorf("she comes at ten: %v", e)
	}
	if e := s.row(daniel, emma); e.State != isOpen || e.From != "09:00" {
		t.Errorf("she is back at nine: %v", e)
	}
	s.must(s.finish(daniel))
	s.hears("parents")
	if s.open(karin) != nil {
		t.Error("a case about a child who is excused")
	}
	s.at(12, "10:20")
	tick := func(id, arrived string, ago time.Duration) {
		t.Helper()
		x := said(id, isHere, ago)
		x.Arrived = arrived
		s.must(s.mark(daniel, x))
	}
	tick(s.julia, "10:00", 0)
	tick(marco, "10:18", 0)
	tick(emma, "", time.Hour+10*time.Minute)
	if s.result(s.julia) != "PRESENT" || s.result(marco) != "LATE" || s.result(emma) != "PRESENT" {
		t.Errorf("Julia %s, Marco %s, Emma %s", s.result(s.julia), s.result(marco), s.result(emma))
	}

	// She has left with an excuse before the list is finished.
	s = newCheckIn(t, true, false)
	s.absent.list = []presence.Span{span(s.julia, "10:00", "12:00")}
	s.at(12, "10:30")
	s.everybody(daniel, s.julia)
	if e := s.row(daniel, s.julia); e.State != isExcused {
		t.Errorf("excused since ten: %v", e)
	}
	s.must(s.finish(daniel))
	s.hears("parents")
	// An absence for just this time, reported after the alarm, closes the case.
	s = newCheckIn(t, false, false)
	s.lostAt(12, "08:10")
	s.absent.list = []presence.Span{span(s.julia, "07:30", "10:00")}
	s.must(safety.Reported(context.Background(), s.pool, s.rolls, s.absent, presence.AbsenceChanged{StudentID: s.julia, ActorUserID: s.id("Katrin Widmer"), At: s.clock.Now()}))
	if s.open(karin) != nil {
		t.Error("the parents have said where she is, and the case stays open")
	}
}

// The alarm about a missing child reaches the phone of a parent as a push too (review B7).
func TestRollCall_push(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.exec(`WITH a AS (INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
			SELECT user_id, sha256('a'), $2::timestamptz + interval '15 minutes', sha256('b'), $2::timestamptz + interval '7 days', 1, 'MAGIC_LINK', $2, $2 FROM users WHERE email = $1 RETURNING session_id)
		INSERT INTO push_subscriptions (session_id, endpoint, p256dh, auth, created_at, seen_at) SELECT session_id, 'https://push.example.ch/katrin', decode(repeat('04', 65), 'hex'), decode(repeat('05', 16), 'hex'), $2, $2 FROM a`,
		katrin, s.clock.Now())
	s.lostAt(12, "08:10")
	if n := s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1`, notify.JobPush); n != "1" {
		t.Errorf("%s pushes about a missing child", n)
	}
}

// One tick that is not taken takes no other with it (review M2).
func TestRollCall_oneOfSeveral(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	nobody, leo := key(), s.id("Leo Keller")
	out, err := s.rolls.MarkRollCall(s.as(daniel), &safetyv1.MarkRollCallRequest{Day: on(1, 12), Part: morning, Marks: []*safetyv1.RollCallMark{said(s.julia, isHere, 0), said(nobody, isHere, 0), said(leo, isHere, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, x := range out.NotTaken {
		why[x.StudentId] = x.Reason
	}
	if len(why) != 2 || why[nobody] != "student" || why[leo] != "roll_call" || s.row(daniel, s.julia).State != isHere {
		t.Errorf("not taken: %v, Julia %v", why, s.row(daniel, s.julia))
	}
	want(t, "a tick about nobody alone", s.mark(daniel, said(nobody, isHere, 0)), codes.NotFound, "student")
}

// The alarm for guardians who may only know goes to them, not to everybody without custody (review M5).
func TestRollCall_infoOnly(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.exec(`UPDATE roll_call_settings SET tells_info_only = true`)
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians JOIN users USING (user_id) WHERE email = $2)`, s.julia, urs)
	s.lostAt(12, "08:10")
	s.hears("parents", "Katrin")
}

// Only the father who is linked for information got the alarm: whoever reads the end reads that the parents had none (REQ-CUST-SAFE-002).
func TestRollCall_onlyInfoOnlyHeard(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.exec(`UPDATE roll_call_settings SET tells_info_only = true`)
	s.exec(`UPDATE student_guardians SET custody = false, info_only = true, academic_view = false, pickup = false, consent_authority = false, billing = false
		WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians JOIN users USING (user_id) WHERE email = $2)`, s.julia, urs)
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE email = $1`, katrin)
	c := s.lostAt(12, "08:10")
	s.hears("parents", "Urs")
	s.must(s.close(karin, c.Id))
	if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND convert_from(payload, 'UTF8') LIKE '%|untold%'`, safety.KindMissing); n == "0" {
		t.Error("nobody reads that the parents had no alarm")
	}
}

// One sighting holds, the latest that nobody has overtaken with *fehlt*, by when it was seen and not when it arrives, whether it was ticked at the assembly point or
// at the check-in (REQ-CUST-SAFE-002).
func TestRollCall_oneSighting(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*checkIn, *safetyv1.MissingCase, func(who string, state safetyv1.EvacuationState, at string, replaces ...string) string) {
		s := newCheckIn(t, false, false)
		s.rules(true, true, false)
		s.at(12, "09:00")
		s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
		s.all(petra, s.svc, s.alarm, "Julia Widmer")
		s.at(12, "09:10")
		s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
		c := s.open(karin)
		return s, c, func(who string, state safetyv1.EvacuationState, at string, replaces ...string) string {
			tapped, _ := time.ParseInLocation("2006-01-02 15:04", "2027-01-12 "+at, clock.Zurich)
			m := tick(s.julia, state, s.clock.Now().Sub(tapped), replaces...)
			s.ticks(who, s.svc, s.alarm, m)
			return m.Id
		}
	}
	says := func(t *testing.T, s *checkIn, at string) {
		t.Helper()
		if got := s.open(karin).Seen.GetClock(); got != at {
			t.Errorf("the case says that she was seen at %q, want %q", got, at)
		}
	}
	for name, late := range map[string]safetyv1.EvacuationState{"missing": missing, "open": open, "there": there} {
		t.Run("a late tick of the alarm: "+name, func(t *testing.T) {
			s, c, arrives := setup(t)
			s.must(s.police(karin, c.Id, true))
			s.at(12, "10:00")
			seen := said(s.julia, isHere, 0)
			s.must(s.mark(petra, seen))
			s.forget()
			s.at(12, "10:05")
			arrives(lukas, late, "09:03")
			says(t, s, "10:00")
			s.hears("unseen")
			s.hears("seen")
			s.must(s.mark(petra, said(s.julia, isOpen, 0, seen.Id)))
			if late == there { // it holds again
				says(t, s, "09:03")
				s.hears("unseen")
				s.hears("again")
				return
			}
			says(t, s, "")
			s.hears("unseen", "Andrea", "Claudia", "Daniel", "Karin", "Katrin", "Urs")
		})
	}
	t.Run("somebody has missed her since", func(t *testing.T) {
		s, _, arrives := setup(t)
		s.at(12, "09:40")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		s.forget()
		s.at(12, "09:45")
		arrives(petra, there, "09:05")
		says(t, s, "")
		s.hears("seen")
		s.hears("again")
	})
	t.Run("a parent corrects herself", func(t *testing.T) {
		s, c, arrives := setup(t)
		s.must(s.police(karin, c.Id, true))
		s.must(s.says(katrin, c.Id, true))
		s.forget()
		s.must(s.says(katrin, c.Id, false))
		s.hears("again", "Andrea", "Claudia", "Daniel", "Karin")
		// Somebody has seen her as well: she is not missing again.
		arrives(petra, there, "09:05")
		s.must(s.says(katrin, c.Id, true))
		s.forget()
		s.must(s.says(katrin, c.Id, false))
		s.hears("again")
	})
}

// What a case that is closed says of the child counts for no case that began after it, and whoever has read the end hears when she is missing again
// (REQ-CUST-SAFE-002).
func TestRollCall_missingAgainAfterTheEnd(t *testing.T) {
	t.Parallel()
	again := func(t *testing.T) (*checkIn, *safetyv1.MissingCase) {
		s := newCheckIn(t, false, false)
		c := s.lostAt(12, "08:10")
		s.at(12, "08:40")
		s.must(s.close(karin, c.Id))
		s.forget()
		s.at(12, "09:30")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		return s, s.open(karin)
	}
	t.Run("the police is called off", func(t *testing.T) {
		s, c := again(t)
		s.must(s.police(karin, c.Id, true))
		s.at(12, "10:58")
		s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
		s.all(petra, s.svc, s.alarm, "Julia Widmer")
		s.at(12, "11:00")
		s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
		s.must(s.police(karin, c.Id, false))
		if got, err := s.read(karin, c.Id); err != nil || got.Closed != "" {
			t.Errorf("the case since 09:30: %v, %v", got, err)
		}
	})
	t.Run("a restriction keeps her from somebody who has read the end", func(t *testing.T) {
		s := newCheckIn(t, false, false)
		s.rules(true, true, false)
		s.at(12, "09:00")
		s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
		s.all(petra, s.svc, s.alarm, "Julia Widmer")
		s.at(12, "09:10")
		s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
		s.must(s.close(karin, s.open(karin).Id))
		s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
			SELECT $1::uuid, guardian_id, 'x', daterange('2027-01-12', NULL), '2027-01-12 09:20+01' FROM guardians JOIN users USING (user_id) WHERE email = $2`, s.julia, urs)
		s.forget()
		s.at(12, "10:00")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		s.must(s.finish(daniel, s.julia))
		s.hears("again", "Claudia")
		if n := s.text(`SELECT count(*)::text FROM missing_child_cases m JOIN missing_child_told t USING (case_id) JOIN users u USING (user_id) WHERE m.closed_at IS NULL AND u.email = $1`, urs); n != "0" {
			t.Error("whom the restriction names is on the new case")
		}
	})
	t.Run("nobody has decided whether the parents are told", func(t *testing.T) {
		s := newCheckIn(t, false, true)
		c := s.lostAt(12, "08:10")
		if c.ParentsTold == "" {
			s.must(s.tell(karin, c.Id))
		}
		s.at(12, "08:40")
		s.must(s.close(karin, c.Id))
		s.forget()
		s.at(12, "09:30")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		s.must(s.close(karin, s.open(karin).Id))
		if got := s.heard("closed"); slices.Contains(got, "Katrin") || slices.Contains(got, "Urs") {
			t.Errorf("the end of a case of which no parent was told: %v", got)
		}
	})
	t.Run("an earlier sighting holds again on the new case", func(t *testing.T) {
		s := newCheckIn(t, false, false)
		s.rules(true, true, false)
		s.at(12, "09:00")
		s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
		s.all(petra, s.svc, s.alarm, "Julia Widmer")
		s.at(12, "09:10")
		s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
		s.at(12, "09:20")
		s.ticks(petra, s.svc, s.alarm, tick(s.julia, there, 15*time.Minute))
		s.at(12, "10:00")
		seen := said(s.julia, isHere, 0)
		s.must(s.mark(petra, seen))
		s.forget()
		s.at(12, "10:05")
		s.must(s.mark(petra, said(s.julia, isOpen, 0, seen.Id)))
		if got := s.open(karin); got.Seen.GetClock() != "09:05" || got.SeenHere {
			t.Errorf("the new case: %v", got)
		}
		s.hears("seen", "Andrea", "Karin", "Katrin", "Urs")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		s.hears("again", "Andrea", "Claudia", "Karin", "Katrin", "Urs")
	})
}

// When the plan puts nobody of the team there today, whoever is called next is called at the deadline (review M6).
func TestRollCall_nobodyPlanned(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.exec(`UPDATE staff_plan_parts SET weekday = 3`)
	s.at(12, "00:05")
	s.run(s.rolls.PlanDay, "")
	s.at(12, "08:30")
	s.due()
	got := s.reminded()
	if !slices.Contains(got, "Karin") || slices.Contains(got, "Claudia") {
		t.Errorf("nobody of the team is there today: %v hear it", got)
	}
}
