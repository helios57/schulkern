# User Journey `UJ-14`: Teachers Create Modules, Set Rules and Release Offerings

- **Actors:** `UP-04` (Teacher/Coach Lukas), `UP-03` (OS Student Nora), `UP-09` (School Admin), `UP-01` (Parent Mirjam), students Jonas, Finn, Mia, Elin and Tim (Lukas's coachees), teachers Simon Hunziker and Petra Lang (synthetic colleague), teacher Daniel Ryser (*Theater*)
- **Requirements:** `REQ-CUST-ACAD-007`, `REQ-CUST-ACAD-012`, `REQ-CUST-ACAD-018`, `REQ-CUST-ACAD-019`, `REQ-CUST-ACAD-028`, `REQ-CUST-ACAD-029`, `REQ-CUST-ACAD-030`, `REQ-CUST-ACAD-038`, `REQ-CUST-ACAD-039`, `REQ-CUST-ACAD-046`, `REQ-CUST-ACAD-047`, `REQ-CUST-COMM-005`, `REQ-CUST-GOV-021`, `REQ-TECH-DB-002`, `REQ-TECH-SEC-009`
- **Features:** core + `epochs` for every step (Phase 2). A prerequisite cycle is `UJ-02.E3`; the room warning (`COULD`) is `UJ-02.E7`.
- **Preconditions:**
  1. *Spiel-Schule* with the demo roster, time windows and epochs of `UJ-02`; today is `2026-10-06` (`clock.Clock`): the Epoch 2 enrolment window is open until `2026-10-09 18:00`; Epoch 3 `[2027-01-04, 2027-02-20)` has its window `2026-11-30`–`2026-12-11`.
  2. `UP-04`'s modules: *Holzwerkstatt I* (subject *Werken*, `WER-001`, offered in Epoch 1: Thu W4–W5, *Werkraum*, max 12, 12 participants; not yet in Epoch 2), *Holzwerkstatt II* (`WER-002`, released in Epoch 2: Tue W4–W5, *Werkraum*, 6–12), *Holzwerkstatt III* (`WER-003`, never offered), *Werken* (subject *Werken*, kind *Treffpunkt*, 1 WS, rule grades 1–6; released in Epoch 2: Thu W4, 9 participants; not yet in Epoch 3), *Klassenrat* (released, Fri W2, *Zimmer 4*).
  3. `UP-03` has the planner open on a second browser.
  4. For the steps dated before `2026-09-15` (the year planning and the series): the accounts of the staff, of the students with a login and of the guardians already exist and are active; the setup creates them so.
- **Phone (390 px):** S1, S6, S7, S10, S19, S28, S29 and S30 also run in the phone project (boards `Modules`, `ModuleEdit`, `OfferingEdit`).

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios

### `UJ-14.S1` — Create a Module with the Five Required Fields
1. **Action:** `UP-04` clicks *Modul erstellen* and enters the title *Werkstatt: Velo flicken*, subject *Technik*, kind *Treffpunkt*, `1` WS and a description, then *Speichern* (screens: `Modules`, `ModuleEdit`).
2. **Expected:** Saved with the generated code `TEC-001` (the prefix of the subject *Technik* and the next number; shown read-only under *Weitere Angaben*). The module is in *Meine Module* with the chip *Noch nicht angeboten* and in *Alle Module der Schule*. No student sees it.

### `UJ-14.S2` — Edit an Own Module
1. **Action:** `UP-04` changes the description of *Holzwerkstatt II* and its weekly hours from `2` to `3`, and saves (screens: `ModuleEdit`, `OfferingInfo`).
2. **Expected:** `UP-03` sees the new description live on the offering page. The released Epoch 2 offering keeps `2 WS` (an offering has its own workload); the next new offering proposes `3 WS`.

### `UJ-14.S3` — Rule: Grade Range
1. **Action:** `UP-04` adds the rule *Klassenstufe von–bis* `8`–`9` to *Werkstatt: Velo flicken* (screens: `ModuleEdit`).
2. **Expected:** The preview reads *«Ab OS 8»*; the module shows *1 Regel*. A second grade rule replaces the first.

### `UJ-14.S4` — Rule: Module Attended Before
1. **Action:** `UP-04` adds the rule *Modul schon besucht* → *Holzwerkstatt II* to *Holzwerkstatt III* (screens: `ModuleEdit`).
2. **Expected:** The rule reads *«Holzwerkstatt II besucht»*. Several modules can be required, one rule each.

### `UJ-14.S5` — Rule: Only by Agreement
1. **Action:** `UP-04` adds *Nur nach Absprache* to *Holzwerkstatt III* and later removes it with its remove button (X) (screens: `ModuleEdit`).
2. **Expected:** With the rule, every enrolment shows the warning before the tap and is saved as `PENDING`. Without rules the form reads *"Keine Regeln: Alle können sich einschreiben."*

### `UJ-14.S6` — Offer a Module for an Epoch as a Draft
1. **Action:** From *Werkstatt: Velo flicken* `UP-04` clicks *Für Epoche 2 anbieten*, taps Mon `14:45` on the week grid (*1 Zeitfenster*), picks the room *Werkraum*, sets *Höchstens* `8` and clicks *Als Entwurf speichern* (screens: `Modules`, `OfferingEdit`, `Catalog`).
2. **Expected:** The grid shows his own offerings in grey; the choice reads *"Mo 14:45–15:45"*. The offering is `DRAFT` (*Entwurf*): listed for him and, for `UP-09`, in the catalog; a student cannot open it (`NOT_FOUND`).

### `UJ-14.S7` — Release: Live for Students
1. **Action:** `UP-04` clicks *Freigeben* on the draft (screens: `Modules`, `Planner`, `Browse`).
2. **Expected:** `RELEASED` (*Freigegeben*); the toast says students can enrol; a release sends no notice. Before the release, neither her planner nor her search list shows it; live, the offering appears in `UP-03`'s planner at Mon W5 and in her search list with *Platz anfragen* (*max. 8*).

### `UJ-14.S8` — An Offering over Two Time Windows
1. **Action:** `UP-04` offers *Holzwerkstatt III* for Epoch 3 with *2 Zeitfenster* starting Thu `13:30` (screens: `OfferingEdit`).
2. **Expected:** The selection spans Thu W4–W5 and reads *"Do 13:30–15:45"*. Tapping the last window of a day with *2 Zeitfenster* selects the last two. On Wed and Fri only the two morning windows can be picked; the fixed block *Coaching* (`11:00–11:45`) is shown with its label and cannot be picked.

### `UJ-14.S9` — An Offering Without a Fixed Time
1. **Action:** `UP-04` creates the module *Deutsch: Lesetagebuch* (kind *Selbstauftrag*, `1` WS) and offers it for Epoch 2 with *Ohne feste Zeit*, then releases it (screens: `ModuleEdit`, `OfferingEdit`, `Browse`).
2. **Expected:** *"Ohne feste Zeit · belegt kein Zeitfenster im Plan"*. Students find it in the search list (filter *Tag: Ohne feste Zeit*); enrolling never clashes; it is listed under *Ohne feste Zeit* in the plan and counts `1 WS`.

### `UJ-14.S10` — Copy an Offering from the Previous Epoch
1. **Action:** On *Holzwerkstatt I* `UP-04` clicks *Aus Epoche 1 übernehmen* and then *Freigeben* (screens: `Modules`).
2. **Expected:** A `DRAFT` for Epoch 2 with the same group, weekday and windows (Thu W4–W5), room, teacher, workload, pass mark and min/max; no enrolments are copied, and the topic of the Epoch 1 offering is not copied (the draft has none). After the release it is live for students. *Mit anderer Zeit anbieten* opens the offering form with these values instead, to change them before saving.

### `UJ-14.S11` — A Parallel Group
1. **Action:** After releasing *Holzwerkstatt I*, `UP-04` clicks *Weitere Gruppe anbieten (G2)*, picks Mon W2 and releases it (screens: `Modules`, `OfferingEdit`, `Planner`).
2. **Expected:** Two offerings of one module: the first is now *G1*, the new one *G2*. The first group's windows are grey in the grid. Students see both groups in their windows.

### `UJ-14.S12` — Second Teacher, Workload, Minimum and Maximum
1. **Action:** Under *Weitere Angaben* of the released *Holzwerkstatt I · G2* (no enrolments yet) `UP-04` sets `1,5` WS, the second teacher *Simon Hunziker*, *Mindestens* `6`, *Höchstens* `12` (screens: `OfferingEdit`, `Modules`).
2. **Expected:** Saved; the summary reads *"mindestens 6, höchstens 12"*. Simon Hunziker gets a notice that he was added, now has the offering in his *Meine Module* and may see its participants and decide its pending enrolments; the module itself stays editable only by `UP-04`.

### `UJ-14.S13` — A Personal Offering for One Student
1. **Action:** `UP-04` offers *Englisch: Sprechtraining* (*Ohne feste Zeit*, `1` WS) with *Persönliches Angebot* for *Finn Gerber* and releases it (screens: `OfferingEdit`, `Browse`).
2. **Expected:** Only Finn (and his guardians) see the offering in the planner and the search list; Finn, his guardians and his coach get a notice about the new personal offering, nobody else; `UP-03` does not, and her raw `Enrol` gets `NOT_FOUND`. The catalog shows *persönlich*.

### `UJ-14.S14` — Look Up All Modules of the School
1. **Action:** `UP-04` switches to *Alle Module der Schule*, searches *"holz"*, then filters subject *Technik* and kind *Treffpunkt* (screens: `Modules`).
2. **Expected:** *"3 von 16 Modulen"* for *holz* (title or code match); the filters narrow further and show code, subject, kind, rules and how often each was offered. Modules of other teachers have no edit action. *Filter zurücksetzen* restores all 16.

### `UJ-14.S15` — Change a Draft: Time, Room, Places
1. **Action:** `UP-04` opens *Zeit, Raum oder Plätze ändern* on the *Velo flicken* draft, moves it to Thu W5, room *Atelier*, maximum `6`, and saves (screens: `Modules`, `OfferingEdit`).
2. **Expected:** The draft shows the new time, room and places; nobody is notified. After a release, *Angebot noch einmal ändern* opens the same form, with or without enrolments (`UJ-14.E12`).

### `UJ-14.S16` — Cancel an Own Offering Without Enrolments
1. **Action:** `UP-04` cancels the released *Holzwerkstatt I · G2*, which nobody has chosen yet (screens: `Modules`, `Catalog`).
2. **Expected:** `CANCELLED` (*Abgesagt*); a student who opens it directly sees it as cancelled, and it stays in the catalog as *Abgesagt*. Nobody is enrolled, so no family is told; the second teacher Simon Hunziker gets a notice. One audit row.

### `UJ-14.S17` — The School Admin Creates and Releases for a Teacher
1. **Action:** `UP-09` clicks *Angebot erstellen* in the catalog, picks the module *Töpfern* of Ruth Ammann, Epoch 2, Tue W4, no maximum, minimum `6`, and releases it; then she corrects a typing error in the description of *Töpfern* in the module form (screens: `Catalog`, `OfferingEdit`, `ModuleEdit`).
2. **Expected:** The offering is `RELEASED` with Ruth Ammann as its teacher; it appears in her *Meine Module*, she gets a notice (*"Karin Tobler hat 1 Angebot für dich erstellt."*), and it is live for students. The corrected description is saved and shown to Ruth Ammann in her module form; the module stays hers.

### `UJ-14.S18` — Release Before the Enrolment Window Opens
1. **Action:** `UP-04` releases *Holzwerkstatt III* for Epoch 3 on `2026-10-06` (screens: `OfferingEdit`, `Browse`).
2. **Expected:** *"Sichtbar wird das Angebot mit der Freigabe; einschreiben kann man sich, sobald das Fenster öffnet."* Students see it in the Epoch 3 list with *Einschreibung ab 30.11.2026* and no enrol action. From `2026-11-30` (`clock.Clock`) the action is there.

### `UJ-14.S19` — *Meine Module* at a Glance
1. **Action:** `UP-04` opens *Meine Module* while a student requests a place in *Holzwerkstatt II* and another enrols with an unmet rule (screens: `Modules`, `TeacherModule`).
2. **Expected:** Each module shows subject, kind, WS, its rules and its Epoch 2 state (*Freigegeben*, *Entwurf*, *Noch nicht angeboten*). *Holzwerkstatt II* updates live to *"12 von 12 Plätzen angefragt"* and *"1 wartet auf Entscheid"*; *Teilnehmende* opens its participant list.

### `UJ-14.S20` — More About a Module: Completion Criteria, Learning Goals, Additional Information
1. **Action:** `UP-04` opens *Mehr zum Modul* of *Holzwerkstatt II*, enters the completion criteria *"Anwesenheit, Werkstück, Lernkontrolle"*, three learning goals (*"Ich kann genau messen und anreissen."*, *"Ich kann sicher sägen und feilen."*, *"Ich kann eine Holzverbindung herstellen."*), moves the third to the top, adds *"Arbeitskleidung mitbringen"* as additional information and saves (screens: `ModuleEdit`, `OfferingInfo`).
2. **Expected:** Saved; the three blocks are optional and the module is valid without them. `UP-03` sees them live on the offering page below the overview, the goals as a numbered list in his order; a block without text is not shown.

### `UJ-14.S21` — Topic of the Epoch and Pass Mark on an Offering
1. **Action:** On the released Epoch 2 offering of *Holzwerkstatt II* (11 enrolments) `UP-04` enters the topic *Vogelhaus* and the pass mark `60 %` and saves; `UP-03` then searches *"vogelhaus"* (screens: `OfferingEdit`, `Browse`, `OfferingInfo`, `Planner`).
2. **Expected:** Saved; nobody is notified (topic and pass mark change no time, room or teacher). Live for `UP-03`: *"Thema dieser Epoche: Vogelhaus"* with the title on the search card, on the offering page and in the planner at Tue W4; the search finds the offering by its topic. The module's description is unchanged. The pass mark pre-fills the completion sheets (`UJ-16.S21`).

### `UJ-14.S22` — A Module That Does Not Count in the Evaluation
1. **Action:** `UP-04` opens his module *Klassenrat* (released in Epoch 2, Fri W2, 1 WS; Nora is enrolled), ticks *Zählt nicht in der Auswertung* and saves; `UP-03` has her Epoch 2 plan open (screens: `ModuleEdit`, `Planner`, `OfferingInfo`).
2. **Expected:** Saved; nobody is notified, one audit row. Live for `UP-03`: *Klassenrat* stays in her plan at Fri W2 with the chip *Zählt nicht*, and the meter goes from `19 WS`, 13 modules to `18 WS`, 12 modules (like *Lernzeit*, it counts as neither); the offering page reads *"Zählt nicht in der Auswertung"*. Unticking restores `19 WS`, 13 modules.

### `UJ-14.S23` — Delete a Module That Was Never Offered
1. **Action:** `UP-04` opens *Holzwerkstatt III* (`WER-003`, never offered), clicks *Modul löschen* and confirms; then he creates a new module with the subject *Werken* (screens: `ModuleEdit`, `Modules`).
2. **Expected:** The confirmation reads *"«Holzwerkstatt III» wurde nie angeboten und wird endgültig gelöscht."*. The module is gone from *Meine Module* and *Alle Module der Schule*; one audit row; nobody is notified. The new module gets `WER-004`: the code `WER-003` is never given again.

### `UJ-14.S24` — The Week Programme of an Offering
1. **Action:** On the released Epoch 2 offering of *Holzwerkstatt II* (11 enrolments) `UP-04` opens *Wochenprogramm* and fills in week 1 (`26.–30.10.`): topic *Messen und Anreissen*, input *Werkzeuge kennenlernen*, tasks *Brett nach Plan anreissen*, to hand in or show *Anriss zeigen*, time *1 h*; and week 8 (`14.–18.12.`): topic *Lernkontrolle*, to hand in or show *Werkstück abgeben*; then he saves, and `UP-09` adds the topic *Werkzeugpflege* to week 2 and saves. On `2026-10-27` (`clock.Clock`) `UP-03` opens the offering page (screens: `OfferingEdit`, `OfferingInfo`).
2. **Expected:** The form has one row per school week of Epoch 2 (8 rows headed by their dates; week 8 marked *Abschlusswoche*); every cell is optional. Both saves are kept (the school admin edits like the offering's teacher); nobody is notified and the module's texts and the topic are unchanged. Live for `UP-03`: the section *Wochenprogramm* below the module texts lists weeks 1, 2 and 8 with their filled cells and hides the five empty weeks; on `2026-10-27` week 1 is marked *Diese Woche*. An offering without a programme shows no such section.

### `UJ-14.S25` — An Offering with Its Own Time
1. **Action:** On `2026-12-01` (`clock.Clock`; the Epoch 3 window is open) `UP-04` offers *Holzwerkstatt III* (`WER-003`) for Epoch 3, switches the time of the offering from *Zeitfenster* to *Eigene Zeit*, picks Thursday and enters `13:45` to `15:15`, room *Werkraum*, `1.5` WS, and releases it (screens: `OfferingEdit`, `Modules`).
2. **Expected:** The window picker is replaced by the two time fields; saved and released. The module list shows *Do 13:45–15:15* with the mark *eigene Zeit*; the mini week grid shows it in the windows W4 (`13:30–14:30`) and W5 (`14:45–15:45`), the two it overlaps, with its real times ([placement rule](../architecture/DATA-MODEL.md), §4). It is released like any other offering; nobody is notified.

### `UJ-14.S26` — Offer on the Time Grid of a Site and Level
1. **Action:** On `2026-12-01` (`clock.Clock`), with the grids of `UJ-17.S69` and *Holzwerkstatt III* released in Epoch 3 as in `UJ-14.S25` (own time, *Standardraster*), `UP-04` offers his module *Werken* (precondition 2) for Epoch 3: he picks the *Zeitraster* *Mittelstufe Pavillon*, Thursday's first window (`08:15–09:45`) and the room *Werkraum* (at *Pavillon*, `UJ-17.S62`) and releases it; he creates its Epoch 4 offering with *Aus letzter Epoche übernehmen*; then he opens *Start* for Epoch 3 (screens: `OfferingEdit`, `Modules`, `TeacherWeek`).
2. **Expected:** *Zeitraster* lists *Standardraster* (preselected), *Mittelstufe Hauptgebäude* and *Mittelstufe Pavillon*; after the choice the mini week grid shows the three windows of *Mittelstufe Pavillon* per day. *Meine Module* shows *Werken* with *Do 08:15–09:45 · Mittelstufe Pavillon*. The Epoch 4 draft keeps the grid and the window. *Start* draws the *Standardraster*, since each grid has one of his Epoch 3 offerings and a tie goes to the default grid, and offers *Zeitraster*; switched to *Mittelstufe Pavillon*, *Werken* stands in Thursday's first window and *Holzwerkstatt III* in Thursday's third window (`13:30–15:00`) with its real times *13:45–15:15* printed. A school with only the default grid shows no *Zeitraster* (`UJ-14.S15`).

### `UJ-14.S27` — Choose the *Art* of an Offering
1. **Action:** With the *Arten* of `UJ-17.S70` and the Epoch 3 offerings of `UJ-14.S25` (*Holzwerkstatt III*, kind *Treffpunkt*, released on the *Standardraster* without a chosen *Art*) and `UJ-14.S26` (*Werken*, released on *Mittelstufe Pavillon*), `UP-04` opens the released *Holzwerkstatt III*, changes its *Art* from *Input* to *Werkstatt* and saves; then he opens the released *Werken* (screens: `OfferingEdit`, `Modules`).
2. **Expected:** The field *Art* lists the two *Arten* of the kind *Treffpunkt* on the *Standardraster*, with *Input* (the first of the kind, which the offering had without a choice) selected and *Werkstatt*. After saving, *Meine Module* shows *Holzwerkstatt III* with *Werkstatt* in green; the change is live only: no student, guardian, coach or teacher is notified. *Werken* on *Mittelstufe Pavillon* has no field *Art*, because that grid has only one *Art* of the kind *Treffpunkt* (its built-in label *Treffpunkt*).

### `UJ-14.S28` — Link the Offerings of a Module as a Series
1. **Action:** On `2026-08-10` (`clock.Clock`), with *Schulgarten* (Simon Hunziker, Thu W4, 1 WS, no maximum) released in each of Epochs 2–5 of 2026/27 (set up by this step), Simon Hunziker opens the Epoch 2 offering in *Angebot bearbeiten*, clicks *Reihe bilden*, ticks Epochs 3, 4 and 5 and saves; Nora has *Module suchen* of Epoch 3 open (screens: `OfferingEdit`, `Browse`).
2. **Expected:** The choice lists only the offerings of *Schulgarten* in the other epochs of 2026/27, one per epoch; *Nur für alle Epochen* is off. Saved: each of the four offerings reads *Reihe: Epoche 2 – 5*; one audit row; an open search list of Epoch 3 shows the line live; nobody is notified.

### `UJ-14.S29` — A Whole-Year Series for *Theater*
1. **Action:** On `2026-08-10`, with *Theater* (`THE-001`, Daniel Ryser, Thu W4–W5, 2 WS, no maximum) released in each of Epochs 1–5 of 2026/27 without enrolments (set up by this step), Daniel Ryser opens the Epoch 1 offering, clicks *Reihe bilden*, ticks Epochs 2–5, switches on *Nur für alle Epochen* and saves (screens: `OfferingEdit`).
2. **Expected:** The switch explains *"Wer sich einschreibt, ist in allen Epochen der Reihe eingeschrieben; abmelden können nur der Coach und die Lehrpersonen des Angebots, mit Begründung."* Saved: the five offerings read *Reihe: Epoche 1 – 5 · Nur für alle Epochen*; one audit row; live; nobody is notified.

### `UJ-14.S30` — Add a Later Epoch to a Whole-Year Series with Enrolments
1. **Action:** On `2026-11-02`, with *Theater* linked as in `UJ-14.S29` but over Epochs 1–4 only, Nora enrolled in it as in `UJ-15.S42` (all four `CONFIRMED`, the Epoch 1 entry accepted by Lukas Meier) and the Epoch 5 offering of *Theater* (Thu W4–W5, no maximum, no enrolments of its own) released on its own, all set up by this step, Daniel Ryser opens the series in *Angebot bearbeiten*, ticks Epoch 5 under *Reihe bilden* and saves (screens: `OfferingEdit`).
2. **Expected:** Before saving the form says *"1 eingeschriebene Person wird auch in Epoche 5 eingeschrieben."* Saved: the five offerings read *Reihe: Epoche 1 – 5 · Nur für alle Epochen*; Nora is `CONFIRMED` in the Epoch 5 offering, marked *eingetragen von Daniel Ryser*; one audit row for the series and one for the enrolment. Nora, `UP-01` and Lukas Meier each get one notice *"«Theater» geht weiter: Nora ist auch in Epoche 5 eingeschrieben (Do 13:30–15:45)."* (by Daniel Ryser); the push text names no child. Nora's Epoch 5 planner follows live.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-14.E1` | `UP-04` saves a new module without a title and without a description (screens: `ModuleEdit`). | Field errors next to both fields; nothing saved; the other input is kept. |
| `UJ-14.E2` | `UP-04` offers *Werkstatt: Velo flicken* at Tue W4, where he teaches *Holzwerkstatt II*, and clicks release (screens: `OfferingEdit`). | Warning *"Du unterrichtest am Di 13:30–14:30 bereits «Holzwerkstatt II»."*; the button reads *Trotzdem freigeben*. Without a reason: *"Ohne Begründung wird nicht freigegeben."* With the reason *"Halbklassen im Wechsel"* it is released with the *Ausnahme* chip and an audit row. *Als Entwurf speichern* works without a reason. |
| `UJ-14.E3` | Simon Hunziker opens `UP-04`'s module *Holzwerkstatt II* and its offering and calls `UpdateModule`, `UpdateOffering` and `ReleaseOffering` via raw RPC (screens: `Modules`). | No edit action in *Alle Module der Schule*; `PERMISSION_DENIED` for all three. |
| `UJ-14.E4` | `UP-04` cancels *Holzwerkstatt II*, which has 11 enrolments; `UP-09` approves the request (screens: `Modules`, `Requests`). | Not cancelled by him: the request goes to the school admin (`override_requests`) with his reason. After `UP-09` approves, the offering is `CANCELLED`, the 11 students, their guardians and their coaches are told (portal + neutral email) and Tue W4–W5 is free in their plans; he sees the outcome live and gets the notice of the decision. |
| `UJ-14.E5` | `UP-04` clicks *Freigeben* with no time window chosen and *Ohne feste Zeit* off (screens: `OfferingEdit`). | *"Tippe auf ein Zeitfenster oder wähle «Ohne feste Zeit»."*; nothing saved. |
| `UJ-14.E6` | `UP-04` sets the kind of a new module to *Lernzeit* (screens: `ModuleEdit`). | The weekly-hours choice is replaced by *"Lernzeit zählt keine Wochenstunden."*; its offerings count `0 WS` and are not counted as modules in plans and reports. |
| `UJ-14.E7` | `UP-03` and `UP-01` request the draft offering of `UJ-14.S6` by its ID (raw RPC). | `NOT_FOUND` for both; drafts are visible only to their teachers, the office and the school admin. |
| `UJ-14.E8` | `UP-04` changes the subject of *Werkstatt: Velo flicken* from *Technik* to *Werken* (screens: `ModuleEdit`). | Saved; the code stays `TEC-001`: a code never changes. The code field is read-only, and a raw `UpdateModule` that sends another code answers `INVALID_ARGUMENT`. |
| `UJ-14.E9` | `UP-04` enters *Mindestens* `12` and *Höchstens* `8` (screens: `OfferingEdit`). | Field error on the places; neither draft nor release is saved. |
| `UJ-14.E10` | `UP-04` adds a 16th learning goal to a module that has 15, then a goal of 201 characters; then `UpdateModule` with 16 goals via raw RPC (screens: `ModuleEdit`). | With 15 goals the add action is replaced by *"Höchstens 15 Lernziele."*; the long line gets a field error with the limit; nothing else is lost. The raw call answers `INVALID_ARGUMENT`. |
| `UJ-14.E11` | `UP-03` (not in Finn Gerber's circle) requests Finn's personal offering *Englisch: Sprechtraining* (`UJ-14.S13`) and its week programme by ID, searches *"sprech"* and opens the offering's address (screens: `Browse`). | `NOT_FOUND` for each call; no card in the search list, no entry in her week grid, *"Kein Modul passt zu deiner Suche."* The offering exists only for Finn, his guardians, his coach, its teachers and the office, where it is marked *persönlich*, and every teacher reads it (`UJ-16.E22`). |
| `UJ-14.E12` | `UP-04` opens *Angebot noch einmal ändern* on the released *Holzwerkstatt II* (11 enrolments), moves it from Tue W4–W5 to Thu W4–W5, writes the message *"Der Werkraum ist am Dienstag besetzt."* and saves (screens: `Modules`, `OfferingEdit`, `Planner`, `CoachPlans`, `AuditTrail`). | Before saving, the form names the effect (*"11 Einschreibungen: Alle werden informiert. 1 Plan hat dann ein doppelt belegtes Zeitfenster."*); no reason is asked and nothing is handed over. Saved at once: the offering is on Thu W4–W5. The 11 students, their guardians and their coaches each get a portal notice with the old and the new time and his message, and the neutral email *Plan geändert*. Nora, who has *Theater* on Thu W4–W5, keeps both enrolments; her plan and her coach's list show *"Zeitfenster doppelt belegt: Theater"* (`CLASH`). One audit row (before, after, by whom). |
| `UJ-14.E13` | `UP-04` lowers *Höchstens* of the released *Holzwerkstatt II* (11 confirmed after the draw) from `12` to `6`, first without, then with the reason *"Nur sechs Hobelbänke"* (screens: `OfferingEdit`, `TeacherModule`). | Warning *"11 sind schon bestätigt. Niemand verliert den Platz."*; the button reads *Trotzdem speichern*. Without a reason nothing is saved: the form asks for the reason (*"Ohne Begründung wird nicht gespeichert."*) and keeps its standing hint *"Beim Speichern gilt die Änderung sofort."*, and the offering still shows *"11 von 12"* without a chip. With a reason the offering shows *"11 / 6"* with the *Ausnahme* chip, all 11 stay `CONFIRMED`, new requests go to the waitlist, and one audit row is written; nobody is notified. |
| `UJ-14.E14` | `UP-04` opens *Holzwerkstatt I* (offered in Epoch 1); then he calls `DeleteModule` for it via raw RPC and clicks *Archivieren* (screens: `ModuleEdit`, `Modules`). | No *Modul löschen*; the form reads *"Schon angeboten: archivieren statt löschen."* The raw call answers `FAILED_PRECONDITION`. Archived, the module leaves *Meine Module* (shown under the filter *Archiviert*) and *Alle Module der Schule*, *Aus Epoche 1 übernehmen* and *Für Epoche 2 anbieten* are gone, and the Epoch 1 offering is unchanged; one audit row, nobody notified. *Wiederherstellen* brings it back. |
| `UJ-14.E15` | *Klassenrat* is marked *Zählt nicht in der Auswertung* (`UJ-14.S22`); with the Epoch 2 completions of `UJ-02.S7` recorded, `UP-03` opens her epoch report on `2026-12-19` (screens: `Reports`). | *Klassenrat* is listed with its status and the chip *Zählt nicht*, without WS. The totals read `19.5 WS` enrolled, `18 WS` completed and 12 of 13 modules completed (the fixture without the mark: `20.5`, `19`, 13 of 14). The coach statistics and the school statistics per student and per subject leave it out the same way *(Go)*. |
| `UJ-14.E16` | With the week programme of `UJ-14.S24` saved, `UP-04` clicks *Aus Epoche 2 übernehmen* on *Holzwerkstatt II* for Epoch 3, which has 7 school weeks (screens: `Modules`, `OfferingEdit`). | The new draft has weeks 1 (`04.–08.01.`) and 2 filled as in Epoch 2 and the hint *"Epoche 3 hat 7 Wochen: Woche 8 («Lernkontrolle») wurde nicht übernommen."*; weeks 3–7 are empty and can be filled. The Epoch 2 offering and its programme are unchanged; nobody is notified. |
| `UJ-14.E17` | `UP-04` enters the own time `15:15` to `13:45`; then he sends a draft with both the windows W4–W5 and the own time `13:45`–`15:15` through the raw RPC (screens: `OfferingEdit`). | The form says *"Das Ende liegt vor dem Beginn."* and saves nothing; the raw call is `INVALID_ARGUMENT` (windows or own time, never both) and no draft is created. |
| `UJ-14.E18` | In Epoch 3 (the setup of this step builds the neighbouring offerings, not the seed) `UP-04` offers *Holzwerkstatt III* (Thu `13:45`–`15:15`, own time, room *Werkraum*) while he already teaches *Geometrie: Dreiecke* (Thu W5 `14:45–15:45`) and *Werkstatt: Velo flicken* (Thu `15:15`–`15:45`, own time) and *Werkraum* is booked by *Naturlehre: Wasser · G2* (Simon Hunziker, Thu `14:00`–`14:30`, own time) (screens: `OfferingEdit`). | The form warns by real times: *"Du unterrichtest am Do 14:45–15:45 bereits «Geometrie: Dreiecke»."* and *"Der Raum «Werkraum» ist dann durch «Naturlehre: Wasser · G2» belegt."*; *Velo flicken* is no clash (it begins where *Holzwerkstatt III* ends); the button reads *Trotzdem freigeben* and, with a reason, the offering is released with the *Ausnahme* chip and an audit row. |
| `UJ-14.E19` | In the *Wochenprogramm* of the released *Holzwerkstatt II* `UP-04` types a task of 201 characters into week 3 and a topic into week 4, and saves (screens: `OfferingEdit`). | The week-3 cell says *"Höchstens 200 Zeichen."*; nothing is saved and the other input is kept. With 200 characters both weeks are saved. |
| `UJ-14.E20` | Simon Hunziker, who does not teach *Holzwerkstatt II*, calls `SaveWeekProgramme` for it through the raw RPC (screens: `OfferingEdit`). | `PERMISSION_DENIED`; the programme is unchanged and nobody is notified. |
| `UJ-14.E21` | `UP-04` creates the module *Lernatelier* with the subject *ohne Fach*, kind *Lernzeit* and a description (screens: `ModuleEdit`, `Modules`). | Saved; the code is `MOD-001` (the prefix of a module without a subject, [DATA-MODEL §4](../architecture/DATA-MODEL.md)), shown read-only; *Meine Module* lists it under *ohne Fach*. |
| `UJ-14.E22` | `UP-03` calls `Enrol` for the draft offering of `UJ-14.S6` (raw RPC). | `NOT_FOUND`; no enrolment is saved; drafts are visible only to their teachers, the office and the school admin. |
| `UJ-14.E23` | Nora has the planner and the search list open when `UP-04` cancels the released *Holzwerkstatt I · G2* (`UJ-14.S16`) (screens: `Planner`, `Browse`). | Within 2 s, without a reload, *Holzwerkstatt I · G2* is gone from the planner and the search list in Nora's second browser context; it is not offered for any enrolment. |
| `UJ-14.E24` | With the grade rule of `UJ-14.S3` (*Ab OS 8*) on the released *Werkstatt: Velo flicken*, an OS 7 student and Nora (OS 8) open it in the search list (screens: `Browse`). | The OS 7 student sees *Regel nicht erfüllt* with the text *«Ab OS 8»* and the warning before the tap; Nora sees *Regel erfüllt*. Neither rule blocks. |
| `UJ-14.E25` | *Holzwerkstatt II* requires *Holzwerkstatt I* (the rule of `UJ-02.E4`). A student who was enrolled in *Holzwerkstatt I* in Epoch 1 without a recorded completion opens *Holzwerkstatt II* of Epoch 2 in the search list (screens: `Browse`). | The card shows *Regel erfüllt*: an enrolment in an earlier epoch counts; a completion is not required. |
| `UJ-14.E26` | After `UJ-14.S28` Simon Hunziker calls `SaveOfferingSeries` through the raw RPC with his own *Mathematik: Gleichungen* of Epoch 3 added, then with his own second Epoch 4 offering of *Schulgarten* (group G2) added; Petra Lang and Nora call it for the *Schulgarten* series (screens: `OfferingEdit`). | The form offers neither offering; both calls of Simon Hunziker are `INVALID_ARGUMENT` `series_invalid` (another module; a second offering of one epoch); the calls of Petra Lang and Nora are `PERMISSION_DENIED`. The series stays Epochs 2–5, and nobody is notified. |
| `UJ-14.E27` | After `UJ-14.S29` and Nora's enrolment of `UJ-15.S42`, Daniel Ryser switches off *Nur für alle Epochen* and saves, then removes the Epoch 5 offering from the series, then clicks *Reihe auflösen*; after Nora's enrolment of `UJ-15.S41` Simon Hunziker switches on *Nur für alle Epochen* for the *Schulgarten* series (screens: `OfferingEdit`). | Each answers *"Die Reihe hat Einschreibungen; man kann nur ein Angebot einer späteren Epoche dazunehmen."* (`series_has_enrolments`). Nothing changes, Nora can still remove single epochs of *Schulgarten*, and nobody is notified. |
| `UJ-14.E28` | After `UJ-15.S43` (*Theater* over Epochs 2–5, maximum 2, drawn; Finn waitlisted), on `2026-10-20` Mia calls `EnrolSeries` for the series through the raw RPC; then Daniel Ryser enters the maximum 3 in the Epoch 3 offering of *Theater* and saves (screens: `OfferingEdit`). | Mia's Epoch 2 enrolment waits as `PENDING` with `WINDOW_CLOSED` (that window has closed), and her enrolments in Epochs 3–5 are `WAITLISTED` behind Finn, since the series' places are settled. The form says *"Die Höchstzahl gilt für alle Angebote der Reihe."*; saved, all four offerings have the maximum 3, and Finn is promoted: `CONFIRMED` in every offering of the series, one notice to his family and to Lukas Meier; Mia stays waitlisted in Epochs 3–5. Then he enters the maximum 4: Mia, whose Epoch 2 enrolment still waits for a decision, is skipped and stays waitlisted. Lukas Meier then accepts her Epoch 2 entry: she takes the free place in all four offerings (`CONFIRMED`). He enters Tim on his behalf, his own entry accepted in the same step: `WAITLISTED` in all four, since every place is taken. Then he removes Jonas from Epoch 4 only (reason *"Klassenlager"*): the Epoch 4 place stays free for that epoch, and Tim stays waitlisted in every epoch, Epoch 4 included. On a second clone, with the *Theater* series of `UJ-14.S29` without a maximum and Nora, Jonas and Elin `CONFIRMED` in it, Daniel Ryser sets the maximum 2 on `2027-04-19`, after the last window of its epochs closed: all three stay `CONFIRMED`, no draw job is queued, and Lukas Meier's entry of Mia on her behalf, which he accepts in the same step, is `WAITLISTED` in Epochs 4 and 5, the epochs not ended. |
