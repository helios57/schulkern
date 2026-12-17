package account_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// GetNotificationPreferences and SetNotificationPreference (slice 2E.3; UJ-11.S10): the caller's own choice per topic of an
// enabled feature; nobody reads or changes another person's.

func topicsOf(res *accountv1.GetNotificationPreferencesResponse) map[string]accountv1.NotificationChoice {
	out := map[string]accountv1.NotificationChoice{}
	for _, t := range res.GetTopics() {
		out[t.Topic] = t.Choice
	}
	return out
}

func TestNotificationPreferences(t *testing.T) {
	f := setup(t)
	topics := notify.NewTopics()
	f.svc.WithTopics(topics)
	mirjamCtx, _ := f.signIn(t, seed.Mirjam)
	lukasCtx, _ := f.signIn(t, seed.Lukas)
	bg := context.Background()

	// No feature with notices is on: no topic, whoever asks, and no topic can be chosen.
	if got, err := f.svc.GetNotificationPreferences(mirjamCtx, &accountv1.GetNotificationPreferencesRequest{}); err != nil || len(got.Topics) != 0 {
		t.Fatalf("without a feature: %v %v", got, err)
	}
	if _, err := f.svc.SetNotificationPreference(mirjamCtx, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL}); code(err) != codes.InvalidArgument {
		t.Fatalf("a topic of a feature that is off: %v", err)
	}

	// The feature is on: its topic, in her language or the asked one, at once by default.
	topics.Register("epochs", i18n.NoticeCategoryEpochs)
	got, err := f.svc.GetNotificationPreferences(mirjamCtx, &accountv1.GetNotificationPreferencesRequest{})
	if err != nil || len(got.Topics) != 1 || got.Topics[0].Label != "Module und Einschreibung" ||
		got.Topics[0].Choice != accountv1.NotificationChoice_NOTIFICATION_CHOICE_IMMEDIATE {
		t.Fatalf("the default: %v %v", got, err)
	}
	if en, err := f.svc.GetNotificationPreferences(mirjamCtx, &accountv1.GetNotificationPreferencesRequest{Locale: "en"}); err != nil || en.Topics[0].Label != "Modules and enrolment" {
		t.Fatalf("en: %v %v", en, err)
	}

	// Mirjam chooses; the answer names the topic and the choice, and only she sees it (Lukas, in the same school, still at once).
	saved, err := f.svc.SetNotificationPreference(mirjamCtx, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL, Locale: "fr-CH"})
	if err != nil || saved.Saved.Topic != "epochs" || saved.Saved.Label != "Modules et inscription" ||
		saved.Saved.Choice != accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL {
		t.Fatalf("saved: %v %v", saved, err)
	}
	for who, want := range map[string]struct {
		ctx    context.Context
		choice accountv1.NotificationChoice
	}{
		"Mirjam": {mirjamCtx, accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL},
		"Lukas":  {lukasCtx, accountv1.NotificationChoice_NOTIFICATION_CHOICE_IMMEDIATE},
	} {
		res, err := f.svc.GetNotificationPreferences(want.ctx, &accountv1.GetNotificationPreferencesRequest{})
		if err != nil || topicsOf(res)["epochs"] != want.choice {
			t.Errorf("%s reads %v %v, want %v", who, res, err, want.choice)
		}
	}
	// The choice is stored for her and nobody else.
	mirjam, _ := session.PrincipalFrom(mirjamCtx)
	var rows, mine int
	if err := f.pool.QueryRow(bg, `SELECT count(*), count(*) FILTER (WHERE user_id = $1::uuid) FROM notification_preferences`, mirjam.UserID).Scan(&rows, &mine); err != nil || rows != 1 || mine != 1 {
		t.Fatalf("stored rows %d, hers %d, %v", rows, mine, err)
	}
	// Changing it again replaces the row.
	if _, err := f.svc.SetNotificationPreference(mirjamCtx, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_DAILY}); err != nil {
		t.Fatal(err)
	}
	if res, _ := f.svc.GetNotificationPreferences(mirjamCtx, &accountv1.GetNotificationPreferencesRequest{}); topicsOf(res)["epochs"] != accountv1.NotificationChoice_NOTIFICATION_CHOICE_DAILY {
		t.Fatalf("after a second choice: %v", res)
	}

	// Refusals: core's topic, a topic that does not exist, no choice, a language that does not exist; and no session.
	for name, req := range map[string]*accountv1.SetNotificationPreferenceRequest{
		"core's topic":   {Topic: notify.CategoryPeople, Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL},
		"unknown topic":  {Topic: "meals", Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL},
		"no choice":      {Topic: "epochs"},
		"bad language":   {Topic: "epochs", Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL, Locale: "xx"},
		"a made-up enum": {Topic: "epochs", Choice: accountv1.NotificationChoice(9)},
	} {
		if _, err := f.svc.SetNotificationPreference(mirjamCtx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.GetNotificationPreferences(mirjamCtx, &accountv1.GetNotificationPreferencesRequest{Locale: "xx"}); code(err) != codes.InvalidArgument {
		t.Errorf("bad language: %v", err)
	}
	if _, err := f.svc.GetNotificationPreferences(bg, &accountv1.GetNotificationPreferencesRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session, read: %v", err)
	}
	if _, err := f.svc.SetNotificationPreference(bg, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL}); code(err) != codes.Unauthenticated {
		t.Errorf("no session, write: %v", err)
	}

	// A demo session shares the persona with every visitor: no choice there.
	if _, err := f.pool.Exec(bg, `UPDATE auth_sessions SET method = 'DEMO' WHERE session_id = $1::uuid`, mirjam.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetNotificationPreference(mirjamCtx, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL}); code(err) != codes.FailedPrecondition {
		t.Errorf("a demo session: %v", err)
	}

	// A database that is down answers INTERNAL; a service without topics lists none.
	down, err := pgxpool.NewWithConfig(bg, f.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	down.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	broken := account.NewService(down, f.clock, log).WithTopics(topics)
	if _, err := broken.GetNotificationPreferences(mirjamCtx, &accountv1.GetNotificationPreferencesRequest{Locale: "de-CH"}); code(err) != codes.Internal {
		t.Errorf("down, read: %v", err)
	}
	if _, err := broken.SetNotificationPreference(mirjamCtx, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL, Locale: "de-CH"}); code(err) != codes.Internal {
		t.Errorf("down, write: %v", err)
	}
	bare := account.NewService(f.pool, f.clock, log)
	if res, err := bare.GetNotificationPreferences(lukasCtx, &accountv1.GetNotificationPreferencesRequest{}); err != nil || len(res.Topics) != 0 {
		t.Errorf("without topics: %v %v", res, err)
	}
	if _, err := bare.SetNotificationPreference(lukasCtx, &accountv1.SetNotificationPreferenceRequest{Topic: "epochs",
		Choice: accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL}); code(err) != codes.InvalidArgument {
		t.Errorf("without topics, write: %v", err)
	}
}
