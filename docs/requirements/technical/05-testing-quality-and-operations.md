# Technical Requirements — Testing & Quality (`REQ-TECH-QA`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-QA-001` | MUST | **No mocks, no bypasses:** real PostgreSQL 18 via `testdb` template clones, `clock.Clock`, Mailpit, local `httptest` servers for OAuth/Graph/Bexio, and real browsers. Forbidden: SQL mocks, fake transports, `ForceLogin`, `SkipMFA`, test-mode flags, `time.Sleep` for timing ([ADR-11](../../DECISIONS.md)). |
| `REQ-TECH-QA-002` | MUST | **Coverage:** `go test -cover` ≥ 90 % for `domain/*`, `auth`, `authz`, `outbox`, `qrbill`, `iso20022`, `finance`. Frontend stores and services have Vitest tests. |
| `REQ-TECH-QA-003` | MUST | **Journey suite:** each `UJ-xx.Sy`/`UJ-xx.Ez` has exactly one Playwright test tagged `@UJ-xx.Sy`. Live updates are asserted as visible within 2 s, with no reload. |
| `REQ-TECH-QA-004` | MUST | **Offline & restart:** `context.setOffline()` and server restarts verify idempotent sync, in-order replay or `SnapshotRequired`, and no duplicate commands. A Go test verifies slow-subscriber isolation. |
| `REQ-TECH-QA-005` | MUST | **Leak check:** after each test, zero active connections, streams and subscribers, and goroutines back to baseline (Go 1.27's goroutine-leak profile is used when available). |
| `REQ-TECH-QA-006` | MUST | **Observability:** `/metrics` (Prometheus text) exposes the `wsgrpc` stats, outbox lag, queue depth and audit-chain status. A restore test runs in CI. |
| `REQ-TECH-QA-007` | MUST | **A11y & hygiene gates:** `axe-core` (no serious/critical issues), no `ß` in `de-CH` bundles, and a scan for real PII or secrets in fixtures. |
| `REQ-TECH-QA-008` | MUST | **Authorization matrix test:** every RPC/route × every persona (incl. info-only parent, expired substitute, ended trip, paired device) matches `PROFILES.md §3`. A new RPC without a row fails CI. |
| `REQ-TECH-QA-009` | SHOULD | **Release benchmark:** a morning-rush script (300 students, 150 sockets, absences, roll calls, check-ins, 300 QR-bills) on `1 vCPU / 1 GB` stays within `SYS-001` and p95 `< 100 ms` commit → client. |
| `REQ-TECH-QA-010` | MUST | **Time travel:** cutoffs, quiet hours, windows, retention, dunning, notice periods and rollover are tested by advancing `clock.Clock` (incl. DST days and `2028-02-29`). Concurrency timing uses `testing/synctest`. |
| `REQ-TECH-QA-011` | MUST | **Test builds & feedback:** every green `main` build auto-deploys to a test instance with synthetic demo data (reset nightly) and publishes journey screenshots (320/1280 px, all locales). Test builds have a *Feedback* button (route, build, locale, viewport, screenshot); `schulkern feedback export` returns Markdown. Production builds have neither ([ADR-25](../../DECISIONS.md)). |
