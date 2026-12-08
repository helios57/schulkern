# Authentication, Authorization & Privacy Controls

Rationale: [ADR-07, ADR-08, ADR-10, ADR-18](../DECISIONS.md). Requirements: `REQ-TECH-SEC-*`. Port sources and fixed parameters: [AGENTS.md §3](../../AGENTS.md). All of this is core.

## 1. Login Methods (One Session Engine)

Accounts exist only by invitation (individual invite or an invitation wave after a roster import → `INVITED` → the link `/invite#<token>`, 7 days). The invitation works like the sign-in link: a 256-bit token of which only the SHA-256 is stored, made and mailed by a job; the token is the URL fragment, so no request, log or `Referer` carries it, and opening the page only reads the invitation (`POST /auth/invite/check`); the click *Einladung annehmen* (`POST /auth/invite/accept`, same origin) redeems it once, activates the account with the chosen language and sets the session cookies on that device. An unknown, used, replaced or expired link gets one generic answer (`410`, no account data). Sending again replaces the token. One account per person, several roles possible (`roles` bitmask, e.g. `TEACHER | GUARDIAN`). Students get accounts from the grade configured for student logins (default OS); younger children are represented by their guardians.

| Method | Key controls |
| :--- | :--- |
| Magic link | 256-bit token, only SHA-256 stored, 10 min, max 3/h. `GET` shows a confirm button, only `POST` redeems (mail scanners can't burn links). Identical responses for unknown emails. |
| Google | Authorization code + server-side PKCE (state in PG, 10 min). Only invited users are linked, and only with `email_verified = true`. |
| Microsoft | Same flow. Entra ID tokens carry no reliable `email_verified`, so the login is restricted to the school's configured tenant (issuer and `tid` checked, ID token verified against the tenant's JWKS with the stdlib), the optional claim `xms_edov` must be true when present (claim detail unverified), and the link is stored on `sub`. The easiest path for students and staff with school accounts. |
| TOTP + recovery codes | RFC 6238 on the stdlib (`crypto/hmac`), ±1 step, replay guard; the secret is encrypted with `internal/crypto` (`SCHULKERN_FIELD_KEYS`); the set-up code is a QR rendered by the server as SVG (`internal/qr`); 10 single-use recovery codes (8 characters of Crockford Base32, shown as `XXXX-XXXX`, hashed with Argon2id). The second factor is recorded on the session (`auth_sessions.second_factor_at`); a staff session is `MFA_SETUP_REQUIRED` or `MFA_REQUIRED` until then, `FULL` afterwards, and gets no WebSocket ticket before `FULL`. Each account has 10 second-factor attempts (TOTP or recovery code, right or wrong) per 15 minutes, then `429` with the time it frees up. Set-up and verification are plain HTTP (`/auth/totp/*`, `/auth/recovery/verify`), because there is no socket before the second factor. The first staff second factor, built in Phase 0 because staff personas on the test instance need it. |
| Passkey | `go-webauthn` (user verification required, resident keys), conditional UI. Counts as first + second factor. |
| Password | Argon2id per AGENTS.md §3, process-wide semaphore `cap 4` (≤ 76 MiB peak; own code), `MigrateOnLogin`. Progressive lockout per account, never per IP (school NAT): the failures count per typed address in `auth_password_attempts`, also for an address without an account, so the lockout tells nobody whether one exists; every fifth failure locks (1 min, 5 min, 15 min, 1 h, then 24 h), a locked address is answered `429` before any Argon2id work, and a successful sign-in, a new password or a quiet day (counted from the last failure or the end of the lock, whichever is later) clears the count. A computation waits at most 2 s for one of the 4 slots, else `503` with `Retry-After`. An unknown address (or one without a password) is verified against a dummy hash, so every wrong combination costs one Argon2id computation and gets the same `401`. Minimum length 12 (at most 256). Plain HTTP like the second factor: `POST /auth/password/sign-in` opens a session (staff then still need their second factor), `POST /auth/password` sets it for a `FULL` session or a staff session that has no second factor yet (the invitation's method step), never for a demo session; replacing an existing password needs the current one (checked and counted like a sign-in) or a session opened within the last 10 minutes, and ends the account's other sessions (tickets deleted, sockets closed with `1008`); the person gets an email about the new method. `MigrateOnLogin` hashes before the sign-in's transaction and writes only over the hash it verified. |

Linking a provider to an existing password account needs an authenticated confirmation. **MFA:** mandatory for staff on personal sessions; optional for guardians and students.

**Testers** ([ADR-25](../DECISIONS.md)): on a test instance `SCHULKERN_TESTERS=email:persona,…` binds real mailboxes to demo personas, one address per persona (plus-addresses of one mailbox for a tester with several roles). They log in with a real magic link, staff personas also with TOTP; no login method is bypassed. The one exception is the public demo instance (`SCHULKERN_DEMO=1`, never with `SCHULKERN_ENV=production`, `REQ-TECH-QA-012`): `POST /auth/demo/sign-in` opens a session of method `DEMO` for a seeded persona that is not bound to a tester, with its second factor counted as passed. A demo session lives at most 24 h, and at most 200 exist: each demo sign-in ends the oldest beyond that (and closes their sockets), so a script cannot fill the session table or lock visitors out; a per-instance limit of 600 sign-ins a minute is only a backstop. Without the switch the route does not exist and the session engine refuses the call.

**Time:** every expiry and rate-limit window uses the instant from `clock.Clock`, passed into the queries; no handler calls `time.Now()` and no query uses `now()`. Rate limits are per account (sign-in links, second-factor attempts) or per session (WebSocket tickets, feedback), never per IP: behind the ingress every request has the same remote address, and a school shares one NAT. They are in memory (port of `lernja`'s `FallbackLimiter`), hold at most 50 000 keys and evict the oldest key when full, so a flood of made-up addresses never refuses a real one.

## 2. Sessions, Tickets, Shared Devices

- **Cookies:** `__Host-session` (15 min sliding) + `__Host-refresh` (7 d), `HttpOnly; Secure; SameSite=Strict; Path=/`. OAuth callbacks set them on the `303` back to `/`. Refresh is serialised per session (sharded mutex).
- **WebSocket:** `POST /auth/ws-ticket` → 256-bit ticket (30 s, bound to session + roles) offered as subprotocol `nggorpc.ticket.<ticket>` next to `nggorpc.v1` → redeemed by the PostgreSQL `TicketStore` (`DELETE … RETURNING`) through `wsgrpc`'s `TicketAuthenticator`. A session gets at most 30 tickets a minute and holds at most 6 open sockets, the installation at most 1000; both caps are checked when a ticket is issued (`429`) and when it is redeemed (`401`). Logout, password reset or a role change deletes tickets and closes sockets with `1008`.
- **Session inventory:** device label, browser family, last activity; revoke one or all.
- **Paired devices (`REQ-CUST-GOV-020`):** the device shows an 8-character code; an admin confirms it with step-up. The device gets a session with `device_scope` (`kitchen`, `care`, `bus_route:<id>`), a 90-day refresh and no personal identity. Bus devices also need the driver's quick PIN at trip start.

## 3. Authorization (`internal/core/authz`)

One package decides everything (RPCs, downloads, event fan-out, iCal): **role bitmask + relationship facts + `device_scope`**, deny by default. Checks for a disabled feature never run, because its RPCs are not registered. Facts with a time limit (substitution, trip window) carry `valid_until` and are re-checked at every delivery.

| Role | Scope via relationship facts |
| :--- | :--- |
| `GUARDIAN` | Per child via the `student_guardians` flags |
| `STUDENT_OS` | Own data (the role name is kept even when the login grade is configured lower) |
| `TEACHER` | Own classes, own catalog modules (`modules.owner_user_id`), own module offerings (`module_offering_teachers`) and own coachees (`student_enrollments.coach_user_id`) + active substitution windows. A coach (*Lernbegleitung*) is a teacher with coachees, not a separate role |
| `SECRETARY` | Proxy absences, admissions, contact changes, escalations |
| `KITCHEN_STAFF`, `CARE_STAFF`, `BUS_DRIVER` | Minimised projections; trip data only inside active windows |
| `FINANCE_ADMIN` | Finance only |
| `SCHOOL_ADMIN` | Operations, configuration, school theme, overrides; never audit-log content. "Leadership" in the docs means this role |
| `DPO_AUDITOR` | Audit logs, DSAR, retention and breach tools; no operational writes |
| *device* / *applicant link* | `device_scope` view only / one applicant record via an expiring token |

The contract is [PROFILES.md §3](../user-profiles/PROFILES.md), including the table of which role owns (may override) which soft rule ([ADR-23](../DECISIONS.md)); the generated test is `REQ-TECH-QA-008`.

**Epoch plans ([ADR-27](../DECISIONS.md)):** a plan is edited by the student (from the configured login grade), by a guardian with `custody` for a child without a login, and on the student's behalf by the coach or the office (`entered_by`, audited). Only the coach of that student or a school admin confirms a plan and its workload warning. A `PENDING` enrolment is decided by a teacher of that offering, the student's coach or a school admin; any other teacher gets `PERMISSION_DENIED`. An offering's maximum is overridden by that offering's teacher or a school admin. A teacher creates, edits, releases and copies only own modules and offerings, and cancels an own offering only while it has no enrolments; the school admin does all of it for everyone. Students and guardians read only `RELEASED` offerings. Changing `coach_user_id` emits `AuthzFactsChanged`, so the old coach's streams lose the student at once.

## 4. Step-Up & Recovery

- **Step-up:** health and support-plan views, DSAR export, bank import, refunds, role grants, device pairing, recovery approval and revoke-all need a second factor ≤ 10 min old. Otherwise `FAILED_PRECONDITION: STEP_UP_REQUIRED`; the SPA prompts in place and retries with the same `idempotency_key`.
- **Four-eyes staff recovery:** opened by a secretary or an admin, approved by a different `SCHOOL_ADMIN`. All credentials are revoked, a 15-minute recovery link is sent, and the user re-enrols a second factor and recovery codes before any RPC works.
- **Locked-out sole admin:** the operator runs `schulkern recover-admin --email …`, which sends the same recovery link, writes an admin audit row and emails the DPO.
- **Login email change:** the new address confirms; the old one is notified and can object within 24 h; other sessions are revoked.

## 5. Health Tier & Access Log

- **Encryption** (`internal/crypto`, used by `health`, `learning`, `safety`; with the same scheme core seals the TOTP secret and a student's AHV number, and `payroll` the IBAN and AHV number of a pay profile with `AAD = user_id ":" field_name`, [ADR-07](../DECISIONS.md)): `AES-256-GCM`, `AAD = student_id ":" field_name`, `key_version` prefix; keys from `SCHULKERN_FIELD_KEYS` (first encrypts, all decrypt); `rotate-keys` re-encrypts online, including rows of disabled features; an AAD mismatch fails closed with an alert.
- **Access log:** every health-tier read, write, export or delete calls `audit.append(...)` in the same, short transaction; schema separation in [OPERATIONS §1](OPERATIONS-AND-DEPLOYMENT.md).
- **Projections** for kitchen, bus and care contain only the core diet/allergen tags ([DATA-MODEL §3](DATA-MODEL.md)): consent-gated, never diagnoses, not health tier and not logged. Email, push, iCal and printouts never contain health or absence details, and push texts never name a child.
- **DSAR export:** ZIP with JSON + PDF summary + documents, within 30 days (Art. 25 nDSG).
