# Technical Requirements — Testing & Quality (`REQ-TECH-QA`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-QA-001` | MUST | **No mocks, no bypasses:** real PostgreSQL 18 (`testdb` clones), `clock.Clock`, Mailpit, local `httptest` servers for OAuth/Graph/Bexio/adapters, real browsers. Forbidden: SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, test-mode flags, `time.Sleep` for timing ([ADR-11](../../DECISIONS.md)). |
| `REQ-TECH-QA-002` | MUST | **Coverage:** `go test -cover` ≥ 90 % for `core/*`, `domain/*`, `auth`, `authz`, `outbox`, `qrbill`, `iso20022`, `finance`; Vitest for frontend stores and services. |
| `REQ-TECH-QA-003` | MUST | **Journey suite:** one Playwright test per `UJ-xx.Sy`/`UJ-xx.Ez`, tagged `@UJ-xx.Sy`; live updates visible within 2 s without reload. |
| `REQ-TECH-QA-004` | MUST | **Offline & restart:** `context.setOffline()` and server restarts verify idempotent sync, in-order replay or `SnapshotRequired`, no duplicate commands; a Go test checks slow-subscriber isolation. |
| `REQ-TECH-QA-005` | MUST | **Leak check:** after each test zero connections, streams and subscribers; goroutines back to baseline. |
| `REQ-TECH-QA-006` | MUST | **Observability:** `/metrics` (Prometheus text) with `wsgrpc` stats, outbox lag, queue depth, audit-chain status. |
| `REQ-TECH-QA-007` | MUST | **A11y & hygiene gates:** `axe-core` without serious/critical issues, no sharp s in `de-CH` bundles, no real PII or secrets in fixtures. |
| `REQ-TECH-QA-008` | MUST | **Authorization matrix test:** every RPC/route × persona (incl. info-only parent, expired substitute, ended trip, paired device) matches `PROFILES.md §3`; a new RPC without a row fails CI. |
| `REQ-TECH-QA-009` | SHOULD | **Release benchmark:** morning rush (300 students, 150 sockets, absences, roll calls, check-ins, 300 QR-bills) on `1 vCPU / 1 GB`, all features on, within `SYS-001` and p95 `< 100 ms` commit → client. |
| `REQ-TECH-QA-010` | MUST | **Time travel:** cutoffs, quiet hours, windows, retention, dunning, notice periods and rollover tested by advancing `clock.Clock` (DST days, `2028-02-29`); concurrency via `testing/synctest`. |
| `REQ-TECH-QA-011` | MUST | **Test builds & feedback:** every green `main` build deploys to a test instance with synthetic data (reset nightly) and publishes journey screenshots (320/1280 px, all locales). Test builds have a *Feedback* button (route, build, locale, viewport, screenshot); `schulkern feedback export` returns Markdown. Production has neither ([ADR-25](../../DECISIONS.md)). |
