# System Architecture, KISS Principles & Hardware Budget

## 1. Architectural Vision

**Schulkern** is a single-binary, self-hosted operating system for Swiss private schools. Instead of stitching together microservices, message brokers, external identity servers, and heavy frontend state frameworks, Schulkern runs as **two OS processes** on minimal commodity hardware:

1. **`schulkern` (Go 1.27 static binary, `CGO_ENABLED=0`)** — embeds the compiled Angular 22 Zoneless frontend, serves multiplexed bidirectional gRPC over WebSockets (`NgGoRPC v2.0.0`), exposes a lean `net/http` sidecar for browser-native HTTP flows, and runs in-process commit-ordered outbox & background job loops.
2. **`postgres` (PostgreSQL 18)** — enforces temporal, relational, and tenant invariants directly in the schema (`WITHOUT OVERLAPS`, `PERIOD` foreign keys, `FORCE ROW LEVEL SECURITY`) and backs sessions, WebSocket tickets, outbox events, and background jobs.

```mermaid
flowchart LR
    subgraph Clients["Browsers & Tablets (Zero Reload)"]
        Parent["Parent / OS Student UI\n(Angular 22 Zoneless + Signals)"]
        Staff["Teacher / Admin / Finance UI\n(Multi-Tab Shared Socket)"]
        Ops["Kitchen & Bus Tablets\n(PWA + Encrypted Trip Cache)"]
        CalApp["Apple / Google / Outlook\n(iCal Polling)"]
    end

    subgraph Host["Minimal Host (1–2 vCPU, 1–2 GB RAM)"]
        subgraph GoBin["schulkern (Single Go 1.27 Binary)"]
            Static["Embedded SPA Assets\n(embed.FS)"]
            WS["NgGoRPC v2.0.0 Server\n(wsgrpc/v2, WebSocket)"]
            HTTP["stdlib net/http Sidecar\n(/auth/*, QR-PDF, camt.054, iCal)"]
            Auth["In-House Auth Engine\n(lernja port: Session/Magic/TOTP/Passkey/OAuth2)"]
            Hub["RBAC EventHub & Outbox Relay"]
            Jobs["Native Job Worker\n(SMTP, Billing, M365 REST)"]
        end

        PG[("PostgreSQL 18\nTemporal Keys + RLS +\nOutbox + Jobs + Tickets")]
        Blobs[("Local Content-Addressed\nBlob Store (GeBüV 10y)")]
        Audit[("audit schema · hash-chained\nseparate DB role (Art. 4 DSV)")]
    end

    Parent <-->|"WSS Multiplex"| WS
    Staff <-->|"1 WS via Web Locks Leader"| WS
    Ops <-->|"WSS + Resilient Stream"| WS
    Parent & Staff -->|"HTTPS (/auth, PDF, XML)"| HTTP
    CalApp -->|"HTTPS GET .ics"| HTTP

    WS & HTTP --> Auth
    WS <--> Hub
    Hub <-->|"LISTEN/NOTIFY + SKIP LOCKED"| PG
    Jobs <-->|"FOR UPDATE SKIP LOCKED"| PG
    HTTP & WS <--> PG
    HTTP & Jobs --> Blobs
    WS & HTTP -->|"append-only function"| Audit
```

---

## 2. Minimal Hardware & Efficiency Budget

Schulkern must run reliably on an entry-level Swiss VPS, a school NAS VM, or a fanless mini-PC (e.g., 1–2 vCPU, 1–2 GB RAM, 20 GB SSD) for a school of up to 500 students:

| Resource | Target Budget (300 Students, 150 Concurrent Sockets) | How We Achieve It |
| :--- | :--- | :--- |
| **Go Process Idle RAM** | **< 40 MB RSS** | Single binary, no JVM/Python, no ORM reflection, bounded `wsgrpc/v2` queues. |
| **Go Process Peak RAM** | **< 250 MB RSS** | `MaxSendQueueBytes` / `MaxRecvQueueBytes` tuned per connection; streaming XML/PDF writing without buffering multi-MB blobs in heap; `provideNgGoRpcMultiTab` limits sockets to 1 per browser origin. |
| **PostgreSQL 18 RAM** | **256–512 MB** (`shared_buffers = 256MB`) | Compact normalized schema, GiST/B-tree indexes, `uuidv7()` sequential locality reducing B-tree page splits, periodic pruning of old ephemeral sessions/tickets. |
| **Go Binary Size** | **< 25 MB** stripped | Zero bloated cloud SDKs (no `msgraph-sdk-go`, no AWS SDK, no OIDC/IdP frameworks). |
| **Initial Frontend Bundle** | **< 100 KB** gzipped | Angular 22 Zoneless (no `zone.js`), pure Signals (no NgRx), custom semantic CSS (no Angular Material/PrimeNG), lazy-loaded role routes. |
| **Live Event Latency** | **< 100 ms p95** commit → client (per-release benchmark); E2E tests allow 2 s ([D-10](../DECISIONS.md)) | Direct `pgx` `LISTEN/NOTIFY` wakeup → in-memory RBAC `EventHub` → binary Protobuf frame over open WebSocket → Signal write. |

---

## 3. Strict Dependency Diet ("Write 100 Lines Instead of Importing 50,000")

Every external package increases supply-chain risk, compile time, binary size, and breaking-upgrade churn. Our rule: **if standard library Go (`net/http`, `crypto/*`, `encoding/xml`, `encoding/json`, `embed`, `log/slog`, `net/smtp`) solves it in under ~250 clear lines, we write it ourselves.**

### Allowed Runtime Dependencies

| Layer | Allowed Package | Why It Earns Its Place |
| :--- | :--- | :--- |
| **Backend** | `github.com/helios57/NgGoRPC/wsgrpc/v2` | First-party gRPC-over-WebSocket multiplexing, flow control, ticket auth, and metrics (transitively uses `google.golang.org/grpc`, `google.golang.org/protobuf` and `coder/websocket`). |
| **Backend** | `github.com/jackc/pgx/v5` | Best-in-class pure-Go PostgreSQL wire driver supporting `LISTEN/NOTIFY`, `daterange`/`tstzrange`, `COPY`, and `pgxpool`. |
| **Backend** | `golang.org/x/crypto`, `golang.org/x/oauth2`, `github.com/go-webauthn/webauthn` | Vetted packages ported directly with our `lernja` auth implementation (`C:\workspace\lernja\lernja-identity`): `argon2.IDKey` (`m=19MiB, t=2, p=1`), OAuth2 + PKCE token exchange, and W3C WebAuthn Passkey COSE/CBOR verification. |
| **Frontend** | `@angular/core`, `@angular/common`, `@angular/router`, `@angular/forms` | Core Angular 22 Zoneless framework & Signal Forms. |
| **Frontend** | `nggorpc` (`v2.0.0`), `rxjs`, `@bufbuild/protobuf` / `ts-proto` wire runtime | First-party RPC client, Signal helpers (`nggorpc/signals`), and multi-tab sharing (`nggorpc/multi-tab`). |

### Explicitly Rejected Dependencies & Their Lean In-House Replacements

| Rejected Dependency / Tool | Why Rejected | Lean In-House Replacement |
| :--- | :--- | :--- |
| **Keycloak / Authentik / ZITADEL** | Require JVM/Python/Redis/extra DBs, complex upgrades, brittle magic-link/invite flows. | `internal/auth` ported from **`lernja`**: sessions, Magic Links, Argon2id, TOTP, Passkeys, OAuth2/PKCE in ~600 lines of pure Go + PostgreSQL. |
| **Redis / Kafka / NATS** | Extra daemon, operational failure modes, unnecessary RAM. | PostgreSQL 18 `auth_ws_tickets`, `domain_events` outbox, and `LISTEN/NOTIFY` + in-process Go `EventHub`. |
| **`riverqueue/river` / Asynq** | Heavy external queue machinery for low-volume school jobs. | `internal/outbox/jobs.go` (~100 lines): `background_jobs` table + `FOR UPDATE SKIP LOCKED` + exponential retry + `LISTEN/NOTIFY`. |
| **Chi / Gin / Echo** | Redundant since Go 1.22+. | Go stdlib `http.ServeMux` (`POST /auth/ws-ticket`, `GET /ical/v1/{token}`). |
| **`goose` / `golang-migrate`** | Extra CLI/deps for sequential SQL files. | `internal/db/migrate.go` (~55 lines): `embed.FS` + `pg_advisory_lock` + transactional execution. |
| **`msgraph-sdk-go`** | Adds ~50+ MB of generated Kiota code for 6 REST calls. | `internal/domain/m365/graph_client.go` (~150 lines): `net/http` + client-credentials token cache + `Retry-After` backoff. |
| **`cel-go` / `expr-lang`** | Scripting VMs obscure business logic and hurt debuggability. | Typed Protobuf policy messages (`SchoolPolicy`) stored as `BYTEA` (`ADR-LJ-015`) and evaluated by pure Go functions. |
| **`go-ical` / `golang-ical`** | Trivial text format. | `internal/ical` (~80 lines): RFC 5545 writer with CRLF folding and `Europe/Zurich` `VTIMEZONE`. |
| **Headless Chrome / wkhtmltopdf** | Massive RAM spike (300+ MB) and security surface for PDFs. | `internal/qrbill` (~350 lines): pure-Go PDF 1.4 vector writer + QR matrix (Helvetica is built into PDF 1.4 and mandated by SIX QR-bill!). |
| **`@ngrx/signals` / Angular Material** | Extra abstraction layers and CSS bundle bloat. | Plain `@Injectable` Signal stores + `rpcSignal()` + clean custom CSS tokens (`< 15 KB` CSS). |
