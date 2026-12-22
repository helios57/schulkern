# User Journey `UJ-03`: Atomic Absence Cascade across Classroom, Kitchen, Bus & Care

- **Actors:** `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-03` (OS Student Nora), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-06` (Bus Driver Beat), `UP-07` (Care Claudia), `UP-08` (Finance Thomas), `UP-09` (School Admin Karin), `UP-12` (Secretary Andrea), teacher Simon Hunziker (synthetic colleague)
- **Requirements:** `REQ-CUST-OPS-001`–`REQ-CUST-OPS-011`, `REQ-CUST-OPS-013`–`REQ-CUST-OPS-018`, `REQ-CUST-COMM-005`, `REQ-CUST-COMM-008`, `REQ-CUST-GOV-003`, `REQ-CUST-GOV-009`, `REQ-CUST-GOV-021`, `REQ-CUST-SAFE-012`, `REQ-CUST-FIN-002`, `REQ-CUST-FIN-012`, `REQ-TECH-SYS-009`, `REQ-TECH-SYS-011`, `REQ-TECH-RPC-005`, `REQ-TECH-RPC-010`, `REQ-TECH-DB-003`, `REQ-TECH-SEC-007`, `REQ-TECH-QA-004`
- **Features:** all four on here, except the `meals` steps S5, S9, S11–S16, E11–E14, E16 and E17, which run with core + `meals` only (Phase 3; the meals work without `absences` and without `finance`). Phase 6: `absences`: S1, S2, E1, E2, E4, E6, E8, E15 (S2 cancels a meal through the cascade, so it needs `meals` too); `bus`: S3, S6, E5, E7; `care`: S4, S8, S10, E3, E9. S7 and E10 print each enabled feature's list. A disabled feature registers no cascade handler and is simply skipped (`UJ-13.E2`); without `absences`, `meals` simply never receives the fact `StudentAbsenceChanged` ([ADR-24](../DECISIONS.md)).
- **Preconditions:**
  1. Leo, Tuesday: `AM + PM`, vegetarian meal, consented peanut-anaphylaxis tag, AM/PM ride *Route Nord* (*Dorfplatz*), *Hort* `15:30–17:30`. Free meal cancellation until `08:00`.
  2. Mael (`UP-02`) boards at *Hofmatt Abzweigung* (Reto) Mon–Tue, *Thun Bahnhof* (Sandra) Wed–Fri.
  3. Open sessions: `UP-04` and the paired kitchen, bus and care tablets.
  4. The `meals` steps: `UP-05` has the kitchen view open with her personal login (the tablet is `UJ-11.S6`). The lunch settings are the seed's: `CHF 9.50` per meal, `CHF 4.75` for staff, cutoff `08:00`, periods *Schuljahr*, *bis Weihnachten* and *bis Ostern*. From S12 on the site *Spielhausen* serves Monday, Tuesday and Thursday and *Lernwil* Monday, Tuesday and Friday, and the school also offers the period *Monat*.
- **Phone (390 px):** S5, S9, S11–S16 and E11 also run in the phone project (boards `MealSubscription`, `Kitchen`, `MenuPlan`, `StaffMeals`, `MealImport`, `SettingsSchool`, `Exports`; E11 is the only step of the lunch export).

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-03.S1` — Absence before Cutoff (`07:15`), 5-Way Live Cascade
1. **Action:** Tuesday `07:15`, `UP-01` reports Leo absent all day, *Illness*, confidential note *"38.8 °C fever"*.
2. **Expected:** One transaction writes the absence and, through the handlers that `meals`, `bus` and `care` register with core ([ADR-24](../DECISIONS.md)), the meal override (not attending; the meal stays billed, `REQ-CUST-OPS-004`), both ride overrides and care `EXCUSED_ABSENT`. Live: `UP-04` sees *Absent (Illness)* with the note; kitchen vegetarian −1; Leo off the *Dorfplatz* manifest and the *Hort* roster; `UP-01`'s Tuesday shows *Abgemeldet*.

### `UJ-03.S2` — Absence after Cutoff (`08:30`), Billable, *Kulanz*
1. **Action:** Thursday `08:30`, `UP-01` reports Leo absent; later `UP-08` waives the meal (*Kulanz*) with a reason.
2. **Expected:** Kitchen count drops live; the meal stays billable until the waiver, then shows as not billable in `UP-01`'s preview. Waiver audited.

### `UJ-03.S3` — Custody Bus Stops & Offline Sync (`UP-06`)
1. **Action:** `UP-06` starts *Route Nord* Tuesday `07:20`, goes offline, checks in Mael at *Hofmatt Abzweigung*, is back online after 5 min, completes the route at `08:10`.
2. **Expected:** Emergency numbers readable offline during the trip. The check-in syncs once and shows live for Reto. After completion the numbers are unreadable in UI and IndexedDB.

### `UJ-03.S4` — *Hort* Authorized Pickup (`UP-07`)
1. **Action:** `17:15`, grandmother *Ruth Keller* comes for Leo; `UP-07` opens his check-out card.
2. **Expected:** Ruth is on the pickup list, and the card shows Leo's setting *Darf allein gehen: nie*; `UP-07` records the pickup; `UP-01` sees *Picked up 17:15 (Ruth Keller)* live.

### `UJ-03.S5` — Weekly Menu with Allergens
1. **Action:** In the week before, `UP-05` enters the menu of `2026-11-16` to `-20`, a dish per menu line and day, ticks *Erdnüsse* and *Sellerie* for Tuesday's vegetarian dish under *Allergene wählen*, saves the draft (*Entwurf speichern*) and clicks *Menüplan veröffentlichen*; then she corrects Tuesday's dish and saves (screens: `MenuPlan`, `Kitchen`).
2. **Expected:** Until it is published `UP-01` reads *Der Menüplan für diese Woche ist noch nicht veröffentlicht.*; then she sees every dish with its allergens under *Mittagstisch → Menüplan* (and in Leo's calendar when `comm` is on), and the correction live. A dish reads *Allergene nicht angegeben*, for the kitchen and the parents, until she ticks its allergens or *Keine der 14 Gruppen*; a missing entry never looks like a dish without allergens. On Tuesday's kitchen list (`2026-11-17`) Leo, and only Leo, carries the red badge *Anaphylaxie: Erdnüsse im Menü* (the declared allergen matches his consented tag); Ben's consented tag *Milch*, which is not in his dish, stands there without highlight.

### `UJ-03.S6` — Bus Delay to Affected Families Only
1. **Action:** `07:28`, `UP-06` taps *+10 min* on the morning trip.
2. **Expected:** Guardians of today's riders (incl. Reto) get a banner and push *"Schulbus Route Nord: ca. 10 Min. Verspätung"*; Leo (not riding) and other routes get nothing. The notice ends with the trip.

### `UJ-03.S7` — Printable Outage Fallback
1. **Action:** `07:00`, `UP-12` prints class rosters, kitchen list, *Route Nord* manifest and emergency cards.
2. **Expected:** A4 portrait PDFs with print time, confidentiality footer and complete columns (PNG check); no absence reasons. Logged in the admin audit trail; the emergency cards (health tier) also via `audit.append`, the allergy tags not.

### `UJ-03.S8` — Care Booking, Waitlist & Automatic Promotion
1. **Action:** `UP-01` books *Hort* for Leo on Thursdays `15:30–17:30`; the Thursday group then has 12 of 12 places taken. A second family books the same Thursday; later `UP-01` cancels one Thursday before the care cutoff.
2. **Expected:** `UP-01`'s booking succeeds and `UP-07`'s roster updates live. The second family is waitlisted for that Thursday and is promoted automatically, with a notification, when `UP-01` cancels.

### `UJ-03.S9` — Staff & Guest Meals (`REQ-CUST-OPS-014`, `SHOULD`)
1. **Action:** Under *Mittagstisch* `UP-04` adds himself and a guest speaker as staff/guest meals for Tuesday `2026-11-17` at *Lernwil*, both vegetarian (screens: `StaffMeals`, `Kitchen`).
2. **Expected:** Both stand under *Meine Anmeldungen*. Vegetarian +2 on the kitchen list (name, menu and *Personal* or *Gast* only). `UP-08`'s overview *Personal und Gäste* of November lists `UP-04`'s meal at the staff price (half the pupils' price in the seed, `CHF 4.75`) as a billable line with `UP-04` as debtor (invoiced in `UJ-05.S19`); the guest meal is a line at the meal price without a debtor, booked to the school's cost centre for guest meals (*Verpflegung*), and is billed to no one. Limited to the site *Lernwil* the overview lists both meals, limited to *Spielhausen* none.

### `UJ-03.S10` — Same-Day Care & Holiday Care Week
1. **Action:** `11:00`, `UP-01` books an extra *Hort* afternoon today (lead time `2 h`, 1 place left) and 3 days of the autumn holiday care week.
2. **Expected:** Both succeed; `UP-07`'s roster updates live. The holiday days appear in Leo's bookings and as billable lines.

### `UJ-03.S11` — Meals Alone: Subscription, Single-Day Cancellation, *Kulanz*
1. **Action:** With only core + `meals` on, `UP-01` subscribes Leo to lunch on Tuesday and Thursday (vegetarian) from `2026-11-03`. On Tuesday `2026-11-10` at `07:40` she cancels that day's meal; on Thursday `2026-11-12` at `08:30` she cancels again; later `UP-08` waives the Thursday meal (*Kulanz gewähren*) with the reason *"Kind krank, Mutter hat angerufen"* (screens: `MealSubscription`, `Kitchen`).
2. **Expected:** The subscription is billed in advance: one line per weekday for the period until Christmas (Tuesday and Thursday, each `7 × CHF 9.50 = CHF 66.50` before the holidays from `2026-12-21`) in `billable_lines`, shown in `UP-01`'s preview *Was verrechnet wird*; Nora, who has none, reads *Nora hat kein Abo für den Mittagstisch.* Tuesday: before the cutoff, Leo leaves the kitchen count live (vegetarian −1); nothing is credited. Thursday: after the cutoff, the kitchen count drops live and the day reads *Nach 08:00 abgemeldet*; the waiver form says *Mirjam Keller wird informiert.*, the waiver adds a credit line for that meal (*Kulanz*, `−CHF 9.50`), audited, the guardians with `billing` are told (without the reason), and the preview shows the day as *nicht verrechnet*, total `CHF 123.50`. Neither cancellation needs an absence: no absence menu exists in this run.

### `UJ-03.S12` — Meal Weekdays, Monthly Period and Site
1. **Action:** Under *Einstellungen → Mittagstisch* `UP-09` sets the meal weekdays of the sites (*Spielhausen*: Monday, Tuesday, Thursday; *Lernwil*: Monday, Tuesday, Friday), adds *Monat* to the periods and reads the price `CHF 9.50`, the staff price, the cutoff and the cost centre. With only core + `meals` on, `UP-01` subscribes Leo (class at *Spielhausen*) to lunch on Tuesday and Thursday from `2026-11-03`, period *pro Monat* (screens: `SettingsSchool`, `MealSubscription`, `Kitchen`).
2. **Expected:** Before saving, the form states *2 Mahlzeiten pro Woche* and November's amount. The subscription belongs to the site *Spielhausen* and counts as two meals per week in the lists. The November line in `billable_lines` is `8 × CHF 9.50 = CHF 76.00` (four Tuesdays and four Thursdays), carries the site *Spielhausen* and shows in `UP-01`'s preview; the kitchen view of *Spielhausen* lists Leo on those days, the one of *Lernwil* does not, and on a Wednesday, which no site serves, it reads *An diesem Tag wird nicht gekocht.*

### `UJ-03.S13` — Percentage Reduction and Pro Rata Start
1. **Action:** With *Kind anmelden* `UP-08` subscribes Nora (OS 8, site *Spielhausen*) to Tuesday and Thursday from Tuesday `2026-11-17` (period *month*) and sets a reduction of `12 %` with the reason *Familienrabatt, Vereinbarung Schulleitung* (screens: `MealSubscription`).
2. **Expected:** The November line is billed for the meal days that remain: `4 × CHF 9.50 = CHF 38.00` (17th, 19th, 24th, 26th), reduced by `12 %` to `CHF 33.44`, rounded to `CHF 33.45`; the line reads *4 von 8 Mahlzeiten* and *12 % Ermässigung (−CHF 4.55)*. His list of subscriptions, limited to *Spielhausen* and searched for *Nora*, shows her with *2 Mahlzeiten pro Woche* and *12 % Ermässigung*. The reduction is audited; the guardians with `billing` get a notice of the change (without the reason).

### `UJ-03.S14` — One-Time Import of the Meal Subscriptions
1. **Action:** The school offers the periods *Schuljahr*, *Monat* and *Quartal*. From *Einstellungen → Mittagstisch* `UP-09` opens the import, downloads the template and uploads `meal_subscriptions.csv` from the old lunch database with four rows: Leo (`2` meals per week, `MONTH`, `0`, *Spielhausen*), Nora (`3`, `YEAR`, `12`, *Familienrabatt*, *Spielhausen*), Mael (`1`, `QUARTER`, `0`, *Lernwil*) and a student with `4` meals per week at *Lernwil*, which serves three weekdays; she checks the dry run and imports (screens: `MealImport`, `MealSubscription`, `Kitchen`).
2. **Expected:** Dry run: *3 neu, 0 schon vorhanden, 1 Fehler*; the error names file, line and column (*Wochentage: höchstens 3 am Standort Lernwil*). After the import Leo has Monday and Tuesday, Nora Monday, Tuesday and Thursday, Mael Monday, each with the warning *Wochentage bestätigen*, Nora's subscription carries the reduction of 12 % with the reason *Familienrabatt*, and all three are in the kitchen count; `UP-01` changes Leo to Tuesday and Thursday (*Wochentage ändern*), Sandra confirms Mael's Monday (*Stimmt so*), and both warnings disappear; the office's list, limited to *Nur «Wochentage bestätigen»*, then holds only Nora. Nobody gets a notice from the import.

### `UJ-03.S15` — Ending a Subscription
1. **Action:** With the setting of S12 and Leo's subscription *pro Monat*, `UP-01` opens *Abo beenden*, then leaves it, because Leo has to stop earlier; `UP-08` ends it on `2026-11-19` (screens: `MealSubscription`, `Kitchen`).
2. **Expected:** `UP-01` can choose the end of a billing period (*30.11.2026*, *31.12.2026*) and reads that an earlier end goes through the office. After `UP-08`'s end the kitchen lists Leo until Thursday `2026-11-19` and no longer from Tuesday `2026-11-24`; November is billed pro rata, `6 von 8 Mahlzeiten`: a credit line of `2 × −CHF 9.50 = −CHF 19.00` joins the November line, so the total is `CHF 57.00`. The end is audited; the guardians of the subscription are told (*Das Abo endet am 19.11.2026.*).

### `UJ-03.S16` — A Single Extra Meal
1. **Action:** With the setting of S12, `UP-01` adds a single meal for Leo on Monday `2026-11-09`, cancels his Tuesday `2026-11-17` and signs him in again (*Wieder anmelden*); on Monday at `07:30` she takes the extra meal back (screens: `MealSubscription`, `Kitchen`).
2. **Expected:** Leo joins Monday's kitchen count live, and the preview gets the line *Einzelne Mahlzeit* `1 × CHF 9.50`. Tuesday's count drops and rises again live, and its bill does not change. The extra meal taken back before the cutoff leaves the count and the preview; after the cutoff its line would stay, like any cancelled meal.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-03.E1` | Raw frames at kitchen and bus tablets for an absence noted *"Fever / migraine"*. | No reason or medical field in the frames (removed server-side). |
| `UJ-03.E2` | `UP-01` cancels a morning absence at `10:30` (*"cleared for afternoon"*). | Afternoon class, *Hort* and return bus restored in the same single transaction (registered handlers); the meal follows the meal cutoff. |
| `UJ-03.E3` | `17:10`, a neighbour who is not on Leo's pickup list comes for him. | Red banner *not on the pickup list*; `UP-07` cannot record the release until `UP-09` records a verified emergency authorization (phone call with `UP-01`, audited). A court restriction is `UJ-09.S8`. |
| `UJ-03.E4` | 30 absences at `07:30:00` while the kitchen tablet is offline for 30 s. | 30 consecutive `published_seq`; all delivered in order on reconnect. |
| `UJ-03.E5` | *Different stop today* for Leo; the trip is full. | Alternatives (*not riding*, *direct pickup*) or *ask the office*; `UP-12` overbooks with a reason, manifest shows *+1 over capacity*. |
| `UJ-03.E6` | Absence `Fri–Tue` over a weekend and a school holiday Monday. | Overrides only Fri and Tue; nothing billable for the other days. |
| `UJ-03.E7` | Bus tablet dies mid-trip; `UP-06` continues on a spare phone. | Synced check-ins present, the rest re-entered; the dead tablet's later flush adds no duplicates. |
| `UJ-03.E8` | `UP-01` reports an absence for a past date. | Warning *"date in the past"*; becomes a request to `UP-12`, who confirms with a reason (audited) or declines. |
| `UJ-03.E9` | `13:00`, a family asks for a *Hort* place today on a full afternoon (12 of 12) and inside the `2 h` lead time. | Warnings *capacity* and *lead time*; the request goes to `UP-07`, who adds the child with a reason (*13 / 12*, badge, audit row) or declines with a reason; the family sees the outcome live. |
| `UJ-03.E10` | The paired kitchen tablet requests the emergency-cards PDF and a class roster. | `PERMISSION_DENIED` for both; the kitchen list prints. Each print is in the audit trail. |
| `UJ-03.E11` | With only core + `meals` on (no `finance`) and the data of S11 and S9, `UP-08` exports November's meal lines under *Exporte → Mittagstisch für die Buchhaltung* as the `BillingSink` CSV, then exports again (screens: `Exports`). | *5 neue Positionen*: the first file holds Leo's billed-in-advance lines (Tuesday and Thursday), the *Kulanz* credit line of his Thursday, Lukas's staff meal with him as debtor and the guest meal with the cost centre and no debtor. Each line carries the `external_id` of the student or staff member and the debtor's email (a guardian has no `external_id`, she is matched by email); the lines are marked exported (`consumed_at`). The second export holds no line again (*"0 neue Positionen"*). Both are in the export history, the export in the audit trail. |
| `UJ-03.E12` | With the setting of S12, `UP-01` adds Leo's Wednesday (a single meal on `2026-11-11`, then a weekday of the subscription) (screens: `MealSubscription`, `SettingsSchool`). | Wednesday and Friday read *kein Mittagessen* in the form. Both refused: *Am Standort Spielhausen gibt es Mittagessen nur montags, dienstags und donnerstags.*, with the link *Büro anschreiben*; the school admin adds Wednesday to the setting and existing subscriptions stay as they are. |
| `UJ-03.E13` | After S14 `UP-09` uploads the same file again with one more row for the student `S-9999`, who does not exist, and one for Leo with the period `WEEK` (screens: `MealImport`). | Dry run: *0 neu, 3 schon vorhanden, 3 Fehler* (the `4`-meal row, the unknown student and the unknown period, each by line and column); the three present subscriptions are listed by student as *Schon vorhanden* and stay unchanged; there is nothing to import, and nothing is added. |
| `UJ-03.E14` | `UP-08` sets a reduction of `120 %`, then `12 %` without a reason (screens: `MealSubscription`). | *Prozentsatz zwischen 0 und 100.* and *Bitte eine Begründung angeben.*; nothing saved. |
| `UJ-03.E15` | After S1 teacher Simon Hunziker (neither Leo's class teacher nor his coach) opens Leo's absence of Tuesday from his absences (not the attendance overview, which shows no reasons). | He reads *Absent (Illness)* with the note *"38.8 °C fever"* (head of the partner school, 2026-12-12), without an action: changing or cancelling the absence stays with the guardians and the office. Reading tells nobody; the notice to the other guardian and the kitchen and bus frames still carry neither category nor note (`UJ-03.E1`). |
| `UJ-03.E16` | In S11, before the waiver, `UP-08` clicks *Kulanz gewähren* for Leo's Thursday without a reason (screens: `MealSubscription`). | *Bitte eine Begründung angeben.* next to the field; no credit line, no audit entry, nobody is told. |
| `UJ-03.E17` | After S9 `UP-04` cancels his own meal of `2026-11-17` the day before, and the guest's on the day at `08:30` (screens: `StaffMeals`, `Kitchen`). | His meal leaves the kitchen count and his line is gone (cancelled before the cutoff, a single booking is not billed). The guest's leaves the count live, but its line on the cost centre stays. *Meine Anmeldungen* reads *Du hast kein Essen angemeldet.* |
