# User Journey `UJ-03`: Atomic Absence Cascade across Classroom, Kitchen, Bus & Care

- **Primary Actors:** `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-06` (Bus Driver Beat), `UP-07` (Care Claudia), `UP-08` (Finance Thomas)
- **Covered Customer Requirements:** `REQ-CUST-OPS-001` – `REQ-CUST-OPS-011`, `REQ-CUST-OPS-013` – `REQ-CUST-OPS-017`
- **Covered Technical Requirements:** `REQ-TECH-DB-003`, `REQ-TECH-RPC-002`, `REQ-TECH-RPC-005`, `REQ-TECH-SEC-007`, `REQ-TECH-QA-004`

---

## Preconditions (Test Seed)
1. Primary student **Leo** has a Tuesday schedule (`AM + PM`), a Tuesday vegetarian meal subscription (severe peanut anaphylaxis consented in health profile), a Tuesday morning & afternoon ride on *Route Nord* (*Stop Dorfplatz*), and Tuesday afternoon care (*Hort*, `15:30–17:30`).
2. Free meal cancellation cutoff is `08:00` on the meal day.
3. **Mael** (`UP-02`) rides *Route Nord* to Reto's stop (*Hofmatt Abzweigung*) on Mon–Tue and Sandra's stop (*Thun Bahnhof*) on Wed–Fri.
4. Open live browser sessions exist simultaneously for `UP-04` (Teacher), `UP-05` (Kitchen tablet), `UP-06` (Bus tablet), and `UP-07` (Care tablet).

---

## Happy-Path Scenarios

### `UJ-03.S1` — Pre-Cutoff Morning Absence (`07:15`) Triggers 5-Way Live Cascade
1. **Action:** At `07:15` Tuesday, `UP-01` taps *"Report Leo Absent — Today (Full Day)"*, selects *Illness*, and enters confidential note *"38.8°C fever"*.
2. **Expected Atomic DB State (1 `pgx.Tx`):**
   - `absences` row created.
   - `meal_day_overrides`: `kitchen_attending = false`, `billable = false` (submitted before `08:00`).
   - `bus_ride_overrides` (AM & PM): `riding = false`.
   - `after_school_bookings`: marked `EXCUSED_ABSENT`.
   - Commit-ordered `domain_events` published with scoped payloads.
3. **Expected Live Multi-Screen Result (Zero Reload, Within 2 s):**
   - **Teacher (`UP-04`):** Leo flips to *Absent (Illness — "38.8°C fever")*.
   - **Kitchen (`UP-05`):** Vegetarian total decrements by 1; Leo disappears from active prep list (**"38.8°C fever" is NEVER transmitted in kitchen payload!**).
   - **Bus Driver (`UP-06`):** Leo is struck from *Stop Dorfplatz* manifest.
   - **Care (`UP-07`):** Leo flips to *Absent* on afternoon *Hort* roster.
   - **Parent (`UP-01`):** Leo's calendar overlays Tuesday items as *Abgemeldet*.

### `UJ-03.S2` — Post-Cutoff Absence (`08:30`): Kitchen Count Drops, Meal Stays Billable (+ Kulanz Waiver)
1. **Action:** On Thursday at `08:30` (after `08:00` cutoff), `UP-01` reports Leo absent for Thursday.
2. **Expected Result:** `UP-05`'s kitchen count drops immediately (`kitchen_attending = false`), **while** `billable = true` is retained for Thursday's meal. `UP-08` (Finance) later exercises explicit *Kulanz* waiver with audit reason, flipping `billable = false` live on `UP-01`'s finance preview.

### `UJ-03.S3` — Alternating Custody Bus Stops & Rural Offline Dead-Zone Sync (`UP-06`)
1. **Action:** `UP-06` starts *Route Nord* Tuesday morning (`07:20`). Mael appears at Reto's stop (*Hofmatt Abzweigung*, Tuesday rule), and guardian emergency numbers become visible in `UP-06`'s active-trip view (cached encrypted in IndexedDB via in-memory WebCrypto key).
2. **Action (Dead Zone):** The bus tablet's browser context goes offline (`context.setOffline(true)`). `UP-06` checks Mael in at *Hofmatt Abzweigung* while offline.
3. **Action (Reconnect & Trip End):** Network restores 5 minutes later; check-in flushes idempotently to backend and updates `UP-02` Reto's portal live. At `08:10`, `UP-06` taps *Complete Route*: the in-memory WebCrypto key is destroyed and guardian emergency phone numbers are no longer readable in UI or IndexedDB.

### `UJ-03.S4` — Care (`Hort`) Authorized Pickup Check (`UP-07`)
1. **Action:** At `17:15`, Leo's grandmother *Ruth Keller* arrives at *Hort*. `UP-07` opens Leo's check-out card, verifies *Ruth Keller* in `authorized_pickup_persons`, and records pickup by *Ruth Keller*.

### `UJ-03.S5` — Weekly Menu with Allergen Declaration
1. **Action:** `UP-05` publishes next week's menu. Tuesday's vegetarian dish declares *peanuts* and *celery*.
2. **Expected Result:** The menu appears in the parent portal and in Leo's calendar entry *"Mittagstisch"*. On Tuesday, the kitchen tablet highlights Leo with a red **anaphylaxis match** badge (consented peanut tag ∩ declared allergen), while children without matching tags show no badge.
3. **Action:** Teacher `UP-04` adds himself and a visiting speaker as staff/guest meals for Tuesday (`REQ-CUST-OPS-014`).
4. **Expected Result:** The vegetarian count increases by 2 (name + menu type only). At month end, the staff meal export lists `UP-04`'s meal; the guest meal is attributed to the school's cost center.

### `UJ-03.S6` — Bus Delay Notice Reaches Only Affected Families
1. **Action:** At `07:28`, `UP-06` taps *"+10 min"* on the running *Route Nord* morning trip.
2. **Expected Result:** Guardians of children riding this trip today (including Reto for Mael, Tuesday rule) receive a live banner and a Web Push *"Schulbus Route Nord: ca. 10 Min. Verspätung"*. Leo (absent, `riding = false`) and families on other routes receive nothing. When the trip is completed, the notice disappears automatically.

### `UJ-03.S7` — Printable Outage Fallback Set
1. **Action:** At `07:00`, `UP-12` prints the daily fallback set: class rosters, kitchen list, the *Route Nord* manifest and the emergency card set.
2. **Expected Result:** A4 portrait PDFs with a print timestamp, the confidentiality footer and complete columns (verified via PNG preview in the E2E test). The print is recorded in the admin audit trail and, because the emergency cards contain health tags, in the sensitive-access log. No absence reasons appear on any list.

### `UJ-03.S8` — Same-Day Care Booking & Holiday Care Week
1. **Action:** At `11:00`, `UP-01` books an extra *Hort* afternoon for Leo today (lead time `2 h`, 1 place left). Then `UP-01` registers Leo for 3 days of the autumn holiday care week.
2. **Expected Result:** The booking succeeds and `UP-07`'s roster updates live. A second family trying to book the same last place gets `ALREADY_EXISTS`/waitlist. The holiday days appear in Leo's calendar and as draft billing lines.

---

## Edge, Concurrency & Security Cases

| Case ID | Trigger / Edge Condition | Expected System & UI Behavior |
| :--- | :--- | :--- |
| `UJ-03.E1` | Inspect raw Protobuf frames received by `UP-05` (Kitchen) and `UP-06` (Bus) when an absence with medical note `"Fever / migraine"` is created. | Wire frames for `kitchen` and `bus_route` scopes contain **zero** medical/reason fields (enforced at server serialization level, not hidden in CSS). |
| `UJ-03.E2` | Parent cancels a previously submitted morning absence at `10:30` (*"Doctor cleared Leo for afternoon"*). | Afternoon classroom, afternoon *Hort*, and afternoon return bus restore atomically (subject to bus/kitchen cutoff policies if meal already dropped). |
| `UJ-03.E3` | Unauthorized person (or restricted non-custodial contact) attempts pickup; `UP-07` checks pickup card. | Prominent red warning banner displayed; non-listed pickup blocked unless `UP-09` records verified emergency guardian authorization. |
| `UJ-03.E4` | 30 parents submit absences simultaneously at `07:30:00` while `UP-05`'s kitchen tablet is offline for 30 s. | Outbox stamps 30 sequential `published_seq` values with **zero** skipped events; `resilientStream` delivers every single update in order. |
| `UJ-03.E5` | `UP-01` requests *"different stop today"* for Leo, but the target stop's trip is at capacity. | Rejected with a clear message and alternatives (*"not riding"*, *"direct pickup"*). There is no overbooking. |
| `UJ-03.E6` | An absence is reported for `Fri–Tue` across a weekend and a cantonal public holiday on Monday. | Overrides are created only for days on which Leo actually has a schedule/meal/bus/care booking (Fri, Tue). No phantom billable lines are created for the weekend or the holiday. |
| `UJ-03.E7` | The bus tablet's battery dies mid-trip; the driver logs in on a spare phone. | The manifest loads with the check-ins already synced. Offline check-ins from the dead device that never synced are re-entered manually. Idempotency keys prevent duplicates if the dead device later reconnects and flushes. |
| `UJ-03.E8` | A parent reports an absence for a past date. | Guardians cannot create absences in the past (beyond today). Only `UP-12`/`UP-09` can record retroactive absences, with a mandatory reason that is written to the audit trail. |
