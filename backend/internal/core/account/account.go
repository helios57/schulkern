// Package account serves schulkern.account.v1.AccountService: the signed-in person's own account
// (PROTO-CONTRACTS §3). Slice 1C.2 brings the personal appearance and the language
// (REQ-CUST-GOV-023, REQ-CUST-COMM-010; UJ-11.S8, S13, E9): stored with the person, so they follow
// her to every device, and pushed live to her other open devices.
package account

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// EventType is the type of the live change in the event envelope.
const EventType = "schulkern.account.v1.AppearanceChanged"

// Default is the appearance of a person who never chose (FRONTEND-AND-UX §3).
func Default() *corev1.Appearance {
	return &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DEVICE, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 100}
}

// valid reports whether a is one of the choices of the Appearance board.
func valid(a *corev1.Appearance) bool {
	if a == nil {
		return false
	}
	switch a.GetScheme() {
	case corev1.Scheme_SCHEME_DEVICE, corev1.Scheme_SCHEME_LIGHT, corev1.Scheme_SCHEME_DARK:
	default:
		return false
	}
	switch a.GetContrast() {
	case corev1.Contrast_CONTRAST_NORMAL, corev1.Contrast_CONTRAST_HIGH:
	default:
		return false
	}
	switch a.GetTextSize() {
	case 100, 112, 125:
		return true
	}
	return false
}

// Service implements AccountService.
type Service struct {
	accountv1.UnimplementedAccountServiceServer
	pool    *pgxpool.Pool
	clock   clock.Clock
	log     *slog.Logger
	notices *notify.Reader
	topics  *notify.Topics
	auth    *auth.Service
	push    *push.Service
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
}

// errNoSession is the answer when the caller's session has ended since the socket opened.
var errNoSession = status.Error(codes.Unauthenticated, "no session")

// errNotOffered refuses a language the school does not offer (slice 5A.3).
var errNotOffered = status.Error(codes.InvalidArgument, "locale")

// SetAppearance stores the caller's appearance and language and tells her other open devices. A
// demo session keeps its choice to itself: the demo visitors share the persona's account, so the
// account, its emails and the other visitors stay as they are.
func (s *Service) SetAppearance(ctx context.Context, req *accountv1.SetAppearanceRequest) (*accountv1.SetAppearanceResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	locale := req.GetLocale()
	if !valid(req.GetAppearance()) || string(i18n.Parse(locale)) != locale {
		return nil, status.Error(codes.InvalidArgument, "unknown scheme, contrast, text size or locale")
	}
	a := &corev1.Appearance{Scheme: req.GetAppearance().GetScheme(), Contrast: req.GetAppearance().GetContrast(), TextSize: req.GetAppearance().GetTextSize()}
	now := s.clock.Now()
	if p.Device != "" {
		return s.setDeviceAppearance(ctx, now, p.SessionID, a, locale)
	}
	var saved *accountv1.AppearanceChanged
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The school's languages first (settings.HoldLanguages): a language that goes in this moment is not chosen again.
		offered, err := settings.HoldLanguages(ctx, tx)
		if err != nil {
			return err
		}
		if !offered.Offers(i18n.Locale(locale)) {
			return errNotOffered
		}
		// The account's row first, then the session (the lock order of the auth tables, auth.lockAccount):
		// the commands that end sessions or change roles take them in this order too.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, p.UserID); err != nil {
			return err
		}
		var demo bool
		err = tx.QueryRow(ctx, `
			SELECT method = 'DEMO' FROM auth_sessions
			WHERE session_id = $1::uuid AND user_id = $2::uuid AND refresh_expires_at > $3
			FOR NO KEY UPDATE`, p.SessionID, p.UserID, now).Scan(&demo)
		if err != nil {
			return err
		}
		stored, err := proto.Marshal(a)
		if err != nil {
			return err
		}
		var version int64
		scope := events.UserScope(p.UserID)
		if demo {
			saved = &accountv1.AppearanceChanged{Appearance: a, Locale: locale}
			if err := tx.QueryRow(ctx, `
				UPDATE users SET appearance_version = appearance_version + 1
				WHERE user_id = $1::uuid RETURNING appearance_version`, p.UserID).Scan(&version); err != nil {
				return err
			}
			saved.Version = version
			own, err := proto.Marshal(saved)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET demo_appearance = $2 WHERE session_id = $1::uuid`, p.SessionID, own); err != nil {
				return err
			}
			scope = events.SessionScope(p.SessionID)
		} else {
			if err := tx.QueryRow(ctx, `
				UPDATE users SET appearance = $2, preferred_locale = $3, appearance_version = appearance_version + 1, updated_at = $4
				WHERE user_id = $1::uuid RETURNING appearance_version`, p.UserID, stored, locale, now).Scan(&version); err != nil {
				return err
			}
			saved = &accountv1.AppearanceChanged{Appearance: a, Locale: locale, Version: version}
		}
		payload, err := proto.Marshal(saved)
		if err != nil {
			return err
		}
		return events.Append(ctx, tx, now, events.New{
			Scopes: []string{scope}, Type: EventType, EntityID: p.UserID, RowVersion: version, Payload: payload,
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoSession
	}
	if errors.Is(err, errNotOffered) {
		return nil, errNotOffered
	}
	if err != nil {
		s.log.Error("account: saving the appearance failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.SetAppearanceResponse{Saved: saved}, nil
}

// Preferences reads what WhoAmI reports about a session's person: the appearance, the locale and
// their version. A demo session's own choice wins over the account's.
func (s *Service) Preferences(ctx context.Context, userID, sessionID string) (*corev1.Appearance, string, int64, error) {
	var stored, demo []byte
	var locale string
	var version int64
	if userID == "" {
		return s.devicePreferences(ctx, sessionID)
	}
	err := s.pool.QueryRow(ctx, `
		SELECT u.appearance, u.preferred_locale, u.appearance_version, s.demo_appearance
		FROM users u LEFT JOIN auth_sessions s ON s.session_id = NULLIF($2, '')::uuid AND s.user_id = u.user_id
		WHERE u.user_id = $1::uuid`, userID, sessionID).Scan(&stored, &locale, &version, &demo)
	if err != nil {
		return nil, "", 0, fmt.Errorf("account: reading the appearance: %w", err)
	}
	if demo != nil {
		own := &accountv1.AppearanceChanged{}
		if err := proto.Unmarshal(demo, own); err != nil || !valid(own.GetAppearance()) {
			return nil, "", 0, fmt.Errorf("account: a demo session's appearance does not decode: %v", err)
		}
		return own.GetAppearance(), own.GetLocale(), version, nil
	}
	if stored == nil {
		return Default(), locale, version, nil
	}
	a := &corev1.Appearance{}
	if err := proto.Unmarshal(stored, a); err != nil || !valid(a) {
		return nil, "", 0, fmt.Errorf("account: the stored appearance does not decode: %v", err)
	}
	return a, locale, version, nil
}

// GetSignInMethods returns the caller's sign-in methods (board Account, "Anmeldung"; UJ-11.S14):
// the address of the sign-in link, whether a password is set, the connected provider accounts
// (UJ-01.S7) and the passkeys (UJ-11.S18). A demo session cannot set a password.
func (s *Service) GetSignInMethods(ctx context.Context, _ *accountv1.GetSignInMethodsRequest) (*accountv1.GetSignInMethodsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	var email string
	var setAt *time.Time
	var demo bool
	err := s.pool.QueryRow(ctx, `
		SELECT u.email::text, pw.set_at, s.method = 'DEMO'
		FROM users u
		JOIN auth_sessions s ON s.user_id = u.user_id AND s.session_id = $2::uuid AND s.refresh_expires_at > $3
		LEFT JOIN auth_passwords pw ON pw.user_id = u.user_id
		WHERE u.user_id = $1::uuid`, p.UserID, p.SessionID, s.clock.Now()).Scan(&email, &setAt, &demo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoSession
	}
	if err != nil {
		s.log.Error("account: reading the sign-in methods failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	// The connected provider accounts (slice 1C.4), the school account first.
	rows, err := s.pool.Query(ctx, `
		SELECT provider FROM auth_oauth_links WHERE user_id = $1::uuid
		ORDER BY CASE provider WHEN 'MICROSOFT' THEN 0 ELSE 1 END`, p.UserID)
	var providers []string
	if err == nil {
		providers, err = pgx.CollectRows(rows, pgx.RowTo[string])
	}
	if err != nil {
		s.log.Error("account: reading the sign-in methods failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	res := &accountv1.GetSignInMethodsResponse{Email: email, Password: setAt != nil, CanSetPassword: !demo, Providers: providers}
	keys, err := s.auth.Passkeys(ctx, p.UserID)
	if err != nil {
		s.log.Error("account: reading the sign-in methods failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	for _, k := range keys {
		res.Passkeys = append(res.Passkeys, &accountv1.Passkey{Id: k.ID, Label: k.Label, CreatedAt: timestamppb.New(k.CreatedAt)})
	}
	if setAt != nil {
		res.PasswordSetAt = timestamppb.New(*setAt)
	}
	return res, nil
}
