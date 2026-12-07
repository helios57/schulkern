# Operations & Deployment

Deploy, secure, back up and monitor one school's installation on a small server, and run the test instance. Rationale: [ADR-01, ADR-02, ADR-20, ADR-21, ADR-25](../DECISIONS.md). One binary, one database, one systemd unit.

## 1. Topology (`1–2 vCPU / 1–2 GB RAM`)

```text
Internet (HTTPS :443)
   ▼
[Caddy 2]  automatic Let's Encrypt · access log with token redaction
   ▼
[schulkern]  systemd user `schulkern` · static Go binary · < 40 MB idle RSS
   ├──► PostgreSQL 18  Unix socket /run/postgresql
   │       roles: schulkern_app · schulkern_audit_owner (owns schema `audit`)
   └──► /var/lib/schulkern/blobs/  0750 · content-addressed files (PDFs, uploads)
```

```ini
# postgresql.conf for a 1–2 GB host
listen_addresses = ''              # Unix socket only
max_connections = 30               # pgxpool 16 + LISTEN/relay + admin
shared_buffers = 256MB
effective_cache_size = 768MB
work_mem = 4MB
maintenance_work_mem = 64MB
random_page_cost = 1.1
timezone = 'Europe/Zurich'
```

**Access-log separation (ADR-08):** `schulkern_audit_owner` owns schema `audit` and never logs in from the app. `schulkern_app` has only `EXECUTE` on `audit.append(actor, action, subject, purpose, details)`, a `SECURITY DEFINER` function computing `entry_hash = sha256(prev_hash || canonical_entry)` under an advisory lock; no `SELECT`/`UPDATE`/`DELETE` on `audit.*`. The DPO reads via `audit.read_for_dpo(...)` (itself logged) and `VerifyChain()`. The daily off-host export makes tampering detectable twice: by the chain and by comparison.

## 2. Environment (No Config Files)

`schulkern` refuses to boot if a required variable is missing or insecure (e.g. an `http://` base URL in production).

| Variable | Required | Description |
| :--- | :--- | :--- |
| `SCHULKERN_ENV` | Yes | `production` \| `test` \| `development`. `test` enables feedback and `demo-seed`; none of them bypasses auth. |
| `SCHULKERN_FEATURES` | Yes | Enabled features, e.g. `epochs` or `epochs,schedules,absences,meals` ([ADR-24](../DECISIONS.md)). |
| `SCHULKERN_BASE_URL` | Yes | Canonical HTTPS origin; sets `AllowedOrigins` and the WebAuthn `RPID`. |
| `SCHULKERN_LISTEN_ADDR` | No | Default `127.0.0.1:8080` (behind Caddy). |
| `SCHULKERN_DB_URL` | Yes | e.g. `postgres:///schulkern?host=/run/postgresql`. |
| `SCHULKERN_FIELD_KEYS` | Yes | `v2:<64-hex>,v1:<64-hex>` for `AES-256-GCM` (health tier, TOTP). First encrypts, all decrypt. |
| `SCHULKERN_BLOB_DIR` | Yes | e.g. `/var/lib/schulkern/blobs`. |
| `SCHULKERN_SMTP_URL` / `_SMTP_FROM` | Yes | e.g. `smtps://…:465` (Mailpit in tests). |
| `SCHULKERN_OPERATOR_EMAIL` | Yes | Recipient of alerts (§5). |
| `SCHULKERN_BACKUP_TARGET` / `_BACKUP_AGE_RECIPIENT` | Yes | Off-site target in CH/EU (SFTP or S3-compatible, ADR-21) and the `age` public key. |
| `SCHULKERN_ROSTER_URL` / `_ROSTER_TOKEN` | Opt | Scheduled HTTPS fetch of the roster CSV (`RosterSource`, nightly). |
| `GOOGLE_OAUTH_*`, `MICROSOFT_OAUTH_*` | Opt | Client ID/secret; shows *Continue with Google/Microsoft*. |
| `M365_TENANT_ID` / `_CLIENT_ID` / `_SECRET` | Opt | Graph access for the `m365` feature (ADR-17). |
| `SCHULKERN_VAPID_PRIVATE_KEY` | Opt | Web Push (`REQ-TECH-RPC-009`). |

## 3. HTTP Security Headers (Ported from `lernja-gateway`)

- **`Content-Security-Policy`:** `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self' wss:; manifest-src 'self'; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests`
- **`Strict-Transport-Security`:** `max-age=63072000; includeSubDomains`
- **`X-Content-Type-Options`:** `nosniff` · **`Referrer-Policy`:** `strict-origin-when-cross-origin` (`no-referrer` on `/auth/*`)
- **`Permissions-Policy`:** `camera=(), microphone=(), geolocation=(), payment=(), usb=()`
- **`Cross-Origin-Opener-Policy`** and **`Cross-Origin-Resource-Policy`:** `same-origin`

## 4. Install, Upgrade, Rollback

1. **Install (`REQ-TECH-OPS-001`):** `deploy/install.sh` (POSIX sh) checks the release SHA-256, installs PostgreSQL 18 (PGDG), creates the OS user and DB roles, installs the binary and `schulkern.service` (`ProtectSystem=strict`, `NoNewPrivileges=yes`, `PrivateTmp=yes`, `ReadWritePaths=/var/lib/schulkern`), writes the `0600` environment file, configures Caddy and starts the unit (migrations run on start). CI runs the same script in every release rehearsal, so it cannot rot.
2. **Initialise (`REQ-TECH-OPS-003`):** `schulkern init --school-name "…" --admin-email …`, once. Several schools on one server = one installation each, as `schulkern@<school>.service` (ADR-02). The school enters its own QR-IBAN in the UI; the operator never has an app account.
3. **Upgrade (`REQ-TECH-OPS-002`):** `schulkern backup --tag pre-upgrade` → swap the binary → restart; migrations run under `pg_advisory_lock`, then `/readyz` turns green.
4. **Rollback:** restart the previous binary; every schema stays compatible with the previous release (`REQ-TECH-DB-009`).
5. **Probes:** `/healthz` = alive; `/readyz` = DB reachable, migrations current, blob dir writable, disk > 10 % free.

## 5. Backups, Alerts, Keys, Incidents

1. **Backups (`REQ-TECH-OPS-004`):** `schulkern backup` = `pg_dump -Fc` + blob sync + daily audit export, encrypted with `age`, uploaded off-site. Built-in schedule: hourly `07:00–18:00` on school days, nightly otherwise; keeps 48 hourly + 35 daily (**RPO ≤ 1 h**). A 300-student DB is < 1 GB, so no WAL archiving.
2. **Restore test:** weekly into a scratch DB (row counts, blob hashes, audit chain), result emailed. CI rehearses install + full restore on a fresh container for every release.
3. **GeBüV:** the live archive (finalized vouchers never deleted before expiry) plus `schulkern export-fiscal-year <year>` for the fiduciary. Backups are not the archive.
4. **Alerts (`REQ-TECH-OPS-005`):** the watchdog emails the operator when the last backup is > 26 h old, disk free < 15 %, a job dead-letters, an AAD failure or audit-chain break occurs (also to the DPO), or the certificate expires in < 14 days. `/metrics` (Prometheus text) is optional.
5. **Key rotation:** prepend `v(N+1):<key>` to `SCHULKERN_FIELD_KEYS`, restart, `schulkern rotate-keys`, then drop `vN`.
6. **Incidents (`REQ-TECH-OPS-008`):** `schulkern revoke-all-sessions` (all sockets `1008` in < 1 s) → snapshot → the DPO exports the affected scope from both audit trails → notify the EDÖB and families with the templates if required (Art. 24 nDSG). Direct production DB access always has a written reason shared with the DPO.

## 6. Test Instance ([ADR-25](../DECISIONS.md))

- **Deploy:** CI deploys every green `main` build to the test host with `SCHULKERN_ENV=test` and all features enabled (feature-alone runs happen in CI, not here).
- **Data:** `schulkern demo-seed` loads the synthetic *Freie Schule Aare* and the personas; a nightly job resets it. `demo-seed` refuses to run when `SCHULKERN_ENV=production`. Never real data.
- **Screenshot gallery:** the Playwright journey run stores each step at 320 px and 1280 px in all four locales and publishes it with the build.
- **Feedback:** `schulkern feedback export [--since <build>]` prints open items as Markdown (note, route, build, locale, viewport, screenshot link) for the next Claude Code session; `schulkern feedback close <id>` marks them done.
