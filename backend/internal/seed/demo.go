package seed

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// The demo seed of a test instance (slice K10, REQ-TECH-QA-011, REQ-TECH-QA-012): the school and one
// persona per role, all active. `schulkern demo-reset` writes it every night; later slices add their
// data here as their features land (classes and coaches in 1A, epochs in Phase 2).

// ErrNotDemo is the refusal of a reset on a database that `schulkern init` initialised: a school's
// real data, which the reset would wipe. It names no school and no person.
var ErrNotDemo = errors.New("demo-reset: this database was initialised with `schulkern init` and holds a school's data; " +
	"demo-reset runs only on a test instance's own database and changed nothing")

// demoLock is the advisory lock of a reset: two resets at once run one after the other.
const demoLock = 0x5c4b_de30

// Testers binds real mailboxes to personas (SCHULKERN_TESTERS): persona ID → address.
type Testers map[string]string

// ParseTesters reads SCHULKERN_TESTERS, "address:UP-09,address:UP-01" (one address per persona, a
// persona once). An empty text binds nobody. Errors name the entry by position, never the address.
func ParseTesters(raw string) (Testers, error) {
	out := Testers{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	addresses := map[string]bool{}
	for i, entry := range strings.Split(raw, ",") {
		address, persona, ok := cut(strings.TrimSpace(entry))
		if !ok {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d is not address:persona", i+1)
		}
		email, err := auth.NormalizeEmail(address)
		if err != nil {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d has no email address", i+1)
		}
		if _, known := ByPersona(persona); !known {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d names no persona of the seed", i+1)
		}
		if _, taken := out[persona]; taken || addresses[email] {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d binds a persona or an address a second time", i+1)
		}
		out[persona], addresses[email] = email, true
	}
	return out, nil
}

// cut splits "address:persona" at the last colon.
func cut(entry string) (string, string, bool) {
	i := strings.LastIndexByte(entry, ':')
	if i <= 0 || i == len(entry)-1 {
		return "", "", false
	}
	return strings.TrimSpace(entry[:i]), strings.TrimSpace(entry[i+1:]), true
}

// Reset restores the demo seed in one transaction (UJ-13.S6): the school's settings and theme, every
// persona of the seed active with its seed values (a persona bound to a tester takes the tester's
// address), no other account, and no session, sign-in link or second factor except the testers'.
// Kept: feedback_items with their images (their senders are personas or testers, whose rows stay)
// and the testers' sessions and second factors. A second run changes nothing more. It refuses a
// database that `schulkern init` initialised (ErrNotDemo). now is the instant of the clock.
func Reset(ctx context.Context, conn *pgx.Conn, now time.Time, testers Testers) error {
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(demoLock)); err != nil {
			return err
		}
		var school, seeded bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM school_settings), EXISTS (SELECT 1 FROM demo_seed)`).Scan(&school, &seeded); err != nil {
			return err
		}
		if school && !seeded {
			return ErrNotDemo
		}
		if err := settings.SetSchool(ctx, tx, now, settings.School{Name: SchoolName, ShortName: SchoolShortName}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE school_settings SET theme = NULL`); err != nil {
			return err
		}
		// Never nil: ANY(NULL) would match nothing, and NOT of it would delete nothing.
		kept, bound := []string{}, []string{}
		for _, p := range People() {
			email, tester := p.Email, false
			if address, ok := testers[p.Persona]; ok {
				email, tester = address, true
			}
			id, err := restore(ctx, tx, now, p, email)
			if err != nil {
				return fmt.Errorf("%s: %w", p.Persona, err)
			}
			kept = append(kept, id)
			if tester {
				bound = append(bound, id)
			}
		}
		// Accounts outside the seed go, with everything that hangs on them.
		if _, err := tx.Exec(ctx, `DELETE FROM users WHERE NOT (user_id = ANY($1::uuid[]))`, kept); err != nil {
			return err
		}
		// Everyone but the testers starts signed out and without a second factor.
		for _, table := range []string{"auth_sessions", "auth_email_tokens", "auth_totp", "auth_recovery_codes"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE NOT (user_id = ANY($1::uuid[]))`, bound); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO demo_seed (seeded_at) VALUES ($1)
			ON CONFLICT (id) DO UPDATE SET seeded_at = EXCLUDED.seeded_at`, now)
		return err
	})
	if errors.Is(err, ErrNotDemo) {
		return err
	}
	if err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	return nil
}

// restore gives the persona its seed values under the address email and returns its user ID. Its
// row is found by that address, else by the persona's own address (a tester bound since the last
// run), else it is created; a row keeps its ID, so the feedback of its sender survives.
func restore(ctx context.Context, tx pgx.Tx, now time.Time, p Person, email string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) && email != p.Email {
		err = tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.AddUser(ctx, tx, now, auth.NewUser{
			Email: email, FirstName: p.FirstName, LastName: p.LastName, Roles: p.Roles, Status: auth.StatusActive, Locale: p.Locale,
		})
	}
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
		UPDATE users SET email = $2, first_name = $3, last_name = $4, roles = $5, status = 'ACTIVE', preferred_locale = $6, updated_at = $7
		WHERE user_id = $1::uuid`, id, email, p.FirstName, p.LastName, int32(p.Roles), string(p.Locale), now)
	return id, err
}
