package push_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Web Push against a push service of the test (REQ-TECH-RPC-009; UJ-04.E6).

const kind = "pushtest.answer"

// alarm is a kind that somebody has to act on now.
const alarm = "pushtest.alarm"

// device is a browser that subscribed: its keys, and what the push service took for it.
type device struct {
	key     *ecdh.PrivateKey
	auth    []byte
	sub     push.Subscription
	device  push.Device
	service *httptest.Server

	mu       sync.Mutex
	requests []*http.Request
	texts    []string
	answer   int
	after    string        // Retry-After
	silent   chan struct{} // set: no answer until it is closed
}

func (d *device) got() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string{}, d.texts...)
}

func (d *device) answers(code int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.answer = code
}

// ServeHTTP is the push service of the device's browser; each device has one of its own.
func (d *device) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	d.mu.Lock()
	text, err := d.open(body)
	if err != nil {
		text = err.Error()
	}
	d.requests, d.texts = append(d.requests, r), append(d.texts, text)
	answer, after, silent := d.answer, d.after, d.silent
	d.mu.Unlock()
	if silent != nil {
		select {
		case <-silent:
		case <-r.Context().Done():
		}
		return
	}
	if answer == http.StatusFound {
		rw.Header().Set("Location", d.service.URL+"/elsewhere")
	}
	if after != "" {
		rw.Header().Set("Retry-After", after)
	}
	rw.WriteHeader(answer)
}

// open reads a push the way a browser does (RFC 8291).
func (d *device) open(body []byte) (string, error) {
	if len(body) < 86 || body[20] != 65 {
		return "", errors.New("no header")
	}
	theirs, err := ecdh.P256().NewPublicKey(body[21:86])
	if err != nil {
		return "", err
	}
	shared, err := d.key.ECDH(theirs)
	if err != nil {
		return "", err
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		k, _ := hkdf.Key(sha256.New, secret, salt, info, n)
		return k
	}
	secret := derive(shared, d.auth, "WebPush: info\x00"+string(d.key.PublicKey().Bytes())+string(body[21:86]), 32)
	block, _ := aes.NewCipher(derive(secret, body[:16], "Content-Encoding: aes128gcm\x00", 16))
	aead, _ := cipher.NewGCM(block)
	plain, err := aead.Open(nil, derive(secret, body[:16], "Content-Encoding: nonce\x00", 12), body[86:], nil)
	if err != nil || len(plain) == 0 || plain[len(plain)-1] != 2 {
		return "", errors.Join(err, errors.New("not the last record"))
	}
	return string(plain[:len(plain)-1]), nil
}

type world struct {
	t       *testing.T
	pool    *pgxpool.Pool
	clock   *clocktest.FakeClock
	runner  *jobs.Runner
	push    *push.Service
	mirjam  string
	options push.Options

	mu    sync.Mutex
	hosts map[string]bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart()), hosts: map[string]bool{}}
	registry := notify.NewRegistry()
	for _, k := range []string{kind, alarm} {
		registry.Register(k, notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, _ notify.View) notify.Text {
			return notify.Text{Topic: "Leo · " + i18n.T(l, i18n.NoticeTopicMessage, nil), What: "Neue Nachricht zu Leo."}
		}})
		notify.RegisterTopic(k, i18n.NoticeTopicMessage)
	}
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	w.options = push.Options{Pool: w.pool, Clock: w.clock, Log: log, Keys: keys, Notices: notify.NewReader(registry), BaseURL: "https://schule.example.ch",
		Allowed: func(u *url.URL) bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.hosts[u.Host]
		}}
	w.push = push.New(w.options)
	w.runner = jobs.NewRunner(w.pool, w.clock, log)
	w.push.Register(w.runner)
	w.runner.Register(notify.JobNoticeEmail, func(context.Context, jobs.Job) error { return nil })
	w.runner.Register(notify.JobDigestEmail, func(context.Context, jobs.Job) error { return nil })
	w.mirjam = w.one(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)
	return w
}

func (w *world) one(sql string, args ...any) (s string) {
	w.t.Helper()
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

// session signs Mirjam in on another device.
func (w *world) session() string { return w.sessionOf(w.mirjam) }

func (w *world) sessionOf(user string) string {
	now := w.clock.Now()
	secret := func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }
	return w.one(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
		VALUES ($1::uuid, $2, $3, $4, $5, 1, 'MAGIC_LINK', $6, $6) RETURNING session_id::text`, user, secret(), now.Add(15*time.Minute), secret(), now.AddDate(0, 0, 7), now)
}

// browser is one that may subscribe, with a push service of its own.
func (w *world) browser() *device {
	w.t.Helper()
	pair, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		w.t.Fatal(err)
	}
	d := &device{key: pair, auth: []byte("sixteen bytes ok"), answer: http.StatusCreated}
	d.service = httptest.NewServer(d)
	w.t.Cleanup(d.service.Close)
	at, _ := url.Parse(d.service.URL)
	w.mu.Lock()
	w.hosts[at.Host] = true
	w.mu.Unlock()
	d.sub = push.Subscription{Endpoint: d.service.URL + "/device", P256dh: pair.PublicKey().Bytes(), Auth: d.auth}
	return d
}

// subscribes switches the push on in a session of Mirjam.
func (w *world) subscribes(session string) *device {
	w.t.Helper()
	d := w.browser()
	d.device = push.Device{UserID: w.mirjam, SessionID: session, Endpoint: d.sub.Endpoint}
	if err := w.push.Subscribe(context.Background(), d.device, d.sub); err != nil {
		w.t.Fatal(err)
	}
	return d
}

// state is what the switch of a device shows.
func (w *world) state(d push.Device) string {
	w.t.Helper()
	st, err := w.push.State(context.Background(), d)
	switch {
	case err != nil:
		w.t.Fatal(err)
	case len(st.Public) == 0:
		return "none"
	case st.Refused:
		return "refused"
	case st.On:
		return "on"
	}
	return "off"
}

func (w *world) wantState(what string, d push.Device, want string) {
	w.t.Helper()
	if got := w.state(d); got != want {
		w.t.Errorf("%s: %s, want %s", what, got, want)
	}
}

// tells writes n notices about Leo to Mirjam in one change, and runs what is due.
func (w *world) tells(n int) {
	w.t.Helper()
	w.enqueues(n)
	w.run()
}

// enqueues writes the notices; their jobs wait.
func (w *world) enqueues(n int) {
	w.t.Helper()
	ctx := context.Background()
	leo := w.one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	if err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		b := notify.NewBatch("", w.clock.Now())
		for range n {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: leo}, w.mirjam); err != nil {
				return err
			}
		}
		return b.Close(ctx, tx)
	}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) run() {
	w.t.Helper()
	if _, err := w.runner.RunDue(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) count(what string, d *device, want int) {
	w.t.Helper()
	if got := d.got(); len(got) != want {
		w.t.Errorf("%s: %d pushes, want %d: %v", what, len(got), want, got)
	}
}

func (w *world) subscriptions() string {
	return w.one(`SELECT count(*)::text FROM push_subscriptions`)
}

// UJ-04.S11: one device gets the neutral topic and a link, signed for its push service, and another one of hers gets nothing. The topic of her
// list names the child; the push never does.
func TestPush_oneDevice(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	phone, desktop := w.session(), push.Device{UserID: w.mirjam, SessionID: w.session()}
	w.wantState("before", push.Device{UserID: w.mirjam, SessionID: phone}, "off")
	if w.one(`SELECT (position(public_key in private_key_sealed) = 0 AND octet_length(private_key_sealed) > 46)::text FROM push_keys`) != "true" {
		t.Error("the signing key is not sealed")
	}
	d := w.subscribes(phone)
	w.wantState("the phone", d.device, "on")
	w.wantState("the desktop", desktop, "off")
	w.tells(2)
	w.count("two notices of one change", d, 1)
	id := w.one(`SELECT notification_id::text FROM notifications WHERE user_id = $1::uuid ORDER BY notification_id LIMIT 1`, w.mirjam)
	if got := d.got()[0]; got != `{"title":"Neue Nachricht","url":"/notifications/`+id+`","tag":"`+id+`"}` {
		t.Errorf("what the phone reads: %s", got)
	}
	r := d.requests[0]
	if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") != "86400" || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") {
		t.Errorf("the headers: %v", r.Header)
	}
	if got := r.Header.Get("Urgency"); got != "normal" {
		t.Errorf("a letter is %s", got)
	}
	if err := w.push.Unsubscribe(ctx, d.device); err != nil {
		t.Fatal(err)
	}
	w.wantState("switched off", d.device, "off")
	w.tells(1)
	w.count("switched off", d, 1)
}

// REQ-CUST-COMM-011: whoever chose a summary or the portal for a topic gets no push about it, at once or in the evening.
func TestPush_followsTheChoice(t *testing.T) {
	w := newWorld(t)
	d := w.subscribes(w.session())
	for _, choice := range []string{"DAILY", "PORTAL"} {
		w.exec(`INSERT INTO notification_preferences (user_id, category, choice, updated_at) VALUES ($1::uuid, 'pushtest', $2, $3)
			ON CONFLICT (user_id, category) DO UPDATE SET choice = EXCLUDED.choice`, w.mirjam, choice, w.clock.Now())
		w.tells(1)
		w.count(choice, d, 0)
	}
	w.clock.Advance(12 * time.Hour)
	w.run()
	w.count("in the evening", d, 0)
	w.exec(`UPDATE notification_preferences SET choice = 'IMMEDIATE' WHERE user_id = $1::uuid`, w.mirjam)
	w.tells(1)
	w.count("at once", d, 1)
}

// UJ-04.E6: a browser that gave its subscription up is forgotten and asked no more; the others go on. A push service that is busy is asked again.
//
// @UJ-04.E6
func TestPush_theServiceAnswers(t *testing.T) {
	w := newWorld(t)
	gone, busy, wrong, lost := w.subscribes(w.session()), w.subscribes(w.session()), w.subscribes(w.session()), w.subscribes(w.session())
	barred := w.subscribes(w.session())
	barred.answers(http.StatusForbidden)
	gone.answers(http.StatusGone)
	busy.answers(http.StatusServiceUnavailable)
	wrong.answers(http.StatusFound)
	lost.answers(http.StatusNotFound)
	w.tells(1)
	if w.subscriptions() != "3" {
		t.Errorf("%s subscriptions left", w.subscriptions())
	}
	w.wantState("403, at the switch", barred.device, "refused")
	w.count("410", gone, 1)
	w.count("503", busy, 1)
	w.count("a service that sends elsewhere is not followed", wrong, 1)
	busy.answers(http.StatusCreated)
	w.clock.Advance(time.Hour)
	w.run()
	w.count("410, later", gone, 1)
	w.count("404, later", lost, 1)
	w.count("503, later", busy, 2)
	w.count("another refusal is not tried again", wrong, 1)
}

// A push service that is busy or silent is left alone for some minutes, or for as long as it asks; what comes meanwhile waits, and the other push
// services go on. After a day nothing is tried any more: it is no news.
func TestPush_aServiceIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	busy, other := w.subscribes(w.session()), w.subscribes(w.session())
	step := func(what string, minutes time.Duration, want int) {
		t.Helper()
		w.clock.Advance(minutes * time.Minute)
		w.run()
		w.count(what, busy, want)
	}
	busy.answers(http.StatusServiceUnavailable)
	w.tells(1)
	w.tells(1)
	w.count("the second push does not call it", busy, 1)
	w.count("the other service gets both", other, 2)
	step("after four minutes", 4, 1)
	step("after five minutes one asks, and the other one waits again", 1, 2)
	busy.after = "1800"
	step("it asks for half an hour", 5, 3)
	step("which is not over", 29, 3)
	busy.after = w.clock.Now().Add(61 * time.Minute).UTC().Format(http.TimeFormat)
	step("then it names an hour", 1, 4)
	busy.answers(http.StatusCreated)
	step("before it", 59, 4)
	step("then both arrive", 2, 6)

	// Off the network altogether: the job says no address, and the push is tried for a day.
	busy.service.Close()
	w.tells(1)
	if soon := w.one(`SELECT count(*)::text FROM background_jobs WHERE kind = 'notify.push' AND status = 'QUEUED' AND run_at < $1`, w.clock.Now().Add(5*time.Minute)); soon != "0" {
		t.Error("a service that does not answer is called again before five minutes")
	}
	if failed := w.one(`SELECT string_agg(DISTINCT last_error || ' ' || attempts, ', ') FROM background_jobs WHERE kind = 'notify.push' AND status = 'QUEUED'`); failed != "push_service 0" {
		t.Errorf("a call that failed says %q, and never the address", failed)
	}
	for range 12 {
		w.clock.Advance(2 * time.Hour)
		w.run()
	}
	if left := w.one(`SELECT count(*)::text FROM background_jobs WHERE kind = 'notify.push' AND status = 'QUEUED'`); left != "1" {
		t.Errorf("%s pushes are tried within the day, want the one", left)
	}
	w.clock.Advance(time.Hour)
	w.run()
	if left := w.one(`SELECT count(*) FILTER (WHERE status = 'QUEUED') || ' ' || count(*) FILTER (WHERE status = 'DEAD') FROM background_jobs WHERE kind = 'notify.push'`); left != "0 0" {
		t.Errorf("pushes of yesterday, still tried and dead: %s", left)
	}
}

// A push service that takes the call and never answers holds up nobody else: a sign-in link goes out meanwhile.
func TestPush_aSilentServiceDelaysNoMail(t *testing.T) {
	w := newWorld(t)
	d := w.subscribes(w.session())
	d.silent = make(chan struct{})
	mailed := make(chan struct{})
	w.runner.Register("test.sign_in_link", func(context.Context, jobs.Job) error { close(mailed); return nil })
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { defer close(over); <-w.runner.Start(ctx) }()
	defer func() { stop(); <-over }()
	w.enqueues(1)
	w.runner.Wake()
	testfx.Eventually(t, "the push service has the call", func() bool { return len(d.got()) == 1 })
	if err := jobs.Enqueue(ctx, w.pool, w.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: "test.sign_in_link"}); err != nil {
		t.Fatal(err)
	}
	w.runner.Wake()
	select {
	case <-mailed:
	case <-over:
		t.Fatal("the runner ended")
	}
	// The call is still open: nobody has answered it.
	if left := w.one(`SELECT status FROM background_jobs WHERE kind = 'notify.push'`); left != "RUNNING" {
		t.Errorf("the push is %s", left)
	}
	close(d.silent)
}

// Whatever ends the device or the right ends the push: signing out, a lock, a link that is gone, a notice she read on another device. Nothing is
// sent for it, also when it ends between the change and the job. A session that runs out ends nothing, a device nobody visits for 90 days does.
func TestPush_ends(t *testing.T) {
	ctx := context.Background()
	for what, c := range map[string]struct {
		end  func(w *world, d *device)
		want int
	}{
		"she signs out": {func(w *world, d *device) {
			w.exec(`DELETE FROM auth_sessions WHERE session_id = $1::uuid`, d.device.SessionID)
		}, 0},
		"the session runs out": {func(w *world, d *device) {
			w.exec(`UPDATE auth_sessions SET refresh_expires_at = $2 WHERE session_id = $1::uuid`, d.device.SessionID, w.clock.Now())
		}, 1},
		"the account is locked": {func(w *world, _ *device) {
			w.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, w.mirjam)
		}, 0},
		"she is no guardian now": {func(w *world, _ *device) {
			w.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), $1::date) WHERE valid_period @> $1::date`, w.clock.Now().Format(time.DateOnly))
		}, 0},
		"she has read it":     {func(w *world, _ *device) { w.exec(`UPDATE notifications SET read_at = created_at`) }, 0},
		"she switches it off": {func(w *world, d *device) { _ = w.push.Unsubscribe(ctx, d.device) }, 0},
		"she was last there 90 days ago": {func(w *world, _ *device) {
			w.exec(`UPDATE push_subscriptions SET seen_at = $1::timestamptz - interval '90 days'`, w.clock.Now())
		}, 0},
	} {
		t.Run(what, func(t *testing.T) {
			w := newWorld(t)
			d := w.subscribes(w.session())
			w.enqueues(1)
			c.end(w, d)
			w.clock.Advance(time.Hour)
			w.run()
			w.count(what, d, c.want)
		})
	}
}

// Whoever uses the app less often than her session lasts still gets every push, and the app carries it on at its start.
func TestPush_renew(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	d := w.subscribes(w.session())
	renew := func(what string, who push.Device, now *push.Subscription, state string) string {
		t.Helper()
		at, err := w.push.Renew(ctx, who, now)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		who.Endpoint = at
		w.wantState(what, who, state)
		return at
	}
	// The session has run out, and she signs in elsewhere: that sweeps her dead sessions, but not this one.
	w.exec(`UPDATE auth_sessions SET refresh_expires_at = $1`, w.clock.Now())
	w.clock.Advance(20 * 24 * time.Hour)
	w.tells(1)
	w.count("three weeks later", d, 1)
	later := push.Device{UserID: w.mirjam, SessionID: w.session(), Endpoint: d.sub.Endpoint}
	renew("the same browser in a new session", later, &d.sub, "on")
	if on := w.one(`SELECT session_id::text FROM push_subscriptions`); on != later.SessionID {
		t.Error("the pushes stay with the dead session")
	}
	// The browser changed its address.
	next := w.browser()
	if at := renew("a new address", later, &next.sub, "on"); at != next.sub.Endpoint {
		t.Errorf("the address is %s", at)
	}
	w.tells(1)
	w.count("the old address", d, 1)
	w.count("the new address", next, 1)
	later.Endpoint = next.sub.Endpoint
	// 80 days later twice: each visit counts anew.
	for range 2 {
		w.clock.Advance(80 * 24 * time.Hour)
		renew("a visit", later, &next.sub, "on")
	}
	// An address nobody knows, and one that is none.
	renew("an unknown address", push.Device{UserID: w.mirjam, SessionID: later.SessionID, Endpoint: d.sub.Endpoint}, &d.sub, "off")
	if _, err := w.push.Renew(ctx, later, &push.Subscription{Endpoint: "http://10.0.0.1/"}); !errors.Is(err, push.ErrInvalid) {
		t.Errorf("an address in the local network: %v", err)
	}
	renew("the browser gave it up", later, nil, "off")
	if w.subscriptions() != "0" {
		t.Error("it is kept")
	}
	// Somebody else signs in on the device.
	d = w.subscribes(later.SessionID)
	sandra := w.one(`SELECT user_id::text FROM users WHERE email = 'sandra@example.ch'`)
	other := push.Device{UserID: sandra, SessionID: w.sessionOf(sandra), Endpoint: d.sub.Endpoint}
	w.wantState("she reads no switch of the one before her", other, "off")
	renew("somebody else", other, &d.sub, "off")
	w.wantState("the one before her", d.device, "off")
	w.tells(1)
	w.count("somebody else holds the device", d, 0)
	// After 90 days without a visit it is over, also when she comes back.
	d = w.subscribes(later.SessionID)
	w.clock.Advance(90 * 24 * time.Hour)
	renew("after 90 days", d.device, &d.sub, "off")
}

// A push service that takes nothing for a subscription any more ends it, and the switch says why until she switches it on anew.
func TestPush_refused(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden} {
		w := newWorld(t)
		d := w.subscribes(w.session())
		d.answers(code)
		w.tells(1)
		w.tells(1)
		w.count("once", d, 1)
		w.wantState("the switch", d.device, "refused")
		if _, err := w.push.Renew(context.Background(), d.device, &d.sub); err != nil {
			t.Fatal(err)
		}
		w.wantState("after another start", d.device, "refused")
		again := w.subscribes(d.device.SessionID)
		w.wantState("on anew", again.device, "on")
		w.wantState("the old address", d.device, "off")
	}
}

// A tablet of the school that several people share gets none.
func TestPush_sharedTablet(t *testing.T) {
	w := newWorld(t)
	d := w.subscribes(w.session())
	w.exec(`UPDATE auth_sessions SET idle_minutes = 5 WHERE session_id = $1::uuid`, d.device.SessionID)
	w.wantState("the switch", d.device, "none")
	if err := w.push.Subscribe(context.Background(), d.device, d.sub); !errors.Is(err, push.ErrOff) {
		t.Errorf("switching it on: %v", err)
	}
	if _, err := w.push.Renew(context.Background(), d.device, &d.sub); err != nil || w.subscriptions() != "0" {
		t.Errorf("at the next start: %v, %s left", err, w.subscriptions())
	}
}

// What a browser sends is checked: only a key that is one, and only an address of a push service (no address inside the school's network).
func TestPush_subscriptions(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	d := w.subscribes(w.session())
	mine, other, good := d.device, push.Device{UserID: w.mirjam, SessionID: w.session()}, d.sub
	strict := w.options
	strict.Allowed = nil
	real := push.New(strict)
	for what, c := range map[string]struct {
		s   *push.Service
		sub push.Subscription
	}{
		"an address of the local network": {real, good},
		"the metadata of a cloud":         {real, push.Subscription{Endpoint: "http://169.254.169.254/latest/meta-data", P256dh: good.P256dh, Auth: good.Auth}},
		"no address":                      {w.push, push.Subscription{Endpoint: "://", P256dh: good.P256dh, Auth: good.Auth}},
		"a very long address":             {w.push, push.Subscription{Endpoint: good.Endpoint + strings.Repeat("x", 1000), P256dh: good.P256dh, Auth: good.Auth}},
		"no key":                          {w.push, push.Subscription{Endpoint: good.Endpoint, P256dh: make([]byte, 65), Auth: good.Auth}},
		"no secret":                       {w.push, push.Subscription{Endpoint: good.Endpoint, P256dh: good.P256dh}},
	} {
		if err := c.s.Subscribe(ctx, mine, c.sub); !errors.Is(err, push.ErrInvalid) {
			t.Errorf("%s: %v", what, err)
		}
	}
	// The same browser in a new session, and a session with a new subscription: one each.
	if err := w.push.Subscribe(ctx, other, good); err != nil {
		t.Fatal(err)
	}
	w.subscribes(other.SessionID)
	if w.subscriptions() != "1" {
		t.Errorf("%s subscriptions", w.subscriptions())
	}
	// A service that is no longer on the list is not called, and the subscription goes.
	w.push = real
	w.runner = jobs.NewRunner(w.pool, w.clock, w.options.Log)
	real.Register(w.runner)
	w.tells(1)
	if w.subscriptions() != "0" {
		t.Error("the subscription of an unknown service stays")
	}
	for what, change := range map[string]func(*push.Options){"without field keys": func(o *push.Options) { o.Keys = nil }, "on the demo": func(o *push.Options) { o.Off = true }} {
		o := w.options
		change(&o)
		off := push.New(o)
		if st, err := off.State(ctx, mine); len(st.Public) != 0 || st.On || err != nil {
			t.Errorf("%s: %v %v", what, st, err)
		}
		if at, err := off.Renew(ctx, mine, &good); at != "" || err != nil {
			t.Errorf("%s: %q %v", what, at, err)
		}
		if err := off.Subscribe(ctx, mine, good); !errors.Is(err, push.ErrOff) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// Two first devices at once get the same key, and one that can no longer be opened is an error and not a second key.
func TestPush_oneKeyForAll(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	device := push.Device{UserID: w.mirjam, SessionID: w.session()}
	keys := make([]string, 6)
	var all sync.WaitGroup
	for i := range keys {
		all.Go(func() {
			st, err := w.push.State(ctx, device)
			if err != nil {
				t.Error(err)
			}
			keys[i] = string(st.Public)
		})
	}
	all.Wait()
	for _, k := range keys {
		if k != keys[0] || len(k) != 65 {
			t.Fatal("two keys")
		}
	}
	o := w.options
	o.Keys, _ = crypto.ParseKeys(crypto.NewKeySpec())
	if _, err := push.New(o).State(ctx, device); !errors.Is(err, crypto.ErrOpen) {
		t.Errorf("under another field key: %v", err)
	}
}

// After `rotate-keys --lost` or `--leave-damaged` the signing key never opens again: there is a new one, the same for two servers that find it at
// once, the subscriptions to the old one are gone, and whoever switches push on again gets hers.
func TestPush_theKeyWasGivenUp(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	d := w.subscribes(w.session())
	old, err := w.push.State(ctx, d.device)
	if err != nil {
		t.Fatal(err)
	}
	w.enqueues(1)
	var sealed []byte
	if err := w.pool.QueryRow(ctx, `SELECT private_key_sealed FROM push_keys`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE push_keys SET private_key_sealed = $1`, crypto.GiveUp(sealed))
	servers := []*push.Service{w.push, push.New(w.options)}
	publics := make([]string, 8)
	var all sync.WaitGroup
	for i := range publics {
		all.Go(func() {
			st, err := servers[i%2].State(ctx, d.device)
			if err != nil || st.On {
				t.Errorf("the switch: %v %v", st, err)
			}
			publics[i] = string(st.Public)
		})
	}
	all.Wait()
	for _, key := range publics {
		if key != publics[0] || len(key) != 65 || key == string(old.Public) {
			t.Fatal("not one new key")
		}
	}
	if w.subscriptions() != "0" {
		t.Errorf("%s subscriptions to the old key", w.subscriptions())
	}
	w.run()
	w.count("the push that waited", d, 0)
	if left := w.one(`SELECT count(*)::text FROM background_jobs WHERE kind = 'notify.push' AND status <> 'DONE'`); left != "0" {
		t.Errorf("%s jobs are still tried", left)
	}
	again := w.subscribes(d.device.SessionID)
	w.tells(1)
	w.count("on again", again, 1)

	// The job can be the first to find it.
	w.enqueues(1)
	w.exec(`UPDATE push_keys SET private_key_sealed = $1`, crypto.GiveUp(sealed))
	w.run()
	w.count("the job finds it", again, 1)
	w.wantState("afterwards", again.device, "off")
}

// Without a database nothing is switched and nothing is sent, and the job is tried again.
func TestPush_withoutADatabase(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	d := w.subscribes(w.session())
	var payload []byte
	w.enqueues(1)
	if err := w.pool.QueryRow(ctx, `SELECT payload FROM background_jobs WHERE kind = 'notify.push'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if err := w.push.Send(ctx, jobs.Job{Payload: []byte{0xff}}); err != nil {
		t.Errorf("a job that cannot be read is over: %v", err)
	}
	off := w.options
	off.Off = true
	if err := push.New(off).Send(ctx, jobs.Job{Payload: payload}); err != nil {
		t.Errorf("a job from before the push was off: %v", err)
	}
	w.wantState("the installation has its key", d.device, "on")
	other := w.options
	other.Keys, _ = crypto.ParseKeys(crypto.NewKeySpec())
	if err := push.New(other).Send(ctx, jobs.Job{Payload: payload}); !errors.Is(err, crypto.ErrOpen) {
		t.Errorf("a signing key that cannot be opened: %v", err)
	}
	w.count("neither", d, 0)
	w.pool.Close()
	_, err1 := w.push.State(ctx, d.device)
	_, err2 := w.push.Renew(ctx, d.device, &d.sub)
	for what, err := range map[string]error{"the switch": err1, "the start of the app": err2, "on": w.push.Subscribe(ctx, d.device, d.sub), "off": w.push.Unsubscribe(ctx, d.device),
		"a push": w.push.Send(ctx, jobs.Job{Payload: payload})} {
		if err == nil || errors.Is(err, push.ErrOff) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// A teacher whose role ended yesterday gets no push about a student any more, before the job of the day has run (roles_at).
func TestPush_afterTheLastDayOfTheRole(t *testing.T) {
	w := newWorld(t)
	w.mirjam = w.one(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`) // the reader of this world
	d := w.subscribes(w.session())
	w.tells(1)
	w.count("while he teaches", d, 1)
	w.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, 4, '2027-01-10', $2)`, w.mirjam, w.clock.Now())
	w.tells(1)
	w.count("after his last day", d, 1)
}

// The push about a missing child, or another kind that somebody has to act on now, does not wait until the phone wakes up; what it says stays neutral.
func TestPush_urgent(t *testing.T) {
	w := newWorld(t)
	notify.RegisterUrgent(alarm)
	d := w.subscribes(w.session())
	leo := w.one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	if err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
		b := notify.NewBatch("", w.clock.Now())
		if _, err := b.Add(context.Background(), tx, notify.Notice{Kind: alarm, SubjectKind: notify.SubjectStudent, SubjectID: leo}, w.mirjam); err != nil {
			return err
		}
		return b.Close(context.Background(), tx)
	}); err != nil {
		t.Fatal(err)
	}
	w.run()
	w.count("an alarm", d, 1)
	if got := d.requests[0].Header.Get("Urgency"); got != "high" || strings.Contains(d.got()[0], "Leo") {
		t.Errorf("an alarm is %s: %s", got, d.got()[0])
	}
}
