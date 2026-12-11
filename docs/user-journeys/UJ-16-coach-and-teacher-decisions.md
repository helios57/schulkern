# User Journey `UJ-16`: Coach and Teacher Decide, Confirm, Record Completions and Report

- **Actors:** `UP-04` (Teacher/Coach Lukas), `UP-03` (OS Student Nora), `UP-01` (Parent Mirjam), `UP-09` (School Admin), teachers Simon Hunziker and Petra Lang (synthetic colleagues)
- **Requirements:** `REQ-CUST-ACAD-008`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`, `REQ-CUST-ACAD-018`, `REQ-CUST-ACAD-019`, `REQ-CUST-ACAD-020`, `REQ-CUST-ACAD-023`, `REQ-CUST-ACAD-026`, `REQ-CUST-ACAD-031`, `REQ-CUST-ACAD-040`, `REQ-CUST-ACAD-041`, `REQ-CUST-COMM-005`, `REQ-CUST-COMM-009`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-009`, `REQ-TECH-SYS-011`, `REQ-TECH-SEC-009`
- **Features:** core + `epochs` for every step (Phase 2). The student's side of each decision is in `UJ-15`; the cycle from plan to report is `UJ-02`.
- **Preconditions:**
  1. School, time windows, Epoch 2 and offerings as in `UJ-02` and `UJ-15`; today is `2026-10-06` (`clock.Clock`) unless a step sets another date.
  2. `UP-04` coaches 10 students: eight OS students and Leo and Mael (Primary 3 and 4). Plans for Epoch 2: Nora Keller (OS 8, band 22–24, `SUBMITTED`, 19 WS), Jonas Flury (OS 9, band 16–18, `SUBMITTED`, 14.5 WS), Luca Bianchi (OS 8, no plan), Elin Bucher (OS 7), Finn Gerber (OS 8), Lara Wenger (OS 7), Mia Roth (OS 9), Tim Aebi (OS 7), Leo and Mael (all `CONFIRMED`).
  3. `UP-04` teaches six offerings in Epoch 2: *Lernzeit* (Mon W1), *Mathematik: Prozentrechnen* (Mon W4), *Holzwerkstatt II* (Tue W4–W5, max 12, 11 participants), *Geometrie: Dreiecke* (Thu W2), *Werken* (Thu W4, rule *"bis 6. Klasse"*, 9 participants), *Klassenrat* (Fri W2); the fixed block *Coaching* is on Wed and Fri `11:00–11:45`.
- **Phone (390 px):** S1–S4, S7, S9, S11, S15, S16, S30 and S31 also run in the phone project (boards `TeacherWeek`, `CoachPlans`, `TeacherModule`, `SelfModuleReview`, `CoachReports`); on the phone the coach list and the coachee's plan are two views with *Alle Coachees* to go back.

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios

### `UJ-16.S1` — The Teacher's Week and To-Dos
1. **Action:** `UP-04` opens *Start* (screens: `TeacherWeek`).
2. **Expected:** *"6 Angebote · 10 Coachees"*. *Zu erledigen* links to: plans to confirm (2: Nora Keller, Jonas Flury) and enrolments waiting for a decision (the open requests are `UJ-16.S24`, the completions to record `UJ-16.S11`). The timetable shows his offerings by time window with room and participant count, *Holzwerkstatt II* over two rows; *Meine Angebote* lists the six with time, room, WS and participants.

### `UJ-16.S2` — The Coach List and One Coachee's Plan
1. **Action:** `UP-04` opens *Coachees* and selects Nora Keller (screens: `CoachPlans`).
2. **Expected:** Header *"0 bestätigt · 2 eingereicht · 8 ohne Plan"* (ten coachees). Each coachee shows WS against the band and the plan state (open decisions appear as a chip when there are any, `UJ-15.S12`); Jonas Flury is marked *unter dem Minimum*. Nora's detail shows her week grid (requested places marked *angefragt*), *"19 WS · 13 Module"*, the hint *"19 Wochenstunden, 3 unter dem Ziel."* with her free windows, and the actions *Plan bestätigen*, *Zurückgeben* and *Für Nora einschreiben*. The list updates live when a coachee submits: after Elin Bucher submits the header reads *"3 eingereicht"* and *"7 ohne Plan"*.

### `UJ-16.S3` — Send a Plan Back with a Note
1. **Action:** `UP-04` writes the note *"Magst du am Dienstag um 11:00 noch Lernzeit nehmen?"* and clicks *Zurückgeben an Nora* (screens: `CoachPlans`, `Planner`).
2. **Expected:** The plan is `DRAFT` again, shown as *Zurückgegeben* in the coach list; Nora sees the note live in her planner and can change and resubmit; she and `UP-01` get the notice *Plan zurückgegeben* with the note; her enrolments are untouched.

### `UJ-16.S4` — Set a Coachee's Target Band
1. **Action:** `UP-04` switches Nora's *Ziel in Wochenstunden* from *22–24* to *16–18* (screens: `CoachPlans`, `Planner`).
2. **Expected:** Saved on her Epoch 2 plan; the hint becomes *"19 Wochenstunden: im Ziel 16–18."*; Nora's meter and hint follow live (*"Ziel erreicht."*); she and `UP-01` get a notice (*"Ziel: 22–24 → 16–18 WS"*, by Lukas Meier). The three choices are the school's bands (`UJ-17.S23`). Her Epoch 3 plan, created later, starts with *16–18*: a new plan copies the band of the student's latest plan (a student's first plan starts with the school's lowest band).

### `UJ-16.S5` — Enrol a Child on Their Behalf
1. **Action:** `UP-04` opens the plan of Leo (Primary 3, no login) and enrols him in *Werken* (Thu W4) (screens: `CoachPlans`, `Planner`, `MyWeek`).
2. **Expected:** `CONFIRMED`; Leo's confirmed plan stays `CONFIRMED` (a change by staff does not return it to a draft); the enrolment is marked *eingetragen von Lukas Meier*; `UP-01` sees it live in Leo's week and gets a notice (who enrolled him); one audit row (*Einschreibung im Namen*).

### `UJ-16.S6` — Build a Plan with a Coachee Who Has None
1. **Action:** In the coaching, `UP-04` selects Luca Bianchi (*Ohne Plan*), clicks *Für Luca einschreiben*, picks five offerings without a warning, submits the plan for him and confirms it in the coaching (screens: `CoachPlans`, `Planner`).
2. **Expected:** The empty state reads *"Luca hat noch nichts gewählt. Nichts wird automatisch zugeteilt."* Each enrolment is marked as entered by him. The plan is `CONFIRMED`; Luca sees it live and is told what was entered for him, that his coach submitted the plan for him and that it is confirmed; one audit row, *Plan im Namen eingereicht*. His mother is still only invited and has no account to be told on.

### `UJ-16.S7` — The Coach Rejects a Pending Enrolment
1. **Action:** OS 7 coachee Elin Bucher enrolled in *Robotik-Labor* (rule *"ab OS 8"*). After talking with her, `UP-04` opens her plan, writes *"nächstes Jahr"* and clicks *Zurückweisen* (screens: `CoachPlans`, `Browse`, `OfferingInfo`).
2. **Expected:** `REJECTED` with the comment; Tue W4 is free again in her plan and open WS drop. Elin sees *Zurückgewiesen* with *"Lukas Meier: «nächstes Jahr»"* live on the card and the offering page (*"Dein Plan ist unverändert."*, *Anderes Modul suchen*) and gets the notice and a neutral email without the comment; her mother, still only invited, has no account yet. The enrolment leaves Simon Hunziker's list.

### `UJ-16.S8` — The Teacher Accepts from *Meine Woche*
1. **Action:** Tim Aebi (OS 7) enrolled in *Werken* (rule *"bis 6. Klasse"*) with a note. `UP-04`, teacher of *Werken*, writes *"Hilft den Jüngeren"* in the card on his start page and clicks *Annehmen* (screens: `TeacherWeek`, `TeacherModule`).
2. **Expected:** The card shows the student, class, coach, the unmet rule and the note. Accepted: `CONFIRMED` at once (no maximum); Tim is the one participant on the list of *Werken* (*1 Teilnehmende*); the card reads *Angenommen* with the comment; Tim and his guardians see it live and get the notice with the comment.

### `UJ-16.S9` — Participant List and CSV
1. **Action:** `UP-04` opens *Teilnehmende* of *Holzwerkstatt II* and clicks *Liste als CSV*; meanwhile a student is confirmed (screens: `Modules`, `TeacherModule`).
2. **Expected:** Header *"Epoche 2 · Di 13:30–15:45 · Werkraum · 2 WS"* and *"11 von 12"*; the list shows name, class, coach and place state and grows live. The CSV has one row per participant with the student's `external_id`, name, class, coach, the module code `WER-002` and the state; UTF-8.

### `UJ-16.S10` — Participant List as A4 PDF
1. **Action:** `UP-04` clicks *Liste als PDF* for *Holzwerkstatt II* (screens: `TeacherModule`).
2. **Expected:** A server PDF, A4 portrait, one page: school logo and theme colour, offering, epoch, time, room, teacher, print time, the 11 participants with class and coach, all columns complete (PNG check); in his language.

### `UJ-16.S11` — Record the Completions of an Offering
1. **Action:** In the closing week (`2026-12-15`) `UP-04` opens *Abschluss* of *Holzwerkstatt II* from the to-do *Abschlüsse eintragen* on his *Start*, marks 9 of 11 participants (8 *Abgeschlossen*, Jonas Flury *Nicht abgeschlossen* with a comment), leaves two open and clicks *Abschlüsse speichern* (screens: `TeacherWeek`, `TeacherModule`, `Completions`).
2. **Expected:** *"9 von 11 eingetragen"*; saved ones are visible to those students and guardians live, and they and their coaches (he himself excepted) get a notice; the two open ones stay *Offen* and can be recorded later. Unsaved changes read *"Änderungen noch nicht gespeichert."* The to-do on his start page counts down when all are recorded.

### `UJ-16.S12` — *Not Completed* with a Comment
1. **Action:** Petra Lang records Nora as *Nicht abgeschlossen* in *Deutsch: Rechtschreibung* with tests `45 %`, assignments `60 %` and the comment *"Drei Aufträge fehlen."* (screens: `TeacherModule`, `Completions`).
2. **Expected:** Nora and `UP-01` see status, percentages and comment live and get a notice, as does her coach `UP-04`. The `1.5 WS` count as enrolled, not as completed; the Epoch 2 tile reads *"19 von 20,5 WS abgeschlossen"* once all others are recorded.

### `UJ-16.S13` — The Coach Records a Self Module's Completion
1. **Action:** In the closing week `UP-04` records Nora's self module *Solar-Wetterstation* as *Abgeschlossen* with a comment (screens: `SelfModuleReview`, `Completions`).
2. **Expected:** Shown as recorded by Lukas Meier; Nora and `UP-01` get a notice; listed in *Meine Abschlüsse* and in the self-module section of the epoch report with `1.5 WS` completed.

### `UJ-16.S14` — The Teacher's Calendar
1. **Action:** `UP-04` clicks *.ics herunterladen*, then *Kalender abonnieren* and *Link erneuern* (screens: `TeacherWeek`).
2. **Expected:** File and feed contain his six offerings and the fixed block *Coaching* for the weeks of Epoch 2, with title, time and room only (no participant names). After renewing, the old link answers `404`.

### `UJ-16.S15` — Coach Statistics for an Epoch
1. **Action:** On `2026-12-19` `UP-04` opens *Auswertungen* for Epoch 2 (screens: `CoachReports`).
2. **Expected:** One row per coachee: class, band, WS enrolled, WS completed, modules not completed and the state. Nora: `20,5` / `19` / 1 / *Unter dem Ziel* (band from 22). The tiles sum the group and name who is under the target. Nothing is marked *vorläufig*.

### `UJ-16.S16` — Open a Coachee's Report and Write the Remark
1. **Action:** `UP-04` taps Nora in the statistics, writes the remark *"Rechtschreibung in Epoche 3 nachholen"* and clicks *Bemerkung speichern*, then opens her report (screens: `CoachReports`, `Reports`).
2. **Expected:** The summary lists her modules not completed with the teacher's comment. The remark is saved (≤ 500 characters) and appears live in Nora's and `UP-01`'s epoch report with his name, and both get a notice; it is the only stored part of a report.

### `UJ-16.S17` — Group Overview as PDF
1. **Action:** `UP-04` clicks *Gruppenübersicht als PDF* for Epoch 2 (screens: `CoachReports`).
2. **Expected:** A server PDF, A4 portrait, one page with his 10 coachees and the same figures as the list; school logo and theme colour; his language.

### `UJ-16.S18` — All Coachees' Reports in One PDF
1. **Action:** `UP-04` clicks *Alle Berichte als PDF* for Epoch 2 (screens: `CoachReports`).
2. **Expected:** One PDF with 10 epoch reports, each starting on a new page and equal to that student's own report (figures, modules, remark).

### `UJ-16.S19` — Statistics for the School Year
1. **Action:** On `2026-12-19`, and again after Epoch 5 (`clock.Clock`), `UP-04` switches *Auswertungen* to *Schuljahr* and opens Nora (screens: `CoachReports`).
2. **Expected:** Per coachee the school-year sums of WS enrolled and completed and of modules not completed; Nora's detail shows WS per epoch. *Bericht als PDF* gives her year report (`UJ-02.S12`). On `2026-12-19` the view is marked *Vorläufig* and states which epochs are counted; after Epoch 5 the mark is gone.

### `UJ-16.S20` — The School Admin Opens Any Coach's Statistics
1. **Action:** `UP-09` opens the statistics of coach Petra Lang for Epoch 2 and exports the group overview (screens: `CoachReports`).
2. **Expected:** Same view and PDFs as the coach has, for the chosen coach; the remark can be read, and edited only by the coach or the school admin.

### `UJ-16.S21` — The Completion Sheet: Assessment Date, Pass Mark and Percentages
1. **Action:** In the closing week `UP-04` opens Nora's sheet in *Abschluss* of *Holzwerkstatt II*, enters *Lernkontrolle am* `15.12.2026`, tests `85 %`, assignments `90 %` and a comment, sets *Abgeschlossen* and saves (screens: `TeacherModule`, `Completions`).
2. **Expected:** *Verlangt* is pre-filled with the offering's pass mark `60 %` and can be changed for this student. Nora and `UP-01` open the same sheet read-only from *Meine Abschlüsse*: date, *"85 % von verlangten 60 %"*, assignments, comment. Every field except the status is optional. The pass mark is shown, not enforced: a status can be set against it without a warning.

### `UJ-16.S22` — A Second Attempt
1. **Action:** Jonas Flury reached `45 %` of `60 %` on `15.12.2026` (*Nicht abgeschlossen*, `UJ-16.S11`). `UP-04` enters the second attempt on `17.12.2026` with `70 %`, sets *Abgeschlossen* and saves (screens: `TeacherModule`, `Completions`, `Reports`).
2. **Expected:** The sheet keeps both attempts. Jonas' list and his epoch report show *Abgeschlossen (2. Versuch)*, and the `2 WS` count as completed. The status is `COMPLETED`; there is no state of its own. Jonas and his guardians get a notice (*"Nicht abgeschlossen → Abgeschlossen (2. Versuch)"*).

### `UJ-16.S23` — Rate the Learning Goals
1. **Action:** On Nora's sheet `UP-04` rates the three learning goals of *Holzwerkstatt II* (*sehr gut*, *gut*, *noch am Üben*) and saves (screens: `TeacherModule`, `Completions`).
2. **Expected:** One three-level choice per goal, in the module's order; a goal may stay unrated. Next to each of his ratings the sheet shows Nora's own rating from her self-reflection (`UJ-15.S27`); without one the column is empty. Nora and `UP-01` see the ratings on the sheet live. A module without learning goals shows no grid. The ratings are not part of the epoch or year report.

### `UJ-16.S24` — The Offering's Teacher Decides a Request for a Place over the Maximum
1. **Action:** After the draw *Holzwerkstatt II* is full (12 / 12). Coach Petra Lang asks to enrol Yara Sommer anyway (*An die Lehrperson senden*, reason *"Yara baut zu Hause schon"*). `UP-04`, its teacher, follows *1 offene Anfrage* under *Zu erledigen* on his *Start* to *Anfragen* in *Teilnehmende*, writes *"Eine Hobelbank ist noch frei"* and clicks *Annehmen* (screens: `CoachPlans`, `TeacherWeek`, `TeacherModule`).
2. **Expected:** Petra Lang gets the warning *"Das Angebot ist voll (12 / 12)."* and cannot override it herself; her request (`override_requests`, `CAPACITY`) appears live for `UP-04` (also as *1 offene Anfrage* under *Zu erledigen*) and in the office's *Anfragen*. Approved: Yara is `CONFIRMED` (*13 / 12*, *Ausnahme* chip), the request leaves both lists, Petra Lang gets a notice with the decision and the reason, Yara and her guardians the notice of an enrolment made by staff; one audit row. Declining needs a reason too and changes nothing.

### `UJ-16.S25` — A Decider Who Enrols on Behalf Accepts in the Same Step
1. **Action:** `UP-04` enrols his coachee Luca Bianchi (OS 8) in *Berufswahl* (rule *"Ab OS 9"*) on Luca's behalf (screens: `CoachPlans`, `Planner`).
2. **Expected:** The rule warning is shown before saving and a comment is offered. Because he may decide for his coachee, the enrolment is saved as accepted in one step (`CONFIRMED`, badge with the warning, decider and comment), never `PENDING`. Luca and his guardians are told who enrolled him; Petra Lang, the offering's teacher, sees him on her list live and gets a notice.

### `UJ-16.S26` — The Control Sheet of an Offering
1. **Action:** On `2026-10-26`, the first day of Epoch 2, `UP-04` opens *Teilnehmende* of *Holzwerkstatt II* and clicks *Kontrollblatt als PDF*; secretary `UP-12` downloads the same under *Teilnehmerlisten* in *Exporte* (screens: `TeacherModule`, `Exports`).
2. **Expected:** A server PDF, A4 portrait, two pages, school logo and theme colour, in his language: offering, group, epoch, time, room and teacher; the 11 participants as rows, repeated on page 2; per week of Epoch 2 a column group headed by its dates (page 1: `26.–30.10.` to `16.–20.11.`, page 2: `23.–27.11.` to `14.–18.12.`) with four empty boxes *Anwesend*, *Rechtzeitig*, *Aufträge erledigt*, *Einsatz*; all columns complete (PNG check). The secretary's file has the same content. Nothing about the sheet is stored or sent.

### `UJ-16.S27` — A Teacher's Students of the School Year
1. **Action:** On `2027-06-28` (`clock.Clock`, closing week of Epoch 5) `UP-04` opens *Meine Schülerinnen und Schüler im Schuljahr* in *Meine Module* and clicks *Liste als CSV*; then `UP-09` opens the same list for Petra Lang (screens: `Modules`).
2. **Expected:** One row per student with at least one enrolment in one of his offerings in 2026/27 (trials not counted), sorted by class and name, with class and coach and per epoch his modules with their status (*Abgeschlossen*, *Nicht abgeschlossen*, *Abgebrochen*, *Offen*); Nora's row lists *Holzwerkstatt II* in Epoch 2 as *Abgeschlossen*. The count reads *"n Schülerinnen und Schüler"*. The CSV has the same rows (student `external_id`, name, class, coach, epoch, module code, status); UTF-8. `UP-09` sees Petra Lang's students in the same form.

### `UJ-16.S28` — Individual Learning Goals for One Participant
1. **Action:** On `2026-12-07` `UP-04` opens Jonas Flury's sheet in *Abschluss* of *Holzwerkstatt II*, clicks *Individuelle Lernziele*, removes *"Ich kann eine Holzverbindung herstellen."*, rewords *"Ich kann genau messen und anreissen."* to *"Ich kann mit einer Schablone anreissen."* and saves; Jonas, who has rated all three goals, has his self-reflection for the module open (screens: `TeacherModule`, `SelfReflection`).
2. **Expected:** The editor starts with the module's three goals. Saved: Jonas' sheet and, live, his self-reflection show two goals marked *individuell*; his rating of the unchanged goal *"Ich kann sicher sägen und feilen."* is kept, the reworded goal is unrated with the hint *"Neue Lernziele: bitte neu einschätzen."* Jonas and his guardians get a notice (*"Lukas Meier hat deine Lernziele in «Holzwerkstatt II» angepasst."*); `UP-04`, also his coach, gets none. Nora's sheet keeps the module's three goals (the reset is `UJ-16.E18`).

### `UJ-16.S29` — The Coach's Week Overview as a PDF
1. **Action:** On `2026-10-12` (`clock.Clock`) `UP-04` opens *Coachees*, selects Epoch 2 and clicks *Wochenübersicht als PDF*; then `UP-09` downloads the same overview for Lukas (screens: `CoachPlans`).
2. **Expected:** One server PDF, A4 portrait, in the reader's language: a summary page with one row per coachee (10 rows: name, grade, plan state, WS total against the band, open decisions; Nora *Eingereicht · 20,5 WS · Ziel 22–24 · 1 offen*), then one page per coachee with the week plan as in `UJ-15.S31`; 11 pages; all columns complete (PNG check). The school admin's file is the same.

### `UJ-16.S30` — The Coach Looks at Every Epoch
1. **Action:** On `2026-10-12` (`clock.Clock`; Epoch 1 is over, Epoch 2 starts on `2026-10-26`) the office has moved Yara Sommer from Petra Lang to `UP-04`; Petra Lang had confirmed Yara's Epoch 1 plan (*Kochen* on Mon W2 and *Geografie: Alpen · G1* on Tue W2, set up by this step). `UP-04` opens *Coachees*, picks *Epoche 1* and selects Yara, then picks *Epoche 3* and selects Nora Keller, then picks *Epoche 2* and reloads the page (screens: `CoachPlans`).
2. **Expected:** The epoch choice lists every epoch of every school year the school has, past, current and future, the current school year first (the seed has only 2026/27; a plan of an earlier school year would show without actions, `REQ-CUST-ACAD-040`). *Epoche 1* reads *vorbei*; the list shows his eleven coachees with their Epoch 1 plan states, and Yara's detail shows her Epoch 1 week grid with *Kochen* and *Geografie: Alpen · G1*, *Bestätigt von Petra Lang*, and, as an epoch of the current school year, the coach's actions of a plan after its enrolment window (*Zurückgeben*, the target band, *Für Yara einschreiben*). In *Epoche 3*, which has not started, Nora reads *Noch kein Plan*. *Epoche 2* shows the plans as in `UJ-16.S2`, and after the reload the page still shows *Epoche 2*. Nobody is notified.

### `UJ-16.S31` — A Teacher Opens the Week Plan of a Student He Does Not Coach
1. **Action:** On `2026-10-06`, with Sofia Berisha (OS 9, coach Simon Hunziker; her Epoch 2 plan submitted) enrolled in *Holzwerkstatt II* by the setup, `UP-04` opens *Holzwerkstatt II*, *Teilnehmende*, and clicks *Wochenplan* in Sofia's row; then, on *Start*, he types *Ben* under *Wochenplan ansehen* and opens Ben Kaufmann (6. Klasse, coach Daniel Ryser; his Epoch 2 plan, set up by this step, is confirmed with *Chor* on Wed W2, taught by Miriam Hofer, and the approved self module *Modellflug* on Tue W3); meanwhile Simon Hunziker confirms Sofia's plan (screens: `TeacherModule`, `TeacherWeek`, `CoachPlans`).
2. **Expected:** Sofia's Epoch 2 plan opens read-only as her coach sees it: *Sofia Berisha · OS 8/9 · Coach Simon Hunziker*, the plan state, her workload against her band, the epoch choice, and her week grid with the fixed block *Coaching* and each choice with title, kind, time, room, teachers and state (*Holzwerkstatt II* *bestätigt*). There is no action: no *Plan bestätigen*, *Zurückgeben*, target band or *Für Sofia einschreiben*. The search lists *Ben Kaufmann · 5./6. Klasse* with name and class only. Ben's view reads *Ben Kaufmann · 5./6. Klasse · Coach Daniel Ryser* and *Bestätigt*, shows *Chor* on Wed W2 with Miriam Hofer as *bestätigt*, *Coaching* on Wed and Fri, and on Tue W3 the self module *Modellflug* with *11:00–12:00*. When Simon Hunziker confirms, Sofia's plan state changes live in `UP-04`'s view. Nobody is notified and no audit row is written.

### `UJ-16.S32` — A Teacher Reads Another Teacher's Offering and the Enrolment Overview
1. **Action:** On `2026-10-06` Petra Lang opens *Alle Module der Schule*, then *Holzwerkstatt II* (Lukas Meier's, 11 participants) and its *Teilnehmende*; then she opens *Einschreibungen* of Epoch 2 (screens: `Modules`, `TeacherModule`, `Enrolments`).
2. **Expected:** The participants of *Holzwerkstatt II* open read-only, as Lukas sees them (class, state, the pending decisions with the student's note), with *Wochenplan* per row (`UJ-16.S31`) and without *Annehmen*, *Zurückweisen* or any other action ([ADR-27](../DECISIONS.md), *Every teacher reads every student's school data*). *Einschreibungen* shows the office's overview of Epoch 2 (plan progress, limited offerings with requests and places, waitlists) read-only: no reminder, waitlist, move, over-the-maximum or cancel action. Nobody is notified.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-16.E1` | A teacher who neither teaches *Töpfern* nor coaches the student calls `DecideEnrolment` for the student's pending enrolment in *Töpfern*. | `PERMISSION_DENIED`; the enrolment is not in her lists. |
| `UJ-16.E2` | `UP-04` clicks *Zurückweisen* without a comment (screens: `CoachPlans`). | *"Zum Zurückweisen einen kurzen Kommentar eintragen …"*; the enrolment stays `PENDING`. |
| `UJ-16.E3` | After the draw, *Robotik-Labor* is full (1 of 1). `UP-04` accepts Nora's pending late enrolment in it as her coach (screens: `CoachPlans`, `OfferingDetail`). | `WAITLISTED` at the end of the waitlist (*nach der Ziehung dazugekommen*), not `CONFIRMED`; Nora sees *Warteliste* live and, like `UP-01`, gets the notice. |
| `UJ-16.E4` | Jonas Flury's submitted plan has `14.5 WS` (school minimum 16). `UP-04` clicks *Trotzdem bestätigen* without, then with the reason *"schriftliche Vereinbarung mit den Eltern"* (screens: `CoachPlans`). | Hint *"14,5 Wochenstunden, 1,5 unter dem Minimum der Schule (16 WS)."* Without a reason: *"Ohne Begründung bleibt der Plan eingereicht."* With it: `CONFIRMED` with the *Ausnahme* chip, one audit row (rule, reason); Jonas and his guardians get the notice *Plan bestätigt*. |
| `UJ-16.E5` | `UP-04` clicks *Zurückweisen zur Überarbeitung* on a self-module proposal without a comment (screens: `SelfModuleReview`). | *"Für eine Überarbeitung kurz notieren, was fehlt."*; the proposal stays `PROPOSED`. *Annehmen* works without a comment. |
| `UJ-16.E6` | On `2027-01-06`, after the closing week, `UP-04` records the two open completions of *Holzwerkstatt II* (screens: `TeacherModule`). | Warning *"Die Abschlusswoche ist vorbei."*; he saves with a reason (badge, audit row). Reports of that epoch lose their open entries live; the two students, their guardians and their coaches are told as in `UJ-16.S11`. |
| `UJ-16.E7` | `UP-04` enters `120` in *Tests %* (screens: `TeacherModule`). | Field error (0–100); the other rows are saved, this one not. |
| `UJ-16.E8` | `UP-04` requests the plan, report and statistics row of Yara Sommer (coach Petra Lang), the participant list, CSV and PDF of *Robotik-Labor* and the office's enrolment overview of Epoch 2; he tries to enrol Yara on her behalf. | He gets each read-only (every teacher reads every student's school data, [ADR-27](../DECISIONS.md)); the enrolment on Yara's behalf is `PERMISSION_DENIED` and saves nothing. Yara's pending enrolment in his own *Holzwerkstatt II* (`UJ-02.E4`) stays visible to him. |
| `UJ-16.E9` | `UP-04` saves a remark of 501 characters (screens: `CoachReports`). | Field error naming the limit of 500; the previous remark stays. |
| `UJ-16.E10` | `UP-04` confirms Nora's plan while her enrolment in *Mathematik: Gleichungen* is still `PENDING` (screens: `CoachPlans`, `MyWeek`). | Allowed: the plan is `CONFIRMED`; the pending enrolment stays listed for him and Simon Hunziker and shows in *Meine Woche* as *wartet auf Entscheid*. |
| `UJ-16.E11` | `UP-04` enters a second attempt dated `10.12.2026`, before the assessment of `15.12.2026`; then a second-attempt percent without a date (screens: `TeacherModule`). | Field errors (*"Der zweite Versuch liegt vor der Lernkontrolle."*, *"Datum des zweiten Versuchs fehlt."*); the other rows are saved, this one not. |
| `UJ-16.E12` | After `UJ-16.S23` `UP-04` rewords the second learning goal of *Holzwerkstatt II* and deletes the third (screens: `ModuleEdit`, `TeacherModule`, `Completions`). | Nora's saved sheet keeps the three goals as they were rated, with their ratings; sheets not yet recorded show the new goals. |
| `UJ-16.E13` | Petra Lang (not a teacher of it) requests the control sheet of *Holzwerkstatt II*; she and Jonas Flury request Nora's week-plan PDF of `UJ-15.S31`; Petra Lang requests Lukas' week overview of `UJ-16.S29`. | Petra Lang gets the three PDFs (every teacher reads them, [ADR-27](../DECISIONS.md)); Jonas gets `PERMISSION_DENIED` and no PDF. |
| `UJ-16.E14` | `UP-04` requests the school statistics of `UJ-17.S56` and Petra Lang's students of the year; secretary `UP-12` requests the school statistics. | `UP-04` gets both read-only (every teacher, [ADR-27](../DECISIONS.md)); the secretary gets `PERMISSION_DENIED`. |
| `UJ-16.E15` | Petra Lang (not a teacher of *Holzwerkstatt II*), Jonas Flury and his mother call `SetIndividualGoals` for Jonas' enrolment in *Holzwerkstatt II*; then `UP-04` calls it for Nora, whose completion is recorded (`UJ-16.S21`). | `PERMISSION_DENIED` for the three, and `FAILED_PRECONDITION` for Nora's recorded sheet (*"Der Abschluss ist eingetragen; das Blatt behält die bewerteten Ziele."*). No goals change and nobody is notified. |
| `UJ-16.E16` | In the editor of `UJ-16.S28` `UP-04` gives Jonas 16 goals, then 15 goals of which one has 201 characters, and saves each time (screens: `TeacherModule`). | *"Höchstens 15 Lernziele."*, then *"Höchstens 200 Zeichen."* at that line; nothing is saved, the input is kept and nobody is notified. |
| `UJ-16.E17` | After `UJ-16.S28`, with Nora's self-reflection rating *"Ich kann sicher sägen und feilen."* as *gut* and her completion not yet recorded, `UP-04` rewords the module goal *"Ich kann sicher sägen und feilen."* of *Holzwerkstatt II* to *"Ich kann sicher sägen."* in `ModuleEdit` (screens: `ModuleEdit`, `TeacherModule`, `SelfReflection`). | Jonas' sheet keeps his two individual goals unchanged, *"Ich kann sicher sägen und feilen."* among them; Nora's sheet and self-reflection show the reworded module goal, and her rating *gut* stays with it (`REQ-CUST-ACAD-020`; orchestrator choice). |
| `UJ-16.E18` | After `UJ-16.S28` the school admin `UP-09` opens Jonas' sheet and clicks *Auf Modulziele zurücksetzen* (screens: `TeacherModule`, `SelfReflection`). | Jonas' sheet and, live, his self-reflection show the module's three goals without *individuell*; his rating of *"Ich kann sicher sägen und feilen."* is kept, the two other goals are unrated. Jonas, his guardians and his coach `UP-04` get a notice. |
| `UJ-16.E19` | The setup enrols Yara Sommer, a coachee of Petra Lang, in *Holzwerkstatt II* through the office; `UP-04` sets individual goals for her; then Petra Lang calls `SetIndividualGoals` for Yara through the raw RPC (screens: `TeacherModule`). | Yara, her guardians and her coach Petra Lang get the notice (*"Lukas Meier hat Yaras Lernziele in «Holzwerkstatt II» angepasst."* for Petra Lang); Petra Lang's call is `PERMISSION_DENIED` (a coach does not set them) and changes nothing. |
| `UJ-16.E20` | Nora holds *Theater* (Thu W4–W5) and has proposed the self module *Kurzfilm* (2 WS) for Thu W4; `UP-04` opens the proposal and clicks *Annehmen* (screens: `SelfModuleReview`). | Before the decision the effect card warns *"Zeitfenster schon belegt: Theater (Do 13:30–15:45)"*; *Annehmen* works without a comment or a reason (`CLASH` is a warning, ADR-23): *Kurzfilm* is *Angenommen*, *Theater* stays in Nora's plan, the warning stays on the card, and Nora gets the notice *"Selbstmodul angenommen: Nora, «Kurzfilm»."* |
| `UJ-16.E21` | After `UJ-16.S30` Petra Lang, Yara's former coach, opens Yara's Epoch 1 plan through *Wochenplan ansehen* and calls `ReturnPlan` and `SetTargetBand` for it through the raw RPC; Simon Hunziker (never her coach) calls `ConfirmPlan` for it (screens: `CoachPlans`). | Petra Lang reads the plan as every teacher does, without actions (`REQ-CUST-ACAD-041`); `PERMISSION_DENIED` for the three calls: only the coach of today and the school admin act on a coachee's plan, also in a past epoch. The plan stays *Bestätigt von Petra Lang* with its band, and nobody is notified. |
| `UJ-16.E22` | After `UJ-16.S31` Sofia has a pending enrolment in *Kochen* (warning `CLASH`) with her note *"Ich koche gern."*, the self-module proposal *Gitarre* and the confirmed personal offering *Lesebegleitung* (Ruth Ammann, Fri W1, only for Sofia); `UP-04` opens her week plan again and calls `ConfirmPlan`, `ReturnPlan` and `Enrol` on her behalf through the raw RPC; Nora and `UP-01` request Sofia's week plan through the raw RPC (screens: `CoachPlans`). `UP-04` teaches neither *Kochen* nor *Handarbeit*; his `Enrol` asks for *Handarbeit* (Ruth Ammann, Tue W3). | The view shows *Kochen* as *wartet auf Entscheid* with her note and the proposal *Gitarre*, read-only, as her coach sees them, but nothing in Fri W1: the personal offering *Lesebegleitung* is neither on the screen nor in the response, nor in `UP-04`'s `GetWeekGrid` of Sofia's Epoch 2 week through the raw RPC. `PERMISSION_DENIED` for the three commands of `UP-04` (also the `Enrol` in *Handarbeit*, an offering he does not teach, for a student he does not coach) and for the requests of Nora and `UP-01`; Sofia has no enrolment in *Handarbeit*, nothing else changes and nobody is notified. |
| `UJ-16.E23` | After `UJ-16.S32`, with a pending enrolment (warning `CLASH`) of Elin Bucher (coach Lukas Meier) in *Holzwerkstatt II* set up by this step, Petra Lang calls through the raw RPC `DecideEnrolment` for it, `MoveEnrolment` of Nora from *Holzwerkstatt II*, `AddToWaitlist` for Jonas Flury and `SendPlanReminder` for Epoch 2 (screens: `TeacherModule`). | `PERMISSION_DENIED` for each: reading every offering gives no right to decide, move, add or remind. Nothing changes and nobody is notified. |
