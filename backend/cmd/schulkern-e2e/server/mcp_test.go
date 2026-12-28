//go:build e2e

package server

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"uuid"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The MCP server on the real binary (slice 1D.22; REQ-TECH-RPC-016).

// mcpReply is the HTTP status, the headers and the JSON-RPC message of an answer of /mcp.
type mcpReply struct {
	Status int
	Header http.Header
	Result map[string]any `json:"result"`
	Error  *struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	} `json:"error"`
	Raw string
}

// mcpPost posts a body to /mcp with the key and the headers.
func (h *harness) mcpPost(method, key, body string, headers ...string) mcpReply {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.ready.URL+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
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
	r := mcpReply{Status: res.StatusCode, Header: res.Header, Raw: string(raw)}
	_ = json.Unmarshal(raw, &r)
	return r
}

// mcpTool calls a tool as a client of the revision does.
func (h *harness) mcpTool(key, tool string, args map[string]any) mcpReply {
	h.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": tool, "arguments": args,
		"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": map[string]any{}},
	}})
	return h.mcpPost("POST", key, string(body), "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/call", "Mcp-Name", tool)
}

// @UJ-13.E11
func TestMCP_protocolAndRightsErrors(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "")
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	karinKey := h.apiKey(karin, "Claude Datenübernahme", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	lukasKey := h.apiKey(h.rpcAs(seed.Lukas), "Unterrichtsplanung", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	students := func() int { return h.count(`SELECT count(*) FROM students`) }
	before := students()

	// Lukas: find_methods lists no CreateStudent, and its call is the tool's error.
	found := h.mcpTool(lukasKey, "find_methods", map[string]any{"query": "student"})
	if found.Status != http.StatusOK || found.Error != nil || strings.Contains(found.Raw, "MasterDataService/CreateStudent") {
		t.Fatalf("find_methods for Lukas: %s", found.Raw)
	}
	denied := h.mcpTool(lukasKey, "call", map[string]any{
		"method": "schulkern.core.v1.MasterDataService/CreateStudent", "idempotency_key": uuid.New().String(),
		"input": map[string]any{"firstName": "Mia", "lastName": "Beispiel", "locale": "de-CH", "grade": 5},
	})
	out, _ := denied.Result["structuredContent"].(map[string]any)
	if denied.Result["isError"] != true || out["code"] != "PERMISSION_DENIED" || out["reason"] != "permission_denied" {
		t.Fatalf("CreateStudent for Lukas: %s", denied.Raw)
	}

	// Karin: SetRoles needs the second factor, which a key never has.
	stepUp := h.mcpTool(karinKey, "call", map[string]any{
		"method": "schulkern.core.v1.MasterDataService/SetRoles", "idempotency_key": uuid.New().String(),
		"input": map[string]any{"id": h.userID(seed.Lukas), "roles": []string{"ROLE_TEACHER", "ROLE_SECRETARY"}},
	})
	out, _ = stepUp.Result["structuredContent"].(map[string]any)
	if stepUp.Result["isError"] != true || out["reason"] != "step_up_required" || !strings.Contains(out["next_step"].(string), "browser") {
		t.Fatalf("SetRoles: %s", stepUp.Raw)
	}
	// A method that does not exist.
	if r := h.mcpTool(karinKey, "call", map[string]any{"method": "schulkern.core.v1.MasterDataService/Nothing"}); r.Error == nil || r.Error.Code != -32602 {
		t.Fatalf("an unknown method: %s", r.Raw)
	}

	// The protocol: an old version, a header that is not the body's, broken JSON, no key, GET.
	old := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2025-03-26","io.modelcontextprotocol/clientCapabilities":{}}}}`
	if r := h.mcpPost("POST", karinKey, old, "MCP-Protocol-Version", "2025-03-26", "Mcp-Method", "tools/list"); r.Status != 400 || r.Error == nil || r.Error.Code != -32022 ||
		!strings.Contains(r.Raw, `"supported":["2026-07-28"]`) {
		t.Fatalf("an old version: %d %s", r.Status, r.Raw)
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	if r := h.mcpPost("POST", karinKey, list, "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/call"); r.Status != 400 || r.Error == nil || r.Error.Code != -32020 {
		t.Fatalf("a header mismatch: %d %s", r.Status, r.Raw)
	}
	if r := h.mcpPost("POST", karinKey, `{"jsonrpc":"2.0",`); r.Status != 400 || r.Error == nil || r.Error.Code != -32700 {
		t.Fatalf("broken JSON: %d %s", r.Status, r.Raw)
	}
	if r := h.mcpPost("POST", "", list, "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/list"); r.Status != 401 || r.Header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("no key: %d %v", r.Status, r.Header)
	}
	if r := h.mcpPost("GET", karinKey, ""); r.Status != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", r.Status)
	}
	if n := students(); n != before {
		t.Fatalf("%d students after the refusals, %d before", n, before)
	}
}

// A command over /mcp leaves the same trace as the same command over /api/v1: the rows of the admin trail carry
// the key's name (audit.Trace.Via) and the people concerned get the same notices.
func TestMCP_aCallLeavesTheSameTraceAndNoticesAsTheAPI(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "")
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	const name = "Claude Datenübernahme"
	key := h.apiKey(karin, name, corev1.ApiKeyMode_API_KEY_MODE_WRITE)

	var coaching corev1.GetCoachingResponse
	unary(t, karin, "/schulkern.core.v1.MasterDataService/GetCoaching", &corev1.GetCoachingRequest{}, &coaching)
	petra := slices.IndexFunc(coaching.Coaches, func(c *corev1.CoachSummary) bool { return c.Name == "Petra Lang" })
	lukas := slices.IndexFunc(coaching.Coaches, func(c *corev1.CoachSummary) bool { return c.Name == "Lukas Meier" })
	student := slices.IndexFunc(coaching.Coachees, func(c *corev1.Coachee) bool { return c.LastName == seed.Nora.LastName && c.Grade == 10 })
	if petra < 0 || lukas < 0 || student < 0 {
		t.Fatalf("Petra Lang %d, Lukas Meier %d, Nora %d", petra, lukas, student)
	}
	studentID := coaching.Coachees[student].StudentId
	const method = "schulkern.core.v1.MasterDataService/MoveCoachees"
	trail := func() (all, viaKey int) {
		return h.count(`SELECT count(*) FROM admin_audit_log`), h.count(`SELECT count(*) FROM admin_audit_log WHERE via_api_key = $1`, name)
	}
	notices := func() int { return h.count(`SELECT count(*) FROM notifications WHERE kind = 'core.coach_changed'`) }

	// Over MCP: Nora moves to Petra.
	all0, via0 := trail()
	n0 := notices()
	moved := h.mcpTool(key, "call", map[string]any{
		"method": method, "idempotency_key": uuid.New().String(),
		"input": map[string]any{"studentIds": []string{studentID}, "coachUserId": coaching.Coaches[petra].UserId},
	})
	if moved.Status != http.StatusOK || moved.Result["isError"] == true {
		t.Fatalf("MoveCoachees over MCP: %s", moved.Raw)
	}
	all1, via1 := trail()
	n1 := notices()
	mcpRows, mcpNotices := all1-all0, n1-n0
	if mcpRows < 1 || via1-via0 != mcpRows || mcpNotices < 1 {
		t.Fatalf("over MCP: %d rows of which %d carry the key's name, %d notices", mcpRows, via1-via0, mcpNotices)
	}

	// Over /api/v1: Nora moves back to Lukas.
	a := h.api(key, "/"+method, `{"studentIds":["`+studentID+`"],"coachUserId":"`+coaching.Coaches[lukas].UserId+`"}`, "Idempotency-Key", uuid.New().String())
	if a.Status != http.StatusOK {
		t.Fatalf("MoveCoachees over the API: %+v", a)
	}
	all2, via2 := trail()
	if apiRows := all2 - all1; apiRows != mcpRows || via2-via1 != mcpRows || notices()-n1 != mcpNotices {
		t.Fatalf("over the API: %d rows (%d with the key's name), %d notices; over MCP %d rows, %d notices",
			apiRows, via2-via1, notices()-n1, mcpRows, mcpNotices)
	}
}
