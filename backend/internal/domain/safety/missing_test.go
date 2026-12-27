package safety_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	daniel = "daniel.ryser@example.ch"
	katrin = "katrin.widmer@example.ch"
	urs    = "urs.widmer@example.ch"
)

// lost is the school with a drill at Lernwil that ends at 14:21 without Julia Widmer, whose coach is Daniel Ryser and whose parents are Katrin and Urs.
type lost struct {
	*school
	svc     *safety.Attendance
	missing *safety.Missing
	julia   string
	alarm   string
}

func (s *school) cases() *safety.Missing {
	p := &presence.Hooks{}
	p.AddSource(s.absent)
	return safety.NewMissing(command.Runner{Feature: safety.Name, Pool: s.pool, Clock: s.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).WithPresence(p)
}

// rules sets who is told at once, and whether the parents wait.
func (s *school) rules(office, coach, wait bool) {
	s.exec(`UPDATE safety_settings SET evacuation_tells_office = $1, evacuation_tells_coach = $2, evacuation_parents_wait = $3`, office, coach, wait)
}

func newLost(t *testing.T) *lost {
	t.Helper()
	s := &lost{school: newSchool(t)}
	s.svc, s.missing, s.julia = s.service(s.pool), s.cases(), s.id("Julia Widmer")
	s.exec(`WITH u AS (INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		SELECT $1, 'Urs', 'Widmer', $2, 'ACTIVE', 'de-CH', '2026-08-01', '2026-08-01' RETURNING user_id),
		g AS (INSERT INTO guardians (user_id, created_at, updated_at) SELECT user_id, '2026-08-01', '2026-08-01' FROM u RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $3::uuid, guardian_id, true, true, false, true, true, false, '[2026-08-01,)' FROM g`,
		urs, int32(authz.RoleGuardian), s.julia)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT guardian_id, 'MOBILE', '+41790005354' FROM guardians JOIN users USING (user_id) WHERE email = $1 ON CONFLICT DO NOTHING`, urs)
	return s
}

// ends runs the drill of 14:05 and ends it at 14:21 without Julia; it returns her case.
func (s *lost) ends() *safetyv1.MissingCase {
	s.t.Helper()
	s.at(12, "14:05")
	s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
	s.all(petra, s.svc, s.alarm, "Julia Widmer")
	s.at(12, "14:21")
	if err := s.end(claudia, s.svc, s.alarm, "Karin Tobler"); err != nil {
		s.t.Fatal(err)
	}
	return s.open(karin)
}

func (s *lost) open(who string) *safetyv1.MissingCase {
	s.t.Helper()
	out, err := s.missing.ListOpenCases(s.as(who), &safetyv1.ListOpenCasesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	if len(out.Cases) == 0 {
		return nil
	}
	return out.Cases[0]
}

func (s *lost) read(who, id string) (*safetyv1.MissingCase, error) {
	out, err := s.missing.GetMissingCase(s.as(who), &safetyv1.GetMissingCaseRequest{CaseId: id})
	return out.GetCase(), err
}

// heard are the people with a notice about the case that says what: "opened", "parents".
func (s *school) heard(what string) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT u.first_name, n.payload FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 ORDER BY u.first_name`, safety.KindMissing)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var who string
		var payload []byte
		if err := rows.Scan(&who, &payload); err != nil {
			s.t.Fatal(err)
		}
		if p, err := notify.ParseParams(payload); err != nil || p.Subject == what {
			out = append(out, who)
		}
	}
	return out
}

func (s *school) hears(what string, want ...string) {
	s.t.Helper()
	if got := s.heard(what); !slices.Equal(got, slices.Concat([]string{}, want)) {
		s.t.Errorf("%s: %v hear it, want %v", what, got, want)
	}
}

func (s *lost) tell(who, id string) error {
	return second(s.missing.TellParents(s.as(who), &safetyv1.TellParentsRequest{IdempotencyKey: key(), CaseId: id}))
}
func (s *lost) close(who, id string) error {
	return second(s.missing.CloseMissingCase(s.as(who), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: key(), CaseId: id}))
}
func (s *lost) police(who, id string, informed bool) error {
	return second(s.missing.SetPoliceInformed(s.as(who), &safetyv1.SetPoliceInformedRequest{IdempotencyKey: key(), CaseId: id, Informed: informed}))
}
func (s *lost) says(who, id string, withMe bool) error {
	return second(s.missing.AnswerMissingCase(s.as(who), &safetyv1.AnswerMissingCaseRequest{IdempotencyKey: key(), CaseId: id, WithMe: withMe}))
}

func (s *lost) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// Who hears of a missing child at once, by the setting (REQ-CUST-SAFE-015): every school admin always, the secretary, the coach and the parents as the
// school has set it; a guardian whom a pickup restriction names never, and nobody hears of a case for an adult or a visitor. Without a coach the school
// admins alone are told; two school admins who tell the parents at once give one alert (UJ-09.E86).
// @UJ-09.E86
func TestMissing_whoIsTold(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	for _, c := range []struct {
		name                string
		office, coach, wait bool
		opened, parents     []string
	}{
		{"as in every other case", true, false, false, []string{"Andrea", "Karin"}, []string{"Katrin", "Urs"}},
		{"the coach, and the parents wait", false, true, true, []string{"Daniel", "Karin"}, nil},
		{"everybody at once", true, true, false, []string{"Andrea", "Daniel", "Karin"}, []string{"Katrin", "Urs"}},
		{"the school admins alone", false, false, true, []string{"Karin"}, nil},
	} {
		s.exec(`DELETE FROM missing_child_cases`)
		s.exec(`DELETE FROM evacuation_events`)
		s.exec(`DELETE FROM notifications`)
		s.rules(c.office, c.coach, c.wait)
		got := s.ends()
		t.Log(c.name)
		s.hears("opened", c.opened...)
		s.hears("parents", c.parents...)
		if got.ParentsWait != c.wait || got.MayTell != c.wait || got.Office != c.office || (got.Coach != "") != c.coach || got.ParentsToldBy != "" || (got.ParentsTold != "") == c.wait {
			t.Errorf("%s: %v", c.name, got)
		}
		// Whoever ended the alarm reads the case; a colleague does not know of it, and a parent only once she was told.
		if s.open(claudia) == nil || s.open(petra) != nil || (s.open(katrin) == nil) != c.wait || s.open("mirjam@example.ch") != nil {
			t.Errorf("%s: the wrong people read the case", c.name)
		}
	}

	// No coach: the school admins alone.
	reset := func(office, coach, wait bool) *safetyv1.MissingCase {
		s.exec(`DELETE FROM missing_child_cases`)
		s.exec(`DELETE FROM evacuation_events`)
		s.exec(`DELETE FROM notifications`)
		s.rules(office, coach, wait)
		return s.ends()
	}
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, s.julia)
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE name = '5./6. Klasse'`)
	reset(false, true, true)
	s.hears("opened", "Karin")

	// A pickup restriction names Urs: he hears nothing, also not of the end, and finds no case.
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB', '[2027-01-01,)', '2027-01-01' FROM guardians JOIN users USING (user_id) WHERE email = $2`, s.julia, urs)
	c := reset(true, false, true)
	if fmt.Sprint(c.NotTo) != "[Urs Widmer]" || slices.ContainsFunc(c.Numbers, func(n *safetyv1.MissingNumber) bool { return n.Name == "Urs Widmer" }) {
		t.Errorf("the case with a restriction: %v", c)
	}
	// Two school admins decide at the same moment: one alert.
	s.exec(`UPDATE users SET roles = roles | $1 WHERE email = $2`, int32(authz.RoleSchoolAdmin), daniel)
	var wg sync.WaitGroup
	for _, who := range []string{karin, daniel} {
		ctx := s.as(who)
		wg.Go(func() {
			if err := second(s.missing.TellParents(ctx, &safetyv1.TellParentsRequest{IdempotencyKey: key(), CaseId: c.Id})); err != nil {
				t.Errorf("%s: %v", who, err)
			}
		})
	}
	wg.Wait()
	s.hears("parents", "Katrin")
	for _, who := range []string{andrea, claudia, katrin} {
		want(t, who+" tells the parents", s.tell(who, c.Id), codes.PermissionDenied, "case")
	}
	want(t, "somebody who does not know of it tells the parents", s.tell(petra, c.Id), codes.NotFound, "case")
	want(t, "Urs answers", s.says(urs, c.Id, true), codes.NotFound, "case")
	s.must(s.close(andrea, c.Id))
	want(t, "the parents of a closed case", s.tell(karin, c.Id), codes.FailedPrecondition, "closed")
	s.hears("closed", "Claudia", "Daniel", "Karin", "Katrin")
}

// The parents wait for a school admin (UJ-09.S89): she is asked again and again, whoever cannot decide gets the numbers after the first take-over time, the
// police waits for nobody, and the answers of the parents.
func TestMissing(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.rules(false, true, true)
	c := s.ends()
	if c.FullName != "Julia Widmer" || c.ClassName != "5./6. Klasse" || c.Since != "14:21" || !c.Drill || c.Site != "Lernwil" || c.Told != "Karin Tobler" || c.OpenedBy != "Claudia Schmid" || c.Coach != "Daniel Ryser" ||
		c.EvacuationId != s.alarm || c.AsParent || len(c.Numbers) == 0 {
		t.Errorf("the case: %v", c)
	}
	// The alarm holds it as a case, and nobody has to answer for her.
	if l := s.list(claudia, s.svc, s.alarm); l.Evacuation.Unanswered != 0 || of(l, "Julia Widmer").Answer != safetyv1.EvacuationAnswer_EVACUATION_ANSWER_CASE {
		t.Errorf("the ended alarm: %v", l.Evacuation)
	}
	for _, who := range []string{daniel, claudia} {
		got, err := s.read(who, c.Id)
		if err != nil || !got.ParentsWait || got.MayTell || len(got.Numbers) != 0 || !got.NumbersLater {
			t.Errorf("%s before the take-over time: %v, %v", who, got, err)
		}
		want(t, who+" tells the parents", s.tell(who, c.Id), codes.PermissionDenied, "case")
	}
	for _, who := range []string{petra, katrin} {
		want(t, who+" reads the case", second(s.read(who, c.Id)), codes.NotFound, "case")
		want(t, who+" closes the case", func() error {
			if who == katrin {
				return s.says(katrin, c.Id, true)
			}
			return s.close(who, c.Id)
		}(), codes.NotFound, "case")
	}
	for _, who := range []string{"elena.rossi@example.ch", "beat.zimmermann@example.ch"} {
		if s.text(`SELECT count(*)::text FROM users WHERE email = $1`, who) != "0" {
			want(t, who, second(s.read(who, c.Id)), codes.PermissionDenied, "case")
		}
	}

	// Nobody decides: every school admin hears again after five minutes, and after five more.
	job := jobs.Job{Payload: []byte(c.Id)}
	for _, at := range []string{"14:26", "14:31"} {
		s.at(12, at)
		s.must(s.missing.Undecided(context.Background(), job))
	}
	s.hears("undecided", "Karin", "Karin")
	if due := s.text(`SELECT to_char(max(run_at) AT TIME ZONE 'Europe/Zurich', 'HH24:MI') FROM background_jobs WHERE kind = $1`, safety.JobUndecided); due != "14:36" {
		t.Errorf("the next reminder: %s", due)
	}
	if got, _ := s.read(daniel, c.Id); got.NumbersLater || !slices.ContainsFunc(got.Numbers, func(n *safetyv1.MissingNumber) bool { return n.Name == "Urs Widmer" && n.Phone == "+41790005354" }) {
		t.Errorf("the numbers for the coach: %v", got.Numbers)
	}

	// Daniel informs the police: Karin is asked in the same breath, and the case does not close without calling her off.
	s.must(s.police(daniel, c.Id, true))
	s.must(s.police(claudia, c.Id, true))
	s.hears("police_wait", "Karin")
	if got := s.open(karin); got.Police != "14:31" || got.PoliceBy != "Daniel Ryser" {
		t.Errorf("the police: %v", got)
	}
	want(t, "found while the police looks for her", s.close(karin, c.Id), codes.FailedPrecondition, "police")
	s.at(12, "14:33")
	s.must(s.tell(karin, c.Id))
	s.must(s.tell(karin, c.Id))
	s.hears("parents", "Katrin", "Urs")
	// The case is open: that the parents know takes the numbers from nobody who calls them.
	for _, who := range []string{daniel, claudia} {
		if got, _ := s.read(who, c.Id); got.ParentsWait || got.NumbersLater || len(got.Numbers) == 0 {
			t.Errorf("%s once the parents know: %v", who, got)
		}
	}
	mother := s.open(katrin)
	if !mother.AsParent || mother.Police == "" || mother.ParentsWait || mother.Coach != "" || mother.Told != "" || len(mother.Numbers) != 0 || mother.PoliceBy != "" || mother.OpenedBy != "" {
		t.Errorf("what the mother reads: %v", mother)
	}

	// Not with me changes nothing else; with me waits for the police to be called off.
	s.at(12, "14:35")
	s.must(s.says(katrin, c.Id, false))
	s.at(12, "14:36")
	s.must(s.says(urs, c.Id, true))
	if got := s.open(karin); len(got.Answers) != 2 || got.Answers[0].Name != "Katrin Widmer" || got.Answers[0].Clock != "14:35" || got.Answers[0].WithMe || !got.Answers[1].WithMe || got.ParentsToldBy != "Karin Tobler" {
		t.Errorf("the answers: %v", got)
	}
	if got := s.open(katrin); len(got.Answers) != 1 {
		t.Errorf("the mother reads what the father answered: %v", got.Answers)
	}
	s.hears("with_parent", "Claudia", "Daniel", "Karin")
	s.must(s.police(andrea, c.Id, false))
	closed, err := s.read(katrin, c.Id)
	if err != nil || closed.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_WITH_PARENT || closed.ClosedBy != "Urs Widmer" || closed.Closed != "14:36" {
		t.Errorf("the end: %v, %v", closed, err)
	}
	s.hears("closed", "Claudia", "Daniel", "Karin", "Katrin", "Urs")
	want(t, "an answer after the end", s.says(katrin, c.Id, true), codes.FailedPrecondition, "closed")
	want(t, "the police after the end", s.police(karin, c.Id, true), codes.FailedPrecondition, "closed")
	want(t, "found again", s.close(karin, c.Id), codes.FailedPrecondition, "closed")
	s.must(s.missing.Undecided(context.Background(), job))
	s.hears("undecided", "Karin", "Karin")
	want(t, "no case", s.close(karin, "x"), codes.NotFound, "case")
	want(t, "another case", s.close(karin, key()), codes.NotFound, "case")
}

// Found before anybody told the parents: they get no alert, the closing says so, and they find the case nowhere (UJ-09.S89). A tick that arrives after the end
// stands on the case and goes to everybody who knows of it, the parents only when they were told (UJ-09.S91).
func TestMissing_seenLate(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.rules(false, true, true)
	c := s.ends()
	want(t, "nobody informed the police", s.police(karin, c.Id, false), codes.FailedPrecondition, "police")
	s.at(12, "14:31")
	late := tick(s.julia, notHere, 19*time.Minute)
	s.ticks(lukas, s.svc, s.alarm, late, late)
	s.hears("seen", "Claudia", "Daniel", "Karin")
	if got := s.open(daniel); got.Seen.GetState() != notHere || got.Seen.Clock != "14:12" || got.Seen.By != "Lukas Meier" || got.SeenReceived != "14:31" {
		t.Errorf("reported as not here: %v", got.Seen)
	}
	// The parents hear it with the alarm, and everybody that she was there after all.
	s.must(s.tell(karin, c.Id))
	s.hears("seen", "Claudia", "Daniel", "Karin", "Katrin", "Urs")
	s.ticks(petra, s.svc, s.alarm, tick(s.julia, there, 18*time.Minute))
	s.hears("seen", "Claudia", "Claudia", "Daniel", "Daniel", "Karin", "Karin", "Katrin", "Katrin", "Urs", "Urs")
	if got := s.open(karin); got.Seen.GetState() != there || got.Seen.Clock != "14:13" {
		t.Errorf("seen at the assembly point: %v", got.Seen)
	}
	if got := s.open(katrin); got.Seen.GetState() != there || got.Seen.Clock != "14:13" {
		t.Errorf("what the mother reads of it: %v", got.Seen)
	}
	if e := s.list(karin, s.svc, s.alarm).Evacuation.End; e.Missing.Children != 1 {
		t.Errorf("a late tick changed the numbers: %v", e)
	}
	s.must(s.close(daniel, c.Id))

	s.exec(`DELETE FROM missing_child_cases`)
	s.exec(`DELETE FROM missing_child_words`)
	s.exec(`DELETE FROM evacuation_events`)
	s.exec(`DELETE FROM notifications`)
	c = s.ends()
	s.must(s.close(daniel, c.Id))
	s.hears("closed", "Claudia", "Karin")
	if n := s.text(`SELECT count(*)::text FROM notifications n JOIN users u USING (user_id) WHERE u.last_name = 'Widmer'`); n != "0" {
		t.Errorf("the parents have %s notices", n)
	}
	want(t, "the mother reads the case", second(s.read(katrin, c.Id)), codes.NotFound, "case")
	if got, err := s.read(karin, c.Id); err != nil || got.ParentsTold != "" || got.Outcome != safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND || got.ClosedBy != "Daniel Ryser" || len(got.Numbers) != 0 {
		t.Errorf("the closed case: %v, %v", got, err)
	}
}

// Between two school years, before the new classes are entered, a child is still at the school (attending.At): she can be named at the assembly point, and her
// case goes to her coach.
func TestMissing_betweenTwoSchoolYears(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.rules(false, true, true)
	s.clock.Set(time.Date(2027, 8, 17, 10, 0, 0, 0, clock.Zurich))
	id := s.starts(petra, s.svc, aDrill).EvacuationId
	s.ticks(petra, s.svc, id, tick(s.julia, missing, 0))
	s.must(s.end(petra, s.svc, id, "Karin Tobler"))
	if c := s.open(daniel); c == nil || c.FullName != "Julia Widmer" || c.ClassName != "5./6. Klasse" || c.Coach != "Daniel Ryser" {
		t.Errorf("her case: %v", c)
	}
}

// The coach is the child's father too: as long as nobody told the parents he reads the case as the coach, then as the father who is asked, whatever view he is in.
func TestMissing_theCoachIsHerFather(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.exec(`UPDATE users SET roles = roles | $1 WHERE email = $2`, int32(authz.RoleGuardian), daniel)
	s.exec(`UPDATE guardians SET user_id = (SELECT user_id FROM users WHERE email = $1) WHERE user_id = (SELECT user_id FROM users WHERE email = $2)`, daniel, urs)
	s.rules(false, true, true)
	c := s.ends()
	if got := s.open(daniel); got.AsParent || !got.ParentsWait {
		t.Errorf("before: %v", got)
	}
	s.must(s.tell(karin, c.Id))
	if got := s.open(daniel); !got.AsParent || len(got.Numbers) != 0 || got.Told != "" {
		t.Errorf("as the father: %v", got)
	}
	if got, err := s.read(daniel, c.Id); err != nil || !got.AsParent {
		t.Errorf("the page of the case: %v, %v", got, err)
	}
	s.must(s.says(daniel, c.Id, true))
	want(t, "the mother informs the police", s.police(katrin, c.Id, true), codes.PermissionDenied, "case")
}

// What the late ticks say together is announced, once, whatever comes in one call; a sighting that is taken back is taken back for everybody; and a tick of
// the drill before the emergency is no sighting (UJ-09.S91).
func TestMissing_seenLateAndTakenBack(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.rules(false, true, true)
	c := s.ends()
	s.at(12, "14:31")
	seen := tick(s.julia, there, 19*time.Minute)
	s.ticks(lukas, s.svc, s.alarm, seen, tick(s.julia, open, 18*time.Minute, seen.Id))
	s.hears("seen")
	if got := s.open(karin); got.Seen != nil {
		t.Errorf("ticked and taken back in one call: %v", got.Seen)
	}
	again := tick(s.julia, there, 17*time.Minute)
	s.ticks(petra, s.svc, s.alarm, again, tick(s.julia, notHere, 18*time.Minute))
	s.hears("seen", "Claudia", "Daniel", "Karin")
	if got := s.open(karin); got.Seen.GetState() != there || got.Seen.Clock != "14:14" || got.Seen.By != "Petra Lang" {
		t.Errorf("there goes before not here: %v", got.Seen)
	}
	if p := of(s.list(karin, s.svc, s.alarm), "Julia Widmer"); p.Late.GetClock() != "14:14" {
		t.Errorf("the list: %v", p.Late)
	}
	// She had ticked the wrong name, and what is left is that Julia was reported as not here.
	s.ticks(petra, s.svc, s.alarm, tick(s.julia, open, 16*time.Minute, again.Id))
	if got := s.open(karin); got.Seen.GetState() != notHere || got.Seen.Clock != "14:13" {
		t.Errorf("after the first was taken back: %v", got.Seen)
	}
	s.exec(`UPDATE evacuation_marks SET replaces = '{}' WHERE state = 'OPEN'`)
	left := s.text(`SELECT mark_id::text FROM evacuation_marks WHERE state = 'NOT_HERE'`)
	s.ticks(petra, s.svc, s.alarm, tick(s.julia, open, 15*time.Minute, left, seen.Id, again.Id))
	s.hears("unseen", "Claudia", "Daniel", "Karin")
	if got := s.open(karin); got.Seen != nil || got.SeenReceived != "" {
		t.Errorf("everything taken back: %v", got.Seen)
	}
	s.must(s.close(karin, c.Id))

	// The drill at 14:05, the emergency at 14:12: a phone that ticked her at 14:06 says nothing about the emergency.
	s.exec(`DELETE FROM missing_child_cases`)
	s.exec(`DELETE FROM evacuation_events`)
	s.exec(`DELETE FROM notifications`)
	s.at(12, "14:05")
	s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
	s.at(12, "14:12")
	s.starts(claudia, s.svc, anAlarm)
	s.all(petra, s.svc, s.alarm, "Julia Widmer")
	s.at(12, "14:21")
	s.must(s.end(claudia, s.svc, s.alarm, "Karin Tobler"))
	s.ticks(lukas, s.svc, s.alarm, tick(s.julia, there, 15*time.Minute))
	s.hears("seen")
	if got := s.open(karin); got.Seen != nil {
		t.Errorf("a tick of the drill: %v", got.Seen)
	}
}

// Nobody of the parents could be reached: the case says so and gives the numbers to everybody who reads it, the reminders go on, and nothing claims that the
// parents know. One of two reached: the other one is named. Whom a restriction names is not among them.
func TestMissing_nobodyReached(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE email = $1`, katrin)
	s.exec(`UPDATE users SET status = 'INVITED' WHERE email = $1`, urs)
	s.rules(true, true, false)
	c := s.ends()
	if !c.NobodyReached || !c.ParentsWait || c.ParentsTold != "" || !c.MayTell || fmt.Sprint(c.NotReached) != "[Katrin Widmer Urs Widmer]" {
		t.Errorf("nobody reached: %v", c)
	}
	s.hears("unreached", "Andrea", "Daniel", "Karin")
	for _, who := range []string{daniel, claudia} {
		if got := s.open(who); len(got.Numbers) == 0 || got.NumbersLater || !got.NobodyReached {
			t.Errorf("%s has nobody to call: %v", who, got)
		}
	}
	s.at(12, "14:26")
	s.must(s.missing.Undecided(context.Background(), jobs.Job{Payload: []byte(c.Id)}))
	s.hears("unreached", "Andrea", "Daniel", "Karin", "Karin")
	if due := s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1 AND run_at > '2027-01-12 14:30+01'`, safety.JobUndecided); due != "1" {
		t.Errorf("%s reminders follow", due)
	}

	// Katrin has an account now, and Karin tries again.
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, katrin)
	s.must(s.tell(karin, c.Id))
	if got := s.open(daniel); got.NobodyReached || got.ParentsTold != "14:26" || fmt.Sprint(got.NotReached) != "[Urs Widmer]" {
		t.Errorf("one reached: %v", got)
	}
	if got := s.open(katrin); len(got.NotReached) != 0 {
		t.Errorf("the mother reads who was not reached: %v", got.NotReached)
	}

	// Both locked out, and a restriction names Urs: he is not named as somebody to call.
	s.exec(`DELETE FROM missing_child_cases`)
	s.exec(`DELETE FROM evacuation_events`)
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE email = ANY($1)`, []string{katrin, urs})
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB', '[2027-01-01,)', '2027-01-01' FROM guardians JOIN users USING (user_id) WHERE email = $2`, s.julia, urs)
	if c := s.ends(); !c.NobodyReached || fmt.Sprint(c.NotReached) != "[Katrin Widmer]" {
		t.Errorf("with a restriction: %v", c)
	}
}

// On a list that nobody ended the school admin opens the case of a child, never of an adult (UJ-09.E87).
func TestMissing_fromAListNobodyEnded(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.alarm = s.starts(petra, s.svc, aDrill).EvacuationId
	s.all(petra, s.svc, s.alarm, "Julia Widmer", "Claudia Schmid")
	s.at(12, "14:45")
	s.starts(petra, s.svc, aDrill)
	opens := func(person string) error {
		return second(s.svc.AnswerOpenPerson(s.as(karin), &safetyv1.AnswerOpenPersonRequest{IdempotencyKey: key(), EvacuationId: s.alarm, PersonId: person, Answer: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_CASE}))
	}
	want(t, "a case for an adult", opens(s.id("Claudia Schmid")), codes.InvalidArgument, "answer")
	// A phone had ticked her in time; its tick comes before anybody opens the case.
	s.ticks(lukas, s.svc, s.alarm, tick(s.julia, there, 40*time.Minute))
	s.must(opens(s.julia))
	if c := s.open(andrea); c.Seen.GetState() != there || c.Seen.Clock != "14:05" || c.Seen.By != "Lukas Meier" {
		t.Errorf("the case knows nothing of the tick: %v", c.Seen)
	}
	want(t, "twice", opens(s.julia), codes.FailedPrecondition, "answered")
	if c := s.open(andrea); c == nil || c.OpenedBy != "Karin Tobler" || c.Since != "14:45" || c.ParentsTold != "14:45" {
		t.Errorf("the case: %v", c)
	}
	s.hears("opened", "Andrea")
	s.hears("parents", "Katrin", "Urs")
}

func TestSafetySettings(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	admin := s.as(karin)
	got, err := s.missing.GetSafetySettings(admin, &safetyv1.GetSafetySettingsRequest{})
	s.must(err)
	if w := got.Settings; !w.TellsOffice || w.TellsCoach || w.ParentsWait || w.TakeOverMinutes != 5 {
		t.Errorf("a new school: %v", w)
	}
	save := func(who string, w *safetyv1.SafetySettings) (*safetyv1.SaveSafetySettingsResponse, error) {
		return s.missing.SaveSafetySettings(s.as(who), &safetyv1.SaveSafetySettingsRequest{IdempotencyKey: key(), Settings: w})
	}
	next := &safetyv1.SafetySettings{TellsCoach: true, ParentsWait: true, TakeOverMinutes: 10, Version: got.Settings.Version}
	first, err := save(karin, next)
	s.must(err)
	want(t, "an older form", second(save(karin, next)), codes.Aborted, "stale")
	next.Version = first.Version
	if again, err := save(karin, next); err != nil || again.Version != first.Version {
		t.Errorf("nothing changed: %v, %v", again, err)
	}
	if n := s.text(`SELECT string_agg(before_value || ' ' || after_value, ';') FROM admin_audit_log WHERE field = 'missing_child'`); n !=
		`{"office":true,"coach":false,"parents_wait":false,"take_over_minutes":5} {"office":false,"coach":true,"parents_wait":true,"take_over_minutes":10}` {
		t.Errorf("the audit row: %s", n)
	}
	for _, minutes := range []int32{0, 61} {
		want(t, "the minutes", second(save(karin, &safetyv1.SafetySettings{TakeOverMinutes: minutes, Version: first.Version})), codes.InvalidArgument, "take_over_minutes")
	}
	want(t, "the secretary saves", second(save(andrea, next)), codes.PermissionDenied, "case")
	want(t, "the secretary reads", second(s.missing.GetSafetySettings(s.as(andrea), &safetyv1.GetSafetySettingsRequest{})), codes.PermissionDenied, "case")
}

func TestMissing_aLostDatabase(t *testing.T) {
	t.Parallel()
	s := newLost(t)
	s.rules(false, true, true)
	c := s.ends()
	admin := s.as(karin)
	pool, cut := testfx.Faulty(t, s.pool)
	good := s.pool
	s.pool = pool
	broken := s.cases()
	s.pool = good
	state := `SELECT concat_ws('|', (SELECT string_agg(row_version || coalesce(outcome, ''), ',') FROM missing_child_cases), (SELECT count(*) FROM missing_child_told), (SELECT count(*) FROM missing_child_answers),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM background_jobs), (SELECT row_version FROM safety_settings))`
	loses := func(what string, do func() error) {
		t.Helper()
		cut.EveryStatement(t, good, what, state, do)
	}
	loses("the open cases", func() error { return second(broken.ListOpenCases(admin, &safetyv1.ListOpenCasesRequest{})) })
	loses("a case", func() error {
		return second(broken.GetMissingCase(admin, &safetyv1.GetMissingCaseRequest{CaseId: c.Id}))
	})
	loses("the settings", func() error { return second(broken.GetSafetySettings(admin, &safetyv1.GetSafetySettingsRequest{})) })
	loses("the reminder", func() error {
		if err := broken.Undecided(context.Background(), jobs.Job{Payload: []byte(c.Id)}); err != nil {
			return status.Error(codes.Internal, jobs.Class(err))
		}
		return nil
	})
	loses("the parents", func() error {
		return second(broken.TellParents(admin, &safetyv1.TellParentsRequest{IdempotencyKey: key(), CaseId: c.Id}))
	})
	loses("the police", func() error {
		return second(broken.SetPoliceInformed(admin, &safetyv1.SetPoliceInformedRequest{IdempotencyKey: key(), CaseId: c.Id, Informed: true}))
	})
	loses("an answer", func() error {
		return second(broken.AnswerMissingCase(s.as(urs), &safetyv1.AnswerMissingCaseRequest{IdempotencyKey: key(), CaseId: c.Id, WithMe: true}))
	})
	loses("the police is called off", func() error {
		return second(broken.SetPoliceInformed(admin, &safetyv1.SetPoliceInformedRequest{IdempotencyKey: key(), CaseId: c.Id}))
	})
	loses("the settings are saved", func() error {
		return second(broken.SaveSafetySettings(admin, &safetyv1.SaveSafetySettingsRequest{IdempotencyKey: key(), Settings: &safetyv1.SafetySettings{TakeOverMinutes: 7, Version: 1}}))
	})
}
