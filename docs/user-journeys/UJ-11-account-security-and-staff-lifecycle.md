# User Journey `UJ-11`: Device Management, Step-Up Auth, Staff Recovery & Offboarding

- **Actors:** `UP-01` (Parent Mirjam), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-12` (Secretary Andrea), `UP-11` (Substitute Sarah)
- **Requirements:** `REQ-CUST-GOV-012`, `REQ-CUST-GOV-013`, `REQ-CUST-GOV-020`, `REQ-CUST-GOV-015`, `REQ-CUST-COMM-012`, `REQ-CUST-COMM-014`, `REQ-TECH-SEC-001`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-010`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-009`, `REQ-TECH-DB-010`
- **Features:** core; S2 uses `finance`, S6/E6 `meals`.
- **Preconditions:** `UP-01` has a home-screen iPhone app (push), desktop Chrome and an iPad unused for 40 days. `UP-04`: one passkey + TOTP. `UP-08`: last second factor 25 min ago.

## Scenarios

### `UJ-11.S1` — Device List & Remote Sign-Out
1. **Action:** `UP-01` opens *Security → Devices* and revokes the iPad.
2. **Expected:** List shows label, browser, approximate region, last activity. The iPad's session and push subscription are gone and its socket closes (`1008`); other devices keep working; email *"A device was signed out"*.

### `UJ-11.S2` — Step-Up Re-Authentication for Sensitive Actions
1. **Action:** `UP-08` starts a `camt.054` import.
2. **Expected:** `STEP_UP_REQUIRED`; passkey prompt in place; the import continues without re-upload; no further prompt for 10 min.

### `UJ-11.S3` — Lost Phone: Four-Eyes Staff Recovery
1. **Action:** `UP-04` lost passkey and TOTP and has no recovery codes. `UP-12` opens a recovery after an in-person check; `UP-09` approves.
2. **Expected:** His sessions and credentials are revoked; a single-use 15-min link goes to his email; nothing works until he enrols a new passkey and recovery codes. Audit shows both approvers and the reason. One approval alone leaves it pending.

### `UJ-11.S4` — Staff Offboarding with Successor Handover
1. **Action:** `UP-04` leaves on `2027-07-31`; `UP-09` schedules offboarding with successor `UP-11`.
2. **Expected:** At `2027-07-31 23:59` his sessions end; threads, mentor groups, slots and duties move to `UP-11`; families see the new contact live; history keeps *"Lukas Meier"* as author. A guardian role would stay.

### `UJ-11.S5` — Multi-Role User Switching Context
1. **Action:** A teacher who is also a guardian logs in.
2. **Expected:** One account, a role switcher (*Lehrperson* / *Elternteil*), MFA enforced. Guardian data never appears in teacher lists and vice versa (authorization matrix test).

### `UJ-11.S6` — Pairing the Kitchen Tablet
1. **Action:** The kitchen tablet shows *Pair this device* with code `K7Q-4MXD`; `UP-09` enters it under *Devices → Pair*, scope `kitchen`, confirms with a passkey.
2. **Expected:** The tablet shows the live kitchen view without personal login and survives restarts (90-day refresh); listed as *Kitchen tablet*, audited. Revoking closes its socket within 1 s and returns it to the pairing screen.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-11.E1` | A stolen refresh cookie is used after the session was revoked. | Refresh fails; no new cookie. |
| `UJ-11.E2` | One administrator approves a recovery twice (two tabs). | Rejected: two different approvers required (security). |
| `UJ-11.E3` | Wrong passwords for `UP-12` from 3 IPs behind the school NAT. | Lockout for that account only; others on the IP unaffected. |
| `UJ-11.E4` | The offboarded teacher's open tab sends a request at `2027-08-01 00:00:05`. | Socket closed `1008`; `auth_failed`, no reconnects. |
| `UJ-11.E5` | Passkey enrolment without user verification. | Rejected with an explanation; TOTP offered. |
| `UJ-11.E6` | The kitchen tablet requests a health profile, finance or messaging. | `PERMISSION_DENIED`; *Sign in personally* offered (own login + MFA). |
