# Technical Requirements: Operations, Upgrades & Platform Lifecycle

Each requirement carries a unique identifier (`REQ-TECH-OPS-*`). Runbook details live in [OPERATIONS-AND-DEPLOYMENT.md](../../architecture/OPERATIONS-AND-DEPLOYMENT.md).

---

| ID | Priority | Technical Requirement & Verification Criteria |
| :--- | :--- | :--- |
| `REQ-TECH-OPS-001` | MUST | **Documented Installation:** A step-by-step install on a fresh Debian/Ubuntu LTS host (PostgreSQL 18 from PGDG, `schulkern` system user, one hardened systemd unit, a Caddy config) brings a school from zero to a working HTTPS login in under 1 hour. |
| `REQ-TECH-OPS-002` | MUST | **Simple Upgrades & Rollback:** Upgrade = `schulkern backup` → replace the binary → `systemctl restart schulkern` (migrations run on start under `pg_advisory_lock`). Rollback = start the previous binary (possible thanks to `REQ-TECH-DB-009`). Downtime `< 30 s`, and connected clients resume via `resilientStream` ([D-12](../../DECISIONS.md)). |
| `REQ-TECH-OPS-003` | MUST | **Tenant Provisioning CLI:** `schulkern tenant create --name --base-url --admin-email` creates the tenant, default policies (holiday calendar, cutoffs, quiet hours, retention defaults) and the first `SCHOOL_ADMIN` invitation. |
| `REQ-TECH-OPS-004` | MUST | **Backups with Proven Restore:** `schulkern backup` (`pg_dump -Fc` + blob directory + audit export, encrypted with `age`) runs hourly during school days and nightly otherwise (**RPO ≤ 1 h**, no WAL archiving needed at this size). It keeps 48 hourly + 35 daily copies on a Swiss off-site target. A restore test into a scratch database runs automatically every week (`RTO < 30 min`). |
| `REQ-TECH-OPS-005` | MUST | **Health & Essential Alerts:** `/healthz` (process up) and `/readyz` (DB reachable, migrations current, disk > 10 % free). Five alerts, sent by email to the operator: backup older than 26 h, disk < 15 %, job dead letters, `CiphertextAADFailure` or audit chain break (also to the DPO), and certificate expiry < 14 days. |
| `REQ-TECH-OPS-006` | MUST | **PII-Free Structured Logging:** Logs use `log/slog` JSON with request ID, tenant ID, user ID (UUID), RPC method, status code and duration. They never contain names, emails, tokens, message bodies, health data or free-text reasons, which a CI log-scanner test enforces. Application logs are kept for 30 days and access logs (with redacted tokens) for 90 days. |
| `REQ-TECH-OPS-007` | MUST | **Key & Secret Rotation Runbooks:** Field encryption keys (`SCHULKERN_FIELD_KEYS`), the backup encryption key, the VAPID key pair, OAuth client secrets and SMTP credentials each have a documented rotation procedure. Field-key rotation requires no downtime. |
| `REQ-TECH-OPS-008` | MUST | **Incident Runbook:** `schulkern revoke-all-sessions` closes every socket with `1008` in `< 1 s`. The runbook covers forensic snapshot, audit-scope export for the DPO, and an EDÖB/family notification template. |
| `REQ-TECH-OPS-009` | SHOULD | **Maintenance Notice:** A school admin can set a maintenance notice (text + time window) that shows as a banner to all users. |
| `REQ-TECH-OPS-010` | MUST | **Housekeeping:** Expired sessions, tickets, OAuth states, ceremonies, processed commands (> 30 d), finished jobs (> 30 d) and published `domain_events` (> 7 d) are pruned by a daily job. |
