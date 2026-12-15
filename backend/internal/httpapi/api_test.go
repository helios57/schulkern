package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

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
}

// newAPISite registers the session, account, chore and event services with the API; off names methods of a
// disabled feature.
func newAPISite(t *testing.T, off func(string) bool) *apiSite {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &apiSite{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart())}
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: s.clock, Log: log, FieldKeys: testKeys(t)})
	s.api = NewAPI(sessions, s.clock, log, off)
	ws := NewRPCServer(nil, sessions.Tickets(), off)
	t.Cleanup(func() { _ = ws.Shutdown(context.Background()) })
	reg := Registrar(ws, s.api)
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
	secret := "skt_" + strings.Repeat("A", 51) + string(rune('B'+keyCount))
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

// Failed authentications: 20 from one address, then 429 before the database is asked, also for a valid key from it;
// another address goes on; the bucket fills again with time.
func TestAPI_failedAuthenticationsPerAddress(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	from := func(addr, k string) int {
		req := httptest.NewRequest("POST", APIPrefix+"schulkern.core.v1.SessionService/WhoAmI", strings.NewReader("{}"))
		req.RemoteAddr = addr
		req.Header.Set("Authorization", "Bearer "+k)
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, req)
		return rec.Code
	}
	guess := "skt_" + strings.Repeat("Z", 52)
	for i := range failBurst {
		if code := from("192.0.2.1:4000", guess); code != http.StatusUnauthorized {
			t.Fatalf("guess %d: %d", i+1, code)
		}
	}
	if code := from("192.0.2.1:4001", guess); code != http.StatusTooManyRequests {
		t.Fatalf("the guess after the burst: %d", code)
	}
	if code := from("192.0.2.1:4002", key); code != http.StatusTooManyRequests {
		t.Fatalf("a valid key from the same address: %d", code)
	}
	if code := from("198.51.100.7:4000", key); code != http.StatusOK {
		t.Fatalf("another address: %d", code)
	}
	s.clock.Advance(2 * time.Second)
	if code := from("192.0.2.1:4003", key); code != http.StatusOK {
		t.Fatalf("after the bucket filled: %d", code)
	}
	if code := from("no-port", guess); code != http.StatusUnauthorized {
		t.Fatalf("an address without a port: %d", code)
	}
}

func TestBuckets_theGlobalBucketAndEmpty(t *testing.T) {
	k := keyBuckets{rate: globalFailRate, burst: globalFailBurst}
	now := time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)
	for range globalFailBurst {
		if k.empty(globalFailKey, now) != 0 || k.take(globalFailKey, now) != 0 {
			t.Fatal("within the burst")
		}
	}
	if w := k.empty(globalFailKey, now); w != 1 {
		t.Fatalf("past the burst: wait %d", w)
	}
	if w := k.empty(globalFailKey, now.Add(time.Second)); w != 0 {
		t.Fatalf("a second later: wait %d", w)
	}
	var r refusalRows
	if !r.due("a", now) || r.due("a", now.Add(30*time.Second)) || !r.due("b", now) || !r.due("a", now.Add(time.Minute)) {
		t.Fatal("refusalRows")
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
		"grid_overlap:Pavillon Süd": "", "level_in_use:a:2:3": "", "x:": ""} {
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
	writeAPIError(rec, status.Error(codes.InvalidArgument, "grid_overlap:Pavillon"))
	e = apiError{}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Reason != "" || e.Message != "grid_overlap:Pavillon" {
		t.Fatalf("a reason with a name: %+v", e)
	}
}
