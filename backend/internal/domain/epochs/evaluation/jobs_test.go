package evaluation_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
)

// UJ-16.S52: 7 days after the closing week, 14 days after that and 7 days before the next epoch each teacher with an open completion gets
// one notice per offering with the count, the coach one for an open self module, and nobody else; a restart sends nothing twice. The
// third date comes before the second here, because the Christmas break lies between the epochs.
func TestThreeReminders(t *testing.T) {
	s := newSite(t)
	olivia, tim, finn := s.student("Olivia", "Nyffeler"), s.student("Tim", "Aebi"), s.student("Finn", "Gerber")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia, tim, finn)
	history := s.offering("Geschichte: Entdeckungen", 1, 1, 1, olivia)
	pots := s.offering("Töpfern", 2, 1, 1, olivia)
	s.exec(`UPDATE modules SET kind = 'STUDY_TIME', workload_ws = NULL WHERE title = 'Töpfern'`)
	self := s.selfModule(finn)
	s.saveEpoch(2, 0)
	wt, ht, coach := s.teacherOf(wood), s.teacherOf(history), s.coachOf(finn)
	s.at(2026, 12, 16, 9)
	s.record(wt, wood, done, olivia)
	s.record(ht, history, remove, olivia) // the teacher did her part: *Bitte abmelden* waits for the coach, not for her
	check := func(when string, wantWood, wantSelf int, count string) {
		t.Helper()
		if got := s.told(evaluation.KindCompletionsOpen, wt, wood); got != wantWood {
			t.Errorf("%s: the teacher has %d reminders, want %d", when, got, wantWood)
		}
		if got := s.told(evaluation.KindSelfCompletionOpen, coach, self); got != wantSelf {
			t.Errorf("%s: the coach has %d reminders, want %d", when, got, wantSelf)
		}
		if s.all(evaluation.KindCompletionsOpen) != wantWood || s.told(evaluation.KindCompletionsOpen, s.teacherOf(pots), pots) != 0 {
			t.Errorf("%s: somebody else is reminded", when)
		}
		if count != "" && s.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND payload = $2`, evaluation.KindCompletionsOpen, reminder("Holzwerkstatt III", count)) == 0 {
			t.Errorf("%s: no reminder names %s open", when, count)
		}
	}
	s.at(2026, 12, 24, 23)
	s.run()
	check("the day before", 0, 0, "")
	s.at(2026, 12, 25, 6)
	s.run()
	check("the first", 1, 1, "2")
	s.runner = s.newRunner() // a restart
	s.run()
	check("after a restart", 1, 1, "")
	s.at(2026, 12, 28, 6)
	s.run()
	check("the third", 2, 2, "2")
	s.at(2027, 1, 6, 9)
	s.record(wt, wood, done, finn)
	s.at(2027, 1, 8, 6)
	s.run()
	check("the second", 3, 3, "1")
	if n := s.n(`SELECT count(*) FROM epoch_reminders WHERE epoch_id = $1::uuid AND kind LIKE 'COMPLETION%'`, s.epoch(2)); n != 4 {
		t.Errorf("%d of four jobs ran", n)
	}
	s.at(2027, 2, 1, 6)
	s.record(wt, wood, done, tim)
	s.run()
	check("later", 3, 3, "")
}

// The days follow the epoch: a next epoch that moves takes the third reminder and the notice with it, and an earlier job does nothing.
func TestTheDaysFollowTheEpoch(t *testing.T) {
	s := newSite(t)
	olivia := s.student("Olivia", "Nyffeler")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia)
	wt, kid := s.teacherOf(wood), s.accountOf(olivia)
	s.saveEpoch(2, 0)
	// Epoch 3 starts two days later: the third reminder is on the 30th, the notice on the 6th.
	s.saveEpoch(3, 2)
	s.at(2026, 12, 25, 6)
	s.run()
	s.at(2026, 12, 28, 6)
	s.run()
	if n := s.told(evaluation.KindCompletionsOpen, wt); n != 1 {
		t.Fatalf("a job for a day that moved: %d reminders", n)
	}
	s.at(2026, 12, 30, 6)
	s.run()
	if s.told(evaluation.KindCompletionsOpen, wt) != 2 || s.told(evaluation.KindCompletionsDone, kid) != 0 {
		t.Fatalf("30 December: %d reminders, %d notices", s.told(evaluation.KindCompletionsOpen, wt), s.told(evaluation.KindCompletionsDone, kid))
	}
	s.at(2027, 1, 6, 6)
	s.run()
	if s.told(evaluation.KindCompletionsDone, kid) != 1 {
		t.Fatal("no notice on the first day of the next epoch")
	}
}

// An epoch saved on or after its own first day still brings the notice of the epoch before it, once; a save that moves no first day brings
// nothing, so nobody hears of an epoch that was over before the notices existed.
func TestTheNextEpochSavedLate(t *testing.T) {
	s := newSite(t)
	olivia := s.student("Olivia", "Nyffeler")
	s.offering("Holzwerkstatt III", 4, 1, 2, olivia)
	kid, year := s.accountOf(olivia), s.id(`SELECT academic_year_id::text FROM epochs LIMIT 1`)
	s.exec(`DELETE FROM epochs WHERE number > 2`)
	s.saveEpoch(2, 0)
	s.at(2027, 1, 6, 9)
	s.run()
	if s.told(evaluation.KindCompletionsDone, kid) != 0 {
		t.Fatal("told while no epoch follows")
	}
	s.newEpoch(year, day(2027, 1, 4), day(2027, 2, 19), day(2026, 12, 1))
	s.run()
	if s.told(evaluation.KindCompletionsDone, kid) != 1 {
		t.Errorf("after the late epoch: %d notices", s.told(evaluation.KindCompletionsDone, kid))
	}
	s.exec(`DELETE FROM epoch_reminders`)
	s.exec(`DELETE FROM background_jobs`)
	s.saveEpoch(3, 0)
	if got := s.kindsOf(s.epoch(2)); slices.Contains(got, catalog.JobCompletionNotice) {
		t.Errorf("a save that moves nothing queues %v", got)
	}
}

// Two reminders whose days fall together are one: the next epoch begins on 1 January, so the third is due on the day of the first.
func TestTwoRemindersOnOneDay(t *testing.T) {
	s := newSite(t)
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, s.student("Olivia", "Nyffeler"))
	s.saveEpoch(2, 0)
	s.saveEpoch(3, -3)
	s.at(2026, 12, 25, 6)
	s.run()
	if n := s.told(evaluation.KindCompletionsOpen, s.teacherOf(wood)); n != 1 {
		t.Errorf("%d reminders on one day", n)
	}
}

// UJ-15.E32: on the first day of the next epoch whoever was not told gets the notice with the state then, the open count included; who was
// told before gets nothing, a restart sends nothing twice and a later entry tells nobody.
func TestTheFirstDayOfTheNextEpoch(t *testing.T) {
	s := newSite(t)
	olivia, tim, finn := s.student("Olivia", "Nyffeler"), s.student("Tim", "Aebi"), s.student("Finn", "Gerber")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia, tim, finn)
	history := s.offering("Geschichte: Entdeckungen", 1, 1, 1, finn)
	s.selfModule(s.student("Elin", "Bucher"))
	s.saveEpoch(2, 0)
	s.at(2026, 12, 16, 9)
	s.record(s.teacherOf(wood), wood, done, olivia, tim)
	s.record(s.teacherOf(history), history, done, finn)
	if _, err := s.notifyParents(s.as(s.coachOf(olivia)), olivia); err != nil {
		t.Fatal(err)
	}
	before := s.all(evaluation.KindCompletionsDone)
	s.at(2027, 1, 3, 23)
	s.run()
	if s.all(evaluation.KindCompletionsDone) != before {
		t.Fatal("told before the first day")
	}
	s.at(2027, 1, 4, 6)
	s.run()
	open := func(user, student string) int {
		return s.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid AND payload = $4`,
			evaluation.KindCompletionsDone, user, student, doneWith("1"))
	}
	for _, u := range append([]string{s.accountOf(finn), s.coachOf(finn)}, s.parents(finn)...) {
		if s.told(evaluation.KindCompletionsDone, u, finn) != 1 || open(u, finn) != 1 {
			t.Errorf("Finn's circle: %d notices, %d with one open", s.told(evaluation.KindCompletionsDone, u, finn), open(u, finn))
		}
	}
	// Tim was told by the last entry, his parents now, without an open count; Olivia's parents were told by the coach.
	for _, g := range s.parents(tim) {
		if s.told(evaluation.KindCompletionsDone, g, tim) != 1 || open(g, tim) != 0 {
			t.Error("Tim's parents")
		}
	}
	if s.told(evaluation.KindCompletionsDone, s.accountOf(tim), tim) != 1 || s.told(evaluation.KindCompletionsDone, s.accountOf(olivia), olivia) != 1 {
		t.Error("a student is told twice")
	}
	for _, g := range s.parents(olivia) {
		if s.told(evaluation.KindCompletionsDone, g, olivia) != 1 {
			t.Error("Olivia's parents are told twice")
		}
	}
	// A student with only a self module has a plan now, which says who was told.
	if n := s.n(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid AND parents_notified_at IS NOT NULL AND parents_notified_by IS NULL`,
		s.student("Elin", "Bucher")); n != 1 {
		t.Error("the student with a self module alone")
	}
	after := s.all(evaluation.KindCompletionsDone)
	s.runner = s.newRunner()
	if err := s.svc.Jobs()[catalog.JobCompletionNotice](context.Background(), jobs.Job{Payload: s.payload(catalog.JobCompletionNotice)}); err != nil {
		t.Fatal(err)
	}
	s.at(2027, 1, 6, 9)
	s.record(s.teacherOf(wood), wood, done, finn)
	s.run()
	if s.all(evaluation.KindCompletionsDone) != after {
		t.Error("told again after the first day")
	}
	if _, err := s.notifyParents(s.as(s.coachOf(finn)), finn); says(err) != "already_sent" {
		t.Errorf("after the first day: %v", err)
	}
}

// payload is the payload of the queued job of a kind for Epoch 2.
func (s *site) payload(kind string) []byte {
	s.t.Helper()
	var b []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM background_jobs WHERE kind = $1 AND idempotency_key LIKE $2`,
		kind, kind+":"+s.epoch(2)+":%").Scan(&b); err != nil {
		s.t.Fatal(err)
	}
	return b
}

// kindsOf are the kinds of the jobs queued for an epoch.
func (s *site) kindsOf(epoch string) []string {
	s.t.Helper()
	var out []string
	if err := s.pool.QueryRow(context.Background(), `SELECT coalesce(array_agg(kind ORDER BY kind), '{}') FROM background_jobs
		WHERE kind LIKE 'epochs.completion\_%' AND idempotency_key LIKE kind || ':' || $1 || ':%'`, epoch).Scan(&out); err != nil {
		s.t.Fatal(err)
	}
	return out
}

// Epochs that existed before the jobs get them from the backfill, once and never for a day that has passed; the last epoch of a school year
// waits for the first of the next one.
func TestCompletionsBackfill(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	s.at(2026, 12, 26, 9) // after the first reminder of Epoch 2
	for range 2 {
		if err := catalog.EnqueueCompletionsBackfill(ctx, s.pool, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	s.run()
	if got := s.kindsOf(s.epoch(1)); len(got) != 0 {
		t.Errorf("Epoch 1 is over, its days have passed: %v", got)
	}
	if got := s.kindsOf(s.epoch(2)); !slices.Equal(got, []string{catalog.JobCompletionNotice, catalog.JobCompletionReminder2, catalog.JobCompletionReminder3}) {
		t.Errorf("Epoch 2: %v", got)
	}
	last := s.epoch(s.n(`SELECT max(number)::integer FROM epochs`))
	if got := s.kindsOf(last); !slices.Equal(got, []string{catalog.JobCompletionReminder1, catalog.JobCompletionReminder2}) {
		t.Errorf("the last epoch before the next school year is saved: %v", got)
	}
	// The first epoch of the next school year is the one after it.
	year := s.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17') RETURNING academic_year_id::text`)
	s.exec(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-09)', '[2027-07-20 00:00+02,2027-07-30 18:00+02)', '[2027-10-04,2027-10-09)', 1)`, year)
	if err := catalog.ScheduleCompletionJobs(ctx, s.pool, s.clock.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if got := s.kindsOf(last); len(got) != 4 {
		t.Errorf("the last epoch after it: %v", got)
	}
}

// A job that cannot be read, one for an epoch that is gone and one before its day do nothing; a database that fails gives the job back.
func TestJobsThatDoNothingOrFail(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	olivia := s.student("Olivia", "Nyffeler")
	s.offering("Holzwerkstatt III", 4, 1, 2, olivia)
	s.selfModule(olivia)
	s.saveEpoch(2, 0)
	handlers := s.svc.Jobs()
	first, notice := s.payload(catalog.JobCompletionReminder1), s.payload(catalog.JobCompletionNotice)
	ran := func() int { return s.n(`SELECT count(*) FROM epoch_reminders WHERE kind LIKE 'COMPLETION%'`) }
	if err := handlers[catalog.JobCompletionReminder1](ctx, jobs.Job{Payload: []byte{0xff}}); err != nil {
		t.Errorf("an unreadable payload: %v", err)
	}
	if err := handlers[catalog.JobCompletionReminder1](ctx, jobs.Job{Payload: first}); err != nil || ran() != 0 {
		t.Errorf("before its day: %v", err)
	}
	s.at(2027, 1, 4, 6)
	for _, c := range []struct {
		kind      string
		payload   []byte
		table, op string
	}{{catalog.JobCompletionReminder1, first, "epoch_reminders", "INSERT"}, {catalog.JobCompletionReminder1, first, "notifications", "INSERT"},
		{catalog.JobCompletionNotice, notice, "notifications", "INSERT"}, {catalog.JobCompletionNotice, notice, "domain_events", "INSERT"},
		{catalog.JobCompletionNotice, notice, "epoch_plans", "UPDATE"}} {
		unplant := s.plant(c.table, c.op)
		err := handlers[c.kind](ctx, jobs.Job{Payload: c.payload})
		unplant()
		if err == nil || ran() != 0 {
			t.Errorf("%s with %s failing: %v", c.kind, c.table, err)
		}
	}
	s.exec(`DELETE FROM background_jobs`)
	unplant := s.plant("background_jobs", "INSERT")
	if err := handlers[catalog.JobCompletionsBackfill](ctx, jobs.Job{}); err == nil {
		t.Error("a backfill that cannot queue")
	}
	unplant()
	s.exec(`DELETE FROM module_offerings WHERE epoch_id = $1::uuid`, s.epoch(2))
	s.exec(`DELETE FROM epochs WHERE epoch_id = $1::uuid`, s.epoch(2))
	if err := handlers[catalog.JobCompletionReminder1](ctx, jobs.Job{Payload: first}); err != nil {
		t.Errorf("an epoch that is gone: %v", err)
	}
}

// The roll-out: a plan that had completions counts as told for the student and the coach (migration 0155). After the start nothing goes
// out for a day that has passed or for a set that is complete, and on the first day of the next epoch only the guardians of the
// running epoch's plan are told.
func TestTheRollOutTellsOnlyTheGuardians(t *testing.T) {
	s := newSite(t)
	olivia, tim := s.student("Olivia", "Nyffeler"), s.student("Tim", "Aebi")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia, tim)
	history := s.offering("Geschichte: Entdeckungen", 1, 1, 1, olivia)
	s.at(2026, 12, 16, 9)
	s.record(s.teacherOf(wood), wood, done, olivia, tim)
	// As the previous binary leaves it: no notice of the epoch, and what the migration makes of it.
	s.exec(`DELETE FROM notifications`)
	s.exec(`UPDATE epoch_plans SET completions_notified_at = $1`, s.clock.Now())
	s.at(2026, 12, 26, 9)
	if err := catalog.EnqueueCompletionsBackfill(context.Background(), s.pool, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.run()
	if s.all(evaluation.KindCompletionsDone)+s.all(evaluation.KindCompletionsOpen) != 0 {
		t.Fatal("the start sends something")
	}
	s.record(s.teacherOf(history), history, done, olivia)
	if s.all(evaluation.KindCompletionsDone) != 0 {
		t.Fatal("told of a set that had completions at the roll-out")
	}
	s.at(2027, 1, 4, 6)
	s.run()
	if s.told(evaluation.KindCompletionsDone, s.accountOf(olivia))+s.told(evaluation.KindCompletionsDone, s.coachOf(olivia)) != 0 {
		t.Error("the student or the coach is told")
	}
	for _, g := range s.parents(olivia) {
		if s.told(evaluation.KindCompletionsDone, g, olivia) != 1 {
			t.Error("a guardian is not told")
		}
	}
}

// What came with a copy and was never confirmed is unknown to the family (REQ-CUST-ACAD-104): no notice of its completion reaches her, on the last entry, by
// the coach or on the first day of the next epoch; the coach hears. Of a plan with an enrolment she knows she hears of that one alone.
func TestTheFamilyHearsNothingOfWhatItDoesNotSee(t *testing.T) {
	s := newSite(t)
	olivia, finn := s.student("Olivia", "Nyffeler"), s.student("Finn", "Gerber")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia, finn)
	history := s.offering("Geschichte: Entdeckungen", 1, 1, 1, finn)
	s.exec(`UPDATE enrolments SET quiet = true WHERE offering_id = $1::uuid`, wood)
	s.saveEpoch(2, 0)
	s.at(2026, 12, 16, 9)
	s.record(s.teacherOf(wood), wood, done, olivia)
	s.record(s.teacherOf(history), history, done, finn)
	coach := s.coachOf(olivia)
	if s.told(evaluation.KindCompletionsDone, coach, olivia) != 1 || s.told(evaluation.KindCompletionsDone, s.accountOf(olivia)) != 0 {
		t.Errorf("the last entry: coach %d, student %d", s.told(evaluation.KindCompletionsDone, coach, olivia), s.told(evaluation.KindCompletionsDone, s.accountOf(olivia)))
	}
	if _, err := s.notifyParents(s.as(coach), olivia); code(err) != codes.FailedPrecondition || says(err) != "plan_not_confirmed" {
		t.Errorf("the coach tells the parents: %v", err)
	}
	if n := s.n(`SELECT count(*) FROM domain_events WHERE type LIKE '%CompletionsChanged' AND 'user:' || $1 = ANY(scopes)`, s.accountOf(olivia)); n != 0 {
		t.Errorf("%d live events for the student", n)
	}
	s.at(2027, 1, 4, 6)
	s.run()
	for _, u := range append([]string{s.accountOf(olivia)}, s.parents(olivia)...) {
		if s.told(evaluation.KindCompletionsDone, u, olivia) != 0 {
			t.Error("somebody of Olivia's family is told on the first day")
		}
	}
	open := func(user string) int {
		return s.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid AND payload = $4`,
			evaluation.KindCompletionsDone, user, finn, doneWith("1"))
	}
	for _, u := range append([]string{s.accountOf(finn)}, s.parents(finn)...) {
		if s.told(evaluation.KindCompletionsDone, u, finn) != 1 || open(u) != 0 {
			t.Errorf("Finn's family: %d notices, %d with one open", s.told(evaluation.KindCompletionsDone, u, finn), open(u))
		}
	}
	if open(s.coachOf(finn)) != 1 {
		t.Error("Finn's coach does not hear of the open module")
	}
}
