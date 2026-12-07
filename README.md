# Schulkern

**Self-hosted, real-time school management platform for Swiss private schools — engineered for minimal hardware with Go 1.27, PostgreSQL 18, Angular 22 Zoneless, and NgGoRPC v2.**

---

## Core Engineering Philosophy (KISS)

1. **Minimal Hardware First:** Runs comfortably on a **1 vCPU / 1–2 GB RAM** VPS or school mini-PC (`< 64 MB` idle RAM for the Go backend, single PostgreSQL 18 instance, local disk storage).
2. **Single Static Binary + Single Database:** One Go 1.27 binary serves the embedded Angular 22 SPA, the `NgGoRPC v2.0.0` real-time multiplexed RPC endpoint, the `net/http` sidecar (auth, PDF downloads, XML uploads, iCal feeds), and background workers. **No Redis, no Kafka, no external IdP containers, no MinIO, no Envoy.**
3. **Own the Critical Path (Zero Bloat):** Whenever a capability takes 50–250 lines of clean, auditable standard-library Go or TypeScript, we write and test it directly instead of importing heavy third-party frameworks:
   - **Authentication & OAuth2/OIDC** written in-house in Go (proven `lernja` pattern: server-side sessions, Magic Links, Argon2id, RFC 6238 TOTP, WebAuthn Passkeys, Google & Microsoft OAuth2 + PKCE).
   - **Routing, Migrations, Outbox, Job Queue, SMTP, iCal, Swiss QR-Bill PDF, camt.054 XML, and M365 Graph REST** implemented directly on Go's standard library.
   - **Frontend State & UI** built directly on native Angular 22 Signals + `nggorpc/signals` + `nggorpc/multi-tab` + semantic HTML/CSS (no NgRx or heavy UI component framework required).
4. **Real-Time Without Reload:** Every state change (e.g., a parent reporting a child absent) commits atomically in PostgreSQL 18 and streams live to affected parents, teachers, kitchen tablets, and bus manifests via `NgGoRPC v2.0.0`.
5. **100% Verified Use Cases (Zero Mocks):** Every customer requirement maps to explicit User Profiles (`UP-*`) and User Journeys (`UJ-*`) verified end-to-end against real PostgreSQL 18, Chromium, and Toxiproxy fault injection.

---

## Target Monorepo Layout

*(Design phase active — no application code generated yet.)*

```text
schulkern/
├── proto/                      # Single source of truth: Protobuf v3 service & message contracts
├── backend/                    # Go 1.27 module (single binary)
│   ├── cmd/schulkern/          # Entrypoint, CLI flags/env, graceful shutdown
│   ├── internal/
│   │   ├── auth/               # Custom session, Magic Link, Argon2id, TOTP, Passkey & OAuth2/PKCE engine (lernja port)
│   │   ├── rpc/                # wsgrpc/v2 server wiring, PG TicketStore, interceptors, RBAC EventHub
│   │   ├── httpapi/            # stdlib net/http sidecar (/auth/*, QR-PDF, camt.054, iCal, health/metrics)
│   │   ├── outbox/             # Commit-ordered domain_events relay + FOR UPDATE SKIP LOCKED job runner
│   │   ├── domain/             # Bounded contexts: core, academics, schedule, meals, bus, care, comm, finance, health, m365
│   │   ├── qrbill/             # Pure-Go SIX IG 2.4 Swiss QR-bill payload, QRR checksum & vector PDF generator
│   │   ├── iso20022/           # Pure-Go stdlib encoding/xml camt.054 / camt.053 & AbaConnect adapters
│   │   ├── ical/               # Pure-Go RFC 5545 calendar feed builder (Europe/Zurich)
│   │   ├── audit/              # Tamper-evident hash-chained append-only audit sink (Art. 4 Abs. 5 DSV)
│   │   └── storage/            # Content-addressed local filesystem blob store (+ optional pure-HTTP S3 WORM backup)
│   └── migrations/             # Embedded sequential SQL migrations for PostgreSQL 18
├── frontend/                   # Angular 22 Zoneless workspace (pure Signals + nggorpc v2.0.0)
│   └── src/app/
│       ├── core/               # Auth, nggorpc client/multi-tab setup, live-sync router, offline encrypted bus cache
│       ├── features/           # Portal views: parent, student-os, teacher, kitchen, bus, care, finance, admin
│       └── generated/          # ts-proto generated TypeScript types & service descriptors
├── e2e/                        # Playwright E2E + Toxiproxy network chaos tests mapped 1:1 to UJ-01..UJ-07
├── docs/                       # Architecture, separated requirements, user profiles & testable user journeys
└── LICENSE                     # MIT License
```

---

## Documentation Index

### Architecture & Roadmap
- [Agent Handover & Engineering Rules (`AGENTS.md`)](AGENTS.md)
- [Implementation Roadmap & Plan](docs/PLAN.md)
- [System Architecture, KISS Principles & Hardware Budget](docs/architecture/OVERVIEW.md)
- [Real-Time Transport (`NgGoRPC v2.0.0`), Outbox & Multi-Tab Sync](docs/architecture/REALTIME-AND-TRANSPORT.md)
- [In-House Authentication (`lernja` Pattern), Security & Swiss nDSG/DSV Compliance](docs/architecture/AUTH-AND-SECURITY.md)
- [PostgreSQL 18 Temporal Data Model, Split-Family Billing & Audit Sink](docs/architecture/DATA-MODEL.md)
- [Protobuf Contracts, `BYTEA` Discipline & Domain Primitives](docs/architecture/PROTO-CONTRACTS.md)
- [Frontend Architecture, `320 px` Mobile-First UX, Swiss `i18n` & Accessibility](docs/architecture/FRONTEND-AND-UX.md)
- [Production Operations, Deployment, Security Headers & Runbooks](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)

### Separated Requirements
- **Customer Requirements (`REQ-CUST-*`):**
  - [01 — Core Academics, 6 Epochs & Weekly Schedules](docs/requirements/customer/01-core-academics-and-schedules.md)
  - [02 — Daily Operations: Absence Cascade, Meals, School Bus & Care](docs/requirements/customer/02-daily-operations-meals-bus-care.md)
  - [03 — Communication ("Klapp, but better"), Conferences & Child Calendar](docs/requirements/customer/03-communication-and-calendar.md)
  - [04 — Tuition Contracts, Swiss QR-Bill (SIX IG 2.4) & Accounting](docs/requirements/customer/04-tuition-billing-and-accounting.md)
  - [05 — Governance, Health Privacy (nDSG) & OS Microsoft 365 Sync](docs/requirements/customer/05-governance-privacy-and-m365.md)
- **Technical Requirements (`REQ-TECH-*`):**
  - [01 — Minimal Hardware Budget, Runtime Efficiency & Zero-Bloat Policy](docs/requirements/technical/01-runtime-hardware-and-kiss.md)
  - [02 — Real-Time Transport (`NgGoRPC v2.0.0`) & Zoneless Frontend](docs/requirements/technical/02-transport-realtime-and-frontend.md)
  - [03 — PostgreSQL 18 Invariants, Outbox Relay, Native Job Queue & Storage](docs/requirements/technical/03-database-jobs-and-storage.md)
  - [04 — In-House Auth/OAuth2, Cryptography & Art. 4 DSV Separation](docs/requirements/technical/04-auth-crypto-and-compliance.md)
  - [05 — Zero-Mock 100% Test Coverage, Chaos Resilience & Operations](docs/requirements/technical/05-testing-quality-and-operations.md)

### User Profiles & Testable User Journeys
- [User Profiles & Personas (`UP-01` – `UP-10`)](docs/user-profiles/PROFILES.md)
- [Master Traceability Matrix (`UP` ↔ `REQ` ↔ `UJ` ↔ Test Suites)](docs/user-journeys/00-TRACEABILITY-MATRIX.md)
- [UJ-01 — Invite Onboarding, Multi-Method Login & Instant Session Revocation](docs/user-journeys/UJ-01-onboarding-and-auth.md)
- [UJ-02 — Weekly Half-Day Schedule Change & Fair Epoch Module Allocation](docs/user-journeys/UJ-02-schedules-and-epochs.md)
- [UJ-03 — Atomic Absence Cascade across Classroom, Kitchen, Bus & Care](docs/user-journeys/UJ-03-absence-cascade-meals-bus-care.md)
- [UJ-04 — Announcements, Quiet-Hours Messaging, Conferences & iCal Sync](docs/user-journeys/UJ-04-communication-conferences-calendar.md)
- [UJ-05 — Split-Household Tuition, SIX IG 2.4 QR-Billing & camt.054 Reconciliation](docs/user-journeys/UJ-05-tuition-qrbill-and-reconciliation.md)
- [UJ-06 — nDSG Health Consent, Tamper-Evident Audit Log & OS M365 Lifecycle](docs/user-journeys/UJ-06-health-privacy-and-os-m365.md)
- [UJ-07 — Day-1 CSV Onboarding, Staff Substitutions (`Stellvertretung`) & School Year Rollover](docs/user-journeys/UJ-07-import-substitutions-and-rollover.md)

### Archive
- [Initial Domain & Architecture Research Draft (DE)](docs/archive/Architekturkonzept%20Schweizer%20Privatschul-Plattform.md)

---

## License & Pre-Open-Source Note

Licensed under the [MIT License](LICENSE). *(Repository visibility remains private pending school approval for open-source publication; never commit real school names, real domains, or real student/parent PII.)*

