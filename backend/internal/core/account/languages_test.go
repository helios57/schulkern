package account_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func (f *fixture) offer(def i18n.Locale, offered ...i18n.Locale) error {
	ctx, l := context.Background(), settings.Languages{Offered: offered, Default: def}
	return pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if err := settings.SaveLanguages(ctx, tx, f.clock.Now(), l); err != nil {
			return err
		}
		return account.LanguagesChanged(ctx, tx, "", l, f.clock.Now())
	})
}

// Slice 5A.3: a language the school does not offer is refused under Darstellung, and nothing changes.
func TestSetAppearance_onlyALanguageTheSchoolOffers(t *testing.T) {
	f := setup(t)
	ctx, id := f.signIn(t, seed.Mirjam)
	if err := f.offer(i18n.DeCH, i18n.DeCH, i18n.FrCH); err != nil {
		t.Fatal(err)
	}
	set := func(locale string) error {
		_, err := f.svc.SetAppearance(ctx, &accountv1.SetAppearanceRequest{Appearance: account.Default(), Locale: locale})
		return err
	}
	if err := set("it-CH"); status.Code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), "locale") {
		t.Errorf("Italian: %v", err)
	}
	if err := set("fr-CH"); err != nil {
		t.Errorf("French: %v", err)
	}
	if _, locale, _, err := f.svc.Preferences(ctx, id.UserID, id.SessionID); err != nil || locale != "fr-CH" {
		t.Errorf("stored: %s, %v", locale, err)
	}
}

// A demo visitor's choice is her session's (REQ-TECH-QA-012): it moves with the language and reaches her page alone; a visitor
// with another language stays as she is.
func TestLanguagesChanged_aDemoVisitorMovesToo(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_, id := f.signIn(t, seed.Mirjam)
	visitor := func(locale string) string {
		t.Helper()
		own, err := proto.Marshal(&accountv1.AppearanceChanged{Appearance: account.Default(), Locale: locale, Version: 3})
		if err != nil {
			t.Fatal(err)
		}
		var sessionID string
		if err := f.pool.QueryRow(ctx, `
			INSERT INTO auth_sessions (user_id, session_hash, refresh_hash, generation, method, created_at, last_seen_at, session_expires_at, refresh_expires_at, demo_appearance)
			VALUES ($1::uuid, sha256(uuidv7()::text::bytea), sha256(uuidv7()::text::bytea), 1, 'DEMO', $2, $2, $2, $2, $3) RETURNING session_id::text`,
			id.UserID, f.clock.Now(), own).Scan(&sessionID); err != nil {
			t.Fatal(err)
		}
		return sessionID
	}
	italian, english := visitor("it-CH"), visitor("en")
	if err := f.offer(i18n.DeCH, i18n.DeCH, i18n.En); err != nil {
		t.Fatal(err)
	}
	for sessionID, want := range map[string]struct {
		locale string
		events int
	}{italian: {"de-CH", 1}, english: {"en", 0}} {
		_, locale, version, err := f.svc.Preferences(ctx, id.UserID, sessionID)
		if err != nil || locale != want.locale {
			t.Errorf("the visitor has %s, want %s (%v)", locale, want.locale, err)
		}
		var n int
		var newest int64
		if err := f.pool.QueryRow(ctx, `SELECT count(*), coalesce(max(row_version), 0) FROM domain_events WHERE type = $1 AND scopes = ARRAY[$2]`,
			account.EventType, events.SessionScope(sessionID)).Scan(&n, &newest); err != nil {
			t.Fatal(err)
		}
		if n != want.events || n == 1 && newest != version {
			t.Errorf("%s: %d live changes, the newest %d of %d", want.locale, n, newest, version)
		}
	}
}

// What is stored must decode: a broken row stops the save as a whole, so the school never offers fewer languages than its
// people have.
func TestLanguagesChanged_isAllOrNothing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_, id := f.signIn(t, seed.Mirjam)
	four := func() {
		t.Helper()
		if l, err := settings.ReadLanguages(ctx, f.pool); err != nil || len(l.Offered) != 4 {
			t.Errorf("the languages changed: %+v, %v", l, err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE auth_sessions SET demo_appearance = '\xff' WHERE session_id = $1::uuid`, id.SessionID)
	if err := f.offer(i18n.DeCH, i18n.DeCH); err == nil {
		t.Error("a demo session's look that does not decode was passed over")
	}
	four()
	exec(`UPDATE auth_sessions SET demo_appearance = NULL`)
	exec(`UPDATE users SET preferred_locale = 'it-CH', appearance = '\xff' WHERE user_id = $1::uuid`, id.UserID)
	if err := f.offer(i18n.DeCH, i18n.DeCH); err == nil {
		t.Error("a look that does not decode was passed over")
	}
	four()
	exec(`UPDATE users SET appearance = NULL WHERE user_id = $1::uuid`, id.UserID)
	for _, table := range []string{"notifications", "domain_events", "auth_sessions", "users", "students"} {
		exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		if err := f.offer(i18n.DeCH, i18n.DeCH); err == nil {
			t.Errorf("saved without the table %s", table)
		}
		exec(`ALTER TABLE gone RENAME TO ` + table)
		four()
	}
	if err := f.offer(i18n.DeCH, i18n.DeCH); err != nil {
		t.Errorf("with everything in place: %v", err)
	}
}
