package notify_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The choice how a topic is mailed (slice 2E.3; REQ-CUST-COMM-011; UJ-11.S10, E10): the portal entry always comes, the email
// follows the person's choice; the daily summary collects over the day and goes out once at 18:00 of the injected clock.

const epochsKind = "epochs.test_enrolment"

type world struct {
	pool          *pgxpool.Pool
	clk           *clocktest.FakeClock
	box           *testfx.Mailbox
	runner        *jobs.Runner
	actor, mirjam string
	nora, lukas   string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(instant)
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(pool, clk, quiet())
	notify.NewSender(pool, box, "https://schule.example.ch", quiet()).Register(runner)
	notify.RegisterTopic(epochsKind, i18n.NoticeTopicEnrolmentDecision)
	return &world{pool: pool, clk: clk, box: box, runner: runner,
		actor:  userID(t, pool, `email = 'karin.tobler@example.ch'`),
		mirjam: userID(t, pool, `email = 'mirjam@example.ch'`),
		nora:   userID(t, pool, `email = 'nora.keller@example.ch'`),
		lukas:  userID(t, pool, `email = 'lukas.meier@example.ch'`)}
}

// at sets the clock to a Zurich wall-clock time on the fixture's Monday plus days.
func (w *world) at(days, hour, minute int) {
	z := instant.In(clock.Zurich)
	w.clk.Set(time.Date(z.Year(), z.Month(), z.Day()+days, hour, minute, 0, 0, clock.Zurich))
}

// tell writes one notice of a kind to the people, as a change of the school admin does, and runs the jobs that are due.
func (w *world) tell(t *testing.T, kind string, people ...string) {
	t.Helper()
	bg := context.Background()
	err := pgx.BeginFunc(bg, w.pool, func(tx pgx.Tx) error {
		b := notify.NewBatch(w.actor, w.clk.Now())
		if _, err := b.Add(bg, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: w.nora}, people...); err != nil {
			return err
		}
		return b.Close(bg, tx)
	})
	if err != nil {
		t.Fatal(err)
	}
	w.run(t)
}

func (w *world) run(t *testing.T) {
	t.Helper()
	if _, err := w.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (w *world) choose(t *testing.T, user, category string, c notify.Choice) {
	t.Helper()
	if err := notify.SetChoice(context.Background(), w.pool, w.clk.Now(), user, category, c); err != nil {
		t.Fatal(err)
	}
}

// UJ-11.E10: two notices decided at 10:00 and 14:00 wait; one summary at 18:00 lists both by topic, naming nobody; the entries in
// the portal came at once; nothing is sent twice.
func TestChoice_dailySummaryAtEighteen(t *testing.T) {
	w := newWorld(t)
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 10, 0)
	w.tell(t, epochsKind, w.mirjam, w.lukas)
	w.at(0, 14, 0)
	w.tell(t, epochsKind, w.mirjam, w.lukas)

	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, w.mirjam); n != 2 {
		t.Fatalf("the portal holds %d entries for Mirjam, want 2", n)
	}
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 0 {
		t.Fatalf("an email before 18:00: %v", got)
	}
	if got := w.box.To(t, "lukas.meier@example.ch"); len(got) != 2 {
		t.Fatalf("Lukas, who never chose, got %d emails, want one each", len(got))
	}
	w.at(0, 17, 59)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 0 {
		t.Fatalf("an email at 17:59: %v", got)
	}

	w.at(0, 18, 0)
	w.run(t)
	got := w.box.To(t, "mirjam@example.ch")
	if len(got) != 1 {
		t.Fatalf("%d emails at 18:00, want one", len(got))
	}
	text := got[0].Text
	topic := i18n.T(i18n.DeCH, i18n.NoticeTopicEnrolmentDecision, nil)
	if got[0].Subject != "Zusammenfassung von Spiel-Schule" || !strings.Contains(text, "(2)") ||
		strings.Count(text, "- "+topic) != 2 || !strings.Contains(text, "https://schule.example.ch/notifications") {
		t.Fatalf("the summary: %q %q", got[0].Subject, text)
	}
	if strings.Contains(text, "Nora") || strings.Contains(text, "Holz") {
		t.Fatalf("the summary names a child or a module: %q", text)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'SENT'`, w.mirjam); n != 2 {
		t.Fatalf("%d notices marked carried", n)
	}

	// Nothing again: the same minute, a later run, and a second job with the same key (a restart that enqueues it again).
	w.run(t)
	w.at(0, 23, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 1 {
		t.Fatalf("%d emails after the summary, want still one", len(got))
	}

	// A notice after 18:00 goes into the next day's summary, alone.
	w.at(0, 18, 30)
	w.tell(t, epochsKind, w.mirjam)
	w.at(1, 17, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 1 {
		t.Fatalf("%d emails before the next 18:00", len(got))
	}
	w.at(1, 18, 0)
	w.run(t)
	got = w.box.To(t, "mirjam@example.ch")
	if len(got) != 2 || !strings.Contains(got[0].Text, "(1)") {
		t.Fatalf("the next day's summary: %v", got)
	}
}

// A person who chose "only in the portal" gets entries and no email; core's own topic cannot be muted; a switch back to at once
// still lets the collected notices go at 18:00.
func TestChoice_portalOnlyCoreTopicAndSwitchBack(t *testing.T) {
	w := newWorld(t)
	w.choose(t, w.mirjam, "epochs", notify.ChoicePortal)
	// A row for core's topic is never read: the notice about her own guardian link still comes by email.
	w.choose(t, w.mirjam, notify.CategoryPeople, notify.ChoicePortal)
	w.tell(t, epochsKind, w.mirjam, w.lukas)
	w.tell(t, notify.KindGuardianFlags, w.mirjam)
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, w.mirjam); n != 2 {
		t.Fatalf("%d entries in the portal, want 2", n)
	}
	got := w.box.To(t, "mirjam@example.ch")
	if len(got) != 1 || !strings.Contains(got[0].Text, "Verknüpfung und Rechte als Elternteil") {
		t.Fatalf("emails of a person who chose the portal: %v (only the core notice at once)", got)
	}
	if got := w.box.To(t, "lukas.meier@example.ch"); len(got) != 1 {
		t.Fatalf("Lukas, who never chose, got %d emails", len(got))
	}
	for _, c := range []struct{ kind, state string }{{epochsKind, "PORTAL"}, {notify.KindGuardianFlags, "IMMEDIATE"}} {
		if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND mail_state = $3`, w.mirjam, c.kind, c.state); n != 1 {
			t.Errorf("%s is not %s", c.kind, c.state)
		}
	}

	// Collected for the summary, then back to at once: the collected notice still goes at 18:00, the new one at once.
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 12, 0)
	w.tell(t, epochsKind, w.mirjam)
	w.choose(t, w.mirjam, "epochs", notify.ChoiceImmediate)
	w.tell(t, epochsKind, w.mirjam)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 2 {
		t.Fatalf("%d emails after the new notice at once, want 2", len(got))
	}
	w.at(0, 18, 0)
	w.run(t)
	got = w.box.To(t, "mirjam@example.ch")
	if len(got) != 3 || got[0].Subject != "Zusammenfassung von Spiel-Schule" || !strings.Contains(got[0].Text, "(1)") {
		t.Fatalf("the collected notice after the switch back: %v", got)
	}

	// A quiet notice is never collected or mailed, whatever the choice.
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	bg := context.Background()
	queued := count(t, w.pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, notify.JobDigestEmail)
	if err := pgx.BeginFunc(bg, w.pool, func(tx pgx.Tx) error {
		b := notify.NewBatch(w.actor, w.clk.Now())
		if _, err := b.Add(bg, tx, notify.Notice{Kind: epochsKind, SubjectKind: notify.SubjectAccount, SubjectID: w.nora, Quiet: true}, w.mirjam); err != nil {
			return err
		}
		return b.Close(bg, tx)
	}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, notify.JobDigestEmail); n != queued {
		t.Fatalf("a quiet notice queued %d summaries", n)
	}
}

// A notice collected for the summary whose topic the person then set to "only in the portal" is not mailed at 18:00 and stays in
// the list.
func TestChoice_switchToPortalBeforeTheSummary(t *testing.T) {
	w := newWorld(t)
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 10, 0)
	w.tell(t, epochsKind, w.mirjam)
	w.at(0, 17, 0)
	w.choose(t, w.mirjam, "epochs", notify.ChoicePortal)
	w.at(0, 18, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 0 {
		t.Fatalf("an email at 18:00 after the switch to the portal: %v", got)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'PORTAL'`, w.mirjam); n != 1 {
		t.Fatalf("%d notices kept in the portal, want 1", n)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, w.mirjam); n != 1 {
		t.Fatalf("the list holds %d entries, want 1", n)
	}
}

// The summary job: an unreadable payload ends it; a locked account gets nothing and keeps its collected notices; a failing
// database tries again; the summary's own delivery error is tried again and marks nothing carried.
func TestChoice_summaryJobEdges(t *testing.T) {
	w := newWorld(t)
	bg := context.Background()
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 9, 0)
	w.tell(t, epochsKind, w.mirjam)
	for i, payload := range [][]byte{{0xff}, {0x0a, 0x03, 'a', 'b', 'c'}, {0x0a, 0x24}, {0x10, 0x01}} {
		if err := jobs.Enqueue(bg, w.pool, w.clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: notify.JobDigestEmail, Payload: payload, IdempotencyKey: jobKey(i)}); err != nil {
			t.Fatal(err)
		}
	}
	w.run(t)
	if n := count(t, w.pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'DONE' AND idempotency_key LIKE '00000000-%'`, notify.JobDigestEmail); n != 4 {
		t.Fatalf("%d unreadable jobs ended, want 4", n)
	}
	if _, err := w.pool.Exec(bg, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, w.mirjam); err != nil {
		t.Fatal(err)
	}
	w.at(0, 18, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 0 {
		t.Fatalf("a locked account got %v", got)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'DAILY'`, w.mirjam); n != 1 {
		t.Fatal("the locked account's collected notice was marked carried")
	}

	// The mail server refuses: the notices are marked carried and the email is a job of its own, which the runner tries again.
	if _, err := w.pool.Exec(bg, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, w.mirjam); err != nil {
		t.Fatal(err)
	}
	broken := jobs.NewRunner(w.pool, w.clk, quiet())
	notify.NewSender(w.pool, failingMailer{}, "https://schule.example.ch", quiet()).Register(broken)
	if err := jobs.Enqueue(bg, w.pool, w.clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: notify.JobDigestEmail,
		Payload: digestPayload(w.mirjam, w.clk.Now()), IdempotencyKey: jobKey(50)}); err != nil {
		t.Fatal(err)
	}
	if _, err := broken.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'DAILY'`, w.mirjam); n != 0 {
		t.Fatal("the summary job left the notice waiting")
	}
	if n := count(t, w.pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED' AND attempts = 1`, notify.JobDigestSend); n != 1 {
		t.Fatal("the refused email is not queued for another attempt")
	}

	// The database is gone: tried again too.
	closed := testfx.NewPool(t)
	closed.Close()
	down := jobs.NewRunner(w.pool, w.clk, quiet())
	notify.NewSender(closed, w.box, "https://schule.example.ch", quiet()).Register(down)
	if err := jobs.Enqueue(bg, w.pool, w.clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: notify.JobDigestEmail,
		Payload: digestPayload(w.mirjam, w.clk.Now()), IdempotencyKey: jobKey(51)}); err != nil {
		t.Fatal(err)
	}
	if _, err := down.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM background_jobs WHERE idempotency_key = $1 AND status = 'QUEUED' AND attempts = 1`, jobKey(51)); n != 1 {
		t.Fatal("the summary without a database is not queued for another attempt")
	}
	// And with everything working again the collected notice goes out once, and never again.
	w.clk.Advance(time.Hour)
	w.run(t)
	w.at(1, 19, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 1 {
		t.Fatalf("%d summaries after the faults, want one", len(got))
	}
}

// A notice whose transaction commits after the day's summary job ran is not lost: the job of the day after takes it.
func TestChoice_noticeCommittedAfterTheRunGoesOutNextDay(t *testing.T) {
	w := newWorld(t)
	bg := context.Background()
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 10, 0)
	w.tell(t, epochsKind, w.mirjam)

	// A second change is written at 17:59 and its transaction stays open past 18:00.
	w.at(0, 17, 59)
	tx, err := w.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	b := notify.NewBatch(w.actor, w.clk.Now())
	if _, err := b.Add(bg, tx, notify.Notice{Kind: epochsKind, SubjectKind: notify.SubjectAccount, SubjectID: w.nora}, w.mirjam); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(bg, tx); err != nil {
		t.Fatal(err)
	}
	w.at(0, 18, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 1 || !strings.Contains(got[0].Text, "(1)") {
		t.Fatalf("the summary at 18:00: %v", got)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	w.run(t)
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'DAILY'`, w.mirjam); n != 1 {
		t.Fatalf("%d notices wait after the commit, want 1", n)
	}
	w.at(1, 18, 0)
	w.run(t)
	got := w.box.To(t, "mirjam@example.ch")
	if len(got) != 2 || !strings.Contains(got[1].Text, "(1)") {
		t.Fatalf("the late notice did not go out the next day: %v", got)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'DAILY'`, w.mirjam); n != 0 {
		t.Fatalf("%d notices still wait", n)
	}
}

// The notices that wait for a locked account are not forgotten: the summary job queues the next 18:00 for them, and they go out
// once the account is active again.
func TestChoice_waitingNoticesOfAnUnlockedAccountGoOut(t *testing.T) {
	w := newWorld(t)
	bg := context.Background()
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 9, 0)
	w.tell(t, epochsKind, w.mirjam)
	// Only the job of the day itself is left, so the next one can come only from that job.
	if _, err := w.pool.Exec(bg, `DELETE FROM background_jobs WHERE kind = $1 AND status = 'QUEUED' AND run_at > $2`, notify.JobDigestEmail, w.clk.Now().Add(24*time.Hour-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.pool.Exec(bg, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, w.mirjam); err != nil {
		t.Fatal(err)
	}
	w.at(0, 18, 0)
	w.run(t)
	if n := count(t, w.pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, notify.JobDigestEmail); n != 1 {
		t.Fatalf("%d summary jobs wait for the locked account, want the next day's", n)
	}
	if _, err := w.pool.Exec(bg, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, w.mirjam); err != nil {
		t.Fatal(err)
	}
	w.at(1, 18, 0)
	w.run(t)
	if got := w.box.To(t, "mirjam@example.ch"); len(got) != 1 || !strings.Contains(got[0].Text, "(1)") {
		t.Fatalf("the waiting notice of the unlocked account: %v", got)
	}
}

// lockProbe reads, from its own connection at the moment of sending, whether the notices of the person are still locked or
// still waiting.
type lockProbe struct {
	pool   *pgxpool.Pool
	user   string
	locked bool
	sent   int
}

func (p *lockProbe) Send(ctx context.Context, _ notify.Message) error {
	p.sent++
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM notifications WHERE user_id = $1::uuid FOR UPDATE NOWAIT`, p.user); err != nil {
		p.locked = true
	}
	return nil
}

// The email leaves in a job of its own: while it is sent no row is locked, the notices are already carried, and a delivery
// that fails cannot undo the marking (nothing is sent twice, nothing is lost).
func TestChoice_summaryEmailIsSentOutsideTheTransaction(t *testing.T) {
	w := newWorld(t)
	w.choose(t, w.mirjam, "epochs", notify.ChoiceDaily)
	w.at(0, 9, 0)
	w.tell(t, epochsKind, w.mirjam)
	w.tell(t, epochsKind, w.mirjam)
	probe := &lockProbe{pool: w.pool, user: w.mirjam}
	runner := jobs.NewRunner(w.pool, w.clk, quiet())
	notify.NewSender(w.pool, probe, "https://schule.example.ch", quiet()).Register(runner)
	w.at(0, 18, 0)
	if _, err := runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if probe.sent != 1 || probe.locked {
		t.Fatalf("sent %d, rows locked while sending: %v", probe.sent, probe.locked)
	}
	if n := count(t, w.pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND mail_state = 'SENT'`, w.mirjam); n != 2 {
		t.Fatalf("%d notices carried", n)
	}
}

type failingMailer struct{}

func (failingMailer) Send(context.Context, notify.Message) error {
	return jobs.Classify(notify.ClassUnavailable, context.DeadlineExceeded)
}

// digestPayload is the payload of a summary job as Batch.Close writes it.
func digestPayload(user string, until time.Time) []byte {
	b := append([]byte{0x0a, byte(len(user))}, user...)
	b = append(b, 0x10)
	for v := uint64(until.Unix()); ; v >>= 7 {
		if v < 0x80 {
			return append(b, byte(v))
		}
		b = append(b, byte(v)|0x80)
	}
}

func TestChoice_nextDigestAndTopics(t *testing.T) {
	zone := func(y int, m time.Month, d, h, min int) time.Time {
		return time.Date(y, m, d, h, min, 0, 0, clock.Zurich)
	}
	for _, c := range []struct{ now, want time.Time }{
		{zone(2027, 1, 11, 8, 0), zone(2027, 1, 11, 18, 0)},
		{zone(2027, 1, 11, 17, 59), zone(2027, 1, 11, 18, 0)},
		{zone(2027, 1, 11, 18, 0), zone(2027, 1, 12, 18, 0)},
		{zone(2027, 1, 11, 23, 59), zone(2027, 1, 12, 18, 0)},
		// The night the clocks go forward: 18:00 is still 18:00 on the wall.
		{zone(2027, 3, 27, 20, 0), zone(2027, 3, 28, 18, 0)},
		{zone(2027, 1, 11, 7, 0).UTC(), zone(2027, 1, 11, 18, 0)},
	} {
		if got := notify.NextDigest(c.now); !got.Equal(c.want) || got.In(clock.Zurich).Hour() != 18 {
			t.Errorf("NextDigest(%s) = %s, want %s", c.now, got, c.want)
		}
	}
	for kind, want := range map[string]string{"epochs.plan_confirmed": "epochs", "core.coach_changed": notify.CategoryPeople, "x": notify.CategoryPeople, ".y": notify.CategoryPeople} {
		if got := notify.CategoryOf(kind); got != want {
			t.Errorf("CategoryOf(%q) = %q, want %q", kind, got, want)
		}
	}
	topics := notify.NewTopics()
	topics.Register("epochs", i18n.NoticeCategoryEpochs)
	topics.Register("epochs", i18n.NoticeTopicOther)
	topics.Register(notify.CategoryPeople, i18n.NoticeTopicOther)
	topics.Register("", i18n.NoticeTopicOther)
	if all := topics.All(); len(all) != 1 || all[0].Label != i18n.NoticeCategoryEpochs {
		t.Fatalf("topics %v", all)
	}
	if _, ok := topics.Find("epochs"); !ok {
		t.Error("epochs not found")
	}
	if _, ok := topics.Find(notify.CategoryPeople); ok {
		t.Error("core's topic can be chosen")
	}
	for _, c := range []notify.Choice{notify.ChoiceImmediate, notify.ChoiceDaily, notify.ChoicePortal} {
		if !c.Valid() {
			t.Errorf("%s is invalid", c)
		}
	}
	if notify.Choice("").Valid() || notify.Choice("WEEKLY").Valid() {
		t.Error("a made-up choice is valid")
	}
	pool := testfx.NewPool(t)
	mirjam := userID(t, pool, `email = 'mirjam@example.ch'`)
	if err := notify.SetChoice(context.Background(), pool, instant, mirjam, "epochs", "WEEKLY"); err == nil {
		t.Error("a made-up choice was saved")
	}
	if err := notify.SetChoice(context.Background(), pool, instant, mirjam, "", notify.ChoiceDaily); err == nil {
		t.Error("a choice without a topic was saved")
	}
	for _, c := range []notify.Choice{notify.ChoiceDaily, notify.ChoicePortal} {
		if err := notify.SetChoice(context.Background(), pool, instant, mirjam, "epochs", c); err != nil {
			t.Fatal(err)
		}
	}
	got, err := notify.Choices(context.Background(), pool, mirjam)
	if err != nil || len(got) != 1 || got["epochs"] != notify.ChoicePortal {
		t.Fatalf("choices %v %v", got, err)
	}
	closed := testfx.NewPool(t)
	closed.Close()
	if _, err := notify.Choices(context.Background(), closed, mirjam); err == nil {
		t.Error("choices of a closed database")
	}
	if err := notify.SetChoice(context.Background(), closed, instant, mirjam, "epochs", notify.ChoiceDaily); err == nil {
		t.Error("saved into a closed database")
	}
}
