# Architecture Decision Records

Binding decisions with the facts they rest on (verified December 2026). **Read before proposing changes.** To change a decision, edit its ADR in place with the new facts and the date. Do not keep a superseded version.

Format: **Facts** (with sources) → **Decision** → **Consequences**.

| ADR | Decision |
| :--- | :--- |
| [ADR-01](#adr-01--one-go-binary--postgresql-nothing-else) | One Go binary + PostgreSQL, nothing else |
| [ADR-02](#adr-02--one-installation-per-school) | One installation per school |
| [ADR-03](#adr-03--go--127-and-its-standard-library) | Go ≥ 1.27 and its standard library |
| [ADR-04](#adr-04--angular-22-zoneless-signal-forms-vitest) | Angular 22, zoneless, Signal Forms, Vitest |
| [ADR-05](#adr-05--nggorpc-v2-over-websocket-with-a-commit-ordered-outbox) | NgGoRPC v2 over WebSocket with a commit-ordered outbox |
| [ADR-06](#adr-06--postgresql-18-enforces-temporal-invariants) | PostgreSQL 18 enforces temporal invariants |
| [ADR-07](#adr-07--field-encryption-only-for-the-health-tier) | Field encryption only for the health tier |
| [ADR-08](#adr-08--health-data-access-log-in-a-privilege-separated-audit-schema) | Health-data access log in a privilege-separated `audit` schema |
| [ADR-09](#adr-09--protobuf-payloads-integer-rappen-civil-dates) | Protobuf payloads, integer Rappen, civil dates |
| [ADR-10](#adr-10--in-house-auth-ported-from-lernja-invitation-only) | In-house auth ported from `lernja`, invitation only |
| [ADR-11](#adr-11--testing-real-dependencies-pragmatic-coverage) | Testing: real dependencies, pragmatic coverage |
| [ADR-12](#adr-12--email-is-guaranteed-web-push-is-a-bonus) | Email is guaranteed, Web Push is a bonus |
| [ADR-13](#adr-13--offline-only-for-trips-paper-for-everything-else) | Offline only for trips; paper for everything else |
| [ADR-14](#adr-14--payments-qr-bill-v24-sps-2025-messages-in-house-pdf-and-qr-code) | Payments: QR-bill v2.4, SPS 2025 messages, in-house PDF and QR code |
| [ADR-15](#adr-15--languages-de-ch-fr-ch-it-ch-en) | Languages: de-CH, fr-CH, it-CH, en |
| [ADR-16](#adr-16--accounting-csv-first) | Accounting: CSV first |
| [ADR-17](#adr-17--microsoft-365-via-direct-graph-calls-os-only-off-by-default) | Microsoft 365 via direct Graph calls, OS only, off by default |
| [ADR-18](#adr-18--paired-shared-devices) | Paired shared devices |
| [ADR-19](#adr-19--public-endpoints-honeypot-and-rate-limits) | Public endpoints: honeypot and rate limits |
| [ADR-20](#adr-20--boring-operations) | Boring operations |
| [ADR-21](#adr-21--hosting-in-switzerland-or-the-eu) | Hosting in Switzerland or the EU |
| [ADR-22](#adr-22--school-rules-are-settings-leave-is-decided-individually) | School rules are settings; leave is decided individually |
| [ADR-23](#adr-23--rules-warn-staff-can-always-override) | Rules warn; staff can always override |
| [ADR-24](#adr-24--a-small-core-plus-independent-features-with-adapters) | A small core plus independent features, with adapters |
| [ADR-25](#adr-25--100--claude-code-development-users-review-designs-and-test-builds) | 100 % Claude Code development; users review designs and test builds |

---

## Platform

### ADR-01 · One Go binary + PostgreSQL, nothing else
- **Facts:** the target is a school with 50–500 students on a 1–2 GB VPS. Every extra daemon (broker, IdP, cache, audit service) adds RAM, upgrades and failure modes that a school cannot operate.
- **Decision:** one static Go binary (SPA embedded, RPC, HTTP, jobs, PDFs) + PostgreSQL 18 on a Unix socket. Queues, events, sessions, tickets and audit logs live in PostgreSQL.
- **Consequences:** no Redis/Kafka/NATS/MinIO/Keycloak. Background work runs in-process. Capacity is bounded by one database, which is ample at this scale.

### ADR-02 · One installation per school
- **Facts:** the first schools each get their own installation (owner decision, 2026-12-07). Separate databases give physical isolation, with no cross-school leak possible by construction.
- **Decision:** no multi-tenancy. No `tenant_id`, no row-level security, no tenant CLI. `schulkern init` creates the single `school_settings` row. Several schools on one host = several installations (own DB, blob directory, env file, `schulkern@<school>` unit, ~40 MB each).
- **Consequences:** plain `pgx.Tx` everywhere and simpler keys. Revisit only if a hoster must run dozens of schools.

### ADR-24 · A small core plus independent features, with adapters
- **Facts:** the owner's requirements (2026-12-07): the epoch-module part is what matters now; every other part is optional, must be usable on its own, and must integrate with systems the school already runs (administration software, Microsoft 365, accounting, spreadsheets) through adapters.
- **Decision:** still one binary and one database (ADR-01), split into a **core** and **features**.
  - **Core** (always on): identity and auth, `authz`, people (students, guardians, households, staff, classes, enrollments, non-medical diet/allergen tags), school settings and calendar, admin audit trail, consents, documents, retention and DSAR, outbox, jobs, email, PDF, i18n, adapters, rollover.
  - **Features** (each switchable): `epochs` (epochs, course modules, wishes, allocation, *Eigenmodule*; **built first**), `schedules` (half-days and change requests), `learning` (reports, support plans), `health`, `absences`, `meals`, `bus`, `care`, `safety`, `comm`, `finance`, `admissions`, `m365`.
  - `SCHULKERN_FEATURES` (env) lists the enabled features. A disabled feature registers no RPC service (`UNIMPLEMENTED`), no routes, menu entries, jobs or event consumers. All migrations still run, so enabling a feature later needs no data step, and disabling never deletes data.
  - A feature imports only `internal/core/...` and shared libraries, never another feature (CI import-graph check). Cross-feature effects go through domain events that run only when the receiving feature is enabled (e.g. an absence updates meals only if `meals` is on). Without `schedules`, other features treat every half-day as attended and check only their own slots.
  - **Adapters** are small Go interfaces in core with one package per external system: `RosterSource` (people, classes and enrollments in), `ExportSink` (allocations, schedules, absences, attendance out), `BillingSink` (billable lines out when `finance` is off) and the existing OIDC logins. v1 ships CSV (upload or a scheduled HTTPS fetch) and iCal. An adapter for a named system is one package plus a local `httptest` fake, added when a school needs it.
  - Imported records carry `external_source` + `external_id`. The source owns its fields; local edits are overrides (ADR-23) that survive syncs and are listed in the sync report. Records missing from the source are flagged for review, never deleted.
- **Consequences:** each feature's journey tests also run with only core + that feature enabled. The epoch-module feature can go to the partner school before anything else exists.

### ADR-03 · Go ≥ 1.27 and its standard library
- **Facts:** Go 1.27 was released 2026-08-19, with a stdlib `uuid` package and `encoding/json/v2` GA. Go 1.25 made `testing/synctest` GA, made GOMAXPROCS respect cgroup CPU limits, and added `net/http.CrossOriginProtection` (CSRF defence via Fetch metadata, no tokens). Go 1.26 made the Green Tea GC the default. Go 1.24 added `os.Root`, `crypto/hkdf` and `crypto/pbkdf2`. The GC guide recommends `GOMEMLIMIT` with 5–10 % headroom for a fixed memory reservation. [go.dev/doc/go1.27](https://go.dev/doc/go1.27) · [go1.25](https://go.dev/doc/go1.25) · [gc-guide](https://go.dev/doc/gc-guide)
- **Decision:** baseline Go 1.27. Use `CrossOriginProtection` instead of hand-written Origin checks, stdlib `uuid` (v7) for client-visible IDs, `os.Root` for the blob store, `synctest` for concurrency timing tests, and `GOMEMLIMIT ≈ 225MiB` (90 % of the 250 MB budget; PostgreSQL shares the host).
- **Consequences:** fewer lines to port and fewer dependencies. The stdlib replaces small helpers we would otherwise write.

### ADR-04 · Angular 22, zoneless, Signal Forms, Vitest
- **Facts:** Angular 22 was released 2026-06-03 and v21 (2025-11-19) is in LTS. v21 made zoneless the default for new apps and Vitest the default test runner. v22 made Signal Forms stable. [angular.dev/reference/releases](https://angular.dev/reference/releases)
- **Decision:** Angular 22, standalone components, zoneless, Signal Forms, Vitest browser mode. No NgRx, Material or PrimeNG.
- **Consequences:** the bundle budget (`< 100 KB` gz) is *measured* in CI, not assumed. Upgrade to v23 after its LTS window opens (expected mid-2027).

### ADR-05 · NgGoRPC v2 over WebSocket with a commit-ordered outbox
- **Facts:** NgGoRPC v2 (first-party) provides multiplexed gRPC over one WebSocket, flow control, tickets, multi-tab sharing and `resilientStream` resume. Reading events by `IDENTITY` sequence loses events when transactions commit out of order.
- **Decision:** all interactive traffic goes over one WebSocket per browser. Every mutation writes `domain_events`, and a single-leader relay stamps `published_seq` in commit order. Clients resume from `lastSeenPubSeq`. No WebTransport/QUIC.
- **Consequences:** live updates without reload on every screen. A second listener, UDP and a separate test matrix are avoided.

### ADR-06 · PostgreSQL 18 enforces temporal invariants
- **Facts:** PG 18 (released 2025-09-25) supports `PRIMARY KEY/UNIQUE … WITHOUT OVERLAPS` (GiST-backed; scalar key parts need `btree_gist`) and `FOREIGN KEY … PERIOD`. Temporal FKs support only `NO ACTION`, can be `DEFERRABLE` (PG 18 regression tests), and the referenced key must not be deferrable. `uuidv7()` is built in. `VIRTUAL` is the default for generated columns. [PG 18 CREATE TABLE](https://www.postgresql.org/docs/18/sql-createtable.html) · [release notes](https://www.postgresql.org/docs/18/release-18.html)
- **Decision:** half-open `daterange` keys `WITHOUT OVERLAPS`, `PERIOD` FKs (`NO ACTION`, `DEFERRABLE INITIALLY DEFERRED`) to `student_enrollments`, `bit(10)` half-day masks with `CHECK (bit_count >= 5 OR override_reason IS NOT NULL)` ([ADR-23](#adr-23--rules-warn-staff-can-always-override)), `EXCLUDE … WHERE status = 'CONFIRMED'` per teacher slot, and `uuidv7()` keys. Write `STORED` explicitly for stored generated columns.
- **Consequences:** two families on one slot and overlapping periods are impossible even under races. A guardian's overlapping conferences are a warning, not a constraint. Withdrawal truncates children before the parent in one transaction.

### ADR-09 · Protobuf payloads, integer Rappen, civil dates
- **Facts:** untyped JSON blobs drift silently. Floating-point money produces rounding errors. Swiss cash rounding uses 5 Rappen.
- **Decision:** structured payloads are Protobuf `BYTEA`. Money is `int64` Rappen, and splits use 5-Rappen rounding with the remainder on share 0. Dates are `DATE`/`daterange`, wall-clock times are `Europe/Zurich`, and instants are `TIMESTAMPTZ`. JSON/XML/CSV only at external boundaries.
- **Consequences:** `buf breaking` in CI protects compatibility. Every external format has one isolated adapter.

## Security & Privacy

### ADR-10 · In-house auth ported from `lernja`, invitation only
- **Facts:** external IdPs (Keycloak etc.) need their own runtime and DB. The `lernja` code is proven: Argon2id `m=19 MiB, t=2, p=1` (OWASP; `64 MiB` caused OOM under login bursts), PKCE, ceremonies in PG. Passkey conditional UI is widely available (Chrome/Edge 108, Firefox 119, Safari 16), and `getClientCapabilities` is Baseline 2025. `go-webauthn/webauthn` is maintained but pre-1.0 (v0.18.x). [MDN BCD](https://github.com/mdn/browser-compat-data)
- **Decision:** port `lernja` auth: magic link, password, TOTP, passkeys (conditional UI, feature-detect capabilities), Google/Microsoft OAuth with server-side PKCE, `__Host-` cookies, WS tickets. No public sign-up. Staff MFA is mandatory.
- **Consequences:** pin the `go-webauthn` minor version and test upgrades explicitly.

### ADR-07 · Field encryption only for the health tier
- **Facts:** health data is sensitive personal data (Art. 5 lit. c nDSG). Field encryption costs query capability and key management, so it pays off only where a leak hurts most.
- **Decision:** `AES-256-GCM` with `AAD = student_id:field_name` + `key_version` for health profiles, support plans, medication and incident details. Everything else is protected by `authz`, file permissions, disk/backup encryption and retention deletion.
- **Consequences:** one key set to rotate (`schulkern rotate-keys`). No per-document keys.

### ADR-08 · Health-data access log in a privilege-separated `audit` schema
- **Facts:** Art. 4 DSV (amended 1 Dec 2025) obliges private persons to log only when sensitive data is processed automatically *on a large scale* (or for high-risk profiling) and preventive measures are insufficient. A 100–300-pupil school is most likely below that threshold. If logging applies, it covers storing, changing, disclosing, deleting and **accessing**, with ≥ 1 year retention, stored *separately* from the processing system and readable only by data-protection/security staff (Abs. 5). [SR 235.11](https://www.fedlex.admin.ch/eli/cc/2022/568/de)
- **Decision:** log every access to health-tier data as **good practice**, aligned with Art. 4: `audit.append(...)` (`SECURITY DEFINER`) into a schema owned by a separate role, SHA-256 hash chain, no read/update/delete for the app role, daily off-host export, DPO-only viewer. No separate daemon.
- **Consequences:** the school's DPO confirms that this is adequate for its scale. If a school ever falls under the duty with stricter separation needs, the daily off-host export can become a near-real-time one.

### ADR-18 · Paired shared devices
- **Facts:** kitchen, care and bus tablets are shared and wall- or vehicle-mounted. Personal TOTP for whoever is on duty is impractical, and staff would share credentials instead, which is worse.
- **Decision:** an admin pairs a device once (code shown on the device + step-up). The device holds a long-lived, role-limited session (e.g. *kitchen view*), listed and revocable like any session. Personal actions beyond that view require a personal login.
- **Consequences:** a new relationship fact `device_scope` in `authz`. Pairings are logged in the admin audit trail.

### ADR-19 · Public endpoints: honeypot and rate limits
- **Facts:** the only anonymous data entry is the inquiry form. Third-party captchas leak visitor data to foreign services.
- **Decision:** honeypot field + per-IP/per-target rate limits + body size caps. No captcha, no proof-of-work, no analytics.
- **Consequences:** if spam ever gets through, add manual moderation in the admissions board before adding anything heavier.

### ADR-21 · Hosting in Switzerland or the EU
- **Facts:** nDSG allows disclosure to countries on the Federal Council's adequacy list (Annex 1 DSV), which generally includes EU/EEA states. US recipients are adequate only if certified under the Swiss-U.S. Data Privacy Framework (in force since 15 Sep 2024). Microsoft 365 Education data is stored in the EU/EFTA unless Swiss Advanced Data Residency (ADR) is bought. [FDPIC](https://www.edoeb.admin.ch/en/cross-border-transfer-of-personal-data) · [M365 data residency](https://learn.microsoft.com/en-us/microsoft-365/enterprise/advanced-data-residency)
- **Decision:** the Schulkern server and backups are hosted in Switzerland (preferred) or the EU. SMTP and backup providers are in CH/EU. The privacy notice names Microsoft 365 (EU/EFTA) as a processor for OS students only.
- **Consequences:** the processing-register template lists each processor and location.

## Swiss Domain

### ADR-14 · Payments: QR-bill v2.4, SPS 2025 messages, in-house PDF and QR code
- **Facts:**
  - **QR-bill:** SIX IG QR-bill v2.4 is valid from 14 Nov 2026, and v2.3 stays accepted until Nov 2027. Only structured (type S) addresses have been allowed since v2.3 (21 Nov 2025), with postal code, town and country mandatory and street and building number optional. QR-IBAN + QRR is CHF only. EUR uses IBAN + SCOR or no reference.
  - **Characters and fonts:** allowed characters are Basic Latin, Latin-1 Supplement, Latin Extended-A, Ș ș Ț ț and €. Allowed fonts are Arial, Frutiger, Helvetica and Liberation Sans. Value text is 8–10 pt; the recommended sizes are 8 pt headings and 10 pt values.
  - **Bank messages:** the Swiss Payment Standards use `pain.001.001.09` and `camt.05x.001.08`, and acceptance of the 2009 versions ended in November 2026.
  - **PDF font:** the standard Helvetica (315 glyphs) covers Latin Extended-A when the PDF uses a `/Differences` encoding.
  - **QR encoder:** a minimal QR encoder is about 1k lines (`rsc.io/qr`, BSD-3, frozen).
  - Sources: [IG v2.4](https://www.six-group.com/dam/download/banking-services/standardization/qr-bill/ig-qr-bill-v2.4-en.pdf) · [SIX Swiss Payments](https://www.six-group.com/en/products-services/banking-services/payment-standardization/swiss-payments.html)
- **Decision:**
  - **PDF writer:** an in-house PDF 1.4 writer with built-in Helvetica (allowed font). WinAnsi plus a second `/Differences`-encoded font resource covers the SIX character set. Text outside it is rejected at input (addresses) or transliterated (free text).
  - **QR encoder:** ported from `rsc.io/qr` into `internal/qrbill/qr` with attribution (no module dependency).
  - **Bank files:** only `camt.05x.001.08` and `pain.001.001.09` are parsed and generated.
  - **Currency rule:** EUR with QR-IBAN is rejected.
- **Consequences:** no headless browser and no font embedding. The QR-bill output is validated against SIX samples and bank test platforms.

### ADR-16 · Accounting: CSV first
- **Facts:** schools use different accounting tools or a fiduciary, and Banana imports CSV booking files. Bexio and Abacus integrations need OAuth/partner set-up per school.
- **Decision:** a booking CSV (Banana-compatible) is the v1 interface. Bexio REST and Abacus AbaConnect adapters are built when a partner school uses them.
- **Consequences:** no third-party credentials stored in v1.

### ADR-17 · Microsoft 365 via direct Graph calls, OS only, off by default
- **Facts:**
  - **SDS:** School Data Sync (new SDS; Classic was switched off on 31 Dec 2024) syncs CSV/OneRoster about every 12 h. Automation needs a Windows gateway or a beta API, and end-of-term cleanup is manual and cannot remove students in bulk.
  - **Graph provisioning:** `POST /education/classes` works app-only (`EduRoster.ReadWrite.All`). `POST /teams` with the `educationClass` template is asynchronous (202 + poll), and a group younger than 15 min can return 404. `POST /teams/{id}/archive` works app-only, but cannot make the SharePoint site read-only.
  - **OneNote:** app-only access to the OneNote APIs ended 31 Mar 2025.
  - **Throttling:** member adds on a team are throttled to 4 requests per minute per team. Use group membership instead.
  - Sources: [SDS FAQ](https://learn.microsoft.com/en-us/schooldatasync/frequently-asked-questions) · [team-post](https://learn.microsoft.com/en-us/graph/api/team-post?view=graph-rest-1.0) · [throttling](https://learn.microsoft.com/en-us/graph/throttling-limits)
- **Decision:** a ~150-line `net/http` Graph client run as background jobs: create class → create team from template with teacher owner → poll → add members via `/groups/{id}/members` → archive at epoch end → remove on exit. `Retry-After` and backoff, never wait for OneNote. Only for `school_level >= 'OS'` with consent. Off unless `M365_*` is configured.
- **Consequences:** everything else works without M365. SDS is documented as a manual fallback.

### ADR-22 · School rules are settings; leave is decided individually
- **Facts:**
  - The partner school is a private school in canton Fribourg and sets its own rules (owner, 2026-12-07). Private schools need an authorization from the DFAC, renewed every 4 years (LS Art. 76–85, RLS Art. 139–143).
  - Fribourg public schools have granted 4 free half-days (*congés joker*) per school year since 2022/23: at least 1 week's notice, no carry-over, not at the August school start, on special days or during assessments; the school leadership may block further days. The partner school has no such quota: every leave request is decided individually (owner, 2026-12-07).
  - No source was found for a duty of Fribourg private schools to send pupil lists to municipalities (**unverified**). The school sends pupil lists when an authority asks, with no fixed deadline (owner, 2026-12-07). The Bern duty (VSV Art. 36) does not apply.
  - Sources: [private schools](https://www.fr.ch/formation-et-ecoles/scolarite-obligatoire/ouvrir-une-ecole-privee-dans-le-canton-de-fribourg) · [joker half-days](https://fr.ch/document/481371)
- **Decision:** no leave quota and no auto-approval. Every leave request goes to the school leadership, which sees the student's leave already approved this school year and decides. Pupil lists are exported on request only. Other rules that differ between schools (calendar, holidays) are settings in `school_settings`, never code. No per-canton rule packs.
- **Consequences:** no quota table or rule engine. A school that later wants Fribourg-style joker half-days adds a quota as a new requirement. The pupil-list export (`REQ-CUST-ADM-011`) is a `MUST`, run on request, with no due date or reminder.

### ADR-15 · Languages: de-CH, fr-CH, it-CH, en
- **Facts:** the partner school is in the bilingual canton of Fribourg (French and German), with expat families. The owner wants all four languages in v1 (2026-12-07). The QR-bill guidelines define the receipt and payment-part labels in German, French, Italian and English, so all four are covered. Translation upkeep scales with every string.
- **Decision:** v1 ships `de-CH` (always `ss`, never `ß`), `fr-CH`, `it-CH` and `en`, each complete for UI, emails, PDFs and QR-bill labels. Romansh (allowed for QR-bill labels since v2.4) is added only on request.
- **Consequences:** CI checks that every key exists in all four locales. Every new string needs four translations, written by Claude and checked by testers through the screenshot gallery and feedback (ADR-25).

## Product Behaviour

### ADR-23 · Rules warn; staff can always override
- **Facts:** the owner's rule (2026-12-07): for all things, always allow overrides, never block. At 50–300 pupils, staff know each case. A hard stop pushes them into paper or spreadsheets, and the data never reaches the system.
- **Decision:** business rules (minimum half-days, notice periods, wish windows, cutoffs, capacities, prerequisites, guardian schedule overlaps, missing data in exports, rollover checks, refunds above the balance, debtor acceptance) are **warnings**. Staff whose role owns the rule can confirm *override* with a reason; the override is stored on the record, written to the admin audit trail and shown as a badge. Users without that role never hit a dead end: their request goes to the responsible staff member with the warning attached.
- **Not overridable**, because they protect people or the data itself; each one shows the way forward instead:
  - access control and security: `authz`, MFA/step-up, tickets, origins, upload malware checks, insecure boot config;
  - consent and court orders: photo consent (remove or blur), KESB pickup restrictions (the existing emergency authorization by `UP-09`);
  - data integrity and races: one family per slot or seat at a time, idempotency, one billing run per period, periods inside the enrollment (offer to extend it), no prerequisite cycles;
  - output a bank or authority rejects: QR-bill currency/IBAN/reference rules, the SIX character set (transliterate), Type S fields, GeBüV immutability (correct via credit note).
- **Consequences:** one `override_reason` column (plus actor and time) on records whose rules can be overridden. `FAILED_PRECONDITION` is used only for the hard cases above; soft rules return the warning and accept a retry with `override_reason`. Overrides are reviewable in the admin audit trail.

### ADR-12 · Email is guaranteed, Web Push is a bonus
- **Facts:** on iOS/iPadOS, Web Push works only for web apps added to the Home Screen (iOS 16.4+; Declarative Web Push since 18.4), and permission needs a user gesture. [WebKit](https://webkit.org/?p=13878)
- **Decision:** every notification goes to the portal + email (instant or digest). Web Push is opt-in per device, with neutral payloads. Onboarding explains "Add to Home Screen" on iOS.
- **Consequences:** critical alerts (missing child, emergency) never rely on push alone.

### ADR-13 · Offline only for trips; paper for everything else
- **Facts:** WebKit caps script-writable storage at 7 days of non-use in Safari tabs, but Home Screen web apps are exempt. Rural bus routes have dead zones. [WebKit storage policy](https://webkit.org/?p=10218)
- **Decision:** bus manifests (and the `SHOULD` evacuation/excursion lists) use an encrypted, rebuildable IndexedDB cache with a trip-scoped key. Bus tablets run as installed Home Screen apps. Everything else works online only, with printed A4 lists as the outage fallback.
- **Consequences:** one small `offline-vault` service, never the only copy of any data.

## Quality & Operations

### ADR-11 · Testing: real dependencies, pragmatic coverage
- **Facts:** mocks hide integration bugs (SQL, transactions, constraints). Merged unit and E2E coverage tooling is heavy. Go 1.25+ `synctest` makes concurrency timing deterministic.
- **Decision:** no mocks (testdb PG clones, Mailpit, local `httptest` servers for OAuth/Graph/Bexio, real browsers). `go test -cover` ≥ 90 % on core packages, and one Playwright test per journey step. Offline via `context.setOffline()`. Live updates are asserted within 2 s, and performance is measured by a per-release benchmark (p95 `< 100 ms`).
- **Consequences:** CI needs PostgreSQL 18 and Chromium. No flaky millisecond assertions.

### ADR-25 · 100 % Claude Code development; users review designs and test builds
- **Facts:** the owner (2026-12-07): there is no manual work. Claude Code writes all code, tests, docs and translations. Users only check designs, test the test versions and give feedback, which is then integrated.
- **Decision:**
  - **Every check is automated:** the CI gates (§6 of AGENTS.md), the install-and-restore rehearsal on a fresh container, and an automated code and security review pass before each test build is announced. No step waits for a human except the users' acceptance of a test build before it goes to production.
  - **Test instance:** every green `main` build deploys automatically to a test installation seeded with the synthetic demo school (`schulkern demo-seed`, the personas, *Freie Schule Aare*), reset nightly. Never real data.
  - **Design review:** each build publishes screenshots of every journey step at 320 px and 1280 px in all four locales, so users review designs and translations without a developer.
  - **Feedback:** test builds show a *Feedback* button that stores the note with route, build ID, locale, viewport and an optional screenshot. `schulkern feedback export` turns open items into Markdown. A Claude Code session turns each item into a requirement/journey change (AGENTS.md §8), then code, and marks it done. Production builds have no button.
- **Consequences:** the specs and AGENTS.md are the only memory between sessions and must stay current. Translations come from Claude and are corrected through feedback. An external penetration test stays optional, at the school's choice.

### ADR-20 · Boring operations
- **Facts:** a school has no on-call team. Let's Encrypt moves to 64-day (Feb 2027) and 45-day (Feb 2028) certificates, and Caddy renews by lifetime ratio and ARI automatically. A 300-student database is < 1 GB, so `pg_dump` takes seconds. [Let's Encrypt](https://letsencrypt.org/2025/12/02/from-90-to-45.html)
- **Decision:**
  - **TLS:** Caddy in front, with no hard-coded renewal intervals.
  - **Upgrades:** backup → swap the binary → restart (migrations stay compatible with the previous binary, so rollback = previous binary).
  - **Backups:** hourly `pg_dump` during school days (RPO ≤ 1 h), encrypted with the `age` CLI, plus a weekly restore test.
  - **Alerts:** a built-in watchdog sends email.
  - **Releases:** checksums + `govulncheck`.
  - **Incidents:** breach handling is a runbook. Incident records are kept ≥ 2 years (Art. 15 DSV).
- **Consequences:** no Prometheus/WAL-archiving/signing infrastructure is required (`/metrics` exists for those who want it).
