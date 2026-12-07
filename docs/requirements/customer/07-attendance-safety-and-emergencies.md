# Customer Requirements: Attendance, Child Safety & Emergencies

Each requirement carries a unique identifier (`REQ-CUST-SAFE-*`) referenced by User Journeys (`UJ-*`) and E2E tests.

The absence cascade (`REQ-CUST-OPS-002`) handles absences that **parents report**. This area covers the opposite and more dangerous case: a child who is **expected but not there**, plus school-wide emergencies. Here, reliability matters more than convenience. Every feature has a defined offline or paper fallback.

---

## 1. Daily Attendance

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-SAFE-001` | MUST | **Roll Call per Half-Day / Module:** Teachers take attendance on a phone or tablet for each half-day or module session, using the list of expected students pre-filled from schedules, allocations, reported absences and substitutions. Statuses are `PRESENT`, `ABSENT_REPORTED`, `ABSENT_UNREPORTED`, `LATE` (with arrival time) and `LEFT_EARLY` (with time and pickup person). Taking attendance for 25 children takes less than 30 seconds (all present by default, tap the exceptions). |
| `REQ-CUST-SAFE-002` | MUST | **Missing-Child Alert & Escalation:** If an expected child is marked `ABSENT_UNREPORTED` (or attendance is still missing at a configurable time, e.g. `08:30`), all guardians with custody are alerted immediately on every channel (portal, Web Push, email; never muted). If no guardian confirms within a configurable time (e.g. 15 min), the front office receives an escalation task with the prioritised emergency contact list. The case stays open until someone resolves it with an outcome (*"with parent"*, *"illness, forgot to report"*, *"found at school"*, *"police informed"*), and the whole timeline is recorded. |
| `REQ-CUST-SAFE-003` | MUST | **Late Arrival & Early Pickup:** Guardians can pre-announce a late arrival or early pickup (time + pickup person). Teachers see it on the roll call, and the early pickup checks the authorised pickup list (`REQ-CUST-OPS-011`). Late arrivals resolve open missing-child cases automatically. |
| `REQ-CUST-SAFE-004` | MUST | **Proxy Absence Entry by Staff:** Front office staff record absences for families who phone in, with the caller's name and relationship. The proxy absence triggers the full cascade (`REQ-CUST-OPS-002`) and notifies all custodial guardians that an absence was recorded on their behalf. |
| `REQ-CUST-SAFE-005` | MUST | **Planned Leave Requests & Joker Day Quotas (`Dispensationsgesuch` / `Jokertage`):** Guardians request planned leave (family events, appointments, *Schnupperlehre*) in advance. Requests up to a configurable limit (e.g. cantonal model: 2 *Jokertage* per school year without justification) are approved automatically and counted against the quota. Requests beyond the quota go to leadership for a decision with a reason. Approved leave cascades like an absence on the affected days only. |
| `REQ-CUST-SAFE-006` | SHOULD | **Attendance Overview & Reports:** Mentors and leadership see per-student absence summaries (reported, unreported, late, leave days used) with thresholds that flag frequent absence for a supportive conversation. Absence reasons stay hidden from anyone without a need to know. Yearly statistics can be exported as anonymised aggregates. |

---

## 2. Emergencies & Incidents

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-SAFE-007` | MUST | **Emergency Broadcast with Acknowledgement Tracking:** Leadership (or the on-duty person) sends an emergency broadcast (school closure due to storm, outbreak, incident, early dismissal) to the whole school, a stage, a bus route or the participants of an event, with templates in all four languages. Broadcasts override every notification preference, show as a persistent banner until acknowledged, and track acknowledgement per household live. Unacknowledged households can be re-notified or exported as a call list. |
| `REQ-CUST-SAFE-008` | MUST | **Evacuation & Lockdown Headcount:** During an evacuation (drill or real), the person in charge starts an evacuation event. Each teacher sees the list of children and staff who should currently be on site (from schedules, roll call, care, absences and visitors) and marks them as accounted for at the assembly point. The leadership dashboard shows a live count of missing people per area. The list remains usable when offline (encrypted cached roster, like the bus) and as a pre-printed list (`REQ-CUST-OPS-016`). Drills are logged with duration and outcome. |
| `REQ-CUST-SAFE-009` | SHOULD | **Accident & Incident Reports (`Unfallmeldung`):** Staff record accidents or incidents involving a child (time, place, description, first aid given, witnesses, whether a doctor was involved). Custodial guardians are notified, and the report can be exported as a PDF for accident insurance. Reports are classified as sensitive, are visible only to involved staff, leadership and guardians, and are subject to the DSV audit log. |
| `REQ-CUST-SAFE-010` | SHOULD | **Medication Plans & Administration Log:** With health consent, guardians store medication plans (medication, dose, times, emergency medication such as an EpiPen, with written authorisation). Staff record every administration (who, when, dose, observation). Missed scheduled doses raise a reminder to the responsible staff member. Health-tier encryption and DSV auditing apply. |
| `REQ-CUST-SAFE-011` | SHOULD | **Excursion & Camp Mode:** For excursions and camps (`REQ-CUST-COMM-002`), the leading teacher activates an event mode: an offline-capable participant list with headcount, consented emergency cards and guardian phone numbers, valid only for the event window, with the same ephemeral encryption as the bus cache (`REQ-TECH-SEC-007`). |
| `REQ-CUST-SAFE-012` | MUST | **Pickup Restrictions & Custody Alerts:** Administration can record court or authority (KESB) restrictions on a child (e.g. *"father not authorised to pick up"*) with a document reference and validity. Restrictions show as a prominent red banner on every pickup, care, roll call and excursion view for authorised staff, and are never shown to the restricted person. |
