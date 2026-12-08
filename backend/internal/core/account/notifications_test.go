package account_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// ListNotifications and MarkNotificationsRead (slice 1A.9): the caller's own entries only, in the
// requested language or her own; another person's entry is refused (UJ-11.E15).

func principalOf(t *testing.T, pool *pgxpool.Pool, email string) session.Principal {
	t.Helper()
	var p session.Principal
	var roles int32
	if err := pool.QueryRow(context.Background(), `SELECT user_id::text, roles FROM users WHERE email = $1`, email).Scan(&p.UserID, &roles); err != nil {
		t.Fatal(err)
	}
	p.Roles = authz.Role(roles)
	return p
}

func code(err error) codes.Code { return status.Code(err) }

func TestNotifications(t *testing.T) {
	f := setup(t)
	bg := context.Background()
	f.svc.WithNotifications(notify.NewReader(notify.NewRegistry()))
	mirjamCtx, _ := f.signIn(t, seed.Mirjam)
	lukasCtx, _ := f.signIn(t, seed.Lukas)
	lukas, _ := session.PrincipalFrom(lukasCtx)
	mirjam, _ := session.PrincipalFrom(mirjamCtx)
	karin := principalOf(t, f.pool, seed.Karin.Email)
	var norah string
	if err := f.pool.QueryRow(bg, `SELECT student_id::text FROM students WHERE first_name = 'Norah' AND last_name = 'Keller'`).Scan(&norah); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(bg, f.pool, func(tx pgx.Tx) error {
		_, err := notify.NewBatch(karin.UserID, f.clock.Now()).Add(bg, tx, notify.Notice{Kind: notify.KindCoachChanged,
			SubjectKind: notify.SubjectStudent, SubjectID: norah, Params: notify.Params{Before: "Lukas Meier", After: "Petra Lang"}},
			mirjam.UserID, lukas.UserID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Her own language when none is asked for; the asked one otherwise.
	list, err := f.svc.ListNotifications(mirjamCtx, &accountv1.ListNotificationsRequest{})
	if err != nil || len(list.Notifications) != 1 || list.Unread != 1 {
		t.Fatalf("list: %v, %v", list, err)
	}
	n := list.Notifications[0]
	if n.What != "Coach von Norah: Lukas Meier → Petra Lang" || n.By != "Karin Tobler (Schulleitung)" || n.Topic != "Coach-Wechsel" ||
		n.Link != "/" || n.Read || !n.CreatedAt.AsTime().Equal(testfx.FixtureStart()) {
		t.Fatalf("entry: %v", n)
	}
	if fr, err := f.svc.ListNotifications(mirjamCtx, &accountv1.ListNotificationsRequest{Locale: "fr-CH"}); err != nil ||
		fr.Notifications[0].What != "Coach de Norah : Lukas Meier → Petra Lang" {
		t.Fatalf("fr: %v, %v", fr, err)
	}
	for _, req := range []*accountv1.ListNotificationsRequest{{Locale: "xx"}, {Limit: -1}} {
		if _, err := f.svc.ListNotifications(mirjamCtx, req); code(err) != codes.InvalidArgument {
			t.Fatalf("%v: %v", req, err)
		}
	}

	// Lukas marks Mirjam's entry: refused, hers stays unread (UJ-11.E15).
	if _, err := f.svc.MarkNotificationsRead(lukasCtx, &accountv1.MarkNotificationsReadRequest{Ids: []string{n.Id}}); code(err) != codes.PermissionDenied {
		t.Fatalf("Lukas marks Mirjam's: %v", err)
	}
	for _, req := range []*accountv1.MarkNotificationsReadRequest{{}, {Ids: []string{"x"}}, {Locale: "xx", All: true}} {
		if _, err := f.svc.MarkNotificationsRead(mirjamCtx, req); code(err) != codes.InvalidArgument {
			t.Fatalf("%v: %v", req, err)
		}
	}
	if _, err := f.svc.MarkNotificationsRead(mirjamCtx, &accountv1.MarkNotificationsReadRequest{Ids: []string{"00000000-0000-4000-8000-000000000009"}}); code(err) != codes.NotFound {
		t.Fatalf("an entry that does not exist: %v", err)
	}
	marked, err := f.svc.MarkNotificationsRead(mirjamCtx, &accountv1.MarkNotificationsReadRequest{Ids: []string{n.Id}})
	if err != nil || len(marked.Marked) != 1 || !marked.Marked[0].Read || marked.Unread != 0 {
		t.Fatalf("marked: %v, %v", marked, err)
	}
	if all, err := f.svc.MarkNotificationsRead(lukasCtx, &accountv1.MarkNotificationsReadRequest{All: true, Locale: "en"}); err != nil || all.Unread != 0 {
		t.Fatalf("all: %v, %v", all, err)
	}
	if list, err := f.svc.ListNotifications(lukasCtx, &accountv1.ListNotificationsRequest{}); err != nil || list.Unread != 0 || !list.Notifications[0].Read {
		t.Fatalf("Lukas after all: %v, %v", list, err)
	}

	// No session, no list; a service without the reader answers UNIMPLEMENTED; a database that is down, INTERNAL.
	if _, err := f.svc.ListNotifications(bg, &accountv1.ListNotificationsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if _, err := f.svc.MarkNotificationsRead(bg, &accountv1.MarkNotificationsReadRequest{All: true}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	bare := account.NewService(f.pool, f.clock, log)
	if _, err := bare.ListNotifications(mirjamCtx, &accountv1.ListNotificationsRequest{}); code(err) != codes.Unimplemented {
		t.Fatalf("no reader: %v", err)
	}
	if _, err := bare.MarkNotificationsRead(mirjamCtx, &accountv1.MarkNotificationsReadRequest{All: true}); code(err) != codes.Unimplemented {
		t.Fatalf("no reader: %v", err)
	}
	down, err := pgxpool.NewWithConfig(bg, f.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	down.Close()
	broken := account.NewService(down, f.clock, log).WithNotifications(notify.NewReader(notify.NewRegistry()))
	if _, err := broken.ListNotifications(mirjamCtx, &accountv1.ListNotificationsRequest{Locale: "de-CH"}); code(err) != codes.Internal {
		t.Fatalf("down, list: %v", err)
	}
	if _, err := broken.ListNotifications(mirjamCtx, &accountv1.ListNotificationsRequest{}); code(err) != codes.Internal {
		t.Fatalf("down, language: %v", err)
	}
	if _, err := broken.MarkNotificationsRead(mirjamCtx, &accountv1.MarkNotificationsReadRequest{All: true, Locale: "de-CH"}); code(err) != codes.Internal {
		t.Fatalf("down, mark: %v", err)
	}
}
