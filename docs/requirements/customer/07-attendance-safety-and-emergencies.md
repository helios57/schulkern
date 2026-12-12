# Customer Requirements — Attendance, Child Safety & Emergencies (`REQ-CUST-SAFE`)

**Features** ([ADR-24](../../DECISIONS.md)): `safety` all others · `absences` 004, 005 · core 012. Covers a child **expected but not there** and school-wide emergencies; every view has a paper fallback (`REQ-CUST-OPS-016`).

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-SAFE-001` | MUST | **Roll call:** per half-day or module offering, pre-filled from enabled features (schedules, confirmed epoch plans, absences, substitutions). `PRESENT`, `ABSENT_REPORTED`, `ABSENT_UNREPORTED`, `LATE` (time), `LEFT_EARLY` (time, pickup person). Everyone is present by default: a class of 25 needs one tap per exception and one to submit. |
| `REQ-CUST-SAFE-002` | MUST | **Missing-child alert:** `ABSENT_UNREPORTED` (or roll call still missing at e.g. `08:30`) alerts all custodial guardians, unmutable; push and email subject never name the child. Unconfirmed after e.g. 15 min, the office gets an escalation task with emergency contacts. The case stays open until resolved with an outcome; the timeline is kept. |
| `REQ-CUST-SAFE-003` | MUST | **Late arrival & early pickup:** pre-announced by guardians (time, pickup person); early pickup is checked against the pickup list; a late arrival closes an open missing-child case. |
| `REQ-CUST-SAFE-004` | MUST | **Proxy absence:** the office records phoned-in absences with caller and relationship; the cascade runs and all custodial guardians are notified. |
| `REQ-CUST-SAFE-005` | MUST | **Planned leave requests:** guardians request leave (dates, half-days, type, reason). No quota or auto-approval: the school admin approves fully or partly, or rejects with a reason, seeing this year's approved leave ([ADR-22](../../DECISIONS.md)). Live states; approved leave cascades like an absence. |
| `REQ-CUST-SAFE-006` | SHOULD | **Attendance overview:** per-student counts (reported, unreported, late, leave) with thresholds for a supportive talk; the overview shows no reasons (who reads them: `REQ-CUST-OPS-001`); yearly anonymised export. |
| `REQ-CUST-SAFE-007` | MUST | **Emergency broadcast:** to school, stage, route or event participants with templates in all UI languages; overrides preferences, banner until acknowledged, live acknowledgements, call-list export of the rest. |
| `REQ-CUST-SAFE-008` | SHOULD | **Evacuation headcount:** expected people marked accounted for, live missing count; offline via the vault (`REQ-TECH-RPC-010`); the printed list stays the fallback. |
| `REQ-CUST-SAFE-009` | SHOULD | **Incident reports (*Unfallmeldung*):** time, place, description, first aid, witnesses, doctor; guardians notified; insurance PDF. Health tier. |
| `REQ-CUST-SAFE-010` | SHOULD | **Medication:** with consent, plans (drug, dose, times, emergency medication, written authorisation) and an administration log; missed doses remind staff. Health tier. |
| `REQ-CUST-SAFE-011` | SHOULD | **Excursion mode:** offline participant list with headcount, emergency cards and guardian phones, valid only during the event (bus-style ephemeral encryption). |
| `REQ-CUST-SAFE-012` | MUST | **Pickup restrictions:** court/KESB restrictions with document reference and validity show as a red banner on every pickup, care, roll-call and excursion view, never to the restricted person. Release needs a verified emergency authorisation by the administration. |
