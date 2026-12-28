//go:build e2e

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// harness is a server of the test build in the process of the test, with its clone, its clock and the people who sign in to it. The tests of this package
// and the leak tests, which stand in a package of their own (leaks), start it.
type harness struct {
	t     *testing.T
	ready ready
	done  chan error
	// held is the one connection of the test's own statements; mu serves them one after another.
	mu   sync.Mutex
	held *pgx.Conn
	// sockets are those of the RPC clients (rpcAs).
	sockets []*testfx.Socket
	// secrets are the authenticator apps of the people signed in by fullSession, by address.
	secrets map[string]string
}

func methodDesc(t *testing.T, fullMethod string) protoreflect.MethodDescriptor {
	t.Helper()
	service, method, _ := strings.Cut(strings.TrimPrefix(fullMethod, "/"), "/")
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service))
	if err != nil {
		t.Fatalf("%s: %v", fullMethod, err)
	}
	md := d.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(method))
	if md == nil {
		t.Fatalf("%s: no such method", fullMethod)
	}
	return md
}

// userID reads a seeded person's account ID from the clone.
func (h *harness) userID(p seed.Person) string {
	h.t.Helper()
	var id string
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		return conn.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id)
	}); err != nil {
		h.t.Fatal(err)
	}
	return id
}

// apiHarness is socketHarness with the given features on.
func apiHarness(t *testing.T, features string) *harness {
	t.Helper()
	smtpAddr := os.Getenv(testfx.EnvSMTPAddr)
	if smtpAddr == "" || os.Getenv(testfx.EnvMailpitURL) == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	h := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr, "SCHULKERN_FEATURES": features})
	t.Cleanup(h.stop)
	return h
}

func zurich(y int, m time.Month, d, hour int) time.Time {
	return time.Date(y, m, d, hour, 0, 0, 0, clock.Zurich)
}

// count runs a count in the server's clone.
func (h *harness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error { return conn.QueryRow(ctx, sql, args...).Scan(&n) }); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (h *harness) quiesce() {
	h.t.Helper()
	if code, _ := h.call("POST", "/quiesce", ""); code != http.StatusNoContent {
		h.t.Fatalf("/quiesce: %d", code)
	}
}

// setClock sets the server's clock to a wall-clock time in Zurich.
func (h *harness) setClock(t time.Time) {
	h.t.Helper()
	if code, body := h.call("POST", "/clock", `{"set":"`+t.UTC().Format(time.RFC3339)+`"}`); code != http.StatusOK {
		h.t.Fatalf("/clock: %d %s", code, body)
	}
}

// exec runs a statement in the server's clone (test setup that no RPC offers: the draw seed).
func (h *harness) exec(sql string, args ...any) {
	h.t.Helper()
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error { _, err := conn.Exec(ctx, sql, args...); return err }); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
}

// text reads one value of the server's clone.
func (h *harness) text(sql string, args ...any) string {
	h.t.Helper()
	var out *string
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error { return conn.QueryRow(ctx, sql, args...).Scan(&out) }); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	if out == nil {
		return ""
	}
	return *out
}

// rpcAs opens the app's socket as a signed-in person, the way the browser does (staff with their
// second factor).
func (h *harness) rpcAs(p seed.Person) *testfx.RPC {
	h.t.Helper()
	cookies := h.fullSession(p)
	_, ticket := h.ticket(cookies)
	socket := h.upgrade(h.ready.URL, ticket)
	if socket.Status != http.StatusSwitchingProtocols {
		h.t.Fatalf("upgrade: %d", socket.Status)
	}
	h.sockets = append(h.sockets, socket)
	return testfx.NewRPC(h.t, socket)
}

func (h *harness) call(method, path, body string) (int, string) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.ready.Control+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.ready.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(bytes.TrimSpace(b))
}

func startHarness(t *testing.T, extra map[string]string) *harness {
	t.Helper()
	env := map[string]string{"SCHULKERN_ENV": "development", testfx.EnvMailpitURL: os.Getenv(testfx.EnvMailpitURL), "SCHULKERN_E2E_FIELD_KEYS": fieldKeys}
	for k, v := range extra {
		env[k] = v
	}

	out, in := io.Pipe()
	h := &harness{t: t, done: make(chan error, 1)}
	go func() {
		h.done <- run(context.Background(), func(k string) string { return env[k] }, in)
		in.Close()
	}()
	line, err := bufio.NewReader(out).ReadBytes('\n')
	if err != nil {
		t.Fatalf("no ready line: %v (run: %v)", err, <-h.done)
	}
	if err := json.Unmarshal(line, &h.ready); err != nil {
		t.Fatalf("ready line %q: %v", line, err)
	}
	return h
}

// letGo closes the connection: a clone that is saved as a template must have none.
func (h *harness) letGo() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held != nil {
		_ = h.held.Close(context.Background())
		h.held = nil
	}
}

// onClone runs a statement of the test on the server's clone.
func (h *harness) onClone(do func(ctx context.Context, conn *pgx.Conn) error) error {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	ctx := context.Background()
	if h.held == nil {
		admin, err := testfx.AdminConfig()
		if err != nil {
			h.t.Fatal(err)
		}
		cfg := admin.Copy()
		cfg.Database = h.ready.Database
		if h.held, err = pgx.ConnectConfig(ctx, cfg); err != nil {
			h.t.Fatal(err)
		}
		h.t.Cleanup(h.letGo)
	}
	return do(ctx, h.held)
}

// save ends the server, which keeps its database as a template (SCHULKERN_E2E_SAVE_AS). Everything of the test's own is closed before: the server would
// wait for the sockets, and a database with a connection cannot become a template.
func (h *harness) save() {
	h.t.Helper()
	h.letGo()
	for _, s := range h.sockets {
		s.Close()
	}
	http.DefaultClient.CloseIdleConnections()
	if code, _ := h.call("POST", "/shutdown", ""); code != http.StatusAccepted {
		h.t.Fatalf("/shutdown: %d", code)
	}
	if err := <-h.done; err != nil {
		h.t.Fatal(err)
	}
}

// stop ends the server at the end of its test. A connection that a client opened and never used is closed first: net/http waits five seconds before it
// counts one as idle.
func (h *harness) stop() {
	http.DefaultClient.CloseIdleConnections()
	h.call("POST", "/shutdown", "")
	<-h.done
}

// osStudent is the first OS student of the roster with an account of her own.
func osStudent(t *testing.T) seed.Person {
	t.Helper()
	for _, p := range seed.Pupils {
		if p.Persona == "" && p.Status == auth.StatusActive && p.Email() != "" {
			return seed.Person{Email: p.Email(), FirstName: p.FirstName, LastName: p.LastName, Roles: authz.RoleStudentOS}
		}
	}
	t.Fatal("no OS student with an account in the roster")
	return seed.Person{}
}

// epochsHarness starts the test build with the epochs feature and the shared Mailpit.
func epochsHarness(t *testing.T) *harness {
	t.Helper()
	smtpAddr := os.Getenv(testfx.EnvSMTPAddr)
	if smtpAddr == "" || os.Getenv(testfx.EnvMailpitURL) == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	h := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr, "SCHULKERN_FEATURES": "epochs"})
	t.Cleanup(h.stop)
	return h
}

// keepApp remembers the app a person has just set up on this server.
func (h *harness) keepApp(p seed.Person, a *phoneApp) {
	secret := h.secrets[p.Email]
	if secret == "" {
		return
	}
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		return conn.QueryRow(ctx, `SELECT t.secret, ARRAY(SELECT code_hash FROM auth_recovery_codes c WHERE c.user_id = t.user_id) FROM auth_totp t JOIN users u USING (user_id)
			WHERE u.email = $1 AND t.confirmed_at IS NOT NULL`, p.Email).Scan(&a.sealed, &a.codes)
	}); err != nil {
		h.t.Error(err)
		return
	}
	a.secret = secret
}

// fullSession signs a person in for real; a staff member sets up the second factor the first time in this run, as
// every staff member must (UJ-01.S3, S8), and gives its code from then on.
func (h *harness) fullSession(p seed.Person) []*http.Cookie {
	h.t.Helper()
	if h.secrets == nil {
		h.secrets = map[string]string{}
	}
	if p.Roles&authz.StaffRoles != 0 {
		known, _ := apps.LoadOrStore(h.userID(p), &phoneApp{})
		a := known.(*phoneApp)
		a.mu.Lock()
		if a.secret != "" {
			a.mu.Unlock()
			h.bringApp(p, a)
		} else {
			defer a.mu.Unlock()
			defer h.keepApp(p, a)
		}
	}
	cookies := h.signIn(p)
	switch state := h.sessionState(cookies); state {
	case "FULL":
	case "MFA_SETUP_REQUIRED":
		h.secrets[p.Email] = h.setUpSecondFactor(cookies)
	case "MFA_REQUIRED":
		if res := h.post("/auth/totp/verify", `{"code":"`+h.totp(h.secrets[p.Email])+`"}`, cookies); res.StatusCode != http.StatusOK {
			h.t.Fatalf("POST /auth/totp/verify: %d", res.StatusCode)
		}
	default:
		h.t.Fatalf("%s signs in to the state %q", p.Persona, state)
	}
	return cookies
}

// bringApp gives a person on this server the app she set up on another one; without one on this server she would have to set it up again. The account
// under a recovery gets none: it must set up a new one.
func (h *harness) bringApp(p seed.Person, a *phoneApp) {
	h.t.Helper()
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		tag, err := conn.Exec(ctx, `
			INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) SELECT user_id, $2, $3, $3 FROM users WHERE email = $1 AND recovering_since IS NULL
			ON CONFLICT DO NOTHING`, p.Email, a.sealed, h.now())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := conn.Exec(ctx, `DELETE FROM auth_recovery_codes WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, p.Email); err != nil {
			return err
		}
		_, err = conn.Exec(ctx, `INSERT INTO auth_recovery_codes (user_id, code_hash, created_at) SELECT user_id, unnest($2::text[]), $3 FROM users WHERE email = $1`, p.Email, a.codes, h.now())
		h.secrets[p.Email] = a.secret
		return err
	}); err != nil {
		h.t.Fatal(err)
	}
}

// setUpSecondFactor sets up the second factor of a session in MFA_SETUP_REQUIRED, as the set-up
// page does (UJ-01.S8), and returns the secret.
func (h *harness) setUpSecondFactor(cookies []*http.Cookie) string {
	h.t.Helper()
	res := h.post("/auth/totp/setup", "", cookies)
	var setup struct{ Secret string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&setup) != nil {
		h.t.Fatalf("POST /auth/totp/setup: %d", res.StatusCode)
	}
	// The activation hashes the recovery codes, of which the process does only a few at a time and refuses who waits too long: the tests take turns.
	activating <- struct{}{}
	defer func() { <-activating }()
	if res := h.post("/auth/totp/activate", `{"code":"`+h.totp(setup.Secret)+`"}`, cookies); res.StatusCode != http.StatusOK {
		h.t.Fatalf("POST /auth/totp/activate: %d", res.StatusCode)
	}
	return setup.Secret
}

// sessionState is what GET /auth/session says about the session of the cookies.
func (h *harness) sessionState(cookies []*http.Cookie) string {
	h.t.Helper()
	req, _ := http.NewRequest("GET", h.ready.URL+"/auth/session", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	var who struct{ State string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&who) != nil {
		h.t.Fatalf("GET /auth/session: %d", res.StatusCode)
	}
	return who.State
}

// totp is the code an authenticator app shows now for secret.
func (h *harness) totp(secret string) string {
	h.t.Helper()
	code, err := auth.TOTPCode(secret, h.now())
	if err != nil {
		h.t.Fatal(err)
	}
	return code
}

// now is the instant of the server's clock.
func (h *harness) now() time.Time {
	h.t.Helper()
	code, body := h.call("GET", "/clock", "")
	var answer struct{ Now time.Time }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &answer) != nil {
		h.t.Fatalf("/clock: %d %s", code, body)
	}
	return answer.Now
}

// upgrade asks for the socket as the browser does: nggorpc.v1 and the ticket as subprotocols.
func (h *harness) upgrade(origin, ticket string) *testfx.Socket {
	h.t.Helper()
	return testfx.Handshake(h.t, h.ready.URL+"/rpc", origin, "nggorpc.v1", "nggorpc.ticket."+ticket)
}

// ticket asks for a WebSocket ticket; "" when it was refused.
func (h *harness) ticket(cookies []*http.Cookie, headers ...string) (int, string) {
	h.t.Helper()
	res := h.post("/auth/ws-ticket", "", cookies, headers...)
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, ""
	}
	var answer struct{ Ticket string }
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		h.t.Fatal(err)
	}
	return res.StatusCode, answer.Ticket
}

// signIn asks for a sign-in link, reads it from Mailpit and confirms it: the session's cookies.
func (h *harness) signIn(p seed.Person) []*http.Cookie {
	h.t.Helper()
	h.call("POST", "/quiesce", "") // a notice that is still to be mailed would come after the link
	if res := h.post("/auth/magic-link", `{"email":"`+p.Email+`"}`, nil); res.StatusCode != http.StatusOK {
		h.t.Fatalf("POST /auth/magic-link: %d", res.StatusCode)
	}
	if code, _ := h.call("POST", "/quiesce", ""); code != http.StatusNoContent {
		h.t.Fatalf("/quiesce: %d", code)
	}
	local, domain, _ := strings.Cut(p.Email, "@")
	tagged := local + "+" + h.ready.Database + "@" + domain
	var found struct{ Messages []struct{ ID string } }
	getJSON(h.t, os.Getenv(testfx.EnvMailpitURL)+"/api/v1/search?query="+url.QueryEscape(`to:"`+tagged+`"`), &found)
	if len(found.Messages) == 0 {
		h.t.Fatalf("no sign-in link for %s", tagged)
	}
	var mail struct{ Text string }
	getJSON(h.t, os.Getenv(testfx.EnvMailpitURL)+"/api/v1/message/"+found.Messages[0].ID, &mail)
	m := linkToken.FindStringSubmatch(mail.Text)
	if m == nil {
		h.t.Fatalf("no link in the mail:\n%s", mail.Text)
	}
	res := h.post("/auth/magic-link/confirm", `{"token":"`+m[1]+`"}`, nil)
	if res.StatusCode != http.StatusOK {
		h.t.Fatalf("confirm: %d", res.StatusCode)
	}
	return res.Cookies()
}

// post sends a POST to the app with the given cookies and headers.
func (h *harness) post(path string, body string, cookies []*http.Cookie, headers ...string) *http.Response {
	h.t.Helper()
	req, _ := http.NewRequest("POST", h.ready.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	req.Header.Set("X-Schulkern-Account", testfx.AccountOf(http.DefaultClient, h.ready.URL, cookies))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { res.Body.Close() })
	return res
}

// socketHarness starts the test build with the shared Mailpit.
func socketHarness(t *testing.T) *harness {
	t.Helper()
	smtpAddr := os.Getenv(testfx.EnvSMTPAddr)
	if smtpAddr == "" || os.Getenv(testfx.EnvMailpitURL) == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	h := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr})
	t.Cleanup(h.stop)
	return h
}

func getJSON(t *testing.T, target string, into any) {
	t.Helper()
	res, err := http.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d", target, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(into); err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
}

// unary calls an RPC and fails the test on an error status.
func unary(t *testing.T, rpc *testfx.RPC, method string, req, res proto.Message) {
	t.Helper()
	if code, msg := rpc.Unary(method, req, res); code != 0 {
		t.Fatalf("%s: %d %s", method, code, msg)
	}
}

// prepareYear creates 2027/28 as the school admin and returns its ID.
func prepareYear(t *testing.T, h *harness, karin *testfx.RPC) string {
	t.Helper()
	var now corev1.GetSchoolSettingsResponse
	unary(t, karin, settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &now)
	unary(t, karin, settingsService+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{IdempotencyKey: uuid.New().String(), ExpectedVersion: now.GetSettings().GetVersion(),
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: &corev1.SchoolCalendar{FirstDay: &commonv1.LocalDate{Year: 2027, Month: 8, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2028, Month: 7, Day: 7},
			Holidays: []*corev1.Holiday{{Name: "Herbstferien", FirstDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 11}, LastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 22}}}}}},
		&corev1.SaveSchoolSettingsResponse{})
	return h.text(`SELECT academic_year_id::text FROM academic_years WHERE NOT year_released(academic_year_id)`)
}

const calendarService = "/schulkern.account.v1.CalendarService/"

// activating holds the tests back that set up a second factor at the same moment.
var activating = make(chan struct{}, 2)

// fieldKeys are the field keys of every server of this run, so the secret of an app that one of them sealed opens in the others.
var fieldKeys = crypto.NewKeySpec()

// phoneApp is the authenticator app of an account, as its set-up on one server left it: the secret, the sealed one and the hashes of the recovery codes.
type phoneApp struct {
	mu     sync.Mutex // held while it is set up: whoever needs the same app waits for it
	secret string
	sealed []byte
	codes  []string
}

// apps are those of this run, by account. Every person sets hers up for real once, and has it on the other servers too: a set-up hashes ten recovery
// codes, which is most of what a sign-in costs, and the servers are clones of one school.
var apps sync.Map

// settingsService is the prefix of the settings RPCs.
const settingsService = "/schulkern.core.v1.SettingsService/"

var linkToken = regexp.MustCompile(`/login/confirm#([A-Za-z0-9_-]{43})(\s|$)`)

const walkFeatures = "epochs,schedules,comm,meals,learning,health,logins,absences,bus,care,safety,weekplans"
