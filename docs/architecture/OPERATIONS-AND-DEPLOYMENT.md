# Operations & Deployment

Deploy, secure, back up and monitor one school's installation, and run the test instance. Two ways to run the same image: a school's own server with Docker Compose (`deploy/compose.production.yaml`; the partner school's production, step by step in the [README](../../README.md#-installation)) and the kustomize manifests of `deploy/k8s/` (the test and demo instance on the owner's cluster). Rationale: [ADR-01, ADR-02, ADR-20, ADR-21, ADR-25](../DECISIONS.md). One container image, one database, TLS in front.

## 1. Topology (`1–2 vCPU / 1–2 GB RAM`)

```text
Internet (HTTPS :443)
   ▼
[TLS in front]  cluster ingress + cert-manager (Let's Encrypt) · Compose: the host's reverse proxy · own VM: Caddy
   ▼  plain HTTP :8080
[schulkern]  one container · static Go binary · non-root · read-only root fs · emptyDir /tmp · CPU/memory limit
   ├──► PostgreSQL 18  own pod on local storage (volume at /var/lib/postgresql), reachable only from the app and its jobs · own VM: Unix socket
   │       roles: schulkern_app · schulkern_audit_owner (owns schema `audit`)
   ├──► blob volume    content-addressed files (PDFs, uploads)
   └──► backup volume  written by the backup CronJob (Compose: the backup service), mirrored off-site by the cluster (Compose: by the school)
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

**Access-log separation (ADR-08):** `schulkern_audit_owner` owns schema `audit` and never logs in from the app. Its DDL is versioned and applied as superuser by `schulkern bootstrap` (§4.4), never by the app's migrations. The roles exist from Phase 0; the `audit` DDL arrives with its first user, the health tier. `schulkern_app` has no table privilege on `audit.*`, only `EXECUTE` on five `SECURITY DEFINER` functions:

| Function | Purpose |
| :--- | :--- |
| `append(actor, action, subject, purpose, details)` | Adds an entry with `entry_hash = sha256(prev_hash ‖ canonical_entry)` under an advisory lock. Callers keep the transaction short, because the lock serialises health access |
| `read_for_dpo(...)` | DPO viewer; itself logged |
| `verify_chain()` | Chain check for the DPO and the watchdog |
| `export_since(seq)` | Daily export into the backup volume and backups |
| `prune(before)` | Retention; leaves a checkpoint row |

The daily export makes tampering detectable twice: by the chain and by comparison.

## 2. Environment (No Config Files)

`schulkern` refuses to boot if a required variable is missing or insecure (e.g. an `http://` base URL outside `development`). There is one release binary; `SCHULKERN_ENV` decides what is switched on. On the cluster every value comes from the cluster's secret store, synced into the namespace as one Kubernetes Secret; the registry push token is the only secret in GitHub.

| Variable | Required | Description |
| :--- | :--- | :--- |
| `SCHULKERN_ENV` | Yes | `production` (a school's installation) \| `test` (the test instance: feedback, the gallery, `demo-seed` and tester binding, §6; refused on a database that was initialised for production) \| `development` (a developer machine or a journey run: an `http://127.0.0.1` base URL is accepted, and mail to the reserved demo domains is delivered to the configured SMTP host, i.e. Mailpit). None of them bypasses auth; the settable clock exists only in the separate `schulkern-e2e` build ([ADR-11](../DECISIONS.md)). |
| `SCHULKERN_FEATURES` | Yes | Enabled features, e.g. `epochs` or `epochs,schedules,absences,meals` ([ADR-24](../DECISIONS.md)). |
| `SCHULKERN_BASE_URL` | Yes | Canonical HTTPS origin; sets `AllowedOrigins` and the WebAuthn `RPID`. |
| `SCHULKERN_LISTEN_ADDR` | No | Plain HTTP; default `127.0.0.1:8080`, the container sets `:8080`. TLS always terminates in front. |
| `SCHULKERN_TRUSTED_PROXIES` | Opt | Networks whose `X-Forwarded-For` is trusted for the per-IP rate limits (the ingress); default loopback. |
| `SCHULKERN_METRICS_ADDR` | Opt | Loopback address for `/metrics` (Prometheus text); never exposed through the ingress. |
| `SCHULKERN_DB_URL` | Yes | e.g. `postgres://schulkern_app@postgres:5432/schulkern` (own VM: `postgres:///schulkern?host=/run/postgresql`); the user is always `schulkern_app`. |
| `SCHULKERN_BOOTSTRAP_DB_URL` | Bootstrap Job only | The superuser's DSN for `schulkern bootstrap` (§4.4); same database as `SCHULKERN_DB_URL`, never given to the app. |
| `SCHULKERN_FIELD_KEYS` | Yes | `v2:<64-hex>,v1:<64-hex>` for `AES-256-GCM` (health tier, TOTP). First encrypts, all decrypt. Kept in the secret store plus an offline copy (§5). |
| `SCHULKERN_BLOB_DIR` | Yes | e.g. `/data/blobs`. |
| `SCHULKERN_BACKUP_DIR` | Yes | The backup volume, e.g. `/data/backups` (§5). |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASSWORD` / `SMTP_FROM` | Yes | Outgoing mail (Mailpit in tests). In `test` and `production`, mail to `@example.ch` and `@demo.schulkern.test` is recorded but never sent (`REQ-TECH-DB-007`). |
| `SCHULKERN_OPERATOR_EMAIL` | Yes | Recipient of alerts (§5). |
| `SCHULKERN_ROSTER_URL` / `_ROSTER_TOKEN` | Opt | Scheduled HTTPS fetch of the roster CSVs (`RosterSource`, nightly); upload works without it. |
| `GOOGLE_OAUTH_CLIENT_ID` / `_CLIENT_SECRET`, `MICROSOFT_OAUTH_CLIENT_ID` / `_CLIENT_SECRET` / `_TENANT_ID` | Opt | The school's OAuth clients (set together; the Microsoft tenant ID is the tenant's GUID, never `common`, `organizations` or `consumers`); redirect URIs `<SCHULKERN_BASE_URL>/auth/oauth/google/callback` and `…/microsoft/callback`. A configured provider is offered on the login page and the invitation once the school switches it on (`UJ-17.S22`); never on the demo instance. |
| `M365_TENANT_ID` / `_CLIENT_ID` / `_SECRET` | Opt | Graph access for the `m365` feature (ADR-17). |
| `SCHULKERN_VAPID_PRIVATE_KEY` | Opt | Web Push (`REQ-TECH-RPC-009`). |
| `SCHULKERN_TESTERS` / `_FEEDBACK_TOKEN` | Test only | `email:persona,…` binding of real mailboxes to demo personas (one address per persona; a tester who plays several roles uses plus-addresses of one mailbox), and the bearer token for the feedback endpoints (§6; at least 32 characters, required when `SCHULKERN_ENV=test`). |
| `SCHULKERN_DEMO` | Demo only | `1` turns the demo mode on (§6, `REQ-TECH-QA-012`): the demo start page `/demo` and the demo sign-in under `/auth/demo/`. Off by default; any value but empty, `0` or `1` and any value with `SCHULKERN_ENV=production` refuses the boot. Set by the kustomize component `deploy/k8s/components/demo`. |
| `SCHULKERN_DEMO_VIDEOS_URL` | Opt (demo) | Absolute `https` URL of the hosting side's page of tutorial videos; the demo start page links *Wie entstand Schulkern?* there (same tab). Checked at start; without it no link. |
| `SCHULKERN_DEMO_MAIL_DOMAIN` | Opt (demo) | The public demo's own mail domain (e.g. `schulkern.ch`; tests use `demo.schulkern.test`), read by the server and by `demo-reset`; ignored without `SCHULKERN_DEMO`, and `demo-reset` refuses it together with `SCHULKERN_TESTERS`. The reset gives every persona a role address there (`schulleitung@`, `lehrperson@`, `eltern@`, `schueler@`, `sekretariat@` …, one per persona) and moves the roster's addresses there; the server refuses every address entered outside it and its mail transport drops any other recipient, logging only the count (`REQ-TECH-QA-012`, owner 2026-12-08). The operator's alerts are exempt. |
| `SCHULKERN_GALLERY_DIR` | Opt (test) | Directory of the journey screenshots in the test image (`/gallery`); served at `/gallery/<sha>/` outside production. |
| `SCHULKERN_BACKUP_TARGET` / `_BACKUP_AGE_RECIPIENT` | Own VM only | Off-site SFTP target in CH/EU (ADR-21) and the `age` public key (§4.10). |

## 3. HTTP Security Headers (Ported from `lernja-gateway`)

- **`Content-Security-Policy`:** `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self' wss://<host>; manifest-src 'self'; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests`
- **`Strict-Transport-Security`:** `max-age=63072000; includeSubDomains`
- **`X-Content-Type-Options`:** `nosniff` · **`Referrer-Policy`:** `strict-origin-when-cross-origin` (`no-referrer` on `/auth/*`)
- **`Permissions-Policy`:** `camera=(), microphone=(), geolocation=(), payment=(), usb=()`
- **`Cross-Origin-Opener-Policy`** and **`Cross-Origin-Resource-Policy`:** `same-origin`

`connect-src` is built from `SCHULKERN_BASE_URL` (the own host only; `ws://<host>` in development). Assets: `index.html` and unhashed files answer with an `ETag` and `no-cache` (304 on `If-None-Match`); only the build's hashed names (`main`, `polyfills`, `styles`, lazy chunks, `media/*`) are `immutable`; dot files are 404.

`style-src` has no `'unsafe-inline'` (`lernja` allows it): the Angular build has one global stylesheet, no component `styles` and `inlineCritical: false` ([AGENTS.md §5](../../AGENTS.md)); a Playwright fixture fails any test whose page reports a CSP violation. The school logo is a PNG re-encoded by the server and served at `GET /logo.png` (public, `ETag`, `nosniff`).

## 4. CI, Roll-Out, Upgrade, Rollback

1. **CI:** GitHub Actions runs `ci/gates.sh` ([AGENTS.md §10](../../AGENTS.md)) on each push to `main`. The workflow only checks out and calls the script: the toolchain image (`ci/toolchain/Dockerfile`: Go, Node, buf plugins, Playwright with its browser, a C compiler for `-race`) and PostgreSQL 18 and Mailpit come from `deploy/compose.yaml` at pinned digests, exactly as on a developer machine (no `setup-go`, `setup-node` or service containers). A green build becomes one container image (build ID = short commit SHA via `-ldflags`), pushed to the owner's container registry as `:<sha>`; a release also gets `:<semver>`. The job summary prints tag + digest; CI never commits. A commit that touches only an overlay skips the image build. The test image `:<sha>-test` is the same image plus one layer with the screenshot gallery (§6).
   - **Image:** `FROM scratch` with the static binary (`CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`, `time/tzdata` linked in), `ca-certificates.crt` copied from the digest-pinned build stage (SMTP TLS, OAuth, JWKS), a numeric non-root user. Writable paths are only the mounted volumes: `SCHULKERN_BLOB_DIR`, `SCHULKERN_BACKUP_DIR` and an emptyDir at `/tmp`. The `schulkern-e2e` build is never copied in (gate).
2. **Manifests:** `deploy/k8s/` (kustomize). `base/`: the app deployment (`Recreate` strategy, probes, resource limits, read-only root filesystem), the PostgreSQL 18 pod with the config above (the same image digest as compose and CI), ingress, network policy, the bootstrap Job and the backup and restore-test CronJobs. `overlays/test` and `overlays/production` set image tag + digest and env. Host names and secrets are supplied by the hosting project and are not stored in this repository. Rules from the hosting project's validation: every image is pinned by tag and digest (`name:1.2.3@sha256:…`); no remote bases or charts; no `Namespace` object (the hosting project sets it); the network policy allows ingress only from the ingress controller to the app port; PostgreSQL accepts only pods labelled as the app or one of its jobs (bootstrap, backup, restore test, operator commands); egress is DNS, and SMTP and TCP 443 (OAuth token exchange and JWKS, later the roster fetch, Web Push and Graph) only to addresses outside the private ranges `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`, so no pod reaches an in-cluster service such as the kube-apiserver.
3. **Roll-out:** a build is rolled out by bumping its tag + digest in an overlay; the hosting project syncs the folder to the cluster (GitOps, ArgoCD). The Claude Code session bumps `overlays/test` for every build worth testing ([CLAUDE.md](../../CLAUDE.md) rule 13). A school's installation moves only after the users accepted the test build: the owner approves the build, which is the acceptance ([ADR-25](../DECISIONS.md)), recorded in [PLAN.md → Status](../PLAN.md); the school then sets the new image reference in its env file (Compose) or in `overlays/production` (a school on a cluster).
4. **Bootstrap (`REQ-TECH-OPS-001`):** the bootstrap Job runs `schulkern bootstrap` with `SCHULKERN_BOOTSTRAP_DB_URL` (pgx, no `psql`): it takes the app role, password and database from `SCHULKERN_DB_URL`, creates the login role `schulkern_app` (owner of the database) and `schulkern_audit_owner` (no login), and applies the versioned `audit` DDL; each version is recorded in `bootstrap.versions`. It refuses a Secret that does not fit (app user not `schulkern_app`, the app DSN in both variables, two databases, no superuser). It is idempotent and runs again before every upgrade, so a later DDL version needs no manual superuser step; every run sets the app role's password and the database owner from the Secrets, so a rotation is a Secret change plus a sync. On ArgoCD it is a Sync hook in wave 1: PostgreSQL, the Secrets and the volumes are in wave 0, the app Deployment in wave 2 (a PreSync hook would find no database on the first sync). The first start runs the migrations. `SCHULKERN_FIELD_KEYS` is generated once into the secret store, and the operator keeps an offline copy; without it TOTP secrets and a restored health tier are unreadable.
   - **Rehearsal:** a CI job on a `kind` cluster applies `deploy/k8s/`, runs bootstrap, `init`, a login smoke test against the real image, a backup and a full restore; it runs on every change under `deploy/` and nightly. The upgrade and rollback part (image N → N+1 → N) is not in the rehearsal: it lives in the Go tests `backend/cmd/schulkern/upgrade_test.go` (`UJ-12.S2`, `S3`), which build N from the newest rolled-out `v*` tag not in HEAD, else HEAD's first parent, and run in every gate run.
5. **Initialise (`REQ-TECH-OPS-003`):** `schulkern init --school-name "…" --admin-email …` (optional `--school-short-name`, `--admin-first-name`, `--admin-last-name`, `--admin-locale`; the admin's name defaults to "Schul Admin" until she changes it), once, as a one-off Job. In one transaction it writes the school settings and the first active school admin and queues her sign-in link, which the running server mails; the link is never printed, because a printed token would sit in the cluster logs. The output names no school or person; a second run refuses and changes nothing. Several schools = one namespace each (ADR-02). The school enters its own QR-IBAN in the UI; the operator never has an app account.
6. **Upgrade (`REQ-TECH-OPS-002`):** `schulkern backup --tag pre-upgrade` → new tag + digest → bootstrap Job → the pod is replaced; migrations run under `pg_advisory_lock` (checksums verified, [AGENTS.md §10](../../AGENTS.md)), then `/readyz` turns green.
7. **Rollback:** the previous tag + digest; every schema stays compatible with the previous release (`REQ-TECH-DB-009`).
8. **Probes:** `/healthz` = alive; `/readyz` = DB reachable, migrations current, blob dir writable, disk > 10 % free.
9. **A school's own server (Docker Compose):** `deploy/compose.production.yaml` runs the app, PostgreSQL 18 (internal network, no host port), a `bootstrap` service before the app on every `up`, and a `backup` service (hourly `schulkern backup`, weekly restore test) on the same images and commands as the cluster; the host's reverse proxy terminates TLS for the domain set at installation. Install, update and restore are in the [README](../../README.md#-installation); `ci/compose-smoke.sh` runs that setup in CI.
10. **Own VM without containers (optional, built only when a school needs it):** `deploy/install.sh` sets up PostgreSQL 18 on a Unix socket, a hardened systemd unit and Caddy, and `schulkern backup` then encrypts with `age` and uploads with `sftp`. Same binary, same variables.
11. **Journey videos (PLAN V1):** the workflow `videos.yml` runs `ci/videos.sh` when a GitHub release is published (or by hand) and attaches the result to the release. The script runs the tagged journey tests in the Playwright project `video` once per locale (desktop 1280 × 800, `slowMo` and a short hold after each `shot()`, every browser context recorded; `e2e/fixtures/video.ts`, the one place of `e2e/` allowed to wait, and no gate). `ci/videos.mjs` follows the focus between a test's pages, joins the tests of a journey with ffmpeg (`ci/videos/Dockerfile`: the toolchain image plus ffmpeg) and writes WebVTT subtitles from the `shot(step, board)` calls, with the step titles of the journey docs (English in every locale for now). Release assets: `UJ-xx-<slug>.<locale>.webm` and `.vtt` per journey and locale. In locales other than `de-CH` the specs' German text assertions are soft, so the journey still plays to its end. The logs name no host or secret.

**Inputs (once, before the first roll-out; nothing before it needs them):** from the hosting project: the namespace, DNS name and TLS, the registry push token (a GitHub secret) and the secret-store entries; from the owner: the SMTP relay and sender, the Microsoft/Google OAuth client registrations and the tester list. Open questions are tracked in [PLAN.md → Status](../PLAN.md).

## 5. Backups, Alerts, Keys, Incidents

1. **Backups (`REQ-TECH-OPS-004`):** `schulkern backup` = `pg_dump -Fc --exclude-schema=audit` + `audit.export_since` + blob sync into `SCHULKERN_BACKUP_DIR`, as a CronJob: hourly `07:00–18:00` on weekdays, nightly otherwise; keeps 48 hourly + 35 daily (**RPO ≤ 1 h**). Each run is recorded in the database for the watchdog. The cluster's existing mirror job encrypts the backup volume and copies it off-site (CH/EU, ADR-21). A 300-student DB is < 1 GB, so no WAL archiving.
   - **Job pods:** the release image has no `pg_dump`, and the PostgreSQL image has no `schulkern`. An initContainer from the release image runs `schulkern copy-self /work/schulkern` into an emptyDir; the main container is the pinned PostgreSQL 18 image and runs `/work/schulkern backup` (the restore test the same way). No second image is built. Go tests of backup and restore run inside that PostgreSQL container, too.
2. **Restore test:** a weekly CronJob restores the latest local dump into a scratch database and checks row counts, blob hashes and the audit chain; the result is emailed. CI rehearses bootstrap and a full restore for every release. Before real data is stored, one restore from the off-site mirror is rehearsed with the hosting project.
3. **GeBüV:** the live archive (finalized vouchers never deleted before expiry) plus `schulkern export-fiscal-year <year>` for the fiduciary. Backups are not the archive.
4. **Alerts (`REQ-TECH-OPS-005`):** the watchdog emails the operator when the last backup is > 26 h old, disk free < 15 %, a job dead-letters, an AAD failure or audit-chain break occurs (also to the DPO), or the certificate expires in < 14 days.
5. **Key rotation:** prepend `v(N+1):<key>` to `SCHULKERN_FIELD_KEYS` in the secret store, restart, `schulkern rotate-keys` (re-encrypts rows of disabled features too), then drop `vN` and refresh the offline copy.
6. **Incidents (`REQ-TECH-OPS-008`):** `schulkern revoke-all-sessions` (all sockets close with `1008`, live) → snapshot → the DPO exports the affected scope from both audit trails → notify the EDÖB and families with the templates if required (Art. 24 nDSG). Direct production DB access always has a written reason shared with the DPO.
7. **Locked-out sole admin:** `schulkern recover-admin` ([AUTH §4](AUTH-AND-SECURITY.md)).

Operator commands (`bootstrap`, `init`, `rotate-keys`, `revoke-all-sessions`, `recover-admin`, `feedback …`) run as one-off Jobs with the release image; `backup` and `restore` use the job pods of §5.1.

## 6. Test Instance ([ADR-25](../DECISIONS.md))

- **Where:** on the owner's Kubernetes cluster in Switzerland, run by the hosting project: `overlays/test` with `SCHULKERN_ENV=test` and all features enabled (feature-alone runs happen in CI, not here).
- **Data:** `schulkern demo-seed` loads the synthetic *Spiel-Schule* and the personas, including the weekly time windows, five epochs and a catalog of released offerings for the current epoch (some with module rules, topics and learning goals, plus a few drafts of the teacher persona). From Phase 2 it has the size of a real school (`REQ-TECH-QA-011`): about 50 students, 60–80 released offerings per epoch with one study-time offering per time window, 12–14 enrolments per student with a login, and a finished first epoch with completion sheets. A nightly job re-seeds the domain tables only; it keeps `feedback_items` and the testers' `users` and `auth_*` rows. Never real data.
- **Demo instance** (`REQ-TECH-QA-012`): a test instance with `SCHULKERN_DEMO=1`. Visitors open `/demo`, pick a demo profile (one persona per role) and are signed in as that persona without password, link, email or second factor (session method `DEMO`, exactly the persona's roles); the shell shows *Demo* and *Rolle wechseln*, *Testversion* and *Feedback* stay. The demo is `deploy/k8s/overlays/test` plus the component `deploy/k8s/components/demo`: the overlay brings the Sync hook Job `schulkern-demo-seed` (wave 3, `demo-reset --if-unseeded`: seeds a fresh install once and does nothing when the personas exist, so a sync never wipes visitors) and the CronJob `schulkern-demo-reset` (`schulkern demo-reset`, 03:00 Europe/Zurich, component `demo-reset`) like on every test instance, and the component only sets the switch. `demo-reset` (alias `demo-seed`) is idempotent: in one transaction it restores the school settings and the personas of the seed, ends every session but the testers', applies `SCHULKERN_TESTERS` (`email:UP-xx,…`; a bound persona's account takes the tester's address and is never offered as a demo profile) and keeps `feedback_items` with their images, the demo visitors' (`from_demo`) for 7 days, after which their items go and, once that has committed, the image files no remaining item shows (the CronJob mounts the blob volume, `SCHULKERN_BLOB_DIR`) (a persona keeps its account, recorded in `demo_personas`, also when its tester leaves the list or changes her address); it refuses `production` and a database initialised with `schulkern init`. Mail to the reserved demo domains is never sent; the demo's real sender is the hosting side's `SMTP_*` secrets. The public demo sets `SCHULKERN_DEMO_MAIL_DOMAIN` instead of `SCHULKERN_TESTERS` (the two exclude each other): its personas have role addresses on that domain, so no tester's real address is ever shown to a visitor, every address entered must be on it, and mail leaves only for it (owner, 2026-12-08). `SCHULKERN_TESTERS` stays for the non-public test instance.
- **Testers:** `SCHULKERN_TESTERS` binds real mailboxes to personas; login is a real magic link plus TOTP for staff personas ([AUTH §1](AUTH-AND-SECURITY.md)). The owner covers the school-admin, guardian and teacher/coach personas with plus-addresses of one mailbox; the student tester has the OS-student persona. Addresses live only in the secret store.
- **Screenshot gallery:** the Playwright journey run stores each step at 320 px and 1280 px in the default locale through the one `shot(step, board)` helper (compressed; the output directory comes from an environment variable); the test image carries them and the app serves them at `/gallery/<sha>/` (test only). The other three locales run nightly and stay CI artifacts; testers check translations by switching the language on the test instance.
- **Feedback:** testers leave notes with the *Feedback* button (one image at most, sent inside the RPC and capped at 200 KiB; the browser scales a larger photo down). A Claude Code session fetches open items as Markdown with `GET /feedback/export` and closes each with `POST /feedback/{id}/close?ref=<commit>` (bearer `SCHULKERN_FEEDBACK_TOKEN`, kept in the owner's local environment). `schulkern feedback export` and `schulkern feedback close <id> --ref <commit>` do the same as a one-off Job.
