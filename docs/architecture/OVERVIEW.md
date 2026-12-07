# System Overview

Schulkern is a self-hosted school operating system for **one Swiss private school per installation** ([ADR-02](../DECISIONS.md)): a small core plus features that each work alone ([ADR-24](../DECISIONS.md)). Two processes ([ADR-01](../DECISIONS.md)):

1. **`schulkern`:** a static Go 1.27 binary serving the embedded Angular 22 SPA, NgGoRPC v2 over WebSocket, a small `net/http` surface (auth, downloads, uploads, iCal), the outbox relay and in-process jobs.
2. **PostgreSQL 18:** data, temporal invariants, sessions, tickets, events, jobs and the `audit` schema.

## Core, Features, Adapters ([ADR-24](../DECISIONS.md))

| Layer | Go packages | Contents |
| :--- | :--- | :--- |
| Core (always on) | `internal/core/...` | Auth, `authz`, people, classes, enrollments, diet/allergen tags, settings, calendar, consents, documents, audit, retention/DSAR, outbox, jobs, email, PDF, i18n, adapters, rollover |
| Features (switchable) | `internal/domain/<feature>` | `epochs` (first) · `schedules` · `learning` · `health` · `absences` · `meals` · `bus` · `care` · `safety` · `comm` · `finance` · `admissions` · `m365` |
| Adapters | `internal/core/adapters/<system>` | `RosterSource`, `ExportSink`, `BillingSink`; v1: CSV (upload or scheduled HTTPS fetch) + iCal |

```mermaid
flowchart LR
    Ext["Existing systems<br/>(admin software, M365, accounting)"] <-- "adapters" --> Core
    subgraph B["schulkern (one binary)"]
        Core["Core"]
        E["epochs"] & A["absences"] & M["meals"] & X["… other features"]
    end
    U["Browsers & paired tablets"] <-- "WebSocket (Protobuf)" --> B
    E & A & M & X -- "import only" --> Core
    A -. "domain event (if meals enabled)" .-> M
    B <--> DB[("PostgreSQL 18")]
```

**Each feature registers itself** at startup only if listed in `SCHULKERN_FEATURES`: its RPC services, HTTP routes, jobs and event consumers. A disabled feature costs no memory, goroutines or bundle bytes; its RPCs answer `UNIMPLEMENTED`. Features never import each other; cross-feature effects are domain events handled only by enabled receivers.

## Phase 0–2 Footprint (Core + `epochs`)

What the first test version runs: auth (magic link, Microsoft/Google, passkeys/TOTP for staff), `authz`, people/classes/enrollments from the CSV `RosterSource`, the outbox and event stream, the job runner (email, roster sync, exports), the `epochs` tables (§3 of [DATA-MODEL](DATA-MODEL.md)) and `epochs.v1` ([PROTO-CONTRACTS](PROTO-CONTRACTS.md)). The allocation run is in-process Go (seeded Deferred Acceptance over ≤ 500 students × ≤ 30 modules: milliseconds, no solver library).

## Budget (300 Students, 150 Live Devices, All Features)

| Resource | Budget | How |
| :--- | :--- | :--- |
| Go RSS | `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB` | No ORM; bounded queues; streaming I/O; disabled features not started |
| PostgreSQL | 256–512 MB (`shared_buffers = 256MB`) | Compact schema, `uuidv7()` keys |
| Binary | `< 25 MB` | No cloud SDKs |
| Initial bundle | `< 100 KB` gz (CI) | Zoneless, signals, own CSS; each feature and role area is a lazy chunk |
| Live update | p95 `< 100 ms` commit → client (release benchmark) | `LISTEN/NOTIFY` → EventHub → WebSocket frame → signal |

## Small In-House Code Instead of Libraries

Allowed runtime dependencies: [AGENTS.md §4](../../AGENTS.md) (exhaustive).

| Need | Solution |
| :--- | :--- |
| Routing, CSRF | `http.ServeMux` + `http.CrossOriginProtection` ([ADR-03](../DECISIONS.md)) |
| Migrations | ~55-line `embed.FS` runner with `pg_advisory_lock` |
| Jobs & events | `background_jobs` / `domain_events` + `FOR UPDATE SKIP LOCKED` |
| Auth | Port of `lernja` ([ADR-10](../DECISIONS.md)) |
| PDF + QR | In-house PDF 1.4 writer; QR encoder ported from `rsc.io/qr` ([ADR-14](../DECISIONS.md)) |
| camt / pain / iCal / CSV | `encoding/xml`, `encoding/csv`, ~80-line RFC 5545 writer |
| Microsoft Graph | ~150-line `net/http` client ([ADR-17](../DECISIONS.md)) |
| Web Push | `crypto/ecdh` + `crypto/hkdf` ([ADR-12](../DECISIONS.md)) |
| Backups | `pg_dump` + `age` via `schulkern backup` ([ADR-20](../DECISIONS.md)) |
