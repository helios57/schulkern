<div align="center">

# Schulkern

### The calm, real-time operating system for Swiss private schools

**One report. Every screen updated. Zero reloads.**<br>
Epoch modules, half-day schedules, absences, lunch, school bus, after-school care, parent communication,<br>
QR-bills and privacy — one installation per school, a single Go binary on a 1 GB server.<br>
**Use only what you need:** every feature works on its own and connects to the systems you already run.

<br>

![Status](https://img.shields.io/badge/status-phase%201%20·%20core-8A2BE2?style=flat-square)
![License](https://img.shields.io/badge/license-MIT-2EA44F?style=flat-square)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18-4169E1?style=flat-square&logo=postgresql&logoColor=white)
![Angular](https://img.shields.io/badge/Angular-22%20Zoneless-DD0031?style=flat-square&logo=angular&logoColor=white)
![Hardware](https://img.shields.io/badge/runs%20on-1%20vCPU%20·%201%20GB-F59E0B?style=flat-square)
![Made in Switzerland](https://img.shields.io/badge/made%20for-🇨🇭%20Switzerland-D52B1E?style=flat-square)

[**Why**](#-why-schulkern) · [**What it does**](#-what-it-does) · [**How it works**](#-how-it-works) · [**Numbers**](#-the-numbers-we-hold-ourselves-to) · [**Install**](#-installation) · [**Videos**](#-demo-and-videos) · [**Docs**](#-documentation-map) · [**Roadmap**](#-roadmap)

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
- Coaching view: confirm each coachee's epoch plan, approve self modules, enrol on a student's behalf, look back at the plans of every epoch
- Read-only week plan of any student, for every teacher
- Time windows and colour-coded kinds of offering per site and level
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
- Monthly payroll for a small staff: payslips, salary payment file, salary certificates with the tax office barcode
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
- **Decided on facts.** 29 architecture decisions in [`DECISIONS.md`](docs/DECISIONS.md), each citing its sources.

---

## 📏 The Numbers We Hold Ourselves To

| | Budget | Enforced by |
| :--- | :--- | :--- |
| 🧠 Backend memory | **< 40 MB** idle · **< 250 MB** peak | CI gate + 1 vCPU / 1 GB load test |
| 📦 Binary | **< 50 MB**, static, `CGO_ENABLED=0` | CI gate |
| ⚡ Frontend | **≤ 100 KB** gzipped initial bundle (empty shell: 68 KB) | CI gate |
| 🔄 Live update | **< 100 ms** p95, DB commit → screen | Per-release benchmark |
| 📱 Smallest screen | **320 px**, 44 px tap targets, WCAG 2.2 AA | `axe-core` on every page |
| 🧪 Tests | **≥ 90 %** coverage on core Go packages · every journey step has an E2E test | CI gate |
| 🔁 Recovery | RPO ≤ 1 h · RTO < 30 min | Weekly automated restore test |
| 🗂️ Specification | **318** requirements · **19** journeys · **1351** tested steps · **15** personas · **31** ADRs | Traceability matrix |

---

## 🛡️ Privacy by Construction

Private schools in Switzerland fall directly under the revised Federal Act on Data Protection (nDSG). Schulkern treats this as an architecture constraint, not a checkbox:

- 🔐 **Health, support plans, incidents and medication** are encrypted per field (AES-256-GCM, bound to student + field, so a copied ciphertext cannot be read under another record).
- 📜 **Every access to health data** is written to a hash-chained audit log that the application can append to but never change; entries leave it only after two years, and each look at it is an entry too (Art. 4 DSV practice).
- ✂️ **Minimisation at serialization:** the kitchen tablet *cannot* receive a diagnosis, the bus driver sees phone numbers only during the trip, and emails or push notifications never contain absence reasons.
- 🗑️ **Retention is code:** every data category has a deletion date, and expired data is deleted or anonymised nightly.
- 🇨🇭 **Self-hosted in Switzerland or the EU,** with no tracking, no third-party captcha and no analytics.

---

## 📦 Installation

One installation per school: the release image, PostgreSQL 18 and a backup service, started with Docker Compose from [`deploy/compose.production.yaml`](deploy/compose.production.yaml). Details and the reasons behind each step: [`OPERATIONS-AND-DEPLOYMENT`](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md).

**1. Prerequisites**

- A small Linux server (1–2 vCPU, 1–2 GB RAM) in Switzerland or the EU with Docker and the Compose plugin.
- A DNS name for the school, e.g. `school.example.ch`, and a reverse proxy on the host that terminates TLS and forwards to `127.0.0.1:8080` (the app speaks plain HTTP on that one port).
- An SMTP relay and a sender address: sign-in links, notices and alerts go out by email.
- The file `deploy/compose.production.yaml` from this repository and the image reference (`name:tag@sha256:digest`) of the release you install.

**2. The env file** (outside the repository, readable only by the operator)

```sh
SCHULKERN_IMAGE=<image>:<tag>@sha256:<digest>
SCHULKERN_ENV=production
SCHULKERN_BASE_URL=https://school.example.ch
SCHULKERN_FEATURES=epochs                     # empty = core only
POSTGRES_PASSWORD=<random>
SCHULKERN_APP_DB_PASSWORD=<random>
SCHULKERN_FIELD_KEYS=v1:<64 hex characters>   # e.g. v1:$(openssl rand -hex 32); keep an offline copy
SMTP_HOST=smtp.example.ch
SMTP_PORT=587
SMTP_FROM=schule@example.ch
SMTP_USER=<optional>
SMTP_PASSWORD=<optional>
SCHULKERN_OPERATOR_EMAIL=it@example.ch        # backup alerts and restore-test results
# SCHULKERN_PUBLISH=127.0.0.1:8080            # where the app listens on the host (the default)
```

Without `SCHULKERN_FIELD_KEYS` the server refuses to start in production, and without the key the two-factor secrets, the AHV numbers and the health data of a restored backup are unreadable: keep it in a password manager and on paper.

**3. First start**

```sh
docker compose --env-file /etc/schulkern/schulkern.env -f deploy/compose.production.yaml up -d
```

PostgreSQL starts on an internal network without a port on the host; the `bootstrap` service creates the database roles (on every `up`), the app applies its migrations, and the `backup` service begins its hourly runs. The app is ready when `https://school.example.ch/readyz` answers.

**4. The first school admin** (once)

```sh
docker compose --env-file /etc/schulkern/schulkern.env -f deploy/compose.production.yaml \
  run --rm --no-deps app init --school-name "Spiel-Schule" --admin-email admin@example.ch
```

Optional: `--school-short-name`, `--admin-first-name`, `--admin-last-name`, `--admin-locale de-CH|fr-CH|it-CH|en`. The running server emails the sign-in link to that address (the link is never printed); the admin signs in, sets up the second factor and invites everyone else from the app. A second `init` refuses and changes nothing.

**5. Backups and the restore test**

The `backup` service runs `schulkern backup` every hour into the `backups` volume and `schulkern restore-test` every Sunday at 03:00; the server emails the operator when the newest backup is older than 26 hours. Mirror the `backups` volume off-site. By hand:

```sh
compose="docker compose --env-file /etc/schulkern/schulkern.env -f deploy/compose.production.yaml"
$compose exec backup /work/schulkern backup --tag manual
$compose exec backup /work/schulkern restore-test
```

A full restore goes into a new, empty database: check that the backup can be restored (the newest one, or `--backup <name>`, in both commands), stop the app, recreate the database, run bootstrap, restore, start the app. `--by` is your name: the restore is an entry of the access log, and the data protection officer is told.

```sh
$compose exec backup /work/schulkern restore --by "Your name" --check   # go on only when it says that the backup can be restored
$compose stop app
$compose exec postgres psql -U postgres -d postgres -c 'DROP DATABASE schulkern WITH (FORCE)' -c 'CREATE DATABASE schulkern'
$compose run --rm bootstrap
$compose exec backup /work/schulkern restore --by "Your name"
$compose start app
```

**6. A new field key**

When you want to change the key, for example because somebody who knew it leaves: the new key gets the next number and stands first, the old one stays behind it until every value is sealed anew. People keep working.

```sh
# 1. in the env file: SCHULKERN_FIELD_KEYS=v2:<openssl rand -hex 32>,v1:<the key until now>   (and into the offline copy)
$compose up -d app                          # not "restart": that keeps the old environment; go on when /readyz answers
$compose exec app /schulkern rotate-keys    # go on only when the last line says that every value is sealed with v2
# 2. in the env file: SCHULKERN_FIELD_KEYS=v2:<the new key>   (the offline copy keeps v1 as long as you keep backups from before)
$compose up -d app
$compose exec app /schulkern rotate-keys    # says "0 re-encrypted" in every line
```

When it refuses, it changed nothing and says why ([OPERATIONS §5.5](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)).

**7. Updates**

Back up first, then put the new image reference into the env file and start again; bootstrap runs before the app, and the app migrates the database on start. Every migration stays compatible with the previous release, so a rollback is the previous image reference. An older image does not start with a feature it does not know: before going back, take the names it does not know (`learning`, `health`, `logins`, `weekplans`) out of `SCHULKERN_FEATURES`, and add a new name only together with the new image.

```sh
$compose exec backup /work/schulkern backup --tag pre-upgrade
# set SCHULKERN_IMAGE to the new release's name:tag@sha256:digest
$compose up -d
```

`ci/compose-smoke.sh` runs exactly this setup (up, init, backup, restore test, full restore) in CI.

---

## 🎬 Demo and Videos

Every GitHub release comes with how-to videos of the user journeys, recorded from the journey tests themselves, one per journey and language, and with the making-of video. Find them on the [releases page](../../releases), and try the public demo at [schulkern.ch](https://schulkern.ch). Each release lists the journey videos as assets named `UJ-xx-<journey>.<locale>.webm` (for example `UJ-01-onboarding-and-auth.de-CH.webm`), each with a `.vtt` subtitle file of the same name that names the step and the screen. How the project was built, prompt by prompt: [`docs/making-of/`](docs/making-of/README.md).

---

## 🗺️ Documentation Map

| Document | Contents |
| :--- | :--- |
| 🤖 [`AGENTS.md`](AGENTS.md) | Engineering rules for Claude Code sessions (`CLAUDE.md` imports it) |
| 🛣️ [`docs/PLAN.md`](docs/PLAN.md) | Current status and the implementation plan: phases, milestones, the journey steps of every slice, exit checks |
| 📋 [Board](https://github.com/users/helios57/projects/2) | The order of the work: every slice released for building is a story issue (label `slice`) with its acceptance criteria, tests and definition of done; the topmost *Bereit* card is next |
| 🇨🇭 [`docs/STAND.md`](docs/STAND.md) | Plain-language status in German for testers and the school: what works today, what comes next |
| ❓ [Open questions](https://github.com/helios57/schulkern/issues?q=is%3Aissue+is%3Aopen+label%3Afrage) | All open questions as GitHub issues in German (label `frage`), each with a yes-proposal and the default until the answer |
| ⚖️ [`docs/DECISIONS.md`](docs/DECISIONS.md) | 29 fact-based architecture decisions |
| 🎨 [`design/`](design/README.md) | Design system: tokens, components, adjustable theme, all screens of the first version with the journey steps that test them |
| 🏗️ [`docs/architecture/`](docs/architecture/OVERVIEW.md) | Overview, transport, auth, data model, contracts, frontend, operations |
| 📋 [`docs/requirements/`](docs/requirements/README.md) | 325 requirements in 14 areas, conventions, definition of done, non-goals |
| 🎬 [`docs/user-journeys/`](docs/user-journeys/00-TRACEABILITY-MATRIX.md) | 19 journeys with 1378 tested steps (every screen action, also at phone width), traceability matrix |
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
│       ├── domain/         epochs · schedules · learning · health · logins · weekplans · absences · meals · bus · care ·
│       │                   safety · comm · finance · payroll · admissions · m365  (each switchable)
│       └── httpapi/ clock/ crypto/ pdf/ qrbill/ iso20022/ testfx/   shared libraries
├── frontend/           Angular 22 Zoneless, pure Signals, PWA
├── e2e/                Playwright journeys (UJ-01…UJ-19), incl. offline & restart tests
├── deploy/             container image, Docker Compose for a school's server, Kubernetes manifests (kustomize)
├── design/             design system: tokens, components, theme, screens
└── docs/               architecture · requirements · personas · journeys · plan
```

*Current state: [`docs/PLAN.md` → Status](docs/PLAN.md); next step: the topmost *Bereit* card of the [board](https://github.com/users/helios57/projects/2).*

---

## 🛣️ Roadmap

| Phase | Delivers |
| :---: | :--- |
| **0–1** | Walking skeleton, install and backups, test instance with feedback · minimal core: sign-in link and password, then Microsoft and Google, permissions, people, roster import, settings, notifications, personal appearance |
| **2** | 🎯 **Epoch modules: modules created and released by teachers, search and week planner, enrolment with the coach, fair draw where places are limited, self modules, printable lists, completion overview, epoch and year reports as PDF → first test version** |
| **3** | School fees and meals: tuition with QR-bills and bank reconciliation, the childcare cost certificate, lunch billed in advance, staff meals, kitchen view, so the school can retire its old databases |
| **4** | Payroll: monthly salaries of the staff, payslips, salary payments, salary certificates and the AHV annual list, so the school can drop its old staff database too |
| **5–10** | Theme studio, schedules & accounts · health, learning & daily operations · safety · communication · admissions · privacy & M365 |
| **11** | Full import, incident response, benchmark → **v1.0** |

Milestones and exit checks: [`docs/PLAN.md`](docs/PLAN.md); the slices of the current milestone as stories: the [board](https://github.com/users/helios57/projects/2).

---

## 🤝 Contributing

Schulkern is specification-driven and built by Claude Code: **if it isn't in a journey, it doesn't get built.** Users steer it with feedback on the test builds; each item becomes a requirement, a journey step and a matrix row ([conventions](docs/requirements/README.md), [`AGENTS.md`](AGENTS.md)).

> **Privacy hygiene:** this repository must never contain real school names, domains, IBANs, credentials or personal data. All examples use the fictitious *Spiel-Schule* and `@example.ch` addresses; the public demo's personas have fictional role addresses on its own domain. A privacy gate checks every commit ([`AGENTS.md`](AGENTS.md) §9).

---

<div align="center">

**MIT licensed** · see [LICENSE](LICENSE)<br>
<sub>Public since 2026-12-08, with the partner school's approval.</sub>

</div>
