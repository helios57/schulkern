# AGENTS.md — Rules for Agents and Contributors

Single source of truth for every coding agent (Claude Code loads it via [`CLAUDE.md`](CLAUDE.md)). **Read §0–§2 every session**; the rest is reference.

## 0. TL;DR

1. **State:** see [PLAN.md → Status](docs/PLAN.md) (phase, next step, open owner questions). The first deliverable is the **`epochs` feature** on a minimal core. Don't skip phases.
2. **Who builds:** 100 % Claude Code. Users only review designs and test builds and send feedback; each item becomes a spec change, then code ([ADR-25](docs/DECISIONS.md)). Never add a step that needs a human, except users accepting a test build.
3. **Modular:** a small core plus features that each work alone, and adapters to existing systems ([ADR-24](docs/DECISIONS.md)). A feature never imports another feature.
4. **Trace:** every table, RPC, screen and test points to a `REQ-*` and a `UJ-xx.Sy/Ez` ([matrix](docs/user-journeys/00-TRACEABILITY-MATRIX.md)). No ID → extend the docs first or don't build it.
5. **Decisions are settled:** [DECISIONS.md](docs/DECISIONS.md) (`ADR-01`…`ADR-27`). Change one only with new facts, in place.
6. **Small and working:** one Go binary + PostgreSQL, one installation per school, a short dependency list, no mocks. Build the simplest thing that passes the journey step (§7).
7. **Port, don't reinvent:** auth, crypto, cookies, headers, `testdb` and `clock` come from `C:\workspace\lernja` (§3).
8. **Never commit real personal data,** school names, IBANs or credentials. Use *Spiel-Schule*, the personas, and `@example.ch` / `@demo.schulkern.test`.

## 1. Numbers (Keep Current)

186 requirements (149 MUST · 31 SHOULD · 6 COULD) · 15 personas · 17 journeys with 428 steps · 27 ADRs. MIT license; the repository stays private until the partner school approves publication.

## 2. What to Read

| Task | Read |
| :--- | :--- |
| Any | This file, [DECISIONS.md](docs/DECISIONS.md) |
| Implementing | [PLAN.md](docs/PLAN.md) phase → its journeys → referenced requirement rows → matching [architecture](docs/architecture/) doc |
| Building UI | [design/README.md](design/README.md) (tokens, components, theme), [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) |
| Changing specs | [requirements/README.md](docs/requirements/README.md), the matrix rows involved, §8 |
| Feedback from test builds | [CLAUDE.md](CLAUDE.md) rule 8, then §8 |
| Domain terms | [GLOSSARY.md](docs/GLOSSARY.md) |

Architecture: [OVERVIEW](docs/architecture/OVERVIEW.md) · [REALTIME-AND-TRANSPORT](docs/architecture/REALTIME-AND-TRANSPORT.md) · [AUTH-AND-SECURITY](docs/architecture/AUTH-AND-SECURITY.md) · [DATA-MODEL](docs/architecture/DATA-MODEL.md) · [PROTO-CONTRACTS](docs/architecture/PROTO-CONTRACTS.md) · [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) · [OPERATIONS-AND-DEPLOYMENT](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md). People: [PROFILES.md](docs/user-profiles/PROFILES.md) (§3 = authorization contract).

## 3. `lernja` Port Map (`C:\workspace\lernja`, Read-Only)

| Source | Target | Keep exactly |
| :--- | :--- | :--- |
| `lernja-proto\sdk\go\testing\testdb\testdb.go` | `internal/testfx` | PG18 template clones via `pgx.ConnectConfig`; fail closed unless `SCHULKERN_TEST_DB_UNAVAILABLE=1`. **Port first.** |
| `lernja-proto\sdk\go\clock\clock.go` | `internal/clock` | Runtime time source, injected everywhere. **Port first.** |
| `lernja-proto\sdk\go\passwords\argon2id.go` | `internal/core/auth/passwords` | `m=19456 KiB, t=2, p=1`, `MigrateOnLogin`, semaphore `cap 4`. **Never `m=64 MiB`** (OOM). |
| `lernja-identity\internal\handlers\{magic_link,password,totp,recovery,oauth,passkey,guardian_invite,guardian_link_revoke,erasure,export_subject_data}.go`, `internal\store\{oauth_state,passkey_ceremony,teacher_invite}.go` | `internal/core/auth`, `internal/core/compliance` | Hashed single-use tokens, server-side PKCE, ceremonies in PG with `DELETE … RETURNING`, anti-enumeration |
| `lernja-gateway\internal\{cookies,middleware\security_headers,restauth}` | `internal/httpapi` | `__Host-session` 15m + `__Host-refresh` 7d (`SameSite=Strict; HttpOnly; Secure`), `ReadSessionID` fallback, sharded refresh mutex, per-account rate limit, headers |
| `lernja-proto\sdk\go\crypto\aesgcm.go` | `internal/crypto` | Add AAD + `key_version` |

Drop multi-tenant parts while porting (ADR-02); keep parameters and tests. Port each piece in the phase that first needs it ([PLAN.md](docs/PLAN.md)).

## 4. Stack & Dependencies

- **Runtime:** Go ≥ 1.27 (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB`) + PostgreSQL 18 reachable only from the app. Shipped as one container image (static binary, plain HTTP on one port; TLS terminates in front). Angular 22 (zoneless, Signal Forms, Vitest), embedded via `embed.FS`.
- **Layout:** repository `proto/ backend/ frontend/ e2e/ deploy/ design/ docs/` (`deploy/k8s/`: kustomize manifests for the cluster roll-out, ADR-25). In `backend/`: `internal/core/<pkg>` (always on), `internal/domain/<feature>` (switchable), shared libraries `internal/{httpapi,clock,crypto,pdf,qrbill,iso20022,testfx}`.
- **Allowed runtime dependencies (exhaustive):**
  - **Go:** `github.com/helios57/NgGoRPC/wsgrpc/v2`, `github.com/jackc/pgx/v5`, `golang.org/x/crypto`, `golang.org/x/oauth2`, `github.com/go-webauthn/webauthn` (pin the minor version).
  - **Web:** `@angular/{core,common,router,forms}`, `nggorpc` ≥ 2 (`/signals`, `/multi-tab`), `rxjs`, `ts-proto` runtime.
  - **Ported with attribution:** the QR encoder from `rsc.io/qr` (BSD-3) in `internal/qrbill/qr`.
  - **Tools called by the CLI:** `pg_dump`/`pg_restore` (the backup CronJob runs in the PostgreSQL image). Only on the optional own-VM path (built on request, ADR-20): `age`, `sftp`, Caddy, systemd.
  - Dev tools (Playwright, Vitest, `axe-core`, `protoc`, `buf`, Mailpit) are free to use.
- **Stdlib instead of libraries:** `http.ServeMux`, `http.CrossOriginProtection`, `uuid`, `os.Root`, `crypto/ecdh` + `crypto/hkdf` (Web Push), `encoding/xml`, `testing/synctest`.
- **Own code instead of libraries:** i18n is a small signal-based service with lazy per-feature JSON dictionaries (Go catalogs for emails and PDFs, CI key-parity check); theming is CSS custom properties (§5).
- **Forbidden:** Redis, Kafka, NATS, RabbitMQ, MinIO, Envoy, any IdP (Keycloak, Authentik, ZITADEL), `coreos/go-oidc`, job-queue libraries, web frameworks (Chi/Gin/Echo), migration tools, `msgraph-sdk-go`, rule engines (`cel-go`, `expr-lang`), `go-ical`, headless Chrome / `wkhtmltopdf`, NgRx, Angular Material/PrimeNG, `@angular/localize`, captchas, analytics, WebTransport.

## 5. Invariants

**Transport**
- `wsgrpc/v2` on the shared mux with exact `AllowedOrigins`, `MaxSendQueueBytes`/`MaxRecvQueueBytes 512 << 10`, `StreamWindowBytes 64 << 10`, `WriteTimeout 30s`, `SlowConsumerResetStream`, compression off. Shutdown calls **both** `wsgrpcSrv.Shutdown` and `httpSrv.Shutdown`.
- Single-use 30 s WS tickets in PG (`DELETE … RETURNING`). Logout or role change → delete tickets + `CloseConnectionsWhere(…, 1008, …)`. Fact change → `AuthzFactsChanged` (affected streams only). Time-limited facts (substitution, trip window) carry `valid_until`, checked at delivery.
- **Outbox:** never read `domain_events` by `IDENTITY`; a single-leader relay stamps `published_seq` in commit order (ordered subquery). Clients drop events older than the `row_version` they hold.
- **Events:** one envelope `{type, entity_id, row_version, bytes payload}`, decoded by the lazy feature store. A payload must be safe for all its scopes; health-tier events carry IDs only.

**Data**
- One database = one school: no `tenant_id`, no RLS, plain `pgx.Tx`.
- `btree_gist` + `citext`. `daterange` `WITHOUT OVERLAPS` keys; `PERIOD` FKs `NO ACTION DEFERRABLE INITIALLY DEFERRED` (referenced key not deferrable). Withdrawal: children first, then the enrollment, in one transaction.
- `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)`.
- Bookings: `EXCLUDE … WHERE (status = 'CONFIRMED')` per teacher slot; a guardian's overlapping bookings are a warning.
- Epochs ([ADR-27](docs/DECISIONS.md)): `time_windows` (weekday, position, start, end) are a school setting; `modules` is the catalog, `module_offerings` the per-epoch offering (weekday + first/last window or no fixed time, kind, `workload_ws numeric(3,1)`, optional topic, pass mark and min/max). Kinds: `GUIDED`, `GUIDED_TASKS`, `TASKS`, `SELF`, `STUDY_TIME`.
- Authoring: teachers write their own modules (generated code; required: title, subject, kind, weekly hours, description; optional completion criteria, at most 15 learning goals, additional information) and offerings, the school admin all. Offerings are `DRAFT → RELEASED → CANCELLED`; only `RELEASED` ones are visible to families and take enrolments. A released offering stays editable by its teachers, also with enrolments: a change of time, room or teachers notifies the enrolled students, guardians and coaches, and a clash it causes is only a `CLASH` warning. A personal offering (`personal_for_student_id`) exists only for its student's circle (`NOT_FOUND` for everyone else).
- Module rules (`module_rules`: `GRADE_RANGE`, `PREREQUISITE`, `AGREEMENT`) never block. An enrolment with a warning (`RULE_GRADE`, `RULE_PREREQUISITE`, `RULE_AGREEMENT`, `CLASH`, `WINDOW_CLOSED`, `TRIAL`) is saved as `PENDING`; the offering's teacher or the student's coach accepts it (comment optional) or rejects it (comment required). A trial enrolment (`enrolments.trial`, *Schnuppern*) is a flag, not a state: always `PENDING` first, no WS, no place, no draw, no completion. No `override_requests` row for enrolments. Prerequisite cycles are rejected.
- Epoch plan: one per student and epoch, `DRAFT → SUBMITTED → CONFIRMED` (by the coach), edited in the week planner or the search list. Enrolment states: `PENDING`, `REQUESTED`, `CONFIRMED`, `WAITLISTED`, `REJECTED`, `CANCELLED`. Without a warning (or once accepted) an enrolment is `CONFIRMED` at once without a maximum, else `REQUESTED` until the seeded draw at window close (`sha256(seed ‖ student_id)`; same input + seed = same result), then `CONFIRMED` or `WAITLISTED`. No ranked wishes, no automatic assignment. Removal inside the window is direct and undoable; an enrolment `CANCELLED` after the epoch started is reported as withdrawn. Completion per participant: `COMPLETED` / `NOT_COMPLETED` on a completion sheet (a second attempt and the per-goal ratings are facts on it, not states).
- People: `student_enrollments.grade` is HarmoS 1–11 (level derived); every student has a coach (`coach_user_id`); staff are `users` with roles; `guardians.household_id` is nullable.
- Protobuf `BYTEA` payloads (no untyped `JSONB`). Money is `BIGINT` Rappen; splits round to 5 Rappen with the remainder on share 0. `Europe/Zurich` wall-clock via `clock.Clock` (never `time.Now()` in domain code).
- Guardian flags: `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only`. `households` ≠ `billing_accounts`.
- Migrations stay compatible with the previous binary. Every personal-data table has a retention category.

**Features & adapters ([ADR-24](docs/DECISIONS.md))**
- A feature imports only core, and its tables reference only core tables. Disabled = `UNIMPLEMENTED`, no routes, jobs or handlers; data is kept.
- Synchronous needs: Go interfaces declared in core, implemented by the owning feature, with a default when it is off (`Presence`, `FeePreview`, `CalendarSource`, `Lifecycle`).
- Cross-feature effects: core declares the fact; enabled features register `func(ctx, tx, ev)` handlers that run in the source transaction. Slow external effects are `background_jobs` enqueued in that transaction. The relay only fans out to clients.
- Maintenance hooks (period truncation, retention, DSAR, key rotation) of every feature always run, even when it is disabled.
- Core owns notifications (the notification list, email, preferences, push subscriptions), iCal, `rooms`, `billable_lines`, `override_requests` and `field_overrides`.
- External data enters and leaves only through adapters (`RosterSource`, `ExportSink`, `BillingSink`), keeping `external_source`/`external_id`. Local edits to imported fields live in `field_overrides`.

**Overrides, never dead ends ([ADR-23](docs/DECISIONS.md))**
- Business rules warn; staff who own the rule (PROFILES §3, soft rule → owner role; e.g. the coach for the workload of a coachee's epoch plan) override with a reason (stored, audited, badged). Other users' commands are saved in `override_requests` and go to the owner instead of being refused.
- `processed_commands` is written only when a command commits, so an override or step-up retry with the same `idempotency_key` works.
- **Flexible, but always communicated:** a change or override that affects other people notifies everyone concerned in the same transaction (students, guardians, coaches, teachers involved: old → new, who, optional message). Who is told is the table *Changes and who is informed* in PROFILES §3 (a change without a row is a spec gap); a journey step asserts the notices; nobody is told about something they may not see.
- Hard stops only for access control and security, consent and court orders, data integrity and races, and output a bank or authority rejects; each shows the way forward.

**Theme ([ADR-26](docs/DECISIONS.md))**
- Components use only semantic tokens (`--sk-*`); no raw colour literals outside `tokens.css` (CI check). Source: `design/project/sk.css`.
- The school theme is five values served by `GET /theme.css`; personal appearance is `data-scheme`, `data-contrast` and `data-text` on the root element. No inline styles (strict CSP).

**Security & privacy**
- Authorization only via `internal/core/authz` (deny by default; role + relationship facts + `device_scope`), tested against PROFILES §3.
- **Health tier** (health profiles, support plans, medication, incident details): `AES-256-GCM`, `AAD = student_id ":" field_name`, `key_version`; every access through `audit.append(...)` into the separately owned `audit` schema.
- Diet/allergen tags are a consent-gated projection in core, not health tier.
- Never log tokens, bodies, names or reasons. Never put health or absence details in email, push, iCal, kitchen or bus payloads. Push texts never name a child.
- Staff MFA is mandatory (paired devices excepted for their scope). Sensitive actions require step-up (second factor ≤ 10 min old).

**Swiss specifics**
- QR-bill IG v2.4: CHF = QR-IBAN + QRR; EUR = IBAN + SCOR or no reference. Type S addresses: `postal_code`/`town`/`country_code` required, `street`/`building_number` nullable. SIX character set enforced; Helvetica + `/Differences`.
- camt `.001.08` / pain.001 `.001.09` only; deduplicate on `UNIQUE (bank_account_id, acct_svcr_ref)`. Vouchers are immutable for 10 years; corrections only via *Gutschrift*/*Storno*.
- Locales `de-CH` (always `ss`, never the sharp s), `fr-CH`, `it-CH`, `en`, all complete in v1. `320 px` first, `44 px` targets, `16 px` inputs, `data-e2e` selectors, WCAG 2.2 AA. Printouts are server PDFs, A4 portrait.
- Canton Fribourg, school's own rules: no leave quota, pupil lists on request, calendar and holidays in `school_settings`, never hard-coded cantonal law ([ADR-22](docs/DECISIONS.md)).
- M365 only for `school_level >= 'OS'` with consent, off by default, never waiting on OneNote.

## 6. Testing

1. **No mocks or bypasses:** `testdb` clones, `clock.Clock`, Mailpit, local `httptest` servers for OAuth/Graph/adapters, real browsers. Forbidden: SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, auth-bypassing test flags, `time.Sleep` for timing. Testers on the test instance log in for real (`SCHULKERN_TESTERS`, ADR-25).
2. **Coverage:** `go test -cover` ≥ 90 % on `internal/core/...`, `internal/domain/...`, `qrbill` and `iso20022`. Vitest for stores and services.
3. **Journey tests:** one Playwright test per `UJ-xx.Sy/Ez`, tagged `@UJ-xx.Sy` (UJ-12: Go integration tests); "live" means within 2 s without reload. The gate covers the steps of started phases ([PLAN.md](docs/PLAN.md)).
   - **Screen coverage:** every user-visible action, state and warning on a design board is asserted by at least one journey step. A step names its boards as `(screens: …)`; [design/README §6](design/README.md) lists the steps per board (check in §8). A board change without a step change is incomplete.
   - **Phone:** the main path of every screen also runs at 390 px: the steps under *Phone* in each journey header run a second time in the phone project (390 × 844). The 320 px no-overflow check and `axe-core` run on every page of every test.
4. **Feature-alone runs:** each feature's journey tests run with only core + that feature, and once with everything enabled.
5. **Offline & timing:** `context.setOffline()` + server restarts; concurrency timing via `testing/synctest`.
6. **After each test:** 0 connections, streams and subscribers; goroutines back to baseline.
7. **Authorization matrix test:** every RPC × persona; a new RPC without a row fails CI.

## 7. Pragmatism Rules

**Against over-engineering**
1. **Journey first.** Build what the step asserts. Want more? Add a step and justify it.
2. **The 50-student test** decides between `MUST` and `SHOULD`.
3. **Boring wins:** a table + `SKIP LOCKED` over a framework, CSV over an API, a CLI command over a subsystem, paper over offline mode.
4. **No new process or service** without a new ADR.
5. **Only measurable numbers.** No sub-second E2E timings; say "live" (§6.3).
6. **Override, don't block; always tell** (ADR-23): a new business rule is a warning with a staff override, not a new error path, and every change that affects others notifies them.
7. **No speculative abstraction:** no plugins, rule engines, tenant UIs or flags beyond the feature switches (ADR-24). Build a piece only in the phase that first needs it.

**Against over-correction**
8. **Keep the safety invariants:** outbox ordering, ticket auth, AAD binding, Type S rules, GeBüV immutability, `authz` deny-by-default.
9. **"Also valid" is not enough** to change an ADR; it must fix a real problem.
10. **Don't rename or renumber for aesthetics.** IDs are never reused.
11. **Don't duplicate:** one fact lives in one place (requirement, ADR or architecture doc); the others link to it.

## 8. Changing the Docs

**In one commit:**
1. requirement row (next number; dropped rows are deleted and their numbers never reused);
2. journey step(s) with a happy path and a denial/edge case, each one focused scenario with concrete data and its boards as `(screens: …)`, plus the journey's "Requirements", "Features" and "Phone" lines; a step that grows a second scenario is split into a new ID;
3. matrix row, and for a screen the board row in [design/README §6](design/README.md);
4. PROFILES §3 if rights change or if the change affects other people (row in *Changes and who is informed*);
5. counts in §1, `README.md`, `requirements/README.md` and the matrix header;
6. a fact-based ADR if a trade-off is involved.

**Checks** (Git Bash from the repo root; each must print nothing):
```bash
# matrix steps that do not exist in journeys
comm -23 <(grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u) \
         <(grep -ohE '^### `UJ-[0-9]{2}\.S[0-9]+|^\| `UJ-[0-9]{2}\.E[0-9]+' docs/user-journeys/UJ-*.md | grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' | sort -u)
# journey steps missing from the matrix
comm -13 <(grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u) \
         <(grep -ohE '^### `UJ-[0-9]{2}\.S[0-9]+|^\| `UJ-[0-9]{2}\.E[0-9]+' docs/user-journeys/UJ-*.md | grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' | sort -u)
# requirements missing from the matrix
comm -23 <(grep -ohE '^\| `REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/requirements/*/*.md | grep -oE 'REQ-[A-Z]+-[A-Z]+-[0-9]{3}' | sort -u) \
         <(grep -oE 'REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/user-journeys/00-TRACEABILITY-MATRIX.md | sort -u)
# duplicate requirement IDs
grep -ohE '^\| `REQ-[A-Z]+-[A-Z]+-[0-9]{3}' docs/requirements/*/*.md | grep -oE 'REQ-[A-Z0-9-]+' | sort | uniq -d
# German sharp s (U+00DF) in docs, except the rule mentions themselves
grep -rn --include=*.md $'\xc3\x9f' . | grep -vE $'never .\xc3\x9f|no .\xc3\x9f|zero .\xc3\x9f'
# screen coverage (design/README §6): steps in the board table that do not exist
comm -23 <(grep -E '^\| `[A-Z][A-Za-z]+` \|' design/README.md | grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' | sort -u) \
         <(grep -ohE '^### `UJ-[0-9]{2}\.S[0-9]+|^\| `UJ-[0-9]{2}\.E[0-9]+' docs/user-journeys/UJ-*.md | grep -oE 'UJ-[0-9]{2}\.[SE][0-9]+' | sort -u)
# boards in the table without any step (Main is the token board)
grep -E '^\| `[A-Z][A-Za-z]+` \|' design/README.md | grep -vE 'UJ-[0-9]{2}\.[SE][0-9]+|^\| `Main` '
# (screens: …) references to boards that do not exist in design/project
comm -23 <(grep -ohE '\(screens: [^)]*\)' docs/user-journeys/UJ-*.md | grep -oE '`[A-Za-z]+`' | tr -d '`' | sort -u) \
         <(ls design/project | sed -n 's/\.dc\.html$//p' | sort -u)
# boards in design/project without a row in the table
comm -13 <(grep -oE '^\| `[A-Z][A-Za-z]+` \|' design/README.md | tr -d '|` ' | sort -u) \
         <(ls design/project | sed -n 's/\.dc\.html$//p' | grep -v 'Phone$' | sort -u)
# boards a step names that are missing from that board's row in the table
for f in docs/user-journeys/UJ-*.md; do
  awk 'match($0, /UJ-[0-9][0-9]\.[SE][0-9]+/) && ($0 ~ /^### `UJ/ || $0 ~ /^\| `UJ/) { id = substr($0, RSTART, RLENGTH) }
       { s = $0; while (match(s, /\(screens: [^)]*\)/)) { t = substr(s, RSTART, RLENGTH); s = substr(s, RSTART + RLENGTH)
           while (match(t, /`[A-Za-z]+`/)) { print substr(t, RSTART + 1, RLENGTH - 2), id; t = substr(t, RSTART + RLENGTH) } } }' "$f"
done | while read -r board id; do grep -E "^\| \`$board\` \|" design/README.md | grep -q "\`$id\`" || echo "$board $id"; done
```

## 9. Conventions

- **Language:** English docs and code; Swiss terms in *italics* with the code name in backticks. UI German uses `ss`.
- **Style:** plain and factual; **bold** for emphasis, never capital letters.
- **Commits:** Conventional Commits (`docs:`, `feat:`, `fix:`, `test:`, `chore:`), one logical change each, with the agent co-author line. Work on `main`, before and after the first code; CI must stay green. Push only when asked.
- **Environment:** the developer machine is Windows 11 (PowerShell + Git Bash); CI and production are Linux, so anything that ships is POSIX shell.
- `C:\workspace\lernja` is read-only.
- **The partner school's current system is inspiration for requirements, not a template** (owner, 2026-12-07): it is disliked and tedious to use. Take over what the school needs (data, rules, workflows), never its screens or interaction. No screenshots, texts, module lists or names from it in the repository; findings enter only as anonymised requirement changes.
