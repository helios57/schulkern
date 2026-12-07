# Customer Requirements — Attendance, Child Safety & Emergencies (`REQ-CUST-SAFE`)

Covers the dangerous case: a child who is **expected but not there**, plus school-wide emergencies. Every feature has a paper fallback (`REQ-CUST-OPS-016`).

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-SAFE-001` | MUST | **Roll call:** per half-day or module, pre-filled from schedules, allocations, absences and substitutions. Statuses: `PRESENT`, `ABSENT_REPORTED`, `ABSENT_UNREPORTED`, `LATE` (time), `LEFT_EARLY` (time, pickup person). Everyone is present by default, so 25 children take `< 30 s`. |
| `REQ-CUST-SAFE-002` | MUST | **Missing-child alert:** an `ABSENT_UNREPORTED` child (or a roll call still missing at a set time, e.g. `08:30`) triggers an unmutable alert to all custodial guardians. With no confirmation within a set time (e.g. 15 min), the office gets an escalation task with emergency contacts. The case stays open until resolved with an outcome, and the full timeline is kept. |
| `REQ-CUST-SAFE-003` | MUST | **Late arrival & early pickup:** guardians pre-announce them (time, pickup person). Early pickup is checked against the pickup list. A late arrival closes an open missing-child case. |
| `REQ-CUST-SAFE-004` | MUST | **Proxy absence:** the office records phoned-in absences with the caller's name and relationship. The full cascade runs, and all custodial guardians are notified. |
| `REQ-CUST-SAFE-005` | MUST | **Planned leave requests:** guardians request leave in advance (dates, half-days, type, reason). There is no quota and no auto-approval: leadership decides each request individually (approve fully or partly, or reject with a reason), seeing the student's leave already approved this school year ([ADR-22](../../DECISIONS.md)). Guardians see the state live. Approved leave cascades like an absence. |
| `REQ-CUST-SAFE-006` | SHOULD | **Attendance overview:** per-student counts (reported, unreported, late, leave used) with thresholds for a supportive conversation. Reasons stay hidden from people without a need to know. Yearly export as anonymised aggregates. |
| `REQ-CUST-SAFE-007` | MUST | **Emergency broadcast:** to the school, a stage, a route or event participants, with templates in all UI languages. Overrides preferences, shows a persistent banner until acknowledged, and tracks acknowledgement live. Unacknowledged households export as a call list. |
| `REQ-CUST-SAFE-008` | SHOULD | **Evacuation headcount:** the list of people expected on site, marked as accounted for by staff, with a live missing count for leadership. Works offline via the vault (`REQ-TECH-RPC-010`). The pre-printed list remains the guaranteed fallback. |
| `REQ-CUST-SAFE-009` | SHOULD | **Incident reports (*Unfallmeldung*):** time, place, description, first aid, witnesses, doctor. Guardians are notified, and a PDF is available for insurance. Health tier. |
| `REQ-CUST-SAFE-010` | SHOULD | **Medication:** with health consent, plans (drug, dose, times, emergency medication, written authorisation) and an administration log. Missed doses remind the responsible staff. Health tier. |
| `REQ-CUST-SAFE-011` | SHOULD | **Excursion mode:** an offline participant list with headcount, emergency cards and guardian phones, valid only during the event (same ephemeral encryption as the bus). |
| `REQ-CUST-SAFE-012` | MUST | **Pickup restrictions:** court or KESB restrictions with document reference and validity show as a red banner on every pickup, care, roll-call and excursion view. Never visible to the restricted person. |
