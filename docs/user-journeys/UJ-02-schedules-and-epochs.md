# User Journey `UJ-02`: Weekly Half-Day Schedule Change, One Student's Epoch from Plan to Report

- **Actors:** `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-03` (OS Student Nora), `UP-04` (Teacher/Coach Lukas), `UP-09` (School Admin), `UP-14` (Anna & Daniel Graf)
- **Requirements:** `REQ-CUST-ACAD-001`–`REQ-CUST-ACAD-005`, `REQ-CUST-ACAD-007`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`–`REQ-CUST-ACAD-014`, `REQ-CUST-ACAD-016`–`REQ-CUST-ACAD-019`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-001`, `REQ-TECH-DB-002`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-013`
- **Features:** `epochs`: S2, S3, S5, S7–S12, E3, E4, E6, E7, E9–E13, E15 (Nora's Epoch 2 from plan to report; every variation, role flow and screen detail is in `UJ-14`–`UJ-17`). `schedules`: S1, S4, S13, S14, E1, E2, E5, E14. `learning` + `health`: S6, E8. Calendar entries are asserted only in `UJ-04.S4` (`comm`).
- **Preconditions:**
  1. Leo (Primary 3, class teacher and coach `UP-04`) enrolled `[2026-08-17, 2027-07-31)`, 6 half-days (`Mon AM, Tue AM/PM, Wed AM, Thu AM/PM`). Mael (Primary 4): two households (`UP-02`).
  2. Nora (`UP-03`, OS 8), 8 half-days, coach `UP-04`, target band 22–24 WS (weekly hours); attended and completed *Holzwerkstatt I* in Epoch 1.
  3. Time windows (school setting): Mon, Tue, Thu `W1 08:30–09:30`, `W2 09:45–10:45`, `W3 11:00–12:00`, `W4 13:30–14:30`, `W5 14:45–15:45`; Wed, Fri `W1 08:45–09:45`, `W2 10:00–11:00`, then coaching `11:00–11:45`.
  4. School year 2026/27 has 5 epochs. Epoch 2 `[2026-10-26, 2026-12-19)`, closing week 14.–18.12.2026, enrolment window `2026-09-28`–`2026-10-09 18:00` open; draw seed `20261009`.
  5. Teacher `UP-04` has created the module *Holzwerkstatt II* (title, subject, kind, 2 WS, description; generated code `HOLZ-2`; rule *"Holzwerkstatt I besucht"*) and released its offering (Tue W4–W5, max 12). The other released offerings of Epoch 2 include *Robotik-Labor* (Tue W4, 1 WS, max 8, rule *"ab OS 8"*, teacher Simon Hunziker), *Töpfern* (Tue W4, 1 WS, min 6, no maximum, teacher Ruth Ammann), *Geografie: Alpen* in groups G1 (Tue W2) and G2 (Tue W3), *Deutsch: Rechtschreibung* (Fri W1, 1.5 WS, teacher Petra Lang), study time *Lernzeit* (every window, no WS).
- **Phone (390 px):** S2, S3, S7, S8, S10 also run in the phone project (boards `Planner`, `SelfModule`, `SelfModuleReview`, `TeacherModule`, `Completions`, `Reports`, `MyWeek`).

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-02.S1` — Half-Day Change, Preview & Atomic `daterange` Split
1. **Action:** `UP-01` requests 7 half-days for Leo (adding `Fri AM`) from `2026-10-19`; `UP-09` approves.
2. **Expected:** Preview shows the tuition delta and needed bus/meal changes (each only if that feature is on). The request appears live for `UP-09`. Approval ends the old schedule on `2026-10-19` and starts the new one that day, no gap or overlap; `UP-01` sees `APPROVED` and the new schedule live, for Leo and unchanged for Nora.

### `UJ-02.S2` — Epoch Plan in the Week Planner and the Search List
1. **Action:** `UP-03` picks 13 offerings for Epoch 2, one per window. In the search list (*Module suchen*) she types *"chor"* and enrols in *Chor* (Wed W2). The others she picks in the week planner: *Geschichte: Entdeckungen* (Mon W2), *Englisch A2* (Mon W3), *Mathematik: Prozentrechnen* (Mon W4), *Französisch B1* (Tue W1), *Geografie: Alpen G1* (Tue W2), *Holzwerkstatt II* (Tue W4–W5), *Deutsch: Erzählen* (Wed W1), *Naturlehre: Wasser G1* (Thu W1), *Geometrie: Dreiecke* (Thu W2), *Theater* (Thu W4–W5), *Deutsch: Rechtschreibung* (Fri W1), *Klassenrat* (Fri W2), plus *Lernzeit* (Mon W1), and clicks *Plan einreichen* (screens: `Planner`, `Browse`, `CoachPlans`).
2. **Expected:** *Chor* appears in the planner at Wed W2 at once (same plan). No pick carries a warning (she attended *Holzwerkstatt I*). Offerings without a maximum are `CONFIRMED` at once; *Holzwerkstatt II* is `REQUESTED` (*Platz angefragt*). The meter shows `19 WS`, 13 modules (*Lernzeit* counts as neither) against 22–24: *"Noch 3 WS bis zu deinem Ziel."* (a hint, not a stop). The plan is `SUBMITTED` (*Eingereicht*) and appears live on `UP-04`'s coachee list; `UP-01` sees it read-only.

### `UJ-02.S3` — *Selbstmodul* Proposal, Revision & Coach Approval
1. **Action:** `UP-03` proposes the self module *Solar-Wetterstation* (goals, commitments, `1.5 WS`, *Ohne feste Zeit*). Coach `UP-04` clicks *Überarbeitung verlangen* with a comment; Nora revises the commitments and resubmits; `UP-04` clicks *Genehmigen* (screens: `SelfModule`, `SelfModuleReview`, `Planner`).
2. **Expected:** Each state (`PROPOSED`, `REVISION_REQUESTED`, `APPROVED`) and the coach's comment appear live on the other side; Nora and `UP-01` get a notice for each decision of the coach, and `UP-04` one for the proposal and one for the resubmission. The review page shows the effect (*Plan heute 19 WS · mit dem Selbstmodul 20,5 WS*). Until approval the plan stays at 19 WS. The approved self module is part of Nora's plan (14 modules, `20.5 WS`, *"Noch 1,5 WS bis zu deinem Ziel."*) and is listed under *Ohne feste Zeit*.

### `UJ-02.S4` — Schedule Change Rejected with a Reason
1. **Action:** `UP-09` rejects `UP-01`'s request to drop Leo's `Thu PM` (*"mandatory core half-day for Grade 3"*).
2. **Expected:** `UP-01` sees `REJECTED` with the reason live; Leo's schedule is unchanged.

### `UJ-02.S5` — No Confirmed Plan at Window Close
1. **Action:** At window close 4 OS students have no confirmed plan (3 without a plan, 1 only submitted). `UP-09` clicks *Erinnerung an … ohne Plan* (screens: `Enrolments`, `CoachPlans`).
2. **Expected:** Each of the 4 appears on their coach's list (*Ohne Plan* / *Eingereicht*); each gets one neutral reminder email (no child, no module named); the overview notes when the reminder was sent. Nothing is assigned automatically: their plans are unchanged.

### `UJ-02.S6` — *Lernbericht* Release & Support Plan
1. **Action:** `UP-04` drafts Leo's *Lernbericht* from the template, a co-teacher comments, `UP-04` releases it.
2. **Expected:** Immutable A4 PDF (`sha256`) in `UP-01`'s documents; Mael's report reaches both Reto and Sandra; likewise info-only father `UP-14` with Lina's report. Leo's support plan (speech therapy `Wed 10:00–10:45`) is visible only to `UP-04` and `UP-01`, each read logged via `audit.append`; with `comm` on, the calendar shows *Therapie* only.

### `UJ-02.S7` — Module Completion at Epoch End
1. **Action:** In the closing week (`2026-12-16`) `UP-04` opens *Abschluss* of *Holzwerkstatt II*, sets Nora to *Abgeschlossen*, tests `85 %`, assignments `90 %`, a comment, and clicks *Abschlüsse speichern*. All other completions of Nora's Epoch 2 are already recorded: *Deutsch: Rechtschreibung* `NOT_COMPLETED`, the rest and the self module `COMPLETED` (screens: `TeacherModule`, `Completions`).
2. **Expected:** Nora and `UP-01` see the completion live in *Modulabschlüsse* with percentages and comment, and both get a notice. The tile *Epoche 2* reads *"19 von 20,5 WS abgeschlossen · 13 von 14 Modulen abgeschlossen"*.

### `UJ-02.S8` — Epoch Report on Screen
1. **Action:** On `2026-12-19`, after the closing week (completions as in `UJ-02.S7`), `UP-03` opens *Auswertung* for Epoch 2 (screens: `Reports`).
2. **Expected:** Epoch 2, class OS 8, coach Lukas Meier and the band 22–24 WS; `20.5 WS` enrolled, `19 WS` completed, 13 of 14 modules completed (*Lernzeit* is listed without WS and not counted). Every module has subject, kind, WS, status, percentages and comment: *Holzwerkstatt II* `COMPLETED` with `85 %` / `90 %`, *Deutsch: Rechtschreibung* `NOT_COMPLETED` with the teacher's comment; the self module *Solar-Wetterstation* in its own section. The summary by subject shows the `1.5 WS` not completed under *Deutsch*. The report is not marked *vorläufig*; the target tile reads *Unter dem Ziel* (19 of 22).

### `UJ-02.S9` — Fair Draw at Window Close
1. **Action:** Eleven students of OS 8 and 9 requested *Robotik-Labor* (max 8), each with the alternative *Töpfern*; *Holzwerkstatt II* has 11 requests for 12 places. The window closes on `2026-10-09 18:00` (`clock.Clock`) (screens: `Enrolments`, `OfferingDetail`).
2. **Expected:** *Holzwerkstatt II* is confirmed for all 11 without a draw. *Robotik-Labor* confirms the first 8 in the order `sha256(seed ‖ student_id)`; the other 3 are `WAITLISTED` in that order, moved to *Töpfern* and marked *durch die Ziehung in Töpfern*. The overview reads *"8 Plätze vergeben · 3 auf der Warteliste"*; each of the 11 sees the result live in their plan, and each family gets a notice with the result and the neutral email; one audit row (*Ziehung*, seed, counts). Nothing else is assigned.

### `UJ-02.S10` — The Coach Confirms the Plan; *My Week*
1. **Action:** After the draw `UP-04` opens Nora's submitted plan, writes a note to her and clicks *Plan bestätigen* (screens: `CoachPlans`, `MyWeek`).
2. **Expected:** Nora's plan is `CONFIRMED` (*Bestätigt von Lukas Meier*); she sees the note. *Meine Woche* shows her timetable by time window live for Nora and `UP-01`, *Holzwerkstatt II* spanning Tue W4–W5; both get the neutral email *Plan bestätigt*. `UP-04`'s participant list for *Holzwerkstatt II* shows 11.

### `UJ-02.S11` — Epoch Report as PDF for the Student and the Guardian
1. **Action:** `UP-03` clicks *Als PDF exportieren* on her Epoch 2 report; `UP-01` (language `fr-CH`) opens Nora's report with the child switcher and does the same (screens: `Reports`, `ReportPdf`).
2. **Expected:** Each download is a server PDF, A4 portrait, one page, with the school logo and theme colour; its figures, module rows and the coach's remark equal the screen (text extracted in the test). Nora's is German, `UP-01`'s French. Nothing is stored on the server.

### `UJ-02.S12` — Year Report and Its PDF
1. **Action:** After Epoch 5 has ended (`clock.Clock`), `UP-03` switches *Auswertung* to *Schuljahr* and exports the PDF (screens: `Reports`, `ReportYearPdf`).
2. **Expected:** The five epochs with WS enrolled, WS completed and number of modules (Epoch 2: `20.5` / `19` / 14); year totals that equal the sums of the epochs (there are no semesters); WS completed by subject; all modules of the year with their status, grouped by epoch. The PDF (A4 portrait, two pages, page numbers) shows the same figures.

### `UJ-02.S13` — Shared Custody: Both Households See the Schedule
1. **Action:** Reto requests an extra half-day (`Wed PM`) for Mael.
2. **Expected:** Sandra, in the other household, sees Mael's schedule and the pending request live, exactly as Reto does.

### `UJ-02.S14` — Withdrawing a Pending Schedule Request
1. **Action:** `UP-01` withdraws her request to add `Wed PM` for Leo before `UP-09` reviews it.
2. **Expected:** `WITHDRAWN` shows live for both; the request leaves `UP-09`'s queue; the schedule is unchanged.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-02.E1` | `UP-01` requests 4 half-days; `UP-09` reviews. | Warning *"below the 5 half-day minimum"*, submit still possible. `UP-09` approves with reason *"medical, until Easter"*: badge + audit row. Without a reason the database rejects it. `UP-12` trying the same override gets `PERMISSION_DENIED`; the request stays pending. |
| `UJ-02.E2` | Schedule `[2027-06-01, 2027-08-15)` runs past the enrollment end (`2027-07-31`). | Rejected (integrity); the UI offers to extend the enrollment. |
| `UJ-02.E3` | `UP-04` adds to *Holzwerkstatt II* the rule *"Holzwerkstatt III besucht"* while *Holzwerkstatt III* requires *Holzwerkstatt II* (2 hops); then the same through a third module (3 hops) (screens: `ModuleEdit`). | Not saved (integrity): the rule is marked with a text naming the circle, *Speichern und für Epoche anbieten* is unavailable until the rule is removed; the raw RPC answers `FAILED_PRECONDITION`. |
| `UJ-02.E4` | Yara Sommer (OS 8, coach Petra Lang), who has not attended *Holzwerkstatt I*, sees *"Regel nicht erfüllt"* on *Holzwerkstatt II*, clicks *Trotzdem einschreiben* with the note *"habe zu Hause eine Werkbank"*. `UP-04` accepts as the offering's teacher with the comment *"Einführung in Woche 1"* (screens: `OfferingInfo`, `TeacherModule`). | Saved as `PENDING` (*Wartet auf Entscheid*) with `RULE_PREREQUISITE`; it counts as open WS in her plan, holds no place and appears live for `UP-04` (with her note) and on Petra Lang's coach list. Accepted: `REQUESTED` (the offering has a maximum, the draw is ahead), badge with decider and comment. Yara and her guardians see the outcome live and get a neutral email; one audit row. |
| `UJ-02.E5` | Two admins approve conflicting requests for one student at once. | Serialized; the second gets a conflict and reloads. |
| `UJ-02.E6` | Nora adds *Handarbeit* (Tue W3, max 10, 8 confirmed) 1 minute after the enrolment window closed (`clock.Clock`); `UP-04` accepts as her coach (screens: `OfferingInfo`, `CoachPlans`, `MyWeek`). | Warning *"Einschreibefenster geschlossen"* before the tap; saved as `PENDING` (`WINDOW_CLOSED`), listed for `UP-04` and the offering's teacher, shown in *Meine Woche* as *wartet auf Entscheid*. Accepted: `CONFIRMED` because a place is free; 9 of 10; Nora and `UP-01` get the notice, and the teacher of *Handarbeit* sees her on the list live. |
| `UJ-02.E7` | `REQ-CUST-ACAD-017` (`COULD`): `UP-04` releases an offering in room *Zimmer 5* at Tue W4, where *Robotik-Labor* already is (screens: `OfferingEdit`). | Warning *"Der Raum «Zimmer 5» ist dann durch «Robotik-Labor» belegt."*; he picks another room, or releases with a reason (badge, audit row); saving as a draft always works. |
| `UJ-02.E8` | Kitchen (`UP-05`) or finance (`UP-08`) requests Leo's support plan. | `PERMISSION_DENIED`, logged via `audit.append`. |
| `UJ-02.E9` | `UP-04` records a completion for *Robotik-Labor* (not his offering) via raw RPC (screens: `Modules`). | `PERMISSION_DENIED`; *Robotik-Labor* has no *Teilnehmende* or *Abschluss* entry in his *Meine Module*. |
| `UJ-02.E10` | Simon Hunziker (teacher of *Robotik-Labor*, not Nora's coach) requests Nora's epoch report and its PDF. | `PERMISSION_DENIED` for the report and for the PDF route. |
| `UJ-02.E11` | `UP-09` clicks *Ziehung wiederholen* after `UJ-02.S9` (screens: `Enrolments`). | The identical result and the same checksum (`result_sha256`): same input + seed = same result; no enrolment changes, no second email. |
| `UJ-02.E12` | Info-only father `UP-14` (Daniel) opens Lina's epoch report; `UP-09` exports it for him on request (screens: `Reports`). | `PERMISSION_DENIED` for the report and the PDF; no *Auswertung* entry in his view. `UP-09` downloads the PDF from Lina's report (audited) to hand it over. |
| `UJ-02.E13` | On `2026-12-16` (closing week), before the completion for *Deutsch: Rechtschreibung* is recorded, `UP-03` opens her Epoch 2 report and exports the PDF (screens: `Reports`, `ReportPdf`). | The report is marked *Vorläufig · Stand 16.12.2026* and lists the open completion (*Deutsch: Rechtschreibung*: *Offen*, not counted as completed). The export is not blocked: the PDF carries the same mark and list, and its figures equal the screen. |
| `UJ-02.E15` | On `2026-12-19` `UP-03` opens *Auswertung* for Epoch 3 (plan confirmed, epoch not started) and for Epoch 5 (enrolment not yet open) (screens: `Reports`). | Epoch 3 is marked *Geplant* and shows the planned modules and WS without completions; Epoch 5 reads *Noch nicht geöffnet* with *Zum Epochenplan*. Neither offers the PDF export; no error. |
| `UJ-02.E14` | `UP-01` tries to withdraw a schedule request that `UP-09` has just approved. | Not possible (already decided): the UI shows `APPROVED` and offers a new change request; the schedule stays as approved. |
