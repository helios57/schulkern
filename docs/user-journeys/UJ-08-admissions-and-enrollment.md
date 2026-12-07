# User Journey `UJ-08`: Inquiry, Trial Days, Waitlist & Digital Enrollment

- **Actors:** `UP-13` (Applicant Family Dubois), `UP-12` (Secretary Andrea), `UP-09` (School Admin), `UP-04` (Teacher Lukas), `UP-08` (Finance Thomas), `UP-01` (Existing Family, Sibling)
- **Requirements:** `REQ-CUST-FIN-011`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-021`, `REQ-CUST-ADM-001`–`REQ-CUST-ADM-005`, `REQ-CUST-ADM-010`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-007`, `REQ-TECH-DB-008`, `REQ-TECH-SEC-012`, `REQ-TECH-SEC-013`
- **Features:** `admissions` for every step. S4: each enabled feature adds its part through core's `Lifecycle` hook; fees become QR-bills with `finance`, else they go to the `BillingSink` CSV.
- **Preconditions:** 2027/28 open; Kindergarten 12 places, 11 promised; information evening `2027-01-20 19:30` (40 seats); 3 trial-day slots; applicant retention 6 months; fee `CHF 300.00` + `CHF 1'000.00` deposit.

## Scenarios

### `UJ-08.S1` — Public Inquiry Without an Account
1. **Action:** Sophie Dubois (`UP-13`) opens `/inquiry` in French, enters Émile (born 2022, Kindergarten, entry `2027-08-16`), acknowledges the privacy notice and submits.
2. **Expected:** One applicant (`INQUIRY`), no user account. Mailpit gets a French confirmation with an expiring applicant link. The inquiry appears live on `UP-12`'s board.

### `UJ-08.S2` — Information Evening & Trial Day via the Applicant Link
1. **Action:** Via the link, Sophie books the information evening and a trial day (`2027-02-10`). `UP-12` sets `TRIAL_SCHEDULED`.
2. **Expected:** Seats drop live (40 → 39); `.ics` invitations are sent in French; the applicant's status shows on `UP-12`'s board.

### `UJ-08.S3` — Waitlist, then Offer
1. **Action:** The last place goes to a priority sibling, so Émile is `WAITLISTED` (position 1, ahead of a later application). A family withdraws in March; `UP-09` offers Émile the place, valid 14 days.
2. **Expected:** Order: siblings first, then application date. Sophie gets the offer email in French and sees the contract PDF (tariff, half-days, notice periods) via her link.

### `UJ-08.S4` — Contract Acceptance & Atomic Conversion
1. **Action:** Sophie and Julien each confirm via their own email link and click *Accept contract*.
2. **Expected:** One transaction: acceptance record (contract `sha256`, times, emails); household (Type S), 2 guardians (`INVITED`, `fr-CH`), Émile, enrollment `[2027-08-16, 2028-07-31)`, schedule, services, contract; fee and deposit as separate QR-bills (`REQ-CUST-FIN-011`); invitations queued. Trial feedback is not copied.

### `UJ-08.S5` — Sibling Application
1. **Action:** `UP-01` applies for a third child from the parent portal.
2. **Expected:** Linked to the Keller household (no duplicate guardians). On acceptance the sibling discount applies and the child appears live in `UP-01`'s child switcher.

### `UJ-08.S6` — Trial-Day Feedback for Admissions Staff Only
1. **Action:** After the trial day `UP-04` records feedback for Émile (social integration, language, notes); `UP-12` sets `TRIAL_COMPLETED`.
2. **Expected:** The feedback is visible to `UP-12` and `UP-09`; `UP-04` sees only what he recorded.

### `UJ-08.S7` — A Withdrawn Application Is Deleted After Retention
1. **Action:** Another family withdraws its application through the applicant link on `2027-03-01`; the clock passes `2027-09-01` (`clock.Clock`).
2. **Expected:** The status is `WITHDRAWN` at once and the place returns to the pipeline. After 6 months the nightly job deletes applicant, bookings and documents and lists them in the deletion report; the applicant link answers *"link no longer valid"*.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-08.E1` | A bot sends 200 inquiries per minute with the honeypot filled. | Dropped silently (`200 OK`, nothing stored); `429` above the rate limit; no emails. |
| `UJ-08.E2` | The applicant link is used after the 14-day offer expired; another link belongs to a deleted applicant. | Expired offer: *"offer expired — your request was sent to the office"*; `UP-09` extends the offer with a reason (audited) or declines. Deleted applicant: generic *"link no longer valid"*, no status revealed. |
| `UJ-08.E3` | A declined applicant reaches 6 months after the decision (`clock.Clock`). | Applicant, feedback and documents deleted; entry in the deletion report. Waitlist opt-ins are kept until next year's decision. |
| `UJ-08.E4` | Both guardians accept at the same moment. | One conversion; the second click shows *"already accepted"*. |
| `UJ-08.E5` | Acceptance when an earlier promise already filled Kindergarten (`12/12`). | Warning *"Kindergarten full (12/12)"*; `UP-09` accepts with an override reason (`13/12`, badge, audit row) or moves the family to the waitlist. |
| `UJ-08.E6` | The trial feedback is requested through Sophie's applicant link and by finance (`UP-08`). | `PERMISSION_DENIED` for both; the applicant page shows no trace of the feedback. |
