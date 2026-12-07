# User Journey `UJ-03`: Atomic Absence Cascade across Classroom, Kitchen, Bus & Care

- **Actors:** `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-06` (Bus Driver Beat), `UP-07` (Care Claudia), `UP-08` (Finance Thomas)
- **Requirements:** `REQ-CUST-OPS-001`–`REQ-CUST-OPS-011`, `REQ-CUST-OPS-013`–`REQ-CUST-OPS-017`, `REQ-TECH-DB-003`, `REQ-TECH-RPC-002`, `REQ-TECH-RPC-005`, `REQ-TECH-SEC-007`, `REQ-TECH-QA-004`
- **Preconditions:**
  1. Leo, Tuesday: schedule `AM + PM`, vegetarian meal (consented peanut anaphylaxis), AM and PM ride on *Route Nord* (*Stop Dorfplatz*), *Hort* `15:30–17:30`.
  2. Free meal cancellation cutoff `08:00` on the day.
  3. Mael (`UP-02`) rides *Route Nord* to *Hofmatt Abzweigung* (Reto) Mon–Tue, *Thun Bahnhof* (Sandra) Wed–Fri.
  4. Live sessions open for `UP-04`, `UP-05` (kitchen tablet), `UP-06` (bus tablet), `UP-07` (care tablet).

## Scenarios

### `UJ-03.S1` — Absence before Cutoff (`07:15`), 5-Way Live Cascade
1. **Action:** Tuesday `07:15`, `UP-01` taps *"Report Leo Absent — Today (Full Day)"*, *Illness*, confidential note *"38.8°C fever"*.
2. **Expected (one transaction):** `absences` row; `meal_day_overrides` `kitchen_attending = false`, `billable = false`; `bus_ride_overrides` AM & PM `riding = false`; `after_school_bookings` `EXCUSED_ABSENT`; `domain_events` with scoped payloads.
3. **Expected (within 2 s, no reload):**
   - `UP-04`: Leo *Absent (Illness — "38.8°C fever")*.
   - `UP-05`: vegetarian total −1, Leo off the prep list; payload never contains *"38.8°C fever"*.
   - `UP-06`: Leo off the *Stop Dorfplatz* manifest.
   - `UP-07`: Leo *Absent* on the *Hort* roster.
   - `UP-01`: Tuesday calendar items show *Abgemeldet*.

### `UJ-03.S2` — Absence after Cutoff (`08:30`), Billable, *Kulanz*
1. **Action:** Thursday `08:30`, `UP-01` reports Leo absent for Thursday.
2. **Expected:** Kitchen count drops within 2 s (`kitchen_attending = false`); `billable = true` stays. `UP-08` later grants *Kulanz* with audit reason; `billable = false` shows live in `UP-01`'s finance preview.

### `UJ-03.S3` — Custody Bus Stops & Offline Sync (`UP-06`)
1. **Action:** `UP-06` starts *Route Nord* Tuesday `07:20`. Mael is at *Hofmatt Abzweigung*; guardian emergency numbers visible in the trip view (IndexedDB, encrypted with an in-memory WebCrypto key).
2. **Action:** `context.setOffline(true)`; `UP-06` checks Mael in offline.
3. **Action:** Online again after 5 minutes; check-in flushes idempotently and shows live in Reto's portal. At `08:10` *Complete Route*: key destroyed, numbers unreadable in UI and IndexedDB.

### `UJ-03.S4` — *Hort* Authorized Pickup (`UP-07`)
1. **Action:** `17:15`, grandmother *Ruth Keller* arrives. `UP-07` opens Leo's check-out card, finds her in `authorized_pickup_persons`, records pickup by *Ruth Keller*.

### `UJ-03.S5` — Weekly Menu with Allergens
1. **Action:** `UP-05` publishes next week's menu; Tuesday vegetarian declares *peanuts*, *celery*.
2. **Expected:** Menu in the parent portal and Leo's calendar entry *"Mittagstisch"*. Tuesday: red anaphylaxis badge on Leo (consented peanut tag ∩ allergen); no badge without a match.
3. **Action:** `UP-04` adds himself and a visiting speaker as staff/guest meals for Tuesday (`REQ-CUST-OPS-014`).
4. **Expected:** Vegetarian count +2 (name + menu type only). Month-end staff export lists `UP-04`'s meal; guest meal to the school's cost center.

### `UJ-03.S6` — Bus Delay to Affected Families Only
1. **Action:** `07:28`, `UP-06` taps *"+10 min"* on the *Route Nord* morning trip.
2. **Expected:** Guardians of today's riders (incl. Reto for Mael) get a live banner and Web Push *"Schulbus Route Nord: ca. 10 Min. Verspätung"*. Leo (`riding = false`) and other routes get nothing. Notice disappears when the trip completes.

### `UJ-03.S7` — Printable Outage Fallback
1. **Action:** `07:00`, `UP-12` prints class rosters, kitchen list, *Route Nord* manifest, emergency cards.
2. **Expected:** A4 portrait PDFs with print timestamp, confidentiality footer, complete columns (PNG preview check). Print in the admin audit trail and, because of health tags, logged via `audit.append`. No absence reasons on any list.

### `UJ-03.S8` — Same-Day Care & Holiday Care Week
1. **Action:** `11:00`, `UP-01` books an extra *Hort* afternoon today (lead time `2 h`, 1 place left), then 3 days of the autumn holiday care week.
2. **Expected:** Booking succeeds; `UP-07`'s roster updates live. A second family on the same place is waitlisted; `UP-07` can add them beyond capacity with a reason. Holiday days appear in Leo's calendar and as draft billing lines.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-03.E1` | Inspect raw Protobuf frames at `UP-05` and `UP-06` for an absence noted `"Fever / migraine"`. | `kitchen` and `bus_route` frames contain no medical/reason fields (server serialization, not CSS). |
| `UJ-03.E2` | Parent cancels a morning absence at `10:30` (*"Doctor cleared Leo for afternoon"*). | Afternoon class, *Hort* and return bus restored atomically; bus/kitchen cutoffs apply if the meal was dropped. |
| `UJ-03.E3` | Unauthorized or restricted non-custodial person attempts pickup. | Red warning banner; blocked unless `UP-09` records verified emergency guardian authorization. |
| `UJ-03.E4` | 30 absences at `07:30:00` while the kitchen tablet is offline 30 s (`context.setOffline`). | 30 consecutive `published_seq`, none skipped; `resilientStream` delivers all in order. |
| `UJ-03.E5` | *"Different stop today"* for Leo; target trip full. | Alternatives offered (*"not riding"*, *"direct pickup"*) or *"ask the office"*. `UP-12` overbooks with a reason; the driver's manifest shows *+1 over capacity*. |
| `UJ-03.E6` | Absence `Fri–Tue` over a weekend and a cantonal holiday Monday. | Overrides only Fri and Tue; no billable lines for weekend or holiday. |
| `UJ-03.E7` | Bus tablet dies mid-trip; driver logs in on a spare phone. | Manifest has synced check-ins; unsynced ones re-entered manually; idempotency keys prevent duplicates if the dead device flushes later. |
| `UJ-03.E8` | Parent reports an absence for a past date. | Rejected for guardians. Only `UP-12`/`UP-09` record retroactive absences, with a mandatory reason in the audit trail. |
