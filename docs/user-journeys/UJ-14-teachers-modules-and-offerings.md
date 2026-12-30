# User Journey `UJ-14`: Teachers Create Modules, Set Rules and Release Offerings

- **Actors:** `UP-04` (Teacher/Coach Lukas), `UP-03` (OS Student Nora), `UP-09` (School Admin), `UP-01` (Parent Mirjam), students Jonas, Finn, Mia, Elin and Tim (Lukas's coachees), teachers Simon Hunziker and Petra Lang (synthetic colleague), teacher Daniel Ryser (*Theater*)
- **Requirements:** `REQ-CUST-ACAD-007`, `REQ-CUST-ACAD-012`, `REQ-CUST-ACAD-018`, `REQ-CUST-ACAD-019`, `REQ-CUST-ACAD-028`, `REQ-CUST-ACAD-029`, `REQ-CUST-ACAD-030`, `REQ-CUST-ACAD-038`, `REQ-CUST-ACAD-039`, `REQ-CUST-ACAD-051`, `REQ-CUST-ACAD-103`, `REQ-CUST-ACAD-104`, `REQ-CUST-ACAD-106`, `REQ-CUST-COMM-005`, `REQ-CUST-GOV-021`, `REQ-TECH-DB-002`, `REQ-TECH-SEC-009`
- **Features:** core + `epochs` for every step (Phase 2; S44 in Phase 9). A prerequisite cycle is `UJ-02.E3`; the room warning (`COULD`) is `UJ-02.E7`.
- **Preconditions:**
  1. *Spiel-Schule* with the demo roster, time windows and epochs of `UJ-02`; today is `2026-10-06` (`clock.Clock`): the Epoch 2 enrolment window is open until `2026-10-09 18:00`; Epoch 3 `[2027-01-04, 2027-02-20)` has its window `2026-11-30`–`2026-12-11`.
  2. `UP-04`'s modules: *Holzwerkstatt I* (subject *Werken*, `WER-001`, offered in Epoch 1: Thu W4–W5, *Werkraum*, max 12, 12 participants; not yet in Epoch 2), *Holzwerkstatt II* (`WER-002`, released in Epoch 2: Tue W4–W5, *Werkraum*, 6–12), *Holzwerkstatt III* (`WER-003`, never offered), *Werken* (subject *Werken*, kind *Treffpunkt*, 1 WS, rule grades 1–6; released in Epoch 2: Thu W4, 9 participants; not yet in Epoch 3), *Klassenrat* (released, Fri W2, *Zimmer 4*).
  3. `UP-03` has the planner open on a second browser.
  4. For the steps dated before `2026-09-15` (the year planning): the accounts of the staff, of the students with a login and of the guardians already exist and are active; the setup creates them so.
- **Phone (390 px):** S1, S6, S7, S10, S19, S22, S26, S27, S33, S34, S35, S36, S40, S41, S42, S43, S44, S45, S46 and E4 also run in the phone project.

Rules for every step: [matrix](00-TRACEABILITY-MATRIX.md).

## Scenarios

### `UJ-14.S1` — Create a Module with the Five Required Fields
1. **Action:** `UP-04` clicks *Modul erstellen* and enters the title *Werkstatt: Velo flicken*, subject *Technik*, *Modulform* *Treffpunkt*, `1` WS and a description, then *Speichern*.
2. **Expected:** Saved with the generated code `TEC-001` (the prefix of the subject *Technik* and the next number; shown read-only under *Weitere Angaben*). The module is in *Meine Module* with the chip *Noch nicht angeboten* and in *Alle Module der Schule*. No student sees it.

### `UJ-14.S2` — Edit an Own Module
1. **Action:** `UP-04` changes the description of *Holzwerkstatt II* and its weekly hours from `2` to `3`, and saves.
2. **Expected:** `UP-03` sees the new description live on the offering page. The released Epoch 2 offering keeps `2 WS` (an offering has its own workload); the next new offering proposes `3 WS`.

### `UJ-14.S3` — Rule: Grade Range
1. **Action:** `UP-04` adds the rule *Klassenstufe von–bis* `8`–`9` to *Werkstatt: Velo flicken*.
2. **Expected:** The preview reads *«Ab OS 8»*; the module shows *1 Regel*. A second grade rule replaces the first.

### `UJ-14.S4` — Rule: Module Attended Before
1. **Action:** `UP-04` adds the rule *Modul schon besucht* → *Holzwerkstatt II* to *Holzwerkstatt III*.
2. **Expected:** The rule reads *«Holzwerkstatt II besucht»*. Several modules can be required, one rule each.

### `UJ-14.S5` — Rule: Only by Agreement
1. **Action:** `UP-04` adds *Nur nach Absprache* to *Holzwerkstatt III* and later removes it with its remove button (X).
2. **Expected:** With the rule, every enrolment shows the warning before the tap and is saved as `PENDING`. Without rules the form reads *"Keine Regeln: Alle können sich einschreiben."*

### `UJ-14.S6` — Offer a Module for an Epoch as a Draft
1. **Action:** From *Werkstatt: Velo flicken* `UP-04` clicks *Für Epoche 2 anbieten*, taps Mon `14:45` on the week grid (*1 Zeitfenster*), picks the room *Werkraum*, sets *Höchstens* `8` and clicks *Als Entwurf speichern*.
2. **Expected:** The grid shows his own offerings in grey; the choice reads *"Mo 14:45–15:45"*. The offering is `DRAFT` (*Entwurf*): listed for him and, for `UP-09`, in the catalog; a student cannot open it (`NOT_FOUND`).

### `UJ-14.S7` — Release: Live for Students
1. **Action:** `UP-04` clicks *Freigeben* on the draft.
2. **Expected:** `RELEASED` (*Freigegeben*); the toast says students can enrol; a release sends no notice. Before the release, neither her planner nor her search list shows it; live, the offering appears in `UP-03`'s planner at Mon W5 and in her search list with *Platz anfragen* (*max. 8*).

### `UJ-14.S8` — An Offering over Two Time Windows
1. **Action:** `UP-04` offers *Holzwerkstatt III* for Epoch 3 with *2 Zeitfenster* starting Thu `13:30`.
2. **Expected:** The selection spans Thu W4–W5 and reads *"Do 13:30–15:45"*. Tapping the last window of a day with *2 Zeitfenster* selects the last two. On Wed and Fri only the two morning windows can be picked; the fixed block *Coaching* (`11:00–11:45`) is shown with its label and cannot be picked.

### `UJ-14.S9` — An Offering Without a Fixed Time
1. **Action:** `UP-04` creates the module *Deutsch: Lesetagebuch* (kind *Selbstauftrag*, `1` WS) and offers it for Epoch 2 with *Ohne feste Zeit*, then releases it.
2. **Expected:** *"Ohne feste Zeit · belegt kein Zeitfenster im Plan"*. Students find it in the search list (filter *Tag: Ohne feste Zeit*); enrolling never clashes; it is listed under *Ohne feste Zeit* in the plan and counts `1 WS`.

### `UJ-14.S10` — Copy an Offering from the Previous Epoch
1. **Action:** On *Holzwerkstatt I* `UP-04` clicks *Aus Epoche 1 übernehmen* and then *Freigeben*.
2. **Expected:** A `DRAFT` for Epoch 2 with the same group, weekday and windows (Thu W4–W5), room, teacher, workload, pass mark and min/max; no enrolments are copied, and the topic of the Epoch 1 offering is not copied (the draft has none). After the release it is live for students. *Mit anderer Zeit anbieten* opens the offering form with these values instead, to change them before saving.

### `UJ-14.S11` — A Parallel Group
1. **Action:** After releasing *Holzwerkstatt I*, `UP-04` clicks *Weitere Gruppe anbieten (G2)*, picks Mon W2 and releases it.
2. **Expected:** Two offerings of one module: the first is now *G1*, the new one *G2*. The first group's windows are grey in the grid. Students see both groups in their windows. In *Alle Module der Schule* on *Epoche 2* the module's *Teilnehmende* links stand one per line, and each names its offering: weekday and start time with a fixed time, and the group label with the word *Gruppe* (*"Teilnehmende · Do 13:30 · Gruppe G1"* and *"… · Mo 09:45 · Gruppe G2"*).

### `UJ-14.S12` — Second Teacher, Workload, Minimum and Maximum
1. **Action:** Under *Weitere Angaben* of the released *Holzwerkstatt I · G2* (no enrolments yet) `UP-04` sets `1,5` WS, the second teacher *Simon Hunziker*, *Mindestens* `6`, *Höchstens* `12`.
2. **Expected:** Saved; the summary reads *"mindestens 6, höchstens 12"*. Simon Hunziker gets a notice that he was added, now has the offering in his *Meine Module* and may see its participants and decide its pending enrolments; the module itself stays editable only by `UP-04`.

### `UJ-14.S13` — A Personal Offering for One Student
1. **Action:** `UP-04` offers *Englisch: Sprechtraining* (*Ohne feste Zeit*, `1` WS) with *Persönliches Angebot* for *Finn Gerber* and releases it.
2. **Expected:** Only Finn (and his guardians) see the offering in the planner and the search list; Finn, his guardians and his coach get a notice about the new personal offering, nobody else; `UP-03` does not, and her raw `Enrol` gets `NOT_FOUND`. The catalog shows *persönlich*.

### `UJ-14.S14` — Look Up All Modules of the School
1. **Action:** `UP-04` switches to *Alle Module der Schule*, chooses *Alle Epochen*, searches *"holz"*, then filters subject *Technik* and *Modulform* *Treffpunkt*.
2. **Expected:** *"3 von 16 Modulen"* for *holz* (title or code match); the filters narrow further and show the author, code, subject, *Modulform*, rules and how often each was offered. Modules of other teachers have no edit action. *Filter zurücksetzen* restores all 16.

### `UJ-14.S15` — Change a Draft: Time, Room, Places
1. **Action:** `UP-04` opens *Zeit, Raum oder Plätze ändern* on the *Velo flicken* draft, moves it to Thu W5, room *Atelier*, maximum `6`, and saves.
2. **Expected:** The draft shows the new time, room and places; nobody is notified. After a release, *Angebot bearbeiten* opens the same form at once, with or without enrolments (`UJ-14.E12`).

### `UJ-14.S16` — Cancel an Own Offering Without Enrolments
1. **Action:** `UP-04` cancels the released *Holzwerkstatt I · G2*, which nobody has chosen yet.
2. **Expected:** `CANCELLED` (*Abgesagt*); a student who opens it directly sees it as cancelled, and it stays in the catalog as *Abgesagt*. Nobody is enrolled, so no family is told; the second teacher Simon Hunziker gets a notice. One audit row.

### `UJ-14.S17` — The School Admin Creates and Releases for a Teacher
1. **Action:** `UP-09` clicks *Angebot erstellen* in the catalog, picks the module *Töpfern* of Ruth Ammann, Epoch 2, Tue W4, no maximum, minimum `6`, and releases it; then she corrects a typing error in the description of *Töpfern* in the module form.
2. **Expected:** The offering is `RELEASED` with Ruth Ammann as its teacher; it appears in her *Meine Module*, she gets a notice (*"Karin Tobler hat 1 Angebot für dich erstellt."*), and it is live for students. The corrected description is saved and shown to Ruth Ammann in her module form; the module stays hers.

### `UJ-14.S18` — Release Before the Enrolment Window Opens
1. **Action:** `UP-04` releases *Holzwerkstatt III* for Epoch 3 on `2026-10-06`.
2. **Expected:** *"Sichtbar wird das Angebot mit der Freigabe; einschreiben kann man sich, sobald das Fenster öffnet."* Students see it in the Epoch 3 list with *Einschreibung ab 30.11.2026* and no enrol action. From `2026-11-30` (`clock.Clock`) the action is there.

### `UJ-14.S19` — *Meine Module* at a Glance
1. **Action:** `UP-04` opens *Meine Module* while a student requests a place in *Holzwerkstatt II* and another enrols with an unmet rule.
2. **Expected:** Each module shows subject, kind, WS, its rules and its Epoch 2 state (*Freigegeben*, *Entwurf*, *Noch nicht angeboten*). *Holzwerkstatt II* updates live to *"12 von 12 Plätzen angefragt"* and *"1 wartet auf Entscheid"*; *Teilnehmende* opens its participant list.

### `UJ-14.S20` — More About a Module: Completion Criteria, Learning Goals, Additional Information
1. **Action:** `UP-04` opens *Mehr zum Modul* of *Holzwerkstatt II*, enters the completion criteria *"Anwesenheit, Werkstück, Lernkontrolle"*, three learning goals (*"Ich kann genau messen und anreissen."*, *"Ich kann sicher sägen und feilen."*, *"Ich kann eine Holzverbindung herstellen."*), moves the third to the top, adds *"Arbeitskleidung mitbringen"* as additional information and saves.
2. **Expected:** Saved; the three blocks are optional and the module is valid without them. `UP-03` sees them live on the offering page below the overview, the goals as a numbered list in his order; a block without text is not shown.

### `UJ-14.S21` — Topic of the Epoch and Pass Mark on an Offering
1. **Action:** On the released Epoch 2 offering of *Holzwerkstatt II* (11 enrolments) `UP-04` enters the topic *Vogelhaus* and the pass mark `60 %` and saves; `UP-03` then searches *"vogelhaus"*.
2. **Expected:** Saved; nobody is notified (topic and pass mark change no time, room or teacher). Live for `UP-03`: *"Thema dieser Epoche: Vogelhaus"* with the title on the search card, on the offering page and in the planner at Tue W4; the search finds the offering by its topic. The module's description is unchanged. The pass mark pre-fills the completion sheets (`UJ-16.S21`).

### `UJ-14.S22` — A Module That Does Not Count in the Evaluation
1. **Action:** `UP-04` opens his module *Klassenrat* (released in Epoch 2, Fri W2, 1 WS; Nora is enrolled), ticks *Zählt nicht in der Auswertung* and saves; `UP-03` has her Epoch 2 plan open.
2. **Expected:** Saved; nobody is notified, one audit row. Live for `UP-03`: *Klassenrat* stays in her plan at Fri W2 with the chip *Zählt nicht*, and the meter goes from `19 WS`, 13 modules to `18 WS`, 12 modules (like *Lernzeit*, it counts as neither); the offering page reads *"Zählt nicht in der Auswertung"*, and *Meine Woche*, the block *Ohne feste Zeit*, the coach's view of her plan and the week plan PDF *(Go)* carry the mark. Unticking restores `19 WS`, 13 modules.

### `UJ-14.S23` — Delete a Module That Was Never Offered
1. **Action:** `UP-04` opens *Holzwerkstatt III* (`WER-003`, never offered), clicks *Modul löschen* and confirms; then he creates a new module with the subject *Werken*.
2. **Expected:** The confirmation reads *"«Holzwerkstatt III» wurde nie angeboten und wird endgültig gelöscht."*. The module is gone from *Meine Module* and *Alle Module der Schule*; one audit row; nobody is notified. The new module gets `WER-004`: the code `WER-003` is never given again.

### `UJ-14.S24` — The Week Programme of an Offering
1. **Action:** On the released Epoch 2 offering of *Holzwerkstatt II* (11 enrolments) `UP-04` opens *Wochenprogramm* and fills in week 1 (`26.–30.10.`): topic *Messen und Anreissen*, input *Werkzeuge kennenlernen*, tasks *Brett nach Plan anreissen*, to hand in or show *Anriss zeigen*, time *1 h*; and week 8 (`14.–18.12.`): topic *Lernkontrolle*, to hand in or show *Werkstück abgeben*; then he saves, and `UP-09` adds the topic *Werkzeugpflege* to week 2 and saves. On `2026-10-27` (`clock.Clock`) `UP-03` opens the offering page.
2. **Expected:** The form has one row per school week of Epoch 2 (8 rows headed by their dates; week 8 marked *Abschlusswoche*); every cell is optional. Both saves are kept (the school admin edits like the offering's teacher); nobody is notified and the module's texts and the topic are unchanged. Live for `UP-03`: the section *Wochenprogramm* below the module texts lists weeks 1, 2 and 8 with their filled cells and hides the five empty weeks; on `2026-10-27` week 1 is marked *Diese Woche*. An offering without a programme shows no such section.

### `UJ-14.S25` — An Offering with Its Own Time
1. **Action:** On `2026-12-01` (`clock.Clock`; the Epoch 3 window is open) `UP-04` offers *Holzwerkstatt III* (`WER-003`) for Epoch 3, switches the time of the offering from *Zeitfenster* to *Eigene Zeit*, picks Thursday and enters `13:45` to `15:15`, room *Werkraum*, `1.5` WS, and releases it.
2. **Expected:** The window picker is replaced by the two time fields; saved and released. The module list shows *Do 13:45–15:15* with the mark *eigene Zeit*; the mini week grid shows it in the windows W4 (`13:30–14:30`) and W5 (`14:45–15:45`), the two it overlaps, with its real times ([placement rule](../architecture/DATA-MODEL.md), §4). It is released like any other offering; nobody is notified.

### `UJ-14.S26` — Offer on the Time Grid of a Site and Level
1. **Action:** On `2026-12-01` (`clock.Clock`), with the grids of `UJ-17.S69` and *Holzwerkstatt III* released in Epoch 3 as in `UJ-14.S25` (own time, *Standardraster*), `UP-04` offers his module *Werken* (precondition 2; in the test he creates it himself, as its author) for Epoch 3: on the *Zeitraster* *Mittelstufe Spielhausen* he picks Thursday's first window (`08:15–09:45`) and the room *Werkraum* (at *Spielhausen*, `UJ-17.S62`) and releases it; he copies it into Epoch 4 (`CopyOffering`; the card action *Aus Epoche … übernehmen* is offered once Epoch 3 is the previous epoch); on the first day of Epoch 3 he opens *Start*.
2. **Expected:** *Zeitraster* lists *Standardraster*, *Mittelstufe Lernwil* and *Mittelstufe Spielhausen* (preselected, the grid of his class, `UJ-14.S40`); the mini week grid shows the three windows of *Mittelstufe Spielhausen* per day. *Meine Module* shows *Werken* with *Do 08:15–09:45 · Mittelstufe Spielhausen*. The Epoch 4 draft keeps the grid and the window. *Start* of Epoch 3 draws the *Standardraster*, since each grid has one of his Epoch 3 offerings and a tie goes to the default grid, and offers *Zeitraster*; switched to *Mittelstufe Spielhausen*, *Werken* stands in Thursday's first window and *Holzwerkstatt III* in Thursday's third window (`13:30–15:00`) with its real times *13:45–15:15* printed. A school with only the default grid shows no *Zeitraster* (`UJ-14.S15`).

### `UJ-14.S27` — Choose the *Art* of an Offering
1. **Action:** With the *Arten* of `UJ-17.S70` and the Epoch 3 offerings of `UJ-14.S25` (*Holzwerkstatt III*, kind *Treffpunkt*, released on the *Standardraster* without a chosen *Art*) and `UJ-14.S26` (*Werken*, released on *Mittelstufe Spielhausen*), `UP-04` opens the released *Holzwerkstatt III*, changes its *Art* from *Input* to *Werkstatt* and saves; then he opens the released *Werken*; on the first day of Epoch 3 he opens *Start*.
2. **Expected:** The field *Art* lists the two *Arten* of the kind *Treffpunkt* on the *Standardraster*, with *Input* (the first of the kind, which the offering had without a choice) selected and *Werkstatt*. After saving, *Meine Module* shows *Holzwerkstatt III* with *Werkstatt* in green, and so does his week on *Start* of Epoch 3; the change is live only: no student, guardian, coach or teacher is notified. *Werken* on *Mittelstufe Spielhausen* shows the field *Art* with the one entry *Treffpunkt*, the built-in label, because that grid has no own *Art* of that *Modulform*.

### `UJ-14.S33` — Write an *Angebot* and Offer It
1. **Action:** `UP-04` creates the module *Tanzen* (subject *ohne Fach*, *Modulform* *Angebot*, description *"Wir lernen einfache Tänze aus aller Welt."*), saves it, opens *Für eine Epoche anbieten*, chooses Epoch 2 and Mon W1 and releases the offering; then he opens *Angebote der Epoche* and filters the *Modulform* *Angebot*.
2. **Expected:** The field of the module form reads *Modulform* and lists six entries, the last *Angebot* with *"Kurs nach Interesse, zum Beispiel Tanzen oder Kochen. Hat immer eine feste Zeit und zählt keine Wochenstunden."*; the choice of weekly hours is replaced by *"Diese Modulform zählt keine Wochenstunden."* The offering form has no *Ohne feste Zeit*. Released, the card in *Meine Module* reads *ohne Fach · Angebot* without WS and *Mo 08:30–09:30*; *Angebote der Epoche* lists only *Tanzen*, with WS *–*. Nobody is notified.

### `UJ-14.S34` — The *Art* Chosen at the Module, Taken Over by the Offering
1. **Action:** With the *Arten* of `UJ-17.S96` (*Angebot*, *draussen* and *Kochen* on *Mittelstufe Spielhausen*, none on the *Standardraster*), `UP-04` creates the module *Kochen für Gross und Klein* (*Modulform* *Angebot*, *Art* *Kochen*), offers it for Epoch 3, switches the form to the *Standardraster* and back and saves a draft on *Mittelstufe Spielhausen*; he changes the *Art* to *draussen*, saves, and changes it back to *Kochen*.
2. **Expected:** The module form lists the built-in *Angebot*, *draussen* and *Kochen* under *Art*, and none of them for the *Modulform* *Treffpunkt*. The offering form starts on *Mittelstufe Spielhausen*, the grid that has the *Art* of the module (`REQ-CUST-ACAD-038`), with *Kochen* filled in; on the *Standardraster* it shows the built-in *Angebot* and the hint *"Art «Kochen» gibt es in diesem Raster nicht."* *Meine Module* shows the offering with *Kochen* in orange, with *draussen* in green after the change, and with *Kochen* again at the end. Nobody is notified.

### `UJ-14.S35` — Find an Offering of the Epoch and Edit It
1. **Action:** `UP-04` opens *Module*, clicks *Angebote der Epoche* and searches *"petra"*, then *"holz"*; at his *Holzwerkstatt II* he clicks *Bearbeiten*, changes the maximum to `14`, saves and goes back; then he opens the offering by its name and clicks *Bearbeiten* there.
2. **Expected:** *Angebote der Epoche* is the main button of the page. The search shows the offerings whose module, group, topic or teacher contains the text, and the count follows (*"1 Treffer von …"*). Only his own offerings have *Bearbeiten*. It opens *Angebot ändern* with the values of the offering at once, with the field *Art* although the grid has only one *Art* of that *Modulform*; the way back leads to *Angebote der Epoche*, where the offering reads *max. 14* (it has no minimum). The offering page shows *Bearbeiten* too, and the way back leads to it. Nobody is notified (places are live only).

### `UJ-14.S36` — The Modules of an Epoch and Who Offers Them
1. **Action:** On `2026-11-02`, while Epoch 2 runs, with *Holzwerkstatt I* offered in Epochs 1–3 (in Epoch 2 as G1 by `UP-04` and G2 by Petra Lang) and *Holzwerkstatt III* only in Epoch 3, `UP-04` opens *Alle Module der Schule*, then chooses *Epoche 3*, then *Alle Epochen*.
2. **Expected:** The list opens on *Epoche 2 (läuft)* and shows only the modules offered in it, one row per module: *Holzwerkstatt I* with *Modul von Lukas Meier · unterrichtet von Lukas Meier, Petra Lang* and one link *Teilnehmende* per group. *Epoche 3* shows *Holzwerkstatt I* and *Holzwerkstatt III* with their teachers there. *Alle Epochen* shows the whole catalog, each module with its author and without links to participants. Search and the filters apply on top; the count follows (*"2 von 2 Modulen"*).

### `UJ-14.S40` — A New Offering Starts on a Grid Her Students Use
1. **Action:** The school has the sites *Lernwil* and *Spielhausen* with one time grid each (*Raster Lernwil*, *Raster Spielhausen*, no level), so no class uses the *Standardraster*. `UP-04`, whose class *3./4. Klasse* (nine students) is at *Spielhausen* and whose eight other coachees are at *Lernwil*, offers his new module *Werken*, looks at the *Standardraster*, also with *Ohne feste Zeit*, then chooses *Raster Lernwil*, saves the draft and offers *Werken* once more; `UP-09` opens the form for a teacher, picks *Werken* and then Miriam Hofer as the teacher.
2. **Expected:** *Zeitraster* starts with *Raster Spielhausen*. With the *Standardraster* the field says *"Keine Klasse nutzt dieses Zeitraster. …"*, with and without a fixed time; saving stays possible. With *Raster Lernwil* the hint is gone. The second offering starts with *Raster Lernwil*, the grid he used last for this module. The school admin's form starts *Werken* with *Raster Lernwil* too, the last grid of its teacher; for Miriam Hofer, whose class *Basisstufe* is at *Spielhausen*, with *Raster Spielhausen*.

### `UJ-14.S41` — Who Wrote a Module and Who Teaches It
1. **Action:** In Epoch 2 Petra Lang gives *Holzwerkstatt I*, which `UP-04` wrote. `UP-04` opens *Meine Module* and *Alle Module der Schule*, searches *petra* and opens the module by its title.
2. **Expected:** Both lists read *"Modul von Lukas Meier · unterrichtet von Petra Lang"*; a module he wrote and teaches alone reads *"Geschrieben und unterrichtet von Lukas Meier"*. The search finds the modules Petra Lang wrote or teaches. The title opens the module; one of a colleague opens read-only.

### `UJ-14.S42` — *Meine Module*: What She Wrote and What She Teaches
1. **Action:** Petra Lang opens *Meine Module* with *Holzwerkstatt I* of `UP-04`, which she teaches in Epoch 2; she opens the offering, goes back and clicks *Angebot bearbeiten*.
2. **Expected:** Her own modules have *Modul bearbeiten*, his has not. Its card leads to the participants of her offering and to the form of the offering.

### `UJ-14.S43` — An Offering of Another Epoch Is on the Card
1. **Action:** Petra Lang teaches *Holzwerkstatt I* in Epochs 1 and 4 of this school year and taught *Theater* a year ago (set up by this step); on `2026-10-12`, after Epoch 1, she opens *Meine Module*.
2. **Expected:** Under *Epoche 1* and *Epoche 4* the card reads *"Di 08:30–09:30"*, each a way to the offering, although the page prepares Epoch 3; only Epoch 4 has *Angebot bearbeiten*. *Theater* is not in the list. *(Go: a cancelled offering and one of an earlier school year put no module of somebody else in the list; what she wrote stays.)*

### `UJ-14.S44` — A New Offering Proposes the Percentage of the School
1. **Action:** The school asks for 70 per cent (`UJ-17.S215`), set after *Holzwerkstatt II* was offered with 60. `UP-04` offers *Holzwerkstatt I* for Epoch 2 and opens *Weitere Angaben*, writes 65 and saves the draft.
2. **Expected:** *Bestehen ab* begins with 70; the draft keeps 65 and *Holzwerkstatt II* its 60. *(Go: a copy keeps the percentage it is copied from.)*

### `UJ-14.S45` — The Offerings of a Module by Epoch
1. **Action:** On `2026-11-02` *Holzwerkstatt I* is given by `UP-04` in Epochs 1, 2 and 4 and by Ruth Ammann in Epoch 2. `UP-04` opens *Meine Module*, opens Epoch 1, its offering, and goes back.
2. **Expected:** *Modul angeboten in:* with *Epoche 1: 1 Angebot, vorbei*, *Epoche 2: 2 Angebote, läuft* and *Epoche 4: 1 Angebot*; only Epoch 2 is open. Ruth Ammann stands at the offering she gives. Epoch 1 opens and leads to its participants, and it is still open when he comes back.

### `UJ-14.S46` — Take One Offering Over With Its Enrolments
1. **Action:** Leo and Nora are in `UP-04`'s *Holzwerkstatt I* of Epoch 2. On `2026-10-12` he looks at its card; the school admin allows it for Leo's level; he ticks *Einschreibungen mitkopieren*, clicks *Aus Epoche 2 übernehmen* and then *Freigeben*.
2. **Expected:** While no level allows it there is no checkbox. The draft says *1 Kind kommt mit*: Nora's level does not allow it. The office's page of the offering has no list to download until it is released. Before the release `UP-01` finds nothing in Leo's plan of Epoch 3; after it the module stands there, and she has no notice of it.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-14.E1` | `UP-04` saves a new module without a title and without a description. | Field errors next to both fields; nothing saved; the other input is kept. |
| `UJ-14.E2` | `UP-04` offers *Werkstatt: Velo flicken* at Tue W4, where he teaches *Holzwerkstatt II*, and clicks release. | Warning *"Du unterrichtest am Di 13:30–14:30 bereits «Holzwerkstatt II»."*; the button reads *Trotzdem freigeben*. Without a reason: *"Ohne Begründung wird nicht freigegeben."* With the reason *"Halbklassen im Wechsel"* it is released with the *Ausnahme* chip and an audit row. *Als Entwurf speichern* works without a reason. |
| `UJ-14.E3` | Simon Hunziker opens `UP-04`'s module *Holzwerkstatt II* and its offering and calls `UpdateModule`, `UpdateOffering` and `ReleaseOffering` via raw RPC. | No edit action in *Alle Module der Schule*; `PERMISSION_DENIED` for all three. |
| `UJ-14.E4` | `UP-04` wants to cancel *Holzwerkstatt II*, which has 11 enrolments, on the page and by raw `CancelOffering`; then `UP-09` cancels it. | *Angebot absagen* says *"Das Angebot hat Einschreibungen. Dann sagt nur die Schuladministration ab: Sprich mit Karin Tobler."* and has no button that cancels; the raw call answers `PERMISSION_DENIED` `enrolments`, the 11 enrolments stay and nobody is told. Once `UP-09` has cancelled, `UP-04` sees it live and has one notice as the coach of enrolled students; the 11 students, their guardians and their coaches are told (portal + neutral email) and Tue W4–W5 is free in their plans. |
| `UJ-14.E5` | `UP-04` clicks *Freigeben* with no time window chosen and *Ohne feste Zeit* off. | *"Tippe auf ein Zeitfenster oder wähle «Ohne feste Zeit»."*; nothing saved. |
| `UJ-14.E6` | `UP-04` sets the *Modulform* of a new module to *Blockzeit*. | The weekly-hours choice is replaced by *"Diese Modulform zählt keine Wochenstunden."*; its offerings count `0 WS` and are not counted as modules in plans and reports. |
| `UJ-14.E7` | `UP-03` and `UP-01` request the draft offering of `UJ-14.S6` by its ID (raw RPC). | `NOT_FOUND` for both; drafts are visible only to their teachers, the office and the school admin. |
| `UJ-14.E8` | `UP-04` changes the subject of *Werkstatt: Velo flicken* from *Technik* to *Werken*. | Saved; the code stays `TEC-001`: a code never changes. The code field is read-only, and a raw `UpdateModule` that sends another code answers `INVALID_ARGUMENT`. |
| `UJ-14.E9` | `UP-04` enters *Mindestens* `12` and *Höchstens* `8`. | Field error on the places; neither draft nor release is saved. |
| `UJ-14.E10` | `UP-04` adds a 16th learning goal to a module that has 15, then a goal of 201 characters; then `UpdateModule` with 16 goals via raw RPC. | With 15 goals the add action is replaced by *"Höchstens 15 Lernziele."*; the long line gets a field error with the limit; nothing else is lost. The raw call answers `INVALID_ARGUMENT`. |
| `UJ-14.E11` | `UP-03` (not in Finn Gerber's circle) requests Finn's personal offering *Englisch: Sprechtraining* (`UJ-14.S13`) and its week programme by ID, searches *"sprech"* and opens the offering's address, `/modules` and `/modules/offerings`. | `NOT_FOUND` for each call; the module pages are the staff's, so these addresses lead to her start page (for the office `/modules/offerings` leads to the list of offerings); no card in the search list, no entry in her week grid, *"Kein Modul passt zu deiner Suche."* The offering exists only for Finn, his guardians, his coach, its teachers and the office, where it is marked *persönlich*, and every teacher reads it (`UJ-16.E22`). |
| `UJ-14.E12` | `UP-04` opens *Angebot bearbeiten* on the released *Holzwerkstatt II* (11 enrolments), moves it from Tue W4–W5 to Thu W4–W5, writes the message *"Der Werkraum ist am Dienstag besetzt."* and saves. | Before saving, the form names the effect (*"11 Einschreibungen: Alle werden informiert. 1 Plan hat dann ein doppelt belegtes Zeitfenster."*); no reason is asked and nothing is handed over. Saved at once: the offering is on Thu W4–W5. The 11 students, their guardians and their coaches each get a portal notice with the old and the new time and his message, and the neutral email *Plan geändert*. Nora, who has *Theater* on Thu W4–W5, keeps both enrolments; her plan and her coach's list show *"Zeitfenster doppelt belegt: Theater"* (`CLASH`). One audit row (before, after, by whom). |
| `UJ-14.E13` | `UP-04` lowers *Höchstens* of the released *Holzwerkstatt II* (11 confirmed after the draw) from `12` to `6`, first without, then with the reason *"Nur sechs Hobelbänke"*. | Warning *"11 sind schon bestätigt. Niemand verliert den Platz."*; the button reads *Trotzdem speichern*. Without a reason nothing is saved: the form asks for the reason (*"Ohne Begründung wird nicht gespeichert."*) and keeps its standing hint *"Beim Speichern gilt die Änderung sofort."*, and the offering still shows *"11 von 12"* without a chip. With a reason the offering shows *"11 / 6"* with the *Ausnahme* chip, all 11 stay `CONFIRMED`, new requests go to the waitlist, and one audit row is written; nobody is notified. |
| `UJ-14.E14` | `UP-04` opens *Holzwerkstatt I* (offered in Epoch 1); then he calls `DeleteModule` for it via raw RPC and clicks *Archivieren*. | No *Modul löschen*; the form reads *"Schon angeboten: archivieren statt löschen."* The raw call answers `FAILED_PRECONDITION`. Archived, the module leaves *Meine Module* (shown under the filter *Archiviert*) and *Alle Module der Schule*, *Aus Epoche 1 übernehmen* and *Für Epoche 2 anbieten* are gone, and the Epoch 1 offering is unchanged; one audit row, nobody notified. *Wiederherstellen* brings it back. |
| `UJ-14.E15` | *Klassenrat* is marked *Zählt nicht in der Auswertung* (`UJ-14.S22`); with the Epoch 2 completions of `UJ-02.S7` recorded, `UP-03` opens her epoch report on `2026-12-19`, exports the PDF and switches to *Schuljahr*. | *Klassenrat* is on neither report and not in the PDF (the default of the level, `UJ-17.S108`); her *Lernzeit*, which has no mark, still stands under *Nicht gezählt* without WS. The totals read `19.5 WS` enrolled, `18 WS` completed and 12 of 13 modules completed (the fixture without the mark: `20.5`, `19`, 13 of 14). Her completion list and the completion sheet keep *Klassenrat* with its status. The coach statistics and the school statistics per student and per subject leave it out of every sum the same way *(Go)*. |
| `UJ-14.E16` | With the week programme of `UJ-14.S24` saved, `UP-04` clicks *Aus Epoche 2 übernehmen* on *Holzwerkstatt II* for Epoch 3, which has 7 school weeks. | The new draft has weeks 1 (`04.–08.01.`) and 2 filled as in Epoch 2 and the hint *"Epoche 3 hat 7 Wochen: Woche 8 («Lernkontrolle») wurde nicht übernommen."*; weeks 3–7 are empty and can be filled. The Epoch 2 offering and its programme are unchanged; nobody is notified. |
| `UJ-14.E17` | `UP-04` enters the own time `15:15` to `13:45`; then he sends a draft with both the windows W4–W5 and the own time `13:45`–`15:15` through the raw RPC. | The form says *"Das Ende liegt vor dem Beginn."* and saves nothing; the raw call is `INVALID_ARGUMENT` (windows or own time, never both) and no draft is created. |
| `UJ-14.E18` | In Epoch 3 (the setup of this step builds the neighbouring offerings, not the seed) `UP-04` offers *Holzwerkstatt III* (Thu `13:45`–`15:15`, own time, room *Werkraum*) while he already teaches *Geometrie: Dreiecke* (Thu W5 `14:45–15:45`) and *Werkstatt: Velo flicken* (Thu `15:15`–`15:45`, own time) and *Werkraum* is booked by *Naturlehre: Wasser · G2* (Simon Hunziker, Thu `14:00`–`14:30`, own time). | The form warns by real times: *"Du unterrichtest am Do 14:45–15:45 bereits «Geometrie: Dreiecke»."* and *"Der Raum «Werkraum» ist dann durch «Naturlehre: Wasser · G2» belegt."*; *Velo flicken* is no clash (it begins where *Holzwerkstatt III* ends); the button reads *Trotzdem freigeben* and, with a reason, the offering is released with the *Ausnahme* chip and an audit row. |
| `UJ-14.E19` | In the *Wochenprogramm* of the released *Holzwerkstatt II* `UP-04` types a task of 201 characters into week 3 and a topic into week 4, and saves. | The week-3 cell says *"Höchstens 200 Zeichen."*; nothing is saved and the other input is kept. With 200 characters both weeks are saved. |
| `UJ-14.E20` | Simon Hunziker, who does not teach *Holzwerkstatt II*, calls `SaveWeekProgramme` for it through the raw RPC. | `PERMISSION_DENIED`; the programme is unchanged and nobody is notified. |
| `UJ-14.E21` | `UP-04` creates the module *Lernatelier* with the subject *ohne Fach*, kind *Blockzeit* and a description. | Saved; the code is `MOD-001` (the prefix of a module without a subject, [DATA-MODEL §4](../architecture/DATA-MODEL.md)), shown read-only; *Meine Module* lists it under *ohne Fach*. |
| `UJ-14.E22` | `UP-03` calls `Enrol` for the draft offering of `UJ-14.S6` (raw RPC). | `NOT_FOUND`; no enrolment is saved; drafts are visible only to their teachers, the office and the school admin. |
| `UJ-14.E23` | Nora has the planner and the search list open when `UP-04` cancels the released *Holzwerkstatt I · G2* (`UJ-14.S16`). | Within 2 s, without a reload, *Holzwerkstatt I · G2* is gone from the planner and the search list in Nora's second browser context; it is not offered for any enrolment. |
| `UJ-14.E24` | With the grade rule of `UJ-14.S3` (*Ab OS 8*) on the released *Werkstatt: Velo flicken*, an OS 7 student and Nora (OS 8) open it in the search list. | The OS 7 student sees *Regel nicht erfüllt* with the text *«Ab OS 8»* and the warning before the tap; Nora sees *Regel erfüllt*. Neither rule blocks. |
| `UJ-14.E25` | *Holzwerkstatt II* requires *Holzwerkstatt I* (the rule of `UJ-02.E4`). A student who was enrolled in *Holzwerkstatt I* in Epoch 1 without a recorded completion opens *Holzwerkstatt II* of Epoch 2 in the search list. | The card shows *Regel erfüllt*: an enrolment in an earlier epoch counts; a completion is not required. |
| `UJ-14.E33` | `UP-04` calls `CreateOffering` for his *Angebot* *Tanzen* without a fixed time (raw RPC); then he opens his module *Holzwerkstatt III*, which has an Epoch 2 offering without a fixed time, sets the *Modulform* to *Angebot* and saves. | The call is `INVALID_ARGUMENT` `offer_needs_time`. The form says *"Nicht gespeichert: Die Modulform «Angebot» braucht eine feste Zeit, aber in Epoche 2 hat dieses Modul ein Angebot ohne feste Zeit. Gib ihm zuerst eine Zeit."*; the module keeps *Treffpunkt* and its WS, and nobody is notified. |
| `UJ-14.E34` | `UP-04` opens *Schulband* of another teacher from *Angebote der Epoche* and calls `UpdateOffering` for it (raw RPC); secretary `UP-12` opens *Angebote der Epoche*. | Neither the row nor the offering page has *Bearbeiten* for him, and the call is `PERMISSION_DENIED` `not_teacher`; the secretary reads the list without the column *Aktion*. Nothing changes. |
| `UJ-14.E35` | In the autumn holidays (`2026-10-14`, Epoch 1 is over, Epoch 2 has not begun) `UP-04` opens *Alle Module der Schule* while no module is offered in Epoch 2 yet. | The list opens on *Epoche 2*, the next one, and is empty: *"In Epoche 2 bietet noch niemand ein Modul an, das dazu passt."* with *Alle Epochen zeigen*, which shows the whole catalog. |
| `UJ-14.E36` | *Holzwerkstatt II* (2 WS) is offered in Epoch 1, which is over, and in Epoch 2, where Nora's plan counts it and is confirmed. `UP-04` sets its *Modulform* to *Angebot* and saves; he gives the reason *"Das Werken zählt neu als Angebot."* and saves again. | The first save writes nothing: *"Noch nicht gespeichert: Ein bestätigter Plan verliert die Wochenstunden dieses Moduls. Sie, ihre Eltern und Coachs erhalten eine Mitteilung. Vergangene Epochen bleiben, wie sie waren."* with the required *Begründung*, and the button reads *Trotzdem speichern*. With the reason it is saved and audited; Nora's plan stays confirmed and counts 2 WS less, and she is told *"«Holzwerkstatt II» zählt in Epoche 2 keine Wochenstunden mehr (bisher 2 WS). Der bestätigte Plan bleibt gültig."*; the teacher gets no notice about his own change. The offering of Epoch 1 stays a *Treffpunkt* with 2 WS. A module marked *Zählt nicht in der Auswertung* is in no total: its change needs no reason and tells nobody *(Go)*. |
| `UJ-14.E37` | `UP-04` has the form of *Tanzen* open and chose the *Art* *Kochen*; meanwhile the school admin renames it to *Küche*. He changes the description and saves. | Next to the field *Art*: *"Nicht gespeichert: Die Art «Kochen» gibt es für diese Modulform nicht mehr. Wähle eine andere; alles andere bleibt, wie du es eingegeben hast."* The list now offers *Küche*, the description is still the one he typed, and with *Küche* it is saved. |
| `UJ-14.E38` | In the autumn holidays (`2026-10-12`) `UP-04`'s *Holzwerkstatt III*, held in Epoch 1 without a fixed time, has become an *Angebot*; he clicks *Aus Epoche 1 übernehmen* on its card and then *Mit anderer Zeit anbieten*. | *"Nicht übernommen: «Holzwerkstatt III» hatte in Epoche 1 keine feste Zeit, und die Modulform «Angebot» braucht eine. Wähle «Mit anderer Zeit anbieten» und gib ihm eine Zeit."*; no draft is made. The form of the other way is filled in from Epoch 1 without *Ohne feste Zeit*; with Mon W1 he saves the draft for Epoch 3, the next one that takes offerings. Nobody is notified. |
| `UJ-14.E39` | *(Go)* The owner of a module takes over an offering with three children; her teacher, the coach, a named person, the school admin and another teacher read the list, and others change it; the module needs an agreement when she releases it; then no level allows a copy, and the call asks for the enrolments all the same. | Whoever may sees the three children, another teacher nobody, and her change is refused. The release waits with `TAKEN_ALONG` and names the children and what is missing; with a reason all three are enrolled. In the end nobody comes along. |
