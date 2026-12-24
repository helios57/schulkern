package override_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// Ask drops nothing (ADR-23): who asks for the same joins with her own message, who asks for something else has a request of her own,
// and whoever changes her mind replaces hers.
func TestAsk_dropsNothing(t *testing.T) {
	s := newSite(t)
	lukas, lukasCtx := s.user(seed.Lukas)
	andrea, _ := s.user(seed.Andrea)
	karin, _ := s.user(seed.Karin)
	s.owners = []string{lukas}
	student, target := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`), uuid.New().String()
	ask := func(who, payload, reason string) (id string, created bool) {
		t.Helper()
		if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) (err error) {
			id, created, err = s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: kindName, Payload: []byte(payload), StudentID: student, TargetID: target,
				Requester: who, Reason: reason})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id, created
	}
	// list is what Lukas reads: "id: asker «message», also «message»".
	list := func() map[string]string {
		t.Helper()
		out, err := s.svc.ListOverrideRequests(lukasCtx, &corev1.ListOverrideRequestsRequest{TargetId: target})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, r := range out.Requests {
			got[r.Id] = r.RequesterName + " «" + r.RequestReason + "»"
			for _, a := range r.AlsoAsked {
				got[r.Id] += ", " + a.Name + " «" + a.Reason + "»"
			}
		}
		return got
	}
	want := func(what, id, text string, n int) {
		t.Helper()
		if got := list(); got[id] != text || len(got) != n {
			t.Errorf("%s: %v, want %q among %d", what, got, text, n)
		}
	}
	first, created := ask(andrea, "coming", "Der Brief lag im Rucksack.")
	if !created {
		t.Error("the first one is new")
	}
	if id, created := ask(karin, "coming", "Ich fahre ihn hin."); id != first || created {
		t.Error("the same command is one request")
	}
	want("both messages stand", first, "Andrea Brunner «Der Brief lag im Rucksack.», Karin Tobler «Ich fahre ihn hin.»", 1)
	ask(karin, "coming", "")
	want("asking again without a message keeps hers", first, "Andrea Brunner «Der Brief lag im Rucksack.», Karin Tobler «Ich fahre ihn hin.»", 1)
	ask(karin, "coming", "Ich fahre ihn hin und zurück.")
	want("a new message replaces hers", first, "Andrea Brunner «Der Brief lag im Rucksack.», Karin Tobler «Ich fahre ihn hin und zurück.»", 1)

	notices := `SELECT count(*) FROM notifications WHERE kind = 'test.requested' AND user_id = $1::uuid`
	told := s.count(notices, lukas)
	second, created := ask(karin, "not coming", "Er ist krank.")
	if second == first || !created {
		t.Error("something else is a request of its own")
	}
	want("hers is replaced", first, "Andrea Brunner «Der Brief lag im Rucksack.»", 2)
	want("the new one", second, "Karin Tobler «Er ist krank.»", 2)
	if n := s.count(notices, lukas); n != told+1 {
		t.Errorf("the owner has %d notices, had %d", n, told)
	}
	// The first one who asked leaves: the other keeps her message.
	ask(karin, "coming", "Doch gesund.")
	want("back again", first, "Andrea Brunner «Der Brief lag im Rucksack.», Karin Tobler «Doch gesund.»", 1)
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := s.reg.Withdraw(context.Background(), tx, s.clock.Now(), kindName, student, target, andrea)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want("Karin's stays with her message", first, "Karin Tobler «Doch gesund.»", 1)
	// A row the previous binary wrote has no messages of the others.
	s.exec(`UPDATE override_requests SET also_requested_by = ARRAY[$2::uuid], also_reasons = '{}' WHERE request_id = $1::uuid`, first, andrea)
	want("a row of the previous binary", first, "Karin Tobler «Doch gesund.», Andrea Brunner «»", 1)
	ask(andrea, "coming", "Ich auch.")
	want("with her message", first, "Karin Tobler «Doch gesund.», Andrea Brunner «Ich auch.»", 1)

	// A refusal answers the one it belongs to.
	other, _ := ask(karin, "not coming", "")
	if _, err := s.decide(lukasCtx, other, false, "nein"); err != nil {
		t.Fatal(err)
	}
	want("the other one is still open", first, "Andrea Brunner «Ich auch.»", 1)
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, _, err := s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: "test.unknown", Requester: andrea})
		return err
	}); err == nil {
		t.Error("an unknown kind")
	}
}

// An approval answers everybody who asked for the same thing, whatever they wrote; a kind whose requests stand apart is decided one by
// one. Whoever may not ask any more is taken off, and the last one takes the request along.
func TestDecide_answersTheOthers(t *testing.T) {
	s := newSite(t)
	lukas, lukasCtx := s.user(seed.Lukas)
	andrea, _ := s.user(seed.Andrea)
	karin, _ := s.user(seed.Karin)
	s.owners = []string{lukas}
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	do := func(call func(tx pgx.Tx) error) {
		t.Helper()
		if err := pgx.BeginFunc(context.Background(), s.pool, call); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(kind, target, who, payload string) (id string) {
		t.Helper()
		do(func(tx pgx.Tx) (err error) {
			id, _, err = s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: kind, Payload: []byte(payload), StudentID: student, TargetID: target, Requester: who})
			return err
		})
		return id
	}
	open := `SELECT count(*) FROM override_requests WHERE status = 'PENDING' AND target_id = $1::uuid`
	decided := `SELECT count(*) FROM notifications WHERE kind = 'test.decided' AND user_id = $1::uuid`
	one := uuid.New().String()
	first := ask(kindName, one, andrea, "with a message")
	ask(kindName, one, karin, "with another one")
	if _, err := s.decide(lukasCtx, first, true, "ja"); err != nil {
		t.Fatal(err)
	}
	if s.count(open, one) != 0 || s.count(decided, andrea) != 1 || s.count(decided, karin) != 1 {
		t.Error("the second one still waits, or was not told")
	}
	two := uuid.New().String()
	first = ask(kindName, two, andrea, "a")
	ask(kindName, two, karin, "b")
	if _, err := s.decide(lukasCtx, first, false, "nein"); err != nil {
		t.Fatal(err)
	}
	if s.count(open, two) != 1 {
		t.Error("a refusal answers only its own request")
	}

	s.reg.Register(override.Kind{Name: "test.apart", Apart: true, Decided: "test.decided",
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return s.owners, nil
		},
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			return override.Detail{}, nil
		},
		Replay: func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
			return nil
		}})
	three := uuid.New().String()
	first = ask("test.apart", three, andrea, "coming")
	ask("test.apart", three, karin, "not coming")
	if _, err := s.decide(lukasCtx, first, true, "ja"); err != nil {
		t.Fatal(err)
	}
	if s.count(open, three) != 1 {
		t.Error("the other wish was not decided")
	}
	ask("test.apart", three, andrea, "not coming")
	may := func(person, _ string) (bool, error) { return person != karin, nil }
	do(func(tx pgx.Tx) error {
		_, err := s.reg.CloseWithout(context.Background(), tx, s.clock.Now(), "test.apart", three, may)
		return err
	})
	if by := s.id(`SELECT requested_by::text || cardinality(also_requested_by) FROM override_requests WHERE status = 'PENDING' AND target_id = $1::uuid`, three); by != andrea+"0" {
		t.Errorf("left to %s", by)
	}
	do(func(tx pgx.Tx) error {
		_, err := s.reg.CloseWithout(context.Background(), tx, s.clock.Now(), "test.apart", three, func(string, string) (bool, error) { return false, nil })
		return err
	})
	if s.count(open, three) != 0 {
		t.Error("a request nobody is left on stays")
	}
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := s.reg.CloseWithout(context.Background(), tx, s.clock.Now(), kindName, two, func(string, string) (bool, error) { return false, errors.New("down") })
		return err
	}); err == nil {
		t.Error("the error of the question is swallowed")
	}
}

// Whoever decides about a request of a child while a pickup restriction that names her is recorded: the decision waits for the child, she is asked for
// again, and it is not kept (REQ-CUST-SAFE-012).
func TestDecide_whileARestrictionIsRecorded(t *testing.T) {
	s := newSite(t)
	lukas, ctx := s.user(seed.Lukas)
	andrea, _ := s.user(seed.Andrea)
	s.owners = []string{lukas}
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	id := s.create(andrea, student, uuid.New().String(), s.clock.Now())
	s.during = func(ctx context.Context, tx pgx.Tx) error { return people.LockStudents(ctx, tx, []string{student}) }
	req := &corev1.DecideOverrideRequestRequest{IdempotencyKey: uuid.New().String(), RequestId: id, Approve: true, Reason: "ok"}
	began := namedfx.Began(t, ctx, s.pool, s.clock, "/schulkern.core.v1.OverrideService/DecideOverrideRequest", req)
	tx := namedfx.Recording(t, ctx, s.pool, s.clock, student)
	done := make(chan error, 1)
	go func() {
		_, err := s.svc.DecideOverrideRequest(began, req)
		done <- err
	}()
	testfx.Eventually(t, "the decision waits for the child", testfx.Waiting(t, s.pool, 1))
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; code(err) != codes.PermissionDenied || message(err) != "student" {
		t.Errorf("she decides: %v", err)
	}
	if state := s.id(`SELECT status FROM override_requests WHERE request_id = $1::uuid`, id); state != "PENDING" {
		t.Errorf("the request is %s", state)
	}
}
