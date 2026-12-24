//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The JSON API with personal keys on the real binary (slice 1D.20; REQ-TECH-RPC-014, REQ-TECH-SEC-014).

// apiHarness is socketHarness with the given features on.
func apiHarness(t *testing.T, features string) *harness {
	t.Helper()
	smtpAddr := os.Getenv(testfx.EnvSMTPAddr)
	if smtpAddr == "" || os.Getenv(testfx.EnvMailpitURL) == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	h := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr, "SCHULKERN_FEATURES": features})
	t.Cleanup(func() { h.call("POST", "/shutdown", ""); <-h.done })
	return h
}

// userID reads a seeded person's account ID from the clone.
func (h *harness) userID(p seed.Person) string {
	h.t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		h.t.Fatal(err)
	}
	cfg := admin.Copy()
	cfg.Database = h.ready.Database
	conn, err := pgx.ConnectConfig(context.Background(), cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var id string
	if err := conn.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

// setAccess saves the school's API access as the school admin.
func (h *harness) setAccess(karin *testfx.RPC, a corev1.ApiAccess) {
	h.t.Helper()
	var got corev1.GetSchoolSettingsResponse
	unary(h.t, karin, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &got)
	var saved corev1.SaveSchoolSettingsResponse
	unary(h.t, karin, "/schulkern.core.v1.SettingsService/SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{
		IdempotencyKey: uuid.New().String(), ExpectedVersion: got.GetSettings().GetVersion(),
		Section: &corev1.SaveSchoolSettingsRequest_ApiAccess{ApiAccess: a},
	}, &saved)
}

// apiKey creates a key over the person's socket (her second factor is fresh) and returns it.
func (h *harness) apiKey(rpc *testfx.RPC, name string, mode corev1.ApiKeyMode, roles ...corev1.Role) string {
	h.t.Helper()
	var made accountv1.CreateApiKeyResponse
	unary(h.t, rpc, "/schulkern.account.v1.AccountService/CreateApiKey", &accountv1.CreateApiKeyRequest{
		IdempotencyKey: uuid.New().String(), Name: name, Mode: mode, Roles: roles,
	}, &made)
	return made.GetSecret()
}

// apiAnswer is the status and the JSON of an answer of the API.
type apiAnswer struct {
	Status int
	Code   string `json:"code"`
	Reason string `json:"reason"`
	Next   string `json:"next_step"`
	Retry  int    `json:"retry_after"`
	Body   map[string]any
}

// api calls POST /api/v1/<method> with a key and a body.
func (h *harness) api(key, method, body string, headers ...string) apiAnswer {
	h.t.Helper()
	req, _ := http.NewRequest("POST", h.ready.URL+"/api/v1/"+strings.TrimPrefix(method, "/"), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	a := apiAnswer{Status: res.StatusCode}
	if res.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &a.Body); err != nil {
			h.t.Fatalf("%s: not JSON: %s", method, raw)
		}
	} else if err := json.Unmarshal(raw, &a); err != nil {
		h.t.Fatalf("%s: the error is not JSON: %s", method, raw)
	}
	return a
}

const createStudent = "/schulkern.core.v1.MasterDataService/CreateStudent"

// @UJ-11.E24
func TestAPI_aKeyActsWithThePersonsRightsOfTheMoment(t *testing.T) {
	h := apiHarness(t, "")
	// Karin also teaches, so a key of hers can hold the role Lehrperson alone.
	h.exec(`UPDATE users SET roles = $2 WHERE email = $1`, seed.Karin.Email, int32(authz.RoleSchoolAdmin|authz.RoleTeacher))
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	lukas := h.rpcAs(seed.Lukas)
	andrea := h.rpcAs(seed.Andrea)
	mia := `{"firstName":"Mia","lastName":"Beispiel","locale":"de-CH","grade":5}`

	// Lukas may not add a student: the same refusal as over the socket, and nothing is created.
	lukasKey := h.apiKey(lukas, "Unterrichtsplanung", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	if a := h.api(lukasKey, createStudent, mia, "Idempotency-Key", uuid.New().String()); a.Status != http.StatusForbidden || a.Code != "PERMISSION_DENIED" || a.Reason != "permission_denied" {
		t.Fatalf("Lukas through the API: %+v", a)
	}
	if code, _ := lukas.Unary(createStudent, &corev1.CreateStudentRequest{IdempotencyKey: uuid.New().String(), FirstName: "Mia", LastName: "Beispiel"},
		&corev1.CreateStudentResponse{}); code != 7 {
		t.Fatalf("Lukas over the socket: code %d, want PERMISSION_DENIED", code)
	}
	// A key that only reads.
	read := h.apiKey(karin, "Lesen", corev1.ApiKeyMode_API_KEY_MODE_READ)
	if a := h.api(read, "/schulkern.core.v1.MasterDataService/ListPeople", `{"kind":"PERSON_KIND_STUDENT"}`); a.Status != http.StatusOK || len(a.Body["rows"].([]any)) == 0 {
		t.Fatalf("ListPeople with a read key: %+v", a)
	}
	if a := h.api(read, createStudent, mia, "Idempotency-Key", uuid.New().String()); a.Status != http.StatusForbidden || a.Reason != "read_only_key" {
		t.Fatalf("CreateStudent with a read key: %+v", a)
	}
	// A key that holds only the role Lehrperson.
	teacher := h.apiKey(karin, "Nur Lehrperson", corev1.ApiKeyMode_API_KEY_MODE_WRITE, corev1.Role_ROLE_TEACHER)
	if a := h.api(teacher, "/schulkern.core.v1.MasterDataService/ListPeople", `{"kind":"PERSON_KIND_STAFF"}`); a.Status != http.StatusForbidden || a.Code != "PERMISSION_DENIED" {
		t.Fatalf("ListPeople with the role Lehrperson: %+v", a)
	}
	// A role taken away works at the next call.
	andreaKey := h.apiKey(andrea, "Sekretariat", corev1.ApiKeyMode_API_KEY_MODE_READ)
	if a := h.api(andreaKey, "/schulkern.core.v1.MasterDataService/ListPeople", `{"kind":"PERSON_KIND_STAFF"}`); a.Status != http.StatusOK {
		t.Fatalf("Andrea before: %+v", a)
	}
	unary(t, karin, "/schulkern.core.v1.MasterDataService/SetRoles", &corev1.SetRolesRequest{
		IdempotencyKey: uuid.New().String(), Id: h.userID(seed.Andrea), Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}, Seen: "SECRETARY",
	}, &corev1.SetRolesResponse{})
	if a := h.api(andreaKey, "/schulkern.core.v1.MasterDataService/ListPeople", `{"kind":"PERSON_KIND_STAFF"}`); a.Status != http.StatusForbidden || a.Code != "PERMISSION_DENIED" {
		t.Fatalf("Andrea after her role was taken: %+v", a)
	}
}

// @UJ-11.E25
func TestAPI_validityAndHardStops(t *testing.T) {
	h := apiHarness(t, "")
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	main := h.apiKey(karin, "Claude Datenübernahme", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	burst := h.apiKey(karin, "Viele Aufrufe", corev1.ApiKeyMode_API_KEY_MODE_READ)
	lukas := h.rpcAs(seed.Lukas)
	lukasKey := h.apiKey(lukas, "Unterrichtsplanung", corev1.ApiKeyMode_API_KEY_MODE_READ)
	andreaCookies := h.fullSession(seed.Andrea)
	_, ticket := h.ticket(andreaCookies)
	andrea := testfx.NewRPC(t, h.upgrade(h.ready.URL, ticket))
	andreaKey := h.apiKey(andrea, "Sekretariat", corev1.ApiKeyMode_API_KEY_MODE_READ)
	whoAmI := "/schulkern.core.v1.SessionService/WhoAmI"

	// A step-up action: 412 with the way forward, nothing changed.
	lukasID := h.userID(seed.Lukas)
	if a := h.api(main, "/schulkern.core.v1.MasterDataService/SetRoles", `{"id":"`+lukasID+`","roles":["ROLE_TEACHER","ROLE_SECRETARY"]}`,
		"Idempotency-Key", uuid.New().String()); a.Status != http.StatusPreconditionFailed || a.Code != "FAILED_PRECONDITION" ||
		a.Reason != "step_up_required" || !strings.Contains(a.Next, "browser") {
		t.Fatalf("SetRoles: %+v", a)
	}
	if a := h.api(lukasKey, whoAmI, `{}`); a.Status != http.StatusOK || !slices.Equal(toStrings(a.Body["roles"]), []string{"ROLE_TEACHER"}) {
		t.Fatalf("Lukas's roles after the refused SetRoles: %+v", a)
	}
	// What stays in the browser.
	for _, m := range []string{"/schulkern.account.v1.AccountService/CreateApiKey", "/schulkern.events.v1.EventService/Subscribe"} {
		if a := h.api(main, m, `{}`); a.Status != http.StatusForbidden || a.Reason != "browser_only" {
			t.Fatalf("%s: %+v", m, a)
		}
	}
	// The API access and the sign-in stay in the browser.
	if a := h.api(main, "/schulkern.core.v1.SettingsService/SaveSchoolSettings", `{"apiAccess":"API_ACCESS_OFF"}`,
		"Idempotency-Key", uuid.New().String()); a.Status != http.StatusForbidden || a.Reason != "browser_only" {
		t.Fatalf("SaveSchoolSettings api_access through a key: %+v", a)
	}
	// A body over 512 KiB: 413, nothing runs.
	big := `{"firstName":"` + strings.Repeat("a", 600<<10) + `"}`
	if a := h.api(main, createStudent, big, "Idempotency-Key", uuid.New().String()); a.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("a body of 600 KiB: %+v", a)
	}
	// The 41st call without a pause (the rate is per key and per person: a full bucket of Karin first).
	if code, _ := h.call("POST", "/clock", `{"advance":"2s"}`); code != http.StatusOK {
		t.Fatalf("/clock: %d", code)
	}
	for i := range 40 {
		if a := h.api(burst, whoAmI, `{}`); a.Status != http.StatusOK {
			t.Fatalf("call %d: %+v", i+1, a)
		}
	}
	if a := h.api(burst, whoAmI, `{}`); a.Status != http.StatusTooManyRequests || a.Code != "RESOURCE_EXHAUSTED" || a.Retry < 1 {
		t.Fatalf("the 41st call: %+v", a)
	}
	// The access switched off, then on again.
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_OFF)
	if a := h.api(main, whoAmI, `{}`); a.Status != http.StatusForbidden || a.Reason != "api_disabled" || a.Next == "" {
		t.Fatalf("the access off: %+v", a)
	}
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	// A locked account: 401, and the key stays dead after the unlock.
	unary(t, karin, "/schulkern.core.v1.MasterDataService/LockAccount", &corev1.LockAccountRequest{IdempotencyKey: uuid.New().String(), Id: lukasID}, &corev1.LockAccountResponse{})
	if a := h.api(lukasKey, whoAmI, `{}`); a.Status != http.StatusUnauthorized {
		t.Fatalf("a locked account: %+v", a)
	}
	unary(t, karin, "/schulkern.core.v1.MasterDataService/UnlockAccount", &corev1.UnlockAccountRequest{IdempotencyKey: uuid.New().String(), Id: lukasID}, &corev1.UnlockAccountResponse{})
	if a := h.api(lukasKey, whoAmI, `{}`); a.Status != http.StatusUnauthorized {
		t.Fatalf("after the unlock: %+v", a)
	}
	// Alle Sitzungen abmelden.
	// Her own socket closes with 1008 before the answer arrives, so the call is only sent.
	andrea.Open("/schulkern.account.v1.AccountService/EndAllSessions", &accountv1.EndAllSessionsRequest{IdempotencyKey: uuid.New().String()})
	testfx.Eventually(t, "Andrea's key ends with her sessions", func() bool {
		a := h.api(andreaKey, whoAmI, `{}`)
		return a.Status == http.StatusUnauthorized && a.Code == "UNAUTHENTICATED"
	})
	// 30 days on, the key has expired.
	if code, _ := h.call("POST", "/clock", `{"advance":"720h"}`); code != http.StatusOK {
		t.Fatalf("/clock: %d", code)
	}
	if a := h.api(main, whoAmI, `{}`); a.Status != http.StatusUnauthorized {
		t.Fatalf("after 30 days: %+v", a)
	}
	// No key, no answer.
	if a := h.api("", whoAmI, `{}`); a.Status != http.StatusUnauthorized {
		t.Fatalf("without a key: %+v", a)
	}
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// Every RPC × every persona answers the same allow or deny through /api/v1 as over the socket (REQ-TECH-RPC-014, the
// authorization matrix of REQ-TECH-QA-008): denied by authz on one, denied on the other. A key never reaches what
// stays in the browser, and a stream is never in the API.
func TestAPI_everyRPCTimesEveryPersonaAsOverTheSocket(t *testing.T) {
	// Every feature is on: one that is off answers UNIMPLEMENTED both ways, which compares nothing.
	h := apiHarness(t, "epochs,schedules,comm,meals,learning,health,logins,absences,bus,care,safety")
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	type persona struct {
		rpc *testfx.RPC
		key string
	}
	people := map[string]persona{}
	for _, p := range seed.People() {
		if p.Status != "ACTIVE" {
			continue // Nora has not accepted her invitation yet
		}
		rpc := karin
		if p.Persona != seed.Karin.Persona {
			rpc = h.rpcAs(p)
		}
		people[p.Persona] = persona{rpc: rpc, key: h.apiKey(rpc, "Matrix", corev1.ApiKeyMode_API_KEY_MODE_WRITE)}
	}
	methods := authz.RPCs()
	slices.Sort(methods)
	calls, denied, allowed := 0, 0, 0
	for _, name := range slices.Sorted(mapKeys(people)) {
		p := people[name]
		for _, m := range methods {
			desc := methodDesc(t, m)
			if calls++; calls%20 == 0 {
				// The rate limit refills with the clock of the test build: 20 calls a second.
				if code, _ := h.call("POST", "/clock", `{"advance":"1s"}`); code != http.StatusOK {
					t.Fatalf("/clock: %d", code)
				}
			}
			a := h.api(p.key, m, `{}`)
			if a.Code == "UNIMPLEMENTED" {
				t.Fatalf("%s is not served: every feature must be on, or the comparison says nothing about it", m)
			}
			// The API marks a refusal of authz with its own reason; a refusal of a service has another.
			apiDenied := a.Status == http.StatusForbidden && a.Reason == "permission_denied"
			if desc.IsStreamingServer() || desc.IsStreamingClient() {
				if !apiDenied && a.Reason != "browser_only" {
					t.Errorf("%s for %s: a stream answers %+v", m, name, a)
				}
				continue
			}
			code, msg := p.rpc.Unary(m, dynamicpb.NewMessage(desc.Input()), dynamicpb.NewMessage(desc.Output()))
			socketDenied := code == 7 && msg == "permission denied"
			if socketDenied {
				denied++
			} else {
				allowed++
			}
			if apiDenied != socketDenied {
				t.Errorf("%s for %s: through the API denied %v (%+v), over the socket %v (%d %s)", m, name, apiDenied, a, socketDenied, code, msg)
			}
			if !socketDenied && authz.BrowserOnlyRPC(m) && a.Reason != "browser_only" {
				t.Errorf("%s for %s: goes through a key: %+v", m, name, a)
			}
		}
	}
	// The matrix holds both answers for every persona together; an empty run proves nothing.
	if len(people) != 9 || denied < 500 || allowed < 300 {
		t.Fatalf("%d personas, %d denied, %d allowed calls", len(people), denied, allowed)
	}
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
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
