# Implementation Plan & Phased Delivery Roadmap

## Guiding Principles

1. **Design First, Zero Dead Code:** Every table, Protobuf RPC, and screen traces directly to a documented requirement (`REQ-CUST-*` / `REQ-TECH-*`) and a testable User Journey (`UJ-*`).
2. **Vertical Slices with Immediate E2E Coverage:** Each phase ships with `lernja`-ported `testdb` PostgreSQL 18 template-clone integration tests, Chromium component tests, and Playwright E2E coverage before the next phase starts.
3. **Hardware & Dependency Gate in CI:** Adding any third-party runtime dependency requires explicit justification against our stdlib-first policy (`REQ-TECH-SYS-003`). Idle backend RSS and binary size are checked in CI.

---

## Delivery Phases

```mermaid
flowchart TD
    P0["Phase 0: Foundation & Transport Core"] --> P1["Phase 1: Auth (lernja port), Tenants & Master Data"]
    P1 --> P2["Phase 2: Schedules, 6 Epochs & Module Allocation"]
    P2 --> P3["Phase 3: Absence Cascade, Kitchen, Bus & After-School Care"]
    P3 --> P4["Phase 4: Communication, Conferences & Aggregated Child Calendar"]
    P3 --> P5["Phase 5: Tuition, SIX IG 2.4 QR-Bills, camt.054 & Accounting"]
    P4 --> P6["Phase 6: Health Compliance (nDSG/DSV) & OS M365 Integration"]
    P5 --> P6
    P6 --> P7["Phase 7: Chaos Hardening, Hardware Benchmark & 1.0 Release"]
```

### Phase 0 — Monorepo Skeleton, PostgreSQL 18 Foundation & NgGoRPC v2 Transport
- Set up Go 1.27 workspace, Angular 22 Zoneless workspace, `protoc` + `ts-proto` codegen script, and embedded SQL migration runner (~50 lines Go).
- Implement PostgreSQL 18 `domain_events` commit-ordered outbox relay (`FOR UPDATE SKIP LOCKED` stamping `published_seq`), `LISTEN/NOTIFY` wakeup, and native `background_jobs` runner.
- Wire `wsgrpc/v2` mounted on stdlib `http.ServeMux` alongside `/healthz`, `/metrics`, and PostgreSQL-backed `wsgrpc.TicketStore`.
- Wire frontend `provideNgGoRpcMultiTab()`, `resilientStream()`, and Toxiproxy test harness.
- **Exit Gate:** Sub-15 ms live round-trip delta push across two browser tabs; zero skipped sequence numbers under 50 concurrent writers; zero leaked goroutines.

### Phase 1 — In-House Auth (`C:\workspace\lernja` Port), Households & Onboarding (`UJ-01`, `UJ-07.S1`)
- Port and adapt the battle-tested Go packages from `C:\workspace\lernja` (`lernja-identity`, `lernja-gateway`, `lernja-proto/sdk/go`):
  - `__Host-session` (`15m`) + `__Host-refresh` (`7d`) `HttpOnly; Secure; SameSite=Strict; Path=/` cookies (`ReadSessionID` fallback + sharded per-session refresh mutex) and strict `CSP`/`HSTS`/`COOP`/`CORP` headers.
  - Invitation-only account activation (no open signup) + `OR`-bitmask multi-role upsert (`TEACHER | GUARDIAN`).
  - Magic Link login (SHA-256 hashed, 10 min TTL, POST confirmation step safe against corporate mail scanners, max 3/h).
  - Email + `Argon2id` (`m=19456 KiB, t=2, p=1`, `MigrateOnLogin`, semaphore `cap=4`), NAT-safe per-account rate limiting, RFC 6238 TOTP MFA (`AES-256-GCM` at rest), and WebAuthn Passkeys (`auth_passkey_ceremonies` in PG).
  - Server-side PKCE (`S256`) OAuth2 (`auth_oauth_states` in PG) for Google and Microsoft login with verified-email linking.
  - Single-use WebSocket ticket issuance (`POST /auth/ws-ticket`) and instant socket revocation (`CloseConnectionsWhere` code `1008`) on logout/role change.
- Implement PostgreSQL 18 `db.InTenantTx` (`SELECT set_config('app.tenant_id', $1, true)` inside `BEGIN` + `FORCE ROW LEVEL SECURITY`), master data for schools, separated/multi-household guardians, students, temporal `student_enrollments`, Swiss `i18n` (`de-CH`/`fr-CH`/`it-CH`/`en`), and **Day-1 CSV Dry-Run & Bulk Onboarding (`UJ-07.S1`)**.
- **Exit Gate:** All scenarios in `UJ-01` and `UJ-07.S1` pass E2E (including Mailpit Magic Link pre-scanner simulation, SMTP bounce alert, and local OIDC test server).

### Phase 2 — Weekly Half-Day Schedules & 6-Epoch Module Management (`UJ-02`)
- Implement `student_weekly_schedules` (`halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)`, `WITHOUT OVERLAPS`, `PERIOD` FK to `student_enrollments`).
- Implement `schedule_change_requests` approval workflow with atomic `daterange` splitting on effective date and fee-impact preview.
- Implement `epochs` (1–6), `module_catalog`, cycle-free `module_prerequisites` (`WITH RECURSIVE ... CYCLE`), `self_directed_modules` (Eigenmodule), student/parent wish submission, and deterministic fair capacity allocation (Deferred Acceptance).
- **Exit Gate:** All scenarios in `UJ-02` pass E2E with live multi-device UI updates.

### Phase 3 — Atomic Absence Cascade, Meals, School Bus, Care & Substitutions (`UJ-03`, `UJ-07.S2`)
- Implement single-transaction absence submission cascading atomically to classroom attendance, `meal_day_overrides`, `bus_ride_overrides`, and `after_school_bookings`.
- Build Kitchen tablet live view (strict nDSG minimization: name, menu type, allergy/anaphylaxis tags only; deadline vs. billable flag separation).
- Build School Bus mobile live manifest (`(student_id, weekday, direction, valid_period WITHOUT OVERLAPS)` supporting alternating stops for separated parents, check-in/out, and WebCrypto memory-keyed offline cache for rural dead zones).
- Build After-School & Holiday Care (`Hort`/`Ferienbetreuung`) capacity/waitlist management, `authorized_pickup_persons` verification, and **date-bounded Staff Substitutions (`Stellvertretung`, `UJ-07.S2`)**.
- **Exit Gate:** All scenarios in `UJ-03` and `UJ-07.S2` pass E2E, including offline bus check-in sync and post-cutoff billable meal override.

### Phase 4 — Structured Communication, Parent Conferences & Child Calendar (`UJ-04`)
- Implement announcements/letters with structured RSVP/consent forms, read-receipt tracking, 1-click reminder nudges, and dual Portal + SMTP delivery (sanitized of sensitive details).
- Implement structured 1:1 parent-teacher threads with configurable **Quiet Hours** (holding non-urgent messages until teacher work hours while routing active camp/after-school/bus duty emergencies immediately).
- Implement `parent_conference_slots` using GiST exclusion constraints preventing teacher double-booking and per-guardian sibling collisions (supporting separated parents).
- Build the unified live Child Calendar (merging all 8 time sources) and revocable RFC 5545 `/ical/v1/{token}.ics` feed (`SHA-256` token storage, `Europe/Zurich`, privacy-redacted summaries).
- **Exit Gate:** All scenarios in `UJ-04` pass E2E.

### Phase 5 — Tuition Contracts, SIX IG 2.4 Swiss QR-Bill & Accounting (`UJ-05`)
- Implement split-capable `tuition_contracts` (`BIGINT` Rappen minor units, deterministic Swiss 5-Rappen split remainder rule, sibling discounts, installment schedules), formal GeBüV **Credit Notes (`Gutschrift` / `Storno`)**, plus automated billing of variable meal/bus/care/camp lines.
- Implement pure-Go **SIX IG 2.4 Swiss QR-bill** generator (CHF QR-IBAN + 27-digit QRR, Type S structured addresses allowing optional `street`/`building_number` for rural Swiss addresses, vector PDF output).
- Implement pure-Go `encoding/xml` **camt.054 / camt.053** reconciliation (`UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`, partial/installment matching, unmatched queue) with live parent balance updates.
- Implement pure-Go **Bexio** (`auth.bexio.com` OAuth2 REST), **Abacus** (`AbaConnect` XML/ZIP), and **Banana** CSV/TSV exporters, plus 10-year immutable content-addressed archiving (Art. 958f OR / GeBüV).
- **Exit Gate:** All scenarios in `UJ-05` pass E2E and SIX QR-bill validation rules.

### Phase 6 — Health Privacy (nDSG / Art. 4 DSV), Documents & OS Microsoft 365 (`UJ-06`)
- Implement `student_health_profiles` encrypted with `AES-256-GCM` (`AAD = tenant_id || student_id || field`, `key_version`), granular revocable `consents` (including Art. 16 ZGB adolescent co-consent), and 1-click Art. 25 / Art. 28 nDSG data export.
- Implement the **Art. 4 Abs. 5 DSV separated, SHA-256 hash-chained append-only audit log** outside PostgreSQL recording every `READ`, `WRITE`, `EXPORT`, and `DELETE` of sensitive profiles.
- Implement encrypted local/S3 document repository (report cards, contracts, learning reports) with retention labels.
- Implement lean pure-Go REST integration for **Microsoft Graph Education** gated strictly to `school_level >= OS` with active consent (`educationClass` + `PUT /groups/{id}/team`, teacher owner assignment, non-blocking `TEAM_READY` deep links, epoch archival, withdrawal deprovisioning).
- **Exit Gate:** All scenarios in `UJ-06` pass E2E.

### Phase 7 — School Year Rollover (`UJ-07.S3`), Chaos Resilience, Minimal-Hardware Benchmark & v1.0 Release
- Implement the guided **School Year Rollover Wizard (`Schuljahreswechsel`, `UJ-07.S3`)** promoting cohorts (`Primary 6` → `OS 7` consent workflow), graduating `OS 9`, and rolling forward schedules, bus subscriptions, and contracts.
- Full-stack benchmark on a constrained `1 vCPU / 1 GB RAM` Linux VM simulating a 300-student school morning rush (simultaneous absences, bus check-ins, kitchen tablet streams, invoice PDF generation), plus automated backup → wipe → restore drill and `@axe-core/playwright` WCAG 2.2 AA / `eCH-0059 v3` verification.
- Verify 100% coverage on handwritten Go & TypeScript domain/application packages, zero `goroutineleak` / active-subscriber leaks, and security header/CSRF/RLS penetration suite.
