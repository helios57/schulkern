package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// dbtx is what the queries need from a pool or a transaction.
type dbtx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Status is the state of an account. Only an active account can sign in.
type Status string

// The states of an account (AUTH-AND-SECURITY §1). NOT_INVITED is a person the school knows before
// an invitation wave reaches her (staff added by hand, every guardian; slice 1A.1).
const (
	StatusNotInvited Status = "NOT_INVITED"
	StatusInvited    Status = "INVITED"
	StatusActive     Status = "ACTIVE"
	StatusLocked     Status = "LOCKED"
)

// NewUser is an account to create.
type NewUser struct {
	Email     string
	FirstName string
	LastName  string
	Roles     authz.Role
	Status    Status
	// Locale is the person's language; "" for the school's default one.
	Locale i18n.Locale
}

// ErrEmailTaken means another account has the address.
var ErrEmailTaken = errors.New("auth: the email address belongs to another account")

// AddUser creates an account and returns its ID. Accounts exist only by
// invitation (REQ-CUST-GOV-001): the callers are the seed and, from Phase 1,
// the roster import and the invitation. now is the instant of the injected clock.
func AddUser(ctx context.Context, db dbtx, now time.Time, u NewUser) (string, error) {
	email, err := NormalizeEmail(u.Email)
	if err != nil {
		return "", err
	}
	first, last := strings.TrimSpace(u.FirstName), strings.TrimSpace(u.LastName)
	switch {
	case first == "" || last == "":
		return "", errors.New("auth: an account needs a first and a last name")
	case !u.Roles.Valid():
		return "", errors.New("auth: an account needs at least one role, and only known ones")
	case u.Status != StatusNotInvited && u.Status != StatusInvited && u.Status != StatusActive && u.Status != StatusLocked:
		return "", errors.New("auth: unknown account status")
	case u.Locale != "" && i18n.Parse(string(u.Locale)) != u.Locale:
		return "", errors.New("auth: unknown locale")
	}
	// A language the school does not offer, or none, is its default language (slice 5A.3).
	languages, err := settings.ReadLanguages(ctx, db)
	if err != nil {
		return "", err
	}
	u.Locale = languages.Or(u.Locale)
	var id string
	err = db.QueryRow(ctx, `
		INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
		RETURNING user_id::text`,
		email, first, last, int32(u.Roles), string(u.Status), string(u.Locale), now).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return "", ErrEmailTaken
	}
	if err != nil {
		return "", fmt.Errorf("auth: creating the account: %w", err)
	}
	return id, nil
}

// identityColumns is the SELECT list scanIdentity reads, for a users row named u.
const identityColumns = `u.user_id::text, u.email::text, u.first_name, u.last_name, u.roles, u.preferred_locale`

func scanIdentity(row pgx.Row) (Identity, error) {
	var id Identity
	var roles int32
	err := row.Scan(&id.UserID, &id.Email, &id.FirstName, &id.LastName, &roles, &id.Locale)
	id.Roles = authz.Role(roles)
	return id, err
}
