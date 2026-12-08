# AGENTS.md — Rules for Agents and Contributors

Single source of truth for every coding agent (Claude Code loads it via [`CLAUDE.md`](CLAUDE.md)). **Read §0–§2 every session**; the rest is reference.

## 0. TL;DR

1. **State:** see [PLAN.md → Status](docs/PLAN.md) (phase, next step, open owner questions). The first deliverable is the **`epochs` feature** on a minimal core. Don't skip phases.
2. **Who builds:** 100 % Claude Code. Users only review designs and test builds and send feedback; each item becomes a spec change, then code ([ADR-25](docs/DECISIONS.md)). Never add a step that needs a human, except users accepting a test build.
3. **Modular:** a small core plus features that each work alone, and adapters to existing systems ([ADR-24](docs/DECISIONS.md)). A feature never imports another feature.
4. **Trace:** every table, RPC, screen and test points to a `REQ-*` and a `UJ-xx.Sy/Ez` ([matrix](docs/user-journeys/00-TRACEABILITY-MATRIX.md)). No ID → extend the docs first or don't build it.
5. **Decisions are settled:** [DECISIONS.md](docs/DECISIONS.md) (`ADR-01`…`ADR-28`). Change one only with new facts, in place.
6. **Small and working:** one Go binary + PostgreSQL, one installation per school, a short dependency list, no mocks. Build the simplest thing that passes the journey step (§7).
7. **Port, don't reinvent:** auth, crypto, cookies, headers, `testdb` and `clock` come from `C:\workspace\lernja` (§3).
8. **Never commit real personal data,** school names, IBANs or credentials. Use *Spiel-Schule*, the personas, and `@example.ch` / `@demo.schulkern.test` (the public demo's fictional role addresses on its own domain are the one exception, `REQ-TECH-QA-012`).

## 1. Numbers (Keep Current)

226 requirements (190 MUST · 31 SHOULD · 5 COULD) · 15 personas · 19 journeys with 634 steps · 28 ADRs. MIT license; the repository is public since 2026-12-08 (the partner school approved open-sourcing).

## 2. What to Read

| Task | Read |
| :--- | :--- |
| Any | This file, [DECISIONS.md](docs/DECISIONS.md) |
| Implementing | [PLAN.md](docs/PLAN.md) phase → its journeys → referenced requirement rows → matching [architecture](docs/architecture/) doc; §6 (tests) and §10 (working mode) |
| Building UI | [design/README.md](design/README.md) (tokens, components, theme), [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) |
| Changing specs | [requirements/README.md](docs/requirements/README.md), the matrix rows involved, §8 |
| Feedback from test builds | [CLAUDE.md](CLAUDE.md) rule 8, then §8 |
| Domain terms | [GLOSSARY.md](docs/GLOSSARY.md) |

Architecture: [OVERVIEW](docs/architecture/OVERVIEW.md) · [REALTIME-AND-TRANSPORT](docs/architecture/REALTIME-AND-TRANSPORT.md) · [AUTH-AND-SECURITY](docs/architecture/AUTH-AND-SECURITY.md) · [DATA-MODEL](docs/architecture/DATA-MODEL.md) · [PROTO-CONTRACTS](docs/architecture/PROTO-CONTRACTS.md) · [FRONTEND-AND-UX](docs/architecture/FRONTEND-AND-UX.md) · [OPERATIONS-AND-DEPLOYMENT](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md). People: [PROFILES.md](docs/user-profiles/PROFILES.md) (§3 = authorization contract).

## 3. `lernja` Port Map (`C:\workspace\lernja`, Read-Only)

| Source | Target | Keep exactly · change |
| :--- | :--- | :--- |
| `lernja-proto\sdk\go\testing\testdb\testdb.go` | `internal/testfx` | PG18 template clones via `pgx.ConnectConfig`; fail closed unless `SCHULKERN_TEST_DB_UNAVAILABLE=1`. **Change:** `testfx` builds the template itself (migrations + seed, name keyed by their hash and the fixture instant `testfx.FixtureStart`, under an advisory lock, from a superuser DSN); `lernja` builds it in CI shell. **Port first.** |
| `lernja-proto\sdk\go\clock\clock.go` | `internal/clock` | Runtime time source, injected everywhere. **Change:** `SystemClock` returns `Europe/Zurich` wall-clock (`lernja`: UTC); the fake clock is mutex-guarded and settable (§6.8) and lives in `internal/clock/clocktest`, which the release binary must not link. **Port first.** |
| `lernja-proto\sdk\go\passwords\argon2id.go` | `internal/core/auth/passwords` | `m=19456 KiB, t=2, p=1`, `MigrateOnLogin`. **Never `m=64 MiB`** (OOM). **New:** process-wide semaphore `cap 4` (`lernja` has none). |
| `lernja-identity\internal\handlers\{magic_link,password,totp,recovery,oauth,passkey,guardian_invite,guardian_link_revoke,erasure,export_subject_data}.go`, `internal\store\{oauth_state,passkey_ceremony,teacher_invite}.go` | `internal/core/auth`, `internal/core/compliance` | Hashed single-use tokens, server-side PKCE, ceremonies in PG with `DELETE … RETURNING`, anti-enumeration. **Change:** every `time.Now()` and SQL `now()` becomes an instant from the injected clock; TOTP (`pquerna/otp` in `lernja`) and ID-token verification (`golang-jwt`) are rewritten on the stdlib. |
| `lernja-gateway\internal\{cookies,middleware\security_headers,restauth}`, `internal\ratelimit\ratelimit.go` (`FallbackLimiter` only) | `internal/httpapi` | `__Host-session` 15m + `__Host-refresh` 7d (`SameSite=Strict; HttpOnly; Secure`), `ReadSessionID` fallback, sharded refresh mutex, per-account rate limit (in-memory; the JetStream limiter is not ported), headers. **Change:** `style-src 'self'` without `'unsafe-inline'` (§5 Theme). |
| `lernja-proto\sdk\go\crypto\aesgcm.go` | `internal/crypto` | Add AAD + `key_version`. First user: the TOTP secret. |
| `lernja-proto\{buf.yaml,buf.gen.yaml}` | `proto/` | Pinned plugins, `ts-proto` with `outputServices=generic-definitions`, `buf lint`, `buf breaking` |
| `lernja-proto\sdk\go\cmd\skipguard`, `sdk\go\outbox\backoff_test.go` | `backend/tools/skipguard`, relay tests | CI fails on silent test skips; relay backoff while the database is down. **Change:** `skipguard` is rewritten on the stdlib as a line check (the original needs `yaml.v3`, which is not allowed) |
| `lernja-e2e\playwright.config.ts`, `lib\fixtures\{csp-watcher,eventually,totp-codes}.ts` | `e2e/` | Retries 0, traces on failure, CSP watcher on every page, TOTP codes computed from the test clock. **Not ported:** its shared stage, MailHog and TLS proxy (§6.8 instead). |
| `lernja-gateway\{Dockerfile,Makefile,.gitleaks.toml}` | `deploy/Dockerfile`, `ci/` | Digest-pinned stages, cache mounts, `-trimpath -ldflags="-s -w"`, the coverage gate, the secret scan |

Drop multi-tenant parts while porting (ADR-02); keep parameters and tests. Port each piece in the slice that first needs it ([PLAN.md](docs/PLAN.md)). **New code, not in `lernja`:** the PostgreSQL `TicketStore` for `wsgrpc/v2` (`lernja` runs `wsgrpc` v0 with its own terminator), the Argon2 semaphore, stdlib TOTP and ID-token verification. **Angular template:** `frontend/projects/demo-app` of the NgGoRPC repository (Angular 22, Vitest, TypeScript 6.0), not `lernja-web` (Angular 21, Jest).

## 4. Stack & Dependencies

- **Runtime:** Go ≥ 1.27, pinned by the `go` and `toolchain` lines in `go.mod` and by `ci/toolchain/Dockerfile` (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB`) + PostgreSQL 18 reachable only from the app (one image digest in compose, CI and manifests). Shipped as one container image: `FROM scratch`, the static binary with `time/tzdata` linked in, the CA bundle, a numeric non-root user, plain HTTP on one port; TLS terminates in front. Angular 22 (zoneless, Signal Forms, Vitest; Node pinned in `ci/toolchain/Dockerfile` and `engines`, `typescript@~6.0`), embedded via `embed.FS` (a committed placeholder directory keeps `go vet` and `go test` working without a frontend build). The server gzips text assets once at start, because the bundle budget is a transfer size.
- **Layout:** repository `proto/ backend/ frontend/ e2e/ deploy/ ci/ design/ docs/` (`deploy/compose.production.yaml`: a school's own server with Docker Compose; `deploy/k8s/`: kustomize manifests for the test and demo instance on the cluster, ADR-25; `ci/`: `gates.sh` (every gate, §10), `dev.sh` (one command in the toolchain container), `profile.sh`, `compose.sh` (the compose project of the working copy, sourced by the three), `clean.sh` (removes the working copy's compose project; `--stale` those that `compose.sh` recorded and whose working copy is provably gone), `selftest.sh` (planted violations that every gate must catch; `selftest-fixtures/` holds code that must pass), `install-hooks.sh` and `hooks/` (the pre-commit privacy check, §9), the single checks (`check-*`, `*-report.mjs`), `toolchain/Dockerfile`). In `backend/`: `cmd/schulkern` (release) and `cmd/schulkern-e2e` (test build, §6.1), `internal/core/<pkg>` (always on), `internal/domain/<feature>` (switchable), `internal/app` (wiring and config shared by both binaries), shared libraries `internal/{httpapi,clock,crypto,pdf,pdf417,qr,qrbill,iso20022,testfx,migrate}`, `tools/` (`skipguard`, `sqlprofile`, `dbsweep`, `releasecheck`, `importgraph`).
- **Allowed runtime dependencies (exhaustive).** The gate compares this list with the direct requires in `backend/go.mod` and the `dependencies` in `frontend/package.json`, and `go list -deps ./cmd/schulkern` must link no `quic-go` or `webtransport` package (they are in `wsgrpc`'s `go.mod` but compiled only with its `webtransport` package):
  - **Go:** `github.com/helios57/NgGoRPC/wsgrpc/v2`, `google.golang.org/grpc` and `google.golang.org/protobuf` (generated code, `wsgrpc`), `github.com/jackc/pgx/v5`, `golang.org/x/crypto`, `golang.org/x/oauth2`, `github.com/go-webauthn/webauthn` (pin the minor version).
  - **Web:** `@angular/{core,common,compiler,platform-browser,router,forms}`, `nggorpc` ≥ 2 (`/signals`, `/multi-tab`), `rxjs`, `tslib`, `@bufbuild/protobuf` (the runtime of `ts-proto` 2).
  - **Ported with attribution:** the QR encoder from `rsc.io/qr` (BSD-3) in `internal/qr` (first user: the TOTP set-up code, then the QR-bill); the PDF417 encoder from `boombuler/barcode/pdf417` (MIT) in `internal/pdf417` (the salary-certificate barcode, ADR-28).
  - **Tools called by the CLI:** `pg_dump`/`pg_restore` (the backup CronJob runs in the PostgreSQL image). Only on the optional own-VM path (built on request, ADR-20): `age`, `sftp`, Caddy, systemd.
  - Dev tools are free to use: Playwright, Vitest, `axe-core`, ESLint, Prettier, `@bufbuild/buf` with pinned plugins (no `protoc`; generated code is committed, CI fails on drift), `govulncheck`, gitleaks, Mailpit, `kind` (CI only). Go tools live in a separate `tools/go.mod`.
- **Stdlib instead of libraries:** `http.ServeMux`, `http.CrossOriginProtection`, `uuid`, `os.Root`, `crypto/ecdh` + `crypto/hkdf` (Web Push), `encoding/xml`, `testing/synctest`.
- **Own code instead of libraries:** i18n is a small signal-based service with lazy per-feature JSON dictionaries (Go catalogs for emails and PDFs, CI key-parity check); theming is CSS custom properties (§5).
- **Forbidden:** Redis, Kafka, NATS, RabbitMQ, MinIO, Envoy, any IdP (Keycloak, Authentik, ZITADEL), `coreos/go-oidc`, job-queue libraries, web frameworks (Chi/Gin/Echo), migration tools, `msgraph-sdk-go`, rule engines (`cel-go`, `expr-lang`), `go-ical`, headless Chrome / `wkhtmltopdf`, NgRx, Angular Material/PrimeNG, `@angular/localize`, captchas, analytics, WebTransport.

## 5. Invariants

**Transport**
- `wsgrpc/v2` on the shared mux with exact `AllowedOrigins`, `Subprotocols: ["nggorpc.v1"]`, `Authenticate: TicketAuthenticator(store, "nggorpc.ticket.")`, `MaxSendQueueBytes`/`MaxRecvQueueBytes 512 << 10`, `MaxPayloadSize 256 << 10`, `MaxConcurrentStreams 8` (the effective stream window is `MaxRecvQueueBytes / MaxConcurrentStreams`, which then equals `StreamWindowBytes 64 << 10`), `WriteTimeout 30s`, `SlowConsumerResetStream`, compression off. `wsgrpc` cancels a stream that is silent for `IdleTimeout` (default 5 min), so `EventService.Subscribe` sends an empty heartbeat batch every 60 s. Shutdown calls **both** `wsgrpcSrv.Shutdown` and `httpSrv.Shutdown`.
- Single-use 30 s WS tickets in PG (own `TicketStore{Issue, Redeem}`, `DELETE … RETURNING`). Logout or role change → delete tickets + `CloseConnectionsWhere(…, 1008, …)`. Fact change → `AuthzFactsChanged` (affected streams only). Time-limited facts (substitution, trip window) carry `valid_until`, checked at delivery.
- **Outbox:** never read `domain_events` by `IDENTITY`; a single-leader relay stamps `published_seq` in commit order (ordered subquery). Clients drop events older than the `row_version` they hold.
- **Events:** one envelope `{type, entity_id, row_version, bytes payload}`, decoded by the lazy feature store. A payload must be safe for all its scopes; health-tier events carry IDs only.

**Data**
- One database = one school: no `tenant_id`, no RLS, plain `pgx.Tx`.
- `btree_gist` + `citext`. `daterange` `WITHOUT OVERLAPS` keys; `PERIOD` FKs `NO ACTION DEFERRABLE INITIALLY DEFERRED` (referenced key not deferrable). Withdrawal: children first, then the enrollment, in one transaction.
- `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)`.
- Bookings: `EXCLUDE … WHERE (status = 'CONFIRMED')` per teacher slot; a guardian's overlapping bookings are a warning.
- Epochs ([ADR-27](docs/DECISIONS.md)): `time_windows` (weekday, position, start, end; kind `MODULE` or a labelled `FIXED` block) are a school setting, like `rooms` and `subjects` (name + three-letter prefix + colour); `modules` is the catalog, `module_offerings` the per-epoch offering (weekday + first/last window, or own start and end time, or no fixed time, kind, `workload_ws numeric(3,1)`, optional topic, pass mark and min/max). Kinds: `GUIDED`, `GUIDED_TASKS`, `TASKS`, `SELF`, `STUDY_TIME`.
- Authoring: teachers write their own modules (code generated from the subject prefix, never changed; required: title, subject, kind, weekly hours, description; optional completion criteria, at most 15 learning goals, additional information) and offerings, the school admin all. Offerings are `DRAFT → RELEASED → CANCELLED`; only `RELEASED` ones are visible to families and take enrolments. A released offering stays editable by its teachers, also with enrolments: a change of time, room or teachers notifies the enrolled students, guardians and coaches, and a clash it causes is only a `CLASH` warning. A personal offering (`personal_for_student_id`) exists only for its student's circle (`NOT_FOUND` for everyone else).
- Module rules (`module_rules`: `GRADE_RANGE`, `PREREQUISITE`, `AGREEMENT`) never block. An enrolment with a warning (`RULE_GRADE`, `RULE_PREREQUISITE`, `RULE_AGREEMENT`, `CLASH`, `WINDOW_CLOSED`, `TRIAL`) is saved as `PENDING`; the offering's teacher or the student's coach accepts it (comment optional) or rejects it (comment required). A trial enrolment (`enrolments.trial`, *Schnuppern*) is a flag, not a state: always `PENDING` first, no WS, no place, no draw, no completion. No `override_requests` row for enrolments. Prerequisite cycles are rejected.
- Epoch plan: one per student and epoch, `DRAFT → SUBMITTED → CONFIRMED` (by the coach), edited in the week planner or the search list. Enrolment states: `PENDING`, `REQUESTED`, `CONFIRMED`, `WAITLISTED`, `REJECTED`, `CANCELLED`. Without a warning (or once accepted) an enrolment is `CONFIRMED` at once without a maximum, else `REQUESTED` until the seeded draw, a job at window close with no manual run (`sha256(seed ‖ offering_id ‖ student_id)`; same input + seed = same result), then `CONFIRMED` or `WAITLISTED`. No ranked wishes, no automatic assignment. Removal inside the window is direct and undoable; only `cancel_reason = WITHDRAWN` is reported as withdrawn. A change by the student or guardian returns a submitted or confirmed plan to `DRAFT`. Completion per participant: `COMPLETED` / `NOT_COMPLETED` on a completion sheet (a second attempt and the per-goal ratings are facts on it, not states).
- People: `student_enrollments.grade` is 0 playgroup, 1–11 HarmoS, 12 voluntary 10th year (level derived); every student has a coach (`coach_user_id`); staff are `users` with roles; `guardians.household_id` is nullable.
- Protobuf `BYTEA` payloads (no untyped `JSONB`). Money is `BIGINT` Rappen; splits round to 5 Rappen with the remainder on share 0. `Europe/Zurich` wall-clock via `clock.Clock`: never `time.Now()` in domain code and never SQL `now()` for business time (the instant is a query parameter; CI greps migrations and queries). The one allowed database-clock use is `PRIMARY KEY DEFAULT uuidv7()`; the UI takes "today" from `WhoAmI`, and the browser clock is read only in `core/browser-clock.ts` (ESLint), never for business time.
- Time has three sources. Business time (a date, a deadline, "is it due") is `clock.Clock`. A time limit for I/O is a context (`context.WithTimeout`; a connection takes `SetDeadline` from that context's `Deadline()`). Real-time waiting (the poll interval of the job runner and the outbox relay, a backoff) is `clock.Wait(ctx, d)`, the one timer of the release binary. Anything else needs an entry with a reason in `ALLOWED` of `ci/check-now.mjs`.
- Guardian flags: `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only`. `households` ≠ `billing_accounts`.
- Migrations stay compatible with the previous binary and never change once rolled out (§10). Every personal-data table has a retention category.

**Features & adapters ([ADR-24](docs/DECISIONS.md))**
- A feature imports only core, and its tables reference only core tables. Disabled = `UNIMPLEMENTED`, no routes, jobs or handlers; data is kept.
- Synchronous needs: Go interfaces declared in core, implemented by the owning feature, with a default when it is off (`Presence`, `FeePreview`, `CalendarSource`, `Lifecycle`, `CompletionComments`).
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
- The school theme is five values served by `GET /theme.css`; the defaults in `tokens.css` sit in a cascade layer (`@layer sk-defaults`), so the unlayered `/theme.css` wins whatever the link order; personal appearance is `data-scheme`, `data-contrast` and `data-text` on the root element.
- **Strict CSP, `style-src 'self'` without `'unsafe-inline'`:** one global stylesheet ported from `sk.css`, no component `styles`, `inlineCritical: false`, no `style` attributes (dynamic values go through `[style.prop]`, which uses the CSSOM). The CSP watcher fixture fails any test whose page reports a violation.

**Security & privacy**
- Authorization only via `internal/core/authz` (deny by default; role + relationship facts + `device_scope`), tested against PROFILES §3.
- **Health tier** (health profiles, support plans, medication, incident details): `AES-256-GCM`, `AAD = student_id ":" field_name`, `key_version`; every access through `audit.append(...)` into the separately owned `audit` schema.
- Diet/allergen tags are a consent-gated projection in core, not health tier.
- **Payroll** ([ADR-28](docs/DECISIONS.md)): IBAN and AHV number sealed like the health tier with `AAD = user_id ":" field_name` (no `audit` schema; changes and downloads go to the admin audit trail); rates are yearly settings, never code; runs `DRAFT → APPROVED` (school admin, step-up), approved runs, payslips and files are immutable and fixed only by a correction run; a staff member sees only her own payslips; no amount in email, push or logs.
- Never log tokens, bodies, names or reasons. Never put health or absence details in email, push, iCal, kitchen or bus payloads. Push texts never name a child.
- Staff MFA is mandatory (paired devices excepted for their scope). Sensitive actions require step-up (second factor ≤ 10 min old).

**Swiss specifics**
- QR-bill IG v2.4: CHF = QR-IBAN + QRR; EUR = IBAN + SCOR or no reference. Type S addresses: `postal_code`/`town`/`country_code` required, `street`/`building_number` nullable. SIX character set enforced; Helvetica + `/Differences`.
- camt `.001.08` / pain.001 `.001.09` only; deduplicate on `UNIQUE (bank_account_id, acct_svcr_ref)`. Vouchers are immutable for 10 years; corrections only via *Gutschrift*/*Storno*.
- Locales `de-CH` (always `ss`, never the sharp s), `fr-CH`, `it-CH`, `en`, all complete in v1. `320 px` first, `44 px` targets, `16 px` inputs, `data-e2e` selectors, WCAG 2.2 AA. Official printouts are server PDFs, A4 portrait; every other screen prints through one print stylesheet (`REQ-TECH-RPC-013`).
- Canton Fribourg, school's own rules: no leave quota, pupil lists on request, calendar and holidays in `school_settings`, never hard-coded cantonal law ([ADR-22](docs/DECISIONS.md)).
- M365 only for `school_level >= 'OS'` with consent, off by default, never waiting on OneNote.

## 6. Testing

1. **No mocks or bypasses:** `testdb` clones, `clock.Clock`, Mailpit, local `httptest` servers for OAuth/Graph/adapters, real browsers. Forbidden: SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, any auth-bypassing flag or test switch in the release binary (the one exception is the demo mode of `REQ-TECH-QA-012`, refused in production), `time.Sleep` or fixed waits for timing. The one sanctioned test build is `backend/cmd/schulkern-e2e` ([ADR-11](docs/DECISIONS.md)): the release wiring plus a settable clock and a loopback control listener; it is never in the image (CI proves it). Testers on the test instance log in for real (`SCHULKERN_TESTERS`, ADR-25). A skipped, pending or `todo` test of any kind (Go, Vitest, Playwright) fails the gates; the one allowance is `//skipguard:allow no-database` in `internal/testfx`. The ban on fixed waits is enforced: no `time.Sleep` in Go (tests included, except in a test file that imports `testing/synctest`, where it moves the bubble's fake time, §6.5; a Go test polls only through `testfx.Eventually`, never `clock.Wait` or `runtime.Gosched()` itself), no `timeout` or `intervals` option in e2e (the one constant is `LIVE_MS` in `e2e/fixtures/live.ts`), no real timers in Vitest specs. No `TestMain`, and the build tag `e2e` only under `cmd/schulkern-e2e`.
2. **Coverage:** `go test -cover` ≥ 90 % on `internal/core/...`, `internal/domain/...`, `internal/qr`, `internal/qrbill` and `internal/iso20022`, generated code excluded. Vitest for stores and services.
3. **Journey tests:** exactly one tagged test per `UJ-xx.Sy/Ez` (`@UJ-xx.Sy`): Playwright when the step names a screen or needs an RPC client, otherwise a Go integration test on the real binary (forged headers, CLI, operations; all of UJ-12). "Live" means a second browser context shows the change within 2 s without reload.
   - **Gate per milestone:** `e2e/steps.tsv` lists every step with phase, milestone and kind (`playwright` | `go`); CI checks it against the journeys. The gate judges results, not source text: a finished step needs its one test `passed` in the Playwright report (project `core-only`) or in `go test -json`. Steps of finished milestones need that test; steps of the current milestone ([PLAN.md → Status](docs/PLAN.md)) may be `test.fixme` (only with a tagged title) and are listed in the CI output; a tag without a step fails. So `main` stays green while a milestone is being built.
   - **Screen coverage:** every user-visible action, state and warning on a design board is asserted by at least one journey step. A step names its boards as `(screens: …)`; [design/README §6](design/README.md) lists the steps per board (check in §8). A board change without a step change is incomplete.
   - **Phone:** the main path of every screen also runs at 390 px: the steps under *Phone* in each journey header run a second time in the phone project (390 × 844). The 320 px no-overflow check, `axe-core` and the CSP watcher run on every page of every test (one `shot(step, board)` helper, which also stores the gallery screenshot). The watcher sits on every browser context the fixtures hand out and also counts errors caught by Angular's global listener; a further page comes only from the fixtures `newPage()` (a second person, own context) or `newTab()` (the same person, same context; ESLint bans `newContext`/`newPage` in specs), checked with `shot(step, board, page)`.
4. **Feature-alone runs:** Playwright projects `core-only`, `alone-<feature>` and `all`; `all` is skipped while it equals `alone-epochs`.
5. **Offline & timing:** `context.setOffline()` + server restarts. `testing/synctest` only for in-memory parts (event hub, rate limiter, backoff, refresh mutex): it cannot see goroutines blocked on the network; a loop that waits with `clock.Wait` is unit-tested under it. Database timing uses the settable clock and `quiesce` (§6.8).
6. **After each test:** 0 connections, streams and subscribers; goroutines back to baseline (teardown asks the control listener, which leaves its own goroutines out of the count, keeps no connection open and shuts down gracefully, so `POST /shutdown` always gets its answer).
7. **Authorization matrix test:** every RPC × persona; a new RPC without a row fails CI. `authz` (deny by default) and this harness exist from the first RPC.
8. **Harness (one per test, no shared stage):**
   - **Database:** a clone of a fixture template built by `internal/testfx` (§3). Fixture data comes from one seed package written through the domain services; its constants are exported to `e2e/`, and tests never repeat literals. The one exception: a step may write a row straight into its clone for a state that no RPC can reach, when its text says so and why (`UJ-19.E25`: an address outside the demo domain, which a demo start would reset away).
   - **Server:** its own `schulkern-e2e` process on a free port, plain HTTP on `127.0.0.1` (`__Host-` cookies work there in Chromium; no TLS proxy), `SCHULKERN_ENV=development`. A server that exits during a test, or a panic or data race in its log, fails the test with the log attached. The real image is smoke-tested in the manifest rehearsal.
   - **Time:** the clock starts at the fixture instant, Monday 2027-01-11 08:00 `Europe/Zurich` (`testfx.FixtureStart`, in e2e `server.start`), never at the real time; the test sets or advances the clock through the control listener and then calls `quiesce` (due jobs run, outbox drained). TOTP codes are computed from that time.
   - **Mail:** one Mailpit per working copy, shared by the tests of a run, read through its API and never cleared. The test build's mail transport adds `+<database>` to every recipient, and `mail.to(seedAddress)` reads exactly that address (`mail.address(seedAddress)` returns it), so parallel tests cannot see each other's mail. "No email" is asserted after `quiesce`.
   - **Sessions:** a real UI login in a setup project is stored in the fixture template and as `storageState` and reused; only the auth journeys log in inside the test.
   - **Raw RPC** (denial steps): `new NgGoRpcClient(…)` from `nggorpc` with the generated clients, run in the Node test process with a ticket fetched through the context's cookies (its class has a plain constructor and needs only signals, `rxjs` and a global `WebSocket`). The first RPC slice proves this; only if it fails, a small Node client for the frame protocol is written.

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
- **Commits:** Conventional Commits (`docs:`, `feat:`, `fix:`, `test:`, `chore:`), one logical change each, with the agent co-author line. Work on `main`, before and after the first code; CI must stay green. Push `main` after green local gates: standing permission from the owner (2026-12-08, «Go, die demo ist erlaubt»), so CI builds the image and the demo instance follows `main`.
- **Environment:** the developer machine is Windows 11 (PowerShell + Git Bash); CI and production are Linux, so anything that ships is POSIX shell and `.gitattributes` sets `* text=auto eol=lf` (with a `.gitignore` for build output and local env files). Nothing but Docker is needed locally: task entry points are `ci/gates.sh`, `ci/dev.sh <command>` and `ci/profile.sh`; never the host's Go, Node or buf.
- `C:\workspace\lernja` is read-only.
- **Stay in the repository folder** (owner, 2026-12-08): agents create nothing outside `C:\workspace\Schulkern`, no sibling directories and no clones next to it. A git worktree for a parallel slice goes to `.worktrees/<name>` inside the repository (ignored by git and the image build); temporary files go to the session's scratchpad.
- **Toolchain in Docker** (owner, 2026-12-07): nothing is installed on a developer machine or CI runner besides Docker and a POSIX shell. Go, Node, buf, Playwright, PostgreSQL and Mailpit run as pinned images through `ci/gates.sh` and `deploy/compose.yaml`. **Own services per working copy** (owner, 2026-12-08): `ci/compose.sh` gives every checkout and git worktree its own compose project (`schulkern-<checksum of its path>`; `COMPOSE_PROJECT_NAME` overrides) with its own PostgreSQL and Mailpit; only the Go module cache and the build cache are shared volumes. The services stop with the working copy's last run; a run is a `compose run` container or one recorded by `start_run`, never a plain `docker run` of the toolchain image, which `ci/clean.sh` also leaves alone.
- **The partner school's current system is inspiration for requirements, not a template** (owner, 2026-12-07): it is disliked and tedious to use. Take over what the school needs (data, rules, workflows), never its screens or interaction. No screenshots, texts, module lists or names from it in the repository; findings enter only as anonymised requirement changes.
- **Every function of the partner school's current system is `MUST` unless the owner drops it** (owner, 2026-12-08): a function found in its menus or field lists becomes a `MUST` requirement (anonymised, in our own design, never its screens or interaction), with journey steps and a place in PLAN; the first five were chore lists, school doctor and dentist checks, transport pass lists, serial letters and surveys (`REQ-CUST-OPS-019`, `-020`, `GOV-026`, `COMM-018`, `ACAD-032`, `-033`, `UJ-19`). A function the owner explicitly set to `SHOULD` stays `SHOULD` (e.g. *Taggeld mit Netto-Ausgleich*, staff meals).
- **Privacy gate** (owner, 2026-12-08: no confidential data in the repository): `ci/check-privacy.mjs` judges every tracked file, every commit message and the authors of unpushed commits against a denylist (the school's real name, people and places, its current software, internal hosts and paths) and flags real IBANs, AHV numbers and Swiss phone numbers (only published examples pass). The denylist lives outside the repository: locally in `~/.config/schulkern/making-of-denylist.txt`, in CI as the secret `SCHULKERN_PRIVACY_DENYLIST` (CI fails without it). Syntax in the checker's header (`allow:`, `allow-author:`, `transcript:` for shapes only `ci/making-of.mjs` uses). It never prints a match or a pattern, only file, line and the entry's number. It runs as the gate `privacy` and, after `sh ci/install-hooks.sh`, as the pre-commit hook on the staged diff and the commit-msg hook on the message.

## 10. Working Mode for Agents

- **Unit:** one slice = one to six journey steps of the current milestone ([PLAN.md](docs/PLAN.md)), built end to end (migration → Go → proto → Angular → tagged tests) in one commit that names the step IDs.
- **Ownership:** a subagent owns one proto package, one backend area, one frontend area and their tests (its own worktree when several run, which has its own services, §9). Only the orchestrator edits migration numbers, the seed index, the authz matrix index, `e2e/steps.tsv`, PLAN and the gate configuration (`ci/`, lint rules, thresholds, the CI workflow).
- **Migrations:** `NNNN_<area>_<name>.sql`, numbers reserved by the orchestrator. The runner stores checksums; CI fails when a migration present in the last rolled-out tag changes. A file may carry a "no transaction" marker (`CREATE INDEX CONCURRENTLY`); its statements must use `IF NOT EXISTS`, and after a crash the recovery is to drop the invalid index and restart.
- **Gates:** one `ci/gates.sh`, the same locally and in CI: a sweep of left-over test databases (only those without a session and older than 5 minutes, so a second run in the same working copy is safe), `selftest`, gofmt, `go vet`, ESLint, Prettier, Go tests with coverage, Vitest, the journey suite with the step gate (§6.3), the dependency gate (§4, including what the frontend bundle really holds and `go mod tidy -diff`), `buf lint` and `buf breaking` (against the last production tag), generated-code drift, the `migrations` check, a start of the release binary (`releasecheck`: ready, one listening socket, clean exit on `SIGTERM`), a check that each run left no database behind, the import-graph check (`tools/importgraph`: a feature imports only core and shared libraries, core never imports a feature), the no-`now()` grep (also `time.Sleep` and timers outside the clock), the colour-literal check, locale key parity with the hard-coded text check (templates and TypeScript), `skipguard`, the log scanner, gitleaks, the privacy gate (§9), `govulncheck`, `npm audit --omit=dev`, and proof that the image holds no `schulkern-e2e` (and no `pprof`). The step gate takes the finished slices from PLAN Status (*Milestone*, *Next slice*).
- **Done per slice:** Go tests on a clone, including the deny rows; the tagged test green on desktop (and phone if listed); all four locales; `ci/gates.sh` green; docs in lockstep (§8).
- **The orchestrator checks** before accepting a slice: reruns the gates on the merged tree; compares each assertion with the step's expected text; rejects skipped tests, waits, weakened thresholds, edited migrations and new dependencies; runs the new test five times; compares the screenshot with the design board.
- **Race detector always on** (owner, 2026-12-07): every Go test run in `ci/gates.sh` uses `-race` (toolchain image with `CGO_ENABLED=1`; the release build stays `CGO_ENABLED=0`), and the journey suite runs once per gate against a `schulkern-e2e` binary built with `-race`; a reported race fails the gate. Code touching shared state (event hub, relay, limiter, refresh mutex, job runner) gets a concurrent test that provokes the interleaving.
- **Profile every slice** (owner, 2026-12-07): `ci/profile.sh` runs the slice's journey tests against the e2e binary with profiling on and writes CPU, heap and allocation profiles (Go `pprof`), the slowest SQL statements with their plans, and for each new screen the transferred bundle size and a browser performance trace. The slice report states the top hot spots and what was fixed; a regression against the previous slice's numbers (kept in `ci/profile-baseline.tsv`) needs a fix or a stated reason. Profiling endpoints exist only in the e2e binary.
- **Review loop per slice** (owner, 2026-12-07): after each slice a fresh agent reviews the diff (correctness, security, tests that cannot fail, gates it can defeat with a planted violation, deviations from the specs); another agent fixes every finding and proves each fix; then a new fresh agent reviews again. Repeat until a review returns no findings. Only then is the slice accepted and the next one starts. Security review per milestone and the phase review as the last pass stay ([CLAUDE.md](CLAUDE.md) rule 12).
- **Regressions:** the full suite on every push with zero retries; nightly the other three locales, the feature-alone runs, the manifest rehearsal and a repeat run for flakiness. A red `main` stops new slices until it is green.
