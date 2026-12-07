# User Journey `UJ-11`: Device Management, Step-Up Auth, Staff Recovery, Offboarding & Theme

- **Actors:** `UP-01` (Parent Mirjam), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-12` (Secretary Andrea), `UP-11` (Substitute Sarah)
- **Requirements:** `REQ-CUST-COMM-012`, `REQ-CUST-GOV-012`, `REQ-CUST-GOV-013`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-020`, `REQ-CUST-GOV-022`, `REQ-CUST-GOV-023`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-009`, `REQ-TECH-RPC-012`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-001`–`REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-010`
- **Features:** core for every step; S2 uses `finance`, S6/E6 `meals`. Phase 1: S7, S8, E7 (theme) and the `recover-admin` part of S3; the rest follows in Phase 3.
- **Preconditions:** `UP-01` has a home-screen iPhone app (push), desktop Chrome and an iPad last used 3 days ago. School theme: preset *Aare*, soft corners, font Inter. `UP-04`: one passkey + TOTP. `UP-08`: last second factor 25 min ago.

## Scenarios

### `UJ-11.S1` — Device List & Remote Sign-Out
1. **Action:** `UP-01` opens *Security → Devices* and revokes the iPad.
2. **Expected:** List shows label, browser, approximate region, last activity. The iPad's session and push subscription are gone and its socket closes (`1008`); other devices keep working; email *"A device was signed out"*.

### `UJ-11.S2` — Step-Up Re-Authentication for Sensitive Actions
1. **Action:** `UP-08` starts a `camt.054` import.
2. **Expected:** `STEP_UP_REQUIRED`; second-factor prompt (passkey or TOTP) in place; the import continues without re-upload; no further prompt for 10 min.

### `UJ-11.S3` — Lost Phone: Four-Eyes Staff Recovery
1. **Action:** `UP-04` lost passkey and TOTP and has no recovery codes. `UP-12` opens a recovery after an in-person check; `UP-09` approves (opened by the secretary or an admin, approved by a different admin).
2. **Expected:** His sessions and credentials are revoked; a single-use 15-min link goes to his email; nothing works until he enrols a new passkey and recovery codes. Audit shows opener, approver and the reason. Opening alone leaves it pending. A locked-out sole admin is recovered by the operator with `schulkern recover-admin` (audited, mailed to the DPO).

### `UJ-11.S4` — Staff Offboarding with Successor Handover
1. **Action:** `UP-04` leaves on `2027-07-31`; `UP-09` schedules offboarding with successor `UP-11`.
2. **Expected:** At `2027-07-31 23:59` his sessions end; threads, mentor groups, slots and duties move to `UP-11`; families see the new contact live; history keeps *"Lukas Meier"* as author. A guardian role would stay.

### `UJ-11.S5` — Multi-Role User Switching Context
1. **Action:** A teacher who is also a guardian logs in.
2. **Expected:** One account, a role switcher (*Lehrperson* / *Elternteil*), MFA enforced. Guardian data never appears in teacher lists and vice versa (authorization matrix test).

### `UJ-11.S6` — Pairing the Kitchen Tablet
1. **Action:** The kitchen tablet shows *Pair this device* with code `K7Q-4MXD`; `UP-09` enters it under *Devices → Pair*, scope `kitchen`, confirms with a passkey.
2. **Expected:** The tablet shows the live kitchen view without personal login and survives restarts (90-day refresh); listed as *Kitchen tablet*, audited. Revoking closes its socket live and returns it to the pairing screen.

### `UJ-11.S7` — School Theme by the Administrator
1. **Action:** `UP-09` opens *Settings → Appearance*, picks the preset *Wald*, corners *round*, uploads the school logo (SVG, 40 KB) and saves. `UP-01` (phone) and `UP-04` (desktop) have the app open.
2. **Expected:** Before saving, the preview shows the theme in light and dark side by side. After saving, both open clients restyle live without reload; `GET /theme.css` has a new `ETag`; the login page and the next email carry the logo and colour; one admin audit row (before, after).

### `UJ-11.S8` — Personal Appearance on Every Device
1. **Action:** On her phone `UP-01` sets *dark*, *high contrast* and text size `125 %`.
2. **Expected:** Applied at once; her open desktop session switches live; after signing in on a fresh browser the same appearance loads with her account. `axe-core` passes with contrast `>= 7:1`, and there is no horizontal overflow at `320 px` with `125 %`. Other users and the school colours are unaffected; the paired kitchen tablet keeps its own setting.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-11.E1` | A stolen refresh cookie is used after the session was revoked. | Refresh fails; no new cookie. |
| `UJ-11.E2` | The admin who opened a recovery also approves it (second tab). | Rejected: opener and approver must be different people (security). |
| `UJ-11.E3` | Wrong passwords for `UP-12` from 3 IPs behind the school NAT. | Lockout for that account only; others on the IP unaffected. |
| `UJ-11.E4` | The offboarded teacher's open tab sends a request at `2027-08-01 00:00:05`. | Socket closed `1008`; `auth_failed`, no reconnects. |
| `UJ-11.E5` | Passkey enrolment without user verification. | Rejected with an explanation; TOTP offered. |
| `UJ-11.E6` | The kitchen tablet requests a health profile, finance or messaging. | `PERMISSION_DENIED`; *Sign in personally* offered (own login + MFA). |
| `UJ-11.E7` | `UP-04` calls `SetTheme` via raw RPC. `UP-09` uploads a 1 MB logo, then saves hue `95` at intensity *strong*. | `PERMISSION_DENIED`. Warning naming the 200 KB limit; the old logo stays. The hue is saved: the server adjusts lightness so text contrast stays `>= 4.5:1` in both schemes (`axe-core` passes). |
