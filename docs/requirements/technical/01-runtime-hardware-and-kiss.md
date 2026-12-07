# Technical Requirements — Runtime, Footprint & Dependencies (`REQ-TECH-SYS`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-SYS-001` | MUST | **Footprint:** `1 vCPU / 1 GB` (2 GB recommended) for 300 students and 150 live devices, all features on. Go RSS `< 40 MB` idle, `< 250 MB` peak; `GOMEMLIMIT ≈ 225MiB` ([ADR-03](../../DECISIONS.md)). |
| `REQ-TECH-SYS-002` | MUST | **One binary + PostgreSQL:** `CGO_ENABLED=0`, Go ≥ 1.27, `< 25 MB` stripped, migrations and Angular assets via `embed.FS`; no other server process ([ADR-01](../../DECISIONS.md)). |
| `REQ-TECH-SYS-003` | MUST | **Dependency gate:** only the libraries in AGENTS.md §4. What the stdlib or Angular does in ≤ ~250 clear lines is written in-house; small, frozen, permissive code may be ported with attribution ([ADR-14](../../DECISIONS.md)). |
| `REQ-TECH-SYS-004` | MUST | **Bundle:** initial JS + CSS `< 100 KB` gzipped (CI); role areas and features lazy-loaded, disabled features never downloaded; interactive `< 800 ms` on an older tablet over 4G. |
| `REQ-TECH-SYS-005` | MUST | **Streaming I/O:** uploads and downloads stream via `io.Reader`/`io.Writer` with `http.MaxBytesReader`; nothing buffered whole. |
| `REQ-TECH-SYS-006` | MUST | **Typed data:** Protobuf `BYTEA` payloads (no untyped `JSONB`), money in integer Rappen ([ADR-09](../../DECISIONS.md)). |
| `REQ-TECH-SYS-007` | MUST | **Time correctness:** cutoffs, windows, deadlines and retention use `Europe/Zurich` via the injected `clock.Clock`; both DST days tested. |
| `REQ-TECH-SYS-008` | MUST | **Supply chain:** pinned `go.sum`/`package-lock.json`, `govulncheck` and `npm audit --omit=dev` in CI, `-trimpath`, SHA-256 checksums per release. |
| `REQ-TECH-SYS-009` | MUST | **In-house PDF:** one PDF 1.4 writer (`internal/pdf`) for QR-bills and printouts; A4 portrait, Helvetica + `/Differences`, transliteration as last resort ([ADR-14](../../DECISIONS.md)). |
| `REQ-TECH-SYS-010` | MUST | **Independent features:** core + features enabled via `SCHULKERN_FEATURES`. A disabled feature has no RPC (`UNIMPLEMENTED`), route, menu entry, job or event consumer. Features import only core (CI import-graph check); each feature's journey tests pass with only core + that feature ([ADR-24](../../DECISIONS.md)). |
| `REQ-TECH-SYS-011` | MUST | **Adapters:** `RosterSource`, `ExportSink`, `BillingSink` in core; v1 ships CSV (upload or scheduled HTTPS fetch) and iCal. Imports keep `external_source`/`external_id`; local edits survive syncs as overrides; missing records are flagged, never deleted ([ADR-24](../../DECISIONS.md)). |
