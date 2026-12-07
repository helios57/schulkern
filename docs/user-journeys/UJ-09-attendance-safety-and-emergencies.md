# User Journey `UJ-09`: Roll Call, Missing-Child Alert, Leave Requests & Emergencies

- **Primary Actors:** `UP-04` (Teacher Lukas), `UP-11` (Substitute Sarah), `UP-12` (Secretary Andrea), `UP-01` (Parent Mirjam), `UP-14` (Anna & Daniel Graf), `UP-07` (Care Claudia), `UP-06` (Bus Driver Beat), `UP-09` (School Admin)
- **Covered Customer Requirements:** `REQ-CUST-SAFE-001` – `REQ-CUST-SAFE-012`, `REQ-CUST-OPS-016`, `REQ-CUST-COMM-011`, `REQ-CUST-ACAD-015`
- **Covered Technical Requirements:** `REQ-TECH-RPC-010`, `REQ-TECH-SEC-007`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-013`, `REQ-TECH-SYS-007`, `REQ-TECH-QA-010`

---

## Preconditions (Test Seed)
1. `UP-04`'s Primary class has 22 expected students on Wednesday morning. Leo's absence is **not** reported.
2. The unreported-absence deadline is `08:30`, and the guardian confirmation window is 15 min.
3. Lina Graf (`UP-14`) has an active KESB pickup restriction for Daniel. The Joker-day quota is 2 per school year.

---

## Happy-Path Scenarios

### `UJ-09.S1` — 30-Second Roll Call & Missing-Child Alert with Escalation
1. **Action:** At `08:10`, `UP-04` opens the roll call. All students are pre-marked `PRESENT`, and the one reported absence shows as `ABSENT_REPORTED`. `UP-04` taps Leo → `ABSENT_UNREPORTED` and submits.
2. **Expected Result:** Within one second, `UP-01` (and every other custodial guardian of Leo) receives an unmutable alert in the portal, via Web Push and by email: *"Leo ist heute nicht in der Schule angekommen. Bitte bestätigen."*
3. **Action:** No guardian responds by `08:25` (`clock.Clock` advanced).
4. **Expected Result:** `UP-12` gets an escalation task with Leo's prioritised emergency contacts and guardian phone numbers. `UP-12` reaches the grandmother and resolves the task as *"illness, forgot to report"*. Resolving it creates a proxy absence (`UJ-09.S3`) and closes the case, with a complete timeline (alert → escalation → call → outcome).

### `UJ-09.S2` — Late Arrival & Pre-Announced Early Pickup
1. **Action:** `UP-01` pre-announces an early pickup of Leo at `11:00` today by grandmother *Ruth Keller*. Another child arrives at `08:40` and is marked `LATE`.
2. **Expected Result:** The late arrival automatically resolves that child's open missing-child case. At `11:00`, the roll call shows the pre-announced pickup. Verification checks Ruth against `authorized_pickup_persons`, and Leo becomes `LEFT_EARLY (11:02, Ruth Keller)`. The afternoon bus and *Hort* overrides cascade automatically.

### `UJ-09.S3` — Proxy Absence by Phone
1. **Action:** At `07:40`, Reto (`UP-02`) phones the school. `UP-12` records Mael's absence (full day, *illness*), caller *"Reto Wyss, father"*.
2. **Expected Result:** The full cascade runs (classroom, kitchen, bus, care, calendar as in `UJ-03.S1`). Both Reto **and** Sandra receive *"Absence recorded by the school office on your behalf"*. The record carries `recorded_by = UP-12` and the caller details.

### `UJ-09.S4` — Joker Day Within Quota, Leave Request Beyond Quota
1. **Action:** `UP-01` requests a Joker day for Leo (`2027-03-12`). Later, `UP-01` requests 3 more days for a family trip.
2. **Expected Result:** The first request is approved automatically (quota `1 / 2` used) and cascades like an absence for that day only. The second exceeds the quota and goes to `UP-09`, who approves 1 day and rejects 2 with a reason. All states update live, and the quota display is exact.

### `UJ-09.S5` — Storm Closure Emergency Broadcast with Acknowledgement Tracking
1. **Action:** At `06:30`, `UP-09` sends the template *"Schule geschlossen – Sturmwarnung"* to the whole school in all four languages.
2. **Expected Result:** Every guardian receives it regardless of digest/mute settings, in their own language, with a persistent banner until acknowledged. The live dashboard shows `0 → 38 / 40` households acknowledged. `UP-12` exports the 2 unacknowledged households as a call list (A4 PDF). Today's bus trips, meals and care are marked cancelled **without** billable charges.

### `UJ-09.S6` — Evacuation Drill with Offline Headcount
1. **Action:** `UP-09` starts an evacuation drill at `10:05`. `UP-04`, `UP-11` (active substitute) and `UP-07` open their headcount views. `UP-04`'s browser context goes offline for 2 minutes.
2. **Expected Result:** Each list contains exactly the people expected on site at `10:05` (schedules, roll call, early pickups, care, staff on duty). `UP-04` keeps marking students offline from the encrypted roster cache. On reconnect, the marks sync idempotently, and the dashboard reaches `100 % accounted` at `10:11`. The drill is logged with its duration, and the cached roster key is destroyed when the drill ends.

### `UJ-09.S7` — Accident Report & Medication Administration
1. **Action:** Leo falls during break. `UP-04` files an accident report (time, place, cooling pack applied, no doctor). Later, `UP-07` administers Leo's documented antihistamine dose at `15:45`.
2. **Expected Result:** `UP-01` is notified live and can download the report PDF for insurance. The report and the medication administration entry are encrypted (sensitive tier) and visible only to the involved staff, leadership and guardians. Every read and write appears in the sensitive-access log. A scheduled dose not recorded within 30 minutes raises a reminder to `UP-07`.

### `UJ-09.S8` — Pickup Restriction Enforcement
1. **Action:** Daniel Graf (`UP-14`) arrives at *Hort* and asks to take Lina home.
2. **Expected Result:** `UP-07`'s pickup card shows a red banner *"Abholung durch Vater nicht berechtigt (KESB-Entscheid)"* with the document reference. Release is blocked, and an escalation to `UP-09` is offered. Daniel's own portal shows Lina's calendar but **no** trace of the restriction record.

### `UJ-09.S9` — Excursion Mode with Offline Participant List
1. **Action:** `UP-04` activates event mode for the *Autumn Forest Excursion* (`09:00–15:00`). In the forest there is no network.
2. **Expected Result:** `UP-04`'s phone holds an encrypted participant list with headcount, consented emergency cards and guardian phone numbers, readable offline. Headcounts at the bus departure and return are recorded offline and synced later. At `15:00` (or on *End excursion*), the key is destroyed and the data becomes unreadable on the device.

### `UJ-09.S10` — Attendance Overview & Frequent-Absence Flag
1. **Action:** Mentor `UP-04` opens the term attendance overview for his mentor group.
2. **Expected Result:** Per student: reported, unreported, late and leave days used. A student above the configured threshold (e.g. 5 late arrivals in 4 weeks) is flagged for a supportive conversation. Absence reasons are not shown in the overview. The yearly export contains anonymised aggregates only.

---

## Edge, Safety & Privacy Cases

| Case ID | Trigger / Edge Condition | Expected System & Security Behavior |
| :--- | :--- | :--- |
| `UJ-09.E1` | The roll call has not been submitted by `08:30` for a whole class (teacher forgot). | `UP-12` and the teacher receive a *"roll call missing"* task. No mass alert goes to the class's parents until attendance is actually recorded. |
| `UJ-09.E2` | Info-only father `UP-14` Daniel tries to report Lina absent or request a Joker day. | `PERMISSION_DENIED`. He receives missing-child alerts **only** if the school configured information-right holders to receive safety alerts (default: no). |
| `UJ-09.E3` | A guardian acknowledges the missing-child alert with *"Leo is with me"* **after** escalation has started. | The escalation task closes automatically with that outcome, and the secretary is notified so that she stops calling. |
| `UJ-09.E4` | An emergency broadcast is sent while the SMTP provider is down. | Portal and Web Push deliver immediately. Email jobs retry with backoff, and the dashboard shows *"email delayed"* per household. Acknowledgements still count. |
| `UJ-09.E5` | Two staff members mark the same child as accounted for at the assembly point at the same time, one of them offline. | Both marks are kept (multi-witness), and the count increments once. There is no conflict error during an emergency. |
| `UJ-09.E6` | Substitute `UP-11` opens an accident report from a class she substituted last week. | `PERMISSION_DENIED` (substitution window expired). |
| `UJ-09.E7` | First school day after the spring DST change (Monday `2027-03-29`; clocks moved forward on Sunday). | The unreported-absence deadline triggers at `08:30` local time, not at `07:30` or `09:30` (`REQ-TECH-SYS-007`). |
| `UJ-09.E8` | OS student Nora's guardians request 3 *Schnupperlehre* days (`REQ-CUST-ACAD-015`). | Recorded as planned leave of type `SCHNUPPERLEHRE`, which does **not** reduce the Joker-day quota. `UP-01` can download a transition document (attendance confirmation + report extract) for the apprenticeship application. |
