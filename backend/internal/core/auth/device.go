package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Paired devices (slice 3A.5; REQ-CUST-GOV-020, ADR-18; UJ-11.S6, E26, E27): a shared tablet with one view and no person. It shows a
// code, a school admin confirms it, and from then on the token in the tablet's cookie is the refresh token of the device. A device's
// session lives in its own tables; it is never an Identity, so no endpoint of a person's account can take it for one.

const (
	// DeviceCodeTTL is how long a pairing code works.
	DeviceCodeTTL = 10 * time.Minute
	// deviceAlphabet has no 0 and O, 1 and I: 32 characters, 5 bits each.
	deviceAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	deviceCodeLen  = 7
	// maxDeviceCodes is how many codes can be open at once in the installation: the page that asks for one is open to everyone, and the table
	// stays small. A code is refused, never taken from the tablet that shows it. A limit per address belongs to the proxy in front.
	maxDeviceCodes = 5000
	// deviceRole marks the claims of a device's ticket; it is no role of authz, so ParseRoles refuses it.
	deviceRole = "device:"
)

var (
	// ErrDeviceCode is the one answer for an unknown, used or expired code.
	ErrDeviceCode = errors.New("auth: the device code is not valid")
	// ErrDeviceBusy means that too many codes are open.
	ErrDeviceBusy = errors.New("auth: too many device codes")
)

// DeviceSession is a paired device as one of its requests sees it.
type DeviceSession struct {
	DeviceID, Name, Scope, Locale string
}

// DevicePaired reports whether the token of a tablet's cookie belongs to a pairing that has not ended.
func (s *Service) DevicePaired(ctx context.Context, token string) (paired bool, err error) {
	if len(token) != tokenLength {
		return false, nil
	}
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM device_pairings d WHERE d.refresh_hash = $1 AND NOT (`+deviceOver("$2")+`))`, hashToken(token), s.clock.Now()).Scan(&paired)
	if err != nil {
		return false, fmt.Errorf("auth: reading a pairing: %w", err)
	}
	return paired, nil
}

// TouchDevice notes that a device is in use while its socket lives, at most once an hour.
func (s *Service) TouchDevice(ctx context.Context, deviceID string) error {
	now := s.clock.Now()
	_, err := s.pool.Exec(ctx, `UPDATE device_pairings SET last_seen_at = $2 WHERE device_id = $1::uuid AND last_seen_at <= $3`, deviceID, now, now.Add(-time.Hour))
	return err
}

// ShortenOnDevice gives the session of a person who signed in on a shared tablet a short life: it ends after the school's minutes without use.
// ok is false for a session that is short already and for a browser that is no paired tablet.
func (s *Service) ShortenOnDevice(ctx context.Context, sessionID, deviceToken string) (minutes int, ok bool, err error) {
	paired, err := s.DevicePaired(ctx, deviceToken)
	if err != nil || !paired {
		return 0, false, err
	}
	now := s.clock.Now()
	err = s.pool.QueryRow(ctx, `
		UPDATE auth_sessions s SET idle_minutes = x.device_person_minutes,
		       refresh_expires_at = $2::timestamptz + make_interval(mins => x.device_person_minutes),
		       session_expires_at = least(s.session_expires_at, $2::timestamptz + make_interval(mins => x.device_person_minutes))
		FROM school_settings x WHERE s.session_id = $1::uuid AND s.idle_minutes IS NULL RETURNING s.idle_minutes`, sessionID, now).Scan(&minutes)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("auth: shortening a session: %w", err)
	}
	return minutes, true, nil
}

// EndIdle ends a session on a shared tablet that was not used for its minutes, and closes its sockets; every other session stays.
func (s *Service) EndIdle(ctx context.Context, sessionID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid AND idle_minutes IS NOT NULL AND refresh_expires_at <= $2`, sessionID, s.clock.Now())
	if err == nil && tag.RowsAffected() > 0 {
		s.sessionEnded(sessionID)
	}
	return err
}

// deviceOver is the SQL of a pairing that has ended without use, for a device_pairings row d and the instant $n.
func deviceOver(now string) string {
	return `d.last_seen_at + make_interval(days => (SELECT device_days FROM school_settings)) <= ` + now
}

// normalCode is a typed code as it is compared: upper case, without the hyphen and blanks.
func normalCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(code)))
}

func newDeviceCode() string {
	var b [deviceCodeLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("auth: crypto/rand: " + err.Error())
	}
	for i := range b {
		b[i] = deviceAlphabet[int(b[i])%len(deviceAlphabet)]
	}
	return string(b[:])
}

// NewDeviceCode returns a code for a device to show ("K7Q-4MXD") and the token for its cookie. replaces is the token of the device's code
// before, which stops working. Expired codes go in passing.
func (s *Service) NewDeviceCode(ctx context.Context, replaces string) (code, token string, expires time.Time, err error) {
	now, seen := s.clock.Now(), deviceOf(ctx)
	code, token, expires = newDeviceCode(), newToken(), now.Add(DeviceCodeTTL)
	err = s.withTx(ctx, func(tx dbtx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('device-codes'))`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM device_codes WHERE expires_at <= $1 OR refresh_hash = $2`, now, hashToken(replaces)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO device_codes (code_hash, refresh_hash, created_at, expires_at, device, browser)
			SELECT $1, $2, $3, $4, $6, $7 WHERE (SELECT count(*) FROM device_codes) < $5`, hashToken(code), hashToken(token), now, expires, maxDeviceCodes, seen.Device, seen.Browser)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrDeviceBusy
		}
		return err
	})
	if errors.Is(err, ErrDeviceBusy) {
		return "", "", time.Time{}, err
	}
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("auth: a device code: %w", err)
	}
	return code[:3] + "-" + code[3:], token, expires, nil
}

// PairDevice uses a code up and pairs the device that shows it. In the caller's transaction: a failure after it leaves the code valid.
func PairDevice(ctx context.Context, tx pgx.Tx, now time.Time, code, name, scope, by string) (id string, err error) {
	// A new tablet starts in the school's default language.
	languages, err := settings.HoldLanguages(ctx, tx)
	if err != nil {
		return "", err
	}
	var refresh []byte
	var device, browser string
	err = tx.QueryRow(ctx, `DELETE FROM device_codes WHERE code_hash = $1 AND expires_at > $2 RETURNING refresh_hash, device, browser`, hashToken(normalCode(code)), now).Scan(&refresh, &device, &browser)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrDeviceCode
	}
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO device_pairings (name, scope, paired_by, paired_at, last_seen_at, refresh_hash, device, browser, locale)
		VALUES ($1, $2, $3::uuid, $4, $4, $5, $6, $7, $8) RETURNING device_id::text`, name, scope, by, now, refresh, device, browser, string(languages.Default)).Scan(&id)
	return id, err
}

// DeviceEnded closes the sockets of a device whose pairing was deleted; call it after the commit.
func (s *Service) DeviceEnded(deviceID string) { s.sessionEnded(deviceID) }

// AuthenticateDevice returns the device a session token belongs to, ErrNoSession for any other token.
func (s *Service) AuthenticateDevice(ctx context.Context, session string) (DeviceSession, error) {
	if len(session) != tokenLength {
		return DeviceSession{}, ErrNoSession
	}
	return s.device(ctx, `d.session_hash = $1 AND d.session_expires_at > $2`, hashToken(session))
}

// DeviceByID returns a paired device (the principal of its socket), ErrNoSession when its pairing has ended.
func (s *Service) DeviceByID(ctx context.Context, id string) (DeviceSession, error) {
	return s.device(ctx, `d.device_id = $1::uuid`, id)
}

func (s *Service) device(ctx context.Context, where string, arg any) (d DeviceSession, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT d.device_id::text, d.name, d.scope, d.locale FROM device_pairings d WHERE `+where+` AND NOT (`+deviceOver("$2")+`)`, arg, s.clock.Now()).
		Scan(&d.DeviceID, &d.Name, &d.Scope, &d.Locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNoSession
	}
	if err != nil {
		return d, fmt.Errorf("auth: reading a device: %w", err)
	}
	return d, nil
}

// RefreshDevice renews the session of a device, which keeps its pairing alive. It works like Refresh: two at the same time return the
// same token. waiting is true for a device whose code is still open.
func (s *Service) RefreshDevice(ctx context.Context, refresh string) (d DeviceSession, t Tokens, waiting bool, err error) {
	if len(refresh) != tokenLength {
		return d, t, false, ErrNoSession
	}
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		// The code first, then the pairing: PairDevice turns the one into the other in one commit, so whoever finds the code gone finds the
		// pairing. The other way round a tablet that asks at that very moment finds neither.
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM device_codes WHERE refresh_hash = $1 AND expires_at > $2)`, hashToken(refresh), now).Scan(&waiting); err != nil {
			return err
		}
		if waiting {
			return ErrNoSession
		}
		var generation, days int
		var until *time.Time
		err := tx.QueryRow(ctx, `
			SELECT d.device_id::text, d.name, d.scope, d.locale, d.generation, d.session_expires_at, (SELECT device_days FROM school_settings)
			FROM device_pairings d WHERE d.refresh_hash = $1 AND NOT (`+deviceOver("$2")+`) FOR NO KEY UPDATE OF d`, hashToken(refresh), now).
			Scan(&d.DeviceID, &d.Name, &d.Scope, &d.Locale, &generation, &until, &days)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		if until == nil || until.Sub(now) < SessionTTL/2 {
			generation++
		}
		t = Tokens{Session: sessionToken(refresh, generation), SessionExpires: now.Add(SessionTTL), Refresh: refresh, RefreshExpires: now.AddDate(0, 0, days)}
		_, err = tx.Exec(ctx, `UPDATE device_pairings SET generation = $2, session_hash = $3, session_expires_at = $4, last_seen_at = $5 WHERE device_id = $1::uuid`,
			d.DeviceID, generation, hashToken(t.Session), t.SessionExpires, now)
		return err
	})
	if errors.Is(err, ErrNoSession) {
		return DeviceSession{}, Tokens{}, waiting, ErrNoSession
	}
	if err != nil {
		return DeviceSession{}, Tokens{}, false, fmt.Errorf("auth: refreshing a device: %w", err)
	}
	return d, t, false, nil
}

// IssueDeviceTicket mints a ticket for the socket of a device. The pairing's row is held until the ticket is written, so a revocation
// deletes it with the pairing or finds none.
func (s *Service) IssueDeviceTicket(ctx context.Context, d DeviceSession) (string, error) {
	now, ticket := s.clock.Now(), newToken()
	err := s.withTx(ctx, func(tx dbtx) error {
		var held string
		err := tx.QueryRow(ctx, `SELECT d.device_id::text FROM device_pairings d WHERE d.device_id = $1::uuid AND NOT (`+deviceOver("$2")+`) FOR KEY SHARE OF d`, d.DeviceID, now).Scan(&held)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM device_tickets WHERE ticket_hash IN (SELECT ticket_hash FROM device_tickets WHERE expires_at <= $1 FOR UPDATE SKIP LOCKED)`, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO device_tickets (ticket_hash, device_id, expires_at) VALUES ($1, $2::uuid, $3)`, hashToken(ticket), d.DeviceID, now.Add(TicketTTL))
		return err
	})
	if errors.Is(err, ErrNoSession) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("auth: issuing a device ticket: %w", err)
	}
	return ticket, nil
}

// redeemDevice consumes a device's ticket; wsgrpc.ErrTicketInvalid for any other.
func (s *Service) redeemDevice(ctx context.Context, ticket string, now time.Time) (*wsgrpc.TicketClaims, error) {
	var id, scope string
	var expires time.Time
	var over bool
	err := s.pool.QueryRow(ctx, `
		DELETE FROM device_tickets t USING device_pairings d WHERE t.ticket_hash = $1 AND d.device_id = t.device_id
		RETURNING d.device_id::text, d.scope, t.expires_at, `+deviceOver("$2"), hashToken(ticket), now).Scan(&id, &scope, &expires, &over)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (over || !now.Before(expires)) {
		return nil, wsgrpc.ErrTicketInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("auth: redeeming a device ticket: %w", err)
	}
	return &wsgrpc.TicketClaims{Subject: id, SessionID: id, Roles: []string{deviceRole + scope}, ExpiresAt: expires}, nil
}

// DeviceScope returns the scope of a device's claims; ok is false for the claims of a person.
func DeviceScope(claims *wsgrpc.TicketClaims) (scope string, ok bool) {
	if len(claims.Roles) != 1 {
		return "", false
	}
	return strings.CutPrefix(claims.Roles[0], deviceRole)
}
