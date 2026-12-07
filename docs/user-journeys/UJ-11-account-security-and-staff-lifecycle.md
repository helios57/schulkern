# User Journey `UJ-11`: Device Management, Step-Up Auth, Staff Recovery & Offboarding

- **Primary Actors:** `UP-01` (Parent Mirjam), `UP-04` (Teacher Lukas), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-12` (Secretary Andrea), `UP-11` (Substitute Sarah)
- **Covered Customer Requirements:** `REQ-CUST-GOV-012`, `REQ-CUST-GOV-013`, `REQ-CUST-GOV-015`, `REQ-CUST-COMM-012`, `REQ-CUST-COMM-014`
- **Covered Technical Requirements:** `REQ-TECH-SEC-001`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-010`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-009`, `REQ-TECH-DB-010`

---

## Preconditions (Test Seed)
1. `UP-01` has 3 active sessions: iPhone PWA (with Web Push), desktop Chrome, and an old iPad not used for 40 days.
2. `UP-04` has one passkey and TOTP. `UP-08` last completed a second factor 25 minutes ago.

---

## Happy-Path Scenarios

### `UJ-11.S1` — Device List & Remote Sign-Out
1. **Action:** `UP-01` opens *Security → Devices* and revokes the old iPad.
2. **Expected Result:** The list shows device label, browser family, approximate region and last activity. Revoking deletes that session and its push subscription and closes its socket with `1008`. The other two devices keep working, and an email *"A device was signed out"* is sent.

### `UJ-11.S2` — Step-Up Re-Authentication for Sensitive Actions
1. **Action:** `UP-08` starts a `camt.054` import (sensitive action), with the last second factor 25 minutes ago.
2. **Expected Result:** The RPC returns `FAILED_PRECONDITION: STEP_UP_REQUIRED`. The UI shows the passkey prompt in place, and after success the import continues without re-uploading. For the next 10 minutes, no further prompt appears for sensitive actions.

### `UJ-11.S3` — Lost Phone: Four-Eyes Staff Recovery
1. **Action:** `UP-04` lost his phone (passkey and TOTP) and has no recovery codes. `UP-12` opens a recovery request after verifying him in person. `UP-09` approves as the second administrator.
2. **Expected Result:** All of `UP-04`'s sessions and credentials are revoked. A one-time recovery link (15 min, single use) is sent to his email. On login he is forced to enrol a new passkey **and** generate new recovery codes before any RPC works. The admin audit trail records both approvers and the reason. If one administrator tries to approve alone, the request stays pending.

### `UJ-11.S4` — Staff Offboarding with Successor Handover
1. **Action:** `UP-04` leaves the school on `2027-07-31`. `UP-09` schedules his offboarding with successor *Sarah Kunz* (`UP-11`, hired permanently).
2. **Expected Result:** At `2027-07-31 23:59` (`clock.Clock`), all of `UP-04`'s sessions end. Open 1:1 threads, mentor groups, conference slots and the duty roster transfer to Sarah, and families see the new contact live. Historical messages and audit entries still show *"Lukas Meier"* as author. If `UP-04` is also a guardian at the school, his `GUARDIAN` role remains and only the staff roles are removed (bitmask update).

### `UJ-11.S5` — Multi-Role User Switching Context
1. **Action:** A teacher who is also a parent at the school (`TEACHER | GUARDIAN`) logs in.
2. **Expected Result:** One account and one session. The role switcher shows *"Lehrperson"* / *"Elternteil"* views, and MFA is enforced because one of the roles is staff. Guardian-scoped data never leaks into teacher lists and vice versa (authorization matrix test).

---

## Edge & Security Cases

| Case ID | Trigger / Attack Simulation | Expected System & Security Behavior |
| :--- | :--- | :--- |
| `UJ-11.E1` | An attacker with a stolen `__Host-refresh` cookie refreshes from another device after the user revoked that session. | Refresh fails (session row deleted), and no new cookie is issued. |
| `UJ-11.E2` | A recovery request is approved by the same administrator twice (two browser tabs). | Rejected: approvers must be two distinct users, one of them `SCHOOL_ADMIN`. |
| `UJ-11.E3` | Repeated wrong passwords for `UP-12` from 3 different IPs behind the school's NAT. | Per-account progressive lockout applies. Other staff behind the same IP are not affected (`REQ-TECH-SEC-001`). |
| `UJ-11.E4` | The offboarded teacher's still-open browser tab tries an RPC at `2027-08-01 00:00:05`. | Socket closed `1008`, and the tab shows `auth_failed` with zero reconnect attempts. |
| `UJ-11.E5` | A user enrols a passkey on a device whose authenticator does not support user verification. | Registration is rejected (`VerificationRequired`), with a localised explanation and the TOTP alternative. |
