# User Journey `UJ-10`: Address & Guardian Changes, Custody Restrictions & Mid-Year Withdrawal

- **Actors:** `UP-14` (Anna & Daniel Graf), `UP-02` (Reto & Sandra Wyss), `UP-01` (Parent Mirjam), `UP-12` (Secretary Andrea), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-03` (OS Student Nora)
- **Requirements:** `REQ-CUST-ACAD-002`, `REQ-CUST-FIN-011`, `REQ-CUST-FIN-012`, `REQ-CUST-GOV-010`, `REQ-CUST-GOV-011`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-019`, `REQ-CUST-ADM-007`, `REQ-CUST-ADM-009`, `REQ-CUST-SAFE-012`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-001`, `REQ-TECH-DB-008`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-QA-010`
- **Features:** core for every step (all features on here). Feature effects: invoices `finance` (S1, S4), pickup `care`/`safety` (S2, S3), `m365` (S4, E4), module enrolments `epochs` (S4). Period, retention and deletion hooks of every feature run in S4 and S5, even for a disabled feature.
- **Preconditions:** Lina Graf: Anna (sole custody, billing), Daniel (info-only, Art. 275a ZGB). Mael: 50/50 contract; Sandra moves Thun → Spiez on `2026-12-01`. Notice: 3 months to month end. `CHF 1'000.00` Keller deposit.

## Scenarios

### `UJ-10.S1` — Address Change Effective from a Future Date
1. **Action:** `2026-11-15`, Sandra enters *Seestrasse 3, 3700 Spiez* from `2026-12-01`; `UP-08` confirms.
2. **Expected:** November invoice (issued `2026-11-20`) shows Thun, December shows Spiez (incl. QR payload); Reto sees neither. `UP-09` is prompted to review Sandra's bus stop. One audit row.

### `UJ-10.S2` — New Guardian Joins a Patchwork Household
1. **Action:** `UP-09` adds Anna's partner *Marco Lehmann* as Lina's guardian with pickup right only and invites him.
2. **Expected:** Marco is on the pickup list and sees only logistics and announcements; Daniel's view is unchanged.

### `UJ-10.S3` — Custody Change Takes Effect Immediately
1. **Action:** A court restricts Reto's custody today. With his 2 tabs open, `UP-09` sets him to info-only and records a pickup restriction (`REQ-CUST-SAFE-012`).
2. **Expected:** Live, both tabs show a reduced info-only view (still logged in); pending absence or booking actions get `PERMISSION_DENIED`. Billing unchanged; `UP-08` gets a task to review the contract. All audited.

### `UJ-10.S4` — Mid-Year Withdrawal with Exit Checklist & Final Invoice
1. **Action:** `2026-12-10`, `UP-01` withdraws Nora, last day `2027-01-29` (contract end `2027-03-31`); `UP-09` confirms exit `2027-01-29`, tuition to `2027-03-31`.
2. **Expected:** One transaction ends Nora's schedules, module enrolments and subscriptions on `2027-01-29`, then her enrollment. Final invoice: tuition pro rata to `2027-03-31` minus the deposit. M365 removal and OS-account disable on `2027-01-30`. *Schulbestätigung* PDF with verification code. `UP-01` stays active (Leo) and can download Nora's documents for 12 months.

### `UJ-10.S5` — Retention Expiry After Exit
1. **Action:** `clock.Clock` passes the retention dates of Nora's data.
2. **Expected:** The nightly job deletes absence notes, messages and expired documents, anonymises attendance; invoices stay blocked 10 years after fiscal year-end. `UP-10` reviews the report.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-10.E1` | Info-only Daniel withdraws Lina. | `PERMISSION_DENIED`. |
| `UJ-10.E2` | Anna changes her login email with *E-Mail ändern* (screens: `Account`). | Links to both addresses; applies once the new one confirms and the old one has not objected within 24 h; other sessions revoked. |
| `UJ-10.E3` | A guardian is removed while holding an unused WS ticket. | Ticket deleted in the same transaction; redeem fails `401`. |
| `UJ-10.E4` | Withdrawal during an epoch with an M365 team. | Membership removed on the effective date; team stays. |
| `UJ-10.E5` | Two admins edit one guardian's flags at once. | Second save `ABORTED: STALE`; UI reloads. |
| `UJ-10.E6` | An optional 10th-year student turns 18 (`REQ-CUST-GOV-019`). | Student asked to take over data rights; guardian access to messages, reports and health data becomes consent-based (default off); a paying guardian keeps invoices. |
| `UJ-10.E7` | A new pupil starts on `2026-11-16`, in the middle of the month. | The first invoice bills November pro rata by day and shows the calculation; from December the full instalment. |
| `UJ-10.E8` | At a withdrawal the final invoice (`CHF 600.00`) is lower than the `CHF 1'000.00` deposit. | The invoice is settled from the deposit; the remaining `CHF 400.00` becomes a credit that `UP-08` pays out through the refund flow (`UJ-05.S8`). |
