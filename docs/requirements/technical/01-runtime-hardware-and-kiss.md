# Technical Requirements: Minimal Hardware Budget, Runtime Efficiency & KISS Policy

Each requirement carries a unique identifier (`REQ-TECH-SYS-*`) enforced by architecture reviews and CI gates.

---

| ID | Priority | Technical Requirement & Verification Criteria |
| :--- | :--- | :--- |
| `REQ-TECH-SYS-001` | MUST | **Minimal Hardware Footprint:** The complete production stack (`schulkern` Go binary + PostgreSQL 18 + local storage) MUST run stably on a **1 vCPU / 1 GB RAM** host (recommended 2 vCPU / 2 GB RAM) for a 300-student school with 150 concurrent connected devices. Idle Go RSS MUST remain **< 40 MB**, and 99th-percentile Go RSS under morning peak load MUST remain **< 250 MB**. |
| `REQ-TECH-SYS-002` | MUST | **Two-Process Single-Binary Deployment:** The backend MUST compile with `CGO_ENABLED=0` (`Go 1.27+`) into a single static binary (`< 25 MB` stripped) embedding SQL migrations and compiled Angular 22 static assets via `embed.FS`. **Zero external runtime brokers or sidecars** (no Redis, Kafka, NATS, MinIO, Envoy, Keycloak, Authentik, or ZITADEL) are permitted in the core deployment. |
| `REQ-TECH-SYS-003` | MUST | **Stdlib-First / Zero-Bloat Dependency Gate:** No third-party runtime package may be added when Go's standard library (`net/http`, `crypto/*`, `encoding/xml`, `encoding/json`, `net/smtp`, `log/slog`, `embed`) or native Angular 22 APIs accomplish the task in ≤ 250 clear lines. Allowed core runtime libraries are strictly bounded to `wsgrpc/v2`, `pgx/v5`, `golang.org/x/crypto` (`argon2`), Angular core packages, `nggorpc`, `rxjs`, and Protobuf wire serialization. |
| `REQ-TECH-SYS-004` | MUST | **Initial Bundle & Low-End Tablet Efficiency:** Initial Angular 22 production JavaScript + CSS transfer size MUST stay **< 100 KB gzipped** (`Zone.js` excluded, role views lazy-loaded, semantic CSS without heavy UI framework bundles) so 5-year-old kitchen and school-bus tablets render interactive views in `< 800 ms` on 3G/4G connections. |
| `REQ-TECH-SYS-005` | MUST | **Streaming I/O Without Heap Spikes:** File uploads (`camt.054`, PDFs) and downloads (Swiss QR-bill PDFs, documents, data exports) MUST stream via `io.Reader` / `io.Writer` with strict `http.MaxBytesReader` limits rather than buffering arbitrary multi-megabyte files in memory. |
