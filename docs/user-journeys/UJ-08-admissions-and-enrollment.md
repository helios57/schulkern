# User Journey `UJ-08`: Inquiry, Trial Days, Waitlist & Digital Enrollment

- **Primary Actors:** `UP-13` (Applicant Family Dubois), `UP-12` (Secretary Andrea), `UP-09` (School Admin), `UP-04` (Teacher Lukas), `UP-08` (Finance Thomas), `UP-01` (existing family applying for a sibling)
- **Covered Customer Requirements:** `REQ-CUST-ADM-001` – `REQ-CUST-ADM-005`, `REQ-CUST-ADM-010`, `REQ-CUST-FIN-011`
- **Covered Technical Requirements:** `REQ-TECH-SEC-012`, `REQ-TECH-SEC-013`, `REQ-TECH-DB-007`, `REQ-TECH-DB-008`, `REQ-TECH-SYS-009`

---

## Preconditions (Test Seed)
1. Entry year 2027/28 is open. Kindergarten has 12 places, of which 11 are already promised.
2. An information evening (`2027-01-20 19:30`, 40 seats) and 3 Kindergarten trial-day slots exist.
3. Applicant retention is 6 months, and the enrollment fee is CHF 300.00 plus a CHF 1'000.00 deposit.

---

## Happy-Path Scenarios

### `UJ-08.S1` — Public Inquiry Without an Account
1. **Action:** Sophie Dubois (`UP-13`) opens `/inquiry` in French, fills in the form for Émile (birth year 2022, Kindergarten, entry `2027-08-16`), acknowledges the privacy notice and submits.
2. **Expected Result:** One `applicants` row (`INQUIRY`), **no** `users` row. A localised `fr-CH` confirmation email containing a personal applicant link (expiring, SHA-256-hashed token) is sent (Mailpit). The new inquiry appears live on `UP-12`'s admissions board.

### `UJ-08.S2` — Information Evening, Trial Day & Teacher Feedback
1. **Action:** Through the applicant link, Sophie books the information evening and later a trial day (`2027-02-10`). `UP-12` moves the status to `TRIAL_SCHEDULED`. After the day, `UP-04` records structured feedback (*social integration, language, notes*).
2. **Expected Result:** The bookings decrement capacities live and produce `.ics` invitations. The feedback is visible to `UP-12` and `UP-09` only (sensitive tier, encrypted). Sophie never sees it through the applicant link.

### `UJ-08.S3` — Waitlist, then Offer when a Place Frees Up
1. **Action:** The last place goes to a sibling applicant with priority. Émile is set to `WAITLISTED` (position 2). A family withdraws in March. `UP-09` issues an offer to Émile, expiring in 14 days.
2. **Expected Result:** The ranking follows the configured criteria (sibling first, then application date). Sophie receives the offer email in French and sees the contract PDF (tariff, half-days, notice periods) through the applicant link.

### `UJ-08.S4` — Digital Contract Acceptance & Atomic Conversion
1. **Action:** Sophie and Julien each confirm via their own email link and click *Accept contract*.
2. **Expected Atomic Result (1 `pgx.Tx`):** The acceptance record stores the contract PDF `sha256`, timestamps, and both confirming emails. A household (Type S address), 2 guardians (`INVITED`, `fr-CH`), the student Émile, an enrollment `[2027-08-16, 2028-07-31)`, a schedule, services and a tuition contract are created. The enrollment fee and the deposit are invoiced as separate QR-bills (`REQ-CUST-FIN-011`), and guardian invitations are queued. The applicant status becomes `ACCEPTED`, and the trial feedback is **not** copied into the student file.

### `UJ-08.S5` — Sibling Application from an Existing Family
1. **Action:** `UP-01` applies for a third child from inside the parent portal.
2. **Expected Result:** The applicant is linked to the existing Keller household (no duplicate guardian records). On acceptance, the sibling discount is applied automatically and the child appears in `UP-01`'s child switcher live.

---

## Edge, Abuse & Privacy Cases

| Case ID | Trigger / Edge Condition | Expected System & Security Behavior |
| :--- | :--- | :--- |
| `UJ-08.E1` | A bot submits 200 inquiries per minute, filling the honeypot field. | Honeypot submissions are dropped silently (`200 OK`, nothing stored). Above the rate limit, the form returns `429`, and the proof-of-work challenge difficulty increases. No email is sent for dropped requests. |
| `UJ-08.E2` | An applicant link is used after the offer expired or after the applicant was deleted. | A generic *"link no longer valid"* page, which reveals nothing about the application status. |
| `UJ-08.E3` | A declined applicant reaches 6 months after the decision (`clock.Clock` advanced). | The retention job deletes the applicant, trial feedback and documents, and writes a deletion report entry. An applicant who opted in to stay on the waitlist is kept until the next year's decision. |
| `UJ-08.E4` | Both guardians accept the same offer concurrently. | Exactly one conversion happens (idempotent command + unique constraint on `applicant_id`). The second click shows *"already accepted"*. |
| `UJ-08.E5` | An offer is accepted after the stage became full due to a manual over-promise. | Acceptance is blocked with `FAILED_PRECONDITION: CAPACITY`, and leadership is alerted. The family is never silently enrolled beyond capacity. |
