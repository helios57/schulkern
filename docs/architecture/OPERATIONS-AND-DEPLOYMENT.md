# Production Operations, Deployment, Security Headers & Runbooks

This specification contains everything required to deploy, secure, back up, monitor, and operate **Schulkern** in production for a Swiss private school on minimal hardware.

---

## 1. Reference Production Topology (`1–2 vCPU / 1–2 GB RAM`)

```text
Internet (HTTPS :443 TCP + optional HTTP/3 WebTransport :443 UDP)
   │
   ▼
[Caddy 2] (or direct Go autocert TLS; automatic Let's Encrypt; access-log token redaction)
   │
   ▼
[schulkern] (systemd user: schulkern; single static Go 1.27 binary, < 40 MB idle RSS)
   ├──► PostgreSQL 18 (local Unix domain socket /run/postgresql, user: schulkern_app)
   ├──► /var/lib/schulkern/blobs/ (0750 schulkern:schulkern — immutable SHA-256 content store)
   └──► /var/log/schulkern-audit/ (append-only socket/pipe to schulkern-audit daemon/user — Art. 4 Abs. 5 DSV)
```

### PostgreSQL 18 Minimal-Hardware Tuning (`1–2 GB RAM` Host)
```ini
listen_addresses = ''              # Local Unix socket only — zero TCP port exposure
max_connections = 40               # Go pgxpool MaxConns = 16 + 2 dedicated LISTEN/relay conns
shared_buffers = 256MB
effective_cache_size = 768MB
work_mem = 4MB
maintenance_work_mem = 64MB
wal_compression = zstd
random_page_cost = 1.1             # SSD
timezone = 'Europe/Zurich'
```

### OS-Level Separation for Art. 4 Abs. 5 DSV Health Audit Sink
To satisfy **Art. 4 Abs. 5 DSV** (*"getrennt vom System, in welchem die Personendaten bearbeitet werden"*) on a single physical host without adding a second database server:
1. A tiny companion mode (`schulkern audit-sink`, ~5 MB RSS) runs under a dedicated Linux user **`schulkern_audit`** owning `/var/lib/schulkern-audit/` (`0700 schulkern_audit:schulkern_dpo`).
2. The main `schulkern` process (`user: schulkern`) has **zero filesystem read/write/delete permissions** on `/var/lib/schulkern-audit/`; it can only append signed entries over a write-only local Unix socket (`/run/schulkern-audit/ingest.sock`) and query chain summaries through a read-only DPO-authenticated verification socket.
3. Each entry embeds `prev_sha256` and `hmac_sha256` (key held only by `schulkern_audit`), with optional nightly upload to a Swiss S3 Object-Lock (`COMPLIANCE` WORM, `>= 366 days`) bucket. Even full compromise of the `schulkern` app user or PostgreSQL DBA cannot alter or erase past health-access logs.

---

## 2. Environment Variable Contract (`12-Factor`, Zero Config Files Required)

`schulkern` refuses to boot (`fail-closed`) if any required production variable is missing or insecure:

| Variable | Required | Description & Validation |
| :--- | :--- | :--- |
| `SCHULKERN_ENV` | Yes | `production` \| `staging` \| `development` (NEVER enables auth bypasses; controls TLS/cookie strictness on `localhost` dev only). |
| `SCHULKERN_BASE_URL` | Yes | Canonical HTTPS origin, e.g. `https://portal.beispielschule.ch` (sets `wsgrpc.AllowedOrigins` and WebAuthn `RPID` / `RPOrigins`). |
| `SCHULKERN_LISTEN_ADDR` | No | Default `127.0.0.1:8080` (behind Caddy) or `:443` (direct TLS). |
| `SCHULKERN_WEBTRANSPORT_ADDR` | No | Optional `:443` UDP listener for HTTP/3 WebTransport (`wsgrpc/v2/webtransport`). |
| `SCHULKERN_DB_URL` | Yes | PostgreSQL 18 DSN (`postgres:///schulkern?host=/run/postgresql`). |
| `SCHULKERN_FIELD_KEYS` | Yes | Versioned 256-bit hex keys for `AES-256-GCM` health/TOTP encryption: `v2:<64-hex>,v1:<64-hex>` (first key encrypts new writes; all listed keys decrypt for online key rotation). |
| `SCHULKERN_AUDIT_SOCKET` | Yes | Path to separated DSV audit sink Unix socket (`/run/schulkern-audit/ingest.sock`). |
| `SCHULKERN_BLOB_DIR` | Yes | Path to content-addressed immutable blob directory (`/var/lib/schulkern/blobs`). |
| `SCHULKERN_SMTP_URL` | Yes | Swiss SMTP endpoint (`smtps://user:pass@smtp.provider.ch:465` or `smtp://127.0.0.1:1025` for Mailpit in E2E) + `SCHULKERN_SMTP_FROM`. |
| `GOOGLE_OAUTH_CLIENT_ID` / `_SECRET` | Opt | Enables *"Continue with Google"* button when set. |
| `MICROSOFT_OAUTH_CLIENT_ID` / `_SECRET` | Opt | Enables *"Continue with Microsoft"* login when set. |
| `M365_TENANT_ID` / `CLIENT_ID` / `SECRET` | Opt | Enables async OS Microsoft Graph Education & Class Team sync when set. |
| `SCHULKERN_VAPID_PRIVATE_KEY` | Opt | P-256 private key (PEM) enabling Web Push (`REQ-TECH-RPC-009`); the public key is derived automatically. |
| `BEXIO_CLIENT_ID` / `_SECRET` | Opt | Enables the Bexio OAuth2 export adapter. |

---

## 3. HTTP Security Headers (Ported from `lernja-gateway`)

Every HTTP response emitted by `schulkern` sets a strict, fail-closed security header baseline before delegating to handlers:

- **`Content-Security-Policy`:** `default-src 'self'; script-src 'self'; script-src-elem 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' wss:; manifest-src 'self'; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests`
- **`Strict-Transport-Security`:** `max-age=63072000; includeSubDomains; preload`
- **`X-Content-Type-Options`:** `nosniff`
- **`X-Frame-Options`:** `DENY`
- **`Referrer-Policy`:** `strict-origin-when-cross-origin` (and `no-referrer` on `/auth/*` magic-link/invite confirmation pages so tokens never leak via `Referer`)
- **`Permissions-Policy`:** `accelerometer=(), autoplay=(), camera=(), display-capture=(), geolocation=(), gyroscope=(), microphone=(), payment=(), usb=()`
- **`Cross-Origin-Opener-Policy`:** `same-origin`
- **`Cross-Origin-Resource-Policy`:** `same-origin`

---

## 4. Install, Tenant Provisioning, Upgrades & Rollback

1. **Install (`REQ-TECH-OPS-001`):** Verify the release checksum and signature → install PostgreSQL 18 (PGDG) → create the `schulkern` and `schulkern_audit` users → install the binary to `/usr/local/bin/schulkern` → install the systemd units (`schulkern.service`, `schulkern-audit.service`) with `ProtectSystem=strict`, `NoNewPrivileges=yes`, `PrivateTmp=yes`, `ReadWritePaths=` limited to the blob/log directories → configure Caddy → `schulkern migrate` → `schulkern tenant create ...`.
2. **Tenant provisioning (`REQ-TECH-OPS-003`):** `schulkern tenant create --name --base-url --admin-email` creates the tenant, default policies and the first `SCHOOL_ADMIN` invitation. The operator never receives an application account. The school enters its creditor bank details (QR-IBAN) itself in the admin UI.
3. **Upgrade (`REQ-TECH-OPS-002`):** `schulkern upgrade --to <version>` performs: verify signature → `backup --tag pre-upgrade` → stop old process → migrate (expand only) → start new process → wait for `/readyz` (60 s). If `/readyz` fails, it restarts the previous binary automatically, which is safe because contract migrations only ship one release later (`REQ-TECH-DB-009`).
4. **Readiness:** `/healthz` = process alive; `/readyz` = DB reachable, migrations current, audit socket writable, blob dir writable, free disk > 15%.

## 5. Backup, Restore Drill, Key Rotation & Breach Runbook

1. **Automated Encrypted Backups (`RPO <= 15 min` WAL / Daily Snapshot, `RTO < 15 min`):**
   - `schulkern backup` runs `pg_dump -Fc` + incremental sync of immutable content-addressed `blobs/` and `schulkern-audit/` logs, encrypts the archive with `age` / AES-256-GCM, and uploads to a Swiss off-site S3/SFTP target (retaining 10-year GeBüV fiscal snapshots).
   - **CI Restore Verification:** Every CI pipeline executes a full backup → wipe → restore → hash-verification & smoke-test cycle so backups are proven restorable.
2. **Zero-Downtime Field Encryption Key Rotation:**
   - Prepend `v(N+1):<new-64-hex>` to `SCHULKERN_FIELD_KEYS` and restart. New writes immediately use `key_version = N+1`. Run `schulkern rotate-keys` background job to re-seal rows with `key_version < N+1` (preserving original `AAD`), then remove `vN` once `MIN(key_version) == N+1`.
3. **Art. 24 nDSG Data Breach Readiness:**
   - Prometheus alerts monitor `wsgrpc` `ConnectionsRejected` (CSWSH spikes), `AuthRejected`, `AuditIntegrityAlert`, and `CiphertextAADFailure`. An admin/DPO emergency command (`schulkern revoke-all-sessions`) revokes every active session and cuts all live WebSockets (`1008`) in `< 1 second`.
4. **Pre-Open-Source Repository Hygiene:**
   - Because Schulkern is developed under the **MIT License** while awaiting school approval before switching the GitHub repository to public, **zero real school names, real domains, real IBANs, or real student/parent names** may ever be committed to Git history, seed files, or test fixtures (use synthetic fixtures like *Freie Schule Aare* and `@example.ch` / `@demo.schulkern.test`).

---

## 6. Monitoring & Alert Thresholds (`REQ-TECH-OPS-005`)

| Alert | Threshold | Recipient |
| :--- | :--- | :--- |
| Outbox lag | `> 5 s` for 1 min | Operator |
| Job dead letters | `> 0` new in 15 min | Operator |
| SMTP hard bounces | `> 5%` of sends in 1 h | Operator + school admin dashboard |
| `AuditIntegrityAlert` / `CiphertextAADFailure` | any | Operator + DPO |
| TLS certificate expiry | `< 14 days` | Operator |
| Last successful backup | `> 26 h` | Operator |
| Go RSS | `> 250 MB` for 5 min | Operator |
| Disk free | `< 15%` | Operator |
