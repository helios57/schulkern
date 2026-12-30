# System Overview

Schulkern is a self-hosted school operating system for **one Swiss private school per installation** ([ADR-02](../DECISIONS.md)): a small core plus features that each work alone ([ADR-24](../DECISIONS.md)). Two own processes, shipped as containers, with TLS terminating in front ([ADR-01, ADR-20](../DECISIONS.md)):

1. **`schulkern`:** a static Go 1.27 binary serving the embedded Angular 22 SPA, NgGoRPC v2 over WebSocket, a small `net/http` surface (auth, downloads, uploads, iCal, theme, the JSON API with personal keys of [API-AND-MCP](API-AND-MCP.md)), the outbox relay and in-process jobs.
2. **PostgreSQL 18:** data, temporal invariants, sessions, tickets, events, jobs and the `audit` schema.

## Core, Features, Adapters ([ADR-24](../DECISIONS.md))

| Layer | Go packages | Contents |
| :--- | :--- | :--- |
| Core (always on) | `internal/core/...` | Auth, `authz`, people, classes, enrollments, rooms, diet/allergen tags, settings and school theme, notifications (the list, email, preferences, push), iCal feeds, consents, documents, audit, retention/DSAR, outbox, jobs, PDF, i18n, adapters, override requests, billable lines, the preparation and release of the next school year ([SCHOOL-YEAR](SCHOOL-YEAR.md)) |
| Features (switchable) | `internal/domain/<feature>` | `epochs` (first) · `schedules` · `learning` · `health` · `logins` (the children's logins for external services) · `weekplans` (the personal tasks of a child for a week) · `absences` · `meals` · `safety` · `comm` (announcements, threads, conferences) · `finance` · `admissions` · `m365` |
| Adapters | `internal/core/adapters/<system>` | `RosterSource`, `ExportSink`, `BillingSink`; v1: CSV (upload) + iCal |

```mermaid
flowchart LR
    Ext["Existing systems<br/>(admin software, M365, accounting)"] <-- "adapters" --> Core
    subgraph B["schulkern (one binary)"]
        Core["Core"]
        E["epochs"] & A["absences"] & M["meals"] & X["… other features"]
    end
    U["Browsers & paired tablets"] <-- "WebSocket (Protobuf)" --> B
    E & A & M & X -- "import only" --> Core
    Core -. "fact handler, same transaction (if meals enabled)" .-> M
    B <--> DB[("PostgreSQL 18")]
```

**Each feature registers itself** at startup only if listed in `SCHULKERN_FEATURES`: its RPC services, HTTP routes, jobs, fact handlers and interface implementations. A disabled feature costs no memory, goroutines or bundle bytes; its RPCs answer `UNIMPLEMENTED` before authorization, for everyone. A feature's services are named `schulkern.<feature>.*` and its job, notice and import kinds `<feature>.*` (`internal/core/feature` refuses the start otherwise). Features never import each other, core never imports a feature, and only the composition roots (`internal/app`, `internal/seed`, `cmd`, `tools`) import features; the `import-graph` gate checks this. They meet only through core:

| Need | Mechanism in core | Default when the owning feature is off |
| :--- | :--- | :--- |
| Read another feature's answer | Go interfaces `Presence` (`core/presence`: who attends when, who is away from when to when and since when the school knows it, from the sources of the enabled features, and what an absence means for them before it is saved; the only place that decides whether a child is expected), `Effects` (what a change of the half-days touches, given every week from its first day on: one line per feature in the reader's language; the fee of `FeePreview`, meals, modules) and `Terms` (the next start of an epoch), all three in `internal/core/halfdays` (implemented by `schedules`; by every feature that a change touches, `epochs` and `meals`; by `epochs`), `CalendarSource`, `OfferingTexts` (what students attended in a school year and what was written about it, and the way back for a year summary, [YEAR-REPORT §3](YEAR-REPORT.md)), `YearReportFields` (whose year summary a report template takes over; implemented by `learning`), `PlanFacts` (the enrolment card of the dashboard, a student's plan with her target (band or individual target) on the person page, the follow-up of a coach move), `Follower` (what a feature does in the transaction that approves changed half-days), `duty.Absences`, `duty.Substitutions`, `duty.Teaching` (who is on duty, who is at school today) and `duty.Lessons` (who stands in for a lesson of a day), `people.Teaching` (who teaches whom), `WeekPlans` (who has the week plans in her menu), `Goals` (what a child set herself for the epoch) | all half-days attended; no line; no epoch known; no entries; no texts, so no such blocks in the year report; no card, no plan row, nothing to follow |
| Take part in a core operation (withdrawal, import, acceptance) | `Lifecycle{Preview,Apply}(tx)` | not called |
| Prepare its part of the next school year and write it at the release | `NextYear{Prepared,Save,Open,Release,Reset}(tx)` ([SCHOOL-YEAR §6](SCHOOL-YEAR.md)); every enabled feature implements it or declares that it keeps nothing per year | not asked; what it prepared stays |
| Hear that a child who waited for her year is enrolled | `StudentEnrolled(tx)` ([SCHOOL-YEAR §6](SCHOOL-YEAR.md)) | not called |
| Hand over what a staff member who leaves holds (her offerings and modules) | `people.Lifecycle{Units,HandOver}(tx)`, one savepoint per unit | not called |
| React atomically to a fact (absence → meals) | fact handlers `func(ctx, tx, ev)` run in the source transaction ([REALTIME §2](REALTIME-AND-TRANSPORT.md)) | not called |
| Hand over money or a request | core tables `billable_lines`, `override_requests` | lines go to the `BillingSink` CSV |

Data-maintenance hooks (period truncation, retention, DSAR, key rotation) of every feature always run, enabled or not, so no data is stranded: `feature.Feature` carries `Maintain` (every night) and `Sealed` (the columns `schulkern rotate-keys` re-encrypts).

## First Version (Core + `epochs`)

The first test version is the core plus `epochs`; what is built in which slice is in [PLAN](../PLAN.md) only. It starts with a walking skeleton that proves the whole chain with a real test: browser → Angular → NgGoRPC over WebSocket → Go → PostgreSQL → outbox → live update in a second browser.

There is no allocation solver ([ADR-27](../DECISIONS.md)): students enrol directly, and the only computation is a seeded draw per oversubscribed limited offering at window close (≤ 500 students × ≤ 100 offerings, milliseconds, in-process Go).

## Budget (300 Students, 150 Live Devices, All Features)

| Resource | Budget | How |
| :--- | :--- | :--- |
| Go RSS | `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB` | No ORM; streaming I/O; disabled features not started; what a start runs of a larger package (constructors, `With…`/`On…`, topics and renderers, the maintenance of the night) stands together in its `assembly.go`, because the linker keeps the functions in the order of the files and the kernel maps the program in pieces of 64 KB: in one file they cost one piece, spread over the package one each; send and receive queues `512 << 10` each per socket (≤ 150 MiB if all 150 sockets stall in both directions), frames ≤ `256 << 10` |
| PostgreSQL | 256–512 MB (`shared_buffers = 256MB`) | Compact schema, `uuidv7()` keys |
| TLS in front | outside the budget on the cluster (shared ingress); ≈ 40 MB for Caddy on an own VM | The app serves plain HTTP on one port |
| Binary | `< 60 MB` (owner, 2026-12-26) | No cloud SDKs; `wsgrpc` links `google.golang.org/grpc` |
| Initial bundle | `≤ 102 400` bytes gz and `≤ 92 160` bytes with Brotli, a start page in at most 3 waves, enforced in CI (`REQ-TECH-SYS-004`); empty shell in K1: `69 224` bytes gz | Zoneless, signals, own CSS; each feature and role area is a lazy chunk; the event envelope keeps feature messages out of the shell |
| Live update | p95 `< 100 ms` commit → client (release benchmark) | `LISTEN/NOTIFY` → EventHub → WebSocket frame → signal |

## Small In-House Code Instead of Libraries

Allowed runtime dependencies: [AGENTS.md §4](../../AGENTS.md) (exhaustive).

| Need | Solution |
| :--- | :--- |
| Routing, CSRF | `http.ServeMux` + `http.CrossOriginProtection` ([ADR-03](../DECISIONS.md)) |
| Migrations | small `embed.FS` runner with `pg_advisory_lock`, stored checksums and a per-file "no transaction" marker ([AGENTS.md §10](../../AGENTS.md)) |
| Jobs & events | `background_jobs` / `domain_events` + `FOR UPDATE SKIP LOCKED` |
| Auth | Port of `lernja` ([ADR-10](../DECISIONS.md)); TOTP, ID-token verification, the Argon2 semaphore and the PostgreSQL ticket store are own code on the stdlib |
| PDF + QR | In-house PDF 1.4 writer with compressed pages (one answer holds 240 KB; the school logo takes at most 64 KB of it; golden files hold the pages uncompressed, `internal/pdf/pdftest`); QR encoder ported from `rsc.io/qr` into `internal/qr` ([ADR-14](../DECISIONS.md)), first used for the TOTP set-up code (server-rendered SVG) |
| camt / pain / iCal / CSV | `encoding/xml`, `encoding/csv`, ~80-line RFC 5545 writer |
| Theme | `/theme.css` generated from `school_settings.theme` ([FRONTEND §3](FRONTEND-AND-UX.md)) |
| i18n | Signal-based service with lazy JSON dictionaries; Go catalogs for emails, PDFs and notification texts (each feature registers a renderer, so the shell's notification list loads no feature code) |
| Microsoft Graph | ~150-line `net/http` client ([ADR-17](../DECISIONS.md)) |
| Web Push | `crypto/ecdh` + `crypto/hkdf` ([ADR-12](../DECISIONS.md)) |
| Backups | `pg_dump` via `schulkern backup` into the backup volume (job pod: the binary copied into the PostgreSQL image's container, [OPERATIONS §5](OPERATIONS-AND-DEPLOYMENT.md)); the cluster mirrors it off-site ([ADR-20](../DECISIONS.md)) |
