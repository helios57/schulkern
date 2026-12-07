# Technical Requirements: Zero-Mock 100% Test Coverage, Chaos Resilience & Operations

Each requirement carries a unique identifier (`REQ-TECH-QA-*`).

---

| ID | Priority | Technical Requirement & Verification Criteria |
| :--- | :--- | :--- |
| `REQ-TECH-QA-001` | MUST | **Zero-Mock Infrastructure Testing:** Database, auth, SMTP, and network tests MUST NEVER use SQL mocks, fake repositories, or mocked WebSocket transports. Go tests run against isolated PostgreSQL 18 template clones (`pgtestdb` + Testcontainers), Mailpit for SMTP assertions, local HTTP OAuth2/JWKS test servers, and real Chromium browsers. |
| `REQ-TECH-QA-002` | MUST | **100% Handwritten Code Coverage Gate (Unit + E2E Merged):** Go backend binaries in E2E run instrumented with `go build -cover` + `GOCOVERDIR` and merge with `go test -cover` via `go tool covdata`. Frontend Vitest browser-mode (`@vitest/browser-playwright`) V8 coverage merges with Playwright E2E coverage (`monocart-coverage-reports`). All handwritten domain, auth, outbox, billing, and UI store packages MUST achieve **100% line/statement coverage** (generated `protoc`/`sqlc` files validated via contract/schema tests). |
| `REQ-TECH-QA-003` | MUST | **1:1 User Journey E2E Suite (`UJ-01` – `UJ-06`):** Every documented User Journey step and edge/error case in `docs/user-journeys/` MUST have a corresponding automated Playwright E2E spec tagged with its Journey and Step ID (`@UJ-03.S2`, `@UJ-05.E1`), asserting live multi-context DOM updates without page reloads. |
| `REQ-TECH-QA-004` | MUST | **Toxiproxy Network Chaos & Resync Verification:** Automated chaos tests MUST inject TCP resets, high latency/jitter, sliced frames, and downstream bandwidth throttling between Chromium/Go clients and `schulkern`, verifying bounded memory, `SlowConsumerResetStream` behavior, and zero-loss `resilientStream` catch-up. |
| `REQ-TECH-QA-005` | MUST | **Goroutine, Stream & Subscriber Leak Gate:** Every integration, chaos, and E2E test teardown MUST verify **both** Go 1.27's `runtime/pprof` `goroutineleak` profile (for GC-unreachable leaks) **and** zero residual gauges (`wsgrpcSrv.Stats().ActiveConnections == 0`, `ActiveStreams == 0`, `eventHub.ActiveSubscribers() == 0`) to catch GC-reachable hub leaks. |
| `REQ-TECH-QA-006` | MUST | **Observability & Simple Backup/Restore:** `/metrics` MUST expose Prometheus counters/gauges (including all 15 `wsgrpc` `ServerStats` metrics, outbox lag, job queue depth, and audit sink health) without enabling verbose debug logs. Single-command backup (`pg_dump -Fc` + content-addressed blob/audit rsync) and restore MUST be tested automatically in CI. |
