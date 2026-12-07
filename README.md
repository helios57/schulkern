<div align="center">

# Schulkern

### The calm, real-time operating system for Swiss private schools

**One report. Every screen updated. Zero reloads.**<br>
Absences, half-day schedules, epochs, lunch, school bus, after-school care, parent communication,<br>
QR-bills and privacy — one installation per school, a single Go binary on a 1 GB server.<br>
**Use only what you need:** every feature works on its own and connects to the systems you already run.

<br>

![Status](https://img.shields.io/badge/status-design%20complete%20·%20pre--code-8A2BE2?style=flat-square)
![License](https://img.shields.io/badge/license-MIT-2EA44F?style=flat-square)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18-4169E1?style=flat-square&logo=postgresql&logoColor=white)
![Angular](https://img.shields.io/badge/Angular-22%20Zoneless-DD0031?style=flat-square&logo=angular&logoColor=white)
![Hardware](https://img.shields.io/badge/runs%20on-1%20vCPU%20·%201%20GB-F59E0B?style=flat-square)
![Made in Switzerland](https://img.shields.io/badge/made%20for-🇨🇭%20Switzerland-D52B1E?style=flat-square)

[**Why**](#-why-schulkern) · [**What it does**](#-what-it-does) · [**How it works**](#-how-it-works) · [**Numbers**](#-the-numbers-we-hold-ourselves-to) · [**Docs**](#-documentation-map) · [**Roadmap**](#-roadmap)

</div>

---

## ✨ Why Schulkern

It's 07:12 on a Tuesday. Leo has a fever.

Today his mother writes a message to the teacher, a second one to the lunch kitchen, calls the bus driver, and hopes someone tells after-school care. At 08:40 the kitchen still cooks his meal, the bus still waits at the village square, and at 16:00 nobody knows whether he was picked up.

**With Schulkern she taps once.**

```text
07:12:04  Mirjam taps "Leo absent today — illness"
07:12:04  ├─ Teacher's roll call        Leo → Absent (reason visible to teacher only)
07:12:04  ├─ Kitchen tablet             Vegetarian 41 → 40   (no medical details, ever)
07:12:04  ├─ Bus driver manifest        Leo struck from "Dorfplatz" stop
07:12:04  ├─ After-school care roster   Leo → Excused
07:12:04  └─ Family calendar            Tuesday overlaid "Abgemeldet"
                                         one database transaction · instant · no reload
```

And if a child is expected but **doesn't arrive and nobody reported it**, Schulkern alerts every custodial parent within a second and escalates to the front office with the emergency contact list. That is the moment a school app actually matters.

---

## 🧭 What It Does

<table>
<tr>
<td width="50%" valign="top">

**👨‍👩‍👧 For families**
- One-tap absences with a 5-way live cascade
- Child switcher, half-day schedule & change requests
- Epoch module wishes and self-directed projects
- Lunch, bus and after-school care bookings with fair cutoffs
- One calendar per child + private `.ics` feed
- Transparent invoices with Swiss QR-bills, split between separated parents
- Magic link, passkey, password, Google or Microsoft login
- Works for patchwork, shared-custody and info-only parents
- In German, French, Italian and English, per person (UI, emails, invoices)

</td>
<td width="50%" valign="top">

**🧑‍🏫 For teachers**
- 30-second roll call with missing-child alerts
- Structured 1:1 threads protected by **quiet hours**
- Announcements with RSVPs, read receipts and 1-click nudges
- Collision-free parent conference booking
- Learning reports, support plans, *Eigenmodul* mentoring
- Substitutes get exactly the access they need, only while they need it

</td>
</tr>
<tr>
<td valign="top">

**🍲 🚌 🏡 For operations**
- Live kitchen counts with allergen matching, never diagnoses
- Bus manifests that work offline in rural dead zones
- Delay notices only to families on that trip
- After-school care with verified pickup persons and KESB restrictions
- Evacuation headcount, emergency broadcasts, printable fallbacks

</td>
<td valign="top">

**🏛️ For the office, finance & leadership**
- Admissions: inquiry → trial day → waitlist → digital contract
- Tuition tariffs, sibling & income-based discounts, deposits
- SIX QR-bill v2.4, `camt.054` auto-reconciliation, refunds via `pain.001`
- Booking export for Banana and your fiduciary (Bexio/Abacus adapters on demand); 10-year GeBüV archive
- nDSG-grade privacy: encrypted health data, separated audit log, DSAR export
- Microsoft Teams class teams, from lower secondary (OS) only, with consent

</td>
</tr>
</table>

---

## ⚙️ How It Works

Two processes. No brokers, no identity server, no microservices.

```mermaid
flowchart LR
    subgraph Devices["📱 Phones · Tablets · Desktops"]
        P["Parents & OS students"]
        T["Teachers & office<br/>(many tabs, one socket)"]
        O["Paired kitchen, care & bus tablets<br/>(bus works offline)"]
    end

    subgraph Host["🖥️ One small server · 1 vCPU · 1–2 GB"]
        direction TB
        B["<b>schulkern</b><br/>single Go binary<br/>SPA · NgGoRPC v2 · auth · jobs · PDFs"]
        DB[("<b>PostgreSQL 18</b><br/>temporal keys · constraints<br/>outbox · job queue")]
        A[("🔒 separated<br/>audit log")]
        B <--> DB
        B -- "append-only" --> A
    end

    P & T & O <-- "binary Protobuf over<br/>one WebSocket per browser" --> B
```

- **Take only the features you need.** A small core (logins, people, classes, permissions) plus independent features: epoch modules, half-day schedules, absences, lunch, bus, care, safety, communication, finance, admissions. Each works alone; adapters bring rosters in from your existing administration software and send results back out ([ADR-24](docs/DECISIONS.md)).
- **Rules warn, people decide.** Deadlines, capacities and minimums show warnings; staff can override with a reason, and every override is audited ([ADR-23](docs/DECISIONS.md)).
- **The database guards the data.** PostgreSQL 18 `WITHOUT OVERLAPS` keys, temporal foreign keys and exclusion constraints keep periods and bookings consistent, even under race conditions.
- **Every change streams live.** A commit-ordered outbox feeds an in-memory, permission-aware event hub. Clients resume exactly where they left off after a tunnel, a dead zone or a server restart.
- **Write 100 lines instead of importing 50,000.** Auth (ported from our `lernja` platform), QR-bill PDFs, ISO 20022 XML, iCal, Web Push and the Microsoft Graph client are small, auditable, standard-library Go.
- **Zero mocks.** Every test runs against real PostgreSQL, real browsers and real SMTP (Mailpit), including offline and server-restart scenarios.
- **Built entirely by Claude Code, steered by users.** Every green build lands on a test instance with demo data and a screenshot gallery; users click through it and leave feedback with one button ([ADR-25](docs/DECISIONS.md)).
- **Boring on purpose, decided on facts.** 25 architecture decisions in [`DECISIONS.md`](docs/DECISIONS.md), each citing the standards, laws and release notes it rests on (SIX QR-bill v2.4, nDSG/DSV, PostgreSQL 18, Go 1.27, Microsoft Graph).

---

## 📏 The Numbers We Hold Ourselves To

| | Budget | Enforced by |
| :--- | :--- | :--- |
| 🧠 Backend memory | **< 40 MB** idle · **< 250 MB** peak | CI gate + 1 vCPU / 1 GB load test |
| 📦 Binary | **< 25 MB**, static, `CGO_ENABLED=0` | CI gate |
| ⚡ Frontend | **< 100 KB** gzipped initial bundle | CI gate |
| 🔄 Live update | **< 100 ms** p95, DB commit → screen | Per-release benchmark |
| 📱 Smallest screen | **320 px**, 44 px tap targets, WCAG 2.2 AA | `axe-core` on every page |
| 🧪 Tests | **≥ 90 %** coverage on core Go packages · every journey step has an E2E test | CI gate |
| 🔁 Recovery | RPO ≤ 1 h · RTO < 30 min | Weekly automated restore test |
| 🗂️ Specification | **176** requirements · **13** journeys · **164** tested steps · **15** personas · **25** ADRs | Traceability matrix |

---

## 🛡️ Privacy by Construction

Private schools in Switzerland fall directly under the revised Federal Act on Data Protection (nDSG). Schulkern treats this as an architecture constraint, not a checkbox:

- 🔐 **Health, support plans, incidents and medication** are encrypted per field (AES-256-GCM, bound to student + field, so a copied ciphertext cannot be read under another record).
- 📜 **Every access to sensitive data** is written to a hash-chained audit log that the application can append to but never read, change or delete (Art. 4 DSV practice).
- ✂️ **Minimisation at serialization:** the kitchen tablet *cannot* receive a diagnosis, the bus driver sees phone numbers only during the trip, and emails or push notifications never contain absence reasons.
- 🗑️ **Retention is code:** every data category has a deletion date, and expired data is deleted or anonymised nightly.
- 🇨🇭 **Self-hosted in Switzerland,** with no tracking, no third-party captcha and no analytics.

---

## 🗺️ Documentation Map

| Start here | |
| :--- | :--- |
| 🤖 [`AGENTS.md`](AGENTS.md) | Engineering rules and handover for humans and coding agents (`CLAUDE.md` imports it) |
| 🛣️ [`docs/PLAN.md`](docs/PLAN.md) | Phased delivery roadmap with exit gates |
| ⚖️ [`docs/DECISIONS.md`](docs/DECISIONS.md) | 21 fact-based architecture decisions (read before proposing changes) |
| 📖 [`docs/GLOSSARY.md`](docs/GLOSSARY.md) | Swiss school, finance, legal and technical terms |

<details>
<summary><b>🏗️ Architecture</b> (7 documents)</summary>

- [System overview, KISS principles & hardware budget](docs/architecture/OVERVIEW.md)
- [Real-time transport (NgGoRPC v2), outbox & multi-tab sync](docs/architecture/REALTIME-AND-TRANSPORT.md)
- [In-house authentication, authorization model & Swiss compliance](docs/architecture/AUTH-AND-SECURITY.md)
- [PostgreSQL 18 temporal data model, family topologies & retention](docs/architecture/DATA-MODEL.md)
- [Protobuf contracts, money & time primitives, service catalogue](docs/architecture/PROTO-CONTRACTS.md)
- [Frontend, 320 px mobile-first UX, i18n & accessibility](docs/architecture/FRONTEND-AND-UX.md)
- [Operations: install, upgrades, backups, security headers & runbooks](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)

</details>

<details>
<summary><b>📋 Requirements</b> (176 across 13 areas, plus explicit non-goals)</summary>

- [**Index, conventions, definition of done & out-of-scope**](docs/requirements/README.md)
- Customer: [Academics & epochs](docs/requirements/customer/01-core-academics-and-schedules.md) · [Daily operations](docs/requirements/customer/02-daily-operations-meals-bus-care.md) · [Communication & calendar](docs/requirements/customer/03-communication-and-calendar.md) · [Tuition & accounting](docs/requirements/customer/04-tuition-billing-and-accounting.md) · [Governance & privacy](docs/requirements/customer/05-governance-privacy-and-m365.md) · [Admissions & lifecycle](docs/requirements/customer/06-admissions-and-student-lifecycle.md) · [Attendance & safety](docs/requirements/customer/07-attendance-safety-and-emergencies.md)
- Technical: [Runtime & KISS](docs/requirements/technical/01-runtime-hardware-and-kiss.md) · [Transport & frontend](docs/requirements/technical/02-transport-realtime-and-frontend.md) · [Database & jobs](docs/requirements/technical/03-database-jobs-and-storage.md) · [Auth & crypto](docs/requirements/technical/04-auth-crypto-and-compliance.md) · [Testing & quality](docs/requirements/technical/05-testing-quality-and-operations.md) · [Operations](docs/requirements/technical/06-operations-and-lifecycle.md)

</details>

<details>
<summary><b>👥 Personas & 🎬 User Journeys</b> (15 personas, 13 journeys)</summary>

- [Personas `UP-01`–`UP-15` + role × capability matrix](docs/user-profiles/PROFILES.md)
- [Master traceability matrix](docs/user-journeys/00-TRACEABILITY-MATRIX.md)
- [UJ-01 Onboarding, login methods & instant revocation](docs/user-journeys/UJ-01-onboarding-and-auth.md)
- [UJ-02 Half-day schedules, epochs & learning documentation](docs/user-journeys/UJ-02-schedules-and-epochs.md)
- [UJ-03 Absence cascade, kitchen, bus & care](docs/user-journeys/UJ-03-absence-cascade-meals-bus-care.md)
- [UJ-04 Communication, conferences, calendar & notifications](docs/user-journeys/UJ-04-communication-conferences-calendar.md)
- [UJ-05 Split tuition, QR-bills, reconciliation & refunds](docs/user-journeys/UJ-05-tuition-qrbill-and-reconciliation.md)
- [UJ-06 Health consent, audit, M365 & data subject rights](docs/user-journeys/UJ-06-health-privacy-and-os-m365.md)
- [UJ-07 Day-1 import, substitutions & school year rollover](docs/user-journeys/UJ-07-import-substitutions-and-rollover.md)
- [UJ-08 Admissions: inquiry to digital enrollment](docs/user-journeys/UJ-08-admissions-and-enrollment.md)
- [UJ-09 Roll call, missing-child alerts & emergencies](docs/user-journeys/UJ-09-attendance-safety-and-emergencies.md)
- [UJ-10 Family changes, custody & withdrawal](docs/user-journeys/UJ-10-family-changes-custody-and-withdrawal.md)
- [UJ-11 Account security & staff lifecycle](docs/user-journeys/UJ-11-account-security-and-staff-lifecycle.md)
- [UJ-12 Platform operations: install, upgrade, restore, breach](docs/user-journeys/UJ-12-platform-operations.md)
- [UJ-13 Epoch modules alone, adapters to existing systems, test-build feedback](docs/user-journeys/UJ-13-modules-alone-adapters-and-feedback.md)

</details>

---

## 🧱 Repository Layout (Target)

```text
schulkern/
├── proto/              Protobuf contracts — the single source of truth for every message
├── backend/            Go 1.27 module → one static binary
│   ├── cmd/schulkern/      entrypoint + operator CLI (init, backup, restore, rotate-keys)
│   └── internal/
│       ├── auth/  authz/   sessions, magic links, passkeys, TOTP, OAuth2 · central policy
│       ├── rpc/  httpapi/  NgGoRPC v2 wiring & event hub · auth, PDFs, uploads, iCal
│       ├── outbox/         commit-ordered events + PostgreSQL job queue
│       ├── domain/         academics · operations · safety · comm · finance · admissions · compliance · m365
│       ├── pdf/ qrbill/    in-house PDF 1.4 writer · SIX QR-bill
│       ├── iso20022/ ical/ camt / pain.001 · RFC 5545
│       └── audit/ storage/ health-data access log (`audit` schema) · content-addressed blobs
├── frontend/           Angular 22 Zoneless, pure Signals, PWA
├── e2e/                Playwright journeys (UJ-01…UJ-13), incl. offline & restart tests
└── docs/               architecture · requirements · personas · journeys · plan
```

*No application code exists yet. The design is complete, and implementation starts at [Phase 0](docs/PLAN.md).*

---

## 🛣️ Roadmap

| Phase | Delivers | Journeys |
| :---: | :--- | :--- |
| **0** | Walking skeleton, feature switches, test instance with feedback button | UJ-13 (parts) |
| **1** | Minimal core: logins, permissions, people & classes, roster adapter | UJ-01 · UJ-07.S1 · UJ-13 |
| **2** | 🎯 **Epoch modules: wishes, fair allocation, *Eigenmodule* → first test version** | UJ-02 (modules) · UJ-13 |
| **3** | Half-day schedules, learning reports, account self-service | UJ-02 · UJ-11 |
| **4** | Health data, absence cascade, kitchen, bus, care | UJ-03 · UJ-06.S1 · UJ-07.S2 |
| **5** | Roll call, missing-child alerts, emergencies | UJ-09 |
| **6** | Announcements, conferences, calendar, push | UJ-04 |
| **7** | Tuition, QR-bills, reconciliation, accounting exports | UJ-05 |
| **8** | Admissions, family changes, withdrawal | UJ-08 · UJ-10 |
| **9** | Privacy rights, retention, Microsoft 365 | UJ-06 |
| **10** | Rollover, operator tooling, benchmark → **v1.0** | UJ-07.S3–S5 · UJ-12 |

Phases 3–9 are independent features; their order follows the school's priorities.

---

## 🤝 Contributing

Schulkern is specification-driven and built by Claude Code: **if it isn't in a journey, it doesn't get built.** Users steer it through feedback on the test builds. To propose a feature, add a requirement, a journey step (happy path + edge case) and a matrix row; see the [requirements conventions](docs/requirements/README.md). Engineering rules for code live in [`AGENTS.md`](AGENTS.md).

> **Privacy hygiene:** this repository must never contain real school names, domains, IBANs, credentials or personal data. All examples use the fictitious *Freie Schule Aare* and `@example.ch` addresses.

---

<div align="center">

**MIT licensed** · see [LICENSE](LICENSE)<br>
<sub>The repository stays private until the partner school approves open-sourcing.</sub>

</div>
