// Package auth is the session engine: accounts, sign-in links and sessions
// (AUTH-AND-SECURITY §1–§2, REQ-TECH-SEC-001). The HTTP side (cookies, rate
// limit, the refresh mutex) is internal/httpapi.
//
// Ported from lernja-identity (magic_link.go, sessions): hashed single-use
// tokens, a link that is valid 10 minutes, the same answer for known and
// unknown addresses. Changed: one school and one process (no tenants, no
// outbox event to a mail service: the link is created and sent by a job of
// this process), every instant comes from the injected clock and travels into
// the queries as a parameter, and the session token is derived from the
// refresh token (session.go).
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

const (
	// LinkTTL is how long a sign-in link works (REQ-CUST-GOV-001).
	LinkTTL = 10 * time.Minute
	// SessionTTL is the life of a session token (cookie __Host-session); a refresh renews it.
	SessionTTL = 15 * time.Minute
	// RefreshTTL is the life of a session as a whole (cookie __Host-refresh).
	RefreshTTL = 7 * 24 * time.Hour

	// JobMagicLink is the job that creates a sign-in link and mails it.
	JobMagicLink = "auth.magic_link"

	// tokenBytes is the size of every secret this package hands out: 256 bits.
	tokenBytes = 32
)

var (
	// ErrInvalidEmail means the text is not an email address.
	ErrInvalidEmail = errors.New("auth: not an email address")
	// ErrLinkInvalid means the sign-in link is unknown, used or older than LinkTTL. Which of the
	// three is never told.
	ErrLinkInvalid = errors.New("auth: the sign-in link is not valid")
	// ErrNoSession means there is no session for the presented token: none was created, it has
	// expired or was ended, or the account is not active any more.
	ErrNoSession = errors.New("auth: no session")
)

// Identity is the signed-in person.
type Identity struct {
	UserID    string
	Email     string
	FirstName string
	LastName  string
	Roles     authz.Role
	Locale    string
	// SessionID is the session the identity was read from (empty for a sign-in link that is only
	// looked at). WebSocket tickets are bound to it.
	SessionID string
	// State is how far the session has come (empty for a sign-in link that is only looked at):
	// only StateFull may open a socket (UJ-01.S3).
	State State
	// HasFactor is whether the account owes its second factor on every sign-in (a step-up then asks for it): an
	// active authenticator app, for staff also a passkey (passkey.go).
	HasFactor bool
	// HasTOTP and HasPasskey are the ways the account has to enter one.
	HasTOTP    bool
	HasPasskey bool
	// Demo is whether the session is a demo session (SCHULKERN_DEMO=1): it shares the persona's
	// account with other visitors and never sets up a second factor for it.
	Demo bool
	// IdleMinutes are the minutes without use after which the session ends: a person on a shared tablet; 0 on her own device.
	IdleMinutes int
	// Recovered is whether the session was opened with a recovery link: the set-up page says that the old devices
	// and codes do not count any more (UJ-11.S3).
	Recovered bool
	// Recovering is whether the account waits for the new second factor of a recovery (recoveringSQL): only a session
	// of the recovery link sets it up.
	Recovering bool
}

// DisplayName is the name as the person is addressed on a page: "Mirjam Keller".
func (i Identity) DisplayName() string { return i.FirstName + " " + i.LastName }

// Subject is the identity as internal/core/authz judges it.
func (i Identity) Subject() authz.Subject { return authz.Subject{UserID: i.UserID, Roles: i.Roles} }

// Service is the session engine of one installation.
type Service struct {
	pool    *pgxpool.Pool
	clock   clock.Clock
	log     *slog.Logger
	mailer  notify.Mailer
	baseURL string
	wake    func()
	keys    *crypto.Keys
	demo    bool
	// oauth are the configured sign-in providers by name (oauth.go); empty without any.
	oauth map[string]*oidc.Client
	// webauthn is the relying party of the passkeys (passkey.go); nil where none are possible.
	webauthn *webauthn.WebAuthn

	endMu      sync.Mutex
	onEnd      func(sessionID string)
	onAccepted Accepted
	// onUndeliverable runs in the transaction that marks an invitation's address as rejected.
	onUndeliverable Accepted
	// afterInvitedRead is set only by tests: it runs in an invitation job between the read and the write.
	afterInvitedRead func()
	// afterPresence runs after provePresence verified a password; only the test binary sets it
	// (export_test.go), to lock the address between the check and the answer.
	afterPresence func()
}

// Options are the parts of a Service.
type Options struct {
	Pool   *pgxpool.Pool
	Clock  clock.Clock
	Log    *slog.Logger
	Mailer notify.Mailer
	// BaseURL is the installation's canonical origin (SCHULKERN_BASE_URL); sign-in links start with it.
	BaseURL string
	// Wake is called after a job was enqueued and committed (jobs.Runner.Wake); nil does nothing.
	Wake func()
	// FieldKeys encrypt the TOTP secrets (SCHULKERN_FIELD_KEYS). Without them no second factor can
	// be set up or checked, and staff cannot finish signing in.
	FieldKeys *crypto.Keys
	// Demo turns the demo sign-in on (SCHULKERN_DEMO=1, demo.go); false refuses it.
	Demo bool
	// OAuth are the configured sign-in providers (Google, Microsoft; oauth.go). Without one, no
	// provider is offered anywhere.
	OAuth []oidc.Provider
}

// New returns the session engine. Call Register with the job runner before the first request.
func New(o Options) *Service {
	wake := o.Wake
	if wake == nil {
		wake = func() {}
	}
	s := &Service{pool: o.Pool, clock: o.Clock, log: o.Log, mailer: o.Mailer, baseURL: strings.TrimSuffix(o.BaseURL, "/"), wake: wake, keys: o.FieldKeys, demo: o.Demo,
		oauth: map[string]*oidc.Client{}, webauthn: newWebAuthn(o.BaseURL)}
	for _, p := range o.OAuth {
		s.oauth[p.Name] = oidc.NewClient(p, nil, o.Clock)
	}
	return s
}

// OnSessionEnd sets what runs after a session ended (sign-out): internal/httpapi closes the
// session's sockets with 1008. Set before the first request; nil does nothing.
func (s *Service) OnSessionEnd(fn func(sessionID string)) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	s.onEnd = fn
}

func (s *Service) sessionEnded(sessionID string) {
	s.endMu.Lock()
	fn := s.onEnd
	s.endMu.Unlock()
	if fn != nil {
		fn(sessionID)
	}
}

// Register adds the package's job handlers to the runner.
func (s *Service) Register(r *jobs.Runner) {
	r.Register(JobMagicLink, s.sendLink)
	r.Register(JobInvitation, s.sendInvitation)
	r.Register(JobPasswordNotice, s.sendPasswordNotice)
	r.Register(JobProviderNotice, s.sendProviderNotice)
	r.Register(JobProviderOff, s.sendProviderOff)
	r.Register(JobFactorNotice, s.sendFactorNotice)
	r.Register(JobPasskeyAdded, s.sendPasskeyAdded)
	r.Register(JobPasskeyRemoved, s.sendPasskeyRemoved)
	r.Register(JobSessionEnded, s.sendSessionEnded)
	r.Register(JobRecoveryLink, s.sendRecoveryLink)
	r.Register(JobAdminRecovered, s.sendAdminRecovered)
	r.Register(JobAPIKeyCreated, s.sendAPIKeyCreated)
	r.Register(JobAPIKeyRevoked, s.sendAPIKeyRevoked)
}

// newToken returns a new 256-bit secret as URL-safe text.
func newToken() string {
	var b [tokenBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("auth: crypto/rand: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// tokenLength is the length of every token as text.
var tokenLength = base64.RawURLEncoding.EncodedLen(tokenBytes)

// hashToken is what is stored of a token: its SHA-256.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// NormalizeEmail returns the address as it is compared and stored: trimmed, in lower case. It
// returns ErrInvalidEmail for a text that is no plain address.
func NormalizeEmail(text string) (string, error) {
	address := strings.ToLower(strings.TrimSpace(text))
	local, domain, found := strings.Cut(address, "@")
	if !found || local == "" || len(address) > 254 || strings.Contains(domain, "@") ||
		!strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", ErrInvalidEmail
	}
	for i := 0; i < len(address); i++ {
		c := address[i]
		if c <= 0x20 || c >= 0x7f || strings.IndexByte("<>,;\"()[]\\", c) >= 0 {
			return "", ErrInvalidEmail
		}
	}
	return address, nil
}

// withTx runs fn in a transaction and commits when fn returns nil.
func (s *Service) withTx(ctx context.Context, fn func(tx dbtx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
