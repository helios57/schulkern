# Operations & Deployment

Deploy, secure, back up and monitor one school's installation, and run the test instance. Rationale: [ADR-01, ADR-02, ADR-20, ADR-21, ADR-25](../DECISIONS.md). One container image, one database, TLS in front.

## 1. Topology (`1–2 vCPU / 1–2 GB RAM`)

```text
Internet (HTTPS :443)
   ▼
[TLS in front]  cluster ingress + cert-manager (Let's Encrypt) · own VM: Caddy
   ▼  plain HTTP :8080
[schulkern]  one container · static Go binary · read-only root fs · CPU/memory limit · < 40 MB idle RSS
   ├──► PostgreSQL 18  own pod on local storage, reachable only from the app (network policy) · own VM: Unix socket
   │       roles: schulkern_app · schulkern_audit_owner (owns schema `audit`)
   ├──► blob volume    content-addressed files (PDFs, uploads)
   └──► backup volume  written by the backup CronJob, mirrored off-site by the cluster
```

```ini
# postgresql.conf for a 1–2 GB host
max_connections = 30               # pgxpool 16 + LISTEN/relay + admin
shared_buffers = 256MB
effective_cache_size = 768MB
work_mem = 4MB
maintenance_work_mem = 64MB
random_page_cost = 1.1
timezone = 'Europe/Zurich'
```

**Access-log separation (ADR-08):** `schulkern_audit_owner` owns schema `audit` and never logs in from the app. Its DDL is frozen and applied once as superuser by the database bootstrap (the bootstrap Job in `deploy/k8s/`; `install.sh` on an own VM), never by the app's migrations. `schulkern_app` has no table privilege on `audit.*`, only `EXECUTE` on five `SECURITY DEFINER` functions:

| Function | Purpose |
| :--- | :--- |
| `append(actor, action, subject, purpose, details)` | Adds an entry with `entry_hash = sha256(prev_hash ‖ canonical_entry)` under an advisory lock. Callers keep the transaction short, because the lock serialises health access |
| `read_for_dpo(...)` | DPO viewer; itself logged |
| `verify_chain()` | Chain check for the DPO and the watchdog |
| `export_since(seq)` | Daily export into the backup volume and backups |
| `prune(before)` | Retention; leaves a checkpoint row |

The daily export makes tampering detectable twice: by the chain and by comparison.

## 2. Environment (No Config Files)

`schulkern` refuses to boot if a required variable is missing or insecure (e.g. an `http://` base URL in production). There is one binary; `SCHULKERN_ENV` decides what is switched on. On the cluster every value comes from the cluster's secret store, synced into the namespace as one Kubernetes Secret; the registry push token is the only secret in GitHub.

| Variable | Required | Description |
| :--- | :--- | :--- |
| `SCHULKERN_ENV` | Yes | `production` \| `test` \| `development`. `test` enables feedback, the gallery, `demo-seed` and tester binding (§6) and is refused on a database that was initialised for production. None of them bypasses auth. |
| `SCHULKERN_FEATURES` | Yes | Enabled features, e.g. `epochs` or `epochs,schedules,absences,meals` ([ADR-24](../DECISIONS.md)). |
| `SCHULKERN_BASE_URL` | Yes | Canonical HTTPS origin; sets `AllowedOrigins` and the WebAuthn `RPID`. |
| `SCHULKERN_LISTEN_ADDR` | No | Plain HTTP; default `127.0.0.1:8080`, the container sets `:8080`. TLS always terminates in front. |
| `SCHULKERN_TRUSTED_PROXIES` | Opt | Networks whose `X-Forwarded-For` is trusted for the per-IP rate limits (the ingress); default loopback. |
| `SCHULKERN_METRICS_ADDR` | Opt | Loopback address for `/metrics` (Prometheus text); never exposed through the ingress. |
| `SCHULKERN_DB_URL` | Yes | e.g. `postgres://schulkern_app@postgres:5432/schulkern` (own VM: `postgres:///schulkern?host=/run/postgresql`). |
| `SCHULKERN_FIELD_KEYS` | Yes | `v2:<64-hex>,v1:<64-hex>` for `AES-256-GCM` (health tier, TOTP). First encrypts, all decrypt. Kept in the secret store plus an offline copy (§5). |
| `SCHULKERN_BLOB_DIR` | Yes | e.g. `/data/blobs`. |
| `SCHULKERN_BACKUP_DIR` | Yes | The backup volume, e.g. `/data/backups` (§5). |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASSWORD` / `SMTP_FROM` | Yes | Outgoing mail (Mailpit in tests). |
| `SCHULKERN_OPERATOR_EMAIL` | Yes | Recipient of alerts (§5). |
| `SCHULKERN_ROSTER_URL` / `_ROSTER_TOKEN` | Opt | Scheduled HTTPS fetch of the roster CSVs (`RosterSource`, nightly); upload works without it. |
| `GOOGLE_OAUTH_*`, `MICROSOFT_OAUTH_*` | Opt | Client ID/secret (Microsoft also the tenant ID); shows *Continue with Google/Microsoft*. |
| `M365_TENANT_ID` / `_CLIENT_ID` / `_SECRET` | Opt | Graph access for the `m365` feature (ADR-17). |
| `SCHULKERN_VAPID_PRIVATE_KEY` | Opt | Web Push (`REQ-TECH-RPC-009`). |
| `SCHULKERN_TESTERS` / `_FEEDBACK_TOKEN` | Test only | `email:persona,…` binding of real mailboxes to demo personas, and the bearer token for the feedback endpoints (§6). |
| `SCHULKERN_BACKUP_TARGET` / `_BACKUP_AGE_RECIPIENT` | Own VM only | Off-site SFTP target in CH/EU (ADR-21) and the `age` public key (§4.9). |

## 3. HTTP Security Headers (Ported from `lernja-gateway`)

- **`Content-Security-Policy`:** `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self' wss:; manifest-src 'self'; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests`
- **`Strict-Transport-Security`:** `max-age=63072000; includeSubDomains`
- **`X-Content-Type-Options`:** `nosniff` · **`Referrer-Policy`:** `strict-origin-when-cross-origin` (`no-referrer` on `/auth/*`)
- **`Permissions-Policy`:** `camera=(), microphone=(), geolocation=(), payment=(), usb=()`
- **`Cross-Origin-Opener-Policy`** and **`Cross-Origin-Resource-Policy`:** `same-origin`

Uploaded school logos are served as images with their own `Content-Security-Policy: sandbox` and `nosniff`.

## 4. CI, Roll-Out, Upgrade, Rollback

1. **CI:** GitHub Actions runs every gate ([AGENTS.md §6](../../AGENTS.md)) on each push to `main`. A green build becomes one container image (static binary, `FROM scratch`; build ID = short commit SHA via `-ldflags`), pushed to the owner's container registry as `:<sha>`; a release also gets `:<semver>`. The test image `:<sha>-test` is the same image plus one layer with the screenshot gallery (§6).
2. **Manifests:** `deploy/k8s/` (kustomize). `base/`: the app deployment (`Recreate` strategy, probes, resource limits, read-only root filesystem), the PostgreSQL 18 pod with the config above, ingress, network policy (only the ingress reaches the app, only the app reaches PostgreSQL), the bootstrap Job and the backup and restore-test CronJobs. `overlays/test` and `overlays/production` set image tag + digest and env. Host names and secrets are supplied by the hosting project and are not stored in this repository. Rules from the hosting project's validation: every image is pinned by tag and digest (`name:1.2.3@sha256:…`); no remote bases or charts; no `Namespace` object (the hosting project sets it); the network policy allows ingress only from the ingress controller to the app port, app → PostgreSQL, and egress for DNS and SMTP only.
3. **Roll-out:** a build is rolled out by bumping its tag + digest in an overlay; the hosting project syncs the folder to the cluster (GitOps, ArgoCD). `overlays/test` moves with every build worth testing. `overlays/production` moves only after the users accepted the test build: the owner approves that bump, which is the acceptance ([ADR-25](../DECISIONS.md)), recorded in [PLAN.md → Status](../PLAN.md).
4. **Bootstrap (`REQ-TECH-OPS-001`):** the bootstrap Job creates the DB roles and applies the frozen `audit` DDL as superuser; the first start runs the migrations. `SCHULKERN_FIELD_KEYS` is generated once into the secret store, and the operator keeps an offline copy; without it a restored health tier is unreadable. CI rehearses the same manifests on a throwaway cluster (or plain containers) for every release, so they cannot rot.
5. **Initialise (`REQ-TECH-OPS-003`):** `schulkern init --school-name "…" --admin-email …`, once, as a one-off Job. Several schools = one namespace each (ADR-02). The school enters its own QR-IBAN in the UI; the operator never has an app account.
6. **Upgrade (`REQ-TECH-OPS-002`):** `schulkern backup --tag pre-upgrade` → new tag + digest → the pod is replaced; migrations run under `pg_advisory_lock`, then `/readyz` turns green.
7. **Rollback:** the previous tag + digest; every schema stays compatible with the previous release (`REQ-TECH-DB-009`).
8. **Probes:** `/healthz` = alive; `/readyz` = DB reachable, migrations current, blob dir writable, disk > 10 % free.
9. **Own VM (optional, built only when a school needs it):** `deploy/install.sh` sets up PostgreSQL 18 on a Unix socket, a hardened systemd unit and Caddy, and `schulkern backup` then encrypts with `age` and uploads with `sftp`. Same binary, same variables.

**Inputs (once, before Phase 0 can roll out):** from the hosting project: the namespace, DNS name and TLS, the registry push token (a GitHub secret) and the secret-store entries; from the owner: the SMTP relay and sender, the Microsoft/Google OAuth client registrations and the tester list. Open questions are tracked in [PLAN.md → Status](../PLAN.md).

## 5. Backups, Alerts, Keys, Incidents

1. **Backups (`REQ-TECH-OPS-004`):** `schulkern backup` = `pg_dump -Fc --exclude-schema=audit` + `audit.export_since` + blob sync into `SCHULKERN_BACKUP_DIR`, as a CronJob (the release binary inside the PostgreSQL 18 image, which provides `pg_dump`): hourly `07:00–18:00` on weekdays, nightly otherwise; keeps 48 hourly + 35 daily (**RPO ≤ 1 h**). Each run is recorded in the database for the watchdog. The cluster's existing mirror job encrypts the backup volume and copies it off-site (CH/EU, ADR-21). A 300-student DB is < 1 GB, so no WAL archiving.
2. **Restore test:** a weekly CronJob restores the latest local dump into a scratch database and checks row counts, blob hashes and the audit chain; the result is emailed. CI rehearses bootstrap and a full restore for every release. Before real data is stored, one restore from the off-site mirror is rehearsed with the hosting project.
3. **GeBüV:** the live archive (finalized vouchers never deleted before expiry) plus `schulkern export-fiscal-year <year>` for the fiduciary. Backups are not the archive.
4. **Alerts (`REQ-TECH-OPS-005`):** the watchdog emails the operator when the last backup is > 26 h old, disk free < 15 %, a job dead-letters, an AAD failure or audit-chain break occurs (also to the DPO), or the certificate expires in < 14 days.
5. **Key rotation:** prepend `v(N+1):<key>` to `SCHULKERN_FIELD_KEYS` in the secret store, restart, `schulkern rotate-keys` (re-encrypts rows of disabled features too), then drop `vN` and refresh the offline copy.
6. **Incidents (`REQ-TECH-OPS-008`):** `schulkern revoke-all-sessions` (all sockets close with `1008`, live) → snapshot → the DPO exports the affected scope from both audit trails → notify the EDÖB and families with the templates if required (Art. 24 nDSG). Direct production DB access always has a written reason shared with the DPO.
7. **Locked-out sole admin:** `schulkern recover-admin` ([AUTH §4](AUTH-AND-SECURITY.md)).

Operator commands (`init`, `backup`, `rotate-keys`, `revoke-all-sessions`, `recover-admin`, `feedback …`) run as one-off Jobs with the release image.

## 6. Test Instance ([ADR-25](../DECISIONS.md))

- **Where:** on the owner's Kubernetes cluster in Switzerland, run by the hosting project: `overlays/test` with `SCHULKERN_ENV=test` and all features enabled (feature-alone runs happen in CI, not here).
- **Data:** `schulkern demo-seed` loads the synthetic *Spiel-Schule* and the personas, including the weekly time windows, five epochs and a catalog of released offerings for the current epoch (some with module rules, topics and learning goals, plus a few drafts of the teacher persona). From Phase 2 it has the size of a real school (`REQ-TECH-QA-011`): about 50 students, 60–80 released offerings per epoch with one study-time offering per time window, 12–14 enrolments per student with a login, and a finished first epoch with completion sheets. A nightly job re-seeds the domain tables only; it keeps `feedback_items` and the testers' `users` and `auth_*` rows. Never real data.
- **Testers:** `SCHULKERN_TESTERS` binds each tester's real mailbox to a persona; login is a real magic link plus TOTP ([AUTH §1](AUTH-AND-SECURITY.md)).
- **Screenshot gallery:** the Playwright journey run stores each step at 320 px and 1280 px in the default locale; the test image carries them and the app serves them at `/gallery/<sha>/` (test only). The other three locales run nightly and stay CI artifacts; testers check translations by switching the language on the test instance.
- **Feedback:** testers leave notes with the *Feedback* button. A Claude Code session fetches open items as Markdown with `GET /feedback/export` and closes each with `POST /feedback/{id}/close?ref=<commit>` (bearer `SCHULKERN_FEEDBACK_TOKEN`, kept in the owner's local environment). `schulkern feedback export` and `schulkern feedback close <id> --ref <commit>` do the same as a one-off Job.
