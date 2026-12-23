package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Account security (slice 1C.3; REQ-CUST-GOV-012, REQ-TECH-SEC-010; UJ-11.S1, S9, S12, S2, E12): the
// person's own sessions with their device, browser and last activity, signing one out or all of
// them, and the step-up: a sensitive action needs a second factor not older than StepUpWindow.

// StepUpWindow is how old the session's second factor may be for a sensitive action (REQ-TECH-SEC-010).
const StepUpWindow = 10 * time.Minute

// ErrStepUpRequired means the action needs the second factor again: the session passed it more
// than StepUpWindow ago. The RPC answers FAILED_PRECONDITION "STEP_UP_REQUIRED", writes nothing, and
// the page retries with the same idempotency key after the code (PROTO-CONTRACTS §2).
var ErrStepUpRequired = errors.New("auth: the action needs a fresh second factor")

// StepUpRequired is the message of the FAILED_PRECONDITION answer of ErrStepUpRequired.
const StepUpRequired = "STEP_UP_REQUIRED"

// Querier is what StepUp needs: a pool or the command's transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// StepUp decides whether the session may do a sensitive action at now: nil when its account owes no
// second factor (guardians and students without the authenticator app are never asked, UJ-11.S12) or when the session
// passed it at most StepUpWindow ago; ErrStepUpRequired otherwise; ErrNoSession for a session that
// has ended.
func StepUp(ctx context.Context, db Querier, sessionID string, now time.Time) error {
	return stepUp(ctx, db, sessionID, now, "")
}

// StepUpHeld is StepUp that also holds the session's row FOR KEY SHARE until the transaction ends: the
// session cannot be deleted (every deletion waits) before the command commits. A command that writes
// on the strength of the step-up takes it last, after the account and credential rows it wrote
// (the lock order, lockAccount).
func StepUpHeld(ctx context.Context, tx Querier, sessionID string, now time.Time) error {
	return stepUp(ctx, tx, sessionID, now, " FOR KEY SHARE OF s")
}

func stepUp(ctx context.Context, db Querier, sessionID string, now time.Time, lock string) error {
	if sessionID == "" {
		// A call with a personal API key has no session and so no second factor: a sensitive action stays in the
		// browser (slice 1D.20, REQ-TECH-SEC-014).
		return ErrStepUpRequired
	}
	var at *time.Time
	var hasFactor bool
	err := db.QueryRow(ctx, `
		SELECT s.second_factor_at, `+HasFactorSQL+`
		FROM auth_sessions s JOIN users u USING (user_id)
		WHERE s.session_id = NULLIF($1, '')::uuid AND s.refresh_expires_at > $2 AND u.status = 'ACTIVE'`+lock,
		sessionID, now).Scan(&at, &hasFactor)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoSession
	}
	if err != nil {
		return fmt.Errorf("auth: reading the session's second factor: %w", err)
	}
	if !hasFactor {
		return nil
	}
	// A factor passed after now belongs to a clock that was set back since: how old it is cannot be told, so it is not fresh.
	if at == nil || at.After(now) || now.Sub(*at) > StepUpWindow {
		return ErrStepUpRequired
	}
	return nil
}

// SignInAgainRequired is the message of the FAILED_PRECONDITION answer of ErrSignInAgain.
const SignInAgainRequired = "SIGN_IN_AGAIN"

// Confirmed is StepUp for an action that a person without a second factor confirms too (uncovering the login of a child): a guardian or a student
// needs a session opened, or confirmed with a passkey, within RecentSignIn; ErrSignInAgain otherwise. A demo session is never asked: every
// visitor signs in as the same persona with one click, so a new sign-in would prove nothing.
func Confirmed(ctx context.Context, db Querier, sessionID string, now time.Time) error {
	if err := StepUp(ctx, db, sessionID, now); err != nil {
		return err
	}
	// After a fresh second factor the session counts as recent, so only an account without one is asked for its sign-in.
	recent, err := recentSession(ctx, db, sessionID, now)
	if err != nil || recent {
		return err
	}
	var demo bool
	if err := db.QueryRow(ctx, `SELECT method = $2 FROM auth_sessions WHERE session_id = $1::uuid`, sessionID, MethodDemo).Scan(&demo); err != nil {
		return fmt.Errorf("auth: reading the session: %w", err)
	}
	if demo {
		return nil
	}
	return ErrSignInAgain
}

// sessionAlive is ErrNoSession unless the session exists, has not expired and belongs to an active
// account: the caller of a command that acts for her own sessions (as StepUp checks it).
func sessionAlive(ctx context.Context, db Querier, sessionID string, now time.Time) error {
	var alive bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM auth_sessions s JOIN users u USING (user_id)
		               WHERE s.session_id = NULLIF($1, '')::uuid AND s.refresh_expires_at > $2 AND u.status = 'ACTIVE')`,
		sessionID, now).Scan(&alive)
	if err != nil {
		return fmt.Errorf("auth: reading the session: %w", err)
	}
	if !alive {
		return ErrNoSession
	}
	return nil
}

// Device is the device and browser family of a session, as codes (migration 0042): the page names
// them in the reader's language. "" is not recognised.
type Device struct {
	Device  string
	Browser string
}

type deviceKey struct{}

// WithUserAgent returns ctx carrying the device of a request's User-Agent: a session opened with
// it records the device (internal/httpapi sets it on every request under /auth/). Only the two
// codes are kept, never the header.
func WithUserAgent(ctx context.Context, userAgent string) context.Context {
	return context.WithValue(ctx, deviceKey{}, ParseUserAgent(userAgent))
}

func deviceOf(ctx context.Context) Device {
	d, _ := ctx.Value(deviceKey{}).(Device)
	return d
}

// ParseUserAgent recognises the common devices and browser families of a User-Agent header.
func ParseUserAgent(ua string) Device {
	var d Device
	switch {
	case strings.Contains(ua, "iPad"):
		d.Device = "IPAD"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPod"):
		d.Device = "IPHONE"
	case strings.Contains(ua, "Android") && strings.Contains(ua, "Mobile"):
		d.Device = "ANDROID_PHONE"
	case strings.Contains(ua, "Android"):
		d.Device = "ANDROID_TABLET"
	case strings.Contains(ua, "Windows"):
		d.Device = "WINDOWS"
	case strings.Contains(ua, "Macintosh") || strings.Contains(ua, "Mac OS X"):
		d.Device = "MAC"
	case strings.Contains(ua, "Linux") || strings.Contains(ua, "X11"):
		d.Device = "LINUX"
	}
	switch {
	case strings.Contains(ua, "Edg/") || strings.Contains(ua, "EdgA/") || strings.Contains(ua, "EdgiOS/"):
		d.Browser = "EDGE"
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		d.Browser = "FIREFOX"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		d.Browser = "CHROME"
	case strings.Contains(ua, "Safari/") || (strings.Contains(ua, "AppleWebKit/") && d.Device != ""):
		d.Browser = "SAFARI"
	}
	return d
}

// SessionInfo is one row of the session list (board Account, Geräte und Sitzungen).
type SessionInfo struct {
	ID       string
	Device   string
	Browser  string
	LastSeen time.Time
	// Current is the session the list is read from (Dieses Gerät).
	Current bool
	// PushOnly: nobody is signed in there any more, but the device still gets pushes, and can be stopped here (a lost phone).
	PushOnly bool
}

// Sessions lists the person's sessions that have not expired and the devices that still get pushes after theirs did, the current one first, then by their
// last activity. hasFactor is whether the account has an active second factor (Zweiter Faktor: Aktiv).
func (s *Service) Sessions(ctx context.Context, userID, currentID string) (list []SessionInfo, hasFactor bool, err error) {
	now := s.clock.Now()
	if err := sessionAlive(ctx, s.pool, currentID, now); err != nil {
		return nil, false, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT session_id::text, device, browser, last_seen_at, session_id = NULLIF($2, '')::uuid, refresh_expires_at <= $3
		FROM auth_sessions
		WHERE user_id = $1::uuid AND `+ownScope("$2")+`
		  AND (refresh_expires_at > $3 OR EXISTS (SELECT 1 FROM push_subscriptions p WHERE p.session_id = auth_sessions.session_id AND p.refused_at IS NULL AND p.seen_at > $4))
		ORDER BY session_id = NULLIF($2, '')::uuid DESC, last_seen_at DESC, session_id`, userID, currentID, now, now.Add(-notify.PushVisit))
	if err != nil {
		return nil, false, fmt.Errorf("auth: listing sessions: %w", err)
	}
	list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SessionInfo, error) {
		var i SessionInfo
		err := r.Scan(&i.ID, &i.Device, &i.Browser, &i.LastSeen, &i.Current, &i.PushOnly)
		return i, err
	})
	if err != nil {
		return nil, false, fmt.Errorf("auth: listing sessions: %w", err)
	}
	err = s.pool.QueryRow(ctx, `SELECT `+hasTOTPSQL+` FROM (SELECT $1::uuid AS user_id) u`,
		userID).Scan(&hasFactor)
	if err != nil {
		return nil, false, fmt.Errorf("auth: reading the second factor: %w", err)
	}
	return list, hasFactor, nil
}

// The lock order of every transaction that touches the auth tables, written down once. Take what you
// need in this order and never go back; where a statement takes several rows of one kind, take them
// in key order (people.lockActorAnd sorts user_ids):
//
//  1. the command's advisory lock (command), then the one of the school admins (people.HoldAdmins),
//  2. the address's auth_password_attempts row (FOR UPDATE), and the students rows of a roster commit, an
//     invitation wave or a guardian link (key order, FOR NO KEY UPDATE): a student's row is also taken
//     FOR KEY SHARE by the foreign key of every insert into student_guardians, guardian_link_history and
//     the like, which waits for a stronger lock on it; the accounts follow the students,
//  3. the account's users row (lockAccount, FOR NO KEY UPDATE or stronger; FOR SHARE for Tickets.Issue),
//  4. the credential rows: auth_passwords, auth_totp, auth_recovery_codes, auth_passkeys, auth_oauth_links,
//     auth_email_tokens, invitations, then field_overrides (people data, written under an account lock),
//  5. auth_sessions (the deletion of a session cascades to its tickets, its auth_oauth_states
//     and its auth_passkey_ceremonies),
//  6. auth_ws_tickets, auth_oauth_states and auth_passkey_ceremonies, the cascade children of a session.
//
// A statement that waits holds nothing that a holder of a later row of the list could want, so no cycle
// can form. A transaction that locks one session or ticket row and nothing before or after it (Redeem,
// Refresh, the clean-up of an unsent token) cannot be part of one and takes no account lock. Sweeps of
// rows of other accounts (expired tickets, tokens, OAuth states, attempts rows) skip rows that are
// locked (SKIP LOCKED). StepUpHeld takes a session row FOR KEY SHARE last, so a command that wrote on
// the strength of a step-up commits while that session still exists.
//
// lockAccount takes the account's row FOR NO KEY UPDATE: step 3 of the order, which every transaction
// that deletes the account's sessions or changes what they may do takes before any credential,
// session or ticket row: EndSession, EndAllSessions, a changed password, a sign-in (it sweeps expired
// sessions), a second-factor step, ActivateTOTP, RecoverAdmin, an invitation, and the role and lock
// commands of people.
func lockAccount(ctx context.Context, tx dbtx, userID string) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, userID)
	return err
}

// ErrSessionNotFound means the person has no such session (it ended already, or it is another
// person's: which of the two is not told).
var ErrSessionNotFound = errors.New("auth: no such session of this person")

// ErrKeyReused means the idempotency key belongs to another person's or another kind of command.
var ErrKeyReused = errors.New("auth: the idempotency key was used for another command")

// JobSessionEnded mails a person that one of her devices was signed out (UJ-11.S1).
const JobSessionEnded = "auth.session_ended"

// command runs a command of the account page once per idempotency key (PROTO-CONTRACTS §2): the
// processed_commands row is written in the command's transaction, so only a committed command
// deduplicates, and a refused one (STEP_UP_REQUIRED) runs again with the same key. done is true
// when the key had committed before: nothing ran again.
func (s *Service) command(ctx context.Context, userID, key, method string, do func(tx pgx.Tx, now time.Time) error) (done bool, err error) {
	now := s.clock.Now()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var owner, stored string
		err := tx.QueryRow(ctx, `SELECT user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&owner, &stored)
		if err == nil {
			if owner != userID || stored != method {
				return ErrKeyReused
			}
			done = true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, '', $4)`, key, userID, method, now)
		return err
	})
	return done, err
}

// EndSession signs one of the person's sessions out (Abmelden, UJ-11.S1). Its tickets go with it,
// its sockets close with 1008 once it committed, and when it was another device than the current
// one, the person gets the email "Ein Gerät wurde abgemeldet".
func (s *Service) EndSession(ctx context.Context, userID, currentID, key, sessionID string) error {
	// An ended session's socket may stay open until the job that closes it runs: it acts on nothing.
	done, err := s.command(ctx, userID, key, "EndSession", func(tx pgx.Tx, now time.Time) error {
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		// An ended session's socket may stay open until the job that closes it runs: it acts on nothing.
		if err := sessionAlive(ctx, tx, currentID, now); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid AND user_id = $2::uuid AND `+ownScope("$3"), sessionID, userID, currentID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrSessionNotFound
		}
		if sessionID == currentID {
			return nil
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobSessionEnded, Payload: encodeUserJob(userID)})
	})
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, ErrKeyReused) || errors.Is(err, ErrNoSession) {
		return err
	}
	if err != nil {
		return fmt.Errorf("auth: ending a session: %w", err)
	}
	if !done {
		s.sessionEnded(sessionID)
		s.wake()
	}
	return nil
}

// EndAllSessions signs out every session of the person, the current one included (Überall
// abmelden, UJ-11.S9): their refresh cookies stop working and every socket closes with 1008. It is a
// sensitive action (revoke-all): a person with a second factor confirms it first (StepUp, UJ-11.S12),
// and the retry after the code carries the same key.
func (s *Service) EndAllSessions(ctx context.Context, userID, currentID, key string) error {
	var ended []string
	_, err := s.command(ctx, userID, key, "EndAllSessions", func(tx pgx.Tx, now time.Time) error {
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		if err := StepUp(ctx, tx, currentID, now); err != nil {
			return err
		}
		// Every personal API key of the person ends with her sessions (slice 1D.20, REQ-TECH-SEC-014).
		if err := revokeAllAPIKeys(ctx, tx, userID, now); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `DELETE FROM auth_sessions WHERE user_id = $1::uuid AND `+ownScope("$2")+` RETURNING session_id::text`, userID, currentID)
		if err != nil {
			return err
		}
		ended, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if errors.Is(err, ErrStepUpRequired) || errors.Is(err, ErrNoSession) || errors.Is(err, ErrKeyReused) {
		return err
	}
	if err != nil {
		return fmt.Errorf("auth: ending all sessions: %w", err)
	}
	for _, id := range ended {
		s.sessionEnded(id)
	}
	return nil
}

// The payload of the jobs that mail one account (JobSessionEnded, JobRecoveryLink, JobAdminRecovered)
// in Protobuf wire format: message UserJob { string user_id = 1; repeated string ended_session_ids = 3; }. Field 2 is the provider of a
// ProviderNoticeJob, deployed by slice 1C.4 (oauth.go), and stays there.
// The recovery link's job carries the sessions the operator's command ended: the running
// installation closes their sockets with 1008 when it runs the job (the command is another process).
const (
	userJobID    protowire.Number = 1
	userJobEnded protowire.Number = 3
)

func encodeUserJob(userID string, ended ...string) []byte {
	b := protowire.AppendString(protowire.AppendTag(nil, userJobID, protowire.BytesType), userID)
	for _, id := range ended {
		b = protowire.AppendString(protowire.AppendTag(b, userJobEnded, protowire.BytesType), id)
	}
	return b
}

func decodeUserJob(payload []byte) (userID string, ended []string, err error) {
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", nil, protowire.ParseError(n)
		}
		payload = payload[n:]
		if (number == userJobID || number == userJobEnded) && kind == protowire.BytesType {
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", nil, protowire.ParseError(n)
			}
			if number == userJobID {
				userID = value
			} else {
				ended = append(ended, value)
			}
			payload = payload[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(number, kind, payload)
		if n < 0 {
			return "", nil, protowire.ParseError(n)
		}
		payload = payload[n:]
	}
	if userID == "" {
		return "", nil, errors.New("auth: the job names no account")
	}
	return userID, ended, nil
}

// recipient is an account a job mails, with what the email says to her.
type recipient struct {
	email, firstName string
	locale           i18n.Locale
	school           string
}

// readRecipient reads the account of a job; ok is false when it no longer exists.
func (s *Service) readRecipient(ctx context.Context, userID string) (recipient, bool, error) {
	var r recipient
	var locale string
	err := s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid`, userID).
		Scan(&r.email, &r.firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return r, false, jobs.Classify("database", err)
	}
	r.locale, r.school = i18n.Parse(locale), school.ShortName
	return r, true, nil
}

// sendSessionEnded is the handler of JobSessionEnded: the email "Ein Gerät wurde abgemeldet" (UJ-11.S1).
func (s *Service) sendSessionEnded(ctx context.Context, job jobs.Job) error {
	userID, _, err := decodeUserJob(job.Payload)
	if err != nil {
		s.log.Error("auth: a session-ended job cannot be read", "class", "payload")
		return nil
	}
	r, ok, err := s.readRecipient(ctx, userID)
	if err != nil || !ok {
		return err
	}
	params := map[string]string{"first_name": r.firstName, "school": r.school}
	return s.mailer.Send(ctx, notify.Message{
		To:      []string{r.email},
		Subject: i18n.T(r.locale, i18n.MailSessionEndedSubject, params),
		Text:    i18n.T(r.locale, i18n.MailSessionEndedBody, params),
	})
}

// ownScope is the SQL condition on a row of auth_sessions that keeps the session list and signing
// out to what the caller may touch, with param the placeholder of the caller's session ID: all the
// person's sessions, but for a demo session only itself. The demo visitors share a persona's
// account (REQ-TECH-QA-012): one visitor never sees or ends another visitor's session.
func ownScope(param string) string {
	return `(session_id = NULLIF(` + param + `, '')::uuid OR NOT EXISTS (
		SELECT 1 FROM auth_sessions c WHERE c.session_id = NULLIF(` + param + `, '')::uuid AND c.method = 'DEMO'))`
}
