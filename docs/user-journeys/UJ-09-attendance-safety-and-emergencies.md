# User Journey `UJ-09`: Roll Call, Missing-Child Alert, Leave Requests & Emergencies

- **Actors:** `UP-04` (Teacher Lukas), `UP-11` (Substitute Sarah), `UP-12` (Secretary Andrea), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-14` (Anna & Daniel Graf), `UP-07` (Care Claudia), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-ACAD-015`, `REQ-CUST-OPS-007`, `REQ-CUST-OPS-016`, `REQ-CUST-COMM-011`, `REQ-CUST-GOV-003`, `REQ-CUST-GOV-010`, `REQ-CUST-ADM-009`, `REQ-CUST-SAFE-001`–`REQ-CUST-SAFE-012`, `REQ-TECH-SYS-007`, `REQ-TECH-RPC-010`, `REQ-TECH-DB-004`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-013`, `REQ-TECH-QA-004`, `REQ-TECH-QA-010`
- **Features:** `safety`: S1, S2, S5, S6, S8–S10, E1, E3–E5, E7. `absences` (proxy absences, leave requests): S3, S4, E2, E8. `safety` + `health`: S7, E6. Cascades reach `meals`, `bus`, `care` when on.
- **Preconditions:**
  1. `UP-04`'s class: 22 students expected Wednesday morning; Leo's absence unreported. Deadline `08:30`; guardian window 15 min.
  2. Lina Graf: active KESB pickup restriction for Daniel. Leo has 1 approved leave day this year.

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-09.S1` — Roll Call & Missing-Child Alert with Escalation
1. **Action:** `08:10`, `UP-04` opens roll call (reported absences prefilled), marks Leo *absent, not reported*, submits.
2. **Expected:** Live, each custodial guardian gets an unmutable alert. The portal shows *"Leo ist heute nicht in der Schule angekommen. Bitte bestätigen."*; push and email say only *"Wichtige Mitteilung der Schule – bitte sofort öffnen"* with a deep link (no name, no detail).
3. **Action:** No answer by `08:25` (`clock.Clock`).
4. **Expected:** `UP-12` gets an escalation task with emergency contacts, reaches the grandmother (*"ill, forgot to report"*), records a proxy absence (`UJ-09.S3`) and closes the case; timeline: alert → escalation → call → outcome.

### `UJ-09.S2` — Late Arrival & Pre-Announced Early Pickup
1. **Action:** `UP-01` announces Leo's `11:00` pickup by *Ruth Keller*. Another child arrives `08:40`, marked `LATE`.
2. **Expected:** `LATE` closes that child's open case. At `11:00` roll call shows the pickup; Ruth is on the list; Leo `LEFT_EARLY (11:02, Ruth Keller)`; his return ride (and any *Hort* booking) for that day is cancelled.

### `UJ-09.S3` — Proxy Absence by Phone
1. **Action:** `07:40`, Reto calls; `UP-12` records Mael absent (full day, illness), caller *"Reto Wyss, father"*.
2. **Expected:** The `UJ-03.S1` cascade runs. Reto and Sandra get *"Absence recorded by the school office on your behalf"*; the record names `UP-12` and the caller.

### `UJ-09.S4` — Leave Requests Decided Individually
1. **Action:** `UP-01` requests a day off for Leo (`2027-03-12`), later 3 days for a family trip.
2. **Expected:** Both stay `PENDING` and appear in `UP-09`'s queue with Leo's leave so far (`1 day`). `UP-09` approves the first (cascades as an absence) and 1 trip day, rejecting the rest with a reason. `UP-01` sees each decision live; summary `3 days`.

### `UJ-09.S5` — Storm Closure Broadcast with Acknowledgement Tracking
1. **Action:** `06:30`, `UP-09` sends the template *"Schule geschlossen – Sturmwarnung"* school-wide.
2. **Expected:** Each guardian gets it in their language despite digest or mute, with a banner until acknowledged. Dashboard reaches `38 / 40` households; `UP-12` prints the 2 missing as an A4 call list. Today's bus, meals and care are cancelled and not billed.

### `UJ-09.S6` — Evacuation Drill with Offline Headcount
1. **Action:** `10:05`, `UP-09` starts a drill; `UP-04`, `UP-11` and `UP-07` open their headcount lists; `UP-04` is offline for 2 min.
2. **Expected:** Each list holds exactly who is expected on site at `10:05`. Offline marks sync once on reconnect; `100 % accounted` at `10:11`. Drill logged with duration; the cached list is unreadable afterwards.

### `UJ-09.S7` — Accident Report & Medication Administration
1. **Action:** Leo falls at break; `UP-04` files an accident report (time, place, cooling pack, no doctor). At `15:45` `UP-07` records Leo's antihistamine dose.
2. **Expected:** `UP-01` is notified live and can download the PDF. Both entries are health tier: encrypted, visible only to involved staff, `UP-09` and guardians, each access via `audit.append`. A scheduled dose unrecorded after 30 min reminds `UP-07`.

### `UJ-09.S8` — Pickup Restriction Enforcement
1. **Action:** Daniel Graf comes to *Hort* for Lina.
2. **Expected:** `UP-07` sees the red banner *"Abholung durch Vater nicht berechtigt (KESB-Entscheid)"* with the document reference; release blocked (court order), escalation to `UP-09` offered. Daniel's portal shows Lina's information as before, with no trace of the restriction.

### `UJ-09.S9` — Excursion Mode with Offline Participant List
1. **Action:** `UP-04` starts excursion mode for *Autumn Forest Excursion* (`09:00–15:00`) and loses network.
2. **Expected:** Participant list, consented emergency cards and guardian phones readable offline; departure and return headcounts sync later. At `15:00` or *End excursion* the cache becomes unreadable.

### `UJ-09.S10` — Attendance Overview & Frequent-Absence Flag
1. **Action:** Mentor `UP-04` opens the term attendance overview.
2. **Expected:** Per student: reported, unreported, late, leave. Above the threshold (e.g. 5 late arrivals in 4 weeks) flagged for a supportive talk. No reasons shown; yearly export anonymised.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-09.E1` | A roll call is not submitted by `08:30`. | *"Roll call missing"* task to `UP-12` and the teacher; no parent alerts until recorded. |
| `UJ-09.E2` | Info-only Daniel reports Lina absent or requests leave. | `PERMISSION_DENIED`. Missing-child alerts for info-only parents only if enabled (default off). |
| `UJ-09.E3` | A guardian answers *"Leo is with me"* during escalation. | Case closes with that outcome; `UP-12` told to stop calling. |
| `UJ-09.E4` | Emergency broadcast while SMTP is down. | Portal and push at once; email retries; *"email delayed"* per household; acknowledgements still count. |
| `UJ-09.E5` | Two staff mark the same child at once, one offline. | Both marks kept; count +1; no conflict. |
| `UJ-09.E6` | `UP-11` opens an accident report from last week's substitution class. | `PERMISSION_DENIED` (substitution ended). |
| `UJ-09.E7` | First school day after spring DST (Monday `2027-03-29`). | Deadline fires at `08:30` local. |
| `UJ-09.E8` | `UP-01` requests 3 *Schnupperlehre* days for Nora (`REQ-CUST-ACAD-015`). | Leave type `SCHNUPPERLEHRE`, listed separately; transition document (attendance confirmation + report extract) downloadable. |
