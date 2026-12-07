# User Journey `UJ-10`: Address & Guardian Changes, Custody Restrictions & Mid-Year Withdrawal

- **Primary Actors:** `UP-14` (Anna & Daniel Graf), `UP-02` (Reto & Sandra Wyss), `UP-01` (Parent Mirjam), `UP-12` (Secretary Andrea), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-03` (OS Student Nora)
- **Covered Customer Requirements:** `REQ-CUST-GOV-010`, `REQ-CUST-GOV-011`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-015`, `REQ-CUST-ADM-007`, `REQ-CUST-ADM-009`, `REQ-CUST-FIN-012`, `REQ-CUST-FIN-013`, `REQ-CUST-SAFE-012`, `REQ-CUST-GOV-019`
- **Covered Technical Requirements:** `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-DB-001`, `REQ-TECH-DB-008`, `REQ-TECH-DB-010`, `REQ-TECH-QA-010`

---

## Preconditions (Test Seed)
1. Lina Graf is enrolled with Anna (sole custody, billing) and Daniel (info-only, Art. 275a ZGB).
2. Mael Wyss has a 50/50 split contract. Sandra plans to move from Thun to Spiez on `2026-12-01`.
3. The notice period is 3 months to the end of a month. A deposit of CHF 1'000.00 is held for the Keller family.

---

## Happy-Path Scenarios

### `UJ-10.S1` — Address Change Effective from a Future Date
1. **Action:** On `2026-11-15`, Sandra (`UP-02`) submits a household address change: *Seestrasse 3, 3700 Spiez*, effective `2026-12-01`. `UP-08` confirms it.
2. **Expected Result:** The November invoice (issued `2026-11-20`) still carries the Thun address. The December invoice carries the Spiez address in Type S fields and in the QR payload. Reto sees neither address. The bus stop subscription prompts the admin to review Sandra's weekday stop from `2026-12-01`. One `admin_audit_log` row records the change.

### `UJ-10.S2` — New Guardian Joins a Patchwork Household
1. **Action:** Anna's new partner *Marco Lehmann* moves in. `UP-09` adds him as guardian of Lina with flags `pickup = true`, `academic_view = false`, `custody = false`, `billing = false`, and invites him.
2. **Expected Result:** Marco activates his account. He appears on Lina's authorised pickup list and sees only what his flags allow (calendar logistics, announcements), with no learning reports or invoices. Daniel's view is unchanged.

### `UJ-10.S3` — Custody Change Takes Effect Immediately
1. **Action:** A court decision restricts Reto's custody from today. While Reto has the portal open in 2 tabs, `UP-09` changes his link to info-only and records a pickup restriction (`REQ-CUST-SAFE-012`).
2. **Expected Result:** Within one second, `authz` invalidates Reto's cached relationship facts. Open streams for Mael's operational scopes are closed, so that Reto's tabs re-fetch a reduced snapshot (still logged in, now info-only). Pending absence/booking commands from Reto are rejected with `PERMISSION_DENIED`. Billing is not changed automatically: `UP-08` gets a task to review the 50/50 contract. Everything is recorded in the admin audit trail.

### `UJ-10.S4` — Mid-Year Withdrawal with Exit Checklist & Final Invoice
1. **Action:** On `2026-12-10`, `UP-01` submits a withdrawal for Nora (moving abroad) with the requested last day `2027-01-29`. The system calculates the contractual end as `2027-03-31` (3 months to month end). `UP-09` agrees on the early school exit `2027-01-29`, with tuition billed until `2027-03-31`.
2. **Expected Atomic Result:** In one `pgx.Tx`, the future periods of schedules, module allocations and meal/bus/care subscriptions are truncated to `2027-01-29`, then `student_enrollments.active_period` is shortened (`REQ-TECH-DB-001`). The final invoice shows tuition pro rata until `2027-03-31`, the deposit offset of CHF 1'000.00, and the credit balance from `UJ-05.S8`. The M365 deprovisioning job is scheduled for `2027-01-30`. A localised *Schulbestätigung* PDF with a verification code is available for download.
3. **Expected Result after Exit:** Nora's documents stay downloadable for `UP-01` for 12 months. Leo remains enrolled, so `UP-01`'s account stays active. Nora's OS student account is disabled on `2027-01-30`.

### `UJ-10.S5` — Retention Expiry After Exit
1. **Action:** `clock.Clock` advances past the retention dates for Nora's data categories.
2. **Expected Result:** The nightly retention job deletes absence notes and messages, anonymises attendance statistics, crypto-shreds expired documents, and keeps invoices and vouchers **blocked** until 10 years after the fiscal year-end. `UP-10` can review the signed deletion report.

---

## Edge & Security Cases

| Case ID | Trigger / Edge Condition | Expected System & Security Behavior |
| :--- | :--- | :--- |
| `UJ-10.E1` | Daniel (`UP-14`, info-only) submits a withdrawal for Lina. | `PERMISSION_DENIED` (requires `custody`). |
| `UJ-10.E2` | Anna changes her login email. | A confirmation link goes to **both** the old and the new address. The change only takes effect after the new address is confirmed and the old one has not objected within 24 h, and all other sessions are revoked. |
| `UJ-10.E3` | A guardian is removed while holding a WebSocket ticket that has not been redeemed yet. | The ticket is deleted in the same transaction (`RevokeWhere`), so redeeming it fails with `401`. |
| `UJ-10.E4` | A withdrawal effective date falls inside a running epoch with an M365 Team. | The Team membership is removed on the effective date, while the epoch Team itself stays for the other students. |
| `UJ-10.E5` | Two admins edit the same guardian's flags concurrently. | Optimistic concurrency (`row_version`) makes the second save fail with `ABORTED: STALE`, and the UI reloads the current state live. |
| `UJ-10.E6` | A student in an optional 10th year turns 18 (`REQ-CUST-GOV-019`, `clock.Clock` advanced to the birthday). | The student is prompted to take over their data rights. Guardian access to the student's messages, reports and health data becomes consent-based (default: off), while a guardian who remains the billing party keeps invoice access. |
