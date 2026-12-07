# User Journey `UJ-10`: Address & Guardian Changes, Custody Restrictions & Mid-Year Withdrawal

- **Actors:** `UP-14` (Anna & Daniel Graf), `UP-02` (Reto & Sandra Wyss), `UP-01` (Parent Mirjam), `UP-12` (Secretary Andrea), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-03` (OS Student Nora)
- **Requirements:** `REQ-CUST-GOV-010`, `REQ-CUST-GOV-011`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-019`, `REQ-CUST-ADM-007`, `REQ-CUST-ADM-009`, `REQ-CUST-FIN-012`, `REQ-CUST-FIN-013`, `REQ-CUST-SAFE-012`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-DB-001`, `REQ-TECH-DB-008`, `REQ-TECH-DB-010`, `REQ-TECH-QA-010`
- **Preconditions:**
  1. Lina Graf: Anna (sole custody, billing), Daniel (info-only, Art. 275a ZGB).
  2. Mael Wyss: 50/50 split contract; Sandra moves Thun → Spiez `2026-12-01`.
  3. Notice: 3 months to month end. CHF 1'000.00 deposit held for the Keller family.

## Scenarios

### `UJ-10.S1` — Address Change Effective from a Future Date
1. **Action:** `2026-11-15`, Sandra (`UP-02`) submits household address *Seestrasse 3, 3700 Spiez*, effective `2026-12-01`; `UP-08` confirms.
2. **Expected:** November invoice (issued `2026-11-20`): Thun. December invoice: Spiez in Type S fields and QR payload. Reto sees neither. Admin prompted to review Sandra's weekday bus stop from `2026-12-01`. One `admin_audit_log` row.

### `UJ-10.S2` — New Guardian Joins a Patchwork Household
1. **Action:** `UP-09` adds Anna's partner *Marco Lehmann* as Lina's guardian (`pickup = true`, `academic_view = false`, `custody = false`, `billing = false`), invites him.
2. **Expected:** Marco activates; is on Lina's authorised pickup list; sees calendar logistics and announcements only (no reports, no invoices). Daniel's view unchanged.

### `UJ-10.S3` — Custody Change Takes Effect Immediately
1. **Action:** Court restricts Reto's custody from today. Reto has 2 tabs open; `UP-09` sets his link to info-only, records a pickup restriction (`REQ-CUST-SAFE-012`).
2. **Expected:** Within 1 s, Reto's streams for Mael's operational scopes close; both tabs re-fetch a reduced info-only snapshot (still logged in). Pending absence/booking commands: `PERMISSION_DENIED`. Billing unchanged; `UP-08` gets a task to review the 50/50 contract. All in the admin audit trail.

### `UJ-10.S4` — Mid-Year Withdrawal with Exit Checklist & Final Invoice
1. **Action:** `2026-12-10`, `UP-01` withdraws Nora (moving abroad), last day `2027-01-29`; computed contractual end `2027-03-31`. `UP-09` agrees: exit `2027-01-29`, tuition to `2027-03-31`.
2. **Expected (one `pgx.Tx`):** Future periods of schedules, module allocations, meal/bus/care subscriptions truncated to `2027-01-29`, then `student_enrollments.active_period` shortened (`REQ-TECH-DB-001`). Final invoice: tuition pro rata to `2027-03-31`, CHF 1'000.00 deposit offset, credit from `UJ-05.S8`. M365 deprovisioning scheduled `2027-01-30`. Localised *Schulbestätigung* PDF with verification code.
3. **Expected after exit:** Nora's documents downloadable by `UP-01` for 12 months; `UP-01` stays active (Leo enrolled); Nora's OS account disabled `2027-01-30`.

### `UJ-10.S5` — Retention Expiry After Exit
1. **Action:** `clock.Clock` passes the retention dates of Nora's data categories.
2. **Expected:** Nightly job deletes absence notes and messages, anonymises attendance statistics, deletes expired documents, keeps invoices and vouchers blocked until 10 years after fiscal year-end. `UP-10` reviews the deletion report.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-10.E1` | Info-only Daniel (`UP-14`) withdraws Lina. | `PERMISSION_DENIED` (requires `custody`). |
| `UJ-10.E2` | Anna changes her login email. | Link to old and new address; applies once new is confirmed and old has not objected within 24 h; other sessions revoked. |
| `UJ-10.E3` | Guardian removed while holding an unredeemed WebSocket ticket. | Ticket deleted in the same transaction (`RevokeWhere`); redeem fails `401`. |
| `UJ-10.E4` | Withdrawal effective during an epoch with an M365 Team. | Membership removed on the effective date; Team stays. |
| `UJ-10.E5` | Two admins edit the same guardian's flags concurrently. | Second save `ABORTED: STALE` (`row_version`); UI reloads live. |
| `UJ-10.E6` | Optional 10th-year student turns 18 (`REQ-CUST-GOV-019`, `clock.Clock` at birthday). | Student prompted to take over data rights. Guardian access to messages, reports, health data becomes consent-based (default off); a guardian who stays billing party keeps invoices. |
