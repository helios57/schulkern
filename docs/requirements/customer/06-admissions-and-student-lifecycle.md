# Customer Requirements — Admissions & Student Lifecycle (`REQ-CUST-ADM`)

**Features** ([ADR-24](../../DECISIONS.md)): `admissions` 001–006, 009, 010 · core 007, 008, 011.

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ADM-001` | MUST | **Public inquiry form:** the only public data entry; localised, privacy-notice acknowledgement, confirmation email, honeypot and rate limits ([ADR-19](../../DECISIONS.md)); no account. |
| `REQ-CUST-ADM-002` | MUST | **Pipeline & waitlist:** `INQUIRY → INFO_EVENT → TRIAL_SCHEDULED → TRIAL_COMPLETED → OFFERED → ACCEPTED / DECLINED / EXPIRED`; `WAITLISTED → OFFERED` when a place frees up; `WITHDRAWN` from any state. Waitlists per entry year and stage, ordered siblings first, then inquiry date; capacity visible. |
| `REQ-CUST-ADM-003` | MUST | **Info events & trial days:** booked via an expiring applicant link (no account) with calendar invites; trial feedback only for admissions staff and the school admin. |
| `REQ-CUST-ADM-004` | MUST | **Offer & digital acceptance:** offer with expiry and contract PDF; click-to-accept confirmed via each guardian's email, stored immutably (timestamps, emails, PDF hash). Acceptance atomically creates household, invited guardians, student, enrollment and enabled features' data, and bills fee and deposit (`billable_lines`). Over capacity warns. An expired offer link sends a request to the office; the admin can extend the offer with a reason. |
| `REQ-CUST-ADM-005` | MUST | **Applicant deletion:** declined, withdrawn or expired applicants are deleted after retention (default 6 months) unless they opt in to next year's waitlist. |
| `REQ-CUST-ADM-006` | SHOULD | **Re-enrollment (*Wiedereinschreibung*):** families confirm next year (optional change requests) by a deadline; non-responders listed. |
| `REQ-CUST-ADM-007` | MUST | **Withdrawal & exit checklist:** a custodial guardian or the office requests a last day; the notice period sets the end. Confirmation ends future periods, issues the final invoice (pro rata, deposit offset), schedules M365 removal, keeps documents downloadable for a set period, and expires accounts without other enrolled children. |
| `REQ-CUST-ADM-008` | MUST | **Repetition, skipping, stage change:** effective-dated, flowing into rollover, tariff and module eligibility without rewriting history. |
| `REQ-CUST-ADM-009` | SHOULD | **School confirmations (*Schulbestätigung*):** localised PDF on demand with a verification code. |
| `REQ-CUST-ADM-010` | SHOULD | **Siblings:** a sibling applicant links to the existing household; the sibling discount applies on acceptance. |
| `REQ-CUST-ADM-011` | MUST | **Pupil lists and statistics export on request:** PDF + CSV of enrolled pupils per home municipality (name, birth date, grade, guardians' address) for a chosen reference date; and, for the official pupil statistics, one CSV of the pupils enrolled on a reference date with birth date, sex, nationality, first language, home municipality, grade, class, curriculum status and AHV number (the partner school's current practice, database design, 2026-12-08); the same export exists for staff (birth date, sex, nationality, first language, AHV number; owner, 2026-12-08); missing values warn and the office exports anyway with a reason. Office only; no due dates or reminders ([ADR-22](../../DECISIONS.md)). |
