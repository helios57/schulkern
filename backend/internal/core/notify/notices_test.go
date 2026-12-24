package notify_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The notices of slice 1A.8: rows per person in the change's transaction, one neutral email per
// person, never for the actor or an account not yet invited.

func userID(t *testing.T, pool *pgxpool.Pool, where string, args ...any) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE `+where+` LIMIT 1`, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func jobKey(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func TestParams_roundTrip(t *testing.T) {
	for _, p := range []notify.Params{{}, {Before: "a", After: "b", Message: "c → d"}, {Message: "nur"}} {
		got, err := notify.ParseParams(p.Marshal())
		if err != nil || got != p {
			t.Fatalf("%v: %v, %v", p, got, err)
		}
	}
	// A field a later version added is skipped; a broken one fails.
	if got, err := notify.ParseParams([]byte{0x0a, 0x01, 'a', 0x20, 0x01, 0x22, 0x00}); err != nil || got.Before != "a" {
		t.Fatalf("later field: %v, %v", got, err)
	}
	for _, bad := range [][]byte{{0xff}, {0x0a, 0x05, 'a'}, {0x20}} {
		if _, err := notify.ParseParams(bad); err == nil {
			t.Fatalf("%v parsed", bad)
		}
	}
}

// The actor among the recipients gets nothing, nor an account not yet invited; a person told twice
// in one change gets one email; a quiet notice none.
func TestBatch(t *testing.T) {
	pool := testfx.NewPool(t)
	bg := context.Background()
	karin := userID(t, pool, `email = 'karin.tobler@example.ch'`)
	lukas := userID(t, pool, `email = 'lukas.meier@example.ch'`)
	mirjam := userID(t, pool, `email = 'mirjam@example.ch'`)
	notInvited := userID(t, pool, `status = 'NOT_INVITED'`)
	subject := userID(t, pool, `email = 'nora.keller@example.ch'`)
	tx, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	batch := notify.NewBatch(karin, instant)
	n := notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: subject, Params: notify.Params{After: "x"}}
	told, err := batch.Add(bg, tx, n, karin, notInvited, "", "nonsense", lukas, lukas)
	if err != nil || !slices.Equal(told, []string{lukas}) {
		t.Fatalf("told %v, %v", told, err)
	}
	if told, err = batch.Add(bg, tx, n, lukas, mirjam); err != nil || len(told) != 2 {
		t.Fatalf("second: %v, %v", told, err)
	}
	quietOne := n
	quietOne.Kind, quietOne.Quiet, quietOne.SubjectKind, quietOne.SubjectID, quietOne.RelatedID = notify.KindRolesChanged, true,
		notify.SubjectAccount, karin, subject
	if told, err = batch.Add(bg, tx, quietOne, karin, userID(t, pool, `email = 'andrea.brunner@example.ch'`)); err != nil || len(told) != 1 {
		t.Fatalf("quiet: %v, %v", told, err)
	}
	for _, bad := range []notify.Notice{
		{SubjectKind: notify.SubjectStudent, SubjectID: subject},
		{Kind: "x", SubjectKind: "OFFERING", SubjectID: subject},
		{Kind: "x", SubjectKind: notify.SubjectStudent, SubjectID: "x"},
		{Kind: "x", SubjectKind: notify.SubjectStudent, SubjectID: subject, RelatedID: "x"},
	} {
		if _, err := batch.Add(bg, tx, bad, lukas); err == nil {
			t.Fatalf("%v was written", bad)
		}
	}
	if told, err := batch.Add(bg, tx, n); err != nil || told != nil {
		t.Fatalf("no recipients: %v, %v", told, err)
	}
	if err := batch.Close(bg, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if got := count(t, pool, `SELECT count(*) FROM notifications`); got != 4 {
		t.Fatalf("%d rows", got)
	}
	// Lukas twice, Mirjam once; the quiet notice has no email.
	if got := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); got != 2 {
		t.Fatalf("%d email jobs", got)
	}

	// A broken transaction fails the change.
	tx, err = pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tx.Exec(bg, `SELECT 1/0`)
	if _, err := notify.NewBatch(karin, instant).Add(bg, tx, n, lukas); err == nil {
		t.Fatal("written in a failed transaction")
	}
	b := notify.NewBatch(karin, instant)
	_, _ = b.Add(bg, pool, n, lukas)
	if err := b.Close(bg, tx); err == nil {
		t.Fatal("queued in a failed transaction")
	}
	_ = tx.Rollback(bg)
}

// The actor hears of a change that a job makes in her name, and what a savepoint undid sends no email.
func TestBatch_tellActorAndMark(t *testing.T) {
	pool, bg := testfx.NewPool(t), context.Background()
	karin, lukas := userID(t, pool, `email = 'karin.tobler@example.ch'`), userID(t, pool, `email = 'lukas.meier@example.ch'`)
	var nora string
	if err := pool.QueryRow(bg, `SELECT student_id::text FROM students JOIN users u USING (user_id) WHERE u.email = 'nora.keller@example.ch'`).Scan(&nora); err != nil {
		t.Fatal(err)
	}
	n := notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: nora, Params: notify.Params{After: "x"}}
	batch := notify.NewBatch(karin, instant).TellActor()
	if err := pgx.BeginFunc(bg, pool, func(tx pgx.Tx) error {
		if told, err := batch.Add(bg, tx, n, karin); err != nil || !slices.Equal(told, []string{karin}) {
			t.Errorf("told %v, %v", told, err)
		}
		undo := batch.Mark()
		inner, err := tx.Begin(bg)
		if err != nil {
			return err
		}
		if _, err := batch.Add(bg, inner, n, lukas); err != nil {
			return err
		}
		if err := inner.Rollback(bg); err != nil {
			return err
		}
		undo()
		return batch.Close(bg, tx)
	}); err != nil {
		t.Fatal(err)
	}
	if all, hers := count(t, pool, `SELECT count(*) FROM notifications`), count(t, pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, karin); all != 1 || hers != 1 {
		t.Errorf("%d notices, %d of them Karin's, want hers alone", all, hers)
	}
	jobs := `SELECT count(*) FROM background_jobs WHERE kind = $1`
	all := count(t, pool, jobs, notify.JobNoticeEmail)
	if hers := count(t, pool, jobs+` AND position(convert_to($2, 'UTF8') in payload) > 0`, notify.JobNoticeEmail, karin); all != 1 || hers != 1 {
		t.Errorf("%d email jobs, %d of them Karin's, want hers alone", all, hers)
	}
}

// The neutral email job: an unreadable payload ends it, a gone or locked account gets nothing, an
// unknown kind is named as a change; in the person's language, with a topic and the link only.
func TestSender(t *testing.T) {
	pool := testfx.NewPool(t)
	bg := context.Background()
	clk := clocktest.NewFakeClock(instant)
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(pool, clk, quiet())
	notify.NewSender(pool, box, "https://schule.example.ch", quiet()).Register(runner)
	valerie := userID(t, pool, `first_name = 'Valérie'`)
	lukas := userID(t, pool, `email = 'lukas.meier@example.ch'`)
	mirjam := userID(t, pool, `email = 'mirjam@example.ch'`)
	if _, err := pool.Exec(bg, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, lukas); err != nil {
		t.Fatal(err)
	}
	job := func(user, kind string) []byte {
		p := append([]byte{0x0a, byte(len(user))}, user...)
		p = append(p, 0x12, byte(len(kind)))
		return append(append(p, kind...), 0x1a, 0x00) // a field a later version added
	}
	for i, payload := range [][]byte{{0xff}, {0x0a, 0x03, 'a', 'b', 'c'}, {0x12, 0x05}, {0x18, 0x01}, {0x0a, 0x05, 'a'}, {0x18},
		job(jobKey(77), "x"), job(lukas, notify.KindCoachChanged), job(valerie, "later.kind"), job(mirjam, notify.KindGuardianFlags)} {
		if err := jobs.Enqueue(bg, pool, clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: notify.JobNoticeEmail, Payload: payload,
			IdempotencyKey: jobKey(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status <> 'DONE'`, notify.JobNoticeEmail); n != 0 {
		t.Fatalf("%d jobs not done", n)
	}
	if got := box.To(t, "lukas.meier@example.ch"); len(got) != 0 {
		t.Fatalf("a locked account got %v", got)
	}
	var email string
	if err := pool.QueryRow(bg, `SELECT email::text FROM users WHERE user_id = $1::uuid`, valerie).Scan(&email); err != nil {
		t.Fatal(err)
	}
	got := box.To(t, email)
	if len(got) != 1 || got[0].Subject != "Nouveau message de Spiel-Schule" || !strings.Contains(got[0].Text, ": Modification.") {
		t.Fatalf("Valérie's mail %v", got)
	}
	got = box.To(t, "mirjam@example.ch")
	if len(got) != 1 || got[0].Subject != "Neue Mitteilung von Spiel-Schule" ||
		!strings.Contains(got[0].Text, "Mitteilung für dich: Verknüpfung und Rechte als Elternteil.") ||
		!strings.Contains(got[0].Text, "https://schule.example.ch/notifications") {
		t.Fatalf("Mirjam's mail %v", got)
	}

	// The database is gone: the job is tried again later.
	if err := jobs.Enqueue(bg, pool, clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: notify.JobNoticeEmail,
		Payload: job(mirjam, notify.KindCoachChanged), IdempotencyKey: jobKey(90)}); err != nil {
		t.Fatal(err)
	}
	closed := testfx.NewPool(t)
	closed.Close()
	down := jobs.NewRunner(pool, clk, quiet())
	notify.NewSender(closed, box, "https://schule.example.ch", quiet()).Register(down)
	if _, err := down.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED' AND attempts = 1`, notify.JobNoticeEmail); n != 1 {
		t.Fatalf("%d jobs waiting for another attempt", n)
	}
}
