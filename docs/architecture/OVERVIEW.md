# System Overview

Schulkern is a self-hosted school operating system for **one Swiss private school per installation** ([ADR-02](../DECISIONS.md)). It runs as two processes ([ADR-01](../DECISIONS.md)):

1. **`schulkern`:** a static Go 1.27 binary. It serves the embedded Angular 22 SPA, NgGoRPC v2 over WebSocket, a small `net/http` surface (auth, downloads, uploads, iCal, inquiry form), the outbox relay and background jobs (email, PDFs, M365, retention, backups, watchdog).
2. **PostgreSQL 18:** data, temporal invariants, sessions, tickets, events, jobs and the `audit` schema.

```mermaid
flowchart LR
    subgraph Clients
        P["Parents & OS students<br/>(phone PWA)"]
        S["Staff<br/>(multi-tab, one socket)"]
        D["Paired tablets<br/>(kitchen · care · bus)"]
        C["Calendar apps (.ics)"]
    end
    subgraph Host["1–2 vCPU · 1–2 GB"]
        B["schulkern (Go)<br/>SPA · RPC · HTTP · jobs · PDF"]
        DB[("PostgreSQL 18<br/>data · events · jobs · audit schema")]
        F[("blob directory")]
    end
    P & S & D <-- "WebSocket (Protobuf)" --> B
    C -- "HTTPS GET" --> B
    B <--> DB
    B --> F
```

## Budget (300 students, 150 live devices)

| Resource | Budget | How |
| :--- | :--- | :--- |
| Go RSS | `< 40 MB` idle, `< 250 MB` peak, `GOMEMLIMIT ≈ 225MiB` | No ORM or reflection-heavy frameworks; bounded queues; streaming I/O |
| PostgreSQL | 256–512 MB (`shared_buffers = 256MB`) | Compact schema, `uuidv7()` keys, daily housekeeping |
| Binary | `< 25 MB` | No cloud SDKs |
| Initial bundle | `< 100 KB` gz (measured in CI) | Zoneless, signals, own CSS, lazy role areas |
| Live update | p95 `< 100 ms` commit → client (release benchmark) | `LISTEN/NOTIFY` → EventHub → WebSocket frame → signal |

## Dependencies

The allowed runtime dependencies are the exhaustive list in [AGENTS.md §4](../../AGENTS.md). Everything else is the standard library or small in-house code:

| Need | Solution |
| :--- | :--- |
| Routing, CSRF | `http.ServeMux` + `http.CrossOriginProtection` ([ADR-03](../DECISIONS.md)) |
| Migrations | ~55-line `embed.FS` runner with `pg_advisory_lock` |
| Jobs & events | `background_jobs` / `domain_events` + `FOR UPDATE SKIP LOCKED` |
| Auth | Port of `lernja` ([ADR-10](../DECISIONS.md)) |
| PDF + QR | In-house PDF 1.4 writer; QR encoder ported from `rsc.io/qr` ([ADR-14](../DECISIONS.md)) |
| camt / pain / iCal / CSV | `encoding/xml`, `encoding/csv`, ~80-line RFC 5545 writer |
| Microsoft Graph | ~150-line `net/http` client ([ADR-17](../DECISIONS.md)) |
| Web Push | stdlib `crypto/ecdh` + `crypto/hkdf` ([ADR-12](../DECISIONS.md)) |
| Backups | `pg_dump` + `age` CLI invoked by `schulkern backup` ([ADR-20](../DECISIONS.md)) |

## Bounded Contexts (Go packages under `internal/domain/`)

`core` (school, people, enrollments, import) · `academics` (schedules, epochs, modules) · `operations` (absences, meals, bus, care, substitutions) · `safety` (roll call, alerts, emergencies, incidents) · `comm` (announcements, threads, conferences, calendar, notifications) · `finance` (contracts, invoices, QR-bills, reconciliation, exports) · `admissions` · `compliance` (health, consents, documents, retention, DSAR, audit) · `m365`.
