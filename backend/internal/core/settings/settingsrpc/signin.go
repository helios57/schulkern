package settingsrpc

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// saveSignIn writes the sign-in methods and tells everyone who connected an account of one that goes (slice 5A.3; UJ-01.E11,
// PROFILES §3). The settings row is locked, so the state before is the one that was saved last.
func saveSignIn(ctx context.Context, tx pgx.Tx, now, today time.Time, in settings.SignIn) error {
	before, err := settings.Read(ctx, tx, today)
	if err != nil {
		return err
	}
	if err := settings.SaveSignIn(ctx, tx, now, in); err != nil {
		return err
	}
	p, _ := session.PrincipalFrom(ctx)
	if before.SignIn.Google && !in.Google {
		if err := auth.ProviderSwitchedOff(ctx, tx, p.UserID, oidc.Google, now); err != nil {
			return err
		}
	}
	if before.SignIn.Microsoft && !in.Microsoft {
		return auth.ProviderSwitchedOff(ctx, tx, p.UserID, oidc.Microsoft, now)
	}
	return nil
}

// saveLanguages writes the offered languages and moves the people of a language that goes to the default one (UJ-17.E22).
func saveLanguages(ctx context.Context, tx pgx.Tx, now time.Time, l settings.Languages) error {
	if err := settings.SaveLanguages(ctx, tx, now, l); err != nil {
		return err
	}
	p, _ := session.PrincipalFrom(ctx)
	return account.LanguagesChanged(ctx, tx, p.UserID, l, now)
}

// reachProto is the wire form of whom a switch-off reaches; nil for nobody who may see it.
func reachProto(r *settings.Reach) *corev1.SettingsReach {
	if r == nil {
		return nil
	}
	out := &corev1.SettingsReach{Google: int32(r.Google), Microsoft: int32(r.Microsoft)}
	for _, l := range i18n.Locales {
		if n := r.Languages[l]; n > 0 {
			out.Languages = append(out.Languages, &corev1.LanguageReach{Language: string(l), People: int32(n)})
		}
	}
	return out
}
