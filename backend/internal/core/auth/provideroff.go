package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// JobProviderOff mails a person that the school switched off the sign-in with a provider account she had connected, and that
// the sign-in link by email works (slice 5A.3; REQ-CUST-GOV-024, UJ-01.E11). Nobody is locked out: the sign-in link is always
// on, and every account has the address it goes to.
const JobProviderOff = "auth.provider_off"

// providerNames are the providers as every language writes them.
var providerNames = map[string]string{oidc.Google: "Google", oidc.Microsoft: "Microsoft"}

// ProviderSwitchedOff tells every active person who connected an account of the provider, in the transaction that switches it
// off: a notice, and the email of JobProviderOff. The connections stay, so the sign-in works again when the school switches it
// on; switching it on tells nobody.
func ProviderSwitchedOff(ctx context.Context, tx pgx.Tx, actorUserID, provider string, now time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT l.user_id::text FROM auth_oauth_links l JOIN users u USING (user_id)
		WHERE l.provider = $1 AND u.status = 'ACTIVE' ORDER BY 1`, provider)
	if err != nil {
		return fmt.Errorf("auth: reading the connected accounts: %w", err)
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("auth: reading the connected accounts: %w", err)
	}
	batch := notify.NewBatch(actorUserID, now)
	for _, id := range people {
		told, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindProviderOff, SubjectKind: notify.SubjectAccount, SubjectID: id,
			Params: notify.Params{Subject: providerNames[provider]}, Quiet: true}, id)
		if err != nil {
			return err
		}
		if len(told) == 0 {
			continue // the school admin herself
		}
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobProviderOff, Payload: encodeProviderJob(id, provider)}); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// sendProviderOff is the handler of JobProviderOff.
func (s *Service) sendProviderOff(ctx context.Context, job jobs.Job) error {
	userID, provider, err := decodeProviderJob(job.Payload)
	if err != nil || providerNames[provider] == "" {
		s.log.Error("auth: a provider job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale, status string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale, status FROM users WHERE user_id = $1::uuid`, userID).
		Scan(&email, &firstName, &locale, &status)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && status != string(StatusActive) {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.ShortName, "provider": providerNames[provider], "link": s.baseURL + "/login"}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, i18n.MailProviderOffSubject, params),
		Text: i18n.T(l, i18n.MailProviderOffBody, params)})
}
