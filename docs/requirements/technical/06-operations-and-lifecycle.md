# Technical Requirements — Operations (`REQ-TECH-OPS`)

Procedures are in [OPERATIONS-AND-DEPLOYMENT.md](../../architecture/OPERATIONS-AND-DEPLOYMENT.md) and the rationale in [ADR-20](../../DECISIONS.md).

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-OPS-001` | MUST | **Install guide:** Debian/Ubuntu LTS + PostgreSQL 18 (PGDG) + one hardened systemd unit + Caddy. From a fresh VM to an HTTPS login in under 1 hour. |
| `REQ-TECH-OPS-002` | MUST | **Upgrade & rollback:** backup → swap the binary → restart (migrations run on start under an advisory lock), with downtime `< 30 s`. Rollback = start the previous binary. |
| `REQ-TECH-OPS-003` | MUST | **School init:** `schulkern init --school-name --admin-email` runs once, creates `school_settings`, defaults and the first admin invitation, and refuses to run twice ([ADR-02](../../DECISIONS.md)). |
| `REQ-TECH-OPS-004` | MUST | **Backups:** `pg_dump -Fc` + blobs + audit export, encrypted with the `age` CLI to an off-site target. Hourly on school days, otherwise nightly (RPO ≤ 1 h). Keeps 48 hourly + 35 daily. Weekly automatic restore test (RTO `< 30 min`). |
| `REQ-TECH-OPS-005` | MUST | **Probes & alerts:** `/healthz`, `/readyz`. A built-in watchdog emails the operator about: backup older than 26 h, disk `< 15 %`, dead-letter jobs, crypto/audit-chain failures (also sent to the DPO), and certificates expiring in `< 14 d`. |
| `REQ-TECH-OPS-006` | MUST | **PII-free logs:** `log/slog` JSON (request ID, user UUID, method, status, duration). A CI scanner enforces no names, emails, tokens, bodies or reasons. Retention: 30 days for app logs, 90 days for access logs. |
| `REQ-TECH-OPS-007` | MUST | **Secret rotation:** documented procedures for field keys (online), the backup key, VAPID keys, OAuth client secrets and SMTP credentials. |
| `REQ-TECH-OPS-008` | MUST | **Incident runbook:** `schulkern revoke-all-sessions` (all sockets `1008` in `< 1 s`), snapshot, audit-scope export, FDPIC/family templates. |
| `REQ-TECH-OPS-009` | SHOULD | **Maintenance notice:** an admin sets the text + time window, shown as a banner to all users. |
| `REQ-TECH-OPS-010` | MUST | **Housekeeping:** a daily job prunes expired sessions, tickets, OAuth states, ceremonies, processed commands (> 30 d), finished jobs (> 30 d) and published events (> 7 d). |
