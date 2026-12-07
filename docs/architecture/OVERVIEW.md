# System Overview

Schulkern is a self-hosted school operating system for **one Swiss private school per installation** ([ADR-02](../DECISIONS.md)): a small core plus features that each work alone ([ADR-24](../DECISIONS.md)). Two own processes, shipped as containers, with TLS terminating in front ([ADR-01, ADR-20](../DECISIONS.md)):

1. **`schulkern`:** a static Go 1.27 binary serving the embedded Angular 22 SPA, NgGoRPC v2 over WebSocket, a small `net/http` surface (auth, downloads, uploads, iCal, theme), the outbox relay and in-process jobs.
2. **PostgreSQL 18:** data, temporal invariants, sessions, tickets, events, jobs and the `audit` schema.

## Core, Features, Adapters ([ADR-24](../DECISIONS.md))

| Layer | Go packages | Contents |
| :--- | :--- | :--- |
| Core (always on) | `internal/core/...` | Auth, `authz`, people, classes, enrollments, rooms, diet/allergen tags, settings and school theme, notifications (email, preferences, push), iCal feeds, consents, documents, audit, retention/DSAR, outbox, jobs, PDF, i18n, adapters, override requests, billable lines, rollover |
| Features (switchable) | `internal/domain/<feature>` | `epochs` (first) · `schedules` · `learning` · `health` · `absences` · `meals` · `bus` · `care` · `safety` · `comm` (announcements, threads, conferences) · `finance` · `admissions` · `m365` |
| Adapters | `internal/core/adapters/<system>` | `RosterSource`, `ExportSink`, `BillingSink`; v1: CSV (upload, later a scheduled HTTPS fetch) + iCal |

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

**Each feature registers itself** at startup only if listed in `SCHULKERN_FEATURES`: its RPC services, HTTP routes, jobs, fact handlers and interface implementations. A disabled feature costs no memory, goroutines or bundle bytes; its RPCs answer `UNIMPLEMENTED`. Features never import each other. They meet only through core:

| Need | Mechanism in core | Default when the owning feature is off |
| :--- | :--- | :--- |
| Read another feature's answer | Go interfaces `Presence` (half-days attended), `FeePreview`, `CalendarSource` | all half-days attended; no fee line; no entries |
| Take part in a core operation (withdrawal, rollover, import, acceptance) | `Lifecycle{Preview,Apply}(tx)` | not called |
| React atomically to a fact (absence → meals, bus, care) | fact handlers `func(ctx, tx, ev)` run in the source transaction ([REALTIME §2](REALTIME-AND-TRANSPORT.md)) | not called |
| Hand over money or a request | core tables `billable_lines`, `override_requests` | lines go to the `BillingSink` CSV |

Data-maintenance hooks (period truncation, retention, DSAR, key rotation) of every feature always run, enabled or not, so no data is stranded.

## Phase 0–2 Footprint (Core + `epochs`)

The first test version ([PLAN](../PLAN.md)):

- **Phase 0:** skeleton, feature registry, `schulkern init`, invitation + magic link + session + WS ticket, the outbox and event stream, job runner, the container image and `deploy/k8s/` manifests, backup/restore, CI, the test instance with `FeedbackService`, design tokens and `/theme.css`.
- **Phase 1:** TOTP for staff, Microsoft/Google login, `authz`, people/classes/enrollments from the CSV `RosterSource` (upload), admin audit trail, email notifications, iCal, school theme and personal appearance, `recover-admin`.
- **Phase 2:** the `time_windows` setting and the `epochs` tables ([DATA-MODEL §4](DATA-MODEL.md)) and `epochs.v1` ([PROTO-CONTRACTS](PROTO-CONTRACTS.md)), participant lists as CSV and A4 PDF (the PDF writer arrives here), epoch and year reports as PDF, teacher authoring (*Meine Module*), the *Epoch plan* (week planner and search list) and *My week* views on one week grid.

There is no allocation solver ([ADR-27](../DECISIONS.md)): students enrol directly, and the only computation is a seeded draw per oversubscribed limited offering at window close (≤ 500 students × ≤ 100 offerings, milliseconds, in-process Go).

## Budget (300 Students, 150 Live Devices, All Features)

| Resource | Budget | How |
| :--- | :--- | :--- |
| Go RSS | `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB` | No ORM; streaming I/O; disabled features not started; send/receive queues `512 << 10` per socket (≤ 75 MB if all 150 stall) |
| PostgreSQL | 256–512 MB (`shared_buffers = 256MB`) | Compact schema, `uuidv7()` keys |
| TLS in front | outside the budget on the cluster (shared ingress); ≈ 40 MB for Caddy on an own VM | The app serves plain HTTP on one port |
| Binary | `< 25 MB` | No cloud SDKs |
| Initial bundle | `< 100 KB` gz (CI) | Zoneless, signals, own CSS; each feature and role area is a lazy chunk; the event envelope keeps feature messages out of the shell |
| Live update | p95 `< 100 ms` commit → client (release benchmark) | `LISTEN/NOTIFY` → EventHub → WebSocket frame → signal |

## Small In-House Code Instead of Libraries

Allowed runtime dependencies: [AGENTS.md §4](../../AGENTS.md) (exhaustive).

| Need | Solution |
| :--- | :--- |
| Routing, CSRF | `http.ServeMux` + `http.CrossOriginProtection` ([ADR-03](../DECISIONS.md)) |
| Migrations | ~55-line `embed.FS` runner with `pg_advisory_lock` |
| Jobs & events | `background_jobs` / `domain_events` + `FOR UPDATE SKIP LOCKED` |
| Auth | Port of `lernja` ([ADR-10](../DECISIONS.md)); Microsoft ID tokens checked with the stdlib |
| PDF + QR | In-house PDF 1.4 writer; QR encoder ported from `rsc.io/qr` ([ADR-14](../DECISIONS.md)) |
| camt / pain / iCal / CSV | `encoding/xml`, `encoding/csv`, ~80-line RFC 5545 writer |
| Theme | `/theme.css` generated from `school_settings.theme` ([FRONTEND §3](FRONTEND-AND-UX.md)) |
| i18n | Signal-based service with lazy JSON dictionaries; Go catalogs for emails and PDFs |
| Microsoft Graph | ~150-line `net/http` client ([ADR-17](../DECISIONS.md)) |
| Web Push | `crypto/ecdh` + `crypto/hkdf` ([ADR-12](../DECISIONS.md)) |
| Backups | `pg_dump` via `schulkern backup` into the backup volume; the cluster mirrors it off-site ([ADR-20](../DECISIONS.md)) |
