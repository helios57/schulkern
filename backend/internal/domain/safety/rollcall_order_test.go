package safety_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// alone leaves the list of the level as the only one with a deadline, at half past eight.
func (s *checkIn) alone() {
	s.exec(`UPDATE roll_call_rules SET morning_due = '08:30', afternoon_due = ''`)
	s.exec(`INSERT INTO roll_call_rules (site_id, level_id, ticking, morning_due, afternoon_due) SELECT site_id, level_id, true, '', '' FROM sites, school_levels WHERE NOT (site_id = $1::uuid AND level_id::text = $2)`, s.lernwil, s.level)
	s.exec(`DELETE FROM background_jobs`)
	s.at(12, "00:05")
	s.run(s.rolls.PlanDay, "")
}

// reminders runs the jobs of the lists one after the other until a time of the day and says when who heard what.
func (s *checkIn) reminders(until string) (out []string) {
	s.t.Helper()
	for {
		next := s.text(`SELECT coalesce(to_char(min(run_at) AT TIME ZONE 'Europe/Zurich', 'HH24:MI'), '') FROM background_jobs WHERE kind = $1 AND run_at <= $2`, safety.JobRollDue, s.on(until))
		if next == "" {
			s.at(12, until)
			return out
		}
		s.forget()
		s.at(12, next)
		s.due()
		if got := s.reminded(); len(got) > 0 {
			out = append(out, fmt.Sprint(next, got))
		}
	}
}

// Everybody is there by default, or is ticked, and nobody opens the list or finishes it: the reminder goes on until the end of the half-day, and Fertig ends it (R8).
func TestRollCall_nobodyFinishes(t *testing.T) {
	t.Parallel()
	const team, all = "[Andrea Claudia Daniel Petra]", "[Andrea Claudia Daniel Karin Petra]"
	for _, ticking := range []bool{false, true} {
		s := newCheckIn(t, ticking, false)
		s.alone()
		if ticking {
			s.at(12, "08:05")
			s.everybody(daniel)
		}
		want := []string{"08:30" + team, "08:35[Karin]"}
		for at := s.on("08:50"); at.Before(s.on("12:00")); at = at.Add(15 * time.Minute) {
			want = append(want, at.Format("15:04")+all)
		}
		if got := s.reminders("15:59"); !slices.Equal(got, want) {
			t.Errorf("ticking %t, the whole day:\n%v, want\n%v", ticking, got, want)
		}
	}

	s := newCheckIn(t, false, false)
	s.alone()
	s.reminders("09:06")
	mark := said(s.julia, isMissing, 0)
	s.must(s.mark(daniel, mark))
	if got := s.reminders("09:17"); !slices.Equal(got, []string{"09:11" + all, "09:16" + all}) {
		t.Errorf("a child is marked missing: %v", got)
	}
	s.must(s.mark(daniel, said(s.julia, isHere, 0, mark.Id)))
	if got := s.reminders("09:40"); !slices.Equal(got, []string{"09:35" + all}) {
		t.Errorf("she is there again, and the list is overdue: %v", got)
	}
	s.must(s.finish(daniel))
	if got := s.reminders("15:59"); len(got) != 0 {
		t.Errorf("finished: %v", got)
	}
}

// atOnce lets two calls read before either of them writes, as two people do in the same second, and answers what became of each.
func (s *checkIn) atOnce(a, b func() error) (error, error) {
	s.t.Helper()
	ctx := s.t.Context()
	hold, err := s.pool.Begin(ctx)
	s.must(err)
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `LOCK TABLE roll_call_marks, roll_call_results IN SHARE MODE`); err != nil {
		s.t.Fatal(err)
	}
	var done [2]chan error
	for i, call := range []func() error{a, b} {
		done[i] = make(chan error, 1)
		go func() { done[i] <- call() }()
		testfx.Eventually(s.t, "it waits", func() bool {
			return s.text(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == fmt.Sprint(i+1)
		})
	}
	s.must(hold.Commit(ctx))
	return <-done[0], <-done[1]
}

// The morning and the afternoon of a child are one day (R1): what two people do at the same time on both lists is one after the other.
func TestRollCall_bothListsAtOnce(t *testing.T) {
	t.Parallel()
	both := func(s *checkIn, turned bool, a, b func() error) (error, error) {
		if turned {
			y, x := s.atOnce(b, a)
			return x, y
		}
		return s.atOnce(a, b)
	}
	on := func(s *checkIn, half safetyv1.RollCallState, ago time.Duration, part func() *checkIn) func() error {
		x := part()
		return func() error { return x.mark(petra, said(s.julia, half, ago)) }
	}
	part := func(s *checkIn, half int) func() *checkIn {
		return func() *checkIn {
			c := *s
			if c.half = morning; half == 3 {
				c.half = afternoon
			}
			return &c
		}
	}
	for _, turned := range []bool{false, true} {
		// Petra has missed her in the morning, and her phone says so now; Daniel finishes the afternoon, where everybody is there by default.
		s := newCheckIn(t, false, false)
		s.at(12, "13:40")
		pm := part(s, 3)()
		missed, end := both(s, turned, on(s, isMissing, 5*time.Hour+35*time.Minute, part(s, 1)), func() error { return pm.finish(daniel) })
		s.must(missed)
		if status.Code(end) == codes.Aborted { // he sees now that she is missing
			end = pm.finish(daniel, s.julia)
		}
		s.must(end)
		if s.open(karin) == nil {
			t.Errorf("turned %t: nobody knows where she is, and nobody is alarmed", turned)
		}
		s.hears("parents", "Katrin", "Urs")

		// Daniel finishes the morning without her, while Petra ticks her in the afternoon.
		s = newCheckIn(t, true, false)
		s.everybody(daniel, s.julia)
		s.at(12, "13:40")
		am := part(s, 1)()
		end, here := both(s, turned, func() error { return am.finish(daniel, s.julia) }, on(s, isHere, 0, part(s, 3)))
		s.must(end)
		s.must(here)
		if c := s.open(karin); c != nil {
			t.Errorf("turned %t: she is there, and her case stays open: %v", turned, c)
		}
	}
}

// What comes late about the morning, when the afternoon is checked in: the team of the list on which she is open now is reminded, also at a level without a deadline,
// and the result of the afternoon follows.
func TestRollCall_lateAboutTheMorning(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.exec(`UPDATE roll_call_rules SET morning_due = '', afternoon_due = ''`)
	s.at(12, "14:00")
	s.exec(`DELETE FROM background_jobs`)
	s.must(s.mark(petra, said(s.julia, isMissing, 5*time.Hour+55*time.Minute)))
	if got := s.reminders("14:06"); len(got) != 1 {
		t.Errorf("nobody knows of her since the morning: %v", got)
	}

	s = newCheckIn(t, false, false)
	s.at(12, "13:45")
	s.half = afternoon
	s.must(s.finish(daniel))
	if s.result(s.julia) != "PRESENT" {
		t.Fatal("she is not there by default")
	}
	s.at(12, "14:00")
	s.half = morning
	s.must(s.mark(petra, said(s.julia, isMissing, 5*time.Hour+55*time.Minute)))
	s.half = afternoon
	if got := s.result(s.julia); got != "UNREPORTED" || s.open(karin) == nil {
		t.Errorf("the afternoon counts %q, her case %v", got, s.open(karin))
	}
}

// Two contradicted each other in the morning, and the afternoon has settled it: nobody is asked any more on the list of the morning.
func TestRollCall_settledInTheAfternoon(t *testing.T) {
	t.Parallel()
	for _, how := range []*safetyv1.RollCallMark{said("", isHere, 0), decide("", isHere), decide("", isMissing)} {
		s := newCheckIn(t, true, false)
		s.everybody(daniel, s.julia)
		s.must(s.mark(daniel, said(s.julia, isHere, 7*time.Minute)))
		s.must(s.mark(petra, said(s.julia, isMissing, 5*time.Minute)))
		s.at(12, "13:40")
		if e := s.row(karin, s.julia); e.SeenBy == "" || e.MissedBy == "" {
			t.Fatalf("they contradict each other: %v", e)
		}
		s.half = afternoon
		how.StudentId = s.julia
		s.must(s.mark(karin, how))
		s.half = morning
		if e := s.row(karin, s.julia); e.SeenBy != "" || e.Missed != "" {
			t.Errorf("%v decides %t: the morning still asks: %v", how.State, how.Decides, e)
		}
		s.must(s.finish(daniel, s.julia))
	}
}

// A child is missing at the check-in, and then in an alarm: she has two cases, and whatever finds her ends both.
func TestRollCall_twoCases(t *testing.T) {
	t.Parallel()
	start := func() (s *checkIn, roll, alarm string) {
		s = newCheckIn(t, false, false)
		roll = s.lostAt(12, "08:10").Id
		s.at(12, "08:20")
		s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
		s.all(petra, s.svc, s.alarm, "Julia Widmer")
		s.at(12, "08:22")
		s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
		return s, roll, s.text(`SELECT case_id::text FROM missing_child_cases WHERE closed_at IS NULL AND source = 'EVACUATION'`)
	}
	open := func(s *checkIn) string {
		return s.text(`SELECT coalesce(string_agg(source, ' ' ORDER BY opened_at), '') FROM missing_child_cases WHERE closed_at IS NULL`)
	}
	for name, find := range map[string]func(s *checkIn, roll, alarm string) error{
		"the first is closed":  func(s *checkIn, roll, _ string) error { return s.close(karin, roll) },
		"the second is closed": func(s *checkIn, _, alarm string) error { return s.close(karin, alarm) },
		"a parent has her":     func(s *checkIn, _, alarm string) error { return s.says(katrin, alarm, true) },
		"somebody ticks her":   func(s *checkIn, _, _ string) error { return s.mark(petra, said(s.julia, isHere, 0)) },
	} {
		s, roll, alarm := start()
		if got := open(s); got != "ROLL_CALL EVACUATION" {
			t.Fatalf("the open cases: %s", got)
		}
		s.must(find(s, roll, alarm))
		if got := open(s); got != "" {
			t.Errorf("%s: %s is still open", name, got)
		}
		s.forget()
		s.at(12, "08:40")
		s.due()
		if got := s.heard("escalated"); len(got) != 0 {
			t.Errorf("%s: %v are called", name, got)
		}
	}

	// Seen between the two: only the first ends. The police looks for her: that case stays.
	s, _, _ := start()
	s.at(12, "08:30")
	s.must(s.mark(petra, said(s.julia, isHere, 15*time.Minute)))
	if got := open(s); got != "EVACUATION" {
		t.Errorf("seen at 08:15, and missing in the alarm of 08:20: %q is open", got)
	}
	s, roll, alarm := start()
	s.must(s.police(karin, alarm, true))
	s.must(s.close(karin, roll))
	if got := open(s); got != "EVACUATION" {
		t.Errorf("the police looks for her: %q is open", got)
	}
}

// texts are the texts of the notices about the child that somebody has.
func (s *checkIn) texts(who string) (out []string) {
	s.t.Helper()
	for _, x := range s.column(`SELECT encode(n.payload, 'base64') FROM notifications n JOIN users USING (user_id) WHERE n.kind = $1 AND email = $2 ORDER BY n.created_at`, safety.KindMissing, who) {
		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(x, "\n", ""))
		s.must(err)
		out = append(out, safety.MissingText(raw, "Julia", "Widmer"))
	}
	return out
}

// Somebody saw her before the alarm since which she is missing: the older case ends, the alarm goes on, and nobody reads that she is found (R4).
func TestRollCall_seenBeforeTheAlarm(t *testing.T) {
	t.Parallel()
	drill := func(s *checkIn, starts, ends string) {
		s.at(12, starts)
		s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
		s.all(petra, s.svc, s.alarm, "Julia Widmer")
		s.at(12, ends)
		s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
	}
	alarm := func(s *checkIn, what string) {
		t.Helper()
		if got := s.text(`SELECT coalesce(string_agg(source, ' '), '') FROM missing_child_cases WHERE closed_at IS NULL`); got != "EVACUATION" {
			t.Errorf("%s: %q is open", what, got)
		}
		for _, who := range []string{katrin, urs, daniel, karin} {
			if got := s.texts(who); len(got) != 0 {
				t.Errorf("%s: %s reads %q", what, who, got)
			}
		}
		if e := s.row(karin, s.julia); e.State != isMissing || e.CaseId == "" {
			t.Errorf("%s: on the list: %v", what, e)
		}
	}
	// Her tick waited on a phone without a network.
	s := newCheckIn(t, false, false)
	s.lostAt(12, "08:10")
	drill(s, "08:20", "08:22")
	s.forget()
	s.at(12, "08:30")
	s.must(s.mark(petra, said(s.julia, isHere, 15*time.Minute)))
	alarm(s, "seen at 08:15")
	s.at(12, "08:40")
	s.must(s.mark(petra, said(s.julia, isHere, 0)))
	if got := s.texts(katrin); s.open(karin) != nil || !slices.Equal(got, []string{"Julia Widmer ist gefunden."}) {
		t.Errorf("seen after the alarm: %v, her mother reads %q", s.open(karin), got)
	}

	// The police looked for her, or her mother had her, before the alarm; then the office calls the police off.
	for name, seen := range map[string]func(s *checkIn, id string) error{
		"seen, and the police called off":          func(s *checkIn, _ string) error { return s.mark(petra, said(s.julia, isHere, 0)) },
		"with a parent, and the police called off": func(s *checkIn, id string) error { return s.says(katrin, id, true) },
	} {
		s := newCheckIn(t, false, false)
		id := s.lostAt(12, "08:10").Id
		s.at(12, "08:40")
		s.must(s.police(karin, id, true))
		s.at(12, "08:50")
		s.must(seen(s, id))
		drill(s, "09:00", "09:05")
		s.forget()
		s.at(12, "09:07")
		s.must(s.police(karin, id, false))
		alarm(s, name)
	}
}

// The police looked for her since the alarm of yesterday, and her mother had her: when it is called off today, the case of this morning stays.
func TestRollCall_missingAgainTheNextDay(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
	s.all(petra, s.svc, s.alarm, "Julia Widmer")
	s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
	id := s.text(`SELECT case_id::text FROM missing_child_cases WHERE closed_at IS NULL`)
	s.must(s.tell(karin, id))
	s.must(s.police(karin, id, true))
	s.at(12, "08:40")
	s.must(s.says(katrin, id, true))
	s.at(13, "08:10")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	s.must(s.finish(daniel, s.julia))
	s.forget()
	s.at(13, "08:20")
	s.must(s.police(karin, id, false))
	if got := s.text(`SELECT string_agg(source || ' ' || coalesce(outcome, 'open'), ', ' ORDER BY opened_at) FROM missing_child_cases`); got != "EVACUATION REPLACED, ROLL_CALL open" {
		t.Errorf("her cases: %s", got)
	}
	if got := s.heard("closed"); len(got) != 0 {
		t.Errorf("%v read that she is found", got)
	}
}

// The sighting that closed the case of an alarm is taken back: she is gone since the alarm, on one case, and a later report does not find her.
func TestRollCall_alarmOnceMore(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
	s.all(petra, s.svc, s.alarm, "Julia Widmer")
	s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
	s.at(12, "08:20")
	seen := said(s.julia, isHere, 0)
	s.must(s.mark(petra, seen))
	if s.open(karin) != nil {
		t.Fatal("seen after the alarm, and the case stays open")
	}
	s.at(12, "08:25")
	s.forget()
	s.must(s.mark(petra, said(s.julia, isOpen, 0, seen.Id)))
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	c := s.open(karin)
	if c == nil || c.Source != safetyv1.MissingSource_MISSING_SOURCE_GONE || c.Since != "08:10" {
		t.Errorf("her case: %v", c)
	}
	if got := s.heard("closed"); len(got) != 0 {
		t.Errorf("%v read that she is found", got)
	}
}

// The look because of a marked child and the deadline fall on the same minute, whichever job runs first: everybody gets one notice, and it names the child.
func TestRollCall_oneNotice(t *testing.T) {
	t.Parallel()
	for _, turned := range []bool{false, true} {
		s := newCheckIn(t, false, false)
		s.alone()
		s.at(12, "08:25")
		s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
		for _, x := range [][2]string{{"08:30", "[Andrea Claudia Daniel Petra]"}, {"08:35", "[Andrea Claudia Daniel Karin Petra]"}, {"08:40", "[Andrea Claudia Daniel Karin Petra]"}} {
			s.forget()
			s.at(12, x[0])
			due := s.column(`DELETE FROM background_jobs WHERE kind = $1 AND run_at <= $2 RETURNING convert_from(payload, 'UTF8')`, safety.JobRollDue, s.clock.Now())
			slices.Sort(due)
			if turned {
				slices.Reverse(due)
			}
			for _, job := range due {
				s.run(s.rolls.Due, job)
			}
			if got := fmt.Sprint(s.column(`SELECT u.first_name FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 ORDER BY 1`, safety.KindRollCall)); got != x[1] {
				t.Errorf("turned %t, %s: %s hear it, want %s", turned, x[0], got, x[1])
			}
			if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND position('marked'::bytea IN payload) = 0`, safety.KindRollCall); n != "0" {
				t.Errorf("turned %t, %s: %s notices do not say that a child is missing", turned, x[0], n)
			}
		}
	}
}

// A case of the morning that turns out to be one of the afternoon says so.
func TestRollCall_theOtherHalfDay(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.everybody(daniel, s.julia)
	s.must(s.finish(daniel, s.julia))
	s.at(12, "13:45")
	s.half = afternoon
	s.everybody(daniel, s.julia)
	s.must(s.finish(daniel, s.julia))
	s.half = morning
	s.at(12, "13:50")
	s.must(s.mark(petra, said(s.julia, isHere, 5*time.Hour)))
	if c := s.open(karin); c == nil || c.Part != afternoon || c.Since != "13:45" {
		t.Errorf("she was there in the morning: %v", c)
	}
}

// Whoever finishes waits for a tick that somebody makes in the same second, a moment later than her own: it stands on the list that she finishes, so the child is
// not late.
func TestRollCall_tickedWhileItEnds(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.everybody(daniel, s.julia)
	s.at(12, "08:11")
	ticked, end := s.atOnce(func() error { return s.mark(petra, said(s.julia, isHere, 0)) }, func() error {
		s.at(12, "08:10")
		return s.finish(daniel)
	})
	s.must(ticked)
	s.must(end)
	if got := s.result(s.julia); got != "PRESENT" {
		t.Errorf("she counts as %s", got)
	}
}

// Whatever writes a statement, a case or a look waits until whoever writes one just now is ready.
func TestRollCall_oneByOne(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	ctx := context.Background()
	c := s.lostAt(12, "08:10").Id
	s.at(12, "08:20")
	s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
	s.all(petra, s.svc, s.alarm, "Julia Widmer")
	job := func(run func(context.Context, jobs.Job) error, payload string) func() error {
		return func() error { return run(ctx, jobs.Job{Payload: []byte(payload)}) }
	}
	for _, x := range []struct {
		name string
		do   func() error
	}{
		{"a tick", func() error { return s.mark(petra, said(s.id("Emma Vogel"), isHere, 0)) }},
		{"the call to the office", job(s.missing.Silent, c)},
		{"the reminder of the parents", job(s.missing.Undecided, c)},
		{"a deadline", job(s.rolls.Due, `{"day":"2027-01-12","half":1,"due":"08:30","what":"due"}`)},
		{"the new day", job(s.rolls.PlanDay, "")},
		{"the end of an alarm", func() error { return s.end(claudia, s.svc, s.alarm, "Karin Tobler") }},
		{"a late tick of the alarm", func() error { s.ticks(petra, s.svc, s.alarm, tick(s.julia, there, 0)); return nil }},
		{"changed half-days", func() error { return safety.HalfDaysChanged(ctx, s.pool, s.rolls, s.clock.Now(), s.julia) }},
		{"the police", func() error { return s.police(karin, c, true) }},
		{"an absence", func() error {
			return safety.Reported(ctx, s.pool, s.rolls, s.absent, presence.AbsenceChanged{StudentID: s.julia, ActorUserID: s.id("Katrin Widmer"), At: s.clock.Now()})
		}},
		{"the end of the afternoon", func() error {
			x := *s
			x.half = afternoon
			return x.finish(daniel, s.julia)
		}},
	} {
		if x.name == "the end of the afternoon" {
			s.at(12, "13:45")
		}
		hold, err := s.pool.Begin(ctx)
		s.must(err)
		if _, err := hold.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('safety.roll_calls'))`); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- x.do() }()
		testfx.Eventually(t, x.name+" waits or ends", func() bool {
			select {
			case early := <-done:
				t.Errorf("%s does not wait: %v", x.name, early)
				done <- early
				return true
			default:
			}
			return s.text(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == "1"
		})
		s.must(hold.Commit(ctx))
		if err := <-done; err != nil {
			t.Errorf("%s: %v", x.name, err)
		}
	}
}
