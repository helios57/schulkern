# Implementation Plan & Phased Delivery Roadmap

## Guiding Principles

1. **Design First, Zero Dead Code:** Every table, Protobuf RPC, and screen traces directly to a documented requirement (`REQ-CUST-*` / `REQ-TECH-*`) and a testable User Journey step (`UJ-*`). See the [traceability matrix](user-journeys/00-TRACEABILITY-MATRIX.md).
2. **Vertical Slices with Immediate E2E Coverage:** Each phase ships with `lernja`-ported `testdb` PostgreSQL 18 template-clone integration tests, Chromium component tests, and Playwright E2E coverage of its journeys before the next phase starts.
3. **Hardware & Dependency Gate in CI:** Adding any third-party runtime dependency requires explicit justification against our stdlib-first policy (`REQ-TECH-SYS-003`). Idle backend RSS, binary size and bundle size are checked in CI from Phase 0 onward.
4. **`MUST` First:** A phase is complete when all its `MUST` steps pass. `SHOULD` items are scheduled into the phase listed but may slip to v1.x without blocking. `COULD` items are built only on partner-school demand.

---

## Delivery Phases

```mermaid
flowchart TD
    P0["Phase 0: Foundation & Transport Core"] --> P1["Phase 1: Auth, Accounts, Tenants & Master Data"]
    P1 --> P2["Phase 2: Schedules, 6 Epochs & Learning Docs"]
    P2 --> P3["Phase 3: Absence Cascade, Kitchen, Bus, Care"]
    P3 --> P3b["Phase 3b: Attendance, Child Safety & Emergencies"]
    P3 --> P4["Phase 4: Communication, Conferences & Calendar"]
    P3 --> P5["Phase 5: Tuition, QR-Bills, camt & Accounting"]
    P5 --> P5b["Phase 5b: Admissions & Student Lifecycle"]
    P4 --> P6["Phase 6: Health, Privacy Governance & OS M365"]
    P3b --> P6
    P5b --> P6
    P6 --> P7["Phase 7: Rollover, Operations, Chaos & 1.0"]
```

| Phase | Journeys | Requirement Focus |
| :--- | :--- | :--- |
| 0 | — (infrastructure) | `REQ-TECH-SYS-*`, `REQ-TECH-RPC-001`–`007`, `REQ-TECH-DB-003`/`004`/`009`, `REQ-TECH-QA-001`/`002`/`005` |
| 1 | `UJ-01`, `UJ-07.S1`, `UJ-11` | `REQ-CUST-GOV-001`, `-009`, `-012`, `-013`, `-015`; `REQ-TECH-SEC-001`–`004`, `-008`–`-010`, `-012` |
| 2 | `UJ-02` | `REQ-CUST-ACAD-001`–`010`, `-012`–`-017` |
| 3 | `UJ-03`, `UJ-07.S2` | `REQ-CUST-OPS-*` |
| 3b | `UJ-09` | `REQ-CUST-SAFE-*`, `REQ-TECH-RPC-010` |
| 4 | `UJ-04` | `REQ-CUST-COMM-*`, `REQ-TECH-RPC-009` |
| 5 | `UJ-05` | `REQ-CUST-FIN-*` |
| 5b | `UJ-08`, `UJ-10` | `REQ-CUST-ADM-*`, `REQ-CUST-GOV-010`, `-011` |
| 6 | `UJ-06` | `REQ-CUST-GOV-002`–`008`, `-014`, `-016`–`-019`; `REQ-TECH-SEC-005`–`007`, `-011`, `-013`; `REQ-TECH-DB-008` |
| 7 | `UJ-07.S3`/`S4`, `UJ-12` | `REQ-CUST-ACAD-011`, `REQ-TECH-OPS-*`, `REQ-TECH-QA-*` release gates |

### Phase 0 — Monorepo Skeleton, PostgreSQL 18 Foundation & NgGoRPC v2 Transport
- Set up the Go 1.27 module, the Angular 22 Zoneless workspace, the `protoc` + `ts-proto` codegen script, and the embedded SQL migration runner (~55 lines Go, `pg_advisory_lock`, expand/contract discipline per `REQ-TECH-DB-009`).
- Port `testdb` + `clock.Clock` from `lernja` **first**, so that every later line of code is born testable.
- Implement the PostgreSQL 18 `domain_events` commit-ordered outbox relay (`FOR UPDATE SKIP LOCKED` stamping `published_seq`), `LISTEN/NOTIFY` wakeup, and the native `background_jobs` runner.
- Wire `wsgrpc/v2` mounted on stdlib `http.ServeMux` alongside `/healthz`, `/readyz`, `/metrics`, and the PostgreSQL-backed `wsgrpc.TicketStore`.
- Wire frontend `provideNgGoRpcMultiTab()`, `resilientStream()`, and the Toxiproxy test harness. Build the in-house PDF 1.4 writer skeleton (`internal/pdf`), used later by QR-bills and all printouts.
- **Exit Gate:** Sub-15 ms live round-trip delta push across two browser tabs; zero skipped sequence numbers under 50 concurrent writers; zero leaked goroutines; CI gates for RSS, binary size, bundle size, `govulncheck` and SBOM are active.

### Phase 1 — In-House Auth (`lernja` Port), Accounts, Tenants & Master Data (`UJ-01`, `UJ-07.S1`, `UJ-11`)
- Port and adapt the Go packages from `C:\workspace\lernja` (`lernja-identity`, `lernja-gateway`, `lernja-proto/sdk/go`):
  - `__Host-session` (`15m`) + `__Host-refresh` (`7d`) `HttpOnly; Secure; SameSite=Strict; Path=/` cookies (`ReadSessionID` fallback + sharded per-session refresh mutex) and strict `CSP`/`HSTS`/`COOP`/`CORP` headers.
  - Invitation-only account activation (no open signup) + `OR`-bitmask multi-role upsert (`TEACHER | GUARDIAN`).
  - Magic Link login (SHA-256 hashed, 10 min TTL, POST confirmation step safe against corporate mail scanners, max 3/h).
  - Email + `Argon2id` (`m=19456 KiB, t=2, p=1`, `MigrateOnLogin`, semaphore `cap=4`), NAT-safe per-account rate limiting, RFC 6238 TOTP MFA (`AES-256-GCM` at rest), and WebAuthn Passkeys (`auth_passkey_ceremonies` in PG).
  - Server-side PKCE (`S256`) OAuth2 (`auth_oauth_states` in PG) for Google and Microsoft login with verified-email linking.
  - Single-use WebSocket ticket issuance (`POST /auth/ws-ticket`) and instant socket revocation (`CloseConnectionsWhere` code `1008`) on logout/role change.
- Implement the central `internal/authz` package and the generated authorization matrix test (`REQ-TECH-QA-008`) **before** the first domain RPC.
- Implement device/session self-service, step-up re-authentication, four-eyes staff recovery, staff onboarding/offboarding and the `admin_audit_log` (`UJ-11`).
- Implement PostgreSQL 18 `db.InTenantTx` (`SELECT set_config('app.tenant_id', $1, true)` inside `BEGIN` + `FORCE ROW LEVEL SECURITY`), `schulkern tenant create`, master data for schools, separated/multi-household guardians with permission flags, students, temporal `student_enrollments`, Swiss `i18n` (`de-CH`/`fr-CH`/`it-CH`/`en`), and **Day-1 CSV Dry-Run & Bulk Onboarding (`UJ-07.S1`)**.
- **Exit Gate:** All scenarios in `UJ-01`, `UJ-07.S1` and `UJ-11` pass E2E (including the Mailpit Magic Link pre-scanner simulation, SMTP bounce alert, and local OIDC test server).

### Phase 2 — Weekly Half-Day Schedules, 6-Epoch Modules & Learning Documentation (`UJ-02`)
- Implement `student_weekly_schedules` (`halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)`, `WITHOUT OVERLAPS`, `PERIOD` FK to `student_enrollments`).
- Implement the `schedule_change_requests` approval workflow (approve / reject with reason / withdraw) with atomic `daterange` splitting on the effective date and a fee-impact preview.
- Implement `epochs` (1–6), `module_catalog`, cycle-free `module_prerequisites` (`WITH RECURSIVE ... CYCLE`), `self_directed_modules` (Eigenmodule), wish submission, deterministic fair allocation (Deferred Acceptance with audit seed), non-submitter fallback, minimum-capacity cancellation and audited post-publication moves.
- Implement learning report templates and release (`SHOULD`), support plans and therapy slots in the sensitive tier (`SHOULD`).
- **Exit Gate:** All `MUST` scenarios in `UJ-02` pass E2E with live multi-device UI updates.

### Phase 3 — Atomic Absence Cascade, Meals, School Bus, Care & Substitutions (`UJ-03`, `UJ-07.S2`)
- Implement single-transaction absence submission cascading atomically to classroom attendance, `meal_day_overrides`, `bus_ride_overrides`, and `after_school_bookings`.
- Build the kitchen tablet live view (strict nDSG minimization: name, menu type, allergy/anaphylaxis tags only; deadline vs. billable flag separation) plus the weekly menu with allergen matching.
- Build the school bus mobile live manifest (`(student_id, weekday, direction, valid_period WITHOUT OVERLAPS)` supporting alternating stops for separated parents, check-in/out, `core/offline-vault` for rural dead zones) plus driver delay notices.
- Build after-school & holiday care (`Hort`/`Ferienbetreuung`) capacity/waitlist management, `authorized_pickup_persons` verification, same-day booking, and **date-bounded staff substitutions (`Stellvertretung`, `UJ-07.S2`)**.
- Build the printable A4 outage fallback set.
- **Exit Gate:** All `MUST` scenarios in `UJ-03` and `UJ-07.S2` pass E2E, including offline bus check-in sync and the post-cutoff billable meal override.

### Phase 3b — Attendance, Child Safety & Emergencies (`UJ-09`)
- Implement roll call, missing-child alerts with escalation tasks, late/early pickups, proxy absences, leave requests with Joker-day quotas, and pickup restrictions.
- Implement emergency broadcasts with acknowledgement tracking, evacuation headcount (offline-capable), excursion mode, incident reports and medication logs (`SHOULD`).
- **Exit Gate:** All `MUST` scenarios in `UJ-09` pass E2E, including the Toxiproxy-offline evacuation and DST-day deadline tests.

### Phase 4 — Structured Communication, Conferences & Child Calendar (`UJ-04`)
- Implement announcements/letters with structured RSVP/consent forms, read-receipt tracking, 1-click reminder nudges, photo-consent enforcement, and dual portal + SMTP delivery (sanitized of sensitive details).
- Implement the notification preference centre, digests and pure-Go Web Push (`SHOULD`).
- Implement structured 1:1 parent-teacher threads with configurable **quiet hours** (holding non-urgent messages until teacher work hours while routing active camp/after-school/bus duty emergencies immediately), attachments and out-of-office delegation.
- Implement conference slots using GiST exclusion constraints preventing teacher double-booking and per-guardian sibling collisions (supporting separated parents).
- Build the unified live child calendar (merging all 8 time sources) and the revocable RFC 5545 `/ical/v1/{token}.ics` feed (`SHA-256` token storage, `Europe/Zurich`, privacy-redacted summaries).
- Implement parent volunteer shifts (`SHOULD`).
- **Exit Gate:** All `MUST` scenarios in `UJ-04` pass E2E.

### Phase 5 — Tuition Contracts, SIX IG 2.4 Swiss QR-Bill & Accounting (`UJ-05`)
- Implement split-capable `tuition_contracts` (`BIGINT` Rappen minor units, deterministic Swiss 5-Rappen split remainder rule, sibling discounts, instalment schedules), formal GeBüV **credit notes (`Gutschrift` / `Storno`)**, deposits and enrollment fees, plus automated billing of variable meal/bus/care/camp lines.
- Implement the pure-Go **SIX IG 2.4 Swiss QR-bill** generator (CHF QR-IBAN + 27-digit QRR, Type S structured addresses allowing optional `street`/`building_number` for rural Swiss addresses, vector PDF output).
- Implement pure-Go `encoding/xml` **camt.054 / camt.053** reconciliation (`UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`, partial/instalment matching, unmatched queue, overpayment credit balances) with live parent balance updates, and `pain.001` refund files (`SHOULD`).
- Implement dunning with payment plans, income-based tariffs and the childcare cost certificate (`SHOULD`).
- Implement pure-Go **Bexio** (`auth.bexio.com` OAuth2 REST), **Abacus** (`AbaConnect` XML/ZIP), and **Banana** CSV/TSV exporters, plus 10-year immutable content-addressed archiving (Art. 958f OR / GeBüV).
- **Exit Gate:** All `MUST` scenarios in `UJ-05` pass E2E and the SIX QR-bill validation rules.

### Phase 5b — Admissions & Student Lifecycle (`UJ-08`, `UJ-10`)
- Implement the public inquiry form (honeypot + proof-of-work + rate limit), the applicant pipeline, waitlists, info events and trial days, offers, digital contract acceptance and atomic conversion into enrolled families.
- Implement address change requests with an effective date, guardian additions/removals and custody changes with live rights invalidation, mid-year withdrawal with exit checklist, pro-rata final invoices and school confirmations.
- **Exit Gate:** All `MUST` scenarios in `UJ-08` and `UJ-10` pass E2E.

### Phase 6 — Health Privacy (nDSG / Art. 4 DSV), Documents, Governance & OS Microsoft 365 (`UJ-06`)
- Implement `student_health_profiles` encrypted with `AES-256-GCM` (`AAD = tenant_id || ":" || student_id || ":" || field_name`, `key_version`), granular revocable `consents` (including Art. 16 ZGB adolescent co-consent), and 1-click Art. 25 / Art. 28 nDSG data export.
- Implement the **Art. 4 Abs. 5 DSV separated, SHA-256 hash-chained append-only audit log** outside PostgreSQL, recording every `READ`, `WRITE`, `EXPORT`, and `DELETE` of sensitive data (health, support plans, incidents, medication).
- Implement the encrypted document repository with per-document keys and retention labels, the retention & deletion engine, rectification/deletion requests, the processing register and privacy notice versions, break-glass logging and breach scope export.
- Implement lean pure-Go REST integration for **Microsoft Graph Education**, gated strictly to `school_level >= OS` with active consent (`educationClass` + `PUT /groups/{id}/team`, teacher owner assignment, non-blocking `TEAM_READY` deep links, epoch archival, withdrawal deprovisioning).
- **Exit Gate:** All `MUST` scenarios in `UJ-06` pass E2E.

### Phase 7 — School Year Rollover, Operations, Chaos Resilience & v1.0 Release (`UJ-07.S3`/`S4`, `UJ-12`)
- Implement the guided **School Year Rollover Wizard (`Schuljahreswechsel`)** with re-enrollment confirmation, grade repetition, promotion of cohorts (`Primary 6` → `OS 7` consent workflow), graduation of `OS 9`, and roll-forward of schedules, bus subscriptions, and contracts.
- Implement the operator CLI (`install` docs, `tenant`, `upgrade` with automatic rollback, `backup`/`restore`, `rotate-keys`, `revoke-all-sessions`, maintenance windows) and run `UJ-12` on disposable VMs.
- Run the full-stack morning-rush benchmark on a constrained `1 vCPU / 1 GB RAM` Linux VM (`REQ-TECH-QA-009`), the automated backup → wipe → restore drill, and `@axe-core/playwright` WCAG 2.2 AA / `eCH-0059 v3` verification.
- Verify 100% coverage on handwritten Go & TypeScript domain/application packages, zero `goroutineleak` / active-subscriber leaks, and pass the security header/CSRF/RLS/authorization penetration suite.
- **Exit Gate (v1.0):** Every `MUST` row in the traceability matrix is green.
