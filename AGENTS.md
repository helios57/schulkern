---
description: Authoritative architecture, KISS dependency rules, invariants, and zero-mock testing rules for Schulkern agents.
---

# AGENTS.md — Schulkern Engineering & Agent Handover Guide

Read this file completely before planning or writing code in this repository.

---

## 1. Current Repository Status & Next Step

- **Status:** Architecture, separated Customer & Technical Requirements, User Profiles (`UP-01`–`UP-10`), and executable User Journeys (`UJ-01`–`UJ-06`) are complete. **Zero application code exists yet.**
- **Where to Start:** Follow the vertical-slice roadmap in [docs/PLAN.md](docs/PLAN.md), starting with **Phase 0** (Monorepo skeleton, PostgreSQL 18 embedded migrations, commit-ordered outbox + job runner, and `NgGoRPC v2.0.0` + `net/http` sidecar foundation).
- **Important Handover Note for Phase 1 (Auth):** Before implementing `backend/internal/auth`, ask the user for access/path to their **`lernja`** repository so we port and adapt their proven Go authentication & OAuth2/PKCE implementation directly instead of reinventing it from scratch.

---

## 2. Core Philosophy: Radical KISS & Minimal Hardware

Schulkern is a self-hosted real-time operating system for Swiss private schools that **must run fast and reliably on minimal hardware (`1 vCPU / 1–2 GB RAM`)**:

1. **Two OS Processes Only:** One static Go 1.27+ binary (`CGO_ENABLED=0`, `< 25 MB`, `< 40 MB` idle RSS, serving embedded Angular 22 assets via `embed.FS`) + one PostgreSQL 18 instance + local filesystem storage.
2. **Forbidden Infrastructure & Libraries (Zero Bloat):**
   - **NO external brokers or sidecars:** No Redis, Kafka, NATS, RabbitMQ, MinIO, or Envoy.
   - **NO external Identity Providers or auth frameworks:** No Keycloak, Authentik, ZITADEL, `coreos/go-oidc`, or `pquerna/otp`.
   - **NO heavy Go/TS frameworks or SDKs:** No `riverqueue/river`, Chi/Gin/Echo (use Go 1.22+ stdlib `http.ServeMux`), `goose`/`golang-migrate` (use ~55-line `embed.FS` + `pg_advisory_lock` runner), `msgraph-sdk-go` (use ~150-line `net/http` REST client), `cel-go`/`expr-lang` (use typed Go policy structs), `go-ical`, headless Chrome / `wkhtmltopdf` (use ~350-line pure-Go PDF 1.4 vector writer for Swiss QR-bills), `@ngrx/signals`, or Angular Material/PrimeNG.
   - **Rule of Thumb:** If stdlib Go (`net/http`, `crypto/*`, `encoding/xml`, `encoding/json`, `net/smtp`, `log/slog`, `embed`) or native Angular 22 Signals solves a task in ≤ 250 clear lines, write and test it directly.
3. **Allowed Runtime Dependencies:**
   - **Backend (`backend/go.mod`):** `github.com/helios57/NgGoRPC/wsgrpc/v2` (`v2.0.0+`), `github.com/jackc/pgx/v5`, and `golang.org/x/crypto` (strictly for `argon2.IDKey`).
   - **Frontend (`frontend/package.json`):** `@angular/core`, `@angular/common`, `@angular/router`, `@angular/forms` (Angular 22 Zoneless + Signal Forms), `nggorpc` (`v2.0.0+` — including `nggorpc/signals` and `nggorpc/multi-tab`), `rxjs` (`>= 7.4`), and `ts-proto` generated wire types (`< 100 KB` gzipped initial bundle).

---

## 3. Non-Negotiable Technical & Domain Invariants

Do not introduce regressions on any of these design decisions (detailed in `docs/architecture/`):

### Transport & Real-Time (`NgGoRPC v2.0.0`)
- **Go Module Path:** Always import `github.com/helios57/NgGoRPC/wsgrpc/v2` (never v1 `.../wsgrpc`). Mount `srv.HandleWebSocket` on the shared stdlib `http.ServeMux` alongside the HTTP sidecar (`/auth/*`, QR-PDF downloads, `camt.054` uploads, `/ical/v1/*`, `/healthz`, `/metrics`).
- **Hardened Server Options:** Configure exact `AllowedOrigins` (`scheme://host[:port]`), `MaxSendQueueBytes: 4 << 20`, `MaxRecvQueueBytes: 4 << 20`, `StreamWindowBytes: 64 << 10`, `WriteTimeout: 30s`, `SlowConsumerPolicy: wsgrpc.SlowConsumerResetStream`, and `EnableCompression: false`.
- **PostgreSQL `wsgrpc.TicketStore`:** Implement `wsgrpc.TicketStore` against PostgreSQL (`DELETE FROM auth_ws_tickets WHERE ticket_hash = $1 AND expires_at > now() RETURNING ...`) — single-use 256-bit tickets (`30s` TTL). On logout or role change, discard unused tickets and call `srv.CloseConnectionsWhere(..., 1008, "session revoked")`.
- **Zoneless Frontend & Multi-Tab:** Run Angular 22 with `provideZonelessChangeDetection()` (no `zone.js`), `provideNgGoRpcMultiTab()`, `rpcSignal()` / `injectConnection()`, and `transport.resilientStream()` passing `{ lastSeenPubSeq }`.
- **Graceful Shutdown:** Call **both** `wsgrpcSrv.Shutdown(ctx)` and `httpSrv.Shutdown(ctx)` on `SIGTERM`/`SIGINT`.

### Lossless Outbox & Native Job Queue
- **Never query `domain_events` by raw `IDENTITY` sequence** (`WHERE seq > last_seen_seq` silently drops events when concurrent transactions commit out of order).
- Business transactions insert `domain_events` with `published_seq = NULL` + `SELECT pg_notify('outbox_wakeup', '')`. A single-leader Go outbox relay (`pg_try_advisory_lock` on a dedicated non-pooled `pgx.Conn`) claims committed rows with `FOR UPDATE SKIP LOCKED` and stamps `published_seq = nextval('domain_events_pub_seq')` in strict commit-visibility order.
- Background jobs (`background_jobs` table) use an in-house ~100-line `FOR UPDATE SKIP LOCKED` + `LISTEN/NOTIFY` worker with idempotency keys and exponential backoff.

### PostgreSQL 18 Schema & Family Modeling
- **Row-Level Security:** Enable `ENABLE ROW LEVEL SECURITY` and `FORCE ROW LEVEL SECURITY` (`tenant_id = current_setting('app.tenant_id')::uuid` via `SET LOCAL`) on every tenant-scoped table.
- **Temporal Constraints:** Enable `btree_gist`. Use half-open `daterange` (`[start, end)`) with `WITHOUT OVERLAPS` keys and `DEFERRABLE INITIALLY DEFERRED` `PERIOD` foreign keys (`NO ACTION`) referencing `student_enrollments`. On mid-year student withdrawal, truncate future child periods before shortening `student_enrollments.active_period` in the same `pgx.Tx`.
- **Bitmask Constraint:** Store weekly half-days strictly as `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)` (PostgreSQL `bit_count()` does not accept `smallint`).
- **Soft-Cancellable Bookings:** Because `WITHOUT OVERLAPS` does not support `WHERE` clauses, use `EXCLUDE USING gist (... WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')` on `parent_conference_bookings` (both `teacher_id` and attending `guardian_id`) and `after_school_bookings`.
- **Separated / Patchwork Families:** Never assume 1 nuclear family = 1 address = 1 debtor. Support separate `households`/`guardians`, weekday-specific `bus_subscriptions` (`PRIMARY KEY (tenant_id, student_id, weekday, direction, valid_period WITHOUT OVERLAPS)`), and split percentage `tuition_contract_shares` across distinct `billing_accounts`.

### Swiss Payments (SIX IG 2.4), Privacy (nDSG / DSV) & OS M365
- **SIX IG 2.4 Swiss QR-Bill:** `CHF` uses `QR-IBAN` + 27-digit `QRR`; `EUR` uses regular `IBAN` + `SCOR`. Type S structured addresses require `postal_code`, `town`, and `country_code` `NOT NULL`, while **`street` and `building_number` MUST remain nullable** to support valid Swiss rural/hamlet (*Hofnamen*) and *Postfach* addresses without house numbers. Deduplicate `camt.054` `<TxDtls>` entries via `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`. Retain financial vouchers unalterably for **10 years** (Art. 958f OR / GeBüV).
- **Sensitive Health Data (Art. 5 lit. c nDSG & Art. 4 Abs. 5 DSV):** Encrypt `student_health_profiles` in Go with `AES-256-GCM` binding **`AAD = tenant_id || ":" || student_id || ":" || field_name`** + `key_version`. Log every `READ`, `CREATE`, `UPDATE`, `DELETE`, and `EXPORT` of sensitive health data to a **system-separated, SHA-256 hash-chained append-only audit sink outside PostgreSQL** (`>= 1 year` retention).
- **Operational Data Minimization:** Never include medical notes or absence reasons in SMTP emails, `.ics` feeds, kitchen payloads, or bus payloads. Encrypt offline bus manifests in IndexedDB with a non-extractable in-memory WebCrypto key destroyed at route completion or `1008` revocation. Exempt active *Hort*, *Schulbus*, and *Klassenlager* duty channels from classroom teacher Quiet Hours.
- **OS Microsoft 365 Sync:** Gate strictly on `school_level >= 'OS'` + active consent. Team-enable `educationClass` groups via `PUT /groups/{id}/team` (do not duplicate groups via `POST /teams`), and transition to `TEAM_READY` without blocking on app-only OneNote Class Notebook initialization.

---

## 4. Zero-Mock Testing & 100% Coverage Rules

1. **Zero Mocks:** Never write SQL mocks, fake repositories, or mocked WebSocket clients. Use real PostgreSQL 18 template clones (`pgtestdb` + Testcontainers), Mailpit, local `httptest` OAuth2/JWKS/Graph servers, Vitest browser mode in headless Chromium (`@vitest/browser-playwright`), Playwright E2E, and Toxiproxy chaos injection.
2. **100% Handwritten Coverage:** Merge Go unit + E2E coverage (`go build -cover` + `GOCOVERDIR` + `go tool covdata`) and Frontend Vitest + Playwright V8 coverage (`monocart-coverage-reports`). Maintain 100% coverage on handwritten packages.
3. **Traceable E2E Specs:** Tag every Playwright test with its Journey & Step ID from [docs/user-journeys/00-TRACEABILITY-MATRIX.md](docs/user-journeys/00-TRACEABILITY-MATRIX.md) (e.g., `@UJ-03.S1`, `@UJ-05.E1`).
4. **Dual Leak Check on Teardown:** Assert both empty `pprof.Lookup("goroutineleak")` **and** `wsgrpcSrv.Stats().ActiveConnections == 0 && ActiveStreams == 0 && eventHub.ActiveSubscribers() == 0` (catching GC-reachable hub leaks that `goroutineleak` ignores).

---

## 5. Quick Reference Map

- **Roadmap:** [docs/PLAN.md](docs/PLAN.md)
- **Architecture:** [OVERVIEW.md](docs/architecture/OVERVIEW.md) | [REALTIME-AND-TRANSPORT.md](docs/architecture/REALTIME-AND-TRANSPORT.md) | [AUTH-AND-SECURITY.md](docs/architecture/AUTH-AND-SECURITY.md) | [DATA-MODEL.md](docs/architecture/DATA-MODEL.md)
- **Customer Requirements (`REQ-CUST-*`):** [docs/requirements/customer/](docs/requirements/customer/)
- **Technical Requirements (`REQ-TECH-*`):** [docs/requirements/technical/](docs/requirements/technical/)
- **Personas (`UP-01`–`UP-10`):** [docs/user-profiles/PROFILES.md](docs/user-profiles/PROFILES.md)
- **User Journeys & Matrix (`UJ-01`–`UJ-06`):** [docs/user-journeys/00-TRACEABILITY-MATRIX.md](docs/user-journeys/00-TRACEABILITY-MATRIX.md)
