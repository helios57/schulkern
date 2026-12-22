# User Journey `UJ-02`: Weekly Half-Day Schedule Change, One Student's Epoch from Plan to Report

- **Actors:** `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-03` (OS Student Nora), `UP-04` (Teacher/Coach Lukas), `UP-09` (School Admin), `UP-14` (Anna & Daniel Graf)
- **Requirements:** `REQ-CUST-ACAD-001`–`REQ-CUST-ACAD-005`, `REQ-CUST-ACAD-007`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`–`REQ-CUST-ACAD-014`, `REQ-CUST-ACAD-016`–`REQ-CUST-ACAD-019`, `REQ-CUST-ACAD-051`, `REQ-CUST-ACAD-052`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-001`, `REQ-TECH-DB-002`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-013`
- **Features:** `epochs`: S2, S3, S5, S7–S12, S15, S16, E3, E4, E6, E7, E9–E13, E15 (Nora's Epoch 2 from plan to report; every variation, role flow and screen detail is in `UJ-14`–`UJ-17`). `schedules`: S1, S4, S13, S14, E1, E2, E5, E14. `learning` + `health`: S6, E8. `learning` with `epochs`: S17, S18. `learning` without `epochs`: E16. `learning` (with or without `epochs`): E17, E18. `schedules` with `epochs`: E19. Calendar entries are asserted only in `UJ-04.S4` (`comm`).
- **Preconditions:**
  1. Leo (Primary 3, class teacher and coach `UP-04`) enrolled `[2026-08-17, 2027-07-31)`, 6 half-days (`Mon AM, Tue AM/PM, Wed AM, Thu AM/PM`). Mael (Primary 4): two households (`UP-02`).
  2. Nora (`UP-03`, OS 8), 8 half-days, coach `UP-04`, target band 22–24 WS (weekly hours); attended and completed *Holzwerkstatt I* in Epoch 1.
  3. Time windows (school setting): Mon, Tue, Thu `W1 08:30–09:30`, `W2 09:45–10:45`, `W3 11:00–12:00`, `W4 13:30–14:30`, `W5 14:45–15:45`; Wed, Fri `W1 08:45–09:45`, `W2 10:00–11:00`, then the fixed block *Coaching* `11:00–11:45` (`UJ-17.S24`).
  4. School year 2026/27 has 5 epochs. Epoch 2 `[2026-10-26, 2026-12-19)`, closing week 14.–18.12.2026, enrolment window `2026-09-28`–`2026-10-09 18:00` open; draw seed `20261009` (`epochs.draw_seed`, set by the fixture).
  5. Teacher `UP-04` has created the module *Holzwerkstatt II* (title, subject *Werken*, kind, 2 WS, description; generated code `WER-002`; rule *"Holzwerkstatt I besucht"*) and released its offering (Tue W4–W5, max 12). The other released offerings of Epoch 2 include *Robotik-Labor* (Tue W4, 1 WS, max 8, rule *"ab OS 8"*, teacher Simon Hunziker), *Töpfern* (Tue W4, 1 WS, min 6, no maximum, teacher Ruth Ammann), *Geografie: Alpen* in groups G1 (Tue W2) and G2 (Tue W3), *Deutsch: Rechtschreibung* (Fri W1, 1.5 WS, teacher Petra Lang), study time *Lernzeit* (every window, no WS).
  6. For S17 and E16: Leo has two confirmed Epoch 2 enrolments: *Werken* (`UP-04`, Thu W4, enrolled on his behalf as in `UJ-16.S5`) and *Zeichnen* (Ruth Ammann, Wed W1, subject *Gestalten*, `GST`; no clash with *Werken*). Both are completed by the end of Epoch 2: the *Werken* completion sheet carries Lukas's comment *«Sauber gearbeitet.»*, the *Zeichnen* sheet has an empty comment.
- **Phone (390 px):** S2, S3, S7, S8, S10, S12 also run in the phone project (boards `Planner`, `SelfModule`, `SelfModuleReview`, `TeacherModule`, `Completions`, `Reports`, `MyWeek`).

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Fixture: Nora's Epoch 2 Picks

The same plan is used by `UJ-13`, `UJ-15` and `UJ-16`. Kinds: *T* = *Treffpunkt* (`GUIDED`), *TA* = *Treffpunkt mit Aufträgen* (`GUIDED_TASKS`).

| Offering | Subject | Kind | Window | WS | Teacher | Places |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| *Lernzeit* | – | *Lernzeit* | Mon W1 | – | Lukas Meier | – |
| *Geschichte: Entdeckungen* | Geschichte | TA | Mon W2 | 1.5 | Petra Lang | – |
| *Englisch A2* | Englisch | TA | Mon W3 | 1.5 | Daniel Ryser | – |
| *Mathematik: Prozentrechnen* | Mathematik | TA | Mon W4 | 1.5 | Lukas Meier | – |
| *Französisch B1* | Französisch | T | Tue W1 | 1.5 | Daniel Ryser | – |
| *Geografie: Alpen · G1* | Geografie | TA | Tue W2 | 1.5 | Petra Lang | – |
| *Holzwerkstatt II* | Werken | T | Tue W4–W5 | 2 | Lukas Meier | 6–12 |
| *Deutsch: Erzählen* | Deutsch | TA | Wed W1 | 1.5 | Petra Lang | – |
| *Chor* | Musik | T | Wed W2 | 1 | Miriam Hofer | – |
| *Naturlehre: Wasser · G1* | Naturlehre | TA | Thu W1 | 1.5 | Simon Hunziker | – |
| *Geometrie: Dreiecke* | Mathematik | T | Thu W2 | 1 | Lukas Meier | – |
| *Theater* | Theater | T | Thu W4–W5 | 2 | Daniel Ryser | – |
| *Deutsch: Rechtschreibung* | Deutsch | TA | Fri W1 | 1.5 | Petra Lang | – |
| *Klassenrat* | (none) | T | Fri W2 | 1 | Lukas Meier | – |

13 modules, `19 WS` (*Lernzeit* counts as neither); free windows Mon W5, Tue W3, Thu W3. With the self module *Solar-Wetterstation* (`1.5 WS`, no fixed time): 14 modules, `20.5 WS`.

## Scenarios

### `UJ-02.S1` — Half-Day Change, Preview & Atomic `daterange` Split
1. **Action:** `UP-01` requests 7 half-days for Leo (adding `Fri AM`) from `2026-10-19`; `UP-09` approves.
2. **Expected:** Preview shows the tuition delta and needed bus/meal changes (each only if that feature is on). The request appears live for `UP-09`. Approval ends the old schedule on `2026-10-19` and starts the new one that day, no gap or overlap; `UP-01` sees `APPROVED` and the new schedule live, for Leo and unchanged for Nora.

### `UJ-02.S2` — Epoch Plan in the Week Planner and the Search List
1. **Action:** `UP-03` picks 13 offerings for Epoch 2, one per window. In the search list (*Module suchen*) she types *"chor"* and enrols in *Chor* (Wed W2). The others she picks in the week planner: *Geschichte: Entdeckungen* (Mon W2), *Englisch A2* (Mon W3), *Mathematik: Prozentrechnen* (Mon W4), *Französisch B1* (Tue W1), *Geografie: Alpen G1* (Tue W2), *Holzwerkstatt II* (Tue W4–W5), *Deutsch: Erzählen* (Wed W1), *Naturlehre: Wasser G1* (Thu W1), *Geometrie: Dreiecke* (Thu W2), *Theater* (Thu W4–W5), *Deutsch: Rechtschreibung* (Fri W1), *Klassenrat* (Fri W2), plus *Lernzeit* (Mon W1), and clicks *Plan einreichen* (screens: `Planner`, `Browse`, `CoachPlans`).
2. **Expected:** *Chor* appears in the planner at Wed W2 at once (same plan). No pick carries a warning (she attended *Holzwerkstatt I*). Offerings without a maximum are `CONFIRMED` at once; *Holzwerkstatt II* is `REQUESTED` (*Platz angefragt*). The meter shows `19 WS`, 13 modules (*Lernzeit* counts as neither) against 22–24: *"Noch 3 WS bis zu deinem Ziel."* (a hint, not a stop). The plan is `SUBMITTED` (*Eingereicht*) and appears live on `UP-04`'s coachee list; `UP-01` sees it read-only.

### `UJ-02.S3` — *Selbstmodul* Proposal, Revision & Coach Approval
1. **Action:** `UP-03` proposes the self module *Solar-Wetterstation* (goals, commitments, `1.5 WS`, *Ohne feste Zeit*). Coach `UP-04` clicks *Zurückweisen zur Überarbeitung* with a comment; Nora revises the commitments and resubmits; `UP-04` clicks *Annehmen* (screens: `SelfModule`, `SelfModuleReview`, `Planner`, `TeacherWeek`).
2. **Expected:** Each state (`PROPOSED`, `REVISION_REQUESTED`, `APPROVED`) and the coach's comment appear live on the other side; Nora and `UP-01` get a notice for each decision of the coach, and `UP-04` one for the proposal and one for the resubmission; his *Start* lists the proposal under *Zu erledigen* (live +1 for each). The review page shows the effect (*Plan heute 19 WS · mit dem Selbstmodul 20,5 WS*), with the notes *"Ziel 22–24 WS: mit dem Selbstmodul noch 1,5 WS darunter."* and *"Das Minimum (16 WS) ist erfüllt."* Until approval the plan stays at 19 WS. The approved self module is part of Nora's plan (14 modules, `20.5 WS`, *"Noch 1,5 WS bis zu deinem Ziel."*) and is listed under *Ohne feste Zeit*.

### `UJ-02.S4` — Schedule Change Rejected with a Reason
1. **Action:** `UP-09` rejects `UP-01`'s request to drop Leo's `Thu PM` (*"mandatory core half-day for Grade 3"*).
2. **Expected:** `UP-01` sees `REJECTED` with the reason live; Leo's schedule is unchanged.

### `UJ-02.S5` — No Confirmed Plan at Window Close
1. **Action:** At window close (Fri `2026-10-09`, 18:00) two plans are submitted (Nora Keller and Jonas Flury, coachees of `UP-04`) and the other 53 students have none; Luca Bianchi has an account and a guardian, Carla Bianchi, who has none yet; Ben Aeschlimann and Lia Bachmann have none (their guardians act for them). `UP-09` double-clicks *Erinnerung an 52 ohne Plan* (the button counts the students a reminder reaches: one of the 53 has no account and no guardian with one; it is disabled for an epoch that is over or whose window has not opened, and for nobody to reach) (screens: `Enrolments`, `CoachPlans`).
2. **Expected:** The reminder goes out once. Each of the 53 appears on their coach's list (*Ohne Plan*; Lukas Meier's list reads *2 eingereicht*, *8 ohne Plan*). Luca Bianchi and the guardians of Ben Aeschlimann and Lia Bachmann each get one neutral reminder email (topic *Erinnerung zum Epochenplan*, no child, no module named) and a notice (*"Dein Plan für Epoche 2 fehlt noch oder ist ein Entwurf. …"*); for the two submitted plans Lukas Meier gets one notice that plans wait for confirmation (*"Pläne für Epoche 2 warten auf deine Bestätigung: 2."*), and Nora and Jonas get nothing. One of the 53 has no account and no guardian with one, so nobody can be told about her and she is neither counted by the button nor reminded. The overview notes when the reminder was sent (*"Neutrale Erinnerung an 52 Lernende gesendet, 09.10.2026, 18:00. Coaches mit eingereichten Plänen informiert: 1."*). After sending, the button stays off until the figures change on the open page; a later click with a new key, at least 10 minutes after the last reminder, sends again (within 10 minutes the server refuses it with `recently_sent` and nothing is sent; Go test), and the overview shows the newest reminder's time. Carla Bianchi gets nothing (no account yet), and a guardian who is information only gets nothing (Go test). Nothing is assigned automatically: their plans are unchanged.

### `UJ-02.S6` — *Lernbericht* Release & Support Plan
1. **Action:** `UP-04` drafts Leo's *Lernbericht* from the template, a co-teacher comments, `UP-04` releases it.
2. **Expected:** Immutable A4 PDF (`sha256`) in `UP-01`'s documents; Mael's report reaches both Reto and Sandra; likewise info-only father `UP-14` with Lina's report. Leo's support plan (speech therapy `Wed 10:00–10:45`) is visible only to `UP-04` and `UP-01`, each read logged via `audit.append`; with `comm` on, the calendar shows *Therapie* only.

### `UJ-02.S17` — *Jahresbericht* with the Teachers' Comments
1. **Action:** On `2027-07-02` (`clock.Clock`; `learning` with `epochs`) `UP-04` writes Leo's *Jahresbericht* in the four fixed sections (*Lernen und Arbeiten*: *"Leo arbeitet im Werkraum konzentriert."*) and releases it. Every level evaluates with *Abschlussblatt* (no setting of `UJ-17.S89`). Leo's Epoch 3 held *Singen* (marked *zählt nicht*, `UJ-14.S22`; its sheet has the comment *«Singt mit Freude.»*, Miriam Hofer) and *Werken II*, which he withdrew from after Epoch 3 had started.
2. **Expected:** A second immutable A4 PDF (`sha256`) in `UP-01`'s documents with the coach's four sections and the generated section *Rückmeldungen aus den Angeboten*, which lists under *Epoche 2 · Werken* the comment *«Sauber gearbeitet.»* (Lukas Meier) and nothing for *Zeichnen*, whose sheet has an empty comment (only non-empty comments are listed), and under *Epoche 3 · Singen* the comment *«Singt mit Freude.»* (a module that does not count is included); the withdrawn *Werken II* is not listed.

### `UJ-02.S18` — *Jahresbericht* with the Year Summaries of the *Mittelstufe*
1. **Action:** On `2027-07-02` (`clock.Clock`; `learning` with `epochs`), with the evaluations of `UJ-17.S89`, Miriam Hofer writes the *Jahresbericht* of Lea Studer (*Mittelstufe*, the year summary of `UJ-16.S54`) and of Ben Aeschlimann (*Unterstufe*, the feedback of `UJ-16.E43`) in the four fixed sections and releases both.
2. **Expected:** Lea's immutable PDF holds, directly under the coach's four sections, *Rückmeldungen aus den Angeboten* with *Theater Mittelstufe* and the year summary as Miriam Hofer changed it (*"… grossen Mut …"*), and neither comments of completion sheets nor the epoch feedback. Ben's PDF holds the coach's four sections and no such section (his level has *Rückmeldung* only).

### `UJ-02.S7` — Module Completion at Epoch End
1. **Action:** In the closing week (`2026-12-16`) `UP-04` opens *Abschluss* of *Holzwerkstatt II* and enters for Nora *Abgeschlossen*, tests `85 %`, assignments `90 %` and a comment. All other completions of Nora's Epoch 2 are already recorded: *Deutsch: Rechtschreibung* `NOT_COMPLETED`, the rest and the self module `COMPLETED` (screens: `TeacherModule`, `Completions`).
2. **Expected:** Each value is saved as he enters it (*Gespeichert*), without a save button. Nora sees the completion live in *Meine Abschlüsse* (`UP-01` in *Noras Modulabschlüsse*) with percentages and comment. This entry completes her epoch, so Nora gets the one notice *"Die Abschlüsse der Epoche 2 sind eingetragen."* (`UP-04`, who made it and is her coach, is not told); `UP-01` gets no notice yet (the parents are told through *Eltern benachrichtigen*, `UJ-16.S55`). The tile *Epoche 2* reads *"19 von 20,5 WS abgeschlossen · 13 von 14 Modulen abgeschlossen"*.

### `UJ-02.S8` — Epoch Report on Screen
1. **Action:** On `2026-12-19`, after the closing week (completions as in `UJ-02.S7`), `UP-03` opens *Auswertung* for Epoch 2 (screens: `Reports`).
2. **Expected:** Epoch 2, class OS 8, coach Lukas Meier and the band 22–24 WS; `20.5 WS` enrolled, `19 WS` completed, 13 of 14 modules completed (*Lernzeit* is listed without WS and not counted). Every module has subject, kind, WS, status, percentages and comment: *Holzwerkstatt II* `COMPLETED` with `85 %` / `90 %`, *Deutsch: Rechtschreibung* `NOT_COMPLETED` with the teacher's comment; the self module *Solar-Wetterstation* in its own section. The summary by subject shows the `1.5 WS` not completed under *Deutsch*. The report is not marked *vorläufig*; the target tile reads *Unter dem Ziel* (19 of 22).

### `UJ-02.S9` — The Draw Runs by Itself at Window Close
1. **Action:** Eleven students of OS 8 and 9 requested *Robotik-Labor* (max 8). The window closes on `2026-10-09 18:00` (`clock.Clock`); nobody starts anything (screens: `Enrolments`, `OfferingDetail`).
2. **Expected:** The draw runs as a job at window close. *Robotik-Labor* confirms the first 8 in the order `sha256(seed ‖ offering_id ‖ student_id)`; the other 3 are `WAITLISTED` in that order. The overview reads *"8 Plätze vergeben · 3 auf der Warteliste"*; the offering page shows the time of the draw; one audit row (*Ziehung*, offering, counts). There is no action to start, preview or repeat a draw.

### `UJ-02.S10` — The Coach Confirms the Plan; *My Week*
1. **Action:** After the draw `UP-04` opens Nora's submitted plan, writes a note to her and clicks *Plan bestätigen* (screens: `CoachPlans`, `MyWeek`).
2. **Expected:** Nora's plan is `CONFIRMED` (*Bestätigt von Lukas Meier*); she sees the note. *Meine Woche* shows her timetable by time window live for Nora and `UP-01`, *Holzwerkstatt II* spanning Tue W4–W5; both get the neutral email *Plan bestätigt*. `UP-04`'s participant list for *Holzwerkstatt II* shows 11.

### `UJ-02.S11` — Epoch Report as PDF for the Student and the Guardian
1. **Action:** `UP-03` clicks *Als PDF exportieren* on her Epoch 2 report; `UP-01` (language `fr-CH`) opens Nora's report with the child switcher and does the same (screens: `Reports`, `ReportPdf`).
2. **Expected:** Each download is a server PDF, A4 portrait, one page, with the school logo and theme colour; its figures, module rows and the coach's remark equal the screen (text extracted in the test). Nora's is German, `UP-01`'s French. No PDF is stored on the server *(Go)*.

### `UJ-02.S12` — Year Report and Its PDF
1. **Action:** After Epoch 5 has ended (`clock.Clock`), `UP-03` switches *Auswertung* to *Schuljahr* and exports the PDF (screens: `Reports`, `ReportYearPdf`).
2. **Expected:** The five epochs with WS enrolled, WS completed and number of modules (Epoch 2: `20.5` / `19` / 14); year totals that equal the sums of the epochs (there are no semesters); WS completed by subject. The module list is grouped by epoch: each module with its name, subject and its WS in exactly one of the columns *abgeschlossen*, *mit Upgrade*, *besucht* and *nicht abgeschlossen* (Epoch 2: *Deutsch: Rechtschreibung* `1.5` under *nicht abgeschlossen*, the other modules and the self module under *abgeschlossen*, *Lernzeit* named under the epoch as *Nicht gezählt*, without WS); under each epoch the percentage of WS completed (Epoch 2: *93 %*, `19` of `20.5`), and at the end the same percentage for the whole year. The PDF (A4 portrait, two pages, page numbers) shows the same figures.

### `UJ-02.S13` — Shared Custody: Both Households See the Schedule
1. **Action:** Reto requests an extra half-day (`Wed PM`) for Mael.
2. **Expected:** Sandra, in the other household, sees Mael's schedule and the pending request live, exactly as Reto does.

### `UJ-02.S14` — Withdrawing a Pending Schedule Request
1. **Action:** `UP-01` withdraws her request to add `Wed PM` for Leo before `UP-09` reviews it.
2. **Expected:** `WITHDRAWN` shows live for both; the request leaves `UP-09`'s queue; the schedule is unchanged.

### `UJ-02.S15` — A Limited Offering with Enough Places Needs No Lottery
1. **Action:** *Holzwerkstatt II* has 11 requests for 12 places when the window closes (`clock.Clock`) (screens: `Enrolments`, `TeacherModule`).
2. **Expected:** All 11 are `CONFIRMED` at window close (*Reicht für alle*), without a lottery order; `UP-04`'s participant list shows *"11 von 12"*. The twelfth place stays free and goes to the next accepted enrolment (`UJ-02.E6`).

### `UJ-02.S16` — Waitlisted Students Move to Their Alternative; Everyone Learns the Result
1. **Action:** The 3 students waitlisted in `UJ-02.S9` each named the alternative *Töpfern* (no maximum). Olivia Nyffeler, one of them, and Valentin Sigrist, one of the 8 confirmed, have their planner open (screens: `Planner`, `Notifications`, `OfferingDetail`).
2. **Expected:** In the transaction of the draw the 3 are enrolled in *Töpfern* (`CONFIRMED`, marked *durch die Ziehung in Töpfern*) and stay on the waitlist of *Robotik-Labor* in lottery order. On the offering page of *Robotik-Labor* each of the 3 is marked *Ersatz: Töpfern* and the status line reads *"8 bestätigt, 3 in den Ersatz Töpfern verschoben. Alle sind informiert."*; a waitlisted student who is moved nowhere is marked *Warteliste · an Coach* (`UJ-17.E17`). Live in Tue W4, Olivia sees *Töpfern* with *Warteliste Robotik-Labor* and Valentin *Robotik-Labor · Bestätigt*. Each of the 11 students and their guardians gets a notice with the result and the neutral email; no coach is told, because nobody is left without a place (`UJ-17.E17`). Nothing else is assigned.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-02.E1` | `UP-01` requests 4 half-days; `UP-09` reviews. | Warning *"below the 5 half-day minimum"*, submit still possible. `UP-09` approves with reason *"medical, until Easter"*: badge + audit row. Without a reason the database rejects it. `UP-12` trying the same override gets `PERMISSION_DENIED`; the request stays pending. |
| `UJ-02.E2` | Schedule `[2027-06-01, 2027-08-15)` runs past the enrollment end (`2027-07-31`). | Rejected (integrity); the UI offers to extend the enrollment. |
| `UJ-02.E3` | `UP-04` adds to *Holzwerkstatt II* the rule *"Holzwerkstatt III besucht"* while *Holzwerkstatt III* requires *Holzwerkstatt II* (2 hops); then the same through a third module (3 hops) (screens: `ModuleEdit`). | Not saved (integrity): the rule is marked with a text naming the circle, *Für Epoche anbieten* is unavailable until the rule is removed; the raw RPC answers `FAILED_PRECONDITION`. |
| `UJ-02.E4` | Yara Sommer (OS 8, coach Petra Lang), who has not attended *Holzwerkstatt I*, sees *"Regel nicht erfüllt"* on *Holzwerkstatt II*, clicks *Trotzdem einschreiben* with the note *"habe zu Hause eine Werkbank"*. `UP-04` accepts as the offering's teacher with the comment *"Einführung in Woche 1"* (screens: `OfferingInfo`, `TeacherModule`). | Saved as `PENDING` (*Wartet auf Entscheid*) with `RULE_PREREQUISITE`; it counts as open WS in her plan, holds no place and appears live for `UP-04` (with her note) and on Petra Lang's coach list. Accepted: `REQUESTED` (the offering has a maximum, the draw is ahead), badge with decider and comment. Yara and her guardians see the outcome live and get a neutral email; one audit row. |
| `UJ-02.E5` | Two admins approve conflicting requests for one student at once. | Serialized; the second gets a conflict and reloads. |
| `UJ-02.E6` | Nora adds *Handarbeit* (Tue W3, max 10, 8 confirmed) 1 minute after the enrolment window closed (`clock.Clock`); `UP-04` accepts as her coach (screens: `OfferingInfo`, `CoachPlans`, `MyWeek`). | Warning *"Einschreibefenster geschlossen"* before the tap; saved as `PENDING` (`WINDOW_CLOSED`), listed for `UP-04` and the offering's teacher, shown in *Meine Woche* as *wartet auf Entscheid*. Accepted: `CONFIRMED` because a place is free; 9 of 10; Nora and `UP-01` get the notice, and the teacher of *Handarbeit* sees her on the list live. |
| `UJ-02.E7` | `REQ-CUST-ACAD-017` (`COULD`): `UP-04` releases an offering in room *Zimmer 5* at Tue W4, where *Robotik-Labor* already is (screens: `OfferingEdit`). | Warning *"Der Raum «Zimmer 5» ist dann durch «Robotik-Labor» belegt."*; he picks another room, or releases with a reason (badge, audit row); saving as a draft always works. |
| `UJ-02.E8` | Kitchen (`UP-05`) or finance (`UP-08`) requests Leo's support plan. | `PERMISSION_DENIED`, logged via `audit.append`. |
| `UJ-02.E9` | `UP-04` records a completion for *Robotik-Labor* (not his offering) via raw RPC (screens: `Modules`). | `PERMISSION_DENIED`; *Robotik-Labor* has no *Teilnehmende* or *Abschluss* entry in his *Meine Module*. |
| `UJ-02.E10` | Simon Hunziker (teacher of *Robotik-Labor*, not Nora's coach) and the student Jonas Flury request Nora's epoch report and its PDF. | Simon Hunziker gets both, read-only: every teacher reads every student's report ([ADR-27](../DECISIONS.md)); Jonas gets `PERMISSION_DENIED` for the report and for the PDF route. |
| `UJ-02.E11` | The draw of `UJ-02.S9` runs on two clones of the same database, then on a third clone with another seed. | The first two give identical confirmed and waitlisted students, the same order and the same checksum (`result_sha256`): same input + seed = same result. With another seed the order differs. A student's position differs between two offerings of one epoch, because the order depends on the offering. |
| `UJ-02.E12` | Info-only father `UP-14` (Daniel) opens Lina's epoch report; `UP-09` opens it from Lina's person page and exports it for him on request (screens: `PersonDetail`, `Reports`). | `PERMISSION_DENIED` for the report and the PDF; no *Auswertung* entry in his view. `UP-09` reads Lina's report without a way to change it and downloads the PDF (one audit row) to hand it over. |
| `UJ-02.E13` | On `2026-12-16` (closing week), before the completion for *Deutsch: Rechtschreibung* is recorded, `UP-03` opens her Epoch 2 report and exports the PDF (screens: `Reports`, `ReportPdf`). | The report is marked *Vorläufig · Stand 16.12.2026* and lists the open completion (*Deutsch: Rechtschreibung*: *Offen*, not counted as completed). The export is not blocked: the PDF carries the same mark and list, and its figures equal the screen. When the teacher records the open completion later (`UJ-16.E6`), the open entry leaves the open report live. |
| `UJ-02.E15` | On `2026-12-19` `UP-03` opens *Auswertung* for Epoch 3 (plan confirmed, epoch not started) and for Epoch 5 (enrolment not yet open) (screens: `Reports`). | Epoch 3 is marked *Geplant* and shows the planned modules and WS without completions; Epoch 5 reads *Noch nicht geöffnet* with *Zum Epochenplan*. Neither offers the PDF export; no error. |
| `UJ-02.E14` | `UP-01` tries to withdraw a schedule request that `UP-09` has just approved. | Not possible (already decided): the UI shows `APPROVED` and offers a new change request; the schedule stays as approved. |
| `UJ-02.E16` | With `epochs` off (`learning` alone) `UP-04` writes and releases Leo's *Jahresbericht* as in `UJ-02.S17`. | The PDF holds the coach's four sections and no section *Rückmeldungen aus den Angeboten*; nothing else changes. |
| `UJ-02.E17` | Before `UJ-02.S17`, `UP-09` renames the year-report section *Ausblick* to *Ausblick und Ziele* in the school settings and enters its title and guiding text in `fr-CH`, `it-CH` and `en` too (*Perspectives et objectifs*, *Prospettive e obiettivi*, *Outlook and goals*); `UP-04` opens Leo's *Jahresbericht*, then switches his language to `en`. | The settings hold the four sections with title and text in all four locales; Leo's report shows *Ausblick und Ziele* as its fourth section with the new text, and in `en` *Outlook and goals*; the other three sections are unchanged. |
| `UJ-02.E18` | `UP-04` pastes a text of 1501 characters into *Lernen und Arbeiten* of Leo's *Jahresbericht* and saves, then shortens it to 1500 characters and saves. | *"Höchstens 1500 Zeichen."*; the first save changes nothing, the second is saved. |
| `UJ-02.E19` | With `schedules` on (Phase 5), `UP-04` enrols Leo (half-days Mon AM, Tue AM/PM, Wed AM, Thu AM/PM) on his behalf in *Sport: Ballspiele* (Mon W4–W5) and confirms his plan. | The enrolment is saved; Leo's plan shows the warning *"Mo Nachmittag liegt ausserhalb von Leos Halbtagen."* and the plan is confirmed with the warning shown; nothing is blocked. |
