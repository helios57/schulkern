# AGENTS.md — Rules for Agents and Contributors

Single source of truth for every coding agent (Claude Code loads it via [`CLAUDE.md`](CLAUDE.md)). **Read §0–§2 every session**; use the rest as reference.

## 0. TL;DR

1. **State:** the specification is complete, and no application code exists yet. Start at [docs/PLAN.md](docs/PLAN.md) Phase 0. The first deliverable is the **`epochs` feature** (epoch modules) on a minimal core. Don't skip phases.
2. **Who builds:** 100 % Claude Code. Users only review designs and test builds and give feedback; turn every feedback item into a spec change, then code ([ADR-25](docs/DECISIONS.md)). Never add a step that needs a human, except users' acceptance of a test build.
3. **Modular:** a small core plus features that each work alone, and adapters to existing systems ([ADR-24](docs/DECISIONS.md)). A feature never imports another feature.
4. **Trace:** every table, RPC, screen and test points to a `REQ-*` and a `UJ-xx.Sy/Ez` ([matrix](docs/user-journeys/00-TRACEABILITY-MATRIX.md)). No ID → extend the docs first or don't build it.
5. **Decisions are settled:** [docs/DECISIONS.md](docs/DECISIONS.md) (`ADR-01`…`ADR-25`). Change one only with new facts, by editing the ADR in place.
6. **Small and working:** one Go binary + PostgreSQL, one installation per school, a short dependency list, no mocks (§4–§6). Build the simplest thing that passes the journey step (§7).
7. **Port, don't reinvent:** auth, crypto, cookies, headers, `testdb` and `clock` come from `C:\workspace\lernja` (§3).
8. **Never commit real personal data,** school names, IBANs or credentials. Use *Freie Schule Aare*, the personas, and `@example.ch` / `@demo.schulkern.test`.

## 1. Numbers (Keep Current)

176 requirements (141 MUST · 29 SHOULD · 6 COULD) · 15 personas · 13 journeys with 164 steps · 25 ADRs. MIT license; the repository stays private until the partner school approves publication.

## 2. What to Read

| Task | Read |
| :--- | :--- |
| Any | This file, [DECISIONS.md](docs/DECISIONS.md) |
| Implementing | [PLAN.md](docs/PLAN.md) phase → its journeys → referenced requirement rows → matching [architecture](docs/architecture/) doc |
| Changing specs | [requirements/README.md](docs/requirements/README.md), the matrix rows involved, §8 |
| Domain terms | [GLOSSARY.md](docs/GLOSSARY.md) |

Architecture: [OVERVIEW](docs/architecture/OVERVIEW.md) · [REALTIME-AND-TRANSPORT](docs/architecture/REALTIME-AND-TRANSPORT.md) · [AUTH-AND-SECURITY](docs/architecture/AUTH-AND-SECURITY.md) · [DATA-MODEL](docs/architecture/DATA-MODEL.md) · [PROTO-CONTRACTS](docs/architecture/PROTO-CONTRACTS.md) · [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) · [OPERATIONS-AND-DEPLOYMENT](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md). People: [PROFILES.md](docs/user-profiles/PROFILES.md) (§3 = authorization contract).

## 3. `lernja` Port Map (`C:\workspace\lernja`, Read-Only)

| Source | Target | Keep exactly |
| :--- | :--- | :--- |
| `lernja-proto\sdk\go\passwords\argon2id.go` | `internal/auth/passwords` | `m=19456 KiB, t=2, p=1`, `MigrateOnLogin`, semaphore `cap 4`. **Never `m=64 MiB`** (OOM). |
| `lernja-identity\internal\handlers\{magic_link,password,totp,recovery,oauth,passkey,guardian_invite,guardian_link_revoke,erasure,export_subject_data}.go`, `internal\store\{oauth_state,passkey_ceremony,teacher_invite}.go` | `internal/auth`, `internal/domain/compliance` | Hashed single-use tokens, server-side PKCE, ceremonies in PG with `DELETE … RETURNING`, anti-enumeration |
| `lernja-gateway\internal\{cookies,middleware\security_headers,restauth}` | `internal/httpapi` | `__Host-session` 15m + `__Host-refresh` 7d (`SameSite=Strict; HttpOnly; Secure`), `ReadSessionID` fallback, sharded refresh mutex, per-account rate limit, headers |
| `lernja-proto\sdk\go\crypto\aesgcm.go` | `internal/crypto` | Add AAD + `key_version` |
| `lernja-proto\sdk\go\testing\testdb\testdb.go`, `clock\clock.go` | `internal/testfx` | PG18 template clones via `pgx.ConnectConfig`; fail closed unless `SCHULKERN_TEST_DB_UNAVAILABLE=1`. **Port first.** |

Remove any multi-tenant parts while porting (ADR-02). Keep the parameters and the tests.

## 4. Stack & Dependencies

- **Runtime:** Go ≥ 1.27 (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB`) + PostgreSQL 18 on a Unix socket. Angular 22 (zoneless, Signal Forms, Vitest), embedded via `embed.FS`.
- **Allowed runtime dependencies (exhaustive):**
  - **Go:** `github.com/helios57/NgGoRPC/wsgrpc/v2`, `github.com/jackc/pgx/v5`, `golang.org/x/crypto`, `golang.org/x/oauth2`, `github.com/go-webauthn/webauthn` (pin the minor version).
  - **Web:** `@angular/{core,common,router,forms}`, `nggorpc` ≥ 2 (`/signals`, `/multi-tab`), `rxjs`, `ts-proto` runtime.
  - **Ported with attribution, not imported:** the QR encoder from `rsc.io/qr` (BSD-3) in `internal/qrbill/qr`.
  - **Host tools invoked by the CLI:** `pg_dump`/`pg_restore`, `age`.
  - Dev tools (Playwright, Vitest, `axe-core`, `protoc`, `buf`, Mailpit) are free to use.
- **Use the stdlib instead of libraries:** `http.ServeMux`, `http.CrossOriginProtection` (CSRF), `uuid`, `os.Root`, `crypto/ecdh` + `crypto/hkdf` (Web Push), `encoding/xml` (camt/pain), `testing/synctest`.
- **Forbidden:** Redis, Kafka, NATS, RabbitMQ, MinIO, Envoy, any IdP (Keycloak, Authentik, ZITADEL), `coreos/go-oidc`, job-queue libraries, web frameworks (Chi/Gin/Echo), migration tools, `msgraph-sdk-go`, rule engines (`cel-go`, `expr-lang`), `go-ical`, headless Chrome / `wkhtmltopdf`, NgRx, Angular Material/PrimeNG, captchas, analytics, WebTransport.

## 5. Invariants

**Transport**
- `wsgrpc/v2` on the shared mux with exact `AllowedOrigins`, `MaxSendQueueBytes`/`MaxRecvQueueBytes 4 << 20`, `StreamWindowBytes 64 << 10`, `WriteTimeout 30s`, `SlowConsumerResetStream`, compression off. Shutdown calls **both** `wsgrpcSrv.Shutdown` and `httpSrv.Shutdown`.
- Single-use 30 s WS tickets in PG (`DELETE … RETURNING`). Logout or role change → delete tickets + `CloseConnectionsWhere(…, 1008, …)`. Fact change → `AuthzFactsChanged` (affected streams only).
- **Outbox:** never read `domain_events` by `IDENTITY`. A single-leader relay stamps `published_seq` in commit order.

**Data**
- One database = one school: no `tenant_id`, no RLS. Plain `pgx.Tx`.
- `btree_gist` + `citext`. `daterange` `WITHOUT OVERLAPS` keys. `PERIOD` FKs `NO ACTION DEFERRABLE INITIALLY DEFERRED` (the referenced key is not deferrable). Withdrawal: children first, then the enrollment, in one transaction.
- `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)`.
- Bookings: `EXCLUDE … WHERE (status = 'CONFIRMED')` per teacher slot. A guardian's overlapping bookings are a warning.
- Protobuf `BYTEA` payloads (no untyped `JSONB`). Money is `BIGINT` Rappen, splits use 5-Rappen rounding with the remainder on share 0. `Europe/Zurich` wall-clock via `clock.Clock` (never `time.Now()` in domain code).
- Guardian flags: `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only`. `households` ≠ `billing_accounts`.
- Migrations stay compatible with the previous binary. Every personal-data table has a retention category.

**Features & adapters (ADR-24)**
- Core = auth, `authz`, people, classes, enrollments, settings, calendar, consents, documents, audit, retention, outbox, jobs, email, PDF, i18n, adapters, rollover. Everything else is a feature in `internal/domain/<feature>`, enabled via `SCHULKERN_FEATURES`.
- A feature imports only core; its tables reference only core tables. Cross-feature effects are domain events handled only if the receiver is enabled. Disabled = `UNIMPLEMENTED`, no routes, jobs or consumers; data is kept.
- External data enters and leaves only through adapters (`RosterSource`, `ExportSink`, `BillingSink`), with `external_source`/`external_id`.

**Overrides, never dead ends (ADR-23)**
- Business rules warn; staff who own the rule override with a reason (stored, audited, badged). Users without that role send the request to staff instead of being refused.
- Hard stops only for access control and security, consent and court orders, data integrity and races, and output a bank or authority rejects. Each hard stop shows the way forward.

**Security & privacy**
- Authorization only via `internal/authz` (deny by default; role + relationship facts + `device_scope`), tested against PROFILES §3.
- **Health tier** (health profiles, support plans, medication, incident details): `AES-256-GCM`, `AAD = student_id ":" field_name`, `key_version`. Every access goes through `audit.append(...)` into the separately owned `audit` schema.
- Never log tokens, bodies, names or reasons. Never put health or absence details in email, push, iCal, kitchen or bus payloads.
- Staff MFA is mandatory (paired devices excepted for their scope). Sensitive actions require step-up (second factor ≤ 10 min old).

**Swiss specifics**
- QR-bill IG v2.4: CHF = QR-IBAN + QRR; EUR = IBAN + SCOR or no reference. Type S addresses: `postal_code`/`town`/`country_code` required, `street`/`building_number` nullable. SIX character set enforced. Helvetica + `/Differences`.
- camt `.001.08` / pain.001 `.001.09` only. Deduplicate on `UNIQUE (bank_account_id, acct_svcr_ref)`. Vouchers are immutable for 10 years; corrections only via *Gutschrift*/*Storno*.
- Locales `de-CH` (always `ss`, never the sharp s), `fr-CH`, `it-CH`, `en`, all four complete in v1. `320 px` first, `44 px` targets, `16 px` inputs, `data-e2e` selectors, WCAG 2.2 AA. Printouts are server PDFs, A4 portrait.
- The partner school is a private school in canton Fribourg with its own rules. Leave is decided individually by the school (no quota, no auto-approval). Pupil lists are exported on request, with no due dates. Calendar and holidays are `school_settings`, never hard-coded cantonal law (ADR-22).
- M365 only for `school_level >= 'OS'` with consent, off by default, never waiting on OneNote.

## 6. Testing

1. **No mocks or bypasses:** `testdb` clones, `clock.Clock`, Mailpit, local `httptest` OAuth/Graph/Bexio servers, real browsers. Forbidden: SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, test-mode flags, `time.Sleep` for timing.
2. **Coverage:** `go test -cover` ≥ 90 % on `core/*`, `domain/*`, `auth`, `authz`, `outbox`, `qrbill`, `iso20022`, `finance`. Vitest for stores and services.
3. **Journey tests:** one Playwright test per `UJ-xx.Sy/Ez`, tagged `@UJ-xx.Sy`. Live updates are asserted "within 2 s, no reload".
4. **Offline:** `context.setOffline()` + server restarts. Concurrency timing: `testing/synctest`.
5. **Feature-alone runs:** CI runs each feature's journey tests with only core + that feature enabled, plus once with everything enabled.
6. **After each test:** 0 connections, streams and subscribers; goroutines back to baseline.
7. **Authorization matrix test:** every RPC × persona. A new RPC without a row fails CI.

## 7. Pragmatism Rules

**Against over-engineering**
1. **Journey first.** Build what the step asserts. Want more? Add a step and justify it.
2. **The 50-student test** decides between `MUST` and `SHOULD`.
3. **Boring wins:** a table + `SKIP LOCKED` over a framework, CSV over an API, a CLI command over a subsystem, paper over offline mode.
4. **No new process or service** without a new ADR.
5. **Only measurable numbers.** No sub-second E2E timings.
6. **Override, don't block** (ADR-23): a new business rule is a warning with a staff override, not a new error path.
7. **No speculative abstraction:** no plugins, rule engines, tenant UIs or feature flags beyond the feature switches of ADR-24.

**Against over-correction**
8. **Keep the safety invariants:** outbox ordering, ticket auth, AAD binding, Type S rules, GeBüV immutability, `authz` deny-by-default.
9. **"Also valid" is not enough** to change an ADR. It must fix a real problem.
10. **Don't rename or renumber for aesthetics.** IDs are never reused.
11. **Don't duplicate:** one fact lives in one place (requirement, ADR or architecture doc) and the others link to it.

## 8. Changing the Docs

**In one commit:**
1. requirement row (next number; dropped rows are deleted and their numbers never reused);
2. journey step(s) with a happy path and a denial/edge case, plus the "Requirements" line of the journey;
3. matrix row;
4. PROFILES §3 if rights change;
5. counts in §1, `requirements/README.md` and the matrix header;
6. a fact-based ADR if a trade-off is involved.

**Checks** (Git Bash from the repo root; each must print nothing):
```bash
# matrix steps that do not exist in journeys
comm -23 <(grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u) \
         <(grep -ohE '^### `UJ-[0-9]{2}\.S[0-9]+|^\| `UJ-[0-9]{2}\.E[0-9]+' docs/user-journeys/UJ-*.md | grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' | sort -u)
# requirements missing from the matrix
comm -23 <(grep -ohE '^\| `REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/requirements/*/*.md | grep -oE 'REQ-[A-Z]+-[A-Z]+-[0-9]{3}' | sort -u) \
         <(grep -oE 'REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u)
# duplicate requirement IDs
grep -ohE '^\| `REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/requirements/*/*.md | grep -oE 'REQ-[A-Z0-9-]+' | sort | uniq -d
# German sharp s (U+00DF) in docs, except the rule mentions themselves
grep -rn --include=*.md $'\xc3\x9f' . | grep -vE $'never .\xc3\x9f|no .\xc3\x9f|zero .\xc3\x9f'
```

## 9. Conventions

- **Language:** English docs and code; Swiss terms in *italics* with the code name in backticks. UI German uses `ss`.
- **Style:** plain and factual; **bold** for emphasis, never capital letters.
- **Commits:** Conventional Commits (`docs:`, `feat:`, `fix:`, `test:`, `chore:`), one logical change each, with the agent co-author line. The owner works on `main` in the pre-code phase. Push only when asked.
- **Environment:** the developer machine is Windows 11 (PowerShell + Git Bash); CI and production are Linux, so write POSIX shell for anything that ships.
- `C:\workspace\lernja` is read-only.
