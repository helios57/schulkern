package evaluation_test

import (
	"context"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UJ-15.S46: no entry tells anybody; the one that leaves no module of the epoch open tells the student and her coach once, not the
// person who made it and not the guardians; a change after it is live only. A trial and study time, which has no sheet, are no modules
// of the set; an approved self module is one.
func TestOneNoticeWhenTheEpochIsRecorded(t *testing.T) {
	s := newSite(t)
	olivia, tim := s.student("Olivia", "Nyffeler"), s.student("Tim", "Aebi")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia, tim)
	history := s.offering("Geschichte: Entdeckungen", 1, 1, 1, olivia)
	s.offering("Töpfern", 2, 1, 1, olivia)
	tried := s.offering("Zeichnen", 3, 1, 1, olivia)
	s.exec(`UPDATE modules SET kind = 'STUDY_TIME', workload_ws = NULL WHERE title = 'Töpfern'`)
	s.exec(`UPDATE enrolments SET trial = true WHERE offering_id = $1::uuid`, tried)
	self := s.selfModule(olivia)
	coach, kid, parents := s.coachOf(olivia), s.accountOf(olivia), s.parents(olivia)
	if kid == "" || len(parents) == 0 || coach == s.teacherOf(wood) || coach == s.teacherOf(history) {
		t.Fatal("the fixtures: a login, guardians, a coach who teaches neither offering")
	}
	s.at(2026, 12, 15, 9)
	s.record(s.teacherOf(wood), wood, done, olivia, tim)
	if _, err := s.sheets.RecordSelfModuleCompletion(s.as(coach), &epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: self, Status: done}); err != nil {
		t.Fatal(err)
	}
	if s.told(evaluation.KindCompletionsDone, kid)+s.told(evaluation.KindCompletionsDone, coach, olivia) != 0 {
		t.Fatal("told before the last entry")
	}
	// *Bitte abmelden* keeps the set open for the notice.
	s.record(s.teacherOf(history), history, remove, olivia)
	if s.told(evaluation.KindCompletionsDone, kid) != 0 {
		t.Fatal("told while a removal waits for the coach")
	}
	s.record(s.teacherOf(history), history, notDone, olivia)
	if s.told(evaluation.KindCompletionsDone, kid, olivia) != 1 || s.told(evaluation.KindCompletionsDone, coach, olivia) != 1 {
		t.Fatalf("the last entry: student %d, coach %d", s.told(evaluation.KindCompletionsDone, kid), s.told(evaluation.KindCompletionsDone, coach, olivia))
	}
	for _, g := range parents {
		if s.told(evaluation.KindCompletionsDone, g) != 0 {
			t.Error("a guardian is told by an entry")
		}
	}
	if n := s.n(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid AND completions_notified_at IS NOT NULL AND parents_notified_at IS NULL`, olivia); n != 1 {
		t.Error("the plan does not say who was told")
	}
	before := s.all(evaluation.KindCompletionsDone)
	s.record(s.teacherOf(history), history, upgrade, olivia)
	if s.all(evaluation.KindCompletionsDone) != before {
		t.Error("a change after the notice told somebody")
	}
}

// UJ-02.S7: the coach who makes the last entry herself is not told, the student is. Tim's only module is his coach's offering.
func TestTheOneWhoCompletesTheEpochIsNotTold(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	coach := s.coachOf(tim)
	if coach != s.teacherOf(wood) {
		t.Fatal("the fixtures: Tim's coach teaches the offering")
	}
	s.at(2026, 12, 16, 9)
	s.record(coach, wood, done, tim)
	if s.told(evaluation.KindCompletionsDone, coach) != 0 || s.told(evaluation.KindCompletionsDone, s.accountOf(tim)) != 1 {
		t.Errorf("coach %d, student %d", s.told(evaluation.KindCompletionsDone, coach), s.told(evaluation.KindCompletionsDone, s.accountOf(tim)))
	}
}

// The coach's removal after *Bitte abmelden* that takes the last open module out of the epoch sends the one notice like a last entry.
func TestARemovalCompletesTheEpoch(t *testing.T) {
	s := newSite(t)
	olivia := s.student("Olivia", "Nyffeler")
	wood, history := s.offering("Holzwerkstatt III", 4, 1, 2, olivia), s.offering("Geschichte: Entdeckungen", 1, 1, 1, olivia)
	s.at(2026, 12, 15, 9)
	s.record(s.teacherOf(wood), wood, done, olivia)
	s.record(s.teacherOf(history), history, remove, olivia)
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED', submitted_at = $1, confirmed_at = $1`, s.clock.Now())
	enrolment := s.id(`SELECT enrolment_id::text FROM enrolments WHERE offering_id = $1::uuid`, history)
	coach := s.coachOf(olivia)
	if _, err := s.plans.Withdraw(s.as(coach), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: olivia, EnrolmentId: enrolment}); err != nil {
		t.Fatal(err)
	}
	if s.told(evaluation.KindCompletionsDone, s.accountOf(olivia)) != 1 || s.told(evaluation.KindCompletionsDone, coach) != 0 {
		t.Errorf("after the removal: student %d, coach %d", s.told(evaluation.KindCompletionsDone, s.accountOf(olivia)), s.told(evaluation.KindCompletionsDone, coach))
	}
}

// Two teachers who make the last two entries of a student at the same moment send one notice between them, never none and never two.
func TestTwoLastEntriesAtOnce(t *testing.T) {
	s := newSite(t)
	olivia := s.student("Olivia", "Nyffeler")
	wood, history := s.offering("Holzwerkstatt III", 4, 1, 2, olivia), s.offering("Geschichte: Entdeckungen", 1, 1, 1, olivia)
	s.at(2026, 12, 15, 9)
	a, b := s.teacherOf(wood), s.teacherOf(history)
	for round := 1; round <= 8; round++ {
		s.exec(`DELETE FROM module_completions`)
		s.exec(`UPDATE epoch_plans SET completions_notified_at = NULL`)
		s.exec(`DELETE FROM notifications WHERE kind = $1`, evaluation.KindCompletionsDone)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i, e := range []struct{ who, offering string }{{a, wood}, {b, history}} {
			ctx := s.as(e.who)
			wg.Go(func() {
				_, errs[i] = s.sheets.RecordCompletions(ctx, &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: e.offering,
					Entries: []*epochsv1.CompletionEntry{{StudentId: olivia, Status: done}}})
			})
		}
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("round %d: %v", round, errs)
		}
		if n := s.told(evaluation.KindCompletionsDone, s.accountOf(olivia)); n != 1 {
			t.Fatalf("round %d: %d notices", round, n)
		}
	}
}

func (s *site) progress(ctx context.Context, student string) (*epochsv1.CompletionProgress, error) {
	r, err := s.svc.GetCompletionProgress(ctx, &epochsv1.GetCompletionProgressRequest{StudentId: student, EpochId: s.epoch(2)})
	return r.GetProgress(), err
}

func (s *site) notifyParents(ctx context.Context, student string) (*epochsv1.CompletionProgress, error) {
	r, err := s.svc.NotifyParents(ctx, &epochsv1.NotifyParentsRequest{IdempotencyKey: key(), StudentId: student, EpochId: s.epoch(2)})
	return r.GetProgress(), err
}

// UJ-16.S55, E45: *Eltern benachrichtigen* works once nothing is open and once per epoch, for the coach, her deputy and the school admin.
func TestNotifyParents(t *testing.T) {
	s := newSite(t)
	olivia, tim := s.student("Olivia", "Nyffeler"), s.student("Tim", "Aebi")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia, tim)
	coach := s.as(s.coachOf(olivia))
	early, err := s.progress(coach, olivia)
	if err != nil || early.Modules != 1 || early.Open != 1 || early.Due {
		t.Fatalf("before the closing week: %v %v", early, err)
	}
	s.at(2026, 12, 14, 9)
	if got, err := s.progress(coach, olivia); err != nil || !got.Due || got.NextEpochNumber != 3 || got.NextEpochFirstDay.GetDay() != 4 || got.EpochNumber != 2 {
		t.Fatalf("in the closing week: %v %v", got, err)
	}
	if _, err := s.notifyParents(coach, olivia); code(err) != codes.FailedPrecondition || says(err) != "completions_open" {
		t.Fatalf("an open module: %v", err)
	}
	s.at(2026, 12, 18, 9)
	s.record(s.teacherOf(wood), wood, done, olivia, tim)
	outsider := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), s.coachOf(olivia), s.coachOf(tim)))
	for name, ctx := range map[string]context.Context{"another teacher": outsider, "the student": s.as(s.accountOf(olivia)),
		"a guardian": s.as(s.parents(olivia)[0]), "the secretary": s.staff(authz.RoleSecretary)} {
		if _, err := s.notifyParents(ctx, olivia); code(err) != codes.PermissionDenied {
			t.Errorf("%s tells the parents: %v", name, err)
		}
		if _, err := s.progress(ctx, olivia); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads the progress: %v", name, err)
		}
	}
	got, err := s.progress(coach, olivia)
	if err != nil || got.Open != 0 || !got.CompletedNotified || got.ParentsNotifiedOn != nil || len(got.GuardianNames) != len(s.parents(olivia)) {
		t.Fatalf("recorded: %v %v", got, err)
	}
	k := key()
	for range 2 { // the repeat with the same key answers the same and tells nobody twice
		r, err := s.svc.NotifyParents(coach, &epochsv1.NotifyParentsRequest{IdempotencyKey: k, StudentId: olivia, EpochId: s.epoch(2)})
		if err != nil || r.Progress.ParentsNotifiedOn.GetDay() != 18 || r.Progress.ParentsNotifiedBy == "" {
			t.Fatalf("notify: %v %v", r, err)
		}
	}
	for _, g := range s.parents(olivia) {
		if s.told(evaluation.KindCompletionsDone, g) != 1 {
			t.Errorf("a guardian has %d notices", s.told(evaluation.KindCompletionsDone, g))
		}
	}
	if s.told(evaluation.KindCompletionsDone, s.accountOf(olivia)) != 1 {
		t.Error("the student is told again")
	}
	if _, err := s.notifyParents(coach, olivia); code(err) != codes.FailedPrecondition || says(err) != "already_sent" {
		t.Errorf("a second time: %v", err)
	}
	if n := s.n(`SELECT count(*) FROM domain_events WHERE type = $1`, evaluation.ProgressEventType); n == 0 {
		t.Error("no live event")
	}
	// The school admin, and the coach's deputy during her period only.
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2026-12-19,2026-12-20]', $3)`,
		s.coachOf(tim), s.coachOf(olivia), s.clock.Now())
	if _, err := s.notifyParents(coach, tim); code(err) != codes.PermissionDenied {
		t.Errorf("the deputy before her period: %v", err)
	}
	s.at(2026, 12, 19, 9)
	if _, err := s.notifyParents(coach, tim); err != nil {
		t.Errorf("the deputy: %v", err)
	}
	if _, err := s.progress(s.staff(authz.RoleSchoolAdmin), tim); err != nil {
		t.Errorf("the school admin: %v", err)
	}
}

// The inputs of the two calls of the coach, and a student with only a self module, whose plan is made to hold who was told.
func TestNotifyParentsInput(t *testing.T) {
	s := newSite(t)
	olivia := s.student("Olivia", "Nyffeler")
	admin := s.staff(authz.RoleSchoolAdmin)
	for _, c := range []struct {
		student, epoch string
		code           codes.Code
		says           string
	}{{"x", s.epoch(2), codes.InvalidArgument, "student_id"}, {olivia, "x", codes.InvalidArgument, "epoch_id"},
		{olivia, key(), codes.NotFound, "epoch"}, {key(), s.epoch(2), codes.PermissionDenied, "coachee"}} {
		if _, err := s.svc.GetCompletionProgress(admin, &epochsv1.GetCompletionProgressRequest{StudentId: c.student, EpochId: c.epoch}); code(err) != c.code || says(err) != c.says {
			t.Errorf("progress %+v: %v", c, err)
		}
		if _, err := s.svc.NotifyParents(admin, &epochsv1.NotifyParentsRequest{IdempotencyKey: key(), StudentId: c.student, EpochId: c.epoch}); code(err) != c.code || says(err) != c.says {
			t.Errorf("notify %+v: %v", c, err)
		}
	}
	if _, err := s.svc.NotifyParents(admin, &epochsv1.NotifyParentsRequest{IdempotencyKey: "x", StudentId: olivia, EpochId: s.epoch(2)}); says(err) != "idempotency_key" {
		t.Errorf("a bad key: %v", err)
	}
	if _, err := s.svc.NotifyParents(context.Background(), &epochsv1.NotifyParentsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.GetCompletionProgress(context.Background(), &epochsv1.GetCompletionProgressRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	// Without a module there is nothing to tell.
	if _, err := s.notifyParents(admin, olivia); says(err) != "completions_open" {
		t.Errorf("no module: %v", err)
	}
	self := s.selfModule(olivia)
	s.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid`, olivia)
	s.exec(`INSERT INTO self_module_completions (self_module_id, status, comment, recorded_by, recorded_at)
		SELECT $1::uuid, 'COMPLETED', '', user_id, $2 FROM users LIMIT 1`, self, s.clock.Now())
	if got, err := s.notifyParents(admin, olivia); err != nil || got.ParentsNotifiedOn == nil {
		t.Errorf("only a self module: %v %v", got, err)
	}
}

// The texts by reader: the student and the coach read the epoch, a guardian the first name; the number of the open ones in one and several.
func TestRenderers(t *testing.T) {
	evaluation.RegisterTopics()
	r := evaluation.Renderers()
	view := func(sight authz.StudentSight, p notify.Params) notify.View {
		return notify.View{RelatedID: "r1", Params: p, Student: &notify.Student{ID: "s1", FirstName: "Nora", LastName: "Keller", Sight: sight}}
	}
	own, parent, coach := authz.StudentSight{Own: true}, authz.StudentSight{Guardian: true}, authz.StudentSight{Enrolled: true}
	const reminder = "Erinnerung an offene Abschlüsse"
	for _, c := range []struct {
		kind              string
		v                 notify.View
		topic, what, link string
	}{
		{evaluation.KindCompletionsDone, view(own, notify.Params{Before: "2"}), "Epoche 2 · Abschlüsse", "Die Abschlüsse der Epoche 2 sind eingetragen.", "/plan/completions?epoch=r1"},
		{evaluation.KindCompletionsDone, view(own, notify.Params{Before: "2", After: "1"}), "Epoche 2 · Abschlüsse",
			"Die Abschlüsse der Epoche 2 sind eingetragen, 1 ist noch offen.", "/plan/completions?epoch=r1"},
		{evaluation.KindCompletionsDone, view(coach, notify.Params{Before: "2", After: "3"}), "Nora Keller · Epoche 2 · Abschlüsse",
			"Die Abschlüsse der Epoche 2 sind eingetragen, 3 sind noch offen.", "/coachees?epoch=r1&student=s1"},
		{evaluation.KindCompletionsDone, view(parent, notify.Params{Before: "2"}), "Nora · Epoche 2 · Abschlüsse",
			"Die Abschlüsse von Nora in Epoche 2 sind eingetragen.", "/plan/completions?student=s1&epoch=r1"},
		{evaluation.KindCompletionsDone, view(parent, notify.Params{Before: "2", After: "1"}), "Nora · Epoche 2 · Abschlüsse",
			"Die Abschlüsse von Nora in Epoche 2 sind eingetragen, 1 ist noch offen.", "/plan/completions?student=s1&epoch=r1"},
		{evaluation.KindCompletionsDone, notify.View{Params: notify.Params{Before: "2"}}, "Epoche 2 · Abschlüsse", "", "/coachees"},
		{evaluation.KindCompletionsOpen, notify.View{RelatedID: "o1", Params: notify.Params{Before: "2", After: "Holzwerkstatt II", Message: "2"}}, reminder,
			"2 Abschlüsse offen: Holzwerkstatt II (Epoche 2)", "/modules/offering/o1?tab=completion"},
		{evaluation.KindCompletionsOpen, notify.View{RelatedID: "o1", Params: notify.Params{Before: "2", After: "Holzwerkstatt II", Message: "1"}}, reminder,
			"1 Abschluss offen: Holzwerkstatt II (Epoche 2)", "/modules/offering/o1?tab=completion"},
		{evaluation.KindSelfCompletionOpen, view(coach, notify.Params{Before: "2", After: "Solar"}), reminder,
			"1 Abschluss offen: Selbstmodul «Solar» von Nora Keller (Epoche 2)", "/coachees/self-modules/r1"},
		{evaluation.KindSelfCompletionOpen, notify.View{}, reminder, "", "/coachees"},
		{evaluation.KindFeedbackOpen, notify.View{RelatedID: "o1", Params: notify.Params{Before: "2", After: "Theater", Message: "2"}}, "Erinnerung an offene Rückmeldungen",
			"2 Rückmeldungen offen: Theater (Epoche 2)", "/modules/offering/o1?tab=feedback"},
		{evaluation.KindYearSummaryChanged, view(coach, notify.Params{Before: "Theater", Subject: "Daniel Ryser"}), "Jahreszusammenfassung",
			"Daniel Ryser hat deine Jahreszusammenfassung für Nora Keller (Theater) geändert.", "/modules/offering/r1?tab=feedback"},
		{evaluation.KindYearSummaryChanged, notify.View{Params: notify.Params{Before: "Theater"}, Student: &notify.Student{ID: "s1", FirstName: "Nora", LastName: "Keller"}}, "Jahreszusammenfassung",
			" hat deine Jahreszusammenfassung für Nora Keller (Theater) geändert.", "/coachees?student=s1"},
		{evaluation.KindYearSummaryChanged, notify.View{}, "Jahreszusammenfassung", "", "/coachees"},
	} {
		if got := r[c.kind].Render(i18n.DeCH, c.v); got.Topic != c.topic || got.What != c.what || got.Link != c.link {
			t.Errorf("%s: %+v", c.kind, got)
		}
	}
}

// gone takes a table away until the returned function brings it back: every read of it fails.
func (s *site) gone(table string) func() {
	s.t.Helper()
	s.exec(`ALTER TABLE ` + table + ` RENAME TO gone_for_a_test`)
	return func() { s.exec(`ALTER TABLE gone_for_a_test RENAME TO ` + table) }
}

// A read or a write that fails is INTERNAL and tells nobody; the same call goes through afterwards.
func TestNotifyParentsWhenTheDatabaseFails(t *testing.T) {
	s := newSite(t)
	olivia := s.student("Olivia", "Nyffeler")
	wood := s.offering("Holzwerkstatt III", 4, 1, 2, olivia)
	s.at(2026, 12, 18, 9)
	s.record(s.teacherOf(wood), wood, done, olivia)
	coach, epoch := s.as(s.coachOf(olivia)), s.epoch(2)
	progress := func() error {
		_, err := s.svc.GetCompletionProgress(coach, &epochsv1.GetCompletionProgressRequest{StudentId: olivia, EpochId: epoch})
		return err
	}
	notifyThem := func() error {
		_, err := s.svc.NotifyParents(coach, &epochsv1.NotifyParentsRequest{IdempotencyKey: key(), StudentId: olivia, EpochId: epoch})
		return err
	}
	for _, table := range []string{"student_enrollments", "epochs", "module_completions", "epoch_plans", "student_guardians"} {
		back := s.gone(table)
		if err := progress(); code(err) != codes.Internal {
			t.Errorf("progress without %s: %v", table, err)
		}
		if err := notifyThem(); code(err) != codes.Internal {
			t.Errorf("notify without %s: %v", table, err)
		}
		back()
	}
	back := s.gone("completion_reminder_settings")
	if _, err := s.svc.GetCompletionReminders(coach, &epochsv1.GetCompletionRemindersRequest{}); code(err) != codes.Internal {
		t.Errorf("the reminders without their table: %v", err)
	}
	back()
	for _, table := range []string{"notifications", "domain_events", "processed_commands"} {
		unplant := s.plant(table, "INSERT")
		if err := notifyThem(); code(err) != codes.Internal {
			t.Errorf("notify with %s failing: %v", table, err)
		}
		unplant()
	}
	if err := notifyThem(); err != nil {
		t.Errorf("after the failures: %v", err)
	}
	for _, g := range s.parents(olivia) {
		if n := s.told(evaluation.KindCompletionsDone, g); n != 1 {
			t.Errorf("a guardian has %d notices", n)
		}
	}
}
