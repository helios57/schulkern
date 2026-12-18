# API and MCP

Rationale: [ADR-29](../DECISIONS.md). Requirements: `REQ-TECH-RPC-014` (the JSON API), `REQ-TECH-SEC-014` (personal keys), `REQ-CUST-GOV-031` (the school's setting). The API is the RPCs of [PROTO-CONTRACTS](PROTO-CONTRACTS.md) over HTTP with JSON, for a tool that acts in a person's name; it is no second interface.

## 1. Path and Chain

```
POST /api/v1/{package.Service}/{Method}        e.g. /api/v1/schulkern.core.v1.MasterDataService/ListPeople
Authorization: Bearer skt_…
Content-Type: application/json
Idempotency-Key: <uuid>                         (commands; fills idempotency_key when the body has none)

{ …request as protojson… }  →  200 { …response as protojson… }
```

- `internal/httpapi/api.go` registers every service next to `wsgrpc` (one `grpc.ServiceRegistrar` for both) and calls the generated unary handler of the method: the body is decoded with `protojson` (field names in `lowerCamelCase` or as in the `.proto`, unknown fields refused), the response encoded with `protojson` (unset fields left out). There is no handler of its own per RPC.
- The chain is the one of `NewRPCServer`: a method of a disabled feature answers `UNIMPLEMENTED`; then `authz.AllowRPC` with the key's principal (deny by default); then the service, with its own idempotency (`processed_commands`), warnings, audit rows and notices. The principal of a call carries the key (`session.Principal.APIKeyID`, no session ID), so a service that needs a session (the step-up) answers as for a key (§4).
- A streaming method (`EventService/Subscribe`) is not in the API: `PERMISSION_DENIED` `browser_only`.
- Only `POST`; a path that names no registered method is `404` `NOT_FOUND`. `GET /api/v1/invoices/{id}/qr.pdf` (feature `finance`) and later download routes take the key through the same middleware.
- The API is not a public endpoint (`REQ-TECH-SEC-012`): without a valid key every call is `401`. It needs no `http.CrossOriginProtection`: it takes no cookie, only the `Authorization` header, which a browser never sends across sites by itself.

## 2. Errors

An error is JSON with the HTTP status of its code:

```json
{ "code": "FAILED_PRECONDITION", "reason": "step_up_required", "message": "This action needs a fresh second factor.",
  "next_step": "Do this in the browser: Schulkern asks for the code there.", "fields": [] }
```

- `code` is the name of the gRPC code; `reason` the key the UI gets as the status message (`plan_confirmed`, `outside_year`, `grid_in_use:3`, `idempotency_key`), in lower case and only of the form `^[a-z0-9_]+(:[0-9]+)?$` (a key that carries a name, `grid_overlap:<name>`, stays in `message` with an empty reason), `internal` for `INTERNAL`, `UNKNOWN` and `DATA_LOSS` (their text never leaves the server); `message` an English sentence per code; `next_step` the way forward where there is one; `fields` the fields to correct for `INVALID_ARGUMENT` whose reason names one (`["idempotency_key"]`).
- Warnings are no error: they are in the response as in the UI (`warnings[]`), and the retry with `override_reason` or `send_request` works the same ([PROTO-CONTRACTS §4](PROTO-CONTRACTS.md), ADR-23).

| gRPC code | HTTP | gRPC code | HTTP |
| :--- | :---: | :--- | :---: |
| `OK` | 200 | `RESOURCE_EXHAUSTED` | 429 (413 for a body over the limit, 422 for an answer over it) |
| `INVALID_ARGUMENT`, `OUT_OF_RANGE` | 400 | `FAILED_PRECONDITION` | 412 |
| `UNAUTHENTICATED` | 401 | `ABORTED`, `ALREADY_EXISTS` | 409 |
| `PERMISSION_DENIED` | 403 | `UNIMPLEMENTED` | 501 |
| `NOT_FOUND` | 404 | `UNAVAILABLE` | 503 |
| `CANCELLED` | 499 | `DEADLINE_EXCEEDED` | 504 |
| `INTERNAL`, `UNKNOWN`, `DATA_LOSS` | 500 | | |

The reasons of the API itself: `UNAUTHENTICATED` (no key, an unknown, expired or revoked key, a locked account, a key ended by *Alle Sitzungen abmelden*); `PERMISSION_DENIED` `permission_denied` (`authz` refuses the person, so a refusal of a service, which has its own reason, never looks like one), `api_disabled` (the school's setting does not allow the person's roles, with `next_step`), `browser_only`, `read_only_key`; `FAILED_PRECONDITION` `step_up_required`; `INVALID_ARGUMENT` `idempotency_key` (a command without a key, or a key in the body or the header `Idempotency-Key` that is no UUID), `body` (no valid JSON for the request); `RESOURCE_EXHAUSTED` `rate_limited` (with `retry_after` in seconds and the header `Retry-After`) and `body_too_large`.

## 3. Keys

- **Form:** `skt_` + 32 bytes of `crypto/rand` in base32 without padding (52 characters, upper case). Stored: `api_keys.key_hash` = SHA-256 of the whole text, `UNIQUE`; the key itself is in the answer of `CreateApiKey` once and nowhere else. `.gitleaks.toml` has a rule for the prefix.
- **Table `api_keys`** (core, migration 0131, retention `OPERATIONAL`: deleted with the account): ID, `user_id`, name (1–60 characters), `key_hash`, mode (`READ`, `WRITE`), `roles` (the role mask the key holds, a part of the person's roles when it was created), `created_at`, `expires_at` (1–90 days later), `last_used_at` and `last_used_channel` (`api` or `mcp`, the transport of the call; written at most once a minute; `ApiKey.last_used_channel`, and *Konto › API-Zugang* shows *zuletzt … · API* or *· MCP*), `revoked_at` and `revoked_by`. `school_settings.api_access` is `off` (the default), `staff` or `all`.
- **Every call:** the hash is looked up together with the person, her status, her roles of now and the school's setting, in one query. The key works when it is neither revoked nor expired at the clock's instant and the account is active. Its roles are the person's roles of now ∩ the key's roles, with the setting `staff` also ∩ the staff roles; none left, or the setting `off`, is `403` `api_disabled`. The call then runs as `authz.Subject{UserID, those roles}`.
- **Ends at once:** *Widerrufen* (the person or the school admin), the expiry, a lock of the account, *Alle Sitzungen abmelden* and the operator's `recover-admin` (all three revoke every key of the person in their transaction, so an unlock brings none back; a new password ends the sessions only, deliberately) and a setting that no longer allows the roles (only while it does not: the key works again when the setting allows it before the expiry).
- **Management:** `AccountService.CreateApiKey` (step-up, `REQ-TECH-SEC-010`; email to the person; `FAILED_PRECONDITION` `demo` in a demo session, whose persona every visitor shares), `ListApiKeys`, `RevokeApiKey`; `GovernanceService.ListSchoolApiKeys` and `RevokeSchoolApiKey` for the school admin (notice and email to the person); the setting is the section `api_access` of `SaveSchoolSettings` (`SchoolSettings.api_access`). The message `ApiKey` is in `core.v1` (`api_keys.proto`). All five are `browser_only`.

## 4. Hard Stops and Read-Only Keys

- `authz` marks each RPC that only reads (`authz.ReadOnlyRPC`, `internal/core/authz/api.go`); a test holds that no RPC whose request has an `idempotency_key` or that streams is marked so. A command whose request has no `idempotency_key` (an export that records its run, marking notifications read) is no read either. A *Nur lesen* key gets `PERMISSION_DENIED` `read_only_key` for every other RPC.
- `authz.BrowserOnlyRPC` lists the RPCs a key never calls: the keys themselves, `EventService/Subscribe`, the own sign-in methods, sessions and appearance (`AccountService` but the notification list), `FeedbackService`, and every RPC of the health tier and the sealed payroll fields (none exists yet; their slices add them here, and the matrix test fails on an RPC of `health.v1` or `payroll.v1` that is not listed).
- A service that asks for a step-up (`auth.StepUp`) answers a key `FAILED_PRECONDITION` `step_up_required`: a key has no session and so no second factor; the API adds `next_step`.
- `SaveSchoolSettings` refuses a key the sections `api_access` and `sign_in` with `browser_only`: a key never widens its own access or the sign-in.
- Sealed fields never leave through a key: `GetPerson` leaves a student's AHV number out of its answer to a key, and `UpdateStudent` through a key keeps the stored number whatever the statistics say (`Statistics.KeepAHV`); the health tier and payroll stay `browser_only`.

## 5. Limits and Trail

- **Rate:** a token bucket per key (by the key's SHA-256, before the database is asked) and one per person (after the lookup, whatever key she uses), in memory (like the `Limiter` of `internal/httpapi/ratelimit.go`, on the injected clock): 20 calls per second, burst 40; the 41st call at once is `429` with `retry_after` and `Retry-After`. A key that has not authenticated in the last 5 minutes (the SHA-256 of the keys that did, in memory, at most 10,000) first takes a token of one bucket for the whole installation, 200 at once and 20 a second, then `429` before the database is asked; a real key gives its token back. So guessed keys hold back only keys the API has not seen yet, never a key in use, which is still checked in the database on every call (revocation, expiry), and no client address is needed (behind a TLS proxy every call has the same one). At most 4 calls of one key, 4 of one person (her keys together, after the lookup) and 6 API calls in all run at once (`429` `busy`), so the API never holds more than 10 of the 16 database connections (4 lookups and 6 calls) and the browser keeps the rest. A call has one time limit of 30 s for its I/O (`context.WithTimeout`, read and write deadlines of the connection through `http.NewResponseController`, AGENTS.md §5): the body is read within it before the call takes a slot, the service runs within it, and the answer is written within it after the slots are left, so a client that sends its body slowly or does not read its answer holds no slot and is cut off at the limit. Memory before any key is checked: with the school's API access *Aus* (kept in memory, forgotten when the setting is saved, read again at the latest after a minute) every call is `403` `api_disabled` without its body being read, so the default installation reads no body at all; a `Content-Length` over 512 KiB is `413` unread, and a body without one is cut at the same limit; a body is read only for an authenticated person, at most 2 of hers (her keys together) and 8 in all at once (`429` `busy`), at most 8 × 512 KiB, so nobody without a key holds a read and one person never more than 2. An answer before the body was read in full closes the connection; after a full read the connection stays open and its deadlines are cleared, so it serves its next request. The answer is buffered up to 1 MiB (a larger one is `INTERNAL`, logged; a handler that wrote nothing is `INTERNAL` too), and the row of the trail is written within its own limit of 5 s. A key the lookup refuses is forgotten at once. Accepted: right after a restart the set of keys in use is empty, so a key not used since may wait for the bucket of unknown keys while someone guesses. A person holds at most 10 valid keys and creates at most 10 in 24 hours, counted in the database so a restart resets nothing (`FAILED_PRECONDITION` `too_many_keys`): revoking and creating again neither widens the limits nor floods the emails *Ein API-Schlüssel wurde erstellt*. One process, so no shared store.
- **Size:** the JSON body at most 512 KiB (`http.MaxBytesReader`), the decoded request at most 256 KiB as Protobuf (`MaxPayloadSize` of `wsgrpc`); above either `413`, and nothing runs. An answer is buffered up to 1 MiB; a larger one is `422` `RESOURCE_EXHAUSTED` `answer_too_large` with the next step to narrow the request (the call has run, so it is never `INTERNAL`; a call that changes something is repeated with the same `Idempotency-Key`).
- **Trail:** the principal carries the key's name; `audit.Append` writes it into `admin_audit_log.via_api_key`, and the audit trail shows *über API: <name>*. A command made with a key gets one row `API_CALL` (subject the school, field the method, after the result code; a body, a name or a reason is never in it) when it succeeded and its service wrote no row of its own, and whenever it was refused with `PERMISSION_DENIED` (`permission_denied`, `browser_only`, `read_only_key`, a refusal of the service) or `FAILED_PRECONDITION` (`step_up_required`, a precondition of the service); every such fallback row, a success included, at most once a minute per person, method and code and at most 10 a minute per person (in memory, bounded), so a replay, a repeated command or the person's other keys add none: a row the service wrote before such a refusal went with its rollback. A malformed request (`INVALID_ARGUMENT`, `NOT_FOUND`), a disabled feature or a limit leaves no row, so a tool that loops on a bad request cannot flood the trail; the rate limit bounds the refusals. Each call logs one line with the method, the key's ID and the code, never the key, a body, a name or a reason. The order of a call: the time limit and the deadlines of the connection; the access *Aus* (kept in memory); the announced length (`413`); the shape of the header `Authorization` (`Bearer`, the scheme in any case) and of the key; the bucket of unknown keys (a key in use skips it) and the rate of the key; the lookup of the key, at most 4 at once; the body read of the person (2 of hers, 8 in all) and the body within the time limit; the rate of the person; the slots of the call (4 of the key, 4 of the person, 6 in all); the method (`404` for none), the feature switch, `authz`, the hard stops, the read-only mode, then the service.

## 6. Documentation, MCP and Dry Run

- **Documentation** (slice 1D.21, `REQ-TECH-RPC-015`): generated, never written twice.
  - **Source:** the comments of the `.proto` files (service, RPC, message, field, enum, value, oneof; English) and `authz`. `backend/tools/apidocs` reads the buf image with its source info (`buf build`, comments kept) and `authz.RPCs()`, `authz.RPCAction`, `authz.ReadOnlyRPC` and `authz.BrowserOnlyRPC`, and writes into `backend/internal/apidocs/`: `openapi.json` (OpenAPI 3.1: one `POST` operation per unary RPC with the request and response schemas, the error reasons and the marks as `x-schulkern-*` extensions), `methods.json` (the same data in the shape the page and, from slice 1D.22, `find_methods` and `describe_method` read: service, method, purpose, rights, fields, errors, example) and `llms.txt`. The files are checked in and embedded (`embed.FS`); the *generated code* gate runs the generator and fails on any difference, like the generated Go and TypeScript.
  - **Rights come from `authz`:** per method the action, its row of PROFILES §3 (`authz.ActionRow`), the roles that pass (`Allow` for each role), and the marks *Nur lesen erlaubt* (`ReadOnlyRPC`), *nur im Browser* (`BrowserOnlyRPC`) and *Step-up* (the RPC asks for `auth.StepUp`, listed in `authz.StepUpRPC`; a key never passes it). A comment never states rights.
  - **Examples:** every RPC gets an example request built from its fields with the data of the *Spiel-Schule* (built from the field names and types in `backend/tools/apidocs/example.go`; a nested message goes two levels deep) and the matching `curl` call.
  - **Served** by `internal/httpapi`, the same for everyone: `GET /api/v1/openapi.json` and `GET /llms.txt` take a session or a key (`401` without; a key that the school's access setting does not allow is `403` `api_disabled` like every API call), the page `/api/docs` is the Angular route `ApiDocs` for signed-in people only and reads the methods through `GET /api/v1/methods.json` (the same rule); the page filters by the roles of `WhoAmI` and shows all on request.
  - **Gates:** `buf lint` with the comment rules (`proto/buf.yaml`); the error check of `ci/gen.sh` (the comment of every RPC itself names a gRPC code, not only its service's, or the RPC is on `ci/apidocs-no-errors.txt`, which the check also keeps free of stale entries); every RPC of the image has a rule in `authz` (else the generator fails). The selftest plants an RPC without a comment and one without a rule.
  - **Hand-written guide:** [`docs/api/README.md`](../api/README.md) (set-up in Claude Code in three steps, the order *read → dry run → write → check*, errors and warnings, limits, a worked example).
- **MCP** (slice 1D.22): §7.
- **Dry run and imports** (slice 1D.23): §8.

## 7. MCP

`POST /mcp` (`internal/httpapi/mcp.go`, `REQ-TECH-RPC-016`) is the JSON API for an AI tool that speaks the Model Context Protocol, revision `2026-07-28` (*Streamable HTTP*, stateless, JSON-RPC 2.0; [ADR-29](../DECISIONS.md)). It is a second door to §1, not a second API: on the standard library, no SDK.

```
POST /mcp
Authorization: Bearer skt_…
MCP-Protocol-Version: 2026-07-28
Mcp-Method: tools/call
Mcp-Name: call

{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"call",
  "arguments":{"method":"schulkern.core.v1.MasterDataService/ListClasses","input":{}},
  "_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}
```

- **The same path:** a request first goes through what every call of §5 goes through (the access *Aus*, the announced length, the key, the buckets, the lookup, the body read and its limits, the person's rate; `API.begin`), with the channel `mcp` for the key's last use. A `call` then runs the method exactly as `POST /api/v1/{method}` (`API.slotted`: the slots, the feature switch, `authz`, the hard stops of §4, the read-only mode, the idempotency key, the service with its audit rows and notices, the fallback row of the trail, the log line); the trail reads *über API: <name>* as for the API. Each MCP request counts once against the rates; the answer of a `call` is buffered up to 1 MiB as in §5. A key that fails answers as the API does (`401` with `WWW-Authenticate: Bearer`, `403` `api_disabled`, `429`, `413`) with the API's error JSON.
- **Origin:** a request with an `Origin` header that is not the installation's (`SCHULKERN_BASE_URL`) is `403` (DNS rebinding); Claude Code sends none.
- **Messages:** one JSON-RPC message per POST, answered as `application/json` (never an SSE stream). A notification (no `id`) is `202` without a body. `GET`, `PUT`, `PATCH`, `DELETE` and `OPTIONS` are `405` (`Allow: POST`): there is no GET stream and no `subscriptions/listen`; a tool asks again instead.
- **Version:** a request of the revision carries `io.modelcontextprotocol/protocolVersion` and `io.modelcontextprotocol/clientCapabilities` in `params._meta`; another version is `400` `-32022` *Unsupported protocol version* with `data.supported = ["2026-07-28"]` and `data.requested`; a missing capability field (or a header `2026-07-28` without `_meta`) is `400` `-32602`. Its headers must match the body: `MCP-Protocol-Version` = the version, `Mcp-Method` = `method`, and for `tools/call` and `resources/read` `Mcp-Name` = `params.name` or `params.uri` (plain ASCII or `=?base64?…?=`); a missing or different one is `400` `-32020` *Header mismatch*.
- **Older clients:** a client of `2025-11-25`, `2025-06-18` or `2025-03-26` opens with `initialize`; it is answered with the asked version (else `2025-11-25`), the same capabilities and `serverInfo`, and no `Mcp-Session-Id`. Its later requests carry no `_meta` and are served with the same tools whatever connection they come on; a header `MCP-Protocol-Version` with an unknown version is `400` `-32022`. `ping` answers `{}`.
- **Results:** every result has `resultType: "complete"` and `_meta["io.modelcontextprotocol/serverInfo"] = {name: "Schulkern", version: <build>}`; `server/discover`, `tools/list`, `resources/list` and `resources/read` have `ttlMs` 3,600,000 and `cacheScope` `private` (the tools change only with a build; the answers are per key).

| Method | Result |
| :--- | :--- |
| `server/discover` | `supportedVersions ["2026-07-28"]`, `capabilities {tools, resources}`, `instructions` (start with `whoami`, read before writing, one `idempotency_key` per change) |
| `tools/list` | the five tools below, always in this order |
| `tools/call` | the tool's `CallToolResult`: `content` (the JSON as one text block), `structuredContent` (the same JSON) and `isError` |
| `resources/list`, `resources/read` | the five guides below as `text/markdown` |
| any other | `200` with the JSON-RPC error `-32601` |

| Tool | Input | Result |
| :--- | :--- | :--- |
| `whoami` | none | `WhoAmI` through the API with the key: `person` (`name`, `firstName`, `lastName`, `email`, `locale`), `roles` (the roles the key acts with), `key` (`name`, `mode` `READ`/`WRITE`, `modeLabel` *Nur lesen*/*Lesen und ändern*), `today` (the school's date, `YYYY-MM-DD`), `schoolYear` (`name`, `firstDay`, `lastDay`, from `academic_years`; absent outside a school year), `features` |
| `find_methods` | `query` (words, all of which must occur in the name or summary; empty lists all) | `methods` (`method` `package.Service/Method`, `summary`, `changes`), `total`, at most 60 listed; only the methods this key may call: registered, feature on, `authz.AllowRPC` with the key's roles, not `browser_only`, and a read for a *Nur lesen* key |
| `describe_method` | `name` (`package.Service/Method`, or `Service/Method` when unique) | the entry of `methods.json` (§6) without `curl`, `mayCall` for this key, `dryRun` (§8), and `requestSchema` and `responseSchema`: JSON Schema 2020-12 built from `openapi.json` (the message with every message it refers to in `$defs`) |
| `call` | `method`, `input` (object, default `{}`), `idempotency_key` (the header `Idempotency-Key`), `dry_run` (boolean, §8) | `200` of the API: the response as JSON; any other answer of the API (a refusal, a precondition, `step_up_required` with `next_step`, `429` `busy`): `isError: true` with the API's error JSON (`code`, `reason`, `message`, `next_step`, `fields`) |
| `import_file` | `kind` (`roster`), `files` (`students.csv` and `staff.csv` as text), `dry_run` (default true), `run_id` | the dry run of the roster files or the request to apply a run (§8) |

- **Protocol errors:** `400` `-32700` for a body that is not JSON, `400` `-32600` for a batch, a missing `jsonrpc: "2.0"` or method, or an `id` that is neither a string nor an integer; `-32602` (`200`) for an unknown tool, an unknown method in `describe_method` or `call`, arguments of the wrong type and an unknown resource.
- **Resources** (copies made by `backend/tools/apidocs` with the rest of `backend/internal/apidocs`, so the *generated code* gate fails when they drift): `schulkern://guide/start` ([`docs/api/README.md`](../api/README.md)), `schulkern://guide/warnings` (its section *Errors and Warnings*), `schulkern://guide/import` (its section *Importing People*), `schulkern://guide/glossary` ([GLOSSARY](../GLOSSARY.md)) and `schulkern://personas` (the table of [PROFILES §1](../user-profiles/PROFILES.md)). Tool texts and guides are English, for the tool.
- **Log:** one line per request with the JSON-RPC method (only one the server knows, else `other`), the key's ID and the HTTP status, plus the line of §5 per method called; never the key, a body, an argument or a name.
- **Not built:** OAuth of the MCP specification for the connectors of claude.ai, `subscriptions/listen`, the tasks extension, SSE answers; a dry run of every RPC (§8).

## 8. Dry Run and Imports

Slice 1D.23, `REQ-TECH-RPC-017`. The order of the guide is *read, dry run, write, check*; the API offers the dry run where the services have one, and the roster files come in through the same path.

- **Header and argument:** `Schulkern-Dry-Run: 1` on `/api/v1/{method}` and `dry_run: true` of the MCP tool `call` set the field `preview` of the request to true, for a request that has a `bool preview` (found by reflection on the descriptor; today `epochs`: `UpdateOffering`, `CancelOffering`, `EnrolStudents`). Any other method answers `INVALID_ARGUMENT` `dry_run_unsupported` before it runs; nothing is written. `describe_method` has `dryRun` (true or false) for every method. The services take no transaction from the context, so a generic dry run (a rolled-back call) is not built (ADR-29).
- **A read:** a call with the dry run is a read: a key *Nur lesen* may make it, it needs no `idempotency_key`. It leaves a row of the trail like every call with a key (§5): `API_CALL` with the person, the key's name (*über API: <name>*) and the result marked with the channel (`OK (dry run, api)`, `PERMISSION_DENIED (dry run, mcp)`), for a success and for a refusal of the rights, at most once a minute per person, method and result; a refusal as `dry_run_unsupported` leaves none. The service writes nothing for `preview` (no commit, notice, email, job, event or audit row), `authz` still decides who may ask.
- **The roster files:** `DryRunRoster`, `GetSyncRun` and `ApplyRoster` are RPCs like the others, with the files as base64 `bytes` in protojson (`studentsCsv`, `staffCsv`, each at most 120 KiB; the body at most 512 KiB). `DryRunRoster` is a read for a key (`authz.ReadOnlyRPC`) and leaves the same marked row of the trail: it stores a run (the files sealed, removed after 24 hours) and changes no person. Besides the run itself and the job that removes its files, its one stored effect is that it **replaces the person's previous dry run** (also with a key *Nur lesen*), so only the newest one can be applied. `ApplyRoster` asks for a step-up and so is `step_up_required` for every key: the person applies the run in the browser.
- **The run remembers its key:** `sync_runs.created_via_api_key` (migration 0132, the key's name at the time) is `SyncRun.created_via_api_key`; empty for a run made in the browser. *Personen-Import* opens a stored run with `?run=<id>` (`GetSyncRun`), shows *Probelauf über API: <name>* and applies it with the step-up as any dry run.
- **`import_file(kind, files, dry_run)`** (MCP): `kind` is `roster` (the kind `catalog` comes with slice 2E.4); `files` is an object `{"students.csv": "<text>", "staff.csv": "<text>"}`. With `dry_run: true` it calls `DryRunRoster` and answers `run_id`, `students_rows`, `staff_rows`, `new`, `changed`, `unchanged`, `errors`, `missing`, `committable`, `issues` (file, line, column, code), `ignored_columns` and `link`. With `dry_run: false` it takes the run of the argument `run_id` (else it makes the dry run of `files` first) and calls `ApplyRoster`, which answers a key `step_up_required`: the result is an error with `reason` `step_up_required`, `next_step`, `run_id` and the same `link`. A file over 120 KiB is `INVALID_ARGUMENT` `too_large`; a missing file `files`; another kind `INVALID_ARGUMENT` `unknown_kind`. The call is made through `API.slotted`, so rights, limits, trail and the key's mode are those of §1 to §5; a person without the right of the row *Roster import/sync* gets `PERMISSION_DENIED`.
- **Link:** `<SCHULKERN_BASE_URL>/people/import?run=<id>` (the path alone when no base URL is set).
- **Resource:** `schulkern://guide/import`, the section *Importing People* of [`docs/api/README.md`](../api/README.md): the order, the file format, the worked example.
- **Trail:** the stored run names the person who made it (`created_by_name`) and the key (`created_via_api_key`), and the person who applied it. A dry run leaves the marked row of its call (above); the roster sync writes no audit row of its own (PROFILES §3: it informs nobody personally). The log has one line per call (method, key, code; never a file, a name or a reason).

## 9. Views Saved in the UI

A choice a person saved on a screen never narrows an API or MCP call silently. The one such choice, the level and site of the module list and the offerings of an epoch (`REQ-CUST-ACAD-049`, table `catalog_scopes`), applies only when the request sets `apply_scope`, which the screens send; `ListAllModules` and `ListEpochOfferings` answer the whole school without it.
