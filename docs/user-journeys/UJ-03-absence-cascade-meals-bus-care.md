# User Journey `UJ-03`: Atomic Absence Cascade across Classroom, Kitchen, Bus & Care

- **Primary Actors:** `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-06` (Bus Driver Beat), `UP-07` (Care Claudia), `UP-08` (Finance Thomas)
- **Covered Customer Requirements:** `REQ-CUST-OPS-001` – `REQ-CUST-OPS-011`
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
3. **Expected Live Multi-Screen Result (Zero Reload, `< 50 ms`):**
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
2. **Action (Toxiproxy Blackout):** Network is severed completely (`Toxiproxy` cut). `UP-06` checks Mael in at *Hofmatt Abzweigung* while offline.
3. **Action (Reconnect & Trip End):** Network restores 5 minutes later; check-in flushes idempotently to backend and updates `UP-02` Reto's portal live. At `08:10`, `UP-06` taps *Complete Route*: the in-memory WebCrypto key is destroyed and guardian emergency phone numbers are no longer readable in UI or IndexedDB.

### `UJ-03.S4` — Care (`Hort`) Authorized Pickup Check (`UP-07`)
1. **Action:** At `17:15`, Leo's grandmother *Ruth Keller* arrives at *Hort*. `UP-07` opens Leo's check-out card, verifies *Ruth Keller* in `authorized_pickup_persons`, and records pickup by *Ruth Keller*.

---

## Edge, Concurrency & Security Cases

| Case ID | Trigger / Edge Condition | Expected System & UI Behavior |
| :--- | :--- | :--- |
| `UJ-03.E1` | Inspect raw Protobuf frames received by `UP-05` (Kitchen) and `UP-06` (Bus) when an absence with medical note `"Fever / migraine"` is created. | Wire frames for `kitchen` and `bus_route` scopes contain **zero** medical/reason fields (enforced at server serialization level, not hidden in CSS). |
| `UJ-03.E2` | Parent cancels a previously submitted morning absence at `10:30` (*"Doctor cleared Leo for afternoon"*). | Afternoon classroom, afternoon *Hort*, and afternoon return bus restore atomically (subject to bus/kitchen cutoff policies if meal already dropped). |
| `UJ-03.E3` | Unauthorized person (or restricted non-custodial contact) attempts pickup; `UP-07` checks pickup card. | Prominent red warning banner displayed; non-listed pickup blocked unless `UP-09` records verified emergency guardian authorization. |
| `UJ-03.E4` | 30 parents submit absences simultaneously at `07:30:00` while Toxiproxy throttles `UP-05`'s kitchen Wi-Fi. | Outbox stamps 30 sequential `published_seq` values with **zero** skipped events; `resilientStream` delivers every single update in order. |
