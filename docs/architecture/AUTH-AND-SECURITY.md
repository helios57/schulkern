# Authentication, Authorization & Privacy Controls

Rationale: [ADR-07, ADR-08, ADR-10, ADR-18](../DECISIONS.md). Requirements: `REQ-TECH-SEC-*`. Port sources and fixed parameters: [AGENTS.md §3](../../AGENTS.md). All of this is core.

## 1. Login Methods (One Session Engine)

Accounts exist only by invitation (individual invite or roster import → `INVITED` → `/auth/invite/{token}`, 7 days). One account per person, several roles possible (`roles` bitmask, e.g. `TEACHER | GUARDIAN`).

| Method | Key controls |
| :--- | :--- |
| Magic link | 256-bit token, only SHA-256 stored, 10 min, max 3/h. `GET` shows a confirm button, only `POST` redeems (mail scanners can't burn links). Identical responses for unknown emails. |
| Google / Microsoft | Authorization code + server-side PKCE (state in PG, 10 min). Only invited users with `email_verified` are linked; linking to an existing password account needs an authenticated confirmation. Often the easiest path for students and staff with school accounts. |
| Passkey | `go-webauthn` (user verification required, resident keys), conditional UI. Counts as first + second factor. |
| TOTP + recovery codes | RFC 6238, ±1 step, replay guard, secret encrypted; 10 single-use recovery codes. |
| Password | Argon2id per AGENTS.md §3, process-wide semaphore `cap 4` (≤ 76 MiB peak), `MigrateOnLogin`. Progressive lockout per account, never per IP (school NAT). Minimum length 12. |

**MFA:** mandatory for staff on personal sessions; optional for guardians and students.

## 2. Sessions, Tickets, Shared Devices

- **Cookies:** `__Host-session` (15 min sliding) + `__Host-refresh` (7 d), `HttpOnly; Secure; SameSite=Strict; Path=/`. OAuth callbacks set them on the `303` back to `/`. Refresh is serialised per session (sharded mutex).
- **WebSocket:** `POST /auth/ws-ticket` → 256-bit ticket (30 s, bound to session + roles) in `Sec-WebSocket-Protocol` → `DELETE … RETURNING`. Logout, password reset or a role change deletes tickets and closes sockets with `1008`.
- **Session inventory:** device label, browser family, coarse region, last activity; revoke one or all.
- **Paired devices (`REQ-CUST-GOV-020`):** the device shows an 8-character code; an admin confirms it with step-up. The device gets a session with `device_scope` (`kitchen`, `care`, `bus_route:<id>`), a 90-day refresh and no personal identity. Bus devices also need the driver's quick PIN at trip start.

## 3. Authorization (`internal/core/authz`)

One package decides everything (RPCs, downloads, event fan-out, iCal): **role bitmask + relationship facts + `device_scope`**, deny by default. Checks for a disabled feature never run, because its RPCs are not registered.

| Role | Scope via relationship facts |
| :--- | :--- |
| `GUARDIAN` | Per child via the `student_guardians` flags |
| `STUDENT_OS` | Own data; student accounts from the grade configured for student logins (default OS) |
| `TEACHER`, `MENTOR` | Assigned classes, modules, mentor groups + active substitution windows |
| `SECRETARY` | Proxy absences, admissions, contact changes, escalations |
| `KITCHEN_STAFF`, `CARE_STAFF`, `BUS_DRIVER` | Minimised projections; trip data only inside active windows |
| `FINANCE_ADMIN` | Finance only |
| `SCHOOL_ADMIN`, `LEADERSHIP` | Operations, configuration, overrides; never audit-log content |
| `DPO_AUDITOR` | Audit logs, DSAR, retention and breach tools; no operational writes |
| *device* / *applicant link* | `device_scope` view only / one applicant record via an expiring token |

The contract is [PROFILES.md §3](../user-profiles/PROFILES.md); the generated test is `REQ-TECH-QA-008`. Who may override which soft rule ([ADR-23](../DECISIONS.md)) is part of the same matrix.

## 4. Step-Up & Recovery

- **Step-up:** health and support-plan views, DSAR export, bank import, refunds, role grants, device pairing, recovery approval and revoke-all need a second factor ≤ 10 min old. Otherwise `FAILED_PRECONDITION: STEP_UP_REQUIRED`; the SPA prompts in place and retries with the same `idempotency_key`.
- **Four-eyes staff recovery:** two distinct admins (one `SCHOOL_ADMIN`) approve; all credentials are revoked, a 15-minute recovery link is sent, and the user re-enrols a passkey and recovery codes before any RPC works.
- **Login email change:** confirmed by old and new address; the old one can object within 24 h; other sessions are revoked.

## 5. Health Tier & Access Log

- **Encryption** (`internal/crypto`, used by `health`, `learning`, `safety`): `AES-256-GCM`, `AAD = student_id ":" field_name`, `key_version` prefix; keys from `SCHULKERN_FIELD_KEYS` (first encrypts, all decrypt); `rotate-keys` re-encrypts online; an AAD mismatch fails closed with an alert.
- **Access log:** every health-tier read, write, export or delete calls `audit.append(...)` in the same transaction; schema separation in [OPERATIONS §1](OPERATIONS-AND-DEPLOYMENT.md).
- **Projections** for kitchen, bus and care contain only permitted fields (diet/allergen tags, never diagnoses). Email, push, iCal and printouts never contain health or absence details.
- **DSAR export:** ZIP with JSON + PDF summary + documents, within 30 days (Art. 25 nDSG).
