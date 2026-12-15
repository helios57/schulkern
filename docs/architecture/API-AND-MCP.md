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
| `OK` | 200 | `RESOURCE_EXHAUSTED` | 429 (413 for a body over the limit) |
| `INVALID_ARGUMENT`, `OUT_OF_RANGE` | 400 | `FAILED_PRECONDITION` | 412 |
| `UNAUTHENTICATED` | 401 | `ABORTED`, `ALREADY_EXISTS` | 409 |
| `PERMISSION_DENIED` | 403 | `UNIMPLEMENTED` | 501 |
| `NOT_FOUND` | 404 | `UNAVAILABLE` | 503 |
| `CANCELLED` | 499 | `DEADLINE_EXCEEDED` | 504 |
| `INTERNAL`, `UNKNOWN`, `DATA_LOSS` | 500 | | |

The reasons of the API itself: `UNAUTHENTICATED` (no key, an unknown, expired or revoked key, a locked account, a key ended by *Alle Sitzungen abmelden*); `PERMISSION_DENIED` `permission_denied` (`authz` refuses the person, so a refusal of a service, which has its own reason, never looks like one), `api_disabled` (the school's setting does not allow the person's roles, with `next_step`), `browser_only`, `read_only_key`; `FAILED_PRECONDITION` `step_up_required`; `INVALID_ARGUMENT` `idempotency_key` (a command without a key, or a key in the body or the header `Idempotency-Key` that is no UUID), `body` (no valid JSON for the request); `RESOURCE_EXHAUSTED` `rate_limited` (with `retry_after` in seconds and the header `Retry-After`) and `body_too_large`.

## 3. Keys

- **Form:** `skt_` + 32 bytes of `crypto/rand` in base32 without padding (52 characters, upper case). Stored: `api_keys.key_hash` = SHA-256 of the whole text, `UNIQUE`; the key itself is in the answer of `CreateApiKey` once and nowhere else. `.gitleaks.toml` has a rule for the prefix.
- **Table `api_keys`** (core, migration 0131, retention `OPERATIONAL`: deleted with the account): ID, `user_id`, name (1–60 characters), `key_hash`, mode (`READ`, `WRITE`), `roles` (the role mask the key holds, a part of the person's roles when it was created), `created_at`, `expires_at` (1–90 days later), `last_used_at` and `last_used_channel` (`api`; written at most once a minute), `revoked_at` and `revoked_by`. `school_settings.api_access` is `off` (the default), `staff` or `all`.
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
- **Size:** the JSON body at most 512 KiB (`http.MaxBytesReader`), the decoded request at most 256 KiB as Protobuf (`MaxPayloadSize` of `wsgrpc`); above either `413`, and nothing runs.
- **Trail:** the principal carries the key's name; `audit.Append` writes it into `admin_audit_log.via_api_key`, and the audit trail shows *über API: <name>*. A command made with a key gets one row `API_CALL` (subject the school, field the method, after the result code; a body, a name or a reason is never in it) when it succeeded and its service wrote no row of its own, and whenever it was refused with `PERMISSION_DENIED` (`permission_denied`, `browser_only`, `read_only_key`, a refusal of the service) or `FAILED_PRECONDITION` (`step_up_required`, a precondition of the service); every such fallback row, a success included, at most once a minute per person, method and code and at most 10 a minute per person (in memory, bounded), so a replay, a repeated command or the person's other keys add none: a row the service wrote before such a refusal went with its rollback. A malformed request (`INVALID_ARGUMENT`, `NOT_FOUND`), a disabled feature or a limit leaves no row, so a tool that loops on a bad request cannot flood the trail; the rate limit bounds the refusals. Each call logs one line with the method, the key's ID and the code, never the key, a body, a name or a reason. The order of a call: the time limit and the deadlines of the connection; the access *Aus* (kept in memory); the announced length (`413`); the shape of the header `Authorization` (`Bearer`, the scheme in any case) and of the key; the bucket of unknown keys (a key in use skips it) and the rate of the key; the lookup of the key, at most 4 at once; the body read of the person (2 of hers, 8 in all) and the body within the time limit; the rate of the person; the slots of the call (4 of the key, 4 of the person, 6 in all); the method (`404` for none), the feature switch, `authz`, the hard stops, the read-only mode, then the service.

## 6. Documentation, MCP and Dry Run

- **Documentation** (slice 1D.21): to be written with its slice.
- **MCP** (slice 1D.22): to be written with its slice ([ADR-29](../DECISIONS.md): `POST /mcp`, *Streamable HTTP* of the specification `2026-07-28`, stateless).
- **Dry run and imports** (slice 1D.23): to be written with its slice.
