# User Journey `UJ-09`: Roll Call, Missing-Child Alert, Leave Requests & Emergencies

- **Actors:** `UP-04` (Teacher Lukas), `UP-11` (Substitute Sarah), `UP-12` (Secretary Andrea), `UP-01` (Parent Mirjam), `UP-14` (Anna & Daniel Graf), `UP-07` (Care Claudia), `UP-06` (Bus Driver Beat), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-SAFE-001`–`REQ-CUST-SAFE-012`, `REQ-CUST-OPS-016`, `REQ-CUST-COMM-011`, `REQ-CUST-ACAD-015`, `REQ-TECH-RPC-010`, `REQ-TECH-SEC-007`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-013`, `REQ-TECH-SYS-007`, `REQ-TECH-QA-010`
- **Preconditions:**
  1. `UP-04`'s Primary class: 22 students expected Wednesday morning; Leo's absence unreported.
  2. Unreported-absence deadline `08:30`; guardian confirmation window 15 min.
  3. Lina Graf (`UP-14`): active KESB pickup restriction for Daniel. Free-leave rules use the Fribourg defaults: 4 half-days per school year (unit `HALF_DAY`), 7 days' notice, assessment week `2027-03-22`–`26` blocked.

## Scenarios

### `UJ-09.S1` — 30-Second Roll Call & Missing-Child Alert with Escalation
1. **Action:** `08:10`, `UP-04` opens roll call: all `PRESENT`, the reported absence `ABSENT_REPORTED`. Sets Leo `ABSENT_UNREPORTED`, submits.
2. **Expected:** Within 1 s, every custodial guardian of Leo (incl. `UP-01`) gets an unmutable alert (portal, Web Push, email): *"Leo ist heute nicht in der Schule angekommen. Bitte bestätigen."*
3. **Action:** No response by `08:25` (`clock.Clock`).
4. **Expected:** `UP-12` gets an escalation task with Leo's prioritised emergency contacts and guardian phones. She reaches the grandmother, resolves *"illness, forgot to report"*: proxy absence created (`UJ-09.S3`), case closed with timeline alert → escalation → call → outcome.

### `UJ-09.S2` — Late Arrival & Pre-Announced Early Pickup
1. **Action:** `UP-01` pre-announces Leo's pickup at `11:00` by grandmother *Ruth Keller*. Another child arrives `08:40`, marked `LATE`.
2. **Expected:** `LATE` resolves that child's open missing-child case. At `11:00` roll call shows the pickup; Ruth checked against `authorized_pickup_persons`; Leo `LEFT_EARLY (11:02, Ruth Keller)`. Afternoon bus and *Hort* overrides cascade.

### `UJ-09.S3` — Proxy Absence by Phone
1. **Action:** `07:40`, Reto (`UP-02`) calls; `UP-12` records Mael absent (full day, *illness*), caller *"Reto Wyss, father"*.
2. **Expected:** Full `UJ-03.S1` cascade. Reto and Sandra both get *"Absence recorded by the school office on your behalf"*. Record: `recorded_by = UP-12` plus caller details.

### `UJ-09.S4` — Free Half-Days Within Quota, Leave Request Beyond Quota
1. **Action:** `UP-01` requests a free full day for Leo (`2027-03-12`, 2 half-days), later 3 more days for a family trip.
2. **Expected:** First auto-approved (quota `2 / 4` half-days), cascades as a one-day absence. Second (6 half-days) exceeds the remaining 2 → `UP-09` approves 1 day (`4 / 4`), rejects the rest with reason. A request inside the blocked assessment week, or with less than 7 days' notice, is never auto-approved and goes to `UP-09` with the reason shown. States live; quota exact.

### `UJ-09.S5` — Storm Closure Broadcast with Acknowledgement Tracking
1. **Action:** `06:30`, `UP-09` sends template *"Schule geschlossen – Sturmwarnung"* school-wide in all UI languages.
2. **Expected:** Every guardian gets it in their language despite digest/mute, banner until acknowledged. Dashboard `0 → 38 / 40` households. `UP-12` exports the 2 missing households as A4 PDF call list. Today's bus, meals, care cancelled, not billable.

### `UJ-09.S6` — Evacuation Drill with Offline Headcount
1. **Action:** `10:05`, `UP-09` starts a drill; `UP-04`, `UP-11` (active substitute), `UP-07` open headcount views. `UP-04` offline 2 min (`context.setOffline()`).
2. **Expected:** Each list = exactly who is expected on site at `10:05` (schedules, roll call, early pickups, care, staff on duty). `UP-04` marks from the encrypted roster cache; on reconnect marks sync idempotently; dashboard `100 % accounted` at `10:11`. Drill logged with duration; cached roster key destroyed at drill end.

### `UJ-09.S7` — Accident Report & Medication Administration
1. **Action:** Leo falls at break; `UP-04` files an accident report (time, place, cooling pack, no doctor). `15:45`, `UP-07` gives Leo's documented antihistamine dose.
2. **Expected:** `UP-01` notified live, can download the report PDF. Report and medication entry encrypted (sensitive tier), visible only to involved staff, leadership, guardians; every read/write via `audit.append`. Scheduled dose unrecorded after 30 min → reminder to `UP-07`.

### `UJ-09.S8` — Pickup Restriction Enforcement
1. **Action:** Daniel Graf (`UP-14`) comes to *Hort* for Lina.
2. **Expected:** `UP-07`'s pickup card: red banner *"Abholung durch Vater nicht berechtigt (KESB-Entscheid)"* with document reference; release blocked; escalation to `UP-09` offered. Daniel's portal shows Lina's calendar, no trace of the restriction.

### `UJ-09.S9` — Excursion Mode with Offline Participant List
1. **Action:** `UP-04` activates event mode for *Autumn Forest Excursion* (`09:00–15:00`); no network.
2. **Expected:** Phone holds an encrypted, offline-readable list (headcount, consented emergency cards, guardian phones). Departure and return headcounts recorded offline, synced later. At `15:00` or *End excursion*, key destroyed, data unreadable.

### `UJ-09.S10` — Attendance Overview & Frequent-Absence Flag
1. **Action:** Mentor `UP-04` opens the term attendance overview.
2. **Expected:** Per student: reported, unreported, late, leave days used. Above threshold (e.g. 5 late arrivals in 4 weeks) → flagged for a supportive conversation. No absence reasons. Yearly export: anonymised aggregates only.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-09.E1` | Class roll call not submitted by `08:30`. | *"Roll call missing"* task to `UP-12` and teacher; no mass parent alert until attendance is recorded. |
| `UJ-09.E2` | Info-only Daniel (`UP-14`) reports Lina absent or requests a Joker day. | `PERMISSION_DENIED`. Missing-child alerts only if enabled for information-right holders (default: no). |
| `UJ-09.E3` | Guardian answers *"Leo is with me"* after escalation started. | Escalation closes with that outcome; secretary notified to stop calling. |
| `UJ-09.E4` | Emergency broadcast while SMTP is down. | Portal and Web Push immediate; email retries with backoff; *"email delayed"* per household; acknowledgements count. |
| `UJ-09.E5` | Two staff mark the same child at once, one offline. | Both marks kept (multi-witness); count +1 once; no conflict error. |
| `UJ-09.E6` | `UP-11` opens an accident report from last week's substitution class. | `PERMISSION_DENIED` (substitution window expired). |
| `UJ-09.E7` | First school day after spring DST (Monday `2027-03-29`). | Deadline fires `08:30` local, not `07:30`/`09:30` (`REQ-TECH-SYS-007`). |
| `UJ-09.E8` | Nora's guardians request 3 *Schnupperlehre* days (`REQ-CUST-ACAD-015`). | Leave type `SCHNUPPERLEHRE`; Joker quota unchanged. `UP-01` downloads a transition document (attendance confirmation + report extract). |
