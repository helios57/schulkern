# User Journey `UJ-11`: Device Management, Step-Up Auth, Staff Recovery & Offboarding

- **Actors:** `UP-01` (Parent Mirjam), `UP-04` (Teacher Lukas), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-12` (Secretary Andrea), `UP-11` (Substitute Sarah)
- **Requirements:** `REQ-CUST-GOV-012`, `REQ-CUST-GOV-013`, `REQ-CUST-GOV-020`, `REQ-CUST-GOV-015`, `REQ-CUST-COMM-012`, `REQ-CUST-COMM-014`, `REQ-TECH-SEC-001`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-010`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-009`, `REQ-TECH-DB-010`
- **Preconditions:**
  1. `UP-01` sessions: iPhone PWA (Web Push), desktop Chrome, iPad unused 40 days.
  2. `UP-04`: one passkey and TOTP. `UP-08`: last second factor 25 min ago.

## Scenarios

### `UJ-11.S1` — Device List & Remote Sign-Out
1. **Action:** `UP-01` opens *Security → Devices*, revokes the iPad.
2. **Expected:** List shows device label, browser family, approximate region, last activity. Revoke deletes session and push subscription, closes socket `1008`. Other devices keep working; email *"A device was signed out"*.

### `UJ-11.S2` — Step-Up Re-Authentication for Sensitive Actions
1. **Action:** `UP-08` starts a `camt.054` import (sensitive).
2. **Expected:** `FAILED_PRECONDITION: STEP_UP_REQUIRED`; passkey prompt in place; import continues without re-upload. No further prompt for sensitive actions for 10 min.

### `UJ-11.S3` — Lost Phone: Four-Eyes Staff Recovery
1. **Action:** `UP-04` lost passkey and TOTP, has no recovery codes. `UP-12` opens a recovery request after in-person check; `UP-09` approves as second administrator.
2. **Expected:** All `UP-04` sessions and credentials revoked. Recovery link (15 min, single use) to his email. Before any RPC works he must enrol a new passkey and generate new recovery codes. Admin audit trail: both approvers and reason. One approval alone: request stays pending.

### `UJ-11.S4` — Staff Offboarding with Successor Handover
1. **Action:** `UP-04` leaves `2027-07-31`; `UP-09` schedules offboarding with successor *Sarah Kunz* (`UP-11`, now permanent).
2. **Expected:** At `2027-07-31 23:59` (`clock.Clock`) all `UP-04` sessions end. Open 1:1 threads, mentor groups, conference slots, duty roster move to Sarah; families see the new contact live. History and audit entries keep *"Lukas Meier"* as author. If also a guardian, `GUARDIAN` stays; only staff roles removed (bitmask).

### `UJ-11.S5` — Multi-Role User Switching Context
1. **Action:** A `TEACHER | GUARDIAN` user logs in.
2. **Expected:** One account, one session; role switcher *"Lehrperson"* / *"Elternteil"*; MFA enforced (staff role). Guardian-scoped data never in teacher lists and vice versa (authorization matrix test).

### `UJ-11.S6` — Pairing the Kitchen Tablet
1. **Action:** On the wall tablet, the kitchen opens Schulkern and taps *Pair this device*; it shows code `K7Q-4MXD`. `UP-09` enters the code under *Devices → Pair*, chooses scope `kitchen`, confirms with passkey (step-up).
2. **Expected:** The tablet shows the live kitchen view without any personal login and survives restarts (90-day refresh). It appears in `UP-09`'s device list as *Kitchen tablet* with an admin-audit entry. Revoking it closes its socket `1008` within 1 s and returns the tablet to the pairing screen.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-11.E1` | Stolen `__Host-refresh` cookie used from another device after the user revoked that session. | Refresh fails (session row deleted); no new cookie. |
| `UJ-11.E2` | Same administrator approves a recovery twice (two tabs). | Rejected: two distinct approvers, one `SCHOOL_ADMIN`. |
| `UJ-11.E3` | Wrong passwords for `UP-12` from 3 IPs behind the school NAT. | Per-account progressive lockout; other staff on that IP unaffected (`REQ-TECH-SEC-001`). |
| `UJ-11.E4` | Offboarded teacher's open tab sends an RPC at `2027-08-01 00:00:05`. | Socket closed `1008`; `auth_failed`, zero reconnects. |
| `UJ-11.E5` | Passkey enrolment without user verification. | Rejected (`VerificationRequired`), localised explanation, TOTP offered. |
| `UJ-11.E6` | The paired kitchen tablet calls `GetStudentHealthProfile`, opens finance, or tries to send a message. | `PERMISSION_DENIED` (`device_scope = kitchen`); the view offers *Sign in personally*, which requires the person's own login + MFA. |
