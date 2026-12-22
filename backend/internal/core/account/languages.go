package account

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// LanguagesChanged moves everyone whose language the school no longer offers to its default language, in the transaction that
// changes the settings (slice 5A.3; REQ-CUST-GOV-024, UJ-17.E22): the students' own language, the accounts, whose open apps
// switch live (AppearanceChanged), the choice of a demo visitor, which is the session's, and the paired tablets. Active people get a notice in
// the new language; an account not yet active never chose and is told nothing. Switching a language on again moves nobody.
func LanguagesChanged(ctx context.Context, tx pgx.Tx, actorUserID string, l settings.Languages, now time.Time) error {
	offered := make([]string, len(l.Offered))
	for i, x := range l.Offered {
		offered[i] = string(x)
	}
	def := string(l.Default)
	// The students before the accounts, each in the order of its ID (the lock order, auth.lockAccount).
	if _, err := tx.Exec(ctx, `
		WITH held AS (SELECT student_id FROM students WHERE preferred_locale <> ALL($1) ORDER BY student_id FOR NO KEY UPDATE)
		UPDATE students s SET preferred_locale = $2, updated_at = $3, row_version = row_version + 1 FROM held WHERE s.student_id = held.student_id`, offered, def, now); err != nil {
		return fmt.Errorf("account: moving the students' language: %w", err)
	}
	type person struct {
		ID, Was, Status string
		Appearance      []byte
	}
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, u.preferred_locale, u.status, u.appearance FROM users u
		WHERE u.preferred_locale <> ALL($1)
		   OR EXISTS (SELECT 1 FROM auth_sessions s WHERE s.user_id = u.user_id AND s.demo_appearance IS NOT NULL)
		ORDER BY u.user_id FOR NO KEY UPDATE OF u`, offered)
	if err != nil {
		return fmt.Errorf("account: moving the languages: %w", err)
	}
	people, err := pgx.CollectRows(rows, pgx.RowToStructByPos[person])
	if err != nil {
		return fmt.Errorf("account: moving the languages: %w", err)
	}
	batch := notify.NewBatch(actorUserID, now)
	for _, p := range people {
		if was := i18n.Locale(p.Was); !l.Offers(was) {
			a := Default()
			if p.Appearance != nil {
				a = &corev1.Appearance{}
				if err := proto.Unmarshal(p.Appearance, a); err != nil {
					return fmt.Errorf("account: a stored appearance does not decode: %w", err)
				}
			}
			change := &accountv1.AppearanceChanged{Appearance: a, Locale: def}
			if err := tx.QueryRow(ctx, `
				UPDATE users SET preferred_locale = $2, appearance_version = appearance_version + 1, updated_at = $3
				WHERE user_id = $1::uuid RETURNING appearance_version`, p.ID, def, now).Scan(&change.Version); err != nil {
				return fmt.Errorf("account: moving a language: %w", err)
			}
			if err := tell(ctx, tx, now, p.ID, events.UserScope(p.ID), change); err != nil {
				return err
			}
			if p.Status == "ACTIVE" {
				if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindLanguageOff, SubjectKind: notify.SubjectAccount, SubjectID: p.ID,
					Params: notify.Params{Before: p.Was, After: def}}, p.ID); err != nil {
					return err
				}
			}
		}
		if err := demoLanguages(ctx, tx, now, p.ID, l); err != nil {
			return err
		}
	}
	if err := deviceLanguages(ctx, tx, now, offered, def); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// demoLanguages moves the demo visitors of a persona: each session keeps its own appearance and language (SetAppearance).
func demoLanguages(ctx context.Context, tx pgx.Tx, now time.Time, userID string, l settings.Languages) error {
	type visitor struct {
		ID  string
		Own []byte
	}
	rows, err := tx.Query(ctx, `
		SELECT session_id::text, demo_appearance FROM auth_sessions
		WHERE user_id = $1::uuid AND demo_appearance IS NOT NULL ORDER BY session_id FOR NO KEY UPDATE`, userID)
	if err != nil {
		return fmt.Errorf("account: reading the demo sessions: %w", err)
	}
	visitors, err := pgx.CollectRows(rows, pgx.RowToStructByPos[visitor])
	if err != nil {
		return fmt.Errorf("account: reading the demo sessions: %w", err)
	}
	for _, v := range visitors {
		change := &accountv1.AppearanceChanged{}
		if err := proto.Unmarshal(v.Own, change); err != nil {
			return fmt.Errorf("account: a demo session's appearance does not decode: %w", err)
		}
		if l.Offers(i18n.Locale(change.GetLocale())) {
			continue
		}
		change.Locale = string(l.Default)
		if err := tx.QueryRow(ctx, `UPDATE users SET appearance_version = appearance_version + 1 WHERE user_id = $1::uuid RETURNING appearance_version`,
			userID).Scan(&change.Version); err != nil {
			return fmt.Errorf("account: moving a demo session's language: %w", err)
		}
		own, err := proto.Marshal(change)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET demo_appearance = $2 WHERE session_id = $1::uuid`, v.ID, own); err != nil {
			return fmt.Errorf("account: moving a demo session's language: %w", err)
		}
		if err := tell(ctx, tx, now, userID, events.SessionScope(v.ID), change); err != nil {
			return err
		}
	}
	return nil
}

// tell sends the open apps of a scope the person's new appearance and language.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, userID, scope string, change *accountv1.AppearanceChanged) error {
	payload, err := proto.Marshal(change)
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{scope}, Type: EventType, EntityID: userID, RowVersion: change.GetVersion(), Payload: payload})
}
