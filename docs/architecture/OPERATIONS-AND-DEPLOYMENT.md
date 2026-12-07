# Operations & Deployment

Deploy, secure, back up and monitor one school's installation on a small server, and run the test instance. Rationale: [ADR-01, ADR-02, ADR-20, ADR-21, ADR-25](../DECISIONS.md). One binary, one database, one systemd unit.

## 1. Topology (`1–2 vCPU / 1–2 GB RAM`)

```text
Internet (HTTPS :443)
   ▼
[Caddy 2]  automatic Let's Encrypt · access log with token redaction · ≈ 40 MB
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

**Access-log separation (ADR-08):** `schulkern_audit_owner` owns schema `audit` and never logs in from the app. Its DDL is frozen and applied by `install.sh` as superuser, never by the app's migrations. `schulkern_app` has no table privilege on `audit.*`, only `EXECUTE` on five `SECURITY DEFINER` functions:

| Function | Purpose |
| :--- | :--- |
| `append(actor, action, subject, purpose, details)` | Adds an entry with `entry_hash = sha256(prev_hash ‖ canonical_entry)` under an advisory lock. Callers keep the transaction short, because the lock serialises health access |
| `read_for_dpo(...)` | DPO viewer; itself logged |
| `verify_chain()` | Chain check for the DPO and the watchdog |
| `export_since(seq)` | Daily off-host export and backups |
| `prune(before)` | Retention; leaves a checkpoint row |

The daily off-host export makes tampering detectable twice: by the chain and by comparison.

## 2. Environment (No Config Files)

`schulkern` refuses to boot if a required variable is missing or insecure (e.g. an `http://` base URL in production). There is one build; `SCHULKERN_ENV` decides what is switched on.

| Variable | Required | Description |
| :--- | :--- | :--- |
| `SCHULKERN_ENV` | Yes | `production` \| `test` \| `development`. `test` enables feedback, `demo-seed` and tester binding (§6) and is refused on a database that was initialised for production. None of them bypasses auth. |
| `SCHULKERN_FEATURES` | Yes | Enabled features, e.g. `epochs` or `epochs,schedules,absences,meals` ([ADR-24](../DECISIONS.md)). |
| `SCHULKERN_BASE_URL` | Yes | Canonical HTTPS origin; sets `AllowedOrigins` and the WebAuthn `RPID`. |
| `SCHULKERN_LISTEN_ADDR` | No | Default `127.0.0.1:8080` (behind Caddy). |
| `SCHULKERN_METRICS_ADDR` | Opt | Loopback address for `/metrics` (Prometheus text); never exposed through Caddy. |
| `SCHULKERN_DB_URL` | Yes | e.g. `postgres:///schulkern?host=/run/postgresql`. |
| `SCHULKERN_FIELD_KEYS` | Yes | `v2:<64-hex>,v1:<64-hex>` for `AES-256-GCM` (health tier, TOTP). First encrypts, all decrypt. |
| `SCHULKERN_BLOB_DIR` | Yes | e.g. `/var/lib/schulkern/blobs`. |
| `SCHULKERN_SMTP_URL` / `_SMTP_FROM` | Yes | e.g. `smtps://…:465` (Mailpit in tests). |
| `SCHULKERN_OPERATOR_EMAIL` | Yes | Recipient of alerts (§5). |
| `SCHULKERN_BACKUP_TARGET` / `_BACKUP_AGE_RECIPIENT` | Yes | Off-site SFTP target in CH/EU (ADR-21) and the `age` public key. |
| `SCHULKERN_ROSTER_URL` / `_ROSTER_TOKEN` | Opt | Scheduled HTTPS fetch of the roster CSVs (`RosterSource`, nightly); upload works without it. |
| `GOOGLE_OAUTH_*`, `MICROSOFT_OAUTH_*` | Opt | Client ID/secret (Microsoft also the tenant ID); shows *Continue with Google/Microsoft*. |
| `M365_TENANT_ID` / `_CLIENT_ID` / `_SECRET` | Opt | Graph access for the `m365` feature (ADR-17). |
| `SCHULKERN_VAPID_PRIVATE_KEY` | Opt | Web Push (`REQ-TECH-RPC-009`). |
| `SCHULKERN_TESTERS` / `_FEEDBACK_TOKEN` | Test only | `email:persona,…` binding of real mailboxes to demo personas, and the bearer token for the feedback endpoints (§6). |

## 3. HTTP Security Headers (Ported from `lernja-gateway`)

- **`Content-Security-Policy`:** `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self' wss:; manifest-src 'self'; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests`
- **`Strict-Transport-Security`:** `max-age=63072000; includeSubDomains`
- **`X-Content-Type-Options`:** `nosniff` · **`Referrer-Policy`:** `strict-origin-when-cross-origin` (`no-referrer` on `/auth/*`)
- **`Permissions-Policy`:** `camera=(), microphone=(), geolocation=(), payment=(), usb=()`
- **`Cross-Origin-Opener-Policy`** and **`Cross-Origin-Resource-Policy`:** `same-origin`

Uploaded school logos are served as images with their own `Content-Security-Policy: sandbox` and `nosniff`.

## 4. CI, Install, Upgrade, Rollback

1. **CI:** GitHub Actions runs every gate ([AGENTS.md §6](../../AGENTS.md)) on each push to `main`. A green build is deployed to the test instance over SSH. The production deploy is the same job as a manually triggered workflow: triggering it is the users' acceptance of that build ([ADR-25](../DECISIONS.md)), recorded in [PLAN.md → Status](../PLAN.md).
2. **Install (`REQ-TECH-OPS-001`):** `deploy/install.sh` (POSIX sh, the same script for test and production) checks the release SHA-256, installs PostgreSQL 18 (PGDG), creates the OS user and DB roles, applies the `audit` DDL as superuser, installs the binary and `schulkern.service` (`ProtectSystem=strict`, `NoNewPrivileges=yes`, `PrivateTmp=yes`, `ReadWritePaths=/var/lib/schulkern`), writes the `0600` environment file, configures Caddy and starts the unit (migrations run on start). It ends by telling the operator to store an offline copy of `SCHULKERN_FIELD_KEYS` and of the `age` private key; without them a restored health tier or backup is unreadable. CI runs the script on a fresh container for every release, so it cannot rot.
3. **Initialise (`REQ-TECH-OPS-003`):** `schulkern init --school-name "…" --admin-email …`, once. Several schools on one server = one installation each, as `schulkern@<school>.service` (ADR-02). The school enters its own QR-IBAN in the UI; the operator never has an app account.
4. **Upgrade (`REQ-TECH-OPS-002`):** `schulkern backup --tag pre-upgrade` → swap the binary → restart; migrations run under `pg_advisory_lock`, then `/readyz` turns green.
5. **Rollback:** restart the previous binary; every schema stays compatible with the previous release (`REQ-TECH-DB-009`).
6. **Probes:** `/healthz` = alive; `/readyz` = DB reachable, migrations current, blob dir writable, disk > 10 % free.

**Owner inputs (once, before Phase 0 can deploy):** a test host with DNS name, an SMTP account, the Microsoft/Google OAuth client registrations, the CI secrets (SSH deploy key, environment file values), and the tester list. For production later: the school's host, DNS name and SFTP backup target.

## 5. Backups, Alerts, Keys, Incidents

1. **Backups (`REQ-TECH-OPS-004`):** `schulkern backup` = `pg_dump -Fc --exclude-schema=audit` + `audit.export_since` + blob sync, encrypted with `age` and uploaded with `sftp`. Built-in schedule: hourly `07:00–18:00` on school days, nightly otherwise; keeps 48 hourly + 35 daily (**RPO ≤ 1 h**). A 300-student DB is < 1 GB, so no WAL archiving.
2. **Restore test:** weekly, the local dump (before encryption; the server holds no `age` private key) is restored into a scratch DB and checked (row counts, blob hashes, audit chain), and its hash is compared with the one recorded for the upload; the result is emailed. CI rehearses install, decryption and a full restore on a fresh container for every release.
3. **GeBüV:** the live archive (finalized vouchers never deleted before expiry) plus `schulkern export-fiscal-year <year>` for the fiduciary. Backups are not the archive.
4. **Alerts (`REQ-TECH-OPS-005`):** the watchdog emails the operator when the last backup is > 26 h old, disk free < 15 %, a job dead-letters, an AAD failure or audit-chain break occurs (also to the DPO), or the certificate expires in < 14 days.
5. **Key rotation:** prepend `v(N+1):<key>` to `SCHULKERN_FIELD_KEYS`, restart, `schulkern rotate-keys` (re-encrypts rows of disabled features too), then drop `vN`.
6. **Incidents (`REQ-TECH-OPS-008`):** `schulkern revoke-all-sessions` (all sockets close with `1008`, live) → snapshot → the DPO exports the affected scope from both audit trails → notify the EDÖB and families with the templates if required (Art. 24 nDSG). Direct production DB access always has a written reason shared with the DPO.
7. **Locked-out sole admin:** `schulkern recover-admin` ([AUTH §4](AUTH-AND-SECURITY.md)).

## 6. Test Instance ([ADR-25](../DECISIONS.md))

- **Deploy:** every green `main` build, with `SCHULKERN_ENV=test` and all features enabled (feature-alone runs happen in CI, not here). The build ID is the short commit SHA (`-ldflags`).
- **Data:** `schulkern demo-seed` loads the synthetic *Freie Schule Aare* and the personas. A nightly job re-seeds the domain tables only; it keeps `feedback_items` and the testers' `users` and `auth_*` rows. Never real data.
- **Testers:** `SCHULKERN_TESTERS` binds each tester's real mailbox to a persona; login is a real magic link plus TOTP ([AUTH §1](AUTH-AND-SECURITY.md)).
- **Screenshot gallery:** the Playwright journey run stores each step at 320 px and 1280 px; Caddy serves it at `/gallery/<sha>/`. The default locale runs on every build, the other three nightly.
- **Feedback:** testers leave notes with the *Feedback* button. A Claude Code session fetches open items as Markdown with `GET /feedback/export` and closes each with `POST /feedback/{id}/close?ref=<commit>` (bearer `SCHULKERN_FEEDBACK_TOKEN`, kept in the owner's local environment). `schulkern feedback export` and `schulkern feedback close <id> --ref <commit>` do the same on the host.
