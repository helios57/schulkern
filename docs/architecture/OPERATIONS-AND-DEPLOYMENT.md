# Production Operations, Deployment, Security Headers & Runbooks

This document covers everything needed to deploy, secure, back up, monitor and operate **Schulkern** for one Swiss private school on a small server. Rationale: [ADR-01, ADR-02, ADR-20, ADR-21](../DECISIONS.md). One binary, one database, one systemd unit, plain shell commands.

---

## 1. Reference Production Topology (`1–2 vCPU / 1–2 GB RAM`)

```text
Internet (HTTPS :443)
   │
   ▼
[Caddy 2]  automatic Let's Encrypt · access log with token redaction
   │       (alternative: Go autocert directly on :443)
   ▼
[schulkern]  systemd user `schulkern` · one static Go binary · < 40 MB idle RSS
   ├──► PostgreSQL 18  local Unix socket /run/postgresql
   │       roles: schulkern_app (application) · schulkern_audit_owner (owns schema `audit`)
   └──► /var/lib/schulkern/blobs/  0750 schulkern:schulkern · content-addressed files (PDFs, uploads)
```

### PostgreSQL 18 Tuning for a 1–2 GB Host
```ini
listen_addresses = ''              # Unix socket only — no TCP port exposed
max_connections = 30               # pgxpool MaxConns = 16 + 2 dedicated LISTEN/relay conns + admin
shared_buffers = 256MB
effective_cache_size = 768MB
work_mem = 4MB
maintenance_work_mem = 64MB
random_page_cost = 1.1             # SSD
timezone = 'Europe/Zurich'
```

### Health-Data Access Log Separation (ADR-08)
- The schema `audit` is owned by the role `schulkern_audit_owner`, which never logs in from the application.
- `schulkern_app` holds only `EXECUTE` on `audit.append(actor, action, subject, purpose, details)`, a `SECURITY DEFINER` function that computes `entry_hash = sha256(prev_hash || canonical_entry)` under an advisory lock. It has **no** `SELECT`, `UPDATE` or `DELETE` on `audit.*`.
- The DPO reads entries through `audit.read_for_dpo(...)`, which itself writes a log entry, and through `VerifyChain()`.
- `schulkern backup` exports the day's entries as a separate file off-host. Tampering in the live DB is therefore detectable both by the chain and by comparison with the off-host copy.
- This is good practice, not a legal duty at school scale (ADR-08). The school's DPO confirms that it is adequate.

---

## 2. Environment Variable Contract (No Config Files)

`schulkern` refuses to boot (fail-closed) if a required production variable is missing or insecure (e.g. an `http://` base URL in production).

| Variable | Required | Description |
| :--- | :--- | :--- |
| `SCHULKERN_ENV` | Yes | `production` \| `development`. Never enables auth bypasses; only relaxes TLS/cookie strictness on `localhost`. |
| `SCHULKERN_BASE_URL` | Yes | Canonical HTTPS origin, e.g. `https://portal.example-school.ch`. Sets `wsgrpc.AllowedOrigins` and the WebAuthn `RPID` / `RPOrigins`. |
| `SCHULKERN_LISTEN_ADDR` | No | Default `127.0.0.1:8080` (behind Caddy). |
| `SCHULKERN_DB_URL` | Yes | e.g. `postgres:///schulkern?host=/run/postgresql`. |
| `SCHULKERN_FIELD_KEYS` | Yes | Versioned 256-bit hex keys for `AES-256-GCM` (health tier + TOTP secrets): `v2:<64-hex>,v1:<64-hex>`. The first key encrypts; all keys decrypt. |
| `SCHULKERN_BLOB_DIR` | Yes | e.g. `/var/lib/schulkern/blobs`. |
| `SCHULKERN_SMTP_URL` / `SCHULKERN_SMTP_FROM` | Yes | e.g. `smtps://user:pass@smtp.provider.ch:465` (Mailpit `smtp://127.0.0.1:1025` in tests). |
| `SCHULKERN_OPERATOR_EMAIL` | Yes | Recipient of operational alerts (§5). |
| `SCHULKERN_BACKUP_TARGET` / `SCHULKERN_BACKUP_AGE_RECIPIENT` | Yes | Off-site target in CH/EU (SFTP or S3-compatible URL, ADR-21) and the `age` public key used to encrypt backups. |
| `GOOGLE_OAUTH_CLIENT_ID` / `_SECRET` | Opt | Shows *"Continue with Google"*. |
| `MICROSOFT_OAUTH_CLIENT_ID` / `_SECRET` | Opt | Shows *"Continue with Microsoft"*. |
| `M365_TENANT_ID` / `_CLIENT_ID` / `_SECRET` | Opt | Enables OS Microsoft 365 sync (ADR-17). |
| `SCHULKERN_VAPID_PRIVATE_KEY` | Opt | Enables Web Push (`REQ-TECH-RPC-009`). |

---

## 3. HTTP Security Headers (Ported from `lernja-gateway`)

Every response sets this baseline before handlers run:

- **`Content-Security-Policy`:** `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self' wss:; manifest-src 'self'; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests`
- **`Strict-Transport-Security`:** `max-age=63072000; includeSubDomains`
- **`X-Content-Type-Options`:** `nosniff`
- **`Referrer-Policy`:** `strict-origin-when-cross-origin` (`no-referrer` on `/auth/*` token pages)
- **`Permissions-Policy`:** `camera=(), microphone=(), geolocation=(), payment=(), usb=()`
- **`Cross-Origin-Opener-Policy`:** `same-origin` · **`Cross-Origin-Resource-Policy`:** `same-origin`

---

## 4. Install, Provisioning, Upgrade & Rollback

1. **Install (`REQ-TECH-OPS-001`):** check the release SHA-256 → install PostgreSQL 18 (PGDG) → create the OS user `schulkern` and the DB roles → copy the binary to `/usr/local/bin/schulkern` → install `schulkern.service` (`ProtectSystem=strict`, `NoNewPrivileges=yes`, `PrivateTmp=yes`, `ReadWritePaths=/var/lib/schulkern`) and an environment file (`0600`) → configure Caddy → `systemctl enable --now schulkern` (migrations run on start).
2. **Initialise the school (`REQ-TECH-OPS-003`):** `schulkern init --school-name "…" --admin-email …` (once per installation; the base URL comes from `SCHULKERN_BASE_URL`). Several schools on one server = one installation each: own database, own blob directory, own environment file, own systemd instance `schulkern@<school>.service` (ADR-02). The first admin receives an invitation. The school enters its own QR-IBAN in the admin UI, and the operator never has an app account.
3. **Upgrade (`REQ-TECH-OPS-002`):** `schulkern backup --tag pre-upgrade` → replace the binary → `systemctl restart schulkern`. On start, migrations run under `pg_advisory_lock`, and `/readyz` turns green.
4. **Rollback:** copy back the previous binary and restart it. This works because every release's schema is compatible with the previous binary (`REQ-TECH-DB-009`). A restore from the pre-upgrade backup is only needed if a release broke this rule.
5. **Probes:** `/healthz` = process alive; `/readyz` = DB reachable, migrations current, blob dir writable, disk > 10 % free.

---

## 5. Backups, Alerts, Key Rotation & Incidents

1. **Backups (`REQ-TECH-OPS-004`):** `schulkern backup` = `pg_dump -Fc` + blob directory sync + daily audit export, encrypted with `age` and uploaded to the Swiss off-site target. A built-in scheduler runs it hourly `07:00–18:00` on school days and nightly otherwise, keeping 48 hourly + 35 daily copies (**RPO ≤ 1 h**). The database of a 300-student school is small (< 1 GB), so `pg_dump` takes seconds, and WAL archiving is unnecessary.
2. **Restore test:** a weekly job restores the latest dump into a scratch database, checks row counts, blob hashes and the audit chain, and emails the result. CI also rehearses a full install and restore on a fresh container for every release ([ADR-25](../DECISIONS.md)).
3. **GeBüV 10-year retention** is fulfilled by the **live archive** (finalized invoices, credit notes, camt files are never deleted before expiry) plus a **year-end export** (`schulkern export-fiscal-year 2026`) that finance hands to its fiduciary/archive. Backups are not the archive.
4. **Alerts (`REQ-TECH-OPS-005`):** a built-in watchdog job emails `SCHULKERN_OPERATOR_EMAIL` when: the last backup is older than 26 h, disk free < 15 %, a background job dead-letters, a `CiphertextAADFailure` or audit chain break occurs (also sent to the DPO), or the TLS certificate expires in < 14 days. `/metrics` (Prometheus format) is available for operators who already run monitoring, but it is not required.
5. **Field key rotation:** prepend `v(N+1):<new-key>` to `SCHULKERN_FIELD_KEYS`, restart, run `schulkern rotate-keys` (re-encrypts rows with their original AAD), then remove `vN` once no row uses it.
6. **Incident runbook (`REQ-TECH-OPS-008`):** `schulkern revoke-all-sessions` closes every socket with `1008` in < 1 s → take a disk/DB snapshot → the DPO exports the affected scope from both audit trails → notify the EDÖB and families using the templates if required (Art. 24 nDSG). Direct production DB access always has a written reason that is shared with the DPO.
7. **Repository hygiene:** never commit real school names, domains, IBANs or personal data. Use *Freie Schule Aare* and `@example.ch` / `@demo.schulkern.test`.
