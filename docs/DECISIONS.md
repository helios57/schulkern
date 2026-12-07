# Architecture Decision Records

Binding decisions and the facts behind them (verified December 2026). To change one, edit it in place with the new facts and date; keep no superseded copy. Format: **Facts** (sources) → **Decision** → **Consequences**.

Sections: Platform (01–06, 09, 24) · Security & Privacy (07, 08, 10, 18, 19, 21) · Swiss Domain (14–17, 22) · Product Behaviour (12, 13, 23, 26, 27) · Quality & Operations (11, 20, 25).

---

## Platform

### ADR-01 · One Go binary + PostgreSQL, nothing else
- **Facts:** target is 50–300 students on 1–2 GB of RAM (a small VPS or a pod on a shared cluster). Every extra daemon (broker, IdP, cache, audit service) adds RAM, upgrades and failure modes a school cannot operate.
- **Decision:** one static Go binary (embedded SPA, RPC, HTTP, jobs, PDFs) + PostgreSQL 18, reachable only from the app. Queues, events, sessions, tickets and audit logs live in PostgreSQL.
- **Consequences:** no Redis/Kafka/NATS/MinIO/Keycloak; background work runs in-process. The app serves plain HTTP on one port; TLS terminates in front (cluster ingress, or Caddy on an own VM; ADR-20).

### ADR-02 · One installation per school
- **Facts:** each school gets its own installation (owner, 2026-12-07). Separate databases make cross-school leaks impossible by construction.
- **Decision:** no multi-tenancy: no `tenant_id`, RLS or tenant CLI. `schulkern init` creates the single `school_settings` row. Several schools on one host = several installations (own namespace or unit, DB, blob volume and secrets, ~40 MB each).
- **Consequences:** plain `pgx.Tx` and simpler keys. Revisit only if a hoster must run dozens of schools.

### ADR-24 · A small core plus independent features, with adapters
- **Facts:** the owner (2026-12-07): the epoch modules matter now; every other part is optional, must work on its own, and must integrate with systems the school already runs (administration software, Microsoft 365, accounting, spreadsheets). Which administration software the partner school uses is an open owner question ([PLAN Status](PLAN.md)).
- **Decision:** one binary and one database (ADR-01), split into core and features.
  - **Core** (always on): auth, `authz`, people (students with their coach, guardians, households, staff, classes, enrollments, rooms, diet/allergen tags), settings, theme (ADR-26), calendar and iCal, notifications (email, preferences, push subscriptions), admin audit trail, consents, documents, retention/DSAR, outbox, jobs, PDF, i18n, adapters, rollover.
  - **Features** (switchable): `epochs` (epochs, time windows, module catalog and offerings, epoch plans and enrolment, draw for limited offerings, self modules, completion, reports; **built first**, [ADR-27](#adr-27--epoch-modules-time-windows-direct-enrolment-with-a-coach-fair-draw-only-for-limited-offerings)), `schedules`, `learning`, `health`, `absences` (incl. leave requests), `meals`, `bus`, `care`, `safety`, `comm` (announcements, threads, conferences), `finance`, `admissions`, `m365`.
  - **Switch:** `SCHULKERN_FEATURES` lists the enabled features. A disabled feature registers no RPC service (`UNIMPLEMENTED`), route, menu entry, job or handler. All migrations always run, so enabling later needs no data step and disabling deletes nothing.
  - **Isolation:** a feature imports only `internal/core/...` and shared libraries, never another feature (CI import-graph check); its tables reference only core tables.
  - **Synchronous needs** use Go interfaces declared in core, implemented by the owning feature, with a default when it is off: `Presence` (half-days attended; default: all), `FeePreview`, `CalendarSource`, `Lifecycle{Preview,Apply}(tx)` (withdrawal, rollover, import, acceptance).
  - **Cross-feature effects** use in-transaction handlers: core declares the fact (e.g. `StudentAbsenceChanged`, without the reason) and enabled features register `func(ctx, tx, ev)` handlers that run in the source transaction. Slow external effects become `background_jobs` enqueued in the same transaction. The outbox relay only fans out to clients.
  - **Maintenance hooks always run:** period truncation, retention, DSAR and key rotation of every feature run even when the feature is disabled.
  - **Shared core tables:** `billable_lines` (features write; `finance` or the `BillingSink` consumes), `override_requests` (ADR-23), `rooms`, `field_overrides`.
  - **Adapters:** Go interfaces in core, one package per external system: `RosterSource` (people, classes, enrollments in), `ExportSink` (enrolments, schedules, absences, attendance out), `BillingSink` (billable lines out when `finance` is off), plus the OIDC logins. v1 ships CSV and iCal. A named system's adapter is one package + a local `httptest` fake, built when needed.
  - **Roster:** day-1 import and later syncs are one code path. Two UTF-8 CSV files with fixed English headers (`students.csv`, `staff.csv`; BOM tolerated, `;` or `,` sniffed), matched only on `external_id`; upload first, scheduled HTTPS fetch later. Valid rows are applied, invalid rows go to `sync_issues`. Invitations go out only in admin-started waves.
  - **Ownership of imported data:** records keep `external_source` + `external_id`. The source owns its fields; local edits are stored in `field_overrides` (ADR-23), survive syncs and appear in the sync report. Records missing from the source are flagged, never deleted.
- **Consequences:** each feature's journey tests also run with only core + that feature. The `epochs` feature ships before anything else.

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
- **Facts (sizing):** 150 sockets with 4 MiB send queues could hold 600 MiB, above the 250 MB peak budget; events are a few hundred bytes.
- **Decision:** all interactive traffic uses one WebSocket per browser, with send and receive queues of `512 << 10` bytes. Every mutation writes `domain_events`; a single-leader relay stamps `published_seq` in commit order (assigned in an ordered subquery); clients resume from `lastSeenPubSeq` and drop events older than the `row_version` they hold. Events travel in one envelope `{type, entity_id, row_version, bytes payload}` that the lazy feature store decodes; a payload must be safe for all its scopes, and health-tier events carry IDs only. No WebTransport/QUIC.
- **Consequences:** live updates on every screen without a second listener or UDP; core never imports feature messages.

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
- **Facts (Microsoft):** Microsoft Entra ID tokens carry no reliable `email_verified` claim; the optional claim `xms_edov` reports a verified email domain (**unverified** detail). [optional claims](https://learn.microsoft.com/en-us/entra/identity-platform/optional-claims-reference)
- **Decision:** port magic link, password, TOTP, passkeys (conditional UI, feature-detected), Google/Microsoft OAuth with server-side PKCE, `__Host-` cookies and WS tickets, each in the phase that first needs it ([PLAN](PLAN.md)). No public sign-up. Staff MFA is mandatory. Microsoft login accepts only the configured tenant (`tid` + issuer check), requires `xms_edov` when present, and links on `sub`. Account recovery is four-eyes: opened by the secretary or an admin, approved by a different admin; a locked-out sole admin is recovered with the operator command `schulkern recover-admin` (audited, mailed to the DPO).
- **Consequences:** pin the `go-webauthn` minor version and test upgrades explicitly.

### ADR-07 · Field encryption only for the health tier
- **Facts:** health data is sensitive (Art. 5 lit. c nDSG). Field encryption costs query capability and key management, so it pays off only where a leak hurts most.
- **Decision:** `AES-256-GCM`, `AAD = student_id:field_name`, `key_version` for health profiles, support plans, medication and incident details. Everything else relies on `authz`, file permissions, disk/backup encryption and retention. Diet/allergen tags are a consent-gated projection in core, not health tier.
- **Consequences:** one key set to rotate (`schulkern rotate-keys`); an offline copy of `SCHULKERN_FIELD_KEYS` is needed to read a restored health tier (ADR-20).

### ADR-08 · Health-data access log in a privilege-separated `audit` schema
- **Facts:** Art. 4 DSV (amended 1 Dec 2025) requires private persons to log only for *large-scale* automated processing of sensitive data (or high-risk profiling) when preventive measures are insufficient; a 100–300-pupil school is most likely below that. Where it applies, it covers storing, changing, disclosing, deleting and accessing, kept ≥ 1 year, *separate* from the processing system, readable only by data-protection/security staff (Abs. 5). [SR 235.11](https://www.fedlex.admin.ch/eli/cc/2022/568/de)
- **Decision:** as good practice aligned with Art. 4, every health-tier access calls `audit.append(...)` into a schema owned by a separate role, with a SHA-256 chain. The app role has no table rights there, only `EXECUTE` on five `SECURITY DEFINER` functions: `append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune`. The database bootstrap applies the frozen audit DDL as superuser; the app's migrations never touch it. Backups use `pg_dump --exclude-schema=audit` plus `export_since` (daily, into the backup volume). Append transactions stay short. DPO-only viewer; no separate daemon.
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
  - No source found for a Fribourg duty to send pupil lists to municipalities (**unverified**); the school sends them when an authority asks, with no deadline (owner).
  - Sources: [private schools](https://www.fr.ch/formation-et-ecoles/scolarite-obligatoire/ouvrir-une-ecole-privee-dans-le-canton-de-fribourg) · [joker half-days](https://fr.ch/document/481371)
- **Decision:** no leave quota or auto-approval: leadership (the `SCHOOL_ADMIN` role) decides each request, seeing the leave already approved this school year. Pupil lists are exported on request only. Calendar and holidays are `school_settings`, never code. No per-canton rule packs.
- **Consequences:** no quota table or rule engine. Pupil lists (`REQ-CUST-ADM-011`) have no due date or reminder.

### ADR-15 · Languages: de-CH, fr-CH, it-CH, en
- **Facts:** Fribourg is bilingual (French/German), with expat families; the owner wants all four languages in v1 (2026-12-07). The QR-bill guidelines define receipt and payment-part labels in German, French, Italian and English.
- **Decision:** v1 ships `de-CH` (always `ss`, never `ß`), `fr-CH`, `it-CH` and `en`, complete for UI, emails, PDFs and QR-bill labels. Romansh (allowed for QR-bill labels since v2.4) only on request.
- **Consequences:** a small signal-based i18n service with lazy per-feature JSON dictionaries (no `@angular/localize`), Go catalogs for emails and PDFs, and a CI key-parity check across all four locales. Claude writes the translations; testers check them on the test instance (language switch) and through feedback (ADR-25).

## Product Behaviour

### ADR-23 · Rules warn; staff can always override
- **Facts:** owner's rule (2026-12-07): always allow overrides, never block. At 50–300 pupils staff know each case; a hard stop pushes them to paper or spreadsheets and the data never reaches the system.
- **Decision:** business rules (minimum half-days, notice periods, enrolment windows, clashes in a time window, workload below the minimum, cutoffs, capacities, module rules (grade range, prerequisite, agreement), guardian schedule overlaps, missing export data, rollover checks, refunds above the balance, debtor acceptance) are **warnings**.
  - **Owner overrides:** staff whose role owns the rule (e.g. the student's coach for the workload of their epoch plan, the offering's teacher for its maximum) override with a reason, stored on the record, written to the admin audit trail and shown as a badge. The "soft rule → owner role" table in [PROFILES §3](user-profiles/PROFILES.md) is part of the authorization contract.
  - **Everyone else** never hits a dead end: the command is saved in `override_requests` (command, payload, warnings, status, decider) and goes to the owner role; approval replays it with `override_reason`.
  - **Enrolments are their own request:** in `epochs` an enrolment with a module-rule, clash or window warning is saved as `PENDING`, and the offering's teacher or the student's coach accepts or rejects it ([ADR-27](#adr-27--epoch-modules-time-windows-direct-enrolment-with-a-coach-fair-draw-only-for-limited-offerings)); no `override_requests` entry is written.
  - **Retries:** `processed_commands` is written only when a command commits, so an override or step-up retry with the same `idempotency_key` works.
- **Not overridable** (each shows the way forward instead):
  - access control and security: `authz`, MFA/step-up, tickets, origins, upload checks, insecure boot config;
  - consent and court orders: photo consent (remove the child from the photo), KESB pickup restrictions (emergency authorization by `UP-09`);
  - data integrity and races: one family per slot or seat at a time, idempotency, one billing run per period, periods inside the enrollment (offer to extend), no prerequisite cycles;
  - output a bank or authority rejects: QR-bill currency/IBAN/reference rules, SIX character set (transliterate), Type S fields, GeBüV immutability (credit note instead).
- **Consequences:** `override_reason`, `override_by`, `override_at` on records with soft rules. `FAILED_PRECONDITION` only for hard cases; soft rules return `warnings[]` and accept a retry with `override_reason`.

### ADR-26 · Theme: design tokens, school theme by the admin, personal appearance by the user
- **Facts:** the owner (2026-12-07): the theme must be adjustable by the admin and the user. `oklch()` and `color-mix()` work in all current browsers (Chrome 111, Firefox 113, Safari 16.2). The design source is [`design/README.md`](../design/README.md) with `design/project/sk.css`. [MDN BCD](https://github.com/mdn/browser-compat-data)
- **Decision:**
  - **Tokens:** components use only semantic tokens (`--sk-*`); CI rejects raw colour literals outside `tokens.css`. Lightness is fixed per token role, so a theme is five values: brand hue, intensity, accent hue, corner radius, font.
  - **School theme** (admin only, audited): logo (SVG/PNG ≤ 200 KB, sanitised) and short name; brand hue (0–360); intensity (subtle / normal / strong); accent hue; corners (sharp 3 px / soft 10 px / round 18 px); font (Inter default / system / Atkinson Hyperlegible; self-hosted subsets ≤ 60 KB, only the chosen one loads); default scheme for new accounts. Six presets and a live preview in light and dark. Saving applies live to everyone, and to the login page, emails and PDFs.
  - **Contrast by construction:** the server checks WCAG contrast (≥ 4.5:1 text, ≥ 3:1 controls) in both schemes and adjusts lightness if a colour would fail; it never rejects a colour (ADR-23).
  - **Personal appearance** (every user): scheme (device / light / dark), high contrast (≥ 7:1), text size (100 / 112 / 125 %), language. Stored with the user, so it follows them across devices, and mirrored locally for the first paint; paired devices keep their own setting.
  - **Delivery:** `GET /theme.css` (core, public, ~1 KB, `ETag`) sets the five properties on `:root` and loads before the app CSS; the theme adds no inline style or script, so the CSP is unchanged. `SchoolThemeChanged` makes clients swap the stylesheet link.
- **Consequences:** no theming library and no per-theme builds. Storage is `school_settings.theme` and `users.appearance`; RPCs are `SettingsService.GetTheme/SetTheme` and `AccountService.SetAppearance`.

### ADR-27 · Epoch modules: time windows, direct enrolment with a coach, fair draw only for limited offerings
- **Facts** (the partner school's current practice, owner's example, 2026-12-07):
  - The school year has 5 epochs of 7–8 weeks between holidays. The last week of an epoch is the closing week (*Abschlusswoche*): tests and hand-ins.
  - The week is a grid of time windows (*Zeitfenster*): five 60-minute windows on full days, two on the short mornings (Wed, Fri), which end with group coaching.
  - About 70 offerings per epoch; a student takes 12–13 of them.
  - An offering has a subject, a workload in weekly hours (*Wochenstunden*, WS: 1, 1.5, 2 or 3), a kind (guided meeting; meeting with assignments; assignments without a fixed time; self-designed module; supervised study time), often parallel groups (G1, G2), sometimes a maximum number of participants, and one or two teachers. A long offering spans two consecutive windows. A few are personal (one student).
  - Students enrol directly, normally together with their coach. Recommended workload: 16–18 WS minimum, 22–24 WS, or 28 WS, depending on the student's goals. Pupils from grade 6 may already take some modules, agreed with the coach.
  - After each epoch every module gets a completion sheet (*Modulabschlussblatt*); the number of completed modules and WS per epoch and school year is the school's key progress figure. There are no semesters, only epochs (owner, 2026-12-07).
  - Today clashes, missing time windows and the workload are checked by hand, and an enrolment cannot be undone.
  - The owner (2026-12-07): at the start it matters most that teachers create and manage their modules and release them for an epoch simply, and that students find and enrol in the released modules of an epoch simply. Modules need rules such as "only from grade 8" or "only if module XY was already attended". A rule must never prevent an enrolment: it is shown as a warning, and the teacher or coach then accepts or rejects the enrolment, together with the child.
- **Decision:**
  - **Time windows** are a school setting (`time_windows`: weekday, position, start, end). Offerings use windows, not the 10 half-days, which stay the unit of the separate `schedules` feature; with `schedules` on, a window outside the student's half-days is a warning via `Presence`.
  - **Epochs:** any number per school year (default 5), each with a date range, an enrolment window and a closing week.
  - **Catalog and offerings, authored by teachers:** every teacher creates and edits their own catalog modules and their own offerings; the school admin can do so for all. A module (`modules`) needs only title, subject, kind, weekly hours and description; its code is generated; rules are optional. An offering (`module_offerings`, per epoch) has a group label, weekday + first/last window or no fixed time, room, teacher(s), workload `numeric(3,1)`, optional min/max and optional `personal_for_student_id`, and can be copied from an earlier epoch as a new draft (*aus letzter Epoche übernehmen*).
  - **Release:** offering states are `DRAFT → RELEASED → CANCELLED`. The teacher releases (*freigeben*) an offering; it is then visible to students and guardians at once and open for enrolment while the epoch's enrolment window is open.
  - **Module rules** (`module_rules`, optional): `GRADE_RANGE` (from/to), `PREREQUISITE` (one or more modules already attended, i.e. an enrolment in an earlier epoch; the completion is shown but not required) and `AGREEMENT` (only after talking to the teacher). A rule never blocks an enrolment. Circular prerequisites are rejected (integrity).
  - **Kinds** (fixed enum, labels via i18n): `GUIDED` (*Treffpunkt*), `GUIDED_TASKS` (*Treffpunkt mit Aufträgen*), `TASKS` (*Selbstauftrag*, no fixed time), `SELF` (*Selbstmodul*), `STUDY_TIME` (*Lernzeit/Blockzeit*, no workload).
  - **Epoch plan:** during the enrolment window the student builds a week plan from the released offerings, in the week planner (offerings per window) or in a searchable list (text search over module, subject and teacher; filters for subject, weekday, kind, *fits my free time windows* and *places free*; one clear action per offering). Both views edit the same plan. The plan shows the total workload against the student's target band (school bands, default 16–18 / 22–24 / 28 WS; the coach sets the band per student); a workload below the minimum is a warning the coach confirms with a reason ([ADR-23](#adr-23--rules-warn-staff-can-always-override)).
  - **Warnings and decisions:** enrolling always works. An enrolment with at least one warning (a rule not met: `RULE_GRADE`, `RULE_PREREQUISITE`, `RULE_AGREEMENT`; a window already occupied: `CLASH`; after the enrolment window: `WINDOW_CLOSED`) is saved as `PENDING` (*wartet auf Entscheid*) with its warnings and an optional note from the student. The offering's teacher or the student's coach (and always the school admin) accepts it, or rejects it with a comment (`REJECTED`). The student and the guardians see the outcome live and get a neutral email. Pending enrolments count toward the workload as open; those undecided at window close are on the coach's and the teacher's lists.
  - **Places:** an enrolment without a warning, or an accepted one, is `CONFIRMED` at once when the offering has no maximum. With a maximum it is `REQUESTED` during the window, with an optional alternative for the same window. At window close a seeded draw (order `sha256(seed ‖ student_id)`) fills each oversubscribed offering; the others are `WAITLISTED` and moved to their alternative if it is free, otherwise listed for the coach. A student moved to the alternative is marked *moved by the draw* and stays on the waitlist of the limited offering. A limited offering that is not oversubscribed is confirmed without a draw. After the window free places go first come (an enrolment accepted after the draw is `WAITLISTED` when no place is free), and a freed place promotes the first waitlisted student in lottery order. Same input + seed = same result.
  - **Coach:** every student has a coach (`coach_user_id`; *Lernbegleitung* = coach). Plan states are `DRAFT → SUBMITTED → CONFIRMED` (by the coach). The coach or the office can enrol on a student's behalf (marked, audited); guardians see the plan and build it for children without a login. After the window closes a student cannot change the plan alone: a new enrolment is `PENDING` (`WINDOW_CLOSED`), and a removal goes to the coach as an `override_requests` entry. Students without a confirmed plan at window close appear on the coach's list; nothing is assigned automatically.
  - **Self modules** (*Selbstmodul*): the student proposes title, goals, commitments, workload and an optional window; the coach approves or asks for a revision; it counts toward the workload.
  - **Cancellation and changes:** the school admin can cancel an under-filled offering before the epoch starts; its students and their coaches are told and pick again in that window. A teacher cancels an own offering only while it has no enrolments; otherwise the teacher's request goes to the school admin. Moves after confirmation are audited and notify the student, guardians and both teachers.
  - **Completion:** at the end of the epoch the offering's teacher records per participant `COMPLETED` or `NOT_COMPLETED`, optional percentages (tests, assignments) and a comment, visible to students and guardians. Competency grids and learning reports (*Lernberichte*) stay in `learning`.
  - **Reports** (owner, 2026-12-07: epoch and school-year statistics and reports for coaches and children, exportable as PDF): an epoch report (*Epochenauswertung*) and a year report (*Jahresauswertung*) per student, and statistics for the coach's coachees. They are computed on request from enrolments and completions, with no stored aggregates, and each is also an A4 PDF from the in-house writer ([ADR-14](#adr-14--payments-qr-bill-v24-sps-2025-messages-in-house-pdf-and-qr-code)). Content and access: `REQ-CUST-ACAD-019`.
  - **Views and exports:** *My week* (the student's timetable by window) in `epochs`; iCal per student and per teacher from core; participant lists as CSV and A4 PDF; an enrolments CSV with student `external_id`s and module codes.
- **Consequences:** no ranked wish lists, no global allocation run and no automatic assignment; the draw exists only for limited offerings. No rule engine: three fixed rule kinds. For enrolments the pending enrolment is the request, so `override_requests` is used only for other commands. Who decides ([PROFILES §3](user-profiles/PROFILES.md)): rule, clash and window warnings on an enrolment → the offering's teacher or the student's coach; workload below the minimum → the coach; a place over the maximum (added with a reason) → the offering's teacher; the school admin always.

### ADR-12 · Email is guaranteed, Web Push is a bonus
- **Facts:** on iOS/iPadOS, Web Push works only for Home Screen web apps (16.4+; Declarative Web Push since 18.4), and permission needs a user gesture. [WebKit](https://webkit.org/?p=13878)
- **Decision:** notifications are core (ADR-24): every one goes to the portal + email (instant or digest). Web Push is opt-in per device with neutral payloads that never name a child; onboarding explains "Add to Home Screen" on iOS. A hard bounce is a synchronous SMTP rejection.
- **Consequences:** critical alerts never rely on push alone.

### ADR-13 · Offline only for trips; paper for everything else
- **Facts:** WebKit deletes script-writable storage after 7 days of non-use in Safari tabs; Home Screen web apps are exempt. Rural bus routes have dead zones. [WebKit storage policy](https://webkit.org/?p=10218)
- **Decision:** bus manifests (and the `SHOULD` evacuation/excursion lists) use an encrypted, rebuildable IndexedDB cache with a trip-scoped key, on installed Home Screen apps. Everything else is online only, with printed A4 lists as the outage fallback.
- **Consequences:** one small `offline-vault` service, never the only copy of any data.

## Quality & Operations

### ADR-11 · Testing: real dependencies, pragmatic coverage
- **Facts:** mocks hide integration bugs (SQL, transactions, constraints); merged unit+E2E coverage tooling is heavy; `synctest` makes concurrency timing deterministic.
- **Decision:** no mocks (testdb PG clones, Mailpit, local `httptest` servers, real browsers). `go test -cover` ≥ 90 % on `internal/core/...`, `internal/domain/...`, `qrbill` and `iso20022`; one Playwright test per journey step (UJ-12 as Go integration tests), gated for the steps of started phases; offline via `context.setOffline()`; live updates asserted within 2 s; performance via a per-release benchmark (p95 `< 100 ms`).
- **Consequences:** CI needs PostgreSQL 18 and Chromium; no millisecond assertions.

### ADR-25 · 100 % Claude Code development; users review designs and test builds
- **Facts:** the owner (2026-12-07): no manual work. Claude Code writes all code, tests, docs and translations; users check designs, test the test versions and give feedback. The repository is on GitHub. An AI session remembers nothing beyond the repository. The owner's hosting project runs the test instance on the owner's Kubernetes cluster in Switzerland (2026-12-07): containers rolled out by GitOps (ArgoCD), TLS at the cluster ingress, secrets from the cluster's secret store; no VM and no SSH deploy.
- **Decision:**
  - **Automated checks only:** CI (GitHub Actions) runs the gates (AGENTS.md §6) and a bootstrap-and-restore rehearsal of the deploy manifests. Before a phase is offered for acceptance, the session runs the automated code review and security review on the phase diff ([CLAUDE.md](../CLAUDE.md)).
  - **One artifact:** one container image (static binary, `FROM scratch`, plain HTTP on one port) runs everywhere. `SCHULKERN_ENV=test` enables feedback, the gallery and the demo seed, and is refused against a production database. The test image is the same image plus one layer of screenshots.
  - **Deploy:** CI pushes the image of every green `main` build (a **test build**) to the owner's container registry; the registry push token is the only secret in GitHub. The Kubernetes manifests live in `deploy/k8s/` (kustomize: app, PostgreSQL, ingress, network policy, bootstrap Job, backup CronJobs). Bumping the image tag + digest in `overlays/test` puts a build on the **test instance**; the hosting project rolls it out. Production moves only after the users accepted the test build: the owner approves the tag bump in `overlays/production`, the only human step in delivery.
  - **Inputs (once):** from the hosting project: namespace, DNS name and TLS, registry push token, secret-store entries. From the owner: SMTP relay and sender, Microsoft/Google OAuth client registrations, tester list. Open (PLAN Status): where production runs, and whether a mirror on the hosting project's forge builds the image instead of GitHub Actions.
  - **Test instance:** the synthetic demo school (`schulkern demo-seed`), never real data. `SCHULKERN_TESTERS=email:persona,…` binds real mailboxes to demo personas, with real magic links and TOTP (no bypass). The nightly reset re-seeds domain tables only; `feedback_items` and tester `users`/`auth_*` are kept.
  - **Design review:** the upfront design is [`design/README.md`](../design/README.md). The journey tests publish screenshots at 320 and 1280 px under `/gallery/<sha>/` on the test instance (default locale, every build); the other three locales run nightly as CI artifacts.
  - **Feedback:** test instances show a *Feedback* button (note, route, build ID = short SHA, locale, viewport, optional image attached by the tester). AI sessions fetch open items with the token-protected `GET /feedback/export` and close them with `POST /feedback/{id}/close?ref=<commit>`; the CLI offers the same. Each item becomes a spec change (AGENTS.md §8), then code.
  - **State:** [`PLAN.md` → Status](PLAN.md) records the phase, the accepted build, the next step and open owner questions.
- **Consequences:** the repository is the only memory between sessions. An external penetration test stays optional, at the school's choice.

### ADR-20 · Boring operations
- **Facts:** a school has no on-call team. The owner's hosting project runs Schulkern as containers on the owner's Kubernetes cluster in Switzerland (2026-12-07): one app pod with CPU/memory limits, one PostgreSQL 18 pod on local storage, TLS at the ingress (cert-manager, Let's Encrypt), a `pg_dump` CronJob, and the cluster's existing encrypted off-site mirror of the application data. Let's Encrypt moves to 64-day (Feb 2027) and 45-day (Feb 2028) certificates, so renewal must be automatic. A 300-student database is < 1 GB, so `pg_dump` takes seconds. [Let's Encrypt](https://letsencrypt.org/2025/12/02/from-90-to-45.html)
- **Decision:** the app never handles certificates: TLS terminates in front (cluster ingress; Caddy on an own VM). Upgrades = backup → new image tag + digest → the pod is replaced; migrations stay compatible with the previous release, so rollback = the previous tag. `schulkern backup` runs hourly on weekdays as a CronJob (RPO ≤ 1 h) and writes the dump into the backup volume; the cluster's mirror job encrypts it and copies it off-site. A weekly CronJob restores the latest local dump into a scratch database; CI rehearses bootstrap and restore for every release. `SCHULKERN_FIELD_KEYS` lives in the cluster's secret store plus an offline copy. A built-in watchdog sends alert emails. Releases pass `govulncheck`. Breach handling follows the incident procedure; incident records are kept ≥ 2 years (Art. 15 DSV). The own-VM path (`deploy/install.sh`, systemd, Caddy, `age` + `sftp` off-site upload) is optional and built only when a school needs it.
- **Consequences:** no Prometheus, WAL archiving, S3 client or signing infrastructure required (`/metrics` is optional and loopback only). Operator commands run as one-off Jobs with the release image.
