# Customer Requirements — Admissions & Student Lifecycle (`REQ-CUST-ADM`)

Everything before enrollment (inquiry → contract) and at the end (withdrawal, exit) that the yearly rollover does not cover.

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ADM-001` | MUST | **Public inquiry form:** the only public data entry point. Localised, with a privacy-notice acknowledgement and a confirmation email. Protected by a honeypot and rate limits ([ADR-19](../../DECISIONS.md)). No account is created. |
| `REQ-CUST-ADM-002` | MUST | **Applicant pipeline & waitlist:** statuses `INQUIRY → INFO_EVENT → TRIAL_SCHEDULED → TRIAL_COMPLETED → OFFERED → ACCEPTED / DECLINED / WITHDRAWN / WAITLISTED`. Waitlists per entry year and stage are ordered by configurable criteria (siblings first), with visible capacity. |
| `REQ-CUST-ADM-003` | MUST | **Info events & trial days:** bookable through an expiring applicant link (no account), with calendar invites. Teachers' trial feedback is visible only to admissions staff and leadership. |
| `REQ-CUST-ADM-004` | MUST | **Offer & digital acceptance:** an offer with expiry and contract PDF. Click-to-accept is confirmed via each guardian's email and stored as an immutable record (timestamps, emails, PDF hash). Acceptance converts the applicant atomically into household, guardians (invited), student, enrollment, schedule, services and contract, and issues the fee/deposit invoice. |
| `REQ-CUST-ADM-005` | MUST | **Applicant data deletion:** declined, withdrawn or expired applicants are deleted after the retention period (default 6 months) unless the family opts in to the next year's waitlist. |
| `REQ-CUST-ADM-006` | SHOULD | **Re-enrollment (*Wiedereinschreibung*):** families confirm the next year (with optional wishes) by a deadline. Non-responders are listed for follow-up. |
| `REQ-CUST-ADM-007` | MUST | **Withdrawal & exit checklist:** a custodial guardian (or the office) requests a last day. The contractual end follows from the notice period. Confirmation ends all future periods, issues the final invoice (pro rata, deposit offset), schedules M365 removal, keeps documents downloadable for a configured period, and expires accounts without other enrolled children. |
| `REQ-CUST-ADM-008` | MUST | **Repetition, skipping, stage change:** effective-dated changes flow into rollover, tariff and module eligibility without rewriting history. |
| `REQ-CUST-ADM-009` | SHOULD | **School confirmations (*Schulbestätigung*):** localised PDF on demand with a verification code. |
| `REQ-CUST-ADM-010` | SHOULD | **Siblings:** a sibling applicant links to the existing household (no duplicate guardians), and the sibling discount applies on acceptance. |
| `REQ-CUST-ADM-011` | MUST | **Pupil lists:** a yearly PDF + CSV of enrolled pupils per home municipality (name, birth date, grade, guardians' address), plus an export on request at any time. Template, recipients and due date are settings (default due date: 4 weeks after the school-year start); a reminder appears 2 weeks before the due date and stays until the export is done. The Fribourg duty is assumed, not yet confirmed ([ADR-22](../../DECISIONS.md)). |
