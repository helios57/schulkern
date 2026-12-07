# AGENTS.md — Schulkern Engineering & Agent Handover Guide

Read this file completely before planning or writing anything in this repository. It is the single source of truth for agents (Claude Code reads it via [`CLAUDE.md`](CLAUDE.md); other agents read it directly).

---

## 0. TL;DR for Agents

1. **State:** design complete, **zero application code**. Start at [docs/PLAN.md](docs/PLAN.md) Phase 0. Do not skip phases.
2. **Trace everything:** every table, RPC, screen and test must point to a `REQ-*` ID and a `UJ-xx.Sy/Ez` step in the [traceability matrix](docs/user-journeys/00-TRACEABILITY-MATRIX.md). If it has no ID, either it should not exist or the docs must be extended first.
3. **Port, don't reinvent:** auth, crypto, cookies, security headers, `testdb` and `clock` come from `C:\workspace\lernja` (§2).
4. **Two processes, tiny dependency list, zero mocks, 100% coverage** (§3–§5). These are hard gates, not aspirations.
5. **Never commit real PII**, real school names, real IBANs or credentials (§1).

---

## 1. Status, License & Privacy Hygiene

- **Specification set:** 172 requirements (109 customer `REQ-CUST-*`, 63 technical `REQ-TECH-*`; 142 `MUST`), 15 personas (`UP-01`–`UP-15`), 12 executable journeys (`UJ-01`–`UJ-12`, 153 steps), and a role × capability matrix in [PROFILES.md §3](docs/user-profiles/PROFILES.md). Out-of-scope items are listed in [docs/requirements/README.md §4](docs/requirements/README.md).
- **License:** [MIT](LICENSE). The repository stays private until the partner school approves open-sourcing.
- **Hygiene:** NEVER commit real school names, real domains, real IBANs, credentials, or real student/parent PII to code, seeds, tests or docs. Use synthetic fixtures only: *Freie Schule Aare*, the personas in `PROFILES.md`, `@example.ch` / `@demo.schulkern.test`, and documented test IBANs.

---

## 2. Authoritative `lernja` Reuse Map (`C:\workspace\lernja`)

Do NOT write auth, crypto, security headers or DB test cloning from scratch. Port and adapt (full table in [AUTH-AND-SECURITY.md §1](docs/architecture/AUTH-AND-SECURITY.md)):

| Source in `C:\workspace\lernja` | Use in Schulkern | Non-negotiable detail |
| :--- | :--- | :--- |
| `lernja-proto\sdk\go\passwords\argon2id.go` | `internal/auth/passwords` | `m=19456 KiB (19 MiB), t=2, p=1` + `MigrateOnLogin`, guarded by a semaphore `cap = 4`. **Never `m=64 MiB`** (it OOM-kills small hosts during login bursts). |
| `lernja-identity\internal\handlers\{magic_link,password,totp,recovery,oauth,passkey,guardian_invite,guardian_link_revoke,erasure,export_subject_data}.go` + `internal\store\{oauth_state,passkey_ceremony,teacher_invite}.go` | `internal/auth`, `internal/domain/compliance` | Hashed single-use tokens, server-side PKCE, ceremonies in PG with `DELETE … RETURNING`, anti-enumeration. |
| `lernja-gateway\internal\{cookies,middleware\security_headers,restauth}` | `internal/httpapi` | `__Host-session` (`15m`) + `__Host-refresh` (`7d`), `SameSite=Strict; HttpOnly; Secure; Path=/`, `ReadSessionID` fallback, sharded per-session refresh mutex, NAT-safe per-account rate limiting, `CSP`/`HSTS`/`COOP`/`CORP`. |
| `lernja-proto\sdk\go\crypto\aesgcm.go` | `internal/crypto` | Extended with mandatory AAD + `key_version`. |
| `lernja-proto\sdk\go\testing\testdb\testdb.go` + `clock\clock.go` | `internal/testfx` | PG18 `CREATE DATABASE … TEMPLATE` cloner via `pgx.ConnectConfig` (template never polluted), failing closed unless `SCHULKERN_TEST_DB_UNAVAILABLE=1`; deterministic `clock.Clock`. |

---

## 3. Radical KISS & Minimal Hardware

Target: `1 vCPU / 1–2 GB RAM`, 300 students, 150 live sockets ([OVERVIEW.md](docs/architecture/OVERVIEW.md)).

1. **Two OS processes only:** one static Go 1.27+ binary (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle RSS, `< 250 MB` peak, Angular 22 assets via `embed.FS`) + PostgreSQL 18 (local Unix socket). The isolated `schulkern audit-sink` mode runs as the separate OS user `schulkern_audit` ([OPERATIONS-AND-DEPLOYMENT.md](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)).
2. **Forbidden:**
   - Brokers/sidecars: Redis, Kafka, NATS, RabbitMQ, MinIO, Envoy.
   - External IdPs: Keycloak, Authentik, ZITADEL, Casdoor, `coreos/go-oidc`.
   - Heavy libraries: `riverqueue/river`, Chi/Gin/Echo (use stdlib `http.ServeMux`), `goose`/`golang-migrate` (use the ~55-line `embed.FS` + `pg_advisory_lock` runner), `msgraph-sdk-go` (use the ~150-line `net/http` client), `cel-go`/`expr-lang`, `go-ical`, headless Chrome / `wkhtmltopdf` (use the in-house PDF 1.4 writer), `@ngrx/signals`, Angular Material/PrimeNG, any third-party captcha or analytics.
3. **Allowed runtime dependencies (exhaustive):**
   - **Backend:** `github.com/helios57/NgGoRPC/wsgrpc/v2` (`v2.0.0+`), `github.com/jackc/pgx/v5`, `golang.org/x/crypto`, `golang.org/x/oauth2`, `github.com/go-webauthn/webauthn`.
   - **Frontend:** `@angular/core`, `@angular/common`, `@angular/router`, `@angular/forms` (Zoneless + Signal Forms), `nggorpc` (`v2.0.0+`, incl. `nggorpc/signals` & `nggorpc/multi-tab`), `rxjs` (`>= 7.4`), `ts-proto` wire types. Initial bundle `< 100 KB` gzipped.
   - Anything else needs a written justification against `REQ-TECH-SYS-003` and an update of this list.

---

## 4. Non-Negotiable Technical & Domain Invariants

### Transport & Wire
- Import `github.com/helios57/NgGoRPC/wsgrpc/v2` (never v1). Mount `srv.HandleWebSocket` on the shared `http.ServeMux` with exact `AllowedOrigins`, `MaxSendQueueBytes: 4 << 20`, `MaxRecvQueueBytes: 4 << 20`, `StreamWindowBytes: 64 << 10`, `WriteTimeout: 30s`, `SlowConsumerPolicy: wsgrpc.SlowConsumerResetStream`, `EnableCompression: false`. On `SIGTERM`/`SIGINT`, call **both** `wsgrpcSrv.Shutdown(ctx)` and `httpSrv.Shutdown(ctx)`.
- PostgreSQL `wsgrpc.TicketStore`: single-use 256-bit tickets (`30s` TTL) redeemed via `DELETE FROM auth_ws_tickets WHERE ticket_hash = $1 AND expires_at > now() RETURNING …`. On logout/role change: discard tickets + `srv.CloseConnectionsWhere(…, 1008, "session revoked")`. On relationship changes: `AuthzFactsChanged` → close only the affected streams ([REALTIME-AND-TRANSPORT.md §4](docs/architecture/REALTIME-AND-TRANSPORT.md)).
- Protobuf everywhere: structured blobs are Protobuf `BYTEA`, never untyped `JSONB` ([PROTO-CONTRACTS.md](docs/architecture/PROTO-CONTRACTS.md)). JSON/XML exist only inside external adapters.
- Money is `int64` / `BIGINT` Rappen, never `float`/`double`. Percentage splits use deterministic 5-Rappen rounding with the remainder going to share index 0.
- Time: civil dates are `DATE`/`daterange`, wall-clock times are `Europe/Zurich`, instants are `TIMESTAMPTZ`. Domain code never calls `time.Now()`; it uses `clock.Clock` (DST days are tested).

### Database (PostgreSQL 18)
- **Commit-ordered outbox:** never read `domain_events` by raw `IDENTITY` (`WHERE seq > last_seen_seq` silently drops out-of-order commits). A single-leader relay (`pg_try_advisory_lock` + `FOR UPDATE SKIP LOCKED`) stamps `published_seq = nextval('domain_events_pub_seq')`.
- **RLS rule (`LERNJ-194`):** PG18 rejects `$1` in `SET LOCAL` and discards `set_config(…, true)` outside `BEGIN`. Every tenant-scoped operation runs through `db.InTenantTx`, which calls `SELECT set_config('app.tenant_id', $1, true)` inside an explicit `pgx.Tx`, against `FORCE ROW LEVEL SECURITY` tables.
- **Temporal schema:** `btree_gist` + `citext`. `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)` (never `smallint`). `DEFERRABLE INITIALLY DEFERRED` `PERIOD` FKs (`NO ACTION`); on withdrawal, truncate child periods **before** shortening `student_enrollments.active_period`. `EXCLUDE USING gist (…) WHERE (status = 'CONFIRMED')` on conference/care bookings (per `teacher_id` and per attending `guardian_id`, with denormalised `slot_period`).
- **Families:** `households` ≠ `billing_accounts`. Guardian links carry explicit flags (`custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only`). `bus_subscriptions` are per weekday + direction.
- **Migrations:** expand → migrate → contract across ≥ 2 releases, `lock_timeout = '2s'`, `CREATE INDEX CONCURRENTLY`.
- **Retention:** every personal-data table registers a retention category (`REQ-TECH-DB-008`).

### Security & Privacy
- **Authorization:** only through `internal/authz` (deny by default). The matrix in `PROFILES.md §3` is the contract, and it is tested for every RPC × persona.
- **Sensitive tier** (health, support plans, incidents, medication, income declarations, custody documents, trial feedback): `AES-256-GCM` with **`AAD = tenant_id || ":" || student_id || ":" || field_name`** + `key_version`. Every `READ`/`WRITE`/`EXPORT`/`DELETE` of health, support plan, incident and medication data goes over the write-only Unix socket to the hash-chained `schulkern_audit` sink (`>= 1 y`).
- **Never** log raw tokens, bodies, names or reasons. **Never** put health or absence notes into SMTP, Web Push, `.ics`, kitchen or bus payloads. Minimisation is enforced at serialization, not in CSS.
- **Step-up** (fresh second factor ≤ 10 min) is required for sensitive actions. **Mandatory MFA** applies to every staff role.

### Swiss Payments, UX & M365
- **SIX QR-bill IG 2.4** (valid from 14 Nov 2026): `CHF` = `QR-IBAN` + 27-digit `QRR`; `EUR` = `IBAN` + `SCOR`/`NON`. Type S addresses require `postal_code`, `town` and `country_code` (`NOT NULL`), while **`street` and `building_number` stay nullable** (rural *Hofnamen*, *Postfach*). `camt` dedup via `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`. Vouchers are kept **10 years** unalterable (GeBüV); corrections use `Gutschrift`/`Storno`.
- **UX:** `320 px` mobile-first, `>= 44×44 px` targets, `>= 16 px` inputs, Pointer Events, `data-e2e` selectors, WCAG 2.2 AA. Locales `de-CH` (strictly `ss`, never `ß`), `fr-CH`, `it-CH`, `en` ([FRONTEND-AND-UX.md](docs/architecture/FRONTEND-AND-UX.md)). Printouts are server-side A4 portrait PDFs.
- **M365:** only for `school_level >= 'OS'` with active consent. Team-enable `educationClass` via `PUT /groups/{id}/team`, and never block `TEAM_READY` on OneNote initialization.

---

## 5. Zero-Mock / Zero-Bypass Testing & Coverage

1. **Forbidden (`ADR-LJ-016`):** SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, `API_PSK_TOKEN`, `enable_test_mode`, `time.Sleep` for timing. **Use:** `testdb` PG18 clones, `clock.Clock`, Mailpit, local `httptest` OAuth2/Graph/Bexio servers, Vitest browser mode (Chromium), Playwright E2E (`data-e2e` + `@axe-core/playwright`), Toxiproxy.
2. **100% handwritten coverage:** merge Go (`GOCOVERDIR`) and V8 (`monocart-coverage-reports`) unit + E2E coverage.
3. **Leak gate on teardown:** `pprof.Lookup("goroutineleak")` is empty **and** `ActiveConnections == 0 && ActiveStreams == 0 && eventHub.ActiveSubscribers() == 0`.
4. **Journey tags:** each `UJ-xx.Sy` / `UJ-xx.Ez` has exactly one Playwright test tagged `@UJ-xx.Sy`.

---

## 6. Working on the Docs (Until Code Exists, This Is the Work)

- **Requirement IDs are permanent.** Append with the next free number, never renumber, and strike through withdrawn ones ([conventions](docs/requirements/README.md)).
- **Adding a use case** = requirement row + journey step (happy path and at least one edge/denial case) + matrix row + persona capability check, in the **same commit**. Update the counts in `docs/requirements/README.md`, the matrix header and §1 above.
- **Language:** docs in English; Swiss terms in *italics* with the code name in backticks (see [GLOSSARY.md](docs/GLOSSARY.md)).
- **Commits:** Conventional Commits (`docs:`, `feat:`, `fix:`, `test:`, `chore:`), imperative mood, one logical change per commit.

---

## 7. Quick Reference Map

- **Roadmap:** [PLAN.md](docs/PLAN.md) · **Glossary:** [GLOSSARY.md](docs/GLOSSARY.md)
- **Architecture:** [OVERVIEW](docs/architecture/OVERVIEW.md) · [REALTIME-AND-TRANSPORT](docs/architecture/REALTIME-AND-TRANSPORT.md) · [AUTH-AND-SECURITY](docs/architecture/AUTH-AND-SECURITY.md) · [DATA-MODEL](docs/architecture/DATA-MODEL.md) · [PROTO-CONTRACTS](docs/architecture/PROTO-CONTRACTS.md) · [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) · [OPERATIONS-AND-DEPLOYMENT](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)
- **Requirements:** [index & out-of-scope](docs/requirements/README.md) · [customer `REQ-CUST-*`](docs/requirements/customer/) · [technical `REQ-TECH-*`](docs/requirements/technical/)
- **People & journeys:** [PROFILES.md](docs/user-profiles/PROFILES.md) (`UP-01`–`UP-15` + capability matrix) · [00-TRACEABILITY-MATRIX.md](docs/user-journeys/00-TRACEABILITY-MATRIX.md) (`UJ-01`–`UJ-12`)
