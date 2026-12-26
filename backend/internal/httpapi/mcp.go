package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
)

// The MCP server (slice 1D.22; REQ-TECH-RPC-016, ADR-29, API-AND-MCP §7): POST /mcp, Streamable HTTP of the MCP
// specification 2026-07-28, stateless, JSON-RPC 2.0 on the standard library. It is a second door to the JSON API, not
// a second API: the key, the limits, the body and the rate are the ones of /api/v1 (API.begin), and the tool call runs
// the very method of /api/v1 (API.slotted) with its hard stops, authz, idempotency, trail and notices.

const (
	// MCPPath is where the MCP server answers.
	MCPPath = "/mcp"
	// MCPVersion is the protocol revision the server speaks per request (_meta).
	MCPVersion = "2026-07-28"
	// mcpChannel is what the last use of a key names for this transport.
	mcpChannel = "mcp"
	// mcpTTL is how long a client may keep a list or a resource (ttlMs); the tools change only with a new build.
	mcpTTL = int64(time.Hour / time.Millisecond)
	// mcpFindMax is how many methods find_methods lists at most.
	mcpFindMax = 60
)

// mcpLegacyVersions are the revisions before the stateless one whose initialize the server answers, statelessly and
// with the same tools (Claude Code speaks them on its older runtime).
var mcpLegacyVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// The _meta keys of the specification.
const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo   = "io.modelcontextprotocol/serverInfo"
)

// The JSON-RPC error codes the server answers.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
	rpcHeaderMismatch = -32020
	rpcUnsupported    = -32022
)

// mcpInstructions is the guidance of discover and initialize.
const mcpInstructions = "Schulkern acts in the name of the person who owns the key, with exactly her rights. Start with whoami, " +
	"then find_methods and describe_method, then call. Read before you write; send every command with a new UUID as " +
	"idempotency_key and keep it for a retry. Errors and warnings come back as the tool result: read reason, message and " +
	"next_step. The guides are the resources schulkern://guide/start and schulkern://guide/warnings."

// SetBuild names the build the MCP server reports in serverInfo.
func (a *API) SetBuild(build string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.build = build
}

func (a *API) buildID() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.build == "" {
		return "dev"
	}
	return a.build
}

// mcpRoute registers POST /mcp and answers every other method with 405 (the GET stream of the earlier revisions is
// gone; the patterns name their method so they never conflict with "GET /").
func (a *API) mcpRoute(mux *http.ServeMux, origin string) {
	mux.HandleFunc("POST "+MCPPath, func(w http.ResponseWriter, r *http.Request) { a.serveMCP(w, r, origin) })
	for _, m := range []string{"GET", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		mux.HandleFunc(m+" "+MCPPath, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", "POST")
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusMethodNotAllowed, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: rpcInvalidRequest, Message: "Only POST: the MCP endpoint has no GET stream."}})
		})
	}
}

// rpcRequest is a JSON-RPC request or notification; ID is absent for a notification.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// mcpCall is one request on its way through the server.
type mcpCall struct {
	a      *API
	ctx    context.Context
	id     auth.APIIdentity
	hash   [32]byte
	req    rpcRequest
	params map[string]json.RawMessage
	legacy bool
	// origin is the installation's base URL (SCHULKERN_BASE_URL), for the links of a result; empty when unset.
	origin string
}

// serveMCP is POST /mcp: the Origin, then the key, the body and the rate as for /api/v1, then one JSON-RPC message.
func (a *API) serveMCP(w http.ResponseWriter, r *http.Request, origin string) {
	// DNS rebinding: a browser page of another site never reaches the endpoint (the specification's MUST).
	if o := r.Header.Get("Origin"); o != "" && (origin == "" || o != origin) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusForbidden, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: rpcInvalidRequest, Message: "The Origin is not this installation's."}})
		return
	}
	a.begin(w, r, mcpChannel, func(ctx context.Context, id auth.APIIdentity, hash [32]byte, body []byte) {
		c := &mcpCall{a: a, ctx: ctx, id: id, hash: hash, origin: strings.TrimRight(origin, "/")}
		status, resp := c.handle(r.Header, body)
		a.log.Info("mcp: request", "method", c.logMethod(), "key", id.KeyID, "status", status)
		if resp == nil {
			w.WriteHeader(status) // a notification: 202 without a body
			return
		}
		out, err := json.Marshal(resp)
		if err != nil {
			a.log.Error("mcp: an answer is not JSON", "class", "encode")
			writeJSON(w, http.StatusInternalServerError, rpcResponse{JSONRPC: "2.0", ID: c.req.ID, Error: &rpcError{Code: -32603, Message: "Internal error."}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(out)
	})
}

// logMethod is the JSON-RPC method for the log line when it is one the server knows (never a free text of a client).
func (c *mcpCall) logMethod() string {
	if _, ok := mcpMethods[c.req.Method]; ok {
		return c.req.Method
	}
	return "other"
}

var mcpMethods = map[string]bool{
	"server/discover": true, "initialize": true, "ping": true, "tools/list": true, "tools/call": true,
	"resources/list": true, "resources/read": true, "notifications/initialized": true,
}

// fail is a JSON-RPC error with its HTTP status.
func (c *mcpCall) fail(status, code int, msg string, data any) (int, *rpcResponse) {
	id := c.req.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return status, &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg, Data: data}}
}

// ok is a result with resultType and serverInfo (both in every result of the revision).
func (c *mcpCall) ok(result map[string]any) (int, *rpcResponse) {
	result["resultType"] = "complete"
	meta, _ := result["_meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	meta[metaServerInfo] = c.a.serverInfo()
	result["_meta"] = meta
	return http.StatusOK, &rpcResponse{JSONRPC: "2.0", ID: c.req.ID, Result: result}
}

func (a *API) serverInfo() map[string]any {
	return map[string]any{"name": "Schulkern", "version": a.buildID()}
}

// handle decodes and answers one message.
func (c *mcpCall) handle(h http.Header, body []byte) (int, *rpcResponse) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		return c.fail(http.StatusBadRequest, rpcInvalidRequest, "A batch is not supported: send one message per POST.", nil)
	}
	if !json.Valid(body) {
		return c.fail(http.StatusBadRequest, rpcParseError, "Parse error: the body is not JSON.", nil)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return c.fail(http.StatusBadRequest, rpcInvalidRequest, "Invalid request: one JSON-RPC object.", nil)
	}
	if err := json.Unmarshal(body, &c.req); err != nil {
		return c.fail(http.StatusBadRequest, rpcInvalidRequest, "Invalid request.", nil)
	}
	_, hasID := raw["id"]
	if c.req.JSONRPC != "2.0" || c.req.Method == "" || (hasID && !validID(c.req.ID)) {
		c.req.ID = nil
		return c.fail(http.StatusBadRequest, rpcInvalidRequest, "Invalid request: jsonrpc \"2.0\", a method and a string or integer id.", nil)
	}
	if !hasID {
		// A notification (notifications/initialized of an older client): accepted, nothing to answer.
		return http.StatusAccepted, nil
	}
	c.params = map[string]json.RawMessage{}
	if len(c.req.Params) > 0 && string(c.req.Params) != "null" {
		if err := json.Unmarshal(c.req.Params, &c.params); err != nil {
			return c.fail(http.StatusBadRequest, rpcInvalidParams, "Invalid params: an object.", nil)
		}
	}
	if status, resp := c.version(h); resp != nil {
		return status, resp
	}
	switch c.req.Method {
	case "server/discover":
		return c.ok(map[string]any{
			"supportedVersions": []string{MCPVersion},
			"capabilities":      map[string]any{"tools": map[string]any{}, "resources": map[string]any{}},
			"instructions":      mcpInstructions,
			"ttlMs":             mcpTTL, "cacheScope": "private",
		})
	case "initialize":
		return c.initialize()
	case "ping":
		return c.ok(map[string]any{})
	case "tools/list":
		return c.ok(map[string]any{"tools": mcpTools, "ttlMs": mcpTTL, "cacheScope": "private"})
	case "tools/call":
		return c.toolsCall()
	case "resources/list":
		list := make([]map[string]any, 0, len(mcpResources))
		for _, r := range mcpResources {
			list = append(list, map[string]any{"uri": r.uri, "name": r.name, "title": r.title, "description": r.description, "mimeType": "text/markdown"})
		}
		return c.ok(map[string]any{"resources": list, "ttlMs": mcpTTL, "cacheScope": "private"})
	case "resources/read":
		var uri string
		_ = json.Unmarshal(c.params["uri"], &uri)
		for _, r := range mcpResources {
			if r.uri == uri {
				return c.ok(map[string]any{
					"contents": []map[string]any{{"uri": r.uri, "mimeType": "text/markdown", "text": string(r.text.Bytes())}},
					"ttlMs":    mcpTTL, "cacheScope": "private",
				})
			}
		}
		return c.fail(http.StatusOK, rpcInvalidParams, "No such resource: see resources/list.", map[string]any{"uri": uri})
	}
	return c.fail(http.StatusOK, rpcMethodNotFound, "Method not found.", nil)
}

// validID reports whether a request ID is a string or an integer (never null).
func validID(id json.RawMessage) bool {
	if t := bytes.TrimSpace(id); len(t) > 0 && t[0] == '"' {
		var s string
		return json.Unmarshal(t, &s) == nil
	}
	var n json.Number
	d := json.NewDecoder(bytes.NewReader(id))
	d.UseNumber()
	if d.Decode(&n) != nil {
		return false
	}
	_, err := n.Int64()
	return err == nil
}

// version checks the protocol version: a request of the revision carries it in _meta and mirrors it and its method
// (and the tool or resource) in the headers; a request without it is one of an older client after initialize.
func (c *mcpCall) version(h http.Header) (int, *rpcResponse) {
	var meta map[string]json.RawMessage
	_ = json.Unmarshal(c.params["_meta"], &meta)
	headerVersion := h.Get("MCP-Protocol-Version")
	raw, modern := meta[metaVersion]
	if !modern {
		switch {
		case c.req.Method == "initialize":
		case headerVersion == MCPVersion:
			return c.fail(http.StatusBadRequest, rpcInvalidParams, "Invalid params: _meta needs "+metaVersion+" and "+metaCapabilities+".", nil)
		case headerVersion != "" && !slices.Contains(mcpLegacyVersions, headerVersion):
			return c.fail(http.StatusBadRequest, rpcUnsupported, "Unsupported protocol version", map[string]any{"supported": []string{MCPVersion}, "requested": headerVersion})
		}
		c.legacy = true
		return 0, nil
	}
	var v string
	if json.Unmarshal(raw, &v) != nil || v == "" {
		return c.fail(http.StatusBadRequest, rpcInvalidParams, "Invalid params: "+metaVersion+" is a string.", nil)
	}
	if v != MCPVersion {
		return c.fail(http.StatusBadRequest, rpcUnsupported, "Unsupported protocol version", map[string]any{"supported": []string{MCPVersion}, "requested": v})
	}
	if _, ok := meta[metaCapabilities]; !ok {
		return c.fail(http.StatusBadRequest, rpcInvalidParams, "Invalid params: _meta needs "+metaCapabilities+".", nil)
	}
	mismatch := func(what string) (int, *rpcResponse) {
		return c.fail(http.StatusBadRequest, rpcHeaderMismatch, "Header mismatch: "+what+" is missing or does not match the body.", nil)
	}
	if headerVersion != v {
		return mismatch("MCP-Protocol-Version")
	}
	if h.Get("Mcp-Method") != c.req.Method {
		return mismatch("Mcp-Method")
	}
	if c.req.Method == "tools/call" || c.req.Method == "resources/read" {
		key := "name"
		if c.req.Method == "resources/read" {
			key = "uri"
		}
		var want string
		_ = json.Unmarshal(c.params[key], &want)
		got, ok := headerName(h.Get("Mcp-Name"))
		if !ok || got != want {
			return mismatch("Mcp-Name")
		}
	}
	return 0, nil
}

// headerName decodes the value of Mcp-Name: plain visible ASCII, or the sentinel "=?base64?…?=".
func headerName(v string) (string, bool) {
	if strings.HasPrefix(v, "=?base64?") && strings.HasSuffix(v, "?=") && len(v) >= len("=?base64??=") {
		b, err := base64.StdEncoding.DecodeString(v[len("=?base64?") : len(v)-2])
		return string(b), err == nil
	}
	for _, r := range v {
		if r < 0x20 || r > 0x7e {
			return "", false
		}
	}
	return v, v != ""
}

// initialize answers an older client's handshake statelessly: no session, the same tools on every later request.
func (c *mcpCall) initialize() (int, *rpcResponse) {
	var asked string
	_ = json.Unmarshal(c.params["protocolVersion"], &asked)
	version := mcpLegacyVersions[0]
	if slices.Contains(mcpLegacyVersions, asked) {
		version = asked
	}
	return c.ok(map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}},
		"serverInfo":      c.a.serverInfo(),
		"instructions":    mcpInstructions,
	})
}

// The tools, in a fixed order (the specification asks for a deterministic tools/list).
var mcpTools = []map[string]any{
	{
		"name": "whoami", "title": "Who am I",
		"description": "Who the key acts as: the person, her roles of now that the key holds, the key's name and mode, the school year and the school's date of today. Call it first.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": true},
	},
	{
		"name": "find_methods", "title": "Find methods",
		"description": "Lists the methods of the Schulkern API this key may call, one line each (name, summary, whether it reads or changes data). Words of the query must all occur in the method's name or summary (case does not matter); an empty query lists every method the key may call.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"query": map[string]any{"type": "string", "description": "Words to look for, e.g. \"class\" or \"student create\"."},
		}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": true},
	},
	{
		"name": "describe_method", "title": "Describe a method",
		"description": "Everything about one method: purpose, rights (roles, read only, browser only, step-up), whether this key may call it, the errors and warnings it answers, an example request and the JSON Schema of the request and of the response.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"name": map[string]any{"type": "string", "description": "The method as find_methods names it, e.g. \"schulkern.core.v1.MasterDataService/ListClasses\" or \"MasterDataService/ListClasses\"."},
		}, "required": []string{"name"}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": true},
	},
	{
		"name": "call", "title": "Call a method",
		"description": "Calls one method of the Schulkern API in the person's name, exactly as POST /api/v1/{method}: the same rights, limits, audit trail and notices. The result is the response as JSON; an error or a refusal is a result with isError and {code, reason, message, next_step, fields}. A command needs idempotency_key: a new UUID per intended change, the same one for a retry.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"method":          map[string]any{"type": "string", "description": "The method as find_methods names it."},
			"input":           map[string]any{"type": "object", "description": "The request as JSON (describe_method gives its schema); {} when it has no fields."},
			"idempotency_key": map[string]any{"type": "string", "description": "A UUID for a command (the header Idempotency-Key of the API)."},
			"dry_run":         map[string]any{"type": "boolean", "description": "true: only check what the call would do and change nothing (the header Schulkern-Dry-Run: 1); a method without a dry run answers dry_run_unsupported. describe_method says dryRun."},
		}, "required": []string{"method"}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false},
	},
	{
		"name": "import_file", "title": "Import files",
		"description": "Takes over people from the roster files of the old system (kind roster: students.csv and staff.csv as text, each at most 120 KiB). With dry_run true (the default) it only checks: the answer is the run_id, the counts, the problems with file, line and column, and the link to the page Personen-Import, where the person applies the run. A dry run stores the run and replaces your previous dry run (a key that only reads too); it changes no person. With dry_run false it asks to apply the run, which needs a second factor and so is only done in the browser: the answer is step_up_required with the same link. Without run_id, dry_run false first stores a new dry run of the files (replacing your previous one) and asks to apply that one. Read the report with the person before she applies it.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"kind":    map[string]any{"type": "string", "enum": []string{"roster"}, "description": "The kind of the files; only roster."},
			"files":   map[string]any{"type": "object", "description": "The files as text: {\"students.csv\": \"…\", \"staff.csv\": \"…\"}, UTF-8, the separator ; or ,.", "additionalProperties": map[string]any{"type": "string"}},
			"dry_run": map[string]any{"type": "boolean", "description": "true (default): check only. false: ask to apply (the person does it in the browser)."},
			"run_id":  map[string]any{"type": "string", "description": "With dry_run false: the run of an earlier dry run; without it the files are checked first."},
		}, "required": []string{"kind"}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false},
	},
}

// mcpResource is one guide the server serves.
type mcpResource struct {
	uri, name, title, description string
	text                          apidocs.Document
}

var mcpResources = []mcpResource{
	{"schulkern://guide/start", "guide-start", "Working with the Schulkern API", "Set-up, the order read, dry run, write, check, what never goes through a key, the limits and a worked example.", apidocs.GuideStart},
	{"schulkern://guide/warnings", "guide-warnings", "Errors and warnings", "How errors, reasons and warnings look and how to retry with an override or a request.", apidocs.GuideWarnings},
	{"schulkern://guide/glossary", "guide-glossary", "Glossary", "The Swiss school terms and their names in the API.", apidocs.GuideGlossary},
	{"schulkern://guide/import", "guide-import", "Importing people", "The roster files, the dry run with import_file, the report and applying it in the browser.", apidocs.GuideImport},
	{"schulkern://personas", "personas", "Personas", "The fictional people of the Spiel-Schule for examples.", apidocs.Personas},
}

// toolsCall runs one tool. A malformed call (an unknown tool, an unknown method, arguments of the wrong form) is the
// JSON-RPC error -32602; whatever the method answers, an error included, is the tool's result.
func (c *mcpCall) toolsCall() (int, *rpcResponse) {
	var name string
	_ = json.Unmarshal(c.params["name"], &name)
	var args map[string]json.RawMessage
	if raw := c.params["arguments"]; len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: arguments is an object.", nil)
		}
	}
	str := func(key string) (string, bool) {
		raw, ok := args[key]
		if !ok {
			return "", true
		}
		var s string
		return s, json.Unmarshal(raw, &s) == nil
	}
	switch name {
	case "whoami":
		return c.whoami()
	case "find_methods":
		q, ok := str("query")
		if !ok {
			return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: query is a string.", nil)
		}
		return c.toolResult(c.find(q), false)
	case "describe_method":
		n, _ := str("name")
		m, ok := docs().lookup(n)
		if !ok {
			return c.fail(http.StatusOK, rpcInvalidParams, "No such method: use find_methods.", map[string]any{"name": n})
		}
		return c.toolResult(c.describe(m), false)
	case "call":
		n, _ := str("method")
		m, ok := docs().lookup(n)
		if !ok {
			return c.fail(http.StatusOK, rpcInvalidParams, "No such method: use find_methods.", map[string]any{"method": n})
		}
		key, ok := str("idempotency_key")
		if !ok {
			return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: idempotency_key is a string.", nil)
		}
		input := json.RawMessage("{}")
		if raw, has := args["input"]; has && string(raw) != "null" {
			if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '{' {
				return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: input is an object.", nil)
			}
			input = raw
		}
		dry := false
		if raw, has := args["dry_run"]; has && string(raw) != "null" && json.Unmarshal(raw, &dry) != nil {
			return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: dry_run is a boolean.", nil)
		}
		status, body := c.run(m.full, input, key, dry)
		return c.apiResult(status, body)
	case "import_file":
		return c.importFile(args)
	}
	return c.fail(http.StatusOK, rpcInvalidParams, "No such tool: see tools/list.", map[string]any{"name": name})
}

// run calls one method through the path of /api/v1 and returns its HTTP status and JSON.
func (c *mcpCall) run(fullMethod string, input []byte, idempotencyKey string, dry bool) (int, []byte) {
	ctx := context.WithValue(c.ctx, headerKey{}, strings.TrimSpace(idempotencyKey))
	ctx = context.WithValue(ctx, dryKey{}, dry)
	out := &bufferedResponse{header: http.Header{}}
	c.a.slotted(ctx, out, c.hash, c.id, fullMethod, input)
	if out.status == 0 || out.overflow {
		if out.overflow {
			c.a.log.Error("mcp: an answer is too large", "method", fullMethod, "class", "size")
			w := &bufferedResponse{header: http.Header{}}
			writeAnswerTooLarge(w)
			return http.StatusUnprocessableEntity, w.body.Bytes()
		}
		w := &bufferedResponse{header: http.Header{}}
		writeAPIStatus(w, http.StatusInternalServerError, codes.Internal, "internal", 0)
		return http.StatusInternalServerError, w.body.Bytes()
	}
	return out.status, out.body.Bytes()
}

// apiResult turns an answer of the API into the tool's result.
func (c *mcpCall) apiResult(status int, body []byte) (int, *rpcResponse) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		v = map[string]any{}
	}
	return c.toolResult(v, status != http.StatusOK)
}

// toolResult is a CallToolResult: the JSON as text (for older clients) and as structuredContent.
func (c *mcpCall) toolResult(v any, isError bool) (int, *rpcResponse) {
	text, err := json.Marshal(v)
	if err != nil {
		text = []byte("{}")
	}
	return c.ok(map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(text)}},
		"structuredContent": v,
		"isError":           isError,
	})
}

// whoami is WhoAmI through the API, the key and the school year.
func (c *mcpCall) whoami() (int, *rpcResponse) {
	status, body := c.run("/schulkern.core.v1.SessionService/WhoAmI", []byte("{}"), "", false)
	if status != http.StatusOK {
		return c.apiResult(status, body)
	}
	var me struct {
		FirstName string   `json:"firstName"`
		LastName  string   `json:"lastName"`
		Email     string   `json:"email"`
		UserID    string   `json:"userId"`
		Roles     []string `json:"roles"`
		Features  []string `json:"features"`
		Locale    string   `json:"locale"`
		Today     struct {
			Year, Month, Day int
		} `json:"today"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		return c.apiResult(http.StatusInternalServerError, nil)
	}
	today := time.Date(me.Today.Year, time.Month(me.Today.Month), me.Today.Day, 0, 0, 0, 0, time.UTC)
	mode := map[string]string{"mode": auth.APIModeRead, "label": "Nur lesen"}
	if c.id.Mode == auth.APIModeWrite {
		mode = map[string]string{"mode": auth.APIModeWrite, "label": "Lesen und ändern"}
	}
	out := map[string]any{
		"person": map[string]any{
			"id": me.UserID, "name": strings.TrimSpace(me.FirstName + " " + me.LastName), "firstName": me.FirstName,
			"lastName": me.LastName, "email": me.Email, "locale": me.Locale,
		},
		"roles":    nonNil(me.Roles),
		"key":      map[string]any{"name": c.id.Name, "mode": mode["mode"], "modeLabel": mode["label"]},
		"today":    today.Format(time.DateOnly),
		"features": nonNil(me.Features),
		"via":      mcpChannel,
	}
	if years, ok := c.a.keys.(schoolYears); ok {
		name, first, last, found, err := years.SchoolYearOn(c.ctx, today)
		switch {
		case err != nil:
			dbfail.Log(c.a.log, "mcp", "reading the school year", err)
		case found:
			out["schoolYear"] = map[string]any{"name": name, "firstDay": first.Format(time.DateOnly), "lastDay": last.Format(time.DateOnly)}
		}
	}
	return c.toolResult(out, false)
}

// schoolYears is the part of the session engine whoami reads the school year from (auth.Service).
type schoolYears interface {
	SchoolYearOn(ctx context.Context, day time.Time) (name string, first, last time.Time, ok bool, err error)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// mayCall reports whether this key may call the method: registered, its feature on, authz for the key's roles, not
// browser only, and a read for a key that only reads (the checks of API.call, without the call).
func (c *mcpCall) mayCall(full string) bool {
	c.a.mu.RLock()
	_, unary := c.a.methods[full]
	c.a.mu.RUnlock()
	return unary && !c.a.off(full) && authz.AllowRPC(authz.Subject{UserID: c.id.UserID, Roles: c.id.Roles}, full) &&
		!authz.BrowserOnlyRPC(full) && (c.id.Mode == auth.APIModeWrite || authz.ReadOnlyRPC(full))
}

// find lists the methods the key may call whose name or summary hold every word of the query.
func (c *mcpCall) find(query string) map[string]any {
	words := strings.Fields(strings.ToLower(query))
	found := []map[string]any{}
	total := 0
	for _, m := range docs().list {
		if !c.mayCall(m.full) {
			continue
		}
		hay := strings.ToLower(m.name + " " + m.Summary)
		if !allIn(words, hay) {
			continue
		}
		total++
		if len(found) < mcpFindMax {
			found = append(found, map[string]any{"method": m.name, "summary": m.Summary, "changes": m.Command || !m.Rights.ReadOnly})
		}
	}
	out := map[string]any{"methods": found, "total": total}
	if total > len(found) {
		out["note"] = "More methods match: narrow the query."
	}
	return out
}

func allIn(words []string, hay string) bool {
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// describe is the documentation of one method, whether this key may call it, and its JSON Schemas.
func (c *mcpCall) describe(m *docMethod) map[string]any {
	var entry map[string]any
	_ = json.Unmarshal(m.raw, &entry)
	delete(entry, "curl")
	entry["method"] = m.name
	entry["mayCall"] = c.mayCall(m.full)
	entry["dryRun"] = supportsDryRun(m.full)
	d := docs()
	entry["requestSchema"] = d.schema(m.path, true)
	entry["responseSchema"] = d.schema(m.path, false)
	return entry
}

// docMethod is one method of methods.json.
type docMethod struct {
	Service string `json:"service"`
	Package string `json:"package"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Summary string `json:"summary"`
	Command bool   `json:"command"`
	Rights  struct {
		ReadOnly bool `json:"readOnly"`
	} `json:"rights"`
	// name is "package.Service/Method", full the gRPC name "/package.Service/Method", path the path of the API.
	name, full, path string
	raw              json.RawMessage
}

// apiDocs is the generated documentation, read once.
type apiDocs struct {
	list    []*docMethod
	byName  map[string]*docMethod
	schemas map[string]json.RawMessage
	paths   map[string]struct{ request, response string }
}

var (
	docsOnce sync.Once
	docsData *apiDocs
)

// docs reads methods.json and openapi.json (embedded, generated by tools/apidocs) on first use.
func docs() *apiDocs {
	docsOnce.Do(func() { docsData = readDocs(apidocs.Methods.Bytes(), apidocs.OpenAPI.Bytes()) })
	return docsData
}

func readDocs(methods, openapi []byte) *apiDocs {
	d := &apiDocs{byName: map[string]*docMethod{}, schemas: map[string]json.RawMessage{}, paths: map[string]struct{ request, response string }{}}
	var file struct {
		Methods []json.RawMessage `json:"methods"`
	}
	_ = json.Unmarshal(methods, &file)
	short := map[string]int{}
	for _, raw := range file.Methods {
		m := &docMethod{raw: raw}
		if json.Unmarshal(raw, m) != nil || m.Name == "" {
			continue
		}
		m.name = m.Package + "." + m.Service + "/" + m.Name
		m.full, m.path = "/"+m.name, m.Path
		d.list = append(d.list, m)
		d.byName[m.name] = m
		short[m.Service+"/"+m.Name]++
	}
	sort.Slice(d.list, func(i, j int) bool { return d.list[i].name < d.list[j].name })
	for _, m := range d.list {
		if short[m.Service+"/"+m.Name] == 1 {
			d.byName[m.Service+"/"+m.Name] = m
		}
	}
	var spec struct {
		Paths map[string]struct {
			Post struct {
				RequestBody struct {
					Content map[string]struct {
						Schema struct {
							Ref string `json:"$ref"`
						} `json:"schema"`
					} `json:"content"`
				} `json:"requestBody"`
				Responses map[string]struct {
					Content map[string]struct {
						Schema struct {
							Ref string `json:"$ref"`
						} `json:"schema"`
					} `json:"content"`
				} `json:"responses"`
			} `json:"post"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	_ = json.Unmarshal(openapi, &spec)
	for p, op := range spec.Paths {
		d.paths[p] = struct{ request, response string }{
			strings.TrimPrefix(op.Post.RequestBody.Content["application/json"].Schema.Ref, componentRef),
			strings.TrimPrefix(op.Post.Responses["200"].Content["application/json"].Schema.Ref, componentRef),
		}
	}
	for name, s := range spec.Components.Schemas {
		d.schemas[name] = bytes.ReplaceAll(s, []byte(`"`+componentRef), []byte(`"#/$defs/`))
	}
	return d
}

const componentRef = "#/components/schemas/"

// lookup finds a method by "package.Service/Method", "Service/Method" (when unique) or the gRPC name.
func (d *apiDocs) lookup(name string) (*docMethod, bool) {
	m, ok := d.byName[strings.TrimPrefix(strings.TrimSpace(name), "/")]
	return m, ok
}

var defRef = regexp.MustCompile(`"#/\$defs/([^"]+)"`)

// schema is the JSON Schema (2020-12) of the request or the response of a method: its message with every message it
// refers to in $defs.
func (d *apiDocs) schema(path string, request bool) map[string]any {
	p := d.paths[path]
	root := p.response
	if request {
		root = p.request
	}
	defs := map[string]json.RawMessage{}
	todo := []string{root}
	for len(todo) > 0 {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		s, ok := d.schemas[n]
		if _, seen := defs[n]; seen || !ok {
			continue
		}
		defs[n] = s
		for _, m := range defRef.FindAllSubmatch(s, -1) {
			todo = append(todo, string(m[1]))
		}
	}
	return map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "$ref": "#/$defs/" + root, "$defs": defs}
}
