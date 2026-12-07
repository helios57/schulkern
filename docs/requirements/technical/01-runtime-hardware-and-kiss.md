# Technical Requirements — Runtime, Footprint & Dependencies (`REQ-TECH-SYS`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-SYS-001` | MUST | **Footprint:** the whole stack runs on `1 vCPU / 1 GB` (2 GB recommended) for 300 students and 150 live devices. Go RSS `< 40 MB` idle and `< 250 MB` at peak. `GOMEMLIMIT` is set to about 90 % of the binary's budget, not of the host ([ADR-03](../../DECISIONS.md)). |
| `REQ-TECH-SYS-002` | MUST | **One binary + PostgreSQL:** `CGO_ENABLED=0`, Go ≥ 1.27, `< 25 MB` stripped, migrations and Angular assets embedded via `embed.FS`. No other server process ([ADR-01](../../DECISIONS.md)). |
| `REQ-TECH-SYS-003` | MUST | **Dependency gate:** only the runtime libraries listed in AGENTS.md §4. Anything the stdlib or Angular can do in ≤ ~250 clear lines is written in-house. Small, frozen, permissively licensed code may be **ported with attribution** instead of imported (e.g. the QR encoder, [ADR-14](../../DECISIONS.md)). |
| `REQ-TECH-SYS-004` | MUST | **Bundle:** initial JS + CSS `< 100 KB` gzipped, measured in CI. Role areas are lazy-loaded. Interactive in `< 800 ms` on an older tablet over 4G. |
| `REQ-TECH-SYS-005` | MUST | **Streaming I/O:** uploads and downloads (camt, CSV, PDF, exports) stream through `io.Reader`/`io.Writer` with `http.MaxBytesReader` limits. Nothing is buffered whole in memory. |
| `REQ-TECH-SYS-006` | MUST | **Typed data:** structured payloads are Protobuf `BYTEA` (never untyped `JSONB`). Money is integer Rappen ([ADR-09](../../DECISIONS.md)). |
| `REQ-TECH-SYS-007` | MUST | **Time correctness:** cutoffs, quiet hours, trip windows, deadlines and retention dates use `Europe/Zurich` wall-clock time via the injected `clock.Clock`. Both DST transition days are tested. |
| `REQ-TECH-SYS-008` | MUST | **Supply chain:** pinned `go.sum` / `package-lock.json`, `govulncheck` and `npm audit --omit=dev` in CI, `-trimpath` builds, and SHA-256 checksums per release. |
| `REQ-TECH-SYS-009` | MUST | **In-house PDF:** one PDF 1.4 writer (`internal/pdf`) for QR-bills and all printouts. A4 portrait, built-in Helvetica with a `/Differences` encoding for Central European letters, and transliteration as the last resort ([ADR-14](../../DECISIONS.md)). |
| `REQ-TECH-SYS-010` | MUST | **Independent features:** core + switchable features per [ADR-24](../../DECISIONS.md), enabled via `SCHULKERN_FEATURES`. A disabled feature exposes no RPC (`UNIMPLEMENTED`), route, menu entry, job or event consumer. Features import only core (CI import-graph check). Each feature's journey tests pass with only core + that feature enabled. |
| `REQ-TECH-SYS-011` | MUST | **Adapters:** `RosterSource`, `ExportSink` and `BillingSink` interfaces in core; v1 ships CSV (upload or scheduled HTTPS fetch) and iCal. Imported records keep `external_source`/`external_id`; local edits survive syncs as overrides; missing records are flagged, never deleted ([ADR-24](../../DECISIONS.md)). |
