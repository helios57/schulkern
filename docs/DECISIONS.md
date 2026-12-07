# Architecture Decision Records

Binding decisions and the facts behind them (verified December 2026). To change one, edit it in place with the new facts and date; keep no superseded copy. Format: **Facts** (sources) → **Decision** → **Consequences**.

Sections: Platform (01–06, 09, 24) · Security & Privacy (07, 08, 10, 18, 19, 21) · Swiss Domain (14–17, 22) · Product Behaviour (12, 13, 23) · Quality & Operations (11, 20, 25).

---

## Platform

### ADR-01 · One Go binary + PostgreSQL, nothing else
- **Facts:** target is 50–500 students on a 1–2 GB VPS. Every extra daemon (broker, IdP, cache, audit service) adds RAM, upgrades and failure modes a school cannot operate.
- **Decision:** one static Go binary (embedded SPA, RPC, HTTP, jobs, PDFs) + PostgreSQL 18 on a Unix socket. Queues, events, sessions, tickets and audit logs live in PostgreSQL.
- **Consequences:** no Redis/Kafka/NATS/MinIO/Keycloak; background work runs in-process.

### ADR-02 · One installation per school
- **Facts:** each school gets its own installation (owner, 2026-12-07). Separate databases make cross-school leaks impossible by construction.
- **Decision:** no multi-tenancy: no `tenant_id`, RLS or tenant CLI. `schulkern init` creates the single `school_settings` row. Several schools on one host = several installations (own DB, blob directory, env file, `schulkern@<school>` unit, ~40 MB each).
- **Consequences:** plain `pgx.Tx` and simpler keys. Revisit only if a hoster must run dozens of schools.

### ADR-24 · A small core plus independent features, with adapters
- **Facts:** the owner (2026-12-07): the epoch modules matter now; every other part is optional, must work on its own, and must integrate with systems the school already runs (administration software, Microsoft 365, accounting, spreadsheets).
- **Decision:** still one binary and one database (ADR-01), split into core and features.
  - **Core** (always on): auth, `authz`, people (students, guardians, households, staff, classes, enrollments, non-medical diet/allergen tags), settings and calendar, admin audit trail, consents, documents, retention/DSAR, outbox, jobs, email, PDF, i18n, adapters, rollover.
  - **Features** (switchable): `epochs` (epochs, course modules, wishes, allocation, *Eigenmodule*; **built first**), `schedules`, `learning`, `health`, `absences`, `meals`, `bus`, `care`, `safety`, `comm`, `finance`, `admissions`, `m365`.
  - `SCHULKERN_FEATURES` lists the enabled features. A disabled feature registers no RPC service (`UNIMPLEMENTED`), route, menu entry, job or event consumer. All migrations always run, so enabling later needs no data step and disabling deletes nothing.
  - A feature imports only `internal/core/...` and shared libraries, never another feature (CI import-graph check). Cross-feature effects are domain events handled only if the receiver is enabled. Without `schedules`, every half-day counts as attended and features check only their own slots.
  - **Adapters:** Go interfaces in core, one package per external system: `RosterSource` (people, classes, enrollments in), `ExportSink` (allocations, schedules, absences, attendance out), `BillingSink` (billable lines out when `finance` is off), plus the OIDC logins. v1 ships CSV (upload or scheduled HTTPS fetch) and iCal. A named system's adapter is one package + a local `httptest` fake, built when needed.
  - Imported records keep `external_source` + `external_id`. The source owns its fields; local edits are overrides (ADR-23) that survive syncs and appear in the sync report. Records missing from the source are flagged, never deleted.
- **Consequences:** each feature's journey tests also run with only core + that feature. The `epochs` feature can ship before anything else.

### ADR-03 · Go ≥ 1.27 and its standard library
- **Facts:** Go 1.27 (2026-08-19) added stdlib `uuid` and GA `encoding/json/v2`. Go 1.25 made `testing/synctest` GA, made GOMAXPROCS cgroup-aware and added `net/http.CrossOriginProtection` (Fetch-metadata CSRF defence). Go 1.26 made Green Tea GC the default. Go 1.24 added `os.Root`, `crypto/hkdf`, `crypto/pbkdf2`. The GC guide recommends `GOMEMLIMIT` with 5–10 % headroom. [go1.27](https://go.dev/doc/go1.27) · [go1.25](https://go.dev/doc/go1.25) · [gc-guide](https://go.dev/doc/gc-guide)
- **Decision:** Go 1.27 baseline. `CrossOriginProtection` instead of hand-written Origin checks, stdlib `uuid` (v7), `os.Root` for blobs, `synctest` for timing tests, `GOMEMLIMIT ≈ 225MiB` (90 % of the 250 MB budget; PostgreSQL shares the host).
- **Consequences:** less code to port, fewer dependencies.

### ADR-04 · Angular 22, zoneless, Signal Forms, Vitest
- **Facts:** Angular 22 released 2026-06-03; v21 (2025-11-19) is LTS. v21 made zoneless and Vitest the defaults; v22 made Signal Forms stable. [releases](https://angular.dev/reference/releases)
- **Decision:** Angular 22, standalone components, zoneless, Signal Forms, Vitest browser mode. No NgRx, Material or PrimeNG.
- **Consequences:** the `< 100 KB` gz bundle budget is measured in CI. Move to v23 once its LTS starts (expected mid-2027).

### ADR-05 · NgGoRPC v2 over WebSocket with a commit-ordered outbox
- **Facts:** NgGoRPC v2 (first-party) multiplexes gRPC over one WebSocket with flow control, tickets, multi-tab sharing and `resilientStream` resume. Reading events by `IDENTITY` loses events when transactions commit out of order.
- **Decision:** all interactive traffic uses one WebSocket per browser. Every mutation writes `domain_events`; a single-leader relay stamps `published_seq` in commit order; clients resume from `lastSeenPubSeq`. No WebTransport/QUIC.
- **Consequences:** live updates on every screen without a second listener or UDP.

### ADR-06 · PostgreSQL 18 enforces temporal invariants
- **Facts:** PG 18 (2025-09-25) supports `PRIMARY KEY/UNIQUE … WITHOUT OVERLAPS` (GiST; scalar parts need `btree_gist`) and `FOREIGN KEY … PERIOD`. Temporal FKs allow only `NO ACTION`, may be `DEFERRABLE`, and the referenced key must not be deferrable. `uuidv7()` is built in; generated columns default to `VIRTUAL`. [CREATE TABLE](https://www.postgresql.org/docs/18/sql-createtable.html) · [release notes](https://www.postgresql.org/docs/18/release-18.html)
- **Decision:** half-open `daterange` keys `WITHOUT OVERLAPS`; `PERIOD` FKs (`NO ACTION DEFERRABLE INITIALLY DEFERRED`) to `student_enrollments`; `bit(10)` half-day masks with `CHECK (bit_count >= 5 OR override_reason IS NOT NULL)` ([ADR-23](#adr-23--rules-warn-staff-can-always-override)); `EXCLUDE … WHERE status = 'CONFIRMED'` per teacher slot; `uuidv7()` keys; `STORED` written explicitly.
- **Consequences:** two families on one slot and overlapping periods are impossible even under races. A guardian's overlapping conferences are only a warning. Withdrawal truncates children before the enrollment in one transaction.

### ADR-09 · Protobuf payloads, integer Rappen, civil dates
- **Facts:** untyped JSON drifts silently; floating-point money rounds wrongly; Swiss cash rounding uses 5 Rappen.
- **Decision:** structured payloads are Protobuf `BYTEA`. Money is `int64` Rappen; splits round to 5 Rappen with the remainder on share 0. Dates are `DATE`/`daterange`, wall-clock times `Europe/Zurich`, instants `TIMESTAMPTZ`. JSON/XML/CSV only at external boundaries.
- **Consequences:** `buf breaking` in CI; each external format lives in one adapter.

## Security & Privacy

### ADR-10 · In-house auth ported from `lernja`, invitation only
- **Facts:** external IdPs need their own runtime and DB. The `lernja` code is proven: Argon2id `m=19 MiB, t=2, p=1` (OWASP; `64 MiB` caused OOM under login bursts), PKCE, ceremonies in PG. Passkey conditional UI is widely available (Chrome/Edge 108, Firefox 119, Safari 16); `getClientCapabilities` is Baseline 2025. `go-webauthn/webauthn` is maintained but pre-1.0 (v0.18.x). [MDN BCD](https://github.com/mdn/browser-compat-data)
- **Decision:** port magic link, password, TOTP, passkeys (conditional UI, feature-detected), Google/Microsoft OAuth with server-side PKCE, `__Host-` cookies and WS tickets. No public sign-up. Staff MFA is mandatory.
- **Consequences:** pin the `go-webauthn` minor version and test upgrades explicitly.

### ADR-07 · Field encryption only for the health tier
- **Facts:** health data is sensitive (Art. 5 lit. c nDSG). Field encryption costs query capability and key management, so it pays off only where a leak hurts most.
- **Decision:** `AES-256-GCM`, `AAD = student_id:field_name`, `key_version` for health profiles, support plans, medication and incident details. Everything else relies on `authz`, file permissions, disk/backup encryption and retention.
- **Consequences:** one key set to rotate (`schulkern rotate-keys`).

### ADR-08 · Health-data access log in a privilege-separated `audit` schema
- **Facts:** Art. 4 DSV (amended 1 Dec 2025) requires private persons to log only for *large-scale* automated processing of sensitive data (or high-risk profiling) when preventive measures are insufficient; a 100–300-pupil school is most likely below that. Where it applies, it covers storing, changing, disclosing, deleting and accessing, kept ≥ 1 year, *separate* from the processing system, readable only by data-protection/security staff (Abs. 5). [SR 235.11](https://www.fedlex.admin.ch/eli/cc/2022/568/de)
- **Decision:** as good practice aligned with Art. 4, every health-tier access calls `audit.append(...)` (`SECURITY DEFINER`) into a schema owned by a separate role: SHA-256 chain, no read/update/delete for the app role, daily off-host export, DPO-only viewer. No separate daemon.
- **Consequences:** the school's DPO confirms adequacy. If the duty ever applies with stricter separation, the daily export becomes near-real-time.

### ADR-18 · Paired shared devices
- **Facts:** kitchen, care and bus tablets are shared and mounted. Personal TOTP per duty shift is impractical, and staff would share credentials instead.
- **Decision:** an admin pairs a device once (code on the device + step-up). It holds a long-lived, role-limited session (e.g. *kitchen view*), listed and revocable like any session. Anything beyond that view needs a personal login.
- **Consequences:** relationship fact `device_scope` in `authz`; pairings are in the admin audit trail.

### ADR-19 · Public endpoints: honeypot and rate limits
- **Facts:** the inquiry form is the only anonymous data entry. Third-party captchas leak visitor data abroad.
- **Decision:** honeypot field, per-IP/per-target rate limits, body size caps. No captcha, proof-of-work or analytics.
- **Consequences:** if spam gets through, add moderation in the admissions board first.

### ADR-21 · Hosting in Switzerland or the EU
- **Facts:** nDSG allows disclosure to countries on the adequacy list (Annex 1 DSV), which generally includes EU/EEA states; US recipients only if certified under the Swiss-U.S. Data Privacy Framework (since 15 Sep 2024). Microsoft 365 Education data is stored in the EU/EFTA unless Swiss Advanced Data Residency is bought. [FDPIC](https://www.edoeb.admin.ch/en/cross-border-transfer-of-personal-data) · [M365 data residency](https://learn.microsoft.com/en-us/microsoft-365/enterprise/advanced-data-residency)
- **Decision:** server, backups, SMTP and backup providers in Switzerland (preferred) or the EU. The privacy notice names Microsoft 365 (EU/EFTA) as a processor for OS students only.
- **Consequences:** the processing register lists each processor and location.

## Swiss Domain

### ADR-14 · Payments: QR-bill v2.4, SPS 2025 messages, in-house PDF and QR code
- **Facts:**
  - SIX IG QR-bill v2.4 is valid from 14 Nov 2026; v2.3 is accepted until Nov 2027. Only structured (type S) addresses since 21 Nov 2025: postal code, town and country mandatory, street and building number optional. QR-IBAN + QRR is CHF only; EUR uses IBAN + SCOR or no reference.
  - Allowed characters: Basic Latin, Latin-1 Supplement, Latin Extended-A, Ș ș Ț ț, €. Allowed fonts: Arial, Frutiger, Helvetica, Liberation Sans; values 8–10 pt (recommended 8 pt headings, 10 pt values).
  - Swiss Payment Standards use `pain.001.001.09` and `camt.05x.001.08`; the 2009 versions stopped being accepted in November 2026.
  - Standard Helvetica (315 glyphs) covers Latin Extended-A via a `/Differences` encoding. A minimal QR encoder is about 1k lines (`rsc.io/qr`, BSD-3, frozen).
  - Sources: [IG v2.4](https://www.six-group.com/dam/download/banking-services/standardization/qr-bill/ig-qr-bill-v2.4-en.pdf) · [SIX Swiss Payments](https://www.six-group.com/en/products-services/banking-services/payment-standardization/swiss-payments.html)
- **Decision:** an in-house PDF 1.4 writer with built-in Helvetica: WinAnsi plus a second `/Differences` font resource covers the SIX set; addresses outside it are rejected at input, free text is transliterated. The QR encoder is ported from `rsc.io/qr` into `internal/qrbill/qr` with attribution. Only `camt.05x.001.08` and `pain.001.001.09` are parsed and generated. EUR with QR-IBAN is rejected.
- **Consequences:** no headless browser or font embedding. Output is validated against SIX samples and bank test platforms.

### ADR-16 · Accounting: CSV first
- **Facts:** schools use different accounting tools or a fiduciary; Banana imports CSV booking files. Bexio and Abacus need OAuth/partner set-up per school.
- **Decision:** a Banana-compatible booking CSV is the v1 interface. Bexio REST and Abacus AbaConnect adapters are built when a school uses them.
- **Consequences:** no third-party credentials stored in v1.

### ADR-17 · Microsoft 365 via direct Graph calls, OS only, off by default
- **Facts:**
  - New School Data Sync (Classic switched off 31 Dec 2024) syncs CSV/OneRoster about every 12 h; automation needs a Windows gateway or a beta API, and end-of-term cleanup cannot remove students in bulk.
  - `POST /education/classes` works app-only (`EduRoster.ReadWrite.All`). `POST /teams` with the `educationClass` template is asynchronous (202 + poll); a group younger than 15 min can return 404. `POST /teams/{id}/archive` works app-only but cannot make SharePoint read-only.
  - App-only OneNote access ended 31 Mar 2025. Team member adds are throttled to 4 requests/min per team; group membership is not.
  - Sources: [SDS FAQ](https://learn.microsoft.com/en-us/schooldatasync/frequently-asked-questions) · [team-post](https://learn.microsoft.com/en-us/graph/api/team-post?view=graph-rest-1.0) · [throttling](https://learn.microsoft.com/en-us/graph/throttling-limits)
- **Decision:** a ~150-line `net/http` Graph client as background jobs: create class → create team from template with teacher owner → poll → add members via `/groups/{id}/members` → archive at epoch end → remove on exit. `Retry-After` + backoff; never wait for OneNote. Only `school_level >= 'OS'` with consent, and only when `M365_*` is configured.
- **Consequences:** everything else works without M365; SDS remains a fallback the school can run itself.

### ADR-22 · School rules are settings; leave is decided individually
- **Facts:**
  - The partner school is a private school in canton Fribourg with its own rules (owner, 2026-12-07). Private schools need a DFAC authorization, renewed every 4 years (LS Art. 76–85, RLS Art. 139–143).
  - Fribourg public schools grant 4 free half-days (*congés joker*) per year since 2022/23. The partner school has no quota: each leave request is decided individually (owner).
  - No source found for a Fribourg duty to send pupil lists to municipalities (**unverified**); the school sends them when an authority asks, with no deadline (owner). The Bern duty (VSV Art. 36) does not apply.
  - Sources: [private schools](https://www.fr.ch/formation-et-ecoles/scolarite-obligatoire/ouvrir-une-ecole-privee-dans-le-canton-de-fribourg) · [joker half-days](https://fr.ch/document/481371)
- **Decision:** no leave quota or auto-approval: leadership decides each request, seeing the leave already approved this school year. Pupil lists are exported on request only. Calendar and holidays are `school_settings`, never code. No per-canton rule packs.
- **Consequences:** no quota table or rule engine; a later quota would be a new requirement. `REQ-CUST-ADM-011` stays a `MUST` without due date or reminder.

### ADR-15 · Languages: de-CH, fr-CH, it-CH, en
- **Facts:** Fribourg is bilingual (French/German), with expat families; the owner wants all four languages in v1 (2026-12-07). The QR-bill guidelines define receipt and payment-part labels in German, French, Italian and English.
- **Decision:** v1 ships `de-CH` (always `ss`, never `ß`), `fr-CH`, `it-CH` and `en`, complete for UI, emails, PDFs and QR-bill labels. Romansh (allowed for QR-bill labels since v2.4) only on request.
- **Consequences:** CI checks every key in all four locales. Claude writes the translations; testers check them via the screenshot gallery and feedback (ADR-25).

## Product Behaviour

### ADR-23 · Rules warn; staff can always override
- **Facts:** owner's rule (2026-12-07): always allow overrides, never block. At 50–300 pupils staff know each case; a hard stop pushes them to paper or spreadsheets and the data never reaches the system.
- **Decision:** business rules (minimum half-days, notice periods, wish windows, cutoffs, capacities, prerequisites, guardian schedule overlaps, missing export data, rollover checks, refunds above the balance, debtor acceptance) are **warnings**. Staff whose role owns the rule override with a reason, stored on the record, written to the admin audit trail and shown as a badge. Users without that role never hit a dead end: the request goes to the responsible staff member with the warning attached.
- **Not overridable** (each shows the way forward instead):
  - access control and security: `authz`, MFA/step-up, tickets, origins, upload checks, insecure boot config;
  - consent and court orders: photo consent (remove or blur), KESB pickup restrictions (emergency authorization by `UP-09`);
  - data integrity and races: one family per slot or seat at a time, idempotency, one billing run per period, periods inside the enrollment (offer to extend), no prerequisite cycles;
  - output a bank or authority rejects: QR-bill currency/IBAN/reference rules, SIX character set (transliterate), Type S fields, GeBüV immutability (credit note instead).
- **Consequences:** `override_reason`, `override_by`, `override_at` on records with soft rules. `FAILED_PRECONDITION` only for hard cases; soft rules return `warnings[]` and accept a retry with `override_reason`.

### ADR-12 · Email is guaranteed, Web Push is a bonus
- **Facts:** on iOS/iPadOS, Web Push works only for Home Screen web apps (16.4+; Declarative Web Push since 18.4), and permission needs a user gesture. [WebKit](https://webkit.org/?p=13878)
- **Decision:** every notification goes to the portal + email (instant or digest). Web Push is opt-in per device with neutral payloads; onboarding explains "Add to Home Screen" on iOS.
- **Consequences:** critical alerts never rely on push alone.

### ADR-13 · Offline only for trips; paper for everything else
- **Facts:** WebKit deletes script-writable storage after 7 days of non-use in Safari tabs; Home Screen web apps are exempt. Rural bus routes have dead zones. [WebKit storage policy](https://webkit.org/?p=10218)
- **Decision:** bus manifests (and the `SHOULD` evacuation/excursion lists) use an encrypted, rebuildable IndexedDB cache with a trip-scoped key, on installed Home Screen apps. Everything else is online only, with printed A4 lists as the outage fallback.
- **Consequences:** one small `offline-vault` service, never the only copy of any data.

## Quality & Operations

### ADR-11 · Testing: real dependencies, pragmatic coverage
- **Facts:** mocks hide integration bugs (SQL, transactions, constraints); merged unit+E2E coverage tooling is heavy; `synctest` makes concurrency timing deterministic.
- **Decision:** no mocks (testdb PG clones, Mailpit, local `httptest` servers, real browsers). `go test -cover` ≥ 90 % on core packages; one Playwright test per journey step; offline via `context.setOffline()`; live updates asserted within 2 s; performance via a per-release benchmark (p95 `< 100 ms`).
- **Consequences:** CI needs PostgreSQL 18 and Chromium; no millisecond assertions.

### ADR-25 · 100 % Claude Code development; users review designs and test builds
- **Facts:** the owner (2026-12-07): no manual work. Claude Code writes all code, tests, docs and translations; users check designs, test the test versions and give feedback.
- **Decision:**
  - **Automated checks only:** CI gates (AGENTS.md §6), an install-and-restore rehearsal on a fresh container, and an automated code and security review before each test build is announced. The only human step is users accepting a test build before production.
  - **Test instance:** every green `main` build deploys to a test installation seeded with the synthetic demo school (`schulkern demo-seed`), reset nightly. Never real data.
  - **Design review:** each build publishes screenshots of every journey step at 320 and 1280 px in all four locales.
  - **Feedback:** test builds show a *Feedback* button (note, route, build ID, locale, viewport, optional screenshot). `schulkern feedback export` returns open items as Markdown; a Claude Code session turns each into a spec change (AGENTS.md §8), then code. Production builds have no button.
- **Consequences:** the specs and AGENTS.md are the only memory between sessions. An external penetration test stays optional, at the school's choice.

### ADR-20 · Boring operations
- **Facts:** a school has no on-call team. Let's Encrypt moves to 64-day (Feb 2027) and 45-day (Feb 2028) certificates; Caddy renews by lifetime ratio and ARI. A 300-student database is < 1 GB, so `pg_dump` takes seconds. [Let's Encrypt](https://letsencrypt.org/2025/12/02/from-90-to-45.html)
- **Decision:** Caddy for TLS (no hard-coded renewal intervals). Upgrades = backup → swap binary → restart; migrations stay compatible with the previous binary, so rollback = previous binary. Hourly `pg_dump` on school days (RPO ≤ 1 h), encrypted with `age`, weekly automated restore test. A built-in watchdog sends alert emails. Releases ship checksums and pass `govulncheck`. Breach handling follows the incident procedure; incident records are kept ≥ 2 years (Art. 15 DSV).
- **Consequences:** no Prometheus, WAL archiving or signing infrastructure required (`/metrics` exists for those who want it).
