---
description: Authoritative architecture, lernja reuse map, KISS dependency rules, invariants, and zero-mock testing rules for Schulkern agents.
---

# AGENTS.md — Schulkern Engineering & Agent Handover Guide

Read this file completely before planning or writing code in this repository.

---

## 1. Current Status, License & `lernja` Reuse Map

- **Status:** Complete production design, separated Customer (`52`) & Technical (`36`) Requirements, User Profiles (`UP-01`–`UP-10`), and executable User Journeys (`UJ-01`–`UJ-07`) are finished. **Zero application code exists yet.**
- **License & Privacy Hygiene:** Licensed under [MIT](LICENSE). The repository stays private until the partner school approves open-sourcing—**NEVER commit real school names, real domains, real IBANs, credentials, or real student/parent PII** anywhere in code, seeds, or tests (use synthetic fixtures like *Freie Schule Aare* and `@example.ch` / `@demo.schulkern.test`).
- **Where to Start:** Follow the vertical-slice roadmap in [docs/PLAN.md](docs/PLAN.md), starting at **Phase 0**.
- **Authoritative `lernja` Source Path (`C:\workspace\lernja`):** Do NOT reinvent auth, crypto, security headers, or DB test cloning from scratch. Port and adapt directly from `C:\workspace\lernja` (see full table in [AUTH-AND-SECURITY.md](docs/architecture/AUTH-AND-SECURITY.md)):
  - `C:\workspace\lernja\lernja-proto\sdk\go\passwords\argon2id.go` — `Argon2id` (`m=19456 KiB [19 MiB], t=2, p=1` + `MigrateOnLogin`; **never use `m=64 MiB`**, which OOM-kills small hosts on login bursts, and guard hashing with a semaphore `cap = 4`).
  - `C:\workspace\lernja\lernja-identity\internal\handlers\{magic_link,password,totp,recovery,oauth,passkey,guardian_invite}.go` + `internal\store\{oauth_state,passkey_ceremony,teacher_invite}.go`.
  - `C:\workspace\lernja\lernja-gateway\internal\{cookies,middleware\security_headers,restauth}` — `__Host-session` (`15m`) + `__Host-refresh` (`7d`) `SameSite=Strict; HttpOnly; Secure; Path=/` (`ReadSessionID` fallback), sharded per-session refresh mutex, NAT-safe per-account login rate limiting, and `CSP`/`HSTS`/`COOP`/`CORP` headers.
  - `C:\workspace\lernja\lernja-proto\sdk\go\testing\testdb\testdb.go` + `clock\clock.go` — zero-dependency PostgreSQL 18 `CREATE DATABASE ... TEMPLATE` cloner (`pgx.ConnectConfig` so template DB is never polluted, failing closed unless `SCHULKERN_TEST_DB_UNAVAILABLE=1`) and deterministic `clock.Clock`.

---

## 2. Core Philosophy: Radical KISS & Minimal Hardware

Schulkern must run fast and reliably on minimal hardware (`1 vCPU / 1–2 GB RAM`):

1. **Two OS Processes Only:** One static Go 1.27+ binary (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle RSS, serving embedded Angular 22 assets via `embed.FS`) + PostgreSQL 18 (local Unix socket) + isolated `schulkern_audit` sink ([OPERATIONS-AND-DEPLOYMENT.md](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)).
2. **Forbidden Infrastructure & Libraries (Zero Bloat):**
   - **NO external brokers or sidecars:** No Redis, Kafka, NATS, RabbitMQ, MinIO, or Envoy.
   - **NO external Identity Providers:** No Keycloak, Authentik, ZITADEL, Casdoor, or `coreos/go-oidc`.
   - **NO heavy Go/TS frameworks or SDKs:** No `riverqueue/river`, Chi/Gin/Echo (use Go 1.22+ stdlib `http.ServeMux`), `goose`/`golang-migrate` (use ~55-line `embed.FS` + `pg_advisory_lock` runner), `msgraph-sdk-go` (use ~150-line `net/http` REST client), `cel-go`/`expr-lang`, `go-ical`, headless Chrome / `wkhtmltopdf` (use ~350-line pure-Go PDF 1.4 vector writer for Swiss QR-bills), `@ngrx/signals`, or Angular Material/PrimeNG.
3. **Allowed Runtime Dependencies:**
   - **Backend (`backend/go.mod`):** `github.com/helios57/NgGoRPC/wsgrpc/v2` (`v2.0.0+`), `github.com/jackc/pgx/v5`, `golang.org/x/crypto` (`argon2`), `golang.org/x/oauth2`, and `github.com/go-webauthn/webauthn`.
   - **Frontend (`frontend/package.json`):** `@angular/core`, `@angular/common`, `@angular/router`, `@angular/forms` (Angular 22 Zoneless + Signal Forms), `nggorpc` (`v2.0.0+` — `nggorpc/signals` & `nggorpc/multi-tab`), `rxjs` (`>= 7.4`), and `ts-proto` wire types (`< 100 KB` gzipped initial bundle).

---

## 3. Non-Negotiable Technical & Domain Invariants

### Transport, Wire Types & Money (`NgGoRPC v2.0.0` + `ADR-LJ-015`)
- **Go Module Path:** Always import `github.com/helios57/NgGoRPC/wsgrpc/v2` (never v1). Mount `srv.HandleWebSocket` on the shared `http.ServeMux` with exact `AllowedOrigins`, `MaxSendQueueBytes: 4 << 20`, `MaxRecvQueueBytes: 4 << 20`, `StreamWindowBytes: 64 << 10`, `WriteTimeout: 30s`, `SlowConsumerPolicy: wsgrpc.SlowConsumerResetStream`, and `EnableCompression: false`. Call **both** `wsgrpcSrv.Shutdown(ctx)` and `httpSrv.Shutdown(ctx)` on `SIGTERM`/`SIGINT`.
- **PostgreSQL `wsgrpc.TicketStore`:** Single-use 256-bit tickets (`30s` TTL) redeemed via `DELETE FROM auth_ws_tickets WHERE ticket_hash = $1 AND expires_at > now() RETURNING ...`. On logout/role change, discard unused tickets and call `srv.CloseConnectionsWhere(..., 1008, "session revoked")`.
- **Protobuf `BYTEA` Everywhere & Integer Rappen:** Never store untyped `JSONB` blobs in PostgreSQL—use Protobuf-encoded `BYTEA` ([PROTO-CONTRACTS.md](docs/architecture/PROTO-CONTRACTS.md)). Store all money strictly as **`int64` / `BIGINT` Rappen/Cents** (never `float`/`double`) with deterministic Swiss 5-Rappen split-remainder rounding.

### Lossless Outbox, Job Queue & PG18 RLS (`InTenantTx`)
- **Commit-Ordered Outbox:** Never query `domain_events` by raw `IDENTITY` sequence (`WHERE seq > last_seen_seq` silently drops out-of-order commits). Stamp `published_seq = nextval('domain_events_pub_seq')` in a single-leader Go outbox relay (`pg_try_advisory_lock` + `FOR UPDATE SKIP LOCKED`).
- **PostgreSQL 18 RLS Rule (`LERNJ-194`):** PostgreSQL 18 rejects `$1` in literal `SET LOCAL` and discards `set_config(..., true)` outside `BEGIN`. Every tenant-scoped DB operation MUST execute through `db.InTenantTx` calling `SELECT set_config('app.tenant_id', $1, true)` inside an explicit `pgx.Tx` against `FORCE ROW LEVEL SECURITY` tables.
- **Temporal & Family Schema:** Enable `btree_gist` and `citext`. Enforce `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)` (never `smallint`), `DEFERRABLE INITIALLY DEFERRED` `PERIOD` FKs (`NO ACTION`, truncating child periods before shortening `student_enrollments.active_period` on withdrawal), `EXCLUDE USING gist (...) WHERE (status = 'CONFIRMED')` on conference/care bookings (per `teacher_id` and per attending `guardian_id`), and separated `households`/`billing_accounts` with weekday-specific `bus_subscriptions`.

### Swiss Payments (SIX IG 2.4), Privacy (nDSG / DSV), UX & OS M365
- **SIX IG 2.4 Swiss QR-Bill:** `CHF` = `QR-IBAN` + 27-digit `QRR`; `EUR` = `IBAN` + `SCOR`. Type S addresses require `postal_code`, `town`, `country_code` `NOT NULL`, while **`street` and `building_number` MUST remain nullable** (supporting valid Swiss rural/hamlet *Hofnamen* and *Postfach* addresses). Deduplicate `camt.054` via `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`. Retain vouchers **10 years** unalterably (GeBüV); corrections use formal `Gutschrift` / `Storno` credit notes.
- **Health Data & Art. 4 Abs. 5 DSV Separation:** Encrypt `student_health_profiles` with `AES-256-GCM` binding **`AAD = tenant_id || ":" || student_id || ":" || field_name`** + `key_version`. Append every `READ`/`WRITE`/`EXPORT`/`DELETE` over a write-only Unix socket to the OS-separated, hash-chained `schulkern_audit` sink (`>= 1y` retention). Never log raw tokens/bodies; never put health/absence notes in SMTP, `.ics`, kitchen, or bus payloads.
- **UX, `i18n` & OS M365:** `320 px` mobile-first layout, `>= 44×44 px` tap targets, `>= 16 px` inputs, Pointer Events, `de-CH` (strictly `ss`, never `ß`) + `fr-CH`/`it-CH`/`en` ([FRONTEND-AND-UX.md](docs/architecture/FRONTEND-AND-UX.md)). Gate M365 strictly on `school_level >= 'OS'` + active consent; team-enable `educationClass` via `PUT /groups/{id}/team` without blocking `TEAM_READY` on app-only OneNote initialization.

---

## 4. Zero-Mock / Zero-Bypass Testing & 100% Coverage Rules

1. **Zero Mocks & Zero Test Bypasses (`ADR-LJ-016`):** Forbidden: SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, `API_PSK_TOKEN`, or `enable_test_mode`. Use `testdb` PG18 template clones, injected `clock.Clock`, Mailpit, local `httptest` OAuth2/Graph/Bexio servers, Vitest Chromium, Playwright E2E (`data-e2e` selectors + `@axe-core/playwright`), and Toxiproxy chaos tests.
2. **100% Handwritten Coverage & Dual Leak Check:** Merge Go (`GOCOVERDIR`) and V8 (`monocart-coverage-reports`) unit + E2E coverage to 100% on handwritten packages. On teardown, assert empty `pprof.Lookup("goroutineleak")` **and** `wsgrpcSrv.Stats().ActiveConnections == 0 && ActiveStreams == 0 && eventHub.ActiveSubscribers() == 0`.

---

## 5. Quick Reference Map

- **Roadmap:** [PLAN.md](docs/PLAN.md)
- **Architecture:** [OVERVIEW.md](docs/architecture/OVERVIEW.md) | [REALTIME-AND-TRANSPORT.md](docs/architecture/REALTIME-AND-TRANSPORT.md) | [AUTH-AND-SECURITY.md](docs/architecture/AUTH-AND-SECURITY.md) | [DATA-MODEL.md](docs/architecture/DATA-MODEL.md) | [PROTO-CONTRACTS.md](docs/architecture/PROTO-CONTRACTS.md) | [FRONTEND-AND-UX.md](docs/architecture/FRONTEND-AND-UX.md) | [OPERATIONS-AND-DEPLOYMENT.md](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)
- **Requirements:** [Customer (`REQ-CUST-*`)](docs/requirements/customer/) | [Technical (`REQ-TECH-*`)](docs/requirements/technical/)
- **Personas & Journeys:** [PROFILES.md](docs/user-profiles/PROFILES.md) | [00-TRACEABILITY-MATRIX.md](docs/user-journeys/00-TRACEABILITY-MATRIX.md) (`UJ-01`–`UJ-07`)
