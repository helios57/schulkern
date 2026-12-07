# Authentication, Authorization & Privacy Controls

Rationale: [ADR-07, ADR-08, ADR-10, ADR-18](../DECISIONS.md). Requirements: `REQ-TECH-SEC-*`. Port sources: [AGENTS.md §3](../../AGENTS.md).

## 1. Login Methods (One Session Engine)

Accounts exist only by invitation (individual invite or CSV import → `INVITED` → `/auth/invite/{token}`, 7 days). A person with several roles keeps one account (`roles` bitmask, e.g. `TEACHER | GUARDIAN`).

| Method | Key Controls |
| :--- | :--- |
| Magic link | 256-bit token, only SHA-256 stored, 10 min, max 3/h. `GET` shows a confirm button and only `POST` redeems, so mail scanners can't burn links. Identical responses for unknown emails. |
| Password | Argon2id `m=19 MiB, t=2, p=1`, process-wide semaphore `cap 4` (≤ 76 MiB peak), `MigrateOnLogin`. Per-account progressive lockout, never per IP (school NAT). Minimum length 12. |
| TOTP + recovery codes | RFC 6238, ±1 step, replay guard, secret encrypted. 10 single-use recovery codes. |
| Passkey | `go-webauthn` (user verification required, resident keys), conditional UI with capability detection. Counts as first + second factor. |
| Google / Microsoft | Authorization code + server-side PKCE (state in PG, 10 min). Only invited users with `email_verified` are linked. An existing password account requires an explicit, authenticated link. |

**MFA:** mandatory for every staff role on personal sessions, optional for guardians and OS students.

## 2. Sessions, Tickets, Shared Devices

- **Cookies:** `__Host-session` (15 min sliding) + `__Host-refresh` (7 d), `HttpOnly; Secure; SameSite=Strict; Path=/`. OAuth callbacks set the cookies on the `303` back to `/`. Refresh is serialised per session (sharded mutex).
- **WebSocket:** `POST /auth/ws-ticket` → 256-bit ticket (30 s, bound to session + roles) → upgrade with the ticket in `Sec-WebSocket-Protocol` → `DELETE … RETURNING` redemption. Logout, password reset or a role change deletes tickets and closes sockets with `1008`.
- **Session inventory:** device label, browser family, coarse region, last activity. Users revoke sessions individually or all at once.
- **Paired devices (`REQ-CUST-GOV-020`):** an admin starts pairing on the device (it shows an 8-character code) and confirms the code with step-up. The device gets a session with `device_scope` (`kitchen`, `care`, `bus_route:<id>`), a 90-day refresh and no personal identity. It is shown and revoked like any session. Bus devices additionally need the driver's quick PIN at trip start, which ties check-ins to a person.

## 3. Authorization (`internal/authz`)

One package decides everything (RPCs, HTTP downloads, event fan-out, iCal). The decision is based on the **role bitmask + relationship facts**, deny by default:

| Role | Scope via relationship facts |
| :--- | :--- |
| `GUARDIAN` | Per child via flags `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only` |
| `STUDENT_OS` | Own data (no accounts below OS) |
| `TEACHER`, `MENTOR` | Assigned classes, modules, mentor groups + active substitution windows |
| `SECRETARY` | Proxy absences, admissions, contact changes, escalations |
| `KITCHEN_STAFF`, `CARE_STAFF`, `BUS_DRIVER` | Minimised projections; bus/trip data only inside active windows |
| `FINANCE_ADMIN` | Finance only |
| `SCHOOL_ADMIN`, `LEADERSHIP` | Operations and configuration; never audit-log content |
| `DPO_AUDITOR` | Audit logs, DSAR, retention and breach tools; no operational writes |
| *device* | `device_scope` view only |
| *applicant link* | One applicant record, expiring capability token |

The human-readable contract is [PROFILES.md §3](../user-profiles/PROFILES.md), and the generated test is `REQ-TECH-QA-008`. Fact changes emit `AuthzFactsChanged` ([REALTIME §3](REALTIME-AND-TRANSPORT.md)).

## 4. Step-Up & Recovery

- **Step-up:** sensitive actions (health and support-plan views, DSAR export, bank import, refunds, role grants, device pairing, recovery approval, revoke-all) need a second factor ≤ 10 min old (`auth_time`). Otherwise the server returns `FAILED_PRECONDITION: STEP_UP_REQUIRED`, and the SPA prompts in place and retries with the same `idempotency_key`.
- **Four-eyes staff recovery:** two distinct admins (one `SCHOOL_ADMIN`) approve. All credentials are revoked, a 15-minute recovery link is sent, and the user must re-enrol a passkey and new recovery codes before any RPC works.
- **Login email change:** confirmation goes to both the old and the new address, the old one can object within 24 h, and other sessions are revoked.

## 5. Health Tier & Access Log

- **Encryption:** health profiles, support plans, medication and incident details are `AES-256-GCM` with `AAD = student_id ":" field_name`, prefixed with `key_version`. Keys come from `SCHULKERN_FIELD_KEYS` (the first key encrypts, all keys decrypt). `rotate-keys` re-encrypts online. An AAD mismatch fails closed with an alert.
- **Access log:** every health-tier read, write, export or delete calls `audit.append(actor, action, subject, purpose)` in the same transaction. The `audit` schema is owned by `schulkern_audit_owner`, and the app role only has `EXECUTE` on `append`. Entries are SHA-256-chained, exported daily off-host and read by the DPO via `audit.read_for_dpo(...)` (which itself is logged).
- **Kitchen, bus and care projections** are built server-side with only the permitted fields. Email, push, iCal and printouts never contain health or absence details.
- **DSAR export:** a ZIP with JSON + PDF summary + documents, within 30 days (Art. 25 nDSG).
