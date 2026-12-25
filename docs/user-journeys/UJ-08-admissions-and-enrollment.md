# User Journey `UJ-08`: Inquiry, Trial Days, Waitlist & Digital Enrollment

- **Actors:** `UP-13` (Applicant Family Dubois), `UP-12` (Secretary Andrea), `UP-09` (School Admin), `UP-04` (Teacher Lukas), `UP-08` (Finance Thomas), `UP-01` (Existing Family, Sibling)
- **Requirements:** `REQ-CUST-COMM-005`, `REQ-CUST-COMM-010`, `REQ-CUST-FIN-002`, `REQ-CUST-FIN-011`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-021`, `REQ-CUST-ADM-001`–`REQ-CUST-ADM-005`, `REQ-CUST-ADM-010`, `REQ-TECH-SYS-007`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-007`, `REQ-TECH-DB-008`, `REQ-TECH-SEC-012`, `REQ-TECH-SEC-013`, `REQ-TECH-QA-010`, `REQ-CUST-GOV-064`
- **Features:** `admissions` for every step. S4: each enabled feature adds its part through core's `Lifecycle` hook; fees become QR-bills with `finance`, else they go to the `BillingSink` CSV.
- **Preconditions:** 2027/28 open; Kindergarten 12 places, 11 promised; information evening `2027-01-20 19:30` (40 seats); 3 trial-day slots; applicant retention 6 months; fee `CHF 300.00` + `CHF 1'000.00` deposit; an offer is valid 14 days, an applicant link 14 days from the last email and, with an offer, until 30 days after the offer's last day.
- **Phone (390 px):** S1–S7, S30 and S32 also run in the phone project (boards `Inquiry`, `Applicant`, `Admissions`, `TrialFeedback`, `Home`, `SettingsSchool`).

## Scenarios

### `UJ-08.S1` — Public Inquiry Without an Account
1. **Action:** Sophie Dubois (`UP-13`) opens `/inquiry` in French, enters Émile (born 2022, Kindergarten, entry `2027-08-16`), herself and Julien as second parent, acknowledges the privacy notice and submits; a first try with an incomplete email address and without the acknowledgement marks both fields (screens: `Inquiry`).
2. **Expected:** One applicant (`INQUIRY`), no user account. Mailpit gets a French confirmation with an expiring applicant link. The page thanks her, names the address and says what comes next. The inquiry appears live on `UP-12`'s board, marked *Neu* (screens: `Admissions`).

### `UJ-08.S2` — Information Evening & Trial Day via the Applicant Link
1. **Action:** Via the link, Sophie books the information evening and a trial day (`2027-02-10`) (screens: `Applicant`). `UP-12` sets `TRIAL_SCHEDULED` (screens: `Admissions`).
2. **Expected:** Seats drop live (40 → 39); `.ics` invitations are sent in French; the applicant's status shows on `UP-12`'s board and as the step *Kennenlernen* on Sophie's page.

### `UJ-08.S3` — Waitlist, then Offer
1. **Action:** The last place goes to a priority sibling, so Émile is `WAITLISTED` (position 1, ahead of a later application). A family withdraws in March; `UP-09` offers Émile the place, valid 14 days (screens: `Admissions`, `Applicant`, `ContractPdf`).
2. **Expected:** Order: siblings first, then application date. Sophie's page says *Auf der Warteliste* and how the order works, never her position. The offer form is filled from the settings and the tariff (without `finance` the monthly amount is typed); the notice period is the one of the withdrawal settings, the same in the offer, on Sophie's page and in the contract. Sophie gets the offer email in French and sees the contract PDF (tariff, half-days, notice periods) via her link.

### `UJ-08.S4` — Contract Acceptance & Atomic Conversion
1. **Action:** Sophie opens the offer through her own email link, enters Émile's date of birth and the address, and clicks *Accept contract*; Julien does the same through his own link (screens: `Applicant`, `ContractPdf`).
2. **Expected:** After Sophie's click nothing is created yet: her page names Julien as missing. Julien's click converts in one transaction: acceptance record (contract `sha256`, times, emails); household (Type S), 2 guardians (`INVITED`, `fr-CH`), Émile with his first day `16.08.2027` and contract; fee and deposit as separate QR-bills (`REQ-CUST-FIN-011`); invitations queued. 2027/28 does not exist yet: Émile waits for it without an enrolment, and with it for his timetable and services; when the school admin creates the year (`UJ-07.S3`), he stands there under *Neu* (for a released year with a class he is enrolled at once *(Go)*). Both parents read on their page, in French, that he has a place and that class and coach follow (*Émile hat einen Platz ab 16.08.2027. Klasse und Coach werden noch mitgeteilt.*). Trial feedback is not copied. `UP-12` reads on the application the points by hand, among them *Wohngemeinde über den Eintritt informieren*, and ticks them (screens: `Admissions`).

### `UJ-08.S5` — Sibling Application
1. **Action:** `UP-01` clicks *Geschwister anmelden* on her start page and applies for a third child, Mila; `UP-09` makes an offer, and `UP-01` accepts it in the portal (screens: `Home`, `Applicant`).
2. **Expected:** Linked to the Keller household (no duplicate guardians). On acceptance the sibling discount applies and the child appears live among `UP-01`'s children. Mila stands ahead of applicants without siblings on the waitlist. An info-only guardian and one without `custody` do not see *Geschwister anmelden* (`PERMISSION_DENIED` by raw RPC).

### `UJ-08.S6` — Trial-Day Feedback for Admissions Staff Only
1. **Action:** After the trial day `UP-04` opens *Schnuppertage* and records feedback for Émile (the school's fields: social integration, language, notes) (screens: `TrialFeedback`); `UP-12` reads it and sets `TRIAL_COMPLETED` (screens: `Admissions`).
2. **Expected:** The feedback is visible to `UP-12` and `UP-09`; `UP-04` sees only what he recorded.

### `UJ-08.S7` — A Withdrawn Application Is Deleted After Retention
1. **Action:** Another family withdraws its application through the applicant link on `2027-03-01`, without ticking next year's waitlist; the clock passes `2027-09-01` (`clock.Clock`).
2. **Expected:** The status is `WITHDRAWN` at once and the place returns to the pipeline. After 6 months the nightly job deletes applicant, bookings and documents and lists them in the deletion report (codes and categories, no names), which `UP-09` reads; the applicant link answers *"link no longer valid"* (screens: `Applicant`, `Admissions`).

### `UJ-08.S30` — The Office Creates and Moves Information Evenings and Trial Days
1. **Action:** `UP-12` creates the information evening (`2027-01-20 19:30`, 40 seats) and 3 trial days, each with level, teacher, place and seats; later she moves the trial day of `2027-02-10`, which Sophie has booked, to `2027-02-11` with a message (screens: `Admissions`).
2. **Expected:** Applicants see the dates of their level live (screens: `Applicant`). Sophie gets an email in French with a new `.ics` that replaces the old one, and the teacher a notice; nobody else is told. Cancelling a date tells the same people.

### `UJ-08.S31` — An Offer or an Application Is Declined
1. **Action:** A family clicks *Platz ablehnen* on its offer. `UP-09` declines another application with a reason for the family (screens: `Applicant`, `Admissions`).
2. **Expected:** Both are `DECLINED`. The place of the first returns to the pipeline live and `UP-12` gets a notice. The second family gets an email in its language that names only the topic, and reads the reason on its page. Both pages name the day of the deletion and offer next year's waitlist.

### `UJ-08.S32` — Admission Settings
1. **Action:** `UP-09` opens the card *Aufnahme* of the school settings and sets the places per level for 2027/28 (Kindergarten 12), the validity of offers and applicant links, the order of the waitlist, fee and deposit, how long the link lives after an offer (30 days), the fields of the trial feedback, the months until deletion and the checklist by hand (screens: `SettingsSchool`).
2. **Expected:** The capacity on `UP-12`'s board and the values of the next offer follow live; an offer already made keeps its values. The change is audited and nobody is told. `UP-12` gets `PERMISSION_DENIED`.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-08.E1` | A bot sends 200 inquiries per minute with the honeypot filled. | Dropped silently (`200 OK`, nothing stored); `429` above the rate limit; no emails. |
| `UJ-08.E2` | The applicant link is used after the 14-day offer expired; another link belongs to a deleted applicant (screens: `Applicant`, `Admissions`, `Requests`). | Expired offer: *"offer expired — your request was sent to the office"*; `UP-09` extends the offer with a reason and a new last day (audited) or declines, and the family is told by email with the reason. Opening the link again sends no second request. Deleted applicant: generic *"link no longer valid"*, no status revealed. |
| `UJ-08.E3` | A declined applicant reaches 6 months after the decision (`clock.Clock`). | Applicant, feedback and documents deleted; entry in the deletion report. Waitlist opt-ins are kept until next year's decision. |
| `UJ-08.E4` | Both guardians accept at the same moment, each through the own link; then one of them clicks again. | Both acceptances are stored, one conversion; every further click shows *"already accepted"*. |
| `UJ-08.E5` | Acceptance when an earlier promise already filled Kindergarten (`12/12`) (screens: `Applicant`, `Admissions`). | Both acceptances are stored, nothing is converted yet: the family's page says that the place is being checked. `UP-09` reads the warning *"Kindergarten full (12/12)"*; `UP-09` accepts with an override reason (`13/12`, badge, audit row) or moves the family to the waitlist; the family is told either way. |
| `UJ-08.E6` | The trial feedback is requested through Sophie's applicant link and by finance (`UP-08`). | `PERMISSION_DENIED` for both; the applicant page shows no trace of the feedback (screens: `Applicant`). |
| `UJ-08.E30` | Sophie opens her applicant link after it expired, while her application is still open (screens: `Applicant`). | The same page as for a deleted applicant, *"link no longer valid"*, with *Neuen Link anfordern*. Whatever address she enters, the answer is the same sentence; a new link is mailed only to a guardian of an open application, at most 3 per hour and address. |
| `UJ-08.E31` | A trial day is fully booked (1/1) (screens: `Applicant`, `Admissions`). | The family reads *Ausgebucht* next to the other dates and whom to write to. `UP-12` enters another family anyway: warning *"Dieser Schnuppertag ist voll (1/1)"*, saved with a reason (badge, audit row). When a family cancels its booking on its page, the place is free again live. |
