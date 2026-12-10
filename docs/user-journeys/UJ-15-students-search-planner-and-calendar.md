# User Journey `UJ-15`: Students and Guardians Search, Plan the Week, Enrol and Export the Calendar

- **Actors:** `UP-03` (OS Student Nora), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-14` (Info-only father Daniel), `UP-04` (Teacher/Coach Lukas), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-ACAD-001`, `REQ-CUST-ACAD-002`, `REQ-CUST-ACAD-006`, `REQ-CUST-ACAD-007`, `REQ-CUST-ACAD-008`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`, `REQ-CUST-ACAD-018`–`REQ-CUST-ACAD-021`, `REQ-CUST-ACAD-023`–`REQ-CUST-ACAD-025`, `REQ-CUST-ACAD-036`, `REQ-CUST-ACAD-037`, `REQ-CUST-COMM-005`, `REQ-CUST-COMM-008`, `REQ-CUST-COMM-009`, `REQ-CUST-GOV-021`, `REQ-TECH-SEC-004`, `REQ-TECH-SEC-009`, `REQ-TECH-SYS-011`
- **Features:** core + `epochs` for every step (Phase 2). Nora's plan from submission to report is `UJ-02`; decisions by coach and teacher are `UJ-16`.
- **Preconditions:**
  1. School, time windows, Epoch 2 and offerings as in `UJ-02`; today is `2026-10-06` (`clock.Clock`), the enrolment window is open until `2026-10-09 18:00`.
  2. Further released Epoch 2 offerings: *Kochen* (Mon W2, 1 WS, max 8, 5 requests), *Sport: Ballspiele* (Mon W4–W5, 2 WS), *Bewegung und Entspannung* (Mon W5, 1 WS), *Mathematik: Gleichungen* (Mon W5, 1.5 WS, rule *"Nur nach Absprache"*, Simon Hunziker), *Berufswahl* (Tue W1, 1 WS, rule *"ab OS 9"*, Petra Lang), *Freies Schreiben* (Tue W2, 1 WS), *Handarbeit* (Tue W3, 1 WS, max 10, 8 requests), *Englisch B1* (Wed W1, 1.5 WS, rule *"Englisch A2 besucht"*), *Schulgarten* (Thu W4, 1 WS), *Werken* (Thu W4, 1 WS, grades 3–6, `UP-04`), *Lesetagebuch* (no fixed time, 1 WS). *Holzwerkstatt II* has the topic *Vogelhaus*, completion criteria, three learning goals and the pass mark `60 %` (`UJ-14.S20`, `UJ-14.S21`).
  3. Nora's plan is a `DRAFT` with the 13 picks and *Lernzeit* of `UJ-02.S2` (`19 WS`; WS per offering in the fixture table of `UJ-02`); her free windows are Mon W5, Tue W3 and Thu W3.
  4. For `UJ-15.E20`: the released Epoch 3 offerings *Schulgarten* (Simon Hunziker, Thu W4 `13:30–14:30`, 1 WS, no maximum), *Holzwerkstatt III* (Lukas Meier, Thu `13:45–15:15`, own time) and *Zeichnen* (Ruth Ammann, Thu `14:30–15:00`, own time, subject *Gestalten*, `GST`); Nora's Epoch 3 plan holds *Schulgarten* only (a `CONFIRMED` enrolment: no warning and no maximum, so it is confirmed at once; the plan itself stays a `DRAFT`).
  5. Subject colours: the setup of these steps sets *Werken* orange and *Mathematik* blue through `SetSubjectColour` (the same values as the result of `UJ-17.S63`, which itself starts from none); every other subject has none (neutral).
  6. For `UJ-15.S5`: the setup also releases the module *Lesecafé* without a subject (*ohne Fach*; Ruth Ammann, Fri W2, 1 WS, no maximum) in Epoch 2.
- **Phone (390 px):** S1–S5, S9, S10, S13, S16–S20, S27, S32, S33, S35, S36, S37 also run in the phone project (boards `Planner`, `Browse`, `OfferingInfo`, `MyWeek`, `Completions`, `SelfModule`, `SelfReflection`); on the phone the planner shows one day at a time with the day tabs.

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios

### `UJ-15.S1` — The Planner Lists Every Offering of a Time Window
1. **Action:** `UP-03` opens *Dein Epochenplan* and looks at Tue W3, picks *Lernzeit* there, then *Frei lassen*, then *Lernzeit* again (screens: `Planner`).
2. **Expected:** Tue W3 lists all released offerings of that window: *Geografie: Alpen · G2*, *Handarbeit* (*max. 10 · 8 angefragt*) and *Lernzeit*, each with kind and WS, and *Frei lassen* as the last choice. Exactly one is chosen per window. *Frei lassen* removes the pick (the enrolment is gone, the day tab reads *Di 4/5*); after the second pick of *Lernzeit* it reads *Di 5/5*; the meter stays at `19 WS` (*Lernzeit* has no WS); the state reads *Entwurf · gespeichert*. The header names the enrolment deadline and the closing week (*Abschlusswoche 14.–18.12.*).

### `UJ-15.S2` — Choosing Another Offering Replaces the Choice
1. **Action:** In Tue W2 `UP-03` picks *Freies Schreiben* (1 WS) instead of *Geografie: Alpen · G1* (1.5 WS) (screens: `Planner`, `TeacherModule`).
2. **Expected:** One step (one command, `Enrol` with the enrolment it replaces): the *Geografie* enrolment is removed and *Freies Schreiben* is `CONFIRMED`; no clash warning. The meter reads `18,5 WS`. The participant list of *Geografie: Alpen · G1* loses her live.

### `UJ-15.S3` — A Long Offering Covers Two Windows
1. **Action:** `UP-03` picks *Sport: Ballspiele* (Mon W4–W5) in Mon W4, where *Mathematik: Prozentrechnen* was chosen (screens: `Planner`).
2. **Expected:** *Mathematik* is replaced; Mon W5 shows *Sport: Ballspiele · bis 15:45* instead of a choice, and a previous pick in Mon W5 would be removed. The card shows *bis 15:45 · 2 WS*; the meter reads `19,5 WS`.

### `UJ-15.S4` — Tapping Again Removes the Choice
1. **Action:** `UP-03` taps her chosen *Chor* (Wed W2) again (screens: `Planner`).
2. **Expected:** Wed W2 is free again (*Mi 1/2*); the enrolment is removed; the meter drops to `18 WS`; *Chor* has one participant fewer.

### `UJ-15.S36` — Remove a Choice Without a Fixed Time
1. **Action:** With the window open, `UP-03` enrols in *Lesetagebuch* (no fixed time, 1 WS) and clicks *Entfernen* on its row under *Ohne feste Zeit* in the planner, then *Rückgängig* in the confirmation; she then submits her plan and her coach `UP-04` confirms it (screens: `Planner`).
2. **Expected:** After the removal the row is gone, the toast reads *"Lesetagebuch entfernt"* with *Rückgängig* and the meter is down by its WS. After *Rückgängig* the enrolment is back as it was and the meter is back; no email is sent. The title of the row opens the offering page. Once Lukas has confirmed the plan, the row is still listed but has no *Entfernen*, like every choice of a confirmed plan (`UJ-15.S37`); the toast goes live with the confirmation and does not come back when he sends the plan back. A coach who removes the choice for her (`UJ-15.S36` on behalf) can bring a confirmed one back with *Rückgängig*, as it was and without her note, a trial or an alternative; a removed pending enrolment or trial has no *Rückgängig*, because picked again by the coach it would be confirmed at once.

### `UJ-15.S5` — Search by Module, Subject or Teacher
1. **Action:** In *Module suchen* (filters off) `UP-03` types *"holz"*, then *"musik"*, then *"meier"*, then *"café"* (screens: `Browse`).
2. **Expected:** *"holz"* → *Holzwerkstatt II*; *"musik"* → *Chor* (subject); *"meier"* → the offerings taught by Lukas Meier. Each card shows subject, kind, WS, time, teacher, places and exactly one action: *Einschreiben*, *Platz anfragen* or, when enrolled, the state with *Entfernen*. *Holzwerkstatt II* is marked orange (its subject *Werken*), *Mathematik: Prozentrechnen* blue and *Chor* neutral; *"café"* → *Lesecafé*, a module without a subject, neutral like a subject without a colour. Only released offerings are listed, all matches on one page without paging.

### `UJ-15.S6` — Filter by Subject, Weekday and Kind
1. **Action:** With *Nur freie Zeitfenster* off, `UP-03` sets *Fach: Mathematik*, then *Tag: Mo*, then *Art: Treffpunkt mit Aufträgen*; then *Tag: Ohne feste Zeit* alone (screens: `Browse`).
2. **Expected:** Each chip shows its value and narrows the list and the count (*"n Module"*); the three together leave *Mathematik: Prozentrechnen* and *Mathematik: Gleichungen*. *Ohne feste Zeit* lists *Lesetagebuch*. *Filter zurücksetzen* restores the default.

### `UJ-15.S7` — Filter *Nur freie Zeitfenster*
1. **Action:** `UP-03` switches *Nur freie Zeitfenster* on (the default) and off (screens: `Browse`).
2. **Expected:** On: only offerings whose windows are all free in her plan (Mon W5, Tue W3, Thu W3) and those without a fixed time, among them *Bewegung und Entspannung*, *Mathematik: Gleichungen*, *Handarbeit*, *Geografie: Alpen · G2* and *Lesetagebuch*; none in an occupied window. Off: every released offering, the others marked *"Zeitfenster schon belegt: …"* with the clashing module.

### `UJ-15.S8` — Filter *Noch Plätze frei*
1. **Action:** `UP-03` switches *Noch Plätze frei* on (screens: `Browse`).
2. **Expected:** *Robotik-Labor* (11 requests for 8 places) disappears; *Kochen* (5 of 8) and offerings without a maximum stay.

### `UJ-15.S9` — The Offering Page
1. **Action:** `UP-03` opens *Holzwerkstatt II* from the list (screens: `Browse`, `OfferingInfo`).
2. **Expected:** The topic of the epoch (*Vogelhaus*), then the overview, completion criteria, learning goals (numbered) and additional information, each block only if it has text; subject, kind with its explanation, `2 WS` (*"zählen zu deinem Ziel von 22–24 WS"*), *Dienstag, 13:30–15:45 (zwei Zeitfenster)*, room, teacher. Rules with *Erfüllt* / *Nicht erfüllt* and the reason (*"In Epoche 1 besucht."*). Places: *"11 von 12 angefragt"* and the text that the draw decides on 09.10. if there are more requests than places.

### `UJ-15.S10` — Request a Place with an Alternative
1. **Action:** In a plan without *Holzwerkstatt II*, `UP-03` opens *Robotik-Labor* (Tue W4), picks the alternative *Töpfern* and clicks *Platz anfragen* (screens: `OfferingInfo`, `Planner`).
2. **Expected:** `REQUESTED`: *"Platz angefragt. Am 09.10. erfährst du, ob er bestätigt ist; dein Ersatz ist Töpfern."* The planner shows *Platz angefragt* in Tue W4; the WS count toward the meter. An offering without a maximum shows *Einschreiben* and no alternative.

### `UJ-15.S11` — Remove an Enrolment While the Window Is Open
1. **Action:** `UP-03` clicks *Entfernen* on *Theater* in the search list (screens: `Browse`, `Planner`).
2. **Expected:** Removed at once without a request; Thu W4–W5 are free in the planner; the meter drops by `2 WS`; the teacher's participant count drops live. No notice and no email is sent: her own changes while the window is open tell nobody.

### `UJ-15.S12` — A Rule Not Met: *Trotzdem einschreiben*
1. **Action:** `UP-03` opens *Mathematik: Gleichungen* (rule *"Nur nach Absprache"*), writes the note *"Ich habe mit Herrn Hunziker gesprochen, er ist einverstanden."* and clicks *Trotzdem einschreiben* (screens: `Browse`, `OfferingInfo`, `Planner`, `CoachPlans`).
2. **Expected:** The warning is visible before the tap. Saved as `PENDING` (*Wartet auf Entscheid*, `RULE_AGREEMENT`) with the note; the planner marks Mon W5; the meter stays at `19 WS` and adds *"1,5 WS warten auf Entscheid und zählen noch nicht."* The enrolment appears live for Simon Hunziker and for her coach `UP-04` (*1 Entscheid offen*).

### `UJ-15.S13` — Weekly Hours Against the Target Band
1. **Action:** `UP-03` (19 WS, band 22–24) adds *Bewegung und Entspannung* (1 WS), *Handarbeit* (1 WS, requested) and *Lesetagebuch* (1 WS) (screens: `Planner`, `Browse`).
2. **Expected:** The meter and the module count update after every pick in both views: `20`, `21`, `22 WS`; the hint changes from *"Noch 3 WS bis zu deinem Ziel."* to *"Ziel erreicht."* Requested places count; pending enrolments do not.

### `UJ-15.S14` — Changing a Submitted Plan
1. **Action:** `UP-03` submits her plan (*Eingereicht*), then picks *Schulgarten* instead of *Theater* and clicks *Plan einreichen* again (screens: `Planner`, `CoachPlans`).
2. **Expected:** The change sets the plan back to `DRAFT` (*Entwurf*); `UP-04`'s list follows live, and he gets a notice that her plan is a draft again. After resubmitting it is `SUBMITTED` with the new time stamp.

### `UJ-15.S15` — A Guardian Builds the Plan for a Child Without a Login
1. **Action:** Reto opens Mael's Epoch 2 plan, picks *Werken* (Thu W4) and submits it. Sandra has Mael's week open (screens: `Planner`, `MyWeek`).
2. **Expected:** Reto has the same planner and search list as a student, acting for Mael (Primary 4, no login). The enrolment is `CONFIRMED`; Sandra, in the other household, sees the plan and its state live. The plan appears on the list of Mael's coach `UP-04`.

### `UJ-15.S16` — *My Week*: The Confirmed Timetable
1. **Action:** On Tue `2026-12-08 09:00` (`clock.Clock`) `UP-03` opens *Meine Woche*; her plan is confirmed, the self module approved, *Handarbeit* pending (screens: `MyWeek`).
2. **Expected:** The week grid by time window: *Holzwerkstatt II* (with its topic *Vogelhaus*, orange) and *Theater* (neutral) span two rows, *Mathematik: Prozentrechnen* is blue, the fixed block *Coaching* shows on Wed and Fri `11:00–11:45`, *Handarbeit* is marked *wartet auf Entscheid*, free windows read *Frei*. Header *"Bestätigt von Lukas Meier · 14 Module · 20,5 WS"*; *Ohne feste Zeit* lists the self module. *Als Nächstes* shows *Geografie: Alpen · G1* (`09:45`) and *Holzwerkstatt II* (`13:30`) with room and teacher. The closing week 14.–18.12. is announced.

### `UJ-15.S17` — A Guardian Switches Between Children
1. **Action:** `UP-01` opens *Start* and switches from *Nora · OS 8* to *Leo · 3. Klasse* (screens: `MyWeek`, `Completions`).
2. **Expected:** Each child's own week, summary and calendar text; Leo's week shows *Werken* (Thu W4) and *"Werken wurde von Lukas Meier für Leo eingetragen."* The same switcher is on the children's *Modulabschlüsse* and *Auswertung*. Nora, signed in herself, has no switcher and sees only her own data.

### `UJ-15.S18` — Calendar File (`.ics`) of a Week Plan
1. **Action:** `UP-03` clicks *.ics herunterladen* under *Kalender exportieren* (screens: `MyWeek`).
2. **Expected:** A valid RFC 5545 file (`CRLF`, `Europe/Zurich`) with her confirmed modules for the weeks of Epoch 2: *Holzwerkstatt II* on 8 Tuesdays from 27.10. to 15.12.2026, `13:30–15:45`, with the room. Entries carry only title, time and room. The self module (no fixed time) and the pending *Handarbeit* are not in the file. The file is a snapshot and does not update; the next download shows a changed room or time of an offering (`UJ-17.S47`).

### `UJ-15.S19` — Calendar Subscription and Link Renewal
1. **Action:** `UP-03` clicks *Kalender abonnieren*, fetches the private link, clicks *Link erneuern* and fetches both links (screens: `MyWeek`).
2. **Expected:** The first link answers `200` with the same events as the file, `Cache-Control: private, no-store`. After renewing (*"Neuer Link erstellt. Der alte Link gilt nicht mehr."*) the old URL answers `404`, the new one `200`. When `UP-09` then moves Nora to another group (`UJ-17.S37`), the next fetch shows the new time.

### `UJ-15.S20` — Module Completions per Epoch and School Year
1. **Action:** `UP-03` opens *Meine Abschlüsse* and switches between *Epoche 1* and *Epoche 2*; `UP-01` opens the same for Leo (screens: `Completions`).
2. **Expected:** Three tiles (*Epoche 1*, *Epoche 2*, *Schuljahr bisher*) with WS completed of WS enrolled and modules completed; the school-year tile is the sum of the epochs. The list shows each module with teacher, WS, status, *Tests · Aufträge* and the teacher's comment; empty values read *–*.

### `UJ-15.S21` — A Self Module in a Time Window
1. **Action:** `UP-03` proposes the self module *Kurzfilm* (`2` WS) and picks *Donnerstag, 11:00–12:00* from her free windows; `UP-04` approves (screens: `SelfModule`, `Planner`, `MyWeek`).
2. **Expected:** The form offers only her free windows and *Ohne feste Zeit*. Before approval: *Vorgeschlagen*, *"Mit dem Selbstmodul wären es 21 WS."* After approval she and `UP-01` get a notice, and it occupies Thu W3 in the planner and *Meine Woche* and counts `2 WS`; a further pick in Thu W3 then shows *Zeitfenster doppelt belegt: Kurzfilm* (and the module's own mark names the new pick) like any other clash (`UJ-15.E14`).

### `UJ-15.S22` — A Prerequisite Met by an Earlier Epoch
1. **Action:** In the Epoch 3 window (`2026-12-01`), `UP-03`, enrolled in *Holzwerkstatt II* in Epoch 2, opens *Holzwerkstatt III* (rule *"Holzwerkstatt II besucht"*) (screens: `OfferingInfo`).
2. **Expected:** The rule reads *Erfüllt* and names the epoch attended; the action is *Platz anfragen*, without a warning. Attendance counts, whatever the completion says.

### `UJ-15.S23` — A Guardian Proposes a Self Module for a Child Without a Login
1. **Action:** Reto proposes *Vogelhaus bauen* (`1` WS, *Ohne feste Zeit*) for Mael; coach `UP-04` approves (screens: `SelfModule`, `SelfModuleReview`).
2. **Expected:** Same form and states as for a student; after approval it is in Mael's plan and counts `1 WS`; Reto and Sandra, in two households, each get the notice of the approval.

### `UJ-15.S24` — The Enrolment Window Opens
1. **Action:** The clock reaches `2026-09-28 00:00`, the start of the Epoch 2 window (screens: `Planner`).
2. **Expected:** Students with a login and the guardians of all students get one neutral email *Einschreibung offen* (no child, no module). The planner header reads *"Einschreiben bis Fr, 09.10., 18:00"* and the enrol actions are available; the day before they were not.

### `UJ-15.S25` — Undo a Removal
1. **Action:** With the window open, `UP-03` clicks *Entfernen* on *Geschichte: Entdeckungen* (Mon W2) and then *Rückgängig* in the confirmation (screens: `Browse`, `Planner`).
2. **Expected:** After the removal the toast reads *"Geschichte: Entdeckungen entfernt"* with *Rückgängig*; Mon W2 is free and the meter is down by its WS. After *Rückgängig* the enrolment is back as it was (`CONFIRMED`, same window); the meter and the teacher's participant count are back live; no email is sent. The planner offers the same after a choice is tapped away (`UJ-15.S4`).

### `UJ-15.S26` — The Search List Keeps Its Place
1. **Action:** `UP-03` searches *"a"*, sets *Tag: Di*, switches *Nur freie Zeitfenster* off, scrolls to the last card, opens its offering page and clicks *Zurück zur Liste*; then she reloads the page (screens: `Browse`, `OfferingInfo`).
2. **Expected:** The list shows the same search text, filters and count, scrolled to the card she opened; nothing is reset. Search and filters are part of the address, so the reload and the browser's back button give the same list.

### `UJ-15.S27` — Self-Reflection Before and After the Assessment
1. **Action:** In the closing week (`2026-12-14`) `UP-03` opens *Selbstreflexion* for *Holzwerkstatt II*, rates the three learning goals (*gut*, *sehr gut*, *noch am Üben*), answers the three questions; every change is saved as she goes (status line *Gespeichert*). After `UP-04` recorded her completion she fills in the review (screens: `SelfReflection`, `TeacherModule`, `Completions`).
2. **Expected:** Saved for this enrolment; she can change it until the completion is recorded. Afterwards the first part is read-only and the review (two yes/no questions, one short answer) is open. `UP-04` sees her rating next to his own on the completion sheet; `UP-01` sees it read-only.

### `UJ-15.S28` — Trial Participation (*Schnuppern*)
1. **Action:** `UP-03` opens *Handarbeit* (Tue W3, 1 WS, max 10, 8 requests), clicks *Schnuppern* and writes *"Möchte zwei Wochen reinschauen."*; her coach `UP-04` accepts (screens: `OfferingInfo`, `Planner`, `CoachPlans`, `TeacherModule`).
2. **Expected:** Before the tap the page says what a trial is (*"Schnuppern zählt keine Wochenstunden und braucht das Einverständnis der Lehrperson oder deines Coachs."*). Saved as `PENDING` (*Schnuppern · wartet auf Entscheid*) with the note; it appears live for `UP-04` and the teacher of *Handarbeit*. Accepted: Nora and her guardians see the decision live and get the neutral email; the planner shows *Handarbeit · Schnuppern* in Tue W3; the meter stays at `19 WS`; the places still read *"8 von 10 angefragt"* (a trial holds no place); the participant list shows her with the mark *Schnuppern*.

### `UJ-15.S29` — Turn a Trial into a Regular Enrolment
1. **Action:** `UP-03` clicks *Regulär einschreiben* on her trial in *Handarbeit* (screens: `OfferingInfo`, `Planner`).
2. **Expected:** The mark *Schnuppern* is gone and the normal rules apply: inside the window, with a maximum, the enrolment is `REQUESTED` (*Platz angefragt*, *"9 von 10 angefragt"*) and the meter reads `20 WS`. No decision is needed, because no warning applies; her coach's list and the participant list follow live (no notice while the window is open).

### `UJ-15.S30` — Changing a Confirmed Plan Through the Coach
1. **Action:** On `2026-10-08`, with the window still open, `UP-03` has entered *Werken* (Mon W1, grades 1–6, so it waits for a decision) with the note *"Ich möchte gern Holz bearbeiten."*, submitted her plan, and `UP-04` has confirmed it. She would like *Schulgarten* (Thu W4) instead of *Theater* and asks him: he opens her planner on her behalf from *Coachees* and picks *Schulgarten* in Thu W4, then accepts *Werken* in her plan; the office enrols her in *Lernzeit* (Tue W3) and her coach in *Zeichnen* (Mon W5) (screens: `Planner`, `CoachPlans`).
2. **Expected:** Her planner says *"Der Coach hat den Plan bestätigt; er ist verbindlich."* His pick replaces *Theater* in one step, without a sheet: the choice it replaces is no clash, so the entry is saved at once and without a warning, and *Theater* is no longer chosen. Each change is saved and the plan stays `CONFIRMED` (*Bestätigt*) for Nora and in his list: a change by her coach or the office (`UJ-16.S5`, `UJ-17.S36`) and an accepted pending enrolment leave a confirmed plan confirmed. *Schulgarten* replaces *Theater* in her planner live, marked *eingetragen von Lukas Meier*, and Nora gets the notice *"Lukas Meier hat dich in «Schulgarten» eingeschrieben."* Nobody gets a notice that the plan is a draft again.

### `UJ-15.S31` — The Week Plan as a PDF
1. **Action:** On Tue `2026-12-08 09:00` (`clock.Clock`) `UP-03` clicks *Wochenplan als PDF* in *Meine Woche*; her coach `UP-04` clicks the same action in Nora's plan under *Coachees* and `UP-01` in Nora's *Meine Woche*; on `2026-12-19` `UP-03` downloads it again (screens: `MyWeek`, `CoachPlans`).
2. **Expected:** A server PDF, A4 portrait, one page, school logo and theme colour, in her language: the week grid by time window with each module (subject, kind, WS, room, teacher), *Holzwerkstatt II* over two rows in orange and *Mathematik: Prozentrechnen* in blue (the colours of their subjects, `UJ-17.S63`; the other modules neutral), *Handarbeit* marked *wartet auf Entscheid*, the fixed block *Coaching* on Wed and Fri, the self module under *Ohne feste Zeit*, and *"14 Module · 20,5 WS · Ziel 22–24"*; all columns complete (PNG check). The coach's and the guardian's files have the same content. On `2026-12-19` each module also shows its completion status (*Abgeschlossen*, *Nicht abgeschlossen* or *Offen*).

### `UJ-15.S32` — Weekly and Epoch Reflection
1. **Action:** On Fri `2026-11-13` (`clock.Clock`) `UP-03` opens *Selbstreflexion*, switches to *Wochen* and answers the three questions for the week `09.–13.11.`; on `2026-12-18` she answers the three questions under *Epoche 2*; on `2027-01-04` she opens both again (screens: `SelfReflection`, `CoachPlans`).
2. **Expected:** Every answer is saved as she types (*Gespeichert*). The week list shows the eight weeks of Epoch 2, each *ausgefüllt* or *leer*; an earlier empty week can still be filled in. `UP-04` sees her entries read-only and live in Nora's plan under *Coachees* with *"1 von 8 Wochen"*, and `UP-01` and the school admin `UP-09` see them read-only; nobody gets a notice. On `2027-01-04`, after the epoch ended, both entries are read-only for her.

### `UJ-15.S33` — Log Time for a Self Module
1. **Action:** Nora's self module *Solar-Wetterstation* (`1.5` WS, no fixed time) is approved. On `2026-11-13` `UP-03` opens it and logs three entries: `10.11.2026`, `45` minutes, *"Sensor gelötet"*; `11.11.2026`, `60` minutes, *"Gehäuse gebaut"*; `13.11.2026`, `30` minutes, *"Messwerte notiert"*; then she changes the second to `50` minutes, logs `12.11.2026`, `20` minutes, *"Test"* and deletes that entry again (screens: `SelfModule`, `SelfModuleReview`).
2. **Expected:** The log lists the entries newest first with *"Diese Woche 2 h 5 min · insgesamt 2 h 5 min · geplant 1,5 WS"*. `UP-04` sees the log live in the review of Nora's self module; nobody gets a notice and no minimum is checked. After `UP-04` records the completion (`UJ-16.S13`) the entries are read-only for her.

### `UJ-15.S34` — The Module Catalogue as a PDF
1. **Action:** On `2026-10-06` (`clock.Clock`, the window is open) `UP-01` opens *Module suchen* for Epoch 2 and clicks *Katalog als PDF*; Nora does the same (screens: `Browse`).
2. **Expected:** A server PDF, A4 portrait, school logo and theme colour, in the reader's language: the header *Epoche 2 · 26.10.–18.12.2026*, then the released Epoch 2 offerings grouped by subject and sorted by title, each with kind, WS, weekday and time window or *Ohne feste Zeit*, room, teachers, description, learning goals and places free of the maximum (*Kochen: 3 von 8 frei*); no draft and no personal offering of another student; all text complete (PNG check). Nora's file is the same plus her own personal offering.

### `UJ-15.S35` — My Goal in the Week Plan
1. **Action:** On `2026-11-02` (`clock.Clock`) `UP-03` opens *Meine Woche* for Epoch 2 and types in the field *Mein Ziel* *"Bis Ende der Epoche mein Werkstück fertig bauen."*; `UP-01` opens Nora's *Meine Woche*; on `2026-12-08` Nora clicks *Wochenplan als PDF*; on `2027-01-04` she opens the field again (screens: `MyWeek`, `CoachPlans`).
2. **Expected:** The goal is saved as she types (*Gespeichert*) and `UP-04` sees it live in Nora's plan under *Coachees*; Mirjam sees it read-only (Nora has her own login), and so does the school admin `UP-09`; nobody gets a notice. The week plan PDF of `UJ-15.S31` has no goal box and does not print the goal (PNG check). On `2027-01-04`, after the epoch ended, the field is read-only.

### `UJ-15.S37` — A Confirmed Plan Is Binding
1. **Action:** On `2026-10-08`, with the window still open, `UP-04` confirms the plan `UP-03` submitted (13 picks, `19 WS`). Nora opens *Dein Epochenplan*, then *Module suchen*, then the offering page of *Schulgarten* (Thu W4). Nora opens *Selbstmodul vorschlagen* directly by its link. Lukas then sends the plan back with the note *"Wie besprochen: Schulgarten statt Theater."*, and Nora picks *Schulgarten* in Thu W4 (screens: `Planner`, `Browse`, `OfferingInfo`, `SelfModule`, `CoachPlans`).
2. **Expected:** All three views show her plan and the offerings in full, read-only, each with the hint *"Dein Plan ist von deinem Coach bestätigt. Für eine Änderung wende dich an deinen Coach."*: in the planner the choices of every window are disabled and there is no *Plan einreichen* and no *Selbstmodul vorschlagen*; the search list has no *Einschreiben*, *Platz anfragen* or *Entfernen*; the offering page has no *Einschreiben*, *Schnuppern* or alternative; the self-module page shows the hint and no form. The return reaches her planner live: *Entwurf · gespeichert* with Lukas' note, the hint is gone and the choices are enabled; *Schulgarten* replaces *Theater* at once.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-15.E1` | With *Nur freie Zeitfenster* off, `UP-03` enrols in *Robotik-Labor* (Tue W4), already taken by *Holzwerkstatt II*. `UP-04` accepts as her coach with the comment *"Robotik nur jede zweite Woche"* (screens: `Browse`, `OfferingInfo`, `CoachPlans`). | Warning *"Zeitfenster schon belegt: Holzwerkstatt II (Di 13:30–15:45)"* before the tap; saved as `PENDING` (`CLASH`). Accepted: `REQUESTED` (limited offering, draw ahead), both modules in Tue W4, badge with decider and comment; Nora and `UP-01` get the notice with the decision; one audit row. |
| `UJ-15.E2` | After the window closed, with her plan `SUBMITTED` (not confirmed), `UP-03` clicks *Entfernen* on *Chor*. Her coach `UP-04` approves the request with a reason (screens: `MyWeek`, `Browse`, `CoachPlans`). | Warning *"Einschreibefenster geschlossen"*; nothing is removed; the request (`override_requests`, `WINDOW_CLOSED`) is listed for her coach under *Anfragen* in her plan (*1 Anfrage offen* in the coach list) and, for the school admin, in *Anfragen* of the office. After `UP-04` approves, the enrolment is removed and the request leaves both lists; Nora sees it live, one audit row; she, her guardians and the teacher of *Chor* are told as in `UJ-15.E11`. The request exists only while the coach has not confirmed the plan: on a confirmed plan *Entfernen* is not offered after the window either, `Withdraw` answers `FAILED_PRECONDITION` `plan_confirmed` (not `window_closed`) and Nora is told to talk to her coach (`UJ-15.S37`, `UJ-15.E26`). |
| `UJ-15.E3` | `UP-03` clicks *Einschreibung zurückziehen* on her pending *Mathematik: Gleichungen* (screens: `OfferingInfo`, `CoachPlans`). | The enrolment is gone; Mon W5 is free; it leaves the lists of Simon Hunziker and `UP-04` live. |
| `UJ-15.E4` | `UP-03` opens the alternatives of *Robotik-Labor*, then calls `SetAlternative` with *Chor* (Wed W2) via raw RPC (screens: `OfferingInfo`). | The list offers only *Kein Ersatz* and the offerings of Tue W4. The raw call answers `INVALID_ARGUMENT` (another window). |
| `UJ-15.E5` | `UP-01` opens Nora's plan and calls `Enrol` for Nora via raw RPC (screens: `Planner`). | Read-only: no enrol, remove or submit action (Nora has her own login); `PERMISSION_DENIED`. |
| `UJ-15.E6` | Info-only father `UP-14` (Daniel) opens Lina's week and calls `Enrol` and the report route (screens: `MyWeek`). | He sees Lina's timetable read-only, without planner actions; `PERMISSION_DENIED` for the enrolment, for Lina's completions and for the report (`UJ-02.E12`); *Abschlüsse* and *Auswertung* are not in his menu. When Lina's coach enrols her in a module the same day, he gets no notice and no email; Anna gets both. |
| `UJ-15.E7` | `UP-03` requests Jonas Flury's plan, week, completions and calendar file by his ID; `UP-01` requests Mael's. | `PERMISSION_DENIED` for each; nothing about the other student is returned. |
| `UJ-15.E8` | `UP-03` searches *"xyz"* (screens: `Browse`). | *"Kein Modul passt zu deiner Suche."* with *Filter zurücksetzen*; no error. |
| `UJ-15.E9` | The feed of `UJ-15.S19` is fetched while one enrolment is `REQUESTED` and one `PENDING`; the access log is inspected. | Only `CONFIRMED` enrolments are in the feed; no notes, warnings or comments. The log shows `/ical/v1/[REDACTED].ics`. |
| `UJ-15.E10` | `UP-03` submits a self-module proposal without a title (screens: `SelfModule`). | *"Gib deinem Selbstmodul einen Titel."* next to the field; nothing is sent; the other fields keep their text. |
| `UJ-15.E11` | Nora also holds *Schulband* (1 WS, Thu W1; her coach accepted it although *Naturlehre: Wasser · G1* occupies the window), so she is enrolled with `21.5 WS`. On `2026-11-10`, with Epoch 2 running and her plan `SUBMITTED` (not confirmed), `UP-03` clicks *Entfernen* on *Schulband* and sends the request; her coach `UP-04` approves it with a reason. On `2026-12-19` she opens her Epoch 2 report (screens: `MyWeek`, `CoachPlans`, `Reports`). | As in `UJ-15.E2`, nothing is removed until the request is approved. Then the enrolment is `CANCELLED` with the reason *withdrawn* and Thu W1 shows only *Naturlehre: Wasser · G1* in *Meine Woche* (the double-booking mark is gone); Nora, her guardians and the teacher of *Schulband* get a portal notice (who decided, the reason) and the neutral email *Plan geändert*. *Schulband* stays on record as withdrawn: the report lists it as *Abgebrochen · 1 WS*, counted neither as enrolled (`20.5 WS` instead of `21.5`) nor as completed, and it has no completion sheet. An enrolment that ended because the student was moved to another group or because the offering was cancelled is not listed as withdrawn. |
| `UJ-15.E12` | `UP-03` opens *Selbstreflexion* for *Chor*, which has no learning goals, and saves it empty (screens: `SelfReflection`). | Without goals only the questions are shown; an empty self-reflection is saved without an error. |
| `UJ-15.E13` | Mia Roth (OS 9) has an accepted trial in *Robotik-Labor* (max 8, 11 requests) when the window closes; in the closing week Simon Hunziker opens *Abschluss*; she then opens her Epoch 2 report (screens: `Enrolments`, `TeacherModule`, `Reports`). | The draw runs over the 11 requests only. Mia keeps her trial, is neither confirmed nor waitlisted and takes no place (*"8 / 8"* and *1 Schnuppern*). The completion list has no row for her. Her report lists *Robotik-Labor · Schnuppern* without WS and without a status. |
| `UJ-15.E14` | Nora holds *Holzwerkstatt II* and the accepted *Robotik-Labor* in Tue W4 (`UJ-15.E1`). She picks *Töpfern* in the same window (screens: `Planner`). | Tue W4 shows both enrolments, each marked with the other one (*Zeitfenster doppelt belegt: Töpfern* on *Holzwerkstatt II* and the reverse); *Holzwerkstatt II* is orange (*Werken*), *Töpfern* neutral. The new pick replaces neither: *Töpfern* is added as `PENDING` (`CLASH`) after the warning and waits for a decision. |
| `UJ-15.E15` | After `UP-04` recorded her completion of *Holzwerkstatt II*, `UP-03` tries to change her ratings (screens: `SelfReflection`). | The ratings and answers are read-only (*"Der erste Teil lässt sich nicht mehr ändern …"*); only the review is open. A raw `SaveSelfReflection` for the first part is rejected (integrity). |
| `UJ-15.E16` | Jonas Flury and Petra Lang (neither Nora's coach nor a teacher of the module) request her self-reflection for *Holzwerkstatt II* by ID. | `PERMISSION_DENIED` for both: only the student, the guardians with `custody` or `academic_view`, the coach and the offering's teachers see it. |
| `UJ-15.E17` | Petra Lang (teacher of Nora's *Deutsch: Rechtschreibung*, not her coach) and Jonas Flury request Nora's weekly and epoch reflections of `UJ-15.S32` by ID; info-only father `UP-14` requests Lina's. | `PERMISSION_DENIED` for each: only the student, the guardians with `custody` or `academic_view`, the coach and the school admin see them; a teacher sees only the reflection on the own module (`UJ-15.S27`). |
| `UJ-15.E18` | In the time log of *Solar-Wetterstation* on `2026-11-13` `UP-03` saves an entry with `0` minutes, then `700` minutes, then the date `20.11.2026`, then the date `20.10.2026` (before Epoch 2 starts), then a note of 201 characters (screens: `SelfModule`). | Field errors (*"Zwischen 5 und 600 Minuten."*, *"Das Datum liegt in der Zukunft."*, *"Das Datum liegt ausserhalb der Epoche."*, the note's limit of 200); nothing is saved and the other input is kept. |
| `UJ-15.E19` | After `UJ-15.S35` `UP-03` saves a goal of 201 characters; Anna Graf has written Lina's goal into her Epoch 2 plan; Petra Lang (teacher of Nora's *Deutsch: Rechtschreibung*, not her coach), Jonas Flury and info-only father `UP-14` request Nora's goal and, for `UP-14`, Lina's goal by ID (screens: `MyWeek`). | *"Höchstens 200 Zeichen."* next to the field and the earlier goal stays; `PERMISSION_DENIED` for Petra Lang, Jonas and `UP-14`: only the student, the guardians with `custody` or `academic_view`, the coach and the school admin see it. |
| `UJ-15.E20` | On `2026-12-01` Nora's Epoch 3 plan holds *Schulgarten* (Thu W4, `13:30–14:30`). She enrols in *Holzwerkstatt III* (Thu `13:45–15:15`, own time, `UJ-14.S25`), removes it and enrols in *Zeichnen* (Thu `14:30–15:00`, own time) (screens: `Planner`, `OfferingInfo`). | The first enrolment shows *"Zeitfenster schon belegt: Schulgarten (Do 13:30–14:30)"* and is saved as `PENDING` with `CLASH`; the second has no warning (it begins where *Schulgarten* ends) and is `CONFIRMED` at once; the planner shows *Zeichnen* in W5 (`14:45–15:45`) only, because `14:30–15:00` touches the end of W4 (`13:30–14:30`) and overlaps W5 from `14:45`, with its real times ([placement rule](../architecture/DATA-MODEL.md), §4). |
| `UJ-15.E21` | On `2026-11-02` Daniela Aeschlimann writes the goal *"Jeden Tag ein Buch anschauen."* for Ben Aeschlimann (*Basisstufe*, no login), who has no Epoch 2 plan (one of the three students without a plan); `UP-03` requests Ben's goal by ID (screens: `MyWeek`). | Saving creates a `DRAFT` plan for Ben that holds only the goal; Daniela, Ben's coach Miriam Hofer and the school admin see it; nobody gets a notice; `PERMISSION_DENIED` for Nora. |
| `UJ-15.E22` | On `2026-12-01` the setup releases *Lauftreff* for Epoch 3 with its own time Thu `16:00–16:45` (after the last window, W5 `14:45–15:45`) besides *Holzwerkstatt III* (Thu `13:45–15:15`, own time, `UJ-14.S25`); Nora opens her Epoch 3 planner on Thursday, then the search list with the filter *Tag: Do* (screens: `Planner`, `Browse`). | The planner offers *Holzwerkstatt III* as a choice in both W4 and W5, each time with its real times *13:45–15:15*; *Lauftreff* is in no window of the planner. The search list lists both, *Lauftreff* with *Do 16:00–16:45* and the mark *eigene Zeit* ([placement rule](../architecture/DATA-MODEL.md), §4). |
| `UJ-15.E23` | With the Epoch 3 offerings of `UJ-15.E22`, on `2026-12-01` Nora clicks *Katalog als PDF* for Epoch 3 in the search list (screens: `Browse`). | The catalogue lists *Holzwerkstatt III* with *Do 13:45–15:15* and *Lauftreff* with *Do 16:00–16:45*, each marked *eigene Zeit*, where an offering with windows shows its window time. |
| `UJ-15.E24` | On Fri `2026-11-13` Reto answers the three week questions for Mael (no login) for the week `09.–13.11.`; Sandra and the school admin `UP-09` open Mael's reflections (screens: `SelfReflection`). | Reto's answers are saved as he types; Sandra sees them live and read-only, `UP-09` read-only; nobody gets a notice. |
| `UJ-15.E25` | On `2026-11-13` Reto logs `30` minutes, *"Nistkasten gesägt"*, for Mael's approved self module *Vogelhaus bauen* (`UJ-15.S23`); Sandra and `UP-09` open the log; Petra Lang (not Mael's coach) requests it by ID (screens: `SelfModule`). | The entry is saved (*"Diese Woche 30 min"*); Sandra and `UP-09` see it read-only; Petra Lang gets `PERMISSION_DENIED`; nobody gets a notice. |
| `UJ-15.E26` | On `2026-10-08` `UP-04` has confirmed the plans of Nora (13 picks, `19 WS`) and of Mael (Primary 4, no login, *Werken*), whom Reto built. Via raw RPC `UP-03` calls `Enrol` for *Schulgarten* (Thu W4) and `Withdraw` for *Theater*, and Reto calls the same for Mael (*Schulgarten*; *Werken*) (screens: `Planner`). | Each call answers `FAILED_PRECONDITION` `plan_confirmed`. Both plans stay `CONFIRMED` with the same enrolments; Nora's planner still shows *Bestätigt* with her hint, and Reto's shows Mael's plan read-only with *"Der Plan von Mael ist vom Coach bestätigt. Für eine Änderung wende dich an den Coach."*; nobody gets a notice (Lukas' notification list is unchanged). |
