package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/chores"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The JSON API (slice 1D.20; REQ-TECH-RPC-014, REQ-TECH-SEC-014): the real services behind the real handler, on a
// clone, with keys stored as the session engine stores them.

type apiSite struct {
	t       *testing.T
	pool    *pgxpool.Pool
	clock   *clocktest.FakeClock
	api     *API
	handler http.Handler
	logs    bytes.Buffer // what the API and the MCP endpoint logged
	guard   Guard        // what is asked before a method runs; nil lets everything pass
}

// newAPISite registers the session, account, chore and event services with the API; off names methods of a
// disabled feature.
func newAPISite(t *testing.T, off func(string) bool) *apiSite {
	t.Helper()
	s := &apiSite{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart())}
	log := slog.New(slog.NewTextHandler(&s.logs, nil))
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: s.clock, Log: log, FieldKeys: testKeys(t)})
	s.api = NewAPI(sessions, s.clock, log, off)
	ws := NewRPCServer(nil, sessions.Tickets(), off)
	t.Cleanup(func() { _ = ws.Shutdown(context.Background()) })
	reg := Registrar(ws, s.api, func(ctx context.Context, method string, req any) (context.Context, error) {
		if s.guard != nil {
			return s.guard(ctx, method, req)
		}
		return ctx, nil
	}, nil)
	corev1.RegisterSessionServiceServer(reg, session.New(sessions, s.clock, nil))
	accountv1.RegisterAccountServiceServer(reg, account.NewService(s.pool, s.clock, log).WithSessions(sessions))
	corev1.RegisterChoreServiceServer(reg, chores.NewService(s.pool, s.clock, log, func() {}))
	eventsv1.RegisterEventServiceServer(reg, events.NewService(s.pool, events.NewHub()))
	s.handler = NewHandler(Options{Web: build, Clock: s.clock, Log: log, RPC: ws, API: s.api})
	return s
}

// key stores a key for a seeded person as CreateAPIKey does and returns it.
func (s *apiSite) key(p seed.Person, mode string, roles authz.Role) string {
	s.t.Helper()
	const b32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	n := keyCount + 1 // never all A, so never a key of another test
	secret := "skt_" + strings.Repeat("A", 50) + string(b32[n/32%32]) + string(b32[n%32])
	keyCount++
	sum := sha256.Sum256([]byte(secret))
	now := s.clock.Now()
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		SELECT user_id, 'Claude Datenübernahme', $2, $3, $4, $5, $6 FROM users WHERE email = $1`,
		p.Email, sum[:], mode, int32(roles), now, now.AddDate(0, 0, 30)); err != nil {
		s.t.Fatal(err)
	}
	return secret
}

var keyCount = 0

func (s *apiSite) access(a string) {
	s.t.Helper()
	if err := settings.SaveAPIAccess(context.Background(), s.pool, s.clock.Now(), a); err != nil {
		s.t.Fatal(err)
	}
	s.api.AccessChanged() // as the settings service does after the commit
}

func (s *apiSite) call(method, key, body string, headers ...string) (*http.Response, apiError, map[string]any) {
	s.t.Helper()
	req := httptest.NewRequest("POST", APIPrefix+method, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	res := rec.Result()
	raw, _ := io.ReadAll(res.Body)
	var e apiError
	var ok map[string]any
	if res.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &ok); err != nil {
			s.t.Fatalf("%s: the answer is not JSON: %s", method, raw)
		}
	} else if err := json.Unmarshal(raw, &e); err != nil {
		s.t.Fatalf("%s: the error is not JSON: %s", method, raw)
	}
	return res, e, ok
}

func (s *apiSite) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func TestAPI_aReadAnswersTheResponseAsJSON(t *testing.T) {
	s := newAPISite(t, nil)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)

	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", key, "{}"); res.StatusCode != http.StatusForbidden || e.Reason != "api_disabled" || e.NextStep == "" {
		t.Fatalf("with the access off: %d %+v", res.StatusCode, e)
	}
	s.access(auth.APIAccessAll)
	res, _, who := s.call("schulkern.core.v1.SessionService/WhoAmI", key, "")
	if res.StatusCode != http.StatusOK || who["email"] != seed.Karin.Email || res.Header.Get("Cache-Control") != "no-store" ||
		res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("WhoAmI: %d %v", res.StatusCode, who)
	}
	if roles, _ := who["roles"].([]any); len(roles) != 1 || roles[0] != "ROLE_SCHOOL_ADMIN" {
		t.Fatalf("the roles of the key: %v", who["roles"])
	}
	// A read of a list (no idempotency key needed), the body in the field names of the .proto.
	if res, e, _ := s.call("schulkern.core.v1.ChoreService/ListChoreClasses", key, `{}`); res.StatusCode != http.StatusOK {
		t.Fatalf("ListChoreClasses: %d %+v", res.StatusCode, e)
	}
	// A read writes no trail.
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL'`); n != 0 {
		t.Fatalf("%d rows for reads", n)
	}
}

func TestAPI_refusals(t *testing.T) {
	s := newAPISite(t, func(m string) bool { return m == "/schulkern.core.v1.ChoreService/ExportChoreGrid" })
	s.access(auth.APIAccessAll)
	admin := s.key(seed.Karin, auth.APIModeWrite, authz.RoleSchoolAdmin)
	read := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	mirjam := s.key(seed.Mirjam, auth.APIModeWrite, authz.RoleGuardian)
	for _, tc := range []struct {
		name, method, key, body string
		status                  int
		code, reason            string
		headers                 []string
	}{
		{"no key", "schulkern.core.v1.SessionService/WhoAmI", "", "{}", 401, "UNAUTHENTICATED", "invalid_key", nil},
		{"not a key", "schulkern.core.v1.SessionService/WhoAmI", "skt_nope", "{}", 401, "UNAUTHENTICATED", "invalid_key", nil},
		{"an unknown method", "schulkern.core.v1.Nothing/Here", admin, "{}", 404, "NOT_FOUND", "no_such_method", nil},
		{"the live stream", "schulkern.events.v1.EventService/Subscribe", admin, "{}", 403, "PERMISSION_DENIED", "browser_only", nil},
		{"the keys themselves", "schulkern.account.v1.AccountService/CreateApiKey", admin, "{}", 403, "PERMISSION_DENIED", "browser_only", nil},
		{"a disabled feature", "schulkern.core.v1.ChoreService/ExportChoreGrid", admin, "{}", 501, "UNIMPLEMENTED", "", nil},
		{"authz", "schulkern.core.v1.ChoreService/AddChore", mirjam, "{}", 403, "PERMISSION_DENIED", "permission_denied", nil},
		{"an idempotency key that is no UUID", "schulkern.core.v1.ChoreService/AddChore", admin, `{"name":"Tafel"}`, 400, "INVALID_ARGUMENT", "idempotency_key", []string{"Idempotency-Key", "nope"}},
		{"one in the body that is no UUID", "schulkern.core.v1.ChoreService/AddChore", admin, `{"idempotencyKey":"nope"}`, 400, "INVALID_ARGUMENT", "idempotency_key", nil},
		{"a read-only key", "schulkern.core.v1.ChoreService/AddChore", read, "{}", 403, "PERMISSION_DENIED", "read_only_key", nil},
		{"no idempotency key", "schulkern.core.v1.ChoreService/AddChore", admin, `{"name":"Tafel"}`, 400, "INVALID_ARGUMENT", "idempotency_key", nil},
		{"no JSON", "schulkern.core.v1.ChoreService/AddChore", admin, `{name`, 400, "INVALID_ARGUMENT", "body", nil},
		{"an unknown field", "schulkern.core.v1.ChoreService/AddChore", admin, `{"nope":1}`, 400, "INVALID_ARGUMENT", "body", nil},
		{"the service's refusal", "schulkern.core.v1.ChoreService/AddChore", admin, `{"class_id":"x","name":"Tafel"}`, 400, "INVALID_ARGUMENT", "", []string{"Idempotency-Key", "0194a000-0000-7000-8000-0000000000a1"}},
	} {
		res, e, _ := s.call(tc.method, tc.key, tc.body, tc.headers...)
		if res.StatusCode != tc.status || e.Code != tc.code || (tc.reason != "" && e.Reason != tc.reason) || e.Message == "" || e.Fields == nil {
			t.Errorf("%s: %d %+v, want %d %s %s", tc.name, res.StatusCode, e, tc.status, tc.code, tc.reason)
		}
	}
	// The field of an INVALID_ARGUMENT.
	_, e, _ := s.call("schulkern.core.v1.ChoreService/AddChore", admin, `{"name":"Tafel"}`)
	if len(e.Fields) != 1 || e.Fields[0] != "idempotency_key" || e.NextStep == "" {
		t.Fatalf("the fields: %+v", e)
	}
	// The trail keeps the refusals that matter (authz, read only, the keys, the stream), never a malformed request.
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND via_api_key = 'Claude Datenübernahme'
		AND after_value = 'PERMISSION_DENIED'`); n != 4 {
		t.Fatalf("%d rows of refusals, want 4", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE after_value IN ('INVALID_ARGUMENT', 'NOT_FOUND', 'UNIMPLEMENTED')`); n != 0 {
		t.Fatalf("%d rows of malformed requests", n)
	}
	// A refusal repeated within the minute leaves no further row; after the minute it leaves one again.
	for range 5 {
		s.call("schulkern.core.v1.ChoreService/AddChore", read, "{}")
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE after_value = 'PERMISSION_DENIED'`); n != 4 {
		t.Fatalf("%d rows after the repeats, want 4", n)
	}
	s.clock.Advance(time.Minute)
	s.call("schulkern.core.v1.ChoreService/AddChore", read, "{}")
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE after_value = 'PERMISSION_DENIED'`); n != 5 {
		t.Fatalf("%d rows a minute later, want 5", n)
	}
}

// Guessed keys never lock out a key in use: after 30 and then 200 failures, a key that authenticated lately still
// gets 200 (and is checked in the database); only a real key the API has not seen yet waits; a real key gives its
// token back.
func TestAPI_guessedKeysLockOutNoKeyInUse(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	inUse := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	fresh := s.key(seed.Andrea, auth.APIModeRead, authz.RoleSecretary)
	call := func(k string) int {
		req := httptest.NewRequest("POST", APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+k)
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := call(inUse); code != http.StatusOK {
		t.Fatalf("the key in use: %d", code)
	}
	guess := "skt_" + strings.Repeat("Z", 52)
	for range 30 {
		if code := call(guess); code != http.StatusUnauthorized {
			t.Fatalf("a guess: %d", code)
		}
	}
	if code := call(inUse); code != http.StatusOK {
		t.Fatalf("after 30 guesses: %d", code)
	}
	for range unknownBurst - 30 {
		call(guess)
	}
	if code := call(guess); code != http.StatusTooManyRequests {
		t.Fatalf("a guess past the bucket: %d", code)
	}
	if code := call(inUse); code != http.StatusOK {
		t.Fatalf("the key in use past the bucket: %d", code)
	}
	if code := call(fresh); code != http.StatusTooManyRequests {
		t.Fatalf("a real key not seen yet: %d", code)
	}
	// Revoked meanwhile: known, but the database refuses it.
	if _, err := s.pool.Exec(context.Background(), `UPDATE api_keys SET revoked_at = $1`, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if code := call(inUse); code != http.StatusUnauthorized {
		t.Fatalf("a known key revoked: %d", code)
	}
	if s.api.known.has(sha256.Sum256([]byte(inUse)), s.clock.Now()) {
		t.Fatal("a refused key stays known")
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE api_keys SET revoked_at = NULL`); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(time.Second)
	if code := call(fresh); code != http.StatusOK {
		t.Fatalf("a real key a second later: %d", code)
	}
	// It gave its token back: the bucket holds what a second refilled.
	s.api.unknownKeys.mu.Lock()
	left := s.api.unknownKeys.buckets[unknownBucket].tokens
	s.api.unknownKeys.mu.Unlock()
	if left < unknownRate-0.5 {
		t.Fatalf("%v tokens left, want %d", left, unknownRate)
	}
}

func TestKnownKeys_forgetAfterFiveMinutesAndStayBounded(t *testing.T) {
	var k knownKeys
	now := time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)
	h := [32]byte{1}
	k.add(h, now)
	if !k.has(h, now.Add(4*time.Minute)) || k.has(h, now.Add(knownFor)) || k.has([32]byte{2}, now) {
		t.Fatal("has")
	}
	for i := range knownMax {
		k.add([32]byte{byte(i), byte(i >> 8), 9}, now)
	}
	k.add([32]byte{7, 7, 7}, now)
	if k.has([32]byte{7, 7, 7}, now) || len(k.seen) > knownMax {
		t.Fatalf("a full set grew to %d", len(k.seen))
	}
	k.add([32]byte{7, 7, 7}, now.Add(knownFor))
	if !k.has([32]byte{7, 7, 7}, now.Add(knownFor)) {
		t.Fatal("after the sweep the new key is known")
	}
	var r refusalRows
	if !r.due("p", "a", now) || r.due("p", "a", now.Add(30*time.Second)) || !r.due("p", "b", now) || !r.due("p", "a", now.Add(time.Minute)) {
		t.Fatal("refusalRows")
	}
	// At most rowsPerPerson rows a minute per person, then none until the minute ends; another person is not held.
	var q refusalRows
	for i := range rowsPerPerson {
		if !q.due("p", fmt.Sprint(i), now) {
			t.Fatalf("row %d", i+1)
		}
	}
	if q.due("p", "more", now.Add(59*time.Second)) || !q.due("o", "more", now) || !q.due("p", "more", now.Add(time.Minute)) {
		t.Fatal("the rows per person and minute")
	}
}

// The calls under way: at most APIKeyInFlight per key and APIMaxInFlight in all; a full installation or key answers
// 429 busy before the database is asked.
func TestAPI_callsInFlight(t *testing.T) {
	var c callsInFlight
	a, b := [32]byte{1}, [32]byte{2}
	for range APIKeyInFlight {
		if !c.enter(a) {
			t.Fatal("within the key's cap")
		}
	}
	if c.enter(a) {
		t.Fatal("past the key's cap")
	}
	if !c.enter(b) || !c.enter(b) || c.enter(b) {
		t.Fatal("the cap of all")
	}
	for range APIKeyInFlight {
		c.leave(a)
	}
	c.leave(b)
	c.leave(b)
	if c.total != 0 || len(c.byKey) != 0 {
		t.Fatalf("after leaving: %d %v", c.total, c.byKey)
	}

	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	hash := sha256.Sum256([]byte(key))
	for range APIKeyInFlight {
		s.api.inFlight.enter(hash)
	}
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", key, "{}"); res.StatusCode != http.StatusTooManyRequests || e.Reason != "busy" {
		t.Fatalf("the key busy: %d %+v", res.StatusCode, e)
	}
	for range APIKeyInFlight {
		s.api.inFlight.leave(hash)
	}
	for i := range APIMaxInFlight {
		s.api.inFlight.enter([32]byte{byte(i), 1})
	}
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", key, "{}"); res.StatusCode != http.StatusTooManyRequests || e.Reason != "busy" {
		t.Fatalf("the installation busy: %d %+v", res.StatusCode, e)
	}
	for i := range APIMaxInFlight {
		s.api.inFlight.leave([32]byte{byte(i), 1})
	}
	if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", key, "{}"); res.StatusCode != http.StatusOK {
		t.Fatalf("with room again: %d", res.StatusCode)
	}
}

// The rate is per person too: two keys of one person share it.
func TestAPI_theRateLimitPerPerson(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	a := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	b := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	for i := range APIBurst {
		if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", a, "{}"); res.StatusCode != http.StatusOK {
			t.Fatalf("call %d: %d", i+1, res.StatusCode)
		}
	}
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", b, "{}"); res.StatusCode != http.StatusTooManyRequests || e.Reason != "rate_limited" {
		t.Fatalf("her other key: %d %+v", res.StatusCode, e)
	}
}

// The scheme of the header in any case; a header of another shape is no key, before anything else is read.
func TestAPI_theAuthorizationHeader(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	for header, want := range map[string]int{
		"bearer " + key: 200, "BEARER  " + key: 200, "Basic " + key: 401, "Bearer " + key + " x": 401, "Bearer": 401, key: 401,
	} {
		req := httptest.NewRequest("POST", APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", strings.NewReader("{}"))
		req.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Authorization %q: %d, want %d", header[:min(len(header), 12)], rec.Code, want)
		}
	}
}

// A command that succeeds leaves the row of the call only when its service wrote none (AddChore writes none).
func TestAPI_aSuccessfulCommandWithoutARowOfItsOwn(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeWrite, authz.RoleSchoolAdmin)
	var classID string
	if err := s.pool.QueryRow(context.Background(), `SELECT class_id::text FROM classes ORDER BY name LIMIT 1`).Scan(&classID); err != nil {
		t.Fatal(err)
	}
	res, e, _ := s.call("schulkern.core.v1.ChoreService/AddChore", key, `{"classId":"`+classID+`","name":"Tafel putzen"}`,
		"Idempotency-Key", "0194a000-0000-7000-8000-0000000000c1")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("AddChore: %d %+v", res.StatusCode, e)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND after_value = 'OK' AND via_api_key = 'Claude Datenübernahme'`); n != 1 {
		t.Fatalf("%d rows of the successful command", n)
	}
	// Its replay within the minute, and another chore: no further row; a minute later one again.
	for i, idem := range []string{"0194a000-0000-7000-8000-0000000000c1", "0194a000-0000-7000-8000-0000000000c2"} {
		if res, e, _ := s.call("schulkern.core.v1.ChoreService/AddChore", key, `{"classId":"`+classID+`","name":"Tafel `+string(rune('a'+i))+`"}`,
			"Idempotency-Key", idem); res.StatusCode != http.StatusOK {
			t.Fatalf("AddChore %d: %d %+v", i, res.StatusCode, e)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND after_value = 'OK'`); n != 1 {
		t.Fatalf("%d rows after the replay, want 1", n)
	}
	s.clock.Advance(time.Minute)
	s.call("schulkern.core.v1.ChoreService/AddChore", key, `{"classId":"`+classID+`","name":"Tafel z"}`, "Idempotency-Key", "0194a000-0000-7000-8000-0000000000c3")
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND after_value = 'OK'`); n != 2 {
		t.Fatalf("%d rows a minute later, want 2", n)
	}
}

func TestAPI_limitsTheBodyAndTheMessage(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	admin := s.key(seed.Karin, auth.APIModeWrite, authz.RoleSchoolAdmin)
	big := `{"idempotencyKey":"0194a000-0000-7000-8000-0000000000a2","name":"` + strings.Repeat("a", 600<<10) + `"}`
	if res, e, _ := s.call("schulkern.core.v1.ChoreService/AddChore", admin, big); res.StatusCode != http.StatusRequestEntityTooLarge || e.Reason != "body_too_large" {
		t.Fatalf("a body of 600 KiB: %d %+v", res.StatusCode, e)
	}
	// Under 512 KiB of JSON, but above 256 KiB as Protobuf.
	large := `{"idempotencyKey":"0194a000-0000-7000-8000-0000000000a3","name":"` + strings.Repeat("a", 300<<10) + `"}`
	if res, e, _ := s.call("schulkern.core.v1.ChoreService/AddChore", admin, large); res.StatusCode != http.StatusRequestEntityTooLarge || e.Reason != "body_too_large" {
		t.Fatalf("a message of 300 KiB: %d %+v", res.StatusCode, e)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Fatalf("%d rows: something ran", n)
	}
	// Another method is not the API, and neither is any other path under /api/: never the app.
	for _, method := range []string{"GET", "HEAD", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		for _, target := range []string{"/api/v1/schulkern.core.v1.SessionService/WhoAmI", "/api/elsewhere"} {
			rec := httptest.NewRecorder()
			s.handler.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s: %d", method, target, rec.Code)
			}
		}
	}
}

func TestAPI_theRateLimitPerKey(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	a := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	b := s.key(seed.Andrea, auth.APIModeRead, authz.RoleSecretary)
	for i := range APIBurst {
		if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", a, "{}"); res.StatusCode != http.StatusOK {
			t.Fatalf("call %d: %d %+v", i+1, res.StatusCode, e)
		}
	}
	res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", a, "{}")
	if res.StatusCode != http.StatusTooManyRequests || e.Code != "RESOURCE_EXHAUSTED" || e.RetryAfter != 1 || res.Header.Get("Retry-After") != "1" {
		t.Fatalf("the 41st call: %d %+v", res.StatusCode, e)
	}
	if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", b, "{}"); res.StatusCode != http.StatusOK {
		t.Fatalf("another key: %d", res.StatusCode)
	}
	s.clock.Advance(time.Second)
	if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", a, "{}"); res.StatusCode != http.StatusOK {
		t.Fatalf("a second later: %d", res.StatusCode)
	}
}

func TestKeyBuckets_fillAtTheRateAndForgetIdleKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var k keyBuckets
		now := time.Now()
		for range APIBurst {
			if w := k.take("a", now); w != 0 {
				t.Fatalf("within the burst: wait %d", w)
			}
		}
		if w := k.take("a", now); w != 1 {
			t.Fatalf("past the burst: wait %d", w)
		}
		time.Sleep(50 * time.Millisecond) // one token at 20 per second
		if w := k.take("a", time.Now()); w != 0 {
			t.Fatalf("after 50 ms: wait %d", w)
		}
		if w := k.take("a", time.Now()); w != 1 {
			t.Fatalf("the token was spent: wait %d", w)
		}
		time.Sleep(2 * time.Minute)
		k.take("b", time.Now())
		k.mu.Lock()
		_, kept := k.buckets["a"]
		k.mu.Unlock()
		if kept {
			t.Fatal("an idle key is kept")
		}
	})
}

func TestAPIError_mapping(t *testing.T) {
	for c, want := range map[codes.Code]int{
		codes.OK: 200, codes.InvalidArgument: 400, codes.OutOfRange: 400, codes.Unauthenticated: 401, codes.PermissionDenied: 403,
		codes.NotFound: 404, codes.AlreadyExists: 409, codes.Aborted: 409, codes.FailedPrecondition: 412, codes.ResourceExhausted: 429,
		codes.Canceled: 499, codes.Unimplemented: 501, codes.Unavailable: 503, codes.DeadlineExceeded: 504, codes.Internal: 500,
		codes.Unknown: 500, codes.DataLoss: 500,
	} {
		if got := httpStatus(c); got != want {
			t.Errorf("httpStatus(%v) = %d, want %d", c, got, want)
		}
	}
	for c, want := range map[codes.Code]string{
		codes.OK: "OK", codes.Canceled: "CANCELLED", codes.PermissionDenied: "PERMISSION_DENIED", codes.FailedPrecondition: "FAILED_PRECONDITION",
		codes.DataLoss: "DATA_LOSS", codes.Unknown: "UNKNOWN",
	} {
		if got := codeName(c); got != want {
			t.Errorf("codeName(%v) = %q, want %q", c, got, want)
		}
	}
	for msg, want := range map[string]string{"STEP_UP_REQUIRED": "step_up_required", "grid_in_use:3": "grid_in_use:3", "permission denied": "", "": "",
		"grid_overlap:Spielhausen Süd": "", "level_in_use:a:2:3": "", "x:": "",
		"reason:first_name": "", "time_windows:1,2": "", "no_coach:Anna": "", "room_in_use:A1": "", "plan_confirmed": "plan_confirmed"} {
		if got := reasonOf(msg); got != want {
			t.Errorf("reasonOf(%q) = %q, want %q", msg, got, want)
		}
	}
	for reason, want := range map[string]string{"level_name:2": "level_name", "name": "name", "": "", "Grid": "", ":x": ""} {
		got := fieldOf(reason)
		if (want == "" && len(got) != 0) || (want != "" && (len(got) != 1 || got[0] != want)) {
			t.Errorf("fieldOf(%q) = %v", reason, got)
		}
	}
	// A step-up action answers 412 with the way forward.
	rec := httptest.NewRecorder()
	writeAPIStatus(rec, httpStatus(codes.FailedPrecondition), codes.FailedPrecondition, "STEP_UP_REQUIRED", 0)
	var e apiError
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || rec.Code != 412 || e.Reason != "step_up_required" || !strings.Contains(e.NextStep, "browser") {
		t.Fatalf("step-up: %d %+v %v", rec.Code, e, err)
	}
	rec = httptest.NewRecorder()
	for _, c := range []codes.Code{codes.Internal, codes.Unknown, codes.DataLoss} {
		rec = httptest.NewRecorder()
		writeAPIError(rec, status.Error(c, "pq: relation users: something_secret"))
		e = apiError{}
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || rec.Code != 500 || e.Reason != "internal" || strings.Contains(e.Message, "secret") {
			t.Fatalf("a raw %v error: %d %+v", c, rec.Code, e)
		}
	}
	// A reason with a name stays in the message only.
	rec = httptest.NewRecorder()
	writeAPIError(rec, status.Error(codes.InvalidArgument, "grid_overlap:Spielhausen"))
	e = apiError{}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Reason != "" || e.Message != "grid_overlap:Spielhausen" {
		t.Fatalf("a reason with a name: %+v", e)
	}
}

// A slow client holds no slot: a stalled body on key A takes none, key B goes on, and the time limit of the call cuts
// the stalled connection off.
func TestAPI_aSlowClientHoldsNoSlot(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	s.api.timeout = 300 * time.Millisecond
	a := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	b := s.key(seed.Andrea, auth.APIModeRead, authz.RoleSecretary)
	srv := httptest.NewServer(s.handler)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	limit, _ := ctx.Deadline()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(limit)
	if _, err := fmt.Fprintf(conn, "POST /api/v1/schulkern.core.v1.SessionService/WhoAmI HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: 100\r\n\r\n{", a); err != nil {
		t.Fatal(err)
	}
	// While A stalls, B is answered and no slot is taken.
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+b)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("key B while A stalls: %v %v", res, err)
	}
	res.Body.Close()
	s.api.inFlight.mu.Lock()
	held := s.api.inFlight.total
	s.api.inFlight.mu.Unlock()
	if held != 0 {
		t.Fatalf("%d slots held while a body stalls", held)
	}
	// The server ends the stalled call within its limit (the connection closes; the client deadline of 10 s is
	// not what ends it), and the call never ran.
	answer, err := io.ReadAll(conn)
	if err != nil || strings.HasPrefix(string(answer), "HTTP/1.1 200") {
		t.Fatalf("the stalled call: %q %v", answer, err)
	}
}

// blockingWriter blocks its first Write until released, and tells when it got there.
type blockingWriter struct {
	header  http.Header
	reached chan struct{}
	release chan struct{}
	code    int
}

func (b *blockingWriter) Header() http.Header { return b.header }
func (b *blockingWriter) WriteHeader(c int)   { b.code = c }
func (b *blockingWriter) Write(p []byte) (int, error) {
	close(b.reached)
	<-b.release
	return len(p), nil
}

// A client that does not read its answer holds no slot: the slots are left before the answer is written.
func TestAPI_theSlotsAreLeftBeforeTheAnswerIsWritten(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	w := &blockingWriter{header: http.Header{}, reached: make(chan struct{}), release: make(chan struct{})}
	req := httptest.NewRequest("POST", APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+key)
	done := make(chan struct{})
	go func() {
		s.handler.ServeHTTP(w, req)
		close(done)
	}()
	<-w.reached
	s.api.inFlight.mu.Lock()
	total, people := s.api.inFlight.total, len(s.api.inFlight.byPerson)
	s.api.inFlight.mu.Unlock()
	close(w.release)
	<-done
	if total != 0 || people != 0 || w.code != http.StatusOK {
		t.Fatalf("while the answer is written: %d slots, %d people, status %d", total, people, w.code)
	}
	// A person's calls at once, her keys together.
	var c callsInFlight
	for range APIPersonInFlight {
		if !c.enterPerson("p") {
			t.Fatal("within the person's cap")
		}
	}
	if c.enterPerson("p") || !c.enterPerson("o") {
		t.Fatal("the person's cap")
	}
	c.leavePerson("o")
	if _, ok := c.byPerson["o"]; ok {
		t.Fatal("an idle person stays")
	}
}

// unreadable is a body that fails the test when it is read.
type unreadable struct{ t *testing.T }

func (u unreadable) Read([]byte) (int, error) {
	u.t.Error("the body was read")
	return 0, io.EOF
}

// No body is read with the access off (the default installation) or with a length over the limit.
func TestAPI_noBodyIsReadWhenItNeedNotBe(t *testing.T) {
	s := newAPISite(t, nil)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	send := func(length int64) (int, apiError) {
		req := httptest.NewRequest("POST", APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", unreadable{t})
		req.ContentLength = length
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, req)
		var e apiError
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return rec.Code, e
	}
	if code, e := send(10); code != http.StatusForbidden || e.Reason != "api_disabled" {
		t.Fatalf("the access off: %d %+v", code, e)
	}
	s.access(auth.APIAccessAll)
	if code, e := send(APIMaxBody + 1); code != http.StatusRequestEntityTooLarge || e.Reason != "body_too_large" {
		t.Fatalf("a length over the limit: %d %+v", code, e)
	}
	// The database decides on every call; the setting kept in memory spares the body read once it is seen off, at
	// the latest a minute after a change the API was not told of.
	if _, err := s.pool.Exec(context.Background(), `UPDATE school_settings SET api_access = 'off'`); err != nil {
		t.Fatal(err)
	}
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", key, "{}"); res.StatusCode != http.StatusForbidden || e.Reason != "api_disabled" {
		t.Fatalf("within the minute: %d %+v", res.StatusCode, e)
	}
	s.clock.Advance(accessFor)
	if code, e := send(10); code != http.StatusForbidden || e.Reason != "api_disabled" {
		t.Fatalf("a minute later, unread: %d %+v", code, e)
	}
}

// Only an authenticated person holds a body read, at most APIPersonBodyReads of hers (her keys together) and
// APIBodyReads in all; the next one waits (busy), another person goes on, and all go on once they end.
func TestAPI_bodyReadsAtOnce(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	karin := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	other := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	andrea := s.key(seed.Andrea, auth.APIModeRead, authz.RoleSecretary)
	var karinID string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email).Scan(&karinID); err != nil {
		t.Fatal(err)
	}
	person := sha256.Sum256([]byte(karinID))
	for range APIPersonBodyReads {
		s.api.bodyReads.enter(person)
	}
	for _, k := range []string{karin, other} {
		if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", k, "{}"); res.StatusCode != http.StatusTooManyRequests || e.Reason != "busy" {
			t.Fatalf("Karin's reads full: %d %+v", res.StatusCode, e)
		}
	}
	if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", andrea, "{}"); res.StatusCode != http.StatusOK {
		t.Fatalf("another person: %d", res.StatusCode)
	}
	for range APIPersonBodyReads {
		s.api.bodyReads.leave(person)
	}
	for i := range APIBodyReads {
		s.api.bodyReads.enter([32]byte{byte(i), 2})
	}
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", andrea, "{}"); res.StatusCode != http.StatusTooManyRequests || e.Reason != "busy" {
		t.Fatalf("all reads full: %d %+v", res.StatusCode, e)
	}
	for i := range APIBodyReads {
		s.api.bodyReads.leave([32]byte{byte(i), 2})
	}
	if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", karin, "{}"); res.StatusCode != http.StatusOK {
		t.Fatalf("after they ended: %d", res.StatusCode)
	}
	// The lookups at once: full, the next key waits.
	for range APILookups {
		s.api.lookups.enter(lookupSlot)
	}
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", karin, "{}"); res.StatusCode != http.StatusTooManyRequests || e.Reason != "busy" {
		t.Fatalf("the lookups full: %d %+v", res.StatusCode, e)
	}
	for range APILookups {
		s.api.lookups.leave(lookupSlot)
	}
}

// stall opens a connection that sends the head of a call with the key and one byte of a body of 100.
func stall(t *testing.T, ctx context.Context, url, key string) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if limit, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(limit)
	}
	if _, err := fmt.Fprintf(conn, "POST /api/v1/schulkern.core.v1.SessionService/WhoAmI HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: 100\r\n\r\n{", key); err != nil {
		t.Fatal(err)
	}
	return conn
}

// Eight slow bodies under random keys hold nothing (no key, no read): a known key still gets 200; and a kept-alive
// connection serves its next request after the time limit of the one before, its deadlines cleared.
func TestAPI_keylessSlowBodiesHoldNothingAndKeepAliveWorks(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	s.api.timeout = 300 * time.Millisecond
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	srv := httptest.NewServer(s.handler)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for i := range APIBodyReads {
		conn := stall(t, ctx, srv.URL, "skt_"+strings.Repeat(string(rune('A'+i)), 52))
		answer, err := io.ReadAll(io.LimitReader(conn, 12))
		if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 401") {
			t.Fatalf("a random key with a slow body: %q %v", answer, err)
		}
	}
	client := &http.Client{}
	reused := false
	call := func() {
		trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }}
		req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "POST", srv.URL+APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := client.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("the known key: %v %v", res, err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	call()
	// A slow body of the known key: the server cuts it at its limit, which is also past the deadline of the first call.
	slow := stall(t, ctx, srv.URL, key)
	if _, err := io.ReadAll(slow); err != nil {
		t.Fatalf("the slow body is not cut by the server: %v", err)
	}
	call()
	if !reused {
		t.Fatal("the second call did not reuse the kept-alive connection")
	}
}

// A buffered answer: nothing written is INTERNAL, and so is one larger than APIMaxAnswer.
func TestBufferedResponse(t *testing.T) {
	var b bufferedResponse
	b.header = http.Header{}
	if _, err := b.Write(make([]byte, APIMaxAnswer)); err != nil || b.status != http.StatusOK {
		t.Fatalf("up to the limit: %v %d", err, b.status)
	}
	if _, err := b.Write([]byte{1}); err == nil || !b.overflow {
		t.Fatal("past the limit")
	}
	b.WriteHeader(http.StatusTeapot)
	if b.status != http.StatusOK {
		t.Fatal("a second status")
	}
}

// An answer past APIMaxAnswer is RESOURCE_EXHAUSTED "answer_too_large" with a way forward, never INTERNAL.
func TestAnswerTooLargeIsNotInternal(t *testing.T) {
	rec := httptest.NewRecorder()
	writeAnswerTooLarge(rec)
	var e apiError
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || e.Code != "RESOURCE_EXHAUSTED" || e.Reason != "answer_too_large" || !strings.Contains(e.NextStep, "do not repeat it") {
		t.Fatalf("answer too large: %d %+v", rec.Code, e)
	}
}

// bigAnswer replaces WhoAmI with a method whose answer is larger than APIMaxAnswer.
func (s *apiSite) bigAnswer() string {
	s.t.Helper()
	const full = "/schulkern.core.v1.SessionService/WhoAmI"
	s.api.mu.Lock()
	m := s.api.methods[full]
	s.api.methods[full] = apiMethod{srv: m.srv, desc: &grpc.MethodDesc{MethodName: "WhoAmI", Handler: func(any, context.Context, func(any) error, grpc.UnaryServerInterceptor) (any, error) {
		return wrapperspb.String(strings.Repeat("x", APIMaxAnswer+1)), nil
	}}}
	s.api.mu.Unlock()
	return strings.TrimPrefix(full, "/")
}

// The overflow branch of the API: an answer over 1 MiB is 422 RESOURCE_EXHAUSTED answer_too_large with a next step, never
// INTERNAL, through /api/v1 and through the MCP tool call.
func TestAPI_anAnswerOverTheLimitIsNotInternal(t *testing.T) {
	s := newAPISite(t, nil)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	s.access(auth.APIAccessAll)
	name := s.bigAnswer()
	res, e, _ := s.call(name, key, "{}")
	if res.StatusCode != http.StatusUnprocessableEntity || e.Code != "RESOURCE_EXHAUSTED" || e.Reason != "answer_too_large" || !strings.Contains(e.NextStep, "do not repeat it") {
		t.Fatalf("/api/v1: %d %+v", res.StatusCode, e)
	}
	out, isErr := s.tool(key, "call", map[string]any{"method": name})
	if !isErr || out["code"] != "RESOURCE_EXHAUSTED" || out["reason"] != "answer_too_large" {
		t.Fatalf("MCP: %v %v", out, isErr)
	}
}
