# Technical Requirements — Operations (`REQ-TECH-OPS`)

Procedures: [OPERATIONS-AND-DEPLOYMENT.md](../../architecture/OPERATIONS-AND-DEPLOYMENT.md); rationale: [ADR-20](../../DECISIONS.md). Install and restore are rehearsed automatically in CI ([ADR-25](../../DECISIONS.md)).

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-OPS-001` | MUST | **Install:** `deploy/install.sh` (also used by CI for the test instance) sets up Debian/Ubuntu LTS + PostgreSQL 18 (PGDG) + one hardened systemd unit + Caddy, applies the frozen `audit` DDL as superuser and tells the operator to keep an offline copy of `SCHULKERN_FIELD_KEYS`; fresh VM to HTTPS login in under 1 h. |
| `REQ-TECH-OPS-002` | MUST | **Upgrade & rollback:** backup → swap binary → restart (migrations under an advisory lock), downtime `< 30 s`; rollback = start the previous binary. |
| `REQ-TECH-OPS-003` | MUST | **School init:** `schulkern init --school-name --admin-email` runs once: `school_settings`, defaults, first admin invitation; refuses a second run ([ADR-02](../../DECISIONS.md)). |
| `REQ-TECH-OPS-004` | MUST | **Backups:** `pg_dump -Fc --exclude-schema=audit` + `audit.export_since` + blobs, encrypted with `age` and uploaded off-site via `sftp`; hourly on school days, else nightly (RPO ≤ 1 h); keeps 48 hourly + 35 daily. A weekly job restores the local pre-encryption dump into a scratch database and compares hashes (RTO `< 30 min`); decryption with the private key is rehearsed in CI. |
| `REQ-TECH-OPS-005` | MUST | **Probes & alerts:** `/healthz`, `/readyz`; the watchdog emails the operator on backup older than 26 h, disk `< 15 %`, dead-letter jobs, crypto/audit-chain failures (also to the DPO) and certificates expiring in `< 14 d`. |
| `REQ-TECH-OPS-006` | MUST | **PII-free logs:** `log/slog` JSON (request ID, user UUID, method, status, duration); a CI scanner blocks names, emails, tokens, bodies and reasons; 30 days app logs, 90 days access logs. |
| `REQ-TECH-OPS-007` | MUST | **Secret rotation:** `schulkern rotate-keys` for field keys (online); documented steps for the backup key, VAPID keys, OAuth secrets and SMTP credentials. |
| `REQ-TECH-OPS-008` | MUST | **Incident response:** `schulkern revoke-all-sessions` (all sockets close with `1008`, live), snapshot, audit-scope export, FDPIC/family templates. |
| `REQ-TECH-OPS-009` | SHOULD | **Maintenance notice:** text + time window set by an admin, shown as a banner. |
| `REQ-TECH-OPS-010` | MUST | **Housekeeping:** a daily job prunes expired sessions, tickets, OAuth states, ceremonies, processed commands and finished jobs (> 30 d) and published events (> 7 d). |
