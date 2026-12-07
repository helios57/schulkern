# AGENTS.md — Schulkern Engineering Rules & Agent Handover

The single source of truth for every coding agent and human contributor. Claude Code loads it via [`CLAUDE.md`](CLAUDE.md). **Read §0–§2 at the start of every session; consult the rest when relevant.**

---

## 0. TL;DR

1. **State:** the specification is complete, and **no application code exists yet**. Implementation starts at [docs/PLAN.md](docs/PLAN.md) Phase 0 (walking skeleton). Do not skip phases.
2. **Trace everything:** every table, RPC, screen and test points to a `REQ-*` ID and a `UJ-xx.Sy/Ez` step ([traceability matrix](docs/user-journeys/00-TRACEABILITY-MATRIX.md)). No ID → either it should not exist, or the docs are extended first.
3. **Decisions are settled:** read [docs/DECISIONS.md](docs/DECISIONS.md) before proposing architecture. Do not reopen a decision without new facts.
4. **Keep it small and working:** one Go binary + PostgreSQL, a short dependency list, real-database tests, no mocks (§4–§6). Build the simplest version that satisfies the journey step (§7).
5. **Port, don't reinvent:** auth, crypto, cookies, headers, `testdb`, `clock` come from `C:\workspace\lernja` (§3).
6. **Never commit real PII**, real school names, real IBANs or credentials.

---

## 1. Status & Numbers (Update When They Change)

- **Requirements:** 172 IDs, 171 active (136 `MUST`, 29 `SHOULD`, 6 `COULD`, 1 withdrawn), in 7 customer areas and 6 technical areas. Index, conventions and **out-of-scope list**: [docs/requirements/README.md](docs/requirements/README.md).
- **Personas:** `UP-01`–`UP-15`, plus the role × capability matrix in [PROFILES.md §3](docs/user-profiles/PROFILES.md), which is the authorization contract.
- **Journeys:** `UJ-01`–`UJ-12` with 153 steps.
- **Decisions:** `D-01`–`D-17`.
- **License:** MIT. The repository stays private until the partner school approves open-sourcing. Fixtures: *Freie Schule Aare*, the personas, `@example.ch` / `@demo.schulkern.test`.

---

## 2. Session Start: What to Read (and What Not)

| Task | Read | Skip |
| :--- | :--- | :--- |
| Any task | This file, [DECISIONS.md](docs/DECISIONS.md) | `docs/archive/` (774 KB German research draft — historical only; grep it for a specific term if really needed, never read it whole) |
| Implementing a phase | [PLAN.md](docs/PLAN.md) phase section → the listed journeys → the referenced requirement rows → the matching architecture doc | Unrelated journeys |
| Changing requirements/journeys | [requirements/README.md](docs/requirements/README.md) conventions, the matrix rows involved, §8 below | — |
| Domain terms | [GLOSSARY.md](docs/GLOSSARY.md) | — |

Architecture docs by topic: [OVERVIEW](docs/architecture/OVERVIEW.md) (budget, dependencies) · [REALTIME-AND-TRANSPORT](docs/architecture/REALTIME-AND-TRANSPORT.md) (outbox, event hub, rights changes) · [AUTH-AND-SECURITY](docs/architecture/AUTH-AND-SECURITY.md) (login, roles, step-up) · [DATA-MODEL](docs/architecture/DATA-MODEL.md) (tables, constraints, retention) · [PROTO-CONTRACTS](docs/architecture/PROTO-CONTRACTS.md) (services, money/time types, errors) · [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) · [OPERATIONS-AND-DEPLOYMENT](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md).

---

## 3. `lernja` Reuse Map (`C:\workspace\lernja`, Read-Only)

| Source | Target | Non-negotiable detail |
| :--- | :--- | :--- |
| `lernja-proto\sdk\go\passwords\argon2id.go` | `internal/auth/passwords` | `m=19456 KiB (19 MiB), t=2, p=1` + `MigrateOnLogin`, semaphore `cap = 4`. **Never `m=64 MiB`** (OOM on small hosts). |
| `lernja-identity\internal\handlers\{magic_link,password,totp,recovery,oauth,passkey,guardian_invite,guardian_link_revoke,erasure,export_subject_data}.go` + `internal\store\{oauth_state,passkey_ceremony,teacher_invite}.go` | `internal/auth`, `internal/domain/compliance` | Hashed single-use tokens; server-side PKCE; ceremonies in PG with `DELETE … RETURNING`; anti-enumeration. |
| `lernja-gateway\internal\{cookies,middleware\security_headers,restauth}` | `internal/httpapi` | `__Host-session` (`15m`) + `__Host-refresh` (`7d`), `SameSite=Strict; HttpOnly; Secure; Path=/`; `ReadSessionID` fallback; sharded refresh mutex; NAT-safe per-account rate limit; security headers. |
| `lernja-proto\sdk\go\crypto\aesgcm.go` | `internal/crypto` | Add mandatory AAD + `key_version`. |
| `lernja-proto\sdk\go\testing\testdb\testdb.go` + `clock\clock.go` | `internal/testfx` | PG18 `CREATE DATABASE … TEMPLATE` via `pgx.ConnectConfig`; fails closed unless `SCHULKERN_TEST_DB_UNAVAILABLE=1`; deterministic `clock.Clock`. **Port these first (Phase 0).** |

Copy the code and adapt names and packages, but keep the proven parameters and their tests.

---

## 4. Runtime Shape & Dependencies

Target host: `1 vCPU / 1–2 GB RAM`, 50–500 students ([OVERVIEW.md](docs/architecture/OVERVIEW.md)).

- **Processes:** one static Go 1.27+ binary (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle RSS, `< 250 MB` peak, Angular assets via `embed.FS`) + PostgreSQL 18 on a local Unix socket. Nothing else (D-01).
- **Allowed runtime dependencies (exhaustive):**
  - **Backend:** `github.com/helios57/NgGoRPC/wsgrpc/v2` (`v2.0.0+`), `github.com/jackc/pgx/v5`, `golang.org/x/crypto`, `golang.org/x/oauth2`, `github.com/go-webauthn/webauthn`.
  - **Frontend:** `@angular/core`, `@angular/common`, `@angular/router`, `@angular/forms` (Zoneless + Signal Forms), `nggorpc` (`v2.0.0+`, `nggorpc/signals`, `nggorpc/multi-tab`), `rxjs` (`>= 7.4`), `ts-proto` wire types. Initial bundle `< 100 KB` gzipped.
  - Dev/test tools (Playwright, Vitest, `axe-core`, `protoc`, Mailpit) are fine. Any new **runtime** dependency needs a written justification against `REQ-TECH-SYS-003` and an update of this list.
- **Forbidden:** Redis, Kafka, NATS, RabbitMQ, MinIO, Envoy; Keycloak, Authentik, ZITADEL, Casdoor, `coreos/go-oidc`; `riverqueue/river`; Chi/Gin/Echo (use `http.ServeMux`); `goose`/`golang-migrate` (use the ~55-line `embed.FS` + `pg_advisory_lock` runner); `msgraph-sdk-go` (~150-line `net/http` client instead); `cel-go`/`expr-lang`; `go-ical`; headless Chrome / `wkhtmltopdf` (in-house PDF 1.4 writer); `@ngrx/signals`; Angular Material/PrimeNG; third-party captcha or analytics; WebTransport/QUIC (D-03).

---

## 5. Technical & Domain Invariants

### Transport & Wire
- `wsgrpc/v2` (never v1), mounted on the shared `http.ServeMux` with exact `AllowedOrigins`, `MaxSendQueueBytes: 4 << 20`, `MaxRecvQueueBytes: 4 << 20`, `StreamWindowBytes: 64 << 10`, `WriteTimeout: 30s`, `SlowConsumerPolicy: wsgrpc.SlowConsumerResetStream`, `EnableCompression: false`. On `SIGTERM`/`SIGINT`, call **both** `wsgrpcSrv.Shutdown(ctx)` and `httpSrv.Shutdown(ctx)`.
- WebSocket auth via single-use 256-bit tickets (`30s`) in PostgreSQL, redeemed by `DELETE … WHERE ticket_hash = $1 AND expires_at > now() RETURNING …`. Logout/role change → discard tickets + `CloseConnectionsWhere(…, 1008, "session revoked")`. Relationship change → `AuthzFactsChanged` closes only affected streams.
- Structured payloads are Protobuf `BYTEA` (never untyped `JSONB`). JSON/XML only inside external adapters (OAuth, Graph, camt, DSAR ZIP, accounting CSV).
- Money: `int64`/`BIGINT` Rappen, never floats. Percentage splits use 5-Rappen rounding, with the remainder going to share index 0.
- Time: `DATE`/`daterange` for civil dates; `Europe/Zurich` wall-clock for cutoffs; `TIMESTAMPTZ` for instants. Domain code uses `clock.Clock`, never `time.Now()`.

### Database
- **Outbox:** never read `domain_events` by `IDENTITY` (`seq > last_seen` loses out-of-order commits). A single-leader relay (`pg_try_advisory_lock` + `FOR UPDATE SKIP LOCKED`) stamps `published_seq = nextval('domain_events_pub_seq')`.
- **RLS (`LERNJ-194`):** PG18 rejects `$1` in `SET LOCAL` and discards `set_config(…, true)` outside `BEGIN`. All tenant-scoped SQL runs through `db.InTenantTx` → `SELECT set_config('app.tenant_id', $1, true)` inside an explicit `pgx.Tx`, against `FORCE ROW LEVEL SECURITY` tables.
- **Temporal:** `btree_gist` + `citext`; `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)`; `DEFERRABLE INITIALLY DEFERRED` `PERIOD` FKs (`NO ACTION`); on withdrawal, truncate child periods **before** shortening `active_period`; `EXCLUDE USING gist (…) WHERE (status = 'CONFIRMED')` for bookings, with denormalised `slot_period` on attendee rows.
- **Families:** `households` ≠ `billing_accounts`; guardian link flags `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only`; bus subscriptions per weekday + direction.
- **Migrations** stay compatible with the previous binary (add now, remove next release), use `lock_timeout = '2s'`, and run on start.
- **Retention:** every personal-data table registers a retention category.

### Security & Privacy
- Authorization only through `internal/authz` (deny by default), tested against the matrix in `PROFILES.md §3`.
- **Health tier** (health profiles, support plans, medication, incident details): `AES-256-GCM`, **`AAD = tenant_id || ":" || student_id || ":" || field_name`**, `key_version`, and every access recorded via `audit.append(...)` in the hash-chained `audit` schema owned by a separate DB role (D-04, D-05). Other confidential data relies on `authz` + file permissions + encrypted backups.
- Never log tokens, bodies, names or reasons. Never put health or absence details in email, push, `.ics`, kitchen or bus payloads; minimise at serialization.
- Mandatory MFA for staff; step-up (second factor ≤ 10 min) for sensitive actions.

### Swiss Specifics
- **QR-bill SIX IG 2.4:** `CHF` = `QR-IBAN` + 27-digit `QRR`; `EUR` = `IBAN` + `SCOR`/`NON`. Type S address: `postal_code`, `town`, `country_code` `NOT NULL`; **`street`, `building_number` nullable**. `camt` dedup `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`. Finalized vouchers are immutable for 10 years (GeBüV); use `Gutschrift`/`Storno` for corrections.
- **UX:** `320 px` first, `>= 44 px` targets, `>= 16 px` inputs, Pointer Events, `data-e2e` selectors, WCAG 2.2 AA. Locales `de-CH` (always `ss`, never `ß`), `fr-CH`, `en`; `it-CH` later (D-15). Printouts are server-side A4 portrait PDFs.
- **M365:** only `school_level >= 'OS'` with consent; off by default; never block `TEAM_READY` on OneNote.

---

## 6. Testing Rules

1. **No mocks, no bypasses:** forbidden are SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, `API_PSK_TOKEN`, `enable_test_mode`, `time.Sleep` for timing. Use `testdb` clones, `clock.Clock`, Mailpit, local `httptest` servers for OAuth/Graph/Bexio, Vitest browser mode, Playwright.
2. **Coverage:** `go test -cover` ≥ 90 % on `domain/*`, `auth`, `authz`, `outbox`, `qrbill`, `iso20022`, `finance`. Frontend stores/services get unit tests. No E2E coverage merging (D-09).
3. **Journeys:** each `UJ-xx.Sy` / `UJ-xx.Ez` has one Playwright test tagged `@UJ-xx.Sy`. Live updates are asserted "visible within 2 s, no reload" (D-10).
4. **Offline/reconnect:** `context.setOffline(true)` and server restarts, not Toxiproxy.
5. **Leak check after each test:** `ActiveConnections == 0`, `ActiveStreams == 0`, `ActiveSubscribers() == 0`, goroutines back to baseline ±2.
6. **Authorization matrix test:** every RPC × persona. A new RPC without a matrix row fails CI.

---

## 7. Pragmatism Rules (Read Before Adding Anything)

These rules exist because earlier drafts drifted into over-engineering. Apply them both ways: **don't add complexity, and don't strip out what the journeys actually need.**

**Against over-engineering**
1. **Journey first.** Build exactly what the journey step asserts. If you want more, add a step first, and justify it.
2. **The 50-student test.** A new `MUST` must be something a 50-student school would miss in its first year. Otherwise it is a `SHOULD`/`COULD`.
3. **Boring beats clever.** Prefer a table + `FOR UPDATE SKIP LOCKED` over a framework, a CSV export over an API integration, a runbook step over a CLI feature, a printed list over an offline mode.
4. **No new process, daemon or service.** Ever, without a new decision entry.
5. **Numbers must be measurable** with the tools we have. Don't write budgets nobody can check (no sub-50 ms E2E assertions).
6. **No speculative abstraction:** no plugin systems, no generic rule engines, no multi-tenant admin UIs, no feature flags except the M365 switch.

**Against over-correction**
7. **Don't remove safety for simplicity.** RLS, the outbox ordering rule, ticket auth, AAD binding, the `>= 5` half-day check, Type S address rules, and GeBüV immutability stay, even when a shortcut looks tempting.
8. **Don't rewrite settled decisions** because a different approach is also valid. Valid is not enough; it must solve a real problem the current design has.
9. **Don't renumber, rename or reorganise** docs and IDs for aesthetics. Make targeted edits.
10. **Don't gold-plate docs.** If a journey step already proves a behaviour, don't add another one that proves the same thing.

---

## 8. Maintaining the Docs (Procedure + Checks)

**When adding or changing a use case, in one commit:**
1. Add or change the requirement row (next free number; IDs are permanent; withdrawn rows stay struck through with `WITHDRAWN` and a decision link).
2. Add or adjust the journey step(s): happy path + at least one denial or edge case. Update the journey's "Covered Requirements" header.
3. Add or adjust the matrix row (personas, steps, spec).
4. Check the persona capability matrix in `PROFILES.md §3`.
5. Update the counts in `docs/requirements/README.md`, the matrix header and §1 above.
6. If an architectural trade-off is involved, add a `D-xx` entry to `DECISIONS.md`.

**Consistency checks** (Git Bash, run from the repo root; all must print nothing):
```bash
# 1. Steps referenced in the matrix that do not exist in any journey
comm -23 <(grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u) \
         <(grep -ohE '^### `UJ-[0-9]{2}\.S[0-9]+|^\| `UJ-[0-9]{2}\.E[0-9]+' docs/user-journeys/UJ-*.md | grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' | sort -u)
# 2. Requirement IDs defined but missing from the matrix
comm -23 <(grep -ohE '^\| ~?~?`REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/requirements/*/*.md | grep -oE 'REQ-[A-Z]+-[A-Z]+-[0-9]{3}' | sort -u) \
         <(grep -oE 'REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u)
# 3. Duplicate requirement IDs
grep -ohE '^\| ~?~?`REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/requirements/*/*.md | grep -oE 'REQ-[A-Z0-9-]+' | sort | uniq -d
# 4. German sharp s (U+00DF) in docs: de-CH uses ss; only the rule mentions themselves are allowed
grep -rn --include=*.md 'ß' . | grep -v archive | grep -vE 'never .ß|no .ß|zero .ß|without .ß|.ß. scan'
```

---

## 9. Working Conventions

- **Language:** docs and code in English. Swiss terms in *italics* with the code name in backticks ([GLOSSARY.md](docs/GLOSSARY.md)). UI German is Swiss Standard German (`ss`, never `ß`).
- **Tone in docs:** plain, factual, no capital letters for emphasis (use **bold**).
- **Commits:** Conventional Commits (`docs:`, `feat:`, `fix:`, `test:`, `chore:`), one logical change each, ending with the agent co-author line where applicable. The owner pushes to `main` directly in this pre-code phase. Push only when asked.
- **Environment:** the developer machine is Windows 11 (PowerShell + Git Bash). CI and production are Linux, so write POSIX shell for anything that ships.
- **`C:\workspace\lernja` is read-only** from this project.
