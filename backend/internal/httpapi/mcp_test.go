package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The MCP server (slice 1D.22; REQ-TECH-RPC-016): the protocol of the revision 2026-07-28 on the real handler and the
// real services of apiSite, and the tools against the API they wrap.

// mcpAnswer is the HTTP status and the JSON-RPC message of an answer.
type mcpAnswer struct {
	status int
	header http.Header
	msg    struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  map[string]any  `json:"result"`
		Error   *struct {
			Code    int            `json:"code"`
			Message string         `json:"message"`
			Data    map[string]any `json:"data"`
		} `json:"error"`
	}
	raw []byte
}

// mcpRaw posts a body to /mcp with the key and the headers.
func (s *apiSite) mcpRaw(key, body string, headers ...string) mcpAnswer {
	s.t.Helper()
	req := httptest.NewRequest("POST", MCPPath, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	res := rec.Result()
	a := mcpAnswer{status: res.StatusCode, header: res.Header}
	a.raw, _ = io.ReadAll(res.Body)
	if len(a.raw) > 0 {
		if err := json.Unmarshal(a.raw, &a.msg); err != nil {
			s.t.Fatalf("not JSON: %s", a.raw)
		}
	}
	return a
}

// mcp sends a request of the revision as a client does: _meta and the matching headers.
func (s *apiSite) mcp(key, method string, params map[string]any) mcpAnswer {
	s.t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{metaVersion: MCPVersion, metaCapabilities: map[string]any{}}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	headers := []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", method}
	if n, ok := params["name"].(string); ok && method == "tools/call" {
		headers = append(headers, "Mcp-Name", n)
	}
	if u, ok := params["uri"].(string); ok && method == "resources/read" {
		headers = append(headers, "Mcp-Name", u)
	}
	return s.mcpRaw(key, string(body), headers...)
}

// tool calls a tool and returns its structured content and isError.
func (s *apiSite) tool(key, name string, args map[string]any) (map[string]any, bool) {
	s.t.Helper()
	a := s.mcp(key, "tools/call", map[string]any{"name": name, "arguments": args})
	if a.status != http.StatusOK || a.msg.Error != nil {
		s.t.Fatalf("%s: %d %s", name, a.status, a.raw)
	}
	content, _ := a.msg.Result["structuredContent"].(map[string]any)
	isError, _ := a.msg.Result["isError"].(bool)
	text := a.msg.Result["content"].([]any)[0].(map[string]any)["text"].(string)
	var again map[string]any
	if err := json.Unmarshal([]byte(text), &again); err != nil || len(again) != len(content) {
		s.t.Fatalf("%s: the text is not the structured content: %s", name, text)
	}
	return content, isError
}

func TestMCP_theProtocol(t *testing.T) {
	s := newAPISite(t, nil)
	s.api.SetBuild("0.1.42")
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeWrite, authz.RoleSchoolAdmin)

	// server/discover: the version, the capabilities, serverInfo, resultType and the cache fields.
	d := s.mcp(key, "server/discover", nil)
	r := d.msg.Result
	if d.status != http.StatusOK || d.header.Get("Content-Type") != "application/json" || r["resultType"] != "complete" ||
		r["cacheScope"] != "private" || r["ttlMs"].(float64) != float64(mcpTTL) || string(d.msg.ID) != "7" {
		t.Fatalf("discover: %d %s", d.status, d.raw)
	}
	if v := r["supportedVersions"].([]any); len(v) != 1 || v[0] != MCPVersion {
		t.Fatalf("versions: %v", v)
	}
	if info := r["_meta"].(map[string]any)[metaServerInfo].(map[string]any); info["name"] != "Schulkern" || info["version"] != "0.1.42" {
		t.Fatalf("serverInfo: %v", info)
	}
	// tools/list: the same order every time.
	l := s.mcp(key, "tools/list", nil)
	var names []string
	for _, tl := range l.msg.Result["tools"].([]any) {
		names = append(names, tl.(map[string]any)["name"].(string))
	}
	if !slices.Equal(names, []string{"whoami", "find_methods", "describe_method", "call", "import_file"}) || l.msg.Result["cacheScope"] != "private" {
		t.Fatalf("tools: %v", names)
	}
	// ping, resources.
	if p := s.mcp(key, "ping", nil); p.msg.Result["resultType"] != "complete" {
		t.Fatalf("ping: %s", p.raw)
	}
	rl := s.mcp(key, "resources/list", nil)
	if res := rl.msg.Result["resources"].([]any); len(res) != 5 || res[0].(map[string]any)["uri"] != "schulkern://guide/start" {
		t.Fatalf("resources: %s", rl.raw)
	}
	for uri, doc := range map[string]apidocs.Document{"schulkern://guide/start": apidocs.GuideStart, "schulkern://guide/warnings": apidocs.GuideWarnings,
		"schulkern://guide/glossary": apidocs.GuideGlossary, "schulkern://guide/import": apidocs.GuideImport, "schulkern://personas": apidocs.Personas} {
		want := doc.Bytes()
		rr := s.mcp(key, "resources/read", map[string]any{"uri": uri})
		c := rr.msg.Result["contents"].([]any)[0].(map[string]any)
		if c["text"] != string(want) || c["mimeType"] != "text/markdown" || rr.msg.Result["ttlMs"] == nil || len(want) == 0 {
			t.Fatalf("%s: %s", uri, rr.raw)
		}
	}
	if !strings.Contains(string(apidocs.GuideWarnings.Bytes()), "warnings") || !strings.Contains(string(apidocs.Personas.Bytes()), "UP-09") {
		t.Fatal("the guides are not the sections")
	}
	if rr := s.mcp(key, "resources/read", map[string]any{"uri": "schulkern://nothing"}); rr.msg.Error == nil || rr.msg.Error.Code != rpcInvalidParams {
		t.Fatalf("an unknown resource: %s", rr.raw)
	}

	s.clock.Advance(time.Minute) // full buckets again
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	call := `{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"whoami","arguments":{},` + meta + `}}`
	full := []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "tools/call", "Mcp-Name", "whoami"}
	for _, tc := range []struct {
		name    string
		body    string
		headers []string
		status  int
		code    int
	}{
		{"no Mcp-Method", call, []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Name", "whoami"}, 400, rpcHeaderMismatch},
		{"another Mcp-Method", call, []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "tools/list", "Mcp-Name", "whoami"}, 400, rpcHeaderMismatch},
		{"another Mcp-Name", call, []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "tools/call", "Mcp-Name", "call"}, 400, rpcHeaderMismatch},
		{"no Mcp-Name", call, full[:4], 400, rpcHeaderMismatch},
		{"another version header", call, []string{"MCP-Protocol-Version", "2025-11-25", "Mcp-Method", "tools/call", "Mcp-Name", "whoami"}, 400, rpcHeaderMismatch},
		{"no version header", call, full[2:], 400, rpcHeaderMismatch},
		{"a name not ASCII", call, []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "tools/call", "Mcp-Name", "=?base64?!!?="}, 400, rpcHeaderMismatch},
		{"an old version in _meta", strings.Replace(call, `"2026-07-28"`, `"2025-03-26"`, 1), full, 400, rpcUnsupported},
		{"no capabilities", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`, []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "tools/list"}, 400, rpcInvalidParams},
		{"a version that is no string", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":7}}}`, nil, 400, rpcInvalidParams},
		{"the modern header without _meta", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, []string{"MCP-Protocol-Version", MCPVersion}, 400, rpcInvalidParams},
		{"an unknown header version", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, []string{"MCP-Protocol-Version", "2024-01-01"}, 400, rpcUnsupported},
		{"broken JSON", `{"jsonrpc":`, nil, 400, rpcParseError},
		{"a batch", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, nil, 400, rpcInvalidRequest},
		{"no jsonrpc", `{"id":1,"method":"ping"}`, nil, 400, rpcInvalidRequest},
		{"a null id", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, nil, 400, rpcInvalidRequest},
		{"a fractional id", `{"jsonrpc":"2.0","id":1.5,"method":"ping"}`, nil, 400, rpcInvalidRequest},
		{"params no object", `{"jsonrpc":"2.0","id":1,"method":"ping","params":[1]}`, nil, 400, rpcInvalidParams},
		{"a body no object", `"x"`, nil, 400, rpcInvalidRequest},
		{"an unknown method", `{"jsonrpc":"2.0","id":1,"method":"prompts/list","params":{` + meta + `}}`, []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "prompts/list"}, 200, rpcMethodNotFound},
	} {
		a := s.mcpRaw(key, tc.body, tc.headers...)
		if a.status != tc.status || a.msg.Error == nil || a.msg.Error.Code != tc.code {
			t.Fatalf("%s: %d %s", tc.name, a.status, a.raw)
		}
	}
	if a := s.mcpRaw(key, strings.Replace(call, `"2026-07-28"`, `"2025-03-26"`, 1), full...); a.msg.Error.Data["requested"] != "2025-03-26" ||
		len(a.msg.Error.Data["supported"].([]any)) != 1 {
		t.Fatalf("the supported versions: %s", a.raw)
	}
	// The name in the base64 form of the specification.
	b64 := []string{"MCP-Protocol-Version", MCPVersion, "Mcp-Method", "tools/call", "Mcp-Name", "=?base64?" + base64.StdEncoding.EncodeToString([]byte("whoami")) + "?="}
	if a := s.mcpRaw(key, call, b64...); a.status != 200 || a.msg.Result["isError"] != false || string(a.msg.ID) != `"a"` {
		t.Fatalf("base64 name: %d %s", a.status, a.raw)
	}
	// A notification: 202, no body.
	if a := s.mcpRaw(key, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); a.status != http.StatusAccepted || len(a.raw) != 0 {
		t.Fatalf("notification: %d %s", a.status, a.raw)
	}

	s.clock.Advance(time.Minute) // full buckets again
	// An older client: initialize answered statelessly, then its requests without _meta.
	ini := s.mcpRaw(key, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`)
	if ini.status != 200 || ini.msg.Result["protocolVersion"] != "2025-06-18" || ini.header.Get("Mcp-Session-Id") != "" ||
		ini.msg.Result["serverInfo"].(map[string]any)["name"] != "Schulkern" {
		t.Fatalf("initialize: %s", ini.raw)
	}
	if ini := s.mcpRaw(key, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`); ini.msg.Result["protocolVersion"] != "2025-11-25" {
		t.Fatalf("initialize with an unknown version: %s", ini.raw)
	}
	if a := s.mcpRaw(key, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, "MCP-Protocol-Version", "2025-06-18"); len(a.msg.Result["tools"].([]any)) != 5 {
		t.Fatalf("legacy tools/list: %s", a.raw)
	}
	if a := s.mcpRaw(key, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"whoami"}}`); a.msg.Result["isError"] != false {
		t.Fatalf("legacy call without a version header: %s", a.raw)
	}

	// The other HTTP methods, the Origin, and no key.
	for _, m := range []string{"GET", "DELETE", "PUT"} {
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, httptest.NewRequest(m, MCPPath, nil))
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
			t.Fatalf("%s: %d", m, rec.Code)
		}
	}
	if a := s.mcpRaw(key, call, append(full, "Origin", "https://evil.example")...); a.status != http.StatusForbidden {
		t.Fatalf("another origin: %d", a.status)
	}
	if a := s.mcpRaw("", call, full...); a.status != http.StatusUnauthorized || a.header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("no key: %d %v", a.status, a.header)
	}
	// The last use names the channel.
	var channel string
	if err := s.pool.QueryRow(context.Background(), `SELECT last_used_channel FROM api_keys WHERE key_hash IS NOT NULL ORDER BY last_used_at DESC NULLS LAST LIMIT 1`).Scan(&channel); err != nil || channel != "mcp" {
		t.Fatalf("channel: %q %v", channel, err)
	}
}

func TestMCP_theTools(t *testing.T) {
	s := newAPISite(t, func(m string) bool { return m == "/schulkern.core.v1.ChoreService/ExportChoreGrid" })
	s.access(auth.APIAccessAll)
	karin := s.key(seed.Karin, auth.APIModeWrite, authz.RoleSchoolAdmin)
	read := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)

	who, isErr := s.tool(karin, "whoami", nil)
	person := who["person"].(map[string]any)
	if isErr || person["name"] != "Karin Tobler" || who["today"] != "2027-01-11" || who["key"].(map[string]any)["modeLabel"] != "Lesen und ändern" ||
		who["schoolYear"] == nil {
		t.Fatalf("whoami: %v", who)
	}
	if who, _ := s.tool(read, "whoami", nil); who["key"].(map[string]any)["mode"] != auth.APIModeRead {
		t.Fatalf("whoami of a read key: %v", who)
	}

	names := func(key, q string) []string {
		found, _ := s.tool(key, "find_methods", map[string]any{"query": q})
		var out []string
		for _, m := range found["methods"].([]any) {
			out = append(out, m.(map[string]any)["method"].(string))
		}
		return out
	}
	chores := names(karin, "chore")
	if !slices.Contains(chores, "schulkern.core.v1.ChoreService/ListChoreClasses") || slices.Contains(chores, "schulkern.core.v1.ChoreService/ExportChoreGrid") {
		t.Fatalf("chores (the disabled one left out): %v", chores)
	}
	// A key never sees the browser-only methods, and a read key only reads.
	if all := names(karin, ""); slices.Contains(all, "schulkern.account.v1.AccountService/CreateApiKey") || slices.Contains(all, "schulkern.events.v1.EventService/Subscribe") {
		t.Fatalf("browser only listed: %v", all)
	}
	for _, m := range names(read, "") {
		if !authz.ReadOnlyRPC("/" + m) {
			t.Fatalf("a read key lists the command %s", m)
		}
	}
	if found, _ := s.tool(karin, "find_methods", map[string]any{"query": "zzz nothing"}); found["total"].(float64) != 0 {
		t.Fatalf("no match: %v", found)
	}

	// describe_method: the long and the short name, the schemas, mayCall.
	doc, _ := s.tool(karin, "describe_method", map[string]any{"name": "ChoreService/ListChoreClasses"})
	req := doc["requestSchema"].(map[string]any)
	if doc["method"] != "schulkern.core.v1.ChoreService/ListChoreClasses" || doc["mayCall"] != true || doc["curl"] != nil ||
		req["$ref"] != "#/$defs/schulkern.core.v1.ListChoreClassesRequest" || req["$defs"].(map[string]any)["schulkern.core.v1.ListChoreClassesRequest"] == nil {
		t.Fatalf("describe: %v", doc)
	}
	resp := doc["responseSchema"].(map[string]any)
	raw, _ := json.Marshal(resp)
	if strings.Contains(string(raw), "#/components/") || len(resp["$defs"].(map[string]any)) < 2 {
		t.Fatalf("the response schema refers outside itself: %s", raw)
	}
	if doc, _ := s.tool(read, "describe_method", map[string]any{"name": "/schulkern.core.v1.ChoreService/AddChore"}); doc["mayCall"] != false {
		t.Fatalf("a command for a read key: %v", doc["mayCall"])
	}

	s.clock.Advance(time.Minute) // full buckets again
	// call: a read, an error as the tool's result, the idempotency key.
	if out, isErr := s.tool(karin, "call", map[string]any{"method": "schulkern.core.v1.SessionService/WhoAmI"}); isErr || out["email"] != seed.Karin.Email {
		t.Fatalf("call WhoAmI: %v", out)
	}
	if out, isErr := s.tool(read, "call", map[string]any{"method": "schulkern.core.v1.ChoreService/AddChore", "input": map[string]any{}}); !isErr ||
		out["reason"] != "read_only_key" || out["next_step"] == "" {
		t.Fatalf("a command with a read key: %v", out)
	}
	if out, isErr := s.tool(karin, "call", map[string]any{"method": "schulkern.account.v1.AccountService/SetAppearance", "input": map[string]any{}, "idempotency_key": uuid.New().String()}); !isErr || out["reason"] != "browser_only" {
		t.Fatalf("browser only: %v", out)
	}
	if out, isErr := s.tool(karin, "call", map[string]any{"method": "schulkern.core.v1.ChoreService/AddChore", "input": map[string]any{}, "idempotency_key": "nope"}); !isErr || out["reason"] != "idempotency_key" {
		t.Fatalf("a bad idempotency key: %v", out)
	}
	for _, args := range []map[string]any{
		{"method": "schulkern.core.v1.Nothing/Nothing"},
		{"method": "schulkern.core.v1.SessionService/WhoAmI", "input": []any{1}},
		{"method": "schulkern.core.v1.SessionService/WhoAmI", "idempotency_key": 5},
	} {
		if a := s.mcp(karin, "tools/call", map[string]any{"name": "call", "arguments": args}); a.msg.Error == nil || a.msg.Error.Code != rpcInvalidParams {
			t.Fatalf("%v: %s", args, a.raw)
		}
	}
	for _, p := range []map[string]any{
		{"name": "describe_method", "arguments": map[string]any{"name": "Nothing/Nothing"}},
		{"name": "find_methods", "arguments": map[string]any{"query": 5}},
		{"name": "nothing", "arguments": map[string]any{}},
		{"name": "whoami", "arguments": []any{}},
	} {
		if a := s.mcp(karin, "tools/call", p); a.msg.Error == nil || a.msg.Error.Code != rpcInvalidParams {
			t.Fatalf("%v: %s", p, a.raw)
		}
	}
}

// For every persona the reads find_methods lists answer through call as through /api/v1, and a read the API refuses
// with the rights is not listed (the matrix of authz, through both doors).
func TestMCP_findAndCallAreTheAPIForEveryPersona(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	for _, p := range []seed.Person{seed.Karin, seed.Andrea, seed.Lukas, seed.Mirjam} {
		s.clock.Advance(time.Minute)
		key := s.key(p, auth.APIModeRead, p.Roles)
		found, _ := s.tool(key, "find_methods", map[string]any{"query": ""})
		listed := map[string]bool{}
		// find_methods lists at most mcpFindMax methods: a longer list would count the missing ones as refused below.
		if found["total"].(float64) != float64(len(found["methods"].([]any))) || len(found["methods"].([]any)) >= mcpFindMax {
			t.Fatalf("find_methods lists %d of %v methods: ask per service before the matrix grows past %d", len(found["methods"].([]any)), found["total"], mcpFindMax)
		}
		for _, m := range found["methods"].([]any) {
			listed[m.(map[string]any)["method"].(string)] = true
		}
		s.api.mu.RLock()
		var methods []string
		for full := range s.api.methods {
			methods = append(methods, full)
		}
		s.api.mu.RUnlock()
		slices.Sort(methods)
		for _, full := range methods {
			if !authz.ReadOnlyRPC(full) || authz.BrowserOnlyRPC(full) {
				continue
			}
			name := strings.TrimPrefix(full, "/")
			res, e, _ := s.call(name, key, "{}")
			out, isErr := s.tool(key, "call", map[string]any{"method": name})
			if isErr != (res.StatusCode != http.StatusOK) || (isErr && (out["code"] != e.Code || out["reason"] != e.Reason)) {
				t.Fatalf("%s %s: API %d %+v, MCP %v", p.Persona, name, res.StatusCode, e, out)
			}
			if denied := res.StatusCode == http.StatusForbidden && e.Reason == "permission_denied"; denied == listed[name] {
				t.Fatalf("%s %s: listed %v, API %d %s", p.Persona, name, listed[name], res.StatusCode, e.Reason)
			}
		}
	}
}

func TestMCP_helpers(t *testing.T) {
	for v, want := range map[string]bool{`"a"`: true, `1`: true, `-3`: true, `null`: false, `1.5`: false, `{}`: false, `true`: false} {
		if validID(json.RawMessage(v)) != want {
			t.Fatalf("validID(%s)", v)
		}
	}
	if n, ok := headerName("=?base64?" + base64.StdEncoding.EncodeToString([]byte("Grüezi")) + "?="); !ok || n != "Grüezi" {
		t.Fatalf("base64: %q", n)
	}
	for _, bad := range []string{"", "a\tb", "ä"} {
		if _, ok := headerName(bad); ok {
			t.Fatalf("headerName(%q)", bad)
		}
	}
	d := readDocs([]byte(`{"methods":[{"service":"S","package":"p","name":"M","path":"/api/v1/p.S/M"},{"service":"S","package":"q","name":"M","path":"/api/v1/q.S/M"}]}`), []byte(`{}`))
	if _, ok := d.lookup("S/M"); ok {
		t.Fatal("an ambiguous short name resolves")
	}
	if m, ok := d.lookup("/q.S/M"); !ok || m.full != "/q.S/M" {
		t.Fatal("the gRPC name does not resolve")
	}
	if s := d.schema("/api/v1/p.S/M", true); s["$ref"] != "#/$defs/" {
		t.Fatalf("a method without schemas: %v", s)
	}
	if nonNil(nil) == nil {
		t.Fatal("nonNil")
	}
	a := NewAPI(nil, nil, nil, nil)
	if a.buildID() != "dev" {
		t.Fatal("the default build")
	}
}

// The log lines of the MCP endpoint never hold a key, a body, a name or a reason of a person.
func TestMCP_logLinesHoldNoSecrets(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	key := s.key(seed.Karin, auth.APIModeWrite, seed.Karin.Roles)
	s.tool(key, "call", map[string]any{"method": "schulkern.core.v1.ChoreService/AddChore", "input": map[string]any{"title": "Geheimer Titel Nora Keller", "reason": "Grund Lukas"}})
	s.tool(key, "find_methods", map[string]any{"query": "Geheimer Suchtext"})
	out := s.logs.String()
	if !strings.Contains(out, "mcp: request") {
		t.Fatalf("no request line: %q", out)
	}
	for _, secret := range []string{key, "Geheimer", "Nora", "Keller", "Lukas", "Authorization", "Bearer"} {
		if strings.Contains(out, secret) {
			t.Fatalf("the log holds %q:\n%s", secret, out)
		}
	}
}
