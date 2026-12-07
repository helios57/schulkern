# User Journey `UJ-08`: Inquiry, Trial Days, Waitlist & Digital Enrollment

- **Actors:** `UP-13` (applicant family Dubois), `UP-12` (Secretary Andrea), `UP-09` (School Admin), `UP-04` (Teacher Lukas), `UP-08` (Finance Thomas), `UP-01` (existing family, sibling)
- **Requirements:** `REQ-CUST-ADM-001` – `REQ-CUST-ADM-005`, `REQ-CUST-ADM-010`, `REQ-CUST-FIN-011`, `REQ-TECH-SEC-012`, `REQ-TECH-SEC-013`, `REQ-TECH-DB-007`, `REQ-TECH-DB-008`, `REQ-TECH-SYS-009`, `REQ-CUST-GOV-021`
- **Preconditions:**
  1. Entry year 2027/28 open; Kindergarten 12 places, 11 promised.
  2. Information evening `2027-01-20 19:30` (40 seats); 3 Kindergarten trial-day slots.
  3. Applicant retention 6 months; enrollment fee CHF 300.00 + CHF 1'000.00 deposit.

## Scenarios

### `UJ-08.S1` — Public Inquiry Without an Account
1. **Action:** Sophie Dubois (`UP-13`) opens `/inquiry` in French, enters Émile (born 2022, Kindergarten, entry `2027-08-16`), acknowledges the privacy notice, submits.
2. **Expected:** One `applicants` row (`INQUIRY`), no `users` row. Mailpit gets a `fr-CH` confirmation with an expiring applicant link (SHA-256-hashed token). Inquiry appears live on `UP-12`'s board.

### `UJ-08.S2` — Information Evening, Trial Day & Feedback
1. **Action:** Via the link, Sophie books the information evening, later a trial day (`2027-02-10`). `UP-12` sets `TRIAL_SCHEDULED`. `UP-04` records feedback (*social integration, language, notes*).
2. **Expected:** Capacities drop live; `.ics` invitations sent. Feedback visible to `UP-12` and `UP-09` only (sensitive tier, encrypted), never via the applicant link.

### `UJ-08.S3` — Waitlist, then Offer
1. **Action:** The last place goes to a priority sibling. Émile is `WAITLISTED` (position 2). A family withdraws in March; `UP-09` offers Émile a place, expiring in 14 days.
2. **Expected:** Ranking: sibling first, then application date. Sophie gets the offer email in French and sees the contract PDF (tariff, half-days, notice periods) via the link.

### `UJ-08.S4` — Contract Acceptance & Atomic Conversion
1. **Action:** Sophie and Julien each confirm via their own email link and click *Accept contract*.
2. **Expected (one `pgx.Tx`):**
   - Acceptance record: contract PDF `sha256`, timestamps, both emails.
   - Created: household (Type S), 2 guardians (`INVITED`, `fr-CH`), student Émile, enrollment `[2027-08-16, 2028-07-31)`, schedule, services, tuition contract.
   - Fee and deposit as separate QR-bills (`REQ-CUST-FIN-011`); invitations queued.
   - Status `ACCEPTED`; trial feedback not copied to the student file.

### `UJ-08.S5` — Sibling Application
1. **Action:** `UP-01` applies for a third child from the parent portal.
2. **Expected:** Linked to the Keller household (no duplicate guardians). On acceptance the sibling discount applies and the child appears live in `UP-01`'s child switcher.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-08.E1` | Bot sends 200 inquiries/min with the honeypot filled. | Dropped silently (`200 OK`, nothing stored); above rate limit `429`; no emails. |
| `UJ-08.E2` | Applicant link used after offer expiry or applicant deletion. | Generic *"link no longer valid"* page; no status revealed. |
| `UJ-08.E3` | Declined applicant reaches 6 months after decision (`clock.Clock`). | Applicant, feedback and documents deleted; deletion report entry. Waitlist opt-ins kept until next year's decision. |
| `UJ-08.E4` | Both guardians accept concurrently. | One conversion (idempotent command + unique `applicant_id`); second click shows *"already accepted"*. |
| `UJ-08.E5` | Acceptance after a manual over-promise filled the stage. | Warning *"stage full (24/24)"*; leadership accepts with an override reason (stage shows `25/24`, badge, audit row) or puts the family on the waitlist. |
