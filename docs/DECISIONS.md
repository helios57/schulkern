# Decision Log

Short, binding decisions. **Read this before proposing an architecture change.** Do not reopen a decision without new facts. If facts change, add a new entry that supersedes the old one instead of editing history.

Format: **ID · decision** — why · consequence.

---

## Architecture

- **D-01 · One Go binary + PostgreSQL 18. No other server processes.**
  The target is a school with 50–500 students on a 1–2 GB VPS. Every extra daemon (Redis, broker, IdP, audit daemon) costs RAM, upgrades and failure modes. → Queues, events, sessions and the audit log all live in PostgreSQL.

- **D-02 · One school per installation is the default deployment. `tenant_id` + RLS stay as a safety net.**
  Hosting several small schools on one VPS must remain possible. RLS through `db.InTenantTx` is cheap once written and prevents cross-school leaks. → Do not build tenant-management UIs, tenant billing or cross-tenant features.

- **D-03 · WebSocket only (NgGoRPC v2). No HTTP/3 WebTransport.** *(supersedes the earlier opt-in WebTransport design)*
  UDP/QUIC adds a second listener, certificate handling and test matrix for marginal gains. `resilientStream` already handles roaming. → `REQ-TECH-RPC-003` withdrawn.

- **D-04 · The sensitive-data access log (Art. 4 DSV) lives in PostgreSQL in a separate `audit` schema, not in a separate daemon.** *(supersedes the `schulkern_audit` OS-user sink)*
  Under Art. 4 Abs. 1 DSV, private persons only *must* log if they process sensitive data on a large scale. A private school does it as good practice. We keep separation through privileges: the schema is owned by the role `schulkern_audit_owner`, while the app role may only call `audit.append(...)` (a `SECURITY DEFINER` function), with no `SELECT`/`UPDATE`/`DELETE`. Entries are SHA-256 hash-chained and exported daily off-host together with the backup. The school's DPO confirms that this is adequate.

- **D-05 · Field encryption only for the health tier.**
  `AES-256-GCM` + AAD + `key_version` protects health profiles, support plans, medication and incident details (the data whose leak hurts most). Other confidential files (contracts, tax assessments, court documents) rely on access control, restrictive file permissions, disk/backup encryption and retention deletion. → No per-document keys, no crypto-shredding.

- **D-06 · Protobuf `BYTEA` for structured payloads, integer Rappen for money.**
  This prevents schema drift and float bugs. It is cheap with generated code. (Kept.)

- **D-07 · Port auth from `lernja`; no external IdP.** (Kept.)

- **D-08 · Microsoft 365 integration comes last (Phase 6) and is off by default.**
  It depends on an external tenant and consent workflows. Everything else must work without it.

## Quality & Testing

- **D-09 · Zero mocks, real PostgreSQL, real browser. Pragmatic coverage target.** *(supersedes "100 % merged unit + E2E coverage")*
  Backend packages `domain`, `auth`, `authz`, `outbox`, `qrbill`, `iso20022` and `finance` need **≥ 90 % statement coverage** from `go test` alone. Frontend: stores and services are unit-tested, and every journey step has an E2E test. No coverage merging across E2E binaries, no experimental `goroutineleak` profile, no Toxiproxy. Offline and reconnect are tested with Playwright `context.setOffline()` and by restarting the server process.

- **D-10 · Timing assertions are generous; performance is measured separately.**
  E2E tests assert that a live update appears **within 2 s** without reload (no flaky millisecond assertions). Performance target: **p95 < 100 ms** from commit to client frame, measured by the per-release benchmark (not a PR gate).

## Delivery & Operations

- **D-11 · Releases: checksums + `govulncheck` + `npm audit`. No signing infrastructure or SBOM in v1.**

- **D-12 · Upgrades are boring:** backup → replace binary → restart → migrations run on start. Migrations stay backward compatible for one release, so rollback = previous binary. No automatic rollback tooling.

- **D-13 · Break-glass and breach handling are runbook procedures, not features.** `schulkern revoke-all-sessions` is the only dedicated tool.

## Scope

- **D-14 · Accounting:** a generic booking CSV (Banana-compatible) is `MUST`. Bexio REST and Abacus AbaConnect are `SHOULD` adapters, built when a partner school uses them.
- **D-15 · Languages:** v1 ships `de-CH` (default), `fr-CH` and `en`. `it-CH` is added when a school needs it, and the i18n structure supports it from day one.
- **D-16 · Public inquiry form:** honeypot + rate limit only. No captcha, no proof-of-work.
- **D-17 · Printed lists are the outage fallback.** The offline encrypted cache is built once for the bus (`REQ-TECH-SEC-007`) and reused for evacuation and excursions (`SHOULD`). Nothing else works offline.
