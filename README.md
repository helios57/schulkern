<div align="center">

# Schulkern

### The calm, real-time operating system for Swiss private schools

**One report. Every screen updated. Zero reloads.**<br>
Epoch modules, half-day schedules, absences, lunch, school bus, after-school care, parent communication,<br>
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

> **Starts with epoch modules.** The first version does one thing well: teachers create their modules in one short form and release them for an epoch; students find them in a search list or the week planner and build their week, time window by time window, together with their coach. The plan adds up the workload in weekly hours. Module rules ("from grade 8", "only after module XY") and clashes warn but never block: the teacher or coach decides. Where places are limited, a fair and repeatable draw decides. Teachers get their lists, and at the end of the epoch everyone sees which modules were completed. It runs on its own, fed by a roster export from the software the school already uses. Everything below follows feature by feature, in the school's order.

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

And if a child is expected but **doesn't arrive and nobody reported it**, Schulkern alerts every custodial parent live and escalates to the front office with the emergency contact list. That is the moment a school app actually matters.

---

## 🧭 What It Does

<table>
<tr>
<td width="50%" valign="top">

**👨‍👩‍👧 For families**
- One-tap absences with a 5-way live cascade
- Child switcher, half-day schedule & change requests
- Epoch plan: search the released modules or pick them per time window in the week planner, see the workload in weekly hours, propose self modules
- Completion overview per epoch: which modules are done, how many weekly hours count
- Epoch and year reports per child, exportable as PDF
- Lunch, bus and after-school care bookings with fair cutoffs
- One calendar per child + private `.ics` feed
- Transparent invoices with Swiss QR-bills, split between separated parents
- Magic link, passkey, password, Google or Microsoft login
- Works for patchwork, shared-custody and info-only parents
- In German, French, Italian and English, per person (UI, emails, invoices)
- Light, dark, high contrast and larger text, chosen by each person

</td>
<td width="50%" valign="top">

**🧑‍🏫 For teachers**
- 30-second roll call with missing-child alerts
- Structured 1:1 threads protected by **quiet hours**
- Announcements with RSVPs, read receipts and 1-click nudges
- Collision-free parent conference booking
- Own modules: create one in a short form, offer and release it for an epoch, copy it from the last epoch
- Module rules that warn instead of block; the teacher or coach accepts or rejects such an enrolment
- Coaching view: confirm each coachee's epoch plan, approve self modules, enrol on a student's behalf
- Participant lists per module (CSV, PDF) and module completion at the end of the epoch
- Coach statistics per epoch and school year: who is below the target, with every coachee's report as PDF
- Learning reports and support plans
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
- The school's own look: logo, colour, corners and font, changed live by the admin

</td>
</tr>
</table>

---

## ⚙️ How It Works

Two processes (one container each) with TLS in front. No brokers, no identity server, no microservices.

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

- **Take only the features you need.** A small core (logins, people, classes, permissions) plus independent features, starting with epoch modules. Adapters bring rosters in from your existing administration software and send results back out ([ADR-24](docs/DECISIONS.md)).
- **Your school's look.** The admin sets logo, brand colour, corners and font; every screen, email and PDF follows live, and contrast stays readable for any colour. Each person picks light, dark, high contrast and text size ([design](design/README.md), [ADR-26](docs/DECISIONS.md)).
- **Rules warn, people decide.** Deadlines, capacities and minimums show warnings; staff override with a reason, and every override is audited ([ADR-23](docs/DECISIONS.md)).
- **The database guards the data.** PostgreSQL 18 temporal keys, temporal foreign keys and exclusion constraints keep periods and bookings consistent under races.
- **Every change streams live.** A commit-ordered outbox feeds a permission-aware event hub; clients resume exactly where they left off after a dead zone or a restart.
- **Write 100 lines instead of importing 50,000.** Auth (ported from `lernja`), QR-bill PDFs, ISO 20022, iCal, Web Push and the Graph client are small standard-library Go.
- **Zero mocks.** Tests run against real PostgreSQL, real browsers and real SMTP (Mailpit).
- **Built by Claude Code, steered by users.** Every green build lands on a test instance with demo data and a screenshot gallery; users leave feedback with one button ([ADR-25](docs/DECISIONS.md)).
- **Decided on facts.** 27 architecture decisions in [`DECISIONS.md`](docs/DECISIONS.md), each citing its sources.

---

## 📏 The Numbers We Hold Ourselves To

| | Budget | Enforced by |
| :--- | :--- | :--- |
| 🧠 Backend memory | **< 40 MB** idle · **< 250 MB** peak | CI gate + 1 vCPU / 1 GB load test |
| 📦 Binary | **< 25 MB**, static, `CGO_ENABLED=0` | CI gate |
| ⚡ Frontend | **≤ 100 KB** gzipped initial bundle (empty shell: 68 KB) | CI gate |
| 🔄 Live update | **< 100 ms** p95, DB commit → screen | Per-release benchmark |
| 📱 Smallest screen | **320 px**, 44 px tap targets, WCAG 2.2 AA | `axe-core` on every page |
| 🧪 Tests | **≥ 90 %** coverage on core Go packages · every journey step has an E2E test | CI gate |
| 🔁 Recovery | RPO ≤ 1 h · RTO < 30 min | Weekly automated restore test |
| 🗂️ Specification | **186** requirements · **17** journeys · **455** tested steps · **15** personas · **27** ADRs | Traceability matrix |

---

## 🛡️ Privacy by Construction

Private schools in Switzerland fall directly under the revised Federal Act on Data Protection (nDSG). Schulkern treats this as an architecture constraint, not a checkbox:

- 🔐 **Health, support plans, incidents and medication** are encrypted per field (AES-256-GCM, bound to student + field, so a copied ciphertext cannot be read under another record).
- 📜 **Every access to health data** is written to a hash-chained audit log that the application can append to but never read, change or delete (Art. 4 DSV practice).
- ✂️ **Minimisation at serialization:** the kitchen tablet *cannot* receive a diagnosis, the bus driver sees phone numbers only during the trip, and emails or push notifications never contain absence reasons.
- 🗑️ **Retention is code:** every data category has a deletion date, and expired data is deleted or anonymised nightly.
- 🇨🇭 **Self-hosted in Switzerland or the EU,** with no tracking, no third-party captcha and no analytics.

---

## 🗺️ Documentation Map

| Document | Contents |
| :--- | :--- |
| 🤖 [`AGENTS.md`](AGENTS.md) | Engineering rules for Claude Code sessions (`CLAUDE.md` imports it) |
| 🛣️ [`docs/PLAN.md`](docs/PLAN.md) | Current status and the implementation plan: slices with their journey steps, milestones, exit checks |
| ⚖️ [`docs/DECISIONS.md`](docs/DECISIONS.md) | 27 fact-based architecture decisions |
| 🎨 [`design/`](design/README.md) | Design system: tokens, components, adjustable theme, all screens of the first version with the journey steps that test them |
| 🏗️ [`docs/architecture/`](docs/architecture/OVERVIEW.md) | Overview, transport, auth, data model, contracts, frontend, operations |
| 📋 [`docs/requirements/`](docs/requirements/README.md) | 186 requirements in 13 areas, conventions, definition of done, non-goals |
| 🎬 [`docs/user-journeys/`](docs/user-journeys/00-TRACEABILITY-MATRIX.md) | 17 journeys with 455 tested steps (every screen action, also at phone width), traceability matrix |
| 👥 [`docs/user-profiles/PROFILES.md`](docs/user-profiles/PROFILES.md) | 15 personas and the role × capability matrix |
| 📖 [`docs/GLOSSARY.md`](docs/GLOSSARY.md) | Swiss school, finance, legal and technical terms |

---

## 🧱 Repository Layout (Target)

```text
schulkern/
├── proto/              Protobuf contracts — the single source of truth for every message
├── backend/            Go 1.27 module → one static binary
│   ├── cmd/schulkern/      entrypoint + operator CLI (init, backup, restore, demo-seed, feedback)
│   └── internal/
│       ├── core/           auth · authz · people · theme · notifications · outbox & jobs · audit · adapters
│       ├── domain/         epochs · schedules · learning · health · absences · meals · bus · care ·
│       │                   safety · comm · finance · admissions · m365  (each switchable)
│       └── httpapi/ clock/ crypto/ pdf/ qrbill/ iso20022/ testfx/   shared libraries
├── frontend/           Angular 22 Zoneless, pure Signals, PWA
├── e2e/                Playwright journeys (UJ-01…UJ-17), incl. offline & restart tests
├── deploy/             container image and Kubernetes manifests (kustomize)
├── design/             design system: tokens, components, theme, screens
└── docs/               architecture · requirements · personas · journeys · plan
```

*Current state and next step: [`docs/PLAN.md` → Status](docs/PLAN.md).*

---

## 🛣️ Roadmap

| Phase | Delivers |
| :---: | :--- |
| **0–1** | Walking skeleton, install and backups, test instance with feedback · minimal core: logins, permissions, people, roster import, settings, notifications, personal appearance |
| **2** | 🎯 **Epoch modules: modules created and released by teachers, search and week planner, enrolment with the coach, fair draw where places are limited, self modules, printable lists, completion overview, epoch and year reports as PDF → first test version** |
| **3–9** | Schedules & accounts · health, learning & daily operations · safety · communication · finance · admissions · privacy & M365, in the school's order |
| **10** | Full import, rollover, incident response, benchmark → **v1.0** |

Slices, milestones and exit checks: [`docs/PLAN.md`](docs/PLAN.md).

---

## 🤝 Contributing

Schulkern is specification-driven and built by Claude Code: **if it isn't in a journey, it doesn't get built.** Users steer it with feedback on the test builds; each item becomes a requirement, a journey step and a matrix row ([conventions](docs/requirements/README.md), [`AGENTS.md`](AGENTS.md)).

> **Privacy hygiene:** this repository must never contain real school names, domains, IBANs, credentials or personal data. All examples use the fictitious *Spiel-Schule* and `@example.ch` addresses.

---

<div align="center">

**MIT licensed** · see [LICENSE](LICENSE)<br>
<sub>The repository stays private until the partner school approves open-sourcing.</sub>

</div>
