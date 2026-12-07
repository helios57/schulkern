# Technical Requirements — Operations (`REQ-TECH-OPS`)

Procedures: [OPERATIONS-AND-DEPLOYMENT.md](../../architecture/OPERATIONS-AND-DEPLOYMENT.md); rationale: [ADR-20](../../DECISIONS.md). Bootstrap and restore are rehearsed automatically in CI ([ADR-25](../../DECISIONS.md)).

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-OPS-001` | MUST | **Install:** one container image plus the kustomize manifests in `deploy/k8s/` (app with probes and limits, PostgreSQL 18, ingress, network policy, bootstrap Job, backup CronJobs). The bootstrap Job creates the DB roles and applies the frozen `audit` DDL as superuser; `SCHULKERN_FIELD_KEYS` lives in the secret store plus an offline copy. CI rehearses the manifests for every release; empty namespace to HTTPS login in under 1 h. An own-VM installer (`deploy/install.sh`, systemd, Caddy) is built only on request ([ADR-20](../../DECISIONS.md)). |
| `REQ-TECH-OPS-002` | MUST | **Upgrade & rollback:** backup → new image tag + digest → the pod is replaced (migrations under an advisory lock), downtime `< 30 s`; rollback = the previous tag. |
| `REQ-TECH-OPS-003` | MUST | **School init:** `schulkern init --school-name --admin-email` runs once: `school_settings`, defaults, first admin invitation; refuses a second run ([ADR-02](../../DECISIONS.md)). |
| `REQ-TECH-OPS-004` | MUST | **Backups:** a CronJob runs `schulkern backup` (`pg_dump -Fc --exclude-schema=audit` + `audit.export_since` + blobs) into the backup volume; hourly on weekdays, else nightly (RPO ≤ 1 h); keeps 48 hourly + 35 daily. The cluster's mirror job encrypts the volume and copies it off-site (on an own VM: `age` + `sftp`). A weekly job restores the latest local dump into a scratch database and checks row counts, blob hashes and the audit chain (RTO `< 30 min`); a full restore is rehearsed in CI. |
| `REQ-TECH-OPS-005` | MUST | **Probes & alerts:** `/healthz`, `/readyz`; the watchdog emails the operator on backup older than 26 h, disk `< 15 %`, dead-letter jobs, crypto/audit-chain failures (also to the DPO) and certificates expiring in `< 14 d`. |
| `REQ-TECH-OPS-006` | MUST | **PII-free logs:** `log/slog` JSON (request ID, user UUID, method, status, duration); a CI scanner blocks names, emails, tokens, bodies and reasons; 30 days app logs, 90 days access logs. |
| `REQ-TECH-OPS-007` | MUST | **Secret rotation:** `schulkern rotate-keys` for field keys (online); documented steps for the registry token, VAPID keys, OAuth secrets and SMTP credentials. |
| `REQ-TECH-OPS-008` | MUST | **Incident response:** `schulkern revoke-all-sessions` (all sockets close with `1008`, live), snapshot, audit-scope export, FDPIC/family templates. |
| `REQ-TECH-OPS-009` | SHOULD | **Maintenance notice:** text + time window set by an admin, shown as a banner. |
| `REQ-TECH-OPS-010` | MUST | **Housekeeping:** a daily job prunes expired sessions, tickets, OAuth states, ceremonies, processed commands and finished jobs (> 30 d) and published events (> 7 d). |
