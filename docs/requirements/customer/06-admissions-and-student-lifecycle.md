# Customer Requirements: Admissions, Enrollment & Student Lifecycle

Each requirement carries a unique identifier (`REQ-CUST-ADM-*`) referenced by User Journeys (`UJ-*`) and E2E tests.

A Swiss private school lives on a steady inflow of new families. This area covers everything **before** a child is enrolled (inquiry, trial days, waitlist, offer, contract) and everything at the **end** (withdrawal, graduation, exit) that is not part of the yearly rollover (`REQ-CUST-ACAD-011`).

---

## 1. Inquiry, Waitlist & Trial Days

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ADM-001` | MUST | **Public Inquiry Form (the Only Public Data Entry Point):** Prospective families submit an inquiry (guardian contact, child first name, birth year, desired entry date and stage, language, how they heard of the school, free-text message) through a public, localised form. They must acknowledge the privacy notice, and they receive a confirmation email. The form is protected against abuse without third-party captchas (honeypot, rate limiting, minimal proof-of-work), and no account is created at this stage. |
| `REQ-CUST-ADM-002` | MUST | **Applicant Pipeline & Waitlist:** The front office manages applicants per entry year and stage through explicit statuses (`INQUIRY` → `INFO_EVENT` → `TRIAL_SCHEDULED` → `TRIAL_COMPLETED` → `OFFERED` → `ACCEPTED` / `DECLINED` / `WITHDRAWN` / `WAITLISTED`). Waitlists are ordered by configurable criteria (sibling already enrolled, application date, stage balance), and capacity per stage and entry date is visible at a glance. Every status change is timestamped and attributable. |
| `REQ-CUST-ADM-003` | MUST | **Information Events & Trial Days (`Infoabende` / `Schnuppertage`):** The school publishes information events and trial-day slots per stage with capacities. Applicant families book them through a personal, expiring applicant link (no full account), and receive calendar invitations. Teachers record short structured trial-day feedback that is visible only to admissions staff and leadership. |
| `REQ-CUST-ADM-004` | MUST | **Offer, Digital Contract Acceptance & Conversion Without Retyping:** Leadership issues an offer with an expiry date. The applicant family reviews the enrollment contract PDF (tariff, half-day schedule, services, notice periods) and accepts it digitally through a click-to-accept step with identity confirmation via the invitation email. The acceptance is stored as an immutable signed record with document hash. On acceptance, the applicant record converts atomically into household(s), guardians (invited), student, enrollment, schedule, services, and tuition contract, and the enrollment fee/deposit invoice is issued (`REQ-CUST-FIN-011`). |
| `REQ-CUST-ADM-005` | MUST | **Applicant Data Minimisation & Deletion:** Applicant records that end in `DECLINED`, `WITHDRAWN` or expired offers are deleted automatically after the configured retention (default 6 months) unless the family explicitly opts in to remain on the waitlist for a later year. Trial-day feedback is never transferred into the student file without the family's knowledge. |

---

## 2. Re-Enrollment, Progression & Exit

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ADM-006` | SHOULD | **Re-Enrollment Confirmation (`Wiedereinschreibung`):** Before the rollover, families confirm continuation for the next school year (and may state schedule or service wishes) in a short workflow with a deadline. Families who have not responded are visible to leadership for follow-up. |
| `REQ-CUST-ADM-007` | MUST | **Mid-Year Withdrawal & Exit Checklist:** A guardian with custody (or administration on their behalf) submits a withdrawal with a requested last day. The system calculates the contractual end date from the notice period, and on confirmation runs an exit checklist in one place: future schedules, modules, meal/bus/care subscriptions and bookings end on the last day (soft termination); the final invoice with pro-rata and deposit offset is issued (`REQ-CUST-FIN-012`); M365 deprovisioning is scheduled for OS students; documents remain downloadable for guardians for a configured period; and guardian accounts without other enrolled children expire after that period. |
| `REQ-CUST-ADM-008` | MUST | **Grade Repetition, Skipping & Stage Changes:** Leadership can mark a student to repeat or skip a grade, or change stage during the year (e.g. Kindergarten → Primary). The change is reflected in the rollover preview, the tariff and the eligible module catalog from its effective date, without rewriting history. |
| `REQ-CUST-ADM-009` | SHOULD | **On-Demand School Confirmations (`Schulbestätigung`):** Guardians (and OS students) download signed attendance/enrollment confirmations as PDFs (e.g. for authorities, scholarships or employers), localised in the user's language. Each issued confirmation has a verification code that the school can check. |
| `REQ-CUST-ADM-010` | SHOULD | **Siblings & Returning Families:** When a family with an enrolled child applies for a sibling, the applicant links to the existing household (no duplicate guardian records), and sibling discounts apply automatically on acceptance. |
