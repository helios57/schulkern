// Package push is Web Push (slice 8A.5; REQ-CUST-COMM-012, REQ-TECH-RPC-009; ADR-12): a person switches it on for one device, and every notice
// that she gets by email at once reaches that device too, with the neutral topic of the emails and a link into the portal, never with a name. It
// is an addition: the email comes in any case, and nothing relies on a push.
//
// A subscription belongs to a person and a device. It ends when somebody signs out there or another one signs in, when the device is signed out
// from elsewhere, with the account, and 90 days after the last visit, but not when the session runs out: whoever uses the app once a month would
// otherwise never get one. So a push can arrive where nobody is signed in, and its text stays neutral for good.
//
// What a device asks the server to call is an address that comes from a browser: only the known push services are called (KnownService). They are
// somebody else's, so the pushes have a lane of their own (jobs.Runner.Lane), and a service that does not answer is left alone for a while.
package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// services are the push services of the browsers: a host, or with a leading dot every host below it.
var services = []string{
	"fcm.googleapis.com",         // Chrome, Edge on Android, Samsung Internet, Opera
	".push.services.mozilla.com", // Firefox
	".push.apple.com",            // Safari on macOS and home-screen apps on iOS and iPadOS
	".notify.windows.com",        // Edge on Windows
}

// KnownService reports whether an address belongs to the push service of a browser. Everything else is refused, so nobody makes the server
// call an address of her choice, in the school's own network or elsewhere.
func KnownService(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, s := range services {
		if host == s || (strings.HasPrefix(s, ".") && strings.HasSuffix(host, s)) {
			return true
		}
	}
	return false
}

// Options are the parts of the service.
type Options struct {
	Pool  *pgxpool.Pool
	Clock clock.Clock
	Log   *slog.Logger
	// Keys seal the signing key; without them there is no push.
	Keys *crypto.Keys
	// Notices render a notice for its reader and know whether she may still see it.
	Notices *notify.Reader
	// BaseURL is the address of the school's installation: the contact that a push service reads in the signature.
	BaseURL string
	// Off: a demo instance, whose personas the visitors share, has no push.
	Off bool
	// Allowed replaces KnownService in the test build, whose push service runs beside it.
	Allowed func(*url.URL) bool
}

// Service keeps the subscriptions and sends the pushes.
type Service struct {
	Options
	client *http.Client

	mu sync.Mutex
	// rests says until when a push service, by its host, is left alone.
	rests map[string]time.Time
}

// New returns the service.
func New(o Options) *Service {
	if o.Allowed == nil {
		o.Allowed = KnownService
	}
	return &Service{Options: o, rests: map[string]time.Time{}, client: &http.Client{
		// A push service never sends elsewhere, and an answer that does would lead past Allowed.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		// Pushes are rare: no connection to a push service stays open between them.
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true, ForceAttemptHTTP2: true},
	}}
}

// Errors of Subscribe.
var (
	// ErrOff: the installation has no push.
	ErrOff = errors.New("push: off")
	// ErrInvalid: what the browser sent is no subscription of a known push service.
	ErrInvalid = errors.New("push: not a subscription")
)

const keyField = "push_key"

// Sealed is the signing key of the installation, for the rotation of the field keys.
var Sealed = sealed.Column{Table: "push_keys", ID: "push_key_id", Column: "private_key_sealed", Field: keyField}

// Device is who asks: a person, the session she is signed in with, and the address the server knows for her browser ("" for none).
type Device struct{ UserID, SessionID, Endpoint string }

// State is what the switch of a device shows.
type State struct {
	// Public is the key to subscribe with; empty: there is no push here.
	Public []byte
	On     bool
	// Refused: the push service took nothing more for this device, so it was switched off.
	Refused bool
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// personal reports whether the session is one of a person's own device: a shared tablet gets no push.
func personal(ctx context.Context, db querier, sessionID string) (ok bool, err error) {
	err = db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM auth_sessions WHERE session_id = NULLIF($1, '')::uuid AND idle_minutes IS NULL)`, sessionID).Scan(&ok)
	return ok, err
}

// forgotten is the instant before which a device was last visited too long ago.
func (s *Service) forgotten() time.Time { return s.Clock.Now().Add(-notify.PushVisit) }

// State tells whether the device gets pushes.
func (s *Service) State(ctx context.Context, d Device) (st State, err error) {
	if s.Off || s.Keys == nil {
		return st, nil
	}
	if ok, err := personal(ctx, s.Pool, d.SessionID); err != nil || !ok {
		return st, err
	}
	if _, st.Public, err = s.signer(ctx); err != nil {
		return st, err
	}
	err = s.Pool.QueryRow(ctx, `
		SELECT coalesce(bool_or(p.refused_at IS NULL), false), coalesce(bool_or(p.refused_at IS NOT NULL), false)
		FROM push_subscriptions p JOIN auth_sessions a USING (session_id) WHERE p.endpoint = $1 AND a.user_id = $2::uuid AND p.seen_at > $3`,
		d.Endpoint, d.UserID, s.forgotten()).Scan(&st.On, &st.Refused)
	return st, err
}

// signer returns the key pair of the installation and makes it at the first need. Two first devices at once get the same one. A pair that the
// operator gave up (rotate-keys --lost or --leave-damaged) is replaced.
func (s *Service) signer(ctx context.Context) (*ecdsa.PrivateKey, []byte, error) {
	var id string
	var sealed, public []byte
	err := s.Pool.QueryRow(ctx, `SELECT push_key_id::text, private_key_sealed, public_key FROM push_keys`).Scan(&id, &sealed, &public)
	if errors.Is(err, pgx.ErrNoRows) {
		if err = s.makePair(ctx, s.Pool); err == nil {
			return s.signer(ctx)
		}
	}
	if err != nil {
		return nil, nil, err
	}
	raw, err := s.Keys.Open(sealed, crypto.AAD(id, keyField))
	if errors.Is(err, crypto.ErrGivenUp) {
		if err = s.replacePair(ctx, id); err == nil {
			return s.signer(ctx)
		}
	}
	if err != nil {
		return nil, nil, err
	}
	private, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	return private, public, err
}

// replacePair makes a new pair in place of one that was given up. A browser takes pushes only from the key it subscribed with, so every
// subscription goes with the old pair, and everybody switches push on again. Of two servers at once the second one finds the pair of the first.
func (s *Service) replacePair(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM push_keys WHERE push_key_id = $1::uuid`, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM push_subscriptions`); err != nil {
			return err
		}
		s.Log.Warn("push: the signing key was given up; there is a new one, and everybody switches push on again")
		return s.makePair(ctx, tx)
	})
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (s *Service) makePair(ctx context.Context, db execer) error {
	private, public, err := newPair()
	if err != nil {
		return err
	}
	id := uuid.New().String()
	sealed, err := s.Keys.Seal(private, crypto.AAD(id, keyField))
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO push_keys (push_key_id, private_key_sealed, public_key, created_at) VALUES ($1::uuid, $2, $3, $4) ON CONFLICT (the_only_one) DO NOTHING`,
		id, sealed, public, s.Clock.Now())
	return err
}

// Subscription is what the browser of a device hands out for the pushes to it.
type Subscription struct {
	Endpoint     string
	P256dh, Auth []byte
}

// check refuses what is no subscription of a browser to a known push service.
func (s *Service) check(sub Subscription) error {
	at, err := url.Parse(sub.Endpoint)
	if err != nil || len(sub.Endpoint) > 1000 || !s.Allowed(at) || len(sub.Auth) != 16 {
		return ErrInvalid
	}
	if _, err := ecdh.P256().NewPublicKey(sub.P256dh); err != nil {
		return ErrInvalid
	}
	return nil
}

// Subscribe switches the push on for the device. What it had before, under this session or at one of the two addresses, goes.
func (s *Service) Subscribe(ctx context.Context, d Device, sub Subscription) error {
	if s.Off || s.Keys == nil {
		return ErrOff
	}
	if err := s.check(sub); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if ok, err := personal(ctx, tx, d.SessionID); err != nil || !ok {
			return errors.Join(err, ErrOff)
		}
		return s.store(ctx, tx, d, sub)
	})
}

func (s *Service) store(ctx context.Context, tx pgx.Tx, d Device, sub Subscription) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM push_subscriptions p USING auth_sessions a WHERE a.session_id = p.session_id
		  AND (p.endpoint = $1 OR p.session_id = $2::uuid OR (p.endpoint = $3 AND a.user_id = $4::uuid) OR p.seen_at <= $5)`,
		sub.Endpoint, d.SessionID, d.Endpoint, d.UserID, s.forgotten()); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO push_subscriptions (session_id, endpoint, p256dh, auth, created_at, seen_at) VALUES ($1::uuid, $2, $3, $4, $5, $5)`,
		d.SessionID, sub.Endpoint, sub.P256dh, sub.Auth, s.Clock.Now())
	return err
}

// Unsubscribe switches the push off for the device.
func (s *Service) Unsubscribe(ctx context.Context, d Device) error {
	_, err := s.Pool.Exec(ctx, `
		DELETE FROM push_subscriptions p USING auth_sessions a
		WHERE a.session_id = p.session_id AND a.user_id = $1::uuid AND (p.session_id = $2::uuid OR p.endpoint = $3)`, d.UserID, d.SessionID, d.Endpoint)
	return err
}

// Renew is what the app says at every start on a device that has pushes: the address the server knows (d.Endpoint) and what the browser holds now,
// which may be another one, or nil when it holds none any more. The pushes go on under the session of today, and the address they go to is
// returned. They end here when the browser gave them up, and when they belong to somebody else: whoever signs in on a device ends those of the
// person before her.
func (s *Service) Renew(ctx context.Context, d Device, now *Subscription) (endpoint string, err error) {
	if s.Off || s.Keys == nil {
		return "", nil
	}
	if now != nil {
		if err := s.check(*now); err != nil {
			return "", err
		}
	}
	endpoint = d.Endpoint
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id, user string
		var refused, over bool
		err := tx.QueryRow(ctx, `
			SELECT p.subscription_id::text, a.user_id::text, p.refused_at IS NOT NULL, p.seen_at <= $2 FROM push_subscriptions p JOIN auth_sessions a USING (session_id)
			WHERE p.endpoint = $1 FOR UPDATE OF p`, d.Endpoint, s.forgotten()).Scan(&id, &user, &refused, &over)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if user == d.UserID && refused && !over {
			return nil // the switch says why, until she switches it on anew
		}
		ok, err := personal(ctx, tx, d.SessionID)
		if err != nil {
			return err
		}
		if ok && now != nil && user == d.UserID && !over {
			endpoint = now.Endpoint
			return s.store(ctx, tx, d, *now)
		}
		_, err = tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE subscription_id = $1::uuid`, id)
		return err
	})
	return endpoint, err
}

// Register gives the pushes that notify queues a lane of their own beside the job runner: no mail and no draw waits for a push service.
func (s *Service) Register(r *jobs.Runner) { r.Lane().Register(notify.JobPush, s.send) }

const (
	// sendLimit is how long one call of a push service may take.
	sendLimit = 10 * time.Second
	// keep is how long the push service keeps a push for a device that is off, and how long a push is tried: later it is no news.
	keep = 24 * time.Hour
	// rest is how long a push service that did not answer, or was busy, is left alone.
	rest = 5 * time.Minute
)

// resting returns until when the push service of an address is left alone; zero when it is not.
func (s *Service) resting(host string, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if until := s.rests[host]; until.After(now) {
		return until
	}
	delete(s.rests, host)
	return time.Time{}
}

// leave leaves a push service alone for a while, or for as long as it asks (at most a day), and returns until when.
func (s *Service) leave(host string, now time.Time, asked time.Duration) time.Time {
	until := now.Add(min(max(rest, asked), keep))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rests[host] = until
	return until
}

// retryAfter reads the header of that name: seconds or a date (RFC 9110 §10.2.3); zero without one.
func retryAfter(h http.Header, now time.Time) time.Duration {
	text := h.Get("Retry-After")
	if seconds, err := strconv.Atoi(text); err == nil {
		return time.Duration(min(max(seconds, 0), int(keep/time.Second))) * time.Second
	}
	if at, err := http.ParseTime(text); err == nil {
		return at.Sub(now)
	}
	return 0
}

// send is the handler of notify.JobPush: one notice to one device. Nothing goes out when the device was signed out, the account is not active,
// the person has read the notice meanwhile or may not see it any more.
func (s *Service) send(ctx context.Context, job jobs.Job) error {
	subscription, notice, err := notify.DecodePush(job.Payload)
	if err != nil {
		s.Log.Error("push: a job cannot be read", "class", "payload")
		return nil
	}
	if s.Off || s.Keys == nil {
		return nil
	}
	now := s.Clock.Now()
	// Before the subscription is read: it goes when the pair is replaced.
	private, public, err := s.signer(ctx)
	if err != nil {
		return jobs.Classify("push", err)
	}
	var sub Subscription
	var user, locale string
	var roles int32
	err = s.Pool.QueryRow(ctx, `
		SELECT p.endpoint, p.p256dh, p.auth, u.user_id::text, roles_at(u.user_id, u.roles, $3), u.preferred_locale
		FROM push_subscriptions p JOIN auth_sessions a USING (session_id) JOIN users u USING (user_id)
		WHERE p.subscription_id = $1::uuid AND u.status = 'ACTIVE' AND p.refused_at IS NULL AND p.seen_at > $2`, subscription, s.forgotten(), now).Scan(&sub.Endpoint, &sub.P256dh, &sub.Auth, &user, &roles, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	entry, ok, err := s.Notices.One(ctx, s.Pool, authz.Subject{UserID: user, Roles: authz.Role(roles)}, dayOf(now), i18n.Parse(locale), notice)
	if err != nil {
		return jobs.Classify("database", err)
	}
	if !ok || entry.Read || now.Sub(entry.CreatedAt) > keep {
		return nil
	}
	at, err := url.Parse(sub.Endpoint)
	if err != nil {
		return jobs.Classify("push", err)
	}
	if until := s.resting(at.Host, now); !until.IsZero() {
		return jobs.Later("push_service", until)
	}
	text, err := Text(i18n.Parse(locale), entry.Kind, entry.ID)
	if err != nil {
		return err
	}
	urgency := "normal"
	if notify.Urgent(entry.Kind) {
		urgency = "high" // RFC 8030, section 5.3
	}
	code, asked, err := s.call(ctx, at, sub, private, public, text, urgency, now)
	switch {
	case errors.Is(err, errCall):
		s.Log.Warn("push: a push service does not answer", "class", "push_service")
		return jobs.Later("push_service", s.leave(at.Host, now, 0))
	case err != nil:
		return jobs.Classify("push", err)
	case code == http.StatusNotFound || code == http.StatusGone:
		// The browser has given the subscription up; the other devices keep theirs.
		if _, err := s.Pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE subscription_id = $1::uuid AND endpoint = $2`, subscription, sub.Endpoint); err != nil {
			return jobs.Classify("database", err)
		}
	case code == http.StatusTooManyRequests || code >= 500:
		s.Log.Warn("push: a push service is busy", "class", "push_service", "status", code)
		return jobs.Later("push_service", s.leave(at.Host, now, asked))
	case code == http.StatusBadRequest || code == http.StatusUnauthorized || code == http.StatusForbidden:
		// It takes nothing for this subscription any more. The person reads it at the switch and can switch the push on anew.
		s.Log.Error("push: a push service refuses", "class", "push_service", "status", code)
		if _, err := s.Pool.Exec(ctx, `UPDATE push_subscriptions SET refused_at = $3 WHERE subscription_id = $1::uuid AND endpoint = $2`, subscription, sub.Endpoint, now); err != nil {
			return jobs.Classify("database", err)
		}
	case code < 200 || code > 299:
		// Trying again cannot help. The email went out.
		s.Log.Error("push: a push service refuses", "class", "push_service", "status", code)
	}
	return nil
}

// Text is what a device gets about a notice: the topic that the emails say too, never the one of the list, which can name a child, and where the
// notice stands. A device shows a notice once (tag), however often the push arrives.
func Text(l i18n.Locale, kind, id string) ([]byte, error) {
	topic, _ := notify.NeutralTopic(l, kind)
	return json.Marshal(struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		Tag   string `json:"tag"`
	}{topic, notify.NotificationsPath + "/" + id, id})
}

// errCall: the push service did not answer. It says no more, because a reason can name the address.
var errCall = errors.New("push: no answer")

// call hands a push to the push service of the device and returns its answer, with how long it asks to be left alone.
func (s *Service) call(ctx context.Context, at *url.URL, sub Subscription, private *ecdsa.PrivateKey, public, text []byte, urgency string, now time.Time) (code int, asked time.Duration, err error) {
	if !s.Allowed(at) {
		return http.StatusGone, 0, nil // a service that is not on the list any more
	}
	header, err1 := authorization(at, s.BaseURL, private, public, now)
	body, err2 := encrypt(text, sub.P256dh, sub.Auth)
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	req, err3 := http.NewRequestWithContext(ctx, http.MethodPost, at.String(), bytes.NewReader(body))
	if err := errors.Join(err1, err2, err3); err != nil {
		return 0, 0, err
	}
	for name, value := range map[string]string{"Authorization": header, "Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream",
		"TTL": strconv.Itoa(int(keep / time.Second)), "Urgency": urgency} {
		req.Header.Set(name, value)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return 0, 0, errCall
	}
	_ = res.Body.Close()
	return res.StatusCode, retryAfter(res.Header, now), nil
}

// dayOf is the calendar day of an instant at the school.
func dayOf(now time.Time) time.Time {
	z := now.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}
