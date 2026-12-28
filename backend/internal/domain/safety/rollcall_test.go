package safety_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

const (
	morning   = corev1.DayPart_DAY_PART_MORNING
	afternoon = corev1.DayPart_DAY_PART_AFTERNOON
	rollOf    = "/schulkern.safety.v1.RollCallService/"

	isOpen    = safetyv1.RollCallState_ROLL_CALL_STATE_OPEN
	isHere    = safetyv1.RollCallState_ROLL_CALL_STATE_HERE
	isMissing = safetyv1.RollCallState_ROLL_CALL_STATE_MISSING
	isExcused = safetyv1.RollCallState_ROLL_CALL_STATE_EXCUSED
)

// checkIn is the school with the check-in of the level of Julia Widmer at Lernwil on Tuesday 12 January 2027, 08:10: Daniel Ryser is her class teacher, Claudia
// Schmid and Petra Lang are planned at the site; Lukas Meier belongs to Spielhausen.
type checkIn struct {
	*lost
	rolls *safety.RollCalls
	level string
	keys  *crypto.Keys
	half  corev1.DayPart
}

func (s *school) rollCalls(pool *pgxpool.Pool, keys *crypto.Keys) *safety.RollCalls {
	p := &presence.Hooks{}
	p.AddSource(s.absent)
	s.presence = p
	return safety.NewRollCalls(command.Runner{Feature: safety.Name, Pool: pool, Clock: s.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, onsite.NewHooks(p), s.hooks, keys)
}

func newCheckIn(t *testing.T, ticking, wait bool) *checkIn {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &checkIn{lost: newLost(t), keys: keys, half: morning}
	s.rolls = s.rollCalls(s.pool, keys)
	s.level = s.text(`SELECT student_level_id($1::uuid, '2027-01-12', '2027-01-12')::text`, s.julia)
	s.exec(`UPDATE roll_call_rules SET ticking = $1, parents_wait = $2`, ticking, wait)
	s.at(12, "08:10")
	return s
}

func (s *checkIn) mine(who string) *safetyv1.RollCallList {
	s.t.Helper()
	out, err := s.rolls.GetRollCalls(s.as(who), &safetyv1.GetRollCallsRequest{SiteId: s.lernwil, Part: s.half})
	if err != nil {
		s.t.Fatal(err)
	}
	i := slices.IndexFunc(out.Lists, func(l *safetyv1.RollCallList) bool { return l.LevelId == s.level })
	if i < 0 {
		s.t.Fatalf("%s finds no list of the level: %v", who, out.Lists)
	}
	return out.Lists[i]
}

func (s *checkIn) row(who, student string) *safetyv1.RollCallEntry {
	s.t.Helper()
	l := s.mine(who)
	i := slices.IndexFunc(l.Entries, func(e *safetyv1.RollCallEntry) bool { return e.StudentId == student })
	if i < 0 {
		s.t.Fatalf("%s is not on the list", student)
	}
	return l.Entries[i]
}

func said(student string, state safetyv1.RollCallState, ago time.Duration, replaces ...string) *safetyv1.RollCallMark {
	return &safetyv1.RollCallMark{Id: key(), StudentId: student, State: state, AgoMs: ago.Milliseconds(), Replaces: replaces}
}

func (s *checkIn) mark(who string, marks ...*safetyv1.RollCallMark) error {
	return second(s.rolls.MarkRollCall(s.as(who), &safetyv1.MarkRollCallRequest{Day: on(1, s.clock.Now().Day()), Part: s.half, Marks: marks}))
}

// everybody ticks every child of the level who is open but those named.
func (s *checkIn) everybody(who string, but ...string) {
	s.t.Helper()
	s.ticksOpen(who, s.mine(who), but...)
}

// ticksOpen ticks every child who is open on a list that was just read but those named.
func (s *checkIn) ticksOpen(who string, l *safetyv1.RollCallList, but ...string) {
	s.t.Helper()
	var marks []*safetyv1.RollCallMark
	for _, e := range l.Entries {
		if e.State == isOpen && !slices.Contains(but, e.StudentId) {
			marks = append(marks, said(e.StudentId, isHere, 0))
		}
	}
	s.must(s.mark(who, marks...))
}

func (s *checkIn) finish(who string, missing ...string) error {
	return second(s.rolls.FinishRollCall(s.as(who), &safetyv1.FinishRollCallRequest{IdempotencyKey: key(), Part: s.half, SiteId: s.lernwil, LevelId: s.level, MissingIds: missing}))
}

func (s *checkIn) result(student string) string {
	return s.text(`SELECT coalesce((SELECT result FROM roll_call_results WHERE student_id = $1::uuid AND half = $2 AND day = $3::date), '')`, student, int(s.half), s.clock.Now().Format(time.DateOnly))
}

func (s *checkIn) run(job func(context.Context, jobs.Job) error, payload string) {
	s.t.Helper()
	s.must(job(context.Background(), jobs.Job{Payload: []byte(payload)}))
}

func (s *checkIn) grandmother() {
	s.exec(`INSERT INTO emergency_contacts (student_id, contact_id, place, name, relationship, phones, phone_kinds, pickup, set_at)
		VALUES ($1::uuid, uuidv7(), 9, 'Ruth Widmer', 'Grossmutter', '{+41790005355}', '{MOBILE}', true, '2026-08-01')`, s.julia)
}

// The level ticks (UJ-09.S98): everybody is open until somebody of the team ticks her, everybody sees who did; the end makes the others missing, tells the team and
// the school admins, and one of them decides about the parents. It is red and is asked again until then.
func TestRollCall_ticking(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	emma := s.id("Emma Vogel")
	s.absent.list = []presence.Span{{StudentID: emma, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
	l := s.mine(petra)
	if !l.Ticking || l.Own || !s.mine(daniel).Own || !l.MayTick || !l.MayFinish || l.Done != "" || l.Due != "08:30" || l.Overdue || !l.ParentsWait {
		t.Errorf("the list of her team: %v", l)
	}
	if s.row(petra, s.julia).State != isOpen || s.row(petra, emma).State != isExcused {
		t.Errorf("at the beginning: Julia %v, Emma %v", s.row(petra, s.julia), s.row(petra, emma))
	}
	s.everybody(petra, s.julia)
	s.must(s.mark(claudia, said(s.julia, isHere, 0)))
	if e := s.row(daniel, s.julia); e.State != isHere || e.By != "Claudia Schmid" || e.Clock != "08:10" || len(e.Marks) != 1 {
		t.Errorf("what Daniel sees of Claudia's tick: %v", e)
	}
	s.must(s.mark(claudia, said(s.julia, isOpen, 0, s.row(claudia, s.julia).Marks...)))
	if e := s.row(daniel, s.julia); e.State != isOpen {
		t.Errorf("taken back: %v", e)
	}
	want(t, "somebody else is missing than the page said", s.finish(petra), codes.Aborted, "stale")
	want(t, "a teacher of another site ticks", s.mark(lukas, said(s.julia, isHere, 0)), codes.PermissionDenied, "roll_call")
	want(t, "a teacher of another site finishes", s.finish(lukas, s.julia), codes.PermissionDenied, "roll_call")
	want(t, "a guardian ticks", s.mark(katrin, said(s.julia, isHere, 0)), codes.PermissionDenied, "roll_call")
	if got := s.mine(lukas); got.MayTick || got.MayFinish || got.Own {
		t.Errorf("a teacher of another site: %v", got)
	}
	s.at(12, "08:12")
	s.must(s.finish(petra, s.julia))
	want(t, "finished twice", s.finish(claudia, s.julia), codes.FailedPrecondition, "done")
	if l = s.mine(claudia); l.Done != "08:12" || l.DoneBy != "Petra Lang" || l.MayFinish {
		t.Errorf("the finished list: %v", l)
	}
	if s.result(s.julia) != "UNREPORTED" || s.result(emma) != "REPORTED" {
		t.Errorf("the results: Julia %s, Emma %s", s.result(s.julia), s.result(emma))
	}
	s.hears("opened", "Claudia", "Daniel", "Karin")
	s.hears("parents")
	c := s.open(claudia)
	if c == nil || !c.ParentsWait || !c.MayTell || !c.Team || c.Source != safetyv1.MissingSource_MISSING_SOURCE_ROLL_CALL || c.Part != morning || c.LevelName == "" || c.Since != "08:12" ||
		len(c.Numbers) == 0 || c.WindowEnds != "" {
		t.Fatalf("the case for the team: %v", c)
	}
	if e := s.row(claudia, s.julia); e.State != isMissing || e.CaseId != c.Id || !e.ParentsWait {
		t.Errorf("the row of the missing child: %v", e)
	}
	if e := s.row(lukas, s.julia); e.CaseId != "" {
		t.Errorf("somebody else finds the case: %v", e)
	}
	if got := s.open(andrea); got == nil || got.MayTell {
		t.Errorf("the secretary: %v", got)
	}
	want(t, "the secretary tells the parents", s.tell(andrea, c.Id), codes.PermissionDenied, "case")
	s.at(12, "08:17")
	s.run(s.missing.Undecided, c.Id)
	s.hears("undecided", "Claudia", "Daniel", "Karin", "Petra")
	s.must(s.tell(claudia, c.Id))
	s.hears("parents", "Katrin", "Urs")
	if got := s.open(karin); got.ParentsToldBy != "Claudia Schmid" || got.ParentsWait {
		t.Errorf("once the parents know: %v", got)
	}
	s.run(s.missing.Undecided, c.Id)
	s.hears("undecided", "Claudia", "Daniel", "Karin", "Petra")

	// The afternoon begins anew, and not before it is near.
	s.half = afternoon
	want(t, "the afternoon in the morning", s.mark(petra, said(s.julia, isHere, 0)), codes.FailedPrecondition, "too_early")
	want(t, "finished in the morning", s.finish(petra), codes.FailedPrecondition, "too_early")
	s.at(12, "13:20")
	if e := s.mine(petra).Entries; !slices.ContainsFunc(e, func(x *safetyv1.RollCallEntry) bool { return x.State == isOpen }) || slices.ContainsFunc(e, func(x *safetyv1.RollCallEntry) bool { return x.State == isHere }) {
		t.Errorf("a tick of the morning counts in the afternoon: %v", e)
	}
}

// By default everybody is there, and the parents of whoever is marked missing are told at once (UJ-09.S1, E30, E3); when they do not answer in time the office is
// called, somebody takes the case, every call is stored, and it ends as excused.
func TestRollCall_atOnce(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	s.grandmother()
	if s.row(daniel, s.julia).State != isHere {
		t.Error("by default she is there")
	}
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	s.must(s.finish(daniel, s.julia))
	s.hears("parents", "Katrin", "Urs")
	s.hears("opened")
	c := s.open(andrea)
	if c.WindowEnds != "08:25" || c.Escalated != "" || c.ParentsWait || c.MayTell ||
		!slices.ContainsFunc(c.Numbers, func(n *safetyv1.MissingNumber) bool { return n.Name == "Ruth Widmer" && n.Role == "Grossmutter" }) {
		t.Errorf("before the window ends: %v", c)
	}
	s.at(12, "08:25")
	s.run(s.missing.Silent, c.Id)
	s.run(s.missing.Silent, c.Id)
	s.hears("escalated", "Andrea", "Daniel", "Karin")
	take := func(who string) error {
		return second(s.missing.TakeMissingCase(s.as(who), &safetyv1.TakeMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id}))
	}
	call := func(who, name string, reached bool, note string) error {
		return second(s.missing.AddMissingCall(s.as(who), &safetyv1.AddMissingCallRequest{IdempotencyKey: key(), CaseId: c.Id, Name: name, Reached: reached, Note: note}))
	}
	ends := func(who string, outcome safetyv1.MissingOutcome, note string) error {
		return second(s.missing.CloseMissingCase(s.as(who), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id, Outcome: outcome, Note: note}))
	}
	want(t, "somebody without the case takes it", take(petra), codes.NotFound, "case")
	want(t, "a parent takes it", take(katrin), codes.PermissionDenied, "case")
	s.must(take(andrea))
	s.at(12, "08:27")
	s.must(call(andrea, "Katrin Widmer", false, ""))
	s.must(call(andrea, "Ruth Widmer", true, "krank, vergessen zu melden"))
	want(t, "a call to nobody", call(andrea, " ", true, ""), codes.InvalidArgument, "name")
	want(t, "a long note", call(andrea, "x", true, strings.Repeat("x", 201)), codes.InvalidArgument, "note")
	want(t, "a call of somebody else", call(petra, "x", true, ""), codes.NotFound, "case")
	got := s.open(karin)
	if got.TakenBy != "Andrea Brunner" || got.Taken != "08:25" || got.Escalated != "08:25" || len(got.Calls) != 2 || got.Calls[0].Reached || got.Calls[1].Note != "krank, vergessen zu melden" || got.Calls[1].Clock != "08:27" {
		t.Errorf("the calls: %v", got)
	}
	if mother := s.open(katrin); len(mother.Calls) != 0 || mother.TakenBy != "" || mother.Escalated != "" {
		t.Errorf("a parent reads who was called: %v", mother)
	}
	want(t, "an outcome that nobody can say", ends(andrea, safetyv1.MissingOutcome_MISSING_OUTCOME_LATE, ""), codes.InvalidArgument, "outcome")
	want(t, "a long outcome", ends(andrea, safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND, strings.Repeat("x", 201)), codes.InvalidArgument, "note")
	s.must(ends(andrea, safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED, "krank, vergessen zu melden"))
	s.hears("closed", "Daniel", "Karin", "Katrin", "Urs")
	if got, err := s.read(karin, c.Id); err != nil || got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED || got.OutcomeNote != "krank, vergessen zu melden" {
		t.Errorf("the end: %v, %v", got, err)
	}
	if got, _ := s.read(katrin, c.Id); got.OutcomeNote != "" {
		t.Error("a parent reads the note")
	}
	want(t, "a case that is over is taken", take(andrea), codes.FailedPrecondition, "closed")
	want(t, "a call about a case that is over", call(andrea, "x", true, ""), codes.FailedPrecondition, "closed")
	if s.result(s.julia) != "UNREPORTED" {
		t.Error("nobody had reported her: it stays so")
	}
	s.run(s.missing.Silent, c.Id)

	// The next day a parent says at once that the child is not with her: nobody waits for the window (E30); then that she is (E3).
	s.exec(`DELETE FROM notifications`)
	s.at(13, "08:10")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	s.must(s.finish(daniel, s.julia))
	c = s.open(katrin)
	s.at(13, "08:14")
	s.must(s.says(katrin, c.Id, false))
	s.hears("escalated", "Andrea", "Daniel", "Karin")
	if got := s.open(andrea); got.Escalated != "08:14" || got.Answers[0].WithMe {
		t.Errorf("a parent does not know: %v", got)
	}
	s.must(s.says(urs, c.Id, true))
	if got, _ := s.read(andrea, c.Id); got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_WITH_PARENT || got.ClosedBy != "Urs Widmer" {
		t.Errorf("with a parent: %v", got)
	}
}

// A child who comes late closes her case (UJ-09.S11); one who was there and is gone opens one, with where she was seen last (S50); ticks of a device without a
// network count from when they were tapped (E5).
func TestRollCall_lateAndGone(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	emma := s.id("Emma Vogel")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	s.must(s.finish(daniel, s.julia))
	c := s.open(karin)
	s.at(12, "08:35")
	late := said(s.julia, isHere, 0, s.row(daniel, s.julia).Marks...)
	late.Arrived = "08:33"
	s.must(s.mark(petra, late))
	s.must(s.mark(petra, late))
	got, err := s.read(katrin, c.Id)
	if err != nil || got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_LATE || got.Closed != "08:33" {
		t.Errorf("late: %v, %v", got, err)
	}
	if e := s.row(daniel, s.julia); e.State != isHere || e.Arrived != "08:33" || e.By != "Petra Lang" || s.result(s.julia) != "LATE" {
		t.Errorf("the row of a late child: %v, %s", e, s.result(s.julia))
	}
	s.run(s.missing.Silent, c.Id)
	s.hears("escalated")
	s.hears("closed", "Daniel", "Katrin", "Urs") // the school admins were never called

	// After the break Emma is gone.
	s.at(12, "10:20")
	gone := said(emma, isMissing, 0)
	gone.LastSeen = "10:00, Pausenplatz"
	s.must(s.mark(daniel, gone))
	c = s.open(daniel)
	if c.Source != safetyv1.MissingSource_MISSING_SOURCE_GONE || c.LastSeen != "10:00, Pausenplatz" || c.Since != "10:20" || c.Escalated != "10:20" || s.result(emma) != "PRESENT" {
		t.Errorf("a child who is gone: %v, %s", c, s.result(emma))
	}
	s.must(s.mark(petra, said(emma, isMissing, 0)))
	if n := s.text(`SELECT count(*)::text FROM missing_child_cases WHERE student_id = $1::uuid`, emma); n != "1" {
		t.Errorf("two reports are %s cases", n)
	}
	// The police looks for her: a tick only says that she is there, until the police is called off.
	s.must(s.police(daniel, c.Id, true))
	s.must(s.mark(petra, said(emma, isHere, 0, s.row(petra, emma).Marks...)))
	if got, _ := s.read(karin, c.Id); got.Closed != "" || got.Seen.GetState() != safetyv1.EvacuationState_EVACUATION_STATE_PRESENT || got.Seen.By != "Petra Lang" {
		t.Errorf("there while the police looks for her: %v", got)
	}
	s.must(s.police(karin, c.Id, false))
	if got, _ := s.read(karin, c.Id); got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND {
		t.Errorf("the police is called off: %v", got)
	}

	// Petra's phone had no network: she had seen Julia after Daniel missed her, and Emma was missing, before Daniel finished the list.
	s.at(13, "08:08")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0)))
	s.at(13, "08:12")
	s.must(s.finish(daniel, s.julia))
	s.at(13, "08:20")
	s.must(s.mark(petra, said(s.julia, isHere, 10*time.Minute), said(emma, isMissing, 10*time.Minute)))
	if s.row(daniel, s.julia).State != isHere || s.result(s.julia) != "PRESENT" {
		t.Error("whoever was seen is there, and in time")
	}
	if c := s.open(karin); c == nil || c.StudentId != emma || c.Source != safetyv1.MissingSource_MISSING_SOURCE_ROLL_CALL {
		t.Errorf("a mark that waited on a device: %v", c)
	}
	// Both tick the same child: one child, and nobody undoes the other.
	other := s.id("Lea Pfister")
	if i := slices.IndexFunc(s.mine(daniel).Entries, func(e *safetyv1.RollCallEntry) bool { return e.StudentId != emma && e.StudentId != s.julia }); i >= 0 {
		other = s.mine(daniel).Entries[i].StudentId
	}
	s.must(s.mark(daniel, said(other, isHere, 0)))
	s.must(s.mark(petra, said(other, isHere, 0)))
	if e := s.row(karin, other); e.State != isHere || len(e.Marks) != 2 {
		t.Errorf("two ticks: %v", e)
	}
	out, err := s.rolls.MarkRollCall(s.as(petra), &safetyv1.MarkRollCallRequest{Day: on(1, 12), Part: morning, Marks: []*safetyv1.RollCallMark{said(other, isMissing, 0)}})
	if err != nil || len(out.NotTaken) != 1 || out.NotTaken[0].Reason != "too_late" || out.NotTaken[0].StudentId != other {
		t.Errorf("a tick of yesterday: %v, %v", out, err)
	}
	// None of the parents has an account that is open: the office is called at once.
	s.exec(`UPDATE users SET status = 'INVITED' WHERE email IN ($1, $2)`, katrin, urs)
	s.exec(`DELETE FROM notifications`)
	s.at(14, "08:10")
	// Emma's case of yesterday is still open: she is there only once somebody has ticked her.
	want(t, "the end without Emma", s.finish(daniel), codes.Aborted, "stale")
	s.must(s.mark(daniel, said(s.julia, isMissing, 0), said(emma, isHere, 0)))
	s.must(s.finish(daniel, s.julia))
	s.hears("escalated", "Andrea", "Karin")
}

// The alert to guardians who are linked for information only is on: the answer of one is a hint, and the case stays open (UJ-09.E42). An absence that is
// reported meanwhile closes the case.
func TestRollCall_hintAndReport(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	s.exec(`UPDATE roll_call_settings SET tells_info_only = true`)
	s.exec(`UPDATE student_guardians SET custody = false, info_only = true, academic_view = false, pickup = false, consent_authority = false, billing = false
		WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians JOIN users USING (user_id) WHERE email = $2)`, s.julia, urs)
	s.everybody(petra, s.julia)
	s.must(s.finish(petra, s.julia))
	c := s.open(karin)
	s.must(s.tell(petra, c.Id))
	s.hears("parents", "Katrin", "Urs")
	s.must(s.says(urs, c.Id, true))
	got := s.open(karin)
	if got == nil || got.Closed != "" || len(got.Answers) != 1 || !got.Answers[0].Hint || got.Escalated != "" {
		t.Errorf("a hint: %v", got)
	}
	s.hears("hint", "Andrea", "Karin")

	fact := presence.AbsenceChanged{StudentID: s.julia, ActorUserID: s.id("Katrin Widmer"), At: s.clock.Now()}
	report := func() {
		t.Helper()
		s.must(safety.Reported(context.Background(), s.pool, s.rolls, s.absent, fact))
	}
	report()
	if s.open(karin) == nil {
		t.Error("an absence of another day closes the case")
	}
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
	report()
	if got, _ := s.read(karin, c.Id); got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_REPORTED {
		t.Errorf("reported meanwhile: %v", got)
	}
	if e := s.row(petra, s.julia); e.State != isExcused || s.result(s.julia) != "UNREPORTED" {
		t.Errorf("the list afterwards: %v", e)
	}
	report()
}

// Claudia Schmid may not know of Emma: Emma is not on her list, she ticks whom she sees and does not finish it (REQ-CUST-SAFE-012).
func TestRollCall_restricted(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	emma, ctx := s.id("Emma Vogel"), s.as(claudia)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, emma)
	svc := s.rollCalls(pool, s.keys)
	req := &safetyv1.GetRollCallsRequest{SiteId: s.lernwil}
	out, err := svc.GetRollCalls(guard(ctx, rollOf+"GetRollCalls", req), req)
	if err != nil || len(out.Lists) == 0 {
		t.Fatalf("%v, %v", out, err)
	}
	for _, l := range out.Lists {
		if l.MayFinish || slices.ContainsFunc(l.Entries, func(e *safetyv1.RollCallEntry) bool { return e.StudentId == emma || strings.HasPrefix(e.Name, "Emma") }) {
			t.Errorf("what she reads: %v", l)
		}
	}
	fin := &safetyv1.FinishRollCallRequest{IdempotencyKey: key(), Part: morning, SiteId: s.lernwil, LevelId: s.level}
	want(t, "she finishes the list", second(svc.FinishRollCall(guard(ctx, rollOf+"FinishRollCall", fin), fin)), codes.FailedPrecondition, "ask_office")
}

// What the check-in says for other lists (onsite.CheckIn; the chores of today): who is awaited, who is there and who is missing.
func TestRollCall_saysWhoIsThere(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	emma, levin := s.id("Emma Vogel"), s.id("Levin Kaufmann")
	s.must(s.mark(claudia, said(emma, isHere, 0), said(levin, isMissing, 0)))
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		got, err := s.rolls.CheckedIn(context.Background(), tx, s.clock.Now())
		if got[emma] != onsite.Arrived || got[levin] != onsite.Lacking || got[s.julia] != onsite.Awaited {
			t.Errorf("Emma %v, Levin %v, Julia %v", got[emma], got[levin], got[s.julia])
		}
		return err
	})
	s.must(err)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	tx, err := s.pool.Begin(context.Background())
	s.must(err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := s.rolls.CheckedIn(gone, tx, s.clock.Now()); err == nil {
		t.Error("no error without a database")
	}
}

// On the next day the lists still say whom they missed: a finished one what it counted, one that nobody finished its last word, and the afternoon what the
// morning said when nothing else was said of it. Whoever came late was there.
func TestRollCall_saysWhoWasMissing(t *testing.T) {
	t.Parallel()
	bg := context.Background()
	s := newCheckIn(t, true, true)
	emma, levin := s.id("Emma Vogel"), s.id("Levin Kaufmann")
	monday := time.Date(s.clock.Now().Year(), s.clock.Now().Month(), s.clock.Now().Day(), 0, 0, 0, 0, time.UTC)
	missed := func() map[string]presence.Halves {
		t.Helper()
		out := map[string]presence.Halves{}
		s.must(pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
			got, err := s.rolls.Missed(bg, tx, monday, monday, []string{emma, levin, s.julia})
			for id, days := range got {
				out[id] = days[monday]
			}
			return err
		}))
		return out
	}
	s.must(s.mark(claudia, said(emma, isHere, 0), said(levin, isMissing, 0)))
	if got := missed(); len(got) != 1 || got[levin] != presence.Whole {
		t.Errorf("a list that nobody finished: %v", got)
	}
	add := func(student, half, result string) {
		t.Helper()
		_, err := s.pool.Exec(bg, `INSERT INTO roll_call_results (student_id, day, half, result) VALUES ($1::uuid, $2, $3, $4)`, student, monday, half, result)
		s.must(err)
	}
	add(levin, "1", "LATE")
	add(s.julia, "1", "UNREPORTED")
	add(s.julia, "3", "PRESENT")
	add(emma, "3", "UNREPORTED")
	if got := missed(); len(got) != 2 || got[s.julia] != (presence.Halves{Morning: true}) || got[emma] != (presence.Halves{Afternoon: true}) {
		t.Errorf("finished lists: %v", got)
	}
	gone, cancel := context.WithCancel(bg)
	cancel()
	tx, err := s.pool.Begin(bg)
	s.must(err)
	defer func() { _ = tx.Rollback(bg) }()
	if _, err := s.rolls.Missed(gone, tx, monday, monday, nil); err == nil {
		t.Error("no error without a database")
	}
}
