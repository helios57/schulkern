# User Journey `UJ-17`: The Office Manages People, Settings, Epochs, Places and Exports

- **Actors:** `UP-09` (School Admin), `UP-12` (Secretary Andrea), `UP-10` (DPO Marc), `UP-04` (Teacher/Coach Lukas), `UP-03` (OS Student Nora), `UP-02` (Reto), teachers Simon Hunziker and Petra Lang (synthetic colleagues)
- **Requirements:** `REQ-CUST-ACAD-006`–`REQ-CUST-ACAD-009`, `REQ-CUST-ACAD-012`, `REQ-CUST-ACAD-022`, `REQ-CUST-ACAD-026`, `REQ-CUST-ACAD-027`, `REQ-CUST-ACAD-034`–`REQ-CUST-ACAD-036`, `REQ-CUST-COMM-005`, `REQ-CUST-COMM-009`, `REQ-CUST-COMM-010`, `REQ-CUST-GOV-009`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-CUST-GOV-024`, `REQ-CUST-GOV-025`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-009`, `REQ-TECH-SYS-011`, `REQ-TECH-DB-007`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-005`, `REQ-TECH-SEC-009`, `REQ-TECH-RPC-013`
- **Features:** core (Phase 1): S1–S20, S22, S24, S25, S49–S51, S58–S62, S67, E1–E8, E10–E12, E30, E36. Core + `epochs` (Phase 2): S23, S26–S32, S34–S42, S45–S48, S52–S57, S63–S66, S68, E13–E19, E21, E23–E29, E31–E34, E37. Phase 5: S21, S44, E9, E22 (switching a language off, calendar links of other people). Phase 6 (`absences` with `epochs`): E35. In no phase (built when the school's administration system is known): S43, E20 (HTTPS export target). `S33` was dropped (no draw preview).
- **Preconditions:**
  1. *Spiel-Schule* after the day-1 import (`UJ-13.S1`) and two invitation waves; today is `2026-10-06` (`clock.Clock`) unless a step sets another date. 55 students in 5 classes (*Basisstufe*, *3./4. Klasse*, *5./6. Klasse*, *OS 7/8*, *OS 8/9*), 85 guardians, 13 staff (6 teachers, `UP-09`, `UP-12` and the personas of the other staff roles `UP-05`–`UP-08`, `UP-10`). Every student has exactly one coach.
  2. Invitations: wave 1 (`2026-09-15`: OS students, guardians, teachers) 117 sent, 99 accepted, 16 open, 2 rejected by the mail server (Thomas Zaugg, Agim Ramadani); wave 2 (`2026-10-01`: `UP-12`) 1 sent, accepted. Not yet invited: Petra Gerber (`de-CH`) and Hélène Favre (`fr-CH`), both guardians.
  3. Second roster export of the administration system: `students.csv` (55 rows) and `staff.csv` (6 rows). Against the database: Nora Keller's class is *OS 8/9* and her first name *Norah* (locally corrected to *Nora*), Tim Aebi has a new birth date, Finn Gerber has a new second guardian (Petra Gerber), row 38 lacks the grade, and Levin Kaufmann (`S-1019`) is no longer in the file.
  4. For the `epochs` steps: epochs, time windows and offerings as in `UJ-02`; Epoch 2 has 68 offerings, 6 of them with a maximum; plans at the start: 2 submitted (Nora Keller, Jonas Flury), none confirmed, 53 without a plan; a step that needs another split names it in its action.
- **Phone (390 px):** S1–S5, S12, S14, S17, S19, S24, S25, S28, S31, S32, S34, S42, S45 and S48 also run in the phone project (every office board; tables become cards).

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary, except `E31`, a raw-RPC denial, which is a Playwright test; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios: People and Setup (core)

### `UJ-17.S1` — The Dashboard Shows What Needs Attention
1. **Action:** `UP-09` opens *Übersicht*; meanwhile, in a second window, the secretary `UP-12` adds the guest student Milan Kovac (OS 9, class *OS 8/9*) by hand, without guardians (screens: `Dashboard`).
2. **Expected:** *Braucht Aufmerksamkeit* lists *"18 Einladungen noch nicht angenommen"* with *"1 Person noch nicht eingeladen"*; the row links to the people list filtered by *Eingeladen*. When the secretary saves, the line reads *"2 Personen noch nicht eingeladen"* live, and *Letzte Einträge im Protokoll* shows the new entry on top (*"Milan Kovac manuell erfasst"*, Andrea Brunner, time, reason *keine*). *Schnellzugriff* opens *Person hinzufügen* and the people list. The secretary's own dashboard has no audit section (PROFILES §3). The other rows and shortcuts join with their slices: the import issue (`UJ-17.S13`), undeliverable addresses (`UJ-17.S16`), the invitation count dropping live when an invitation is accepted (`UJ-01.S1`), the *Override* chip of an audit row (`UJ-17.S5`), and the shortcuts to the import (`UJ-17.S13`) and the invitations (`UJ-17.S14`).

### `UJ-17.S2` — The People List
1. **Action:** `UP-09` opens *Personen* and switches between *Schülerinnen und Schüler*, *Eltern* and *Mitarbeitende*; she clicks *Weitere anzeigen* (screens: `People`).
2. **Expected:** Header *"55 Schülerinnen und Schüler · 85 Eltern · 13 Mitarbeitende"*. Each tab is sorted by last name, shows 10 rows (*"10 von 55 angezeigt"*) and 10 more per click. Columns: students class and coach; guardians children and rights; staff roles and second factor. Every row has a status (*Aktiv*, *Eingeladen*, *Noch nicht eingeladen*, *Ohne Login*, *Gesperrt*; *E-Mail unzustellbar* from `UJ-17.S16`) and a source (*Import*, *Manuell*).

### `UJ-17.S3` — Search and Filter People
1. **Action:** On the students tab `UP-09` searches *"kel"*, then filters class *OS 7/8* and status *Eingeladen* (screens: `People`).
2. **Expected:** *"kel"* → Leo Keller and Nora Keller (*"2 Treffer"*). The class and status filters combine with the search and with each other. No match shows *"Keine Person gefunden."* with *Filter zurücksetzen*.

### `UJ-17.S4` — A Student's Person Page
1. **Action:** `UP-09` opens Nora Keller from the list (screens: `People`, `PersonDetail`).
2. **Expected:** Master data (name, birth date, grade *OS 8*, class with class teacher, coach, email, language, external ID `S-1042`, source and last sync); *Konto und Einladung* (status, sign-in methods, second factor, last sign-in; the invitation wave with its dates from `UJ-17.S15`); *Eltern* with each guardian's granted rights and the rights not granted. The page's actions arrive with their steps: *Bearbeiten* (`UJ-17.S5`), *Rechte bearbeiten* and *Elternteil verknüpfen* (`UJ-17.S8`), *Coach wechseln* (`UJ-17.S17`).

### `UJ-17.S5` — Correct an Imported Field with a Reason
1. **Action:** `UP-09` edits Nora (import says *Norah*), sets the first name to *Nora*, enters the reason *"Schreibweise gemäss Pass"* and clicks *Mit Korrektur speichern* (screens: `PersonDetail`, `PersonEdit`, `Dashboard`).
2. **Expected:** The form says *"1 Feld weicht vom Import ab."* and asks for a reason per changed field. Saved: the person page shows *Nora* with the *Override* chip and, under *Lokale Korrekturen*, the import value, the reason, who and when; one audit row. The dashboard's newest audit entry is the correction with the *Override* chip and its reason (`UJ-17.S1`). The external ID is shown and not editable. A corrected email is the student's contact address; the sign-in address of her account does not change.

### `UJ-17.S6` — Remove a Local Correction
1. **Action:** `UP-09` clicks *Korrektur aufheben* on Nora's first name (screens: `PersonDetail`).
2. **Expected:** The field shows the import value *Norah* again, the chip and the `field_overrides` row are gone; one audit row.

### `UJ-17.S7` — Add a Student by Hand, with a Guardian
1. **Action:** `UP-09` clicks *Person hinzufügen*, enters guest student *Milan Kovac* (OS 9, class *OS 8/9*, coach left at *Klassenlehrperson*), adds the guardian *Jana Kovac* (`jana.kovac@example.ch`) and a second guardian with the email of the existing Mirjam Keller, and saves (screens: `People`, `PersonEdit`, `PersonDetail`).
2. **Expected:** Milan exists with source *Manuell*, no external ID, the class teacher as coach and status *Noch nicht eingeladen*. Jana Kovac is created with `custody` + `academic_view`; Mirjam Keller is recognised by her email and only linked (no duplicate: 86 guardians, and her row lists Leo, Milan and Nora). No invitation is sent on saving. Her notice that Milan is now linked to her account is `UJ-11.E18`.

### `UJ-17.S8` — Guardian Rights
1. **Action:** `UP-09` opens *Rechte bearbeiten* for Stefan Bucher (father of Elin) from Elin's person page, unticks *Sorgerecht* and *Schulisches*, ticks *Nur Information* and saves; Stefan is signed in (screens: `PersonEdit`, `PersonDetail`, `Home`).
2. **Expected:** The six rights (*Sorgerecht*, *Schulisches*, *Rechnungen*, *Abholen*, *Einwilligungen*, *Nur Information*) are shown per child. Stefan's open session follows live: his start page shows Elin with *Nur Information*. Stefan gets a notice with his rights before and after and who changed them; Elin's mother gets none. One audit row (before, after). *Elternteil verknüpfen* on the person page opens the same form with an empty guardian.

### `UJ-17.S9` — Add a Staff Member
1. **Action:** `UP-09` adds *Nadia Röthlisberger* (`nadia.roethlisberger@example.ch`) with the role *Sekretariat* under *Person hinzufügen*, *Mitarbeitende* (screens: `People`, `PersonEdit`, `PersonDetail`).
2. **Expected:** Listed under *Mitarbeitende* with source *Manuell*, role *Sekretariat*, second factor *Noch nicht eingerichtet* and status *Noch nicht eingeladen*. Only the school admin adds staff. Her person page shows the three roles with *Zugewiesen* / *Nicht zugewiesen*. She gets her invitation only with a wave, and sets up the second factor at her first sign-in (`UJ-01.S3`).

### `UJ-17.S10` — Unlock a Locked Account
1. **Action:** The account of student Robin Portmann (OS 9) is locked (*Konto sperren*, as in `UJ-01.S4`). He requests a sign-in link; then `UP-09` unlocks the account (screens: `PersonDetail`, `People`, `LoginSent`).
2. **Expected:** While locked: status *Gesperrt*, the sign-in form answers as for any address but no email is sent; his data is unchanged. After unlocking he gets the neutral email *Konto entsperrt* and signs in again; lock and unlock are both in the audit trail.

### `UJ-17.S11` — Roster Sync: Choose the Files
1. **Action:** `UP-09` opens *Import*, chooses `students.csv`, removes it, chooses it again and adds `staff.csv` (screens: `RosterImport`).
2. **Expected:** Step 1 of 3 lists the expected columns of both files and offers both templates. A chosen file shows *Gelesen* with rows, size and separator (*"55 Zeilen · 6 KB · Trennzeichen ;"*). *Probelauf starten* is available only with both files.

### `UJ-17.S12` — Roster Sync: Dry Run
1. **Action:** `UP-09` clicks *Probelauf starten* (screens: `RosterImport`).
2. **Expected:** *"Es wurde noch nichts geändert."* Counts: *Neu 0 · Geändert 3 · Unverändert 57 · Fehlt in der Datei 1 · Fehler 1*. The error is listed with problem, file, row, column and what to do (*Stufe fehlt · students.csv · 38 · grade*). Changes are listed per person and field with before, after and result: *Wird übernommen* (Nora's class, Tim's birth date), *Ausnahme bleibt* (Nora's first name), *Neu, noch nicht eingeladen* (Petra Gerber). The database is unchanged.

### `UJ-17.S13` — Roster Sync: Commit and Report
1. **Action:** `UP-09` clicks *Weiter zum Übernehmen* and *Jetzt übernehmen* (screens: `RosterImport`, `Dashboard`).
2. **Expected:** One transaction: 3 people changed, 1 guardian created and linked, 1 override kept, 1 person marked as missing, 1 row not imported; the summary names who committed and when. Committing is a sensitive action (new staff get the roles of the file): with a second factor older than 10 minutes the commit asks for the code in place (*STEP_UP_REQUIRED*) and, after it, commits the same run once. The sync report is stored and stays retrievable; *Neuen Abgleich starten* returns to step 1, and the step buttons go back without losing the files. When a corrected address appears while the commit locks its accounts, the commit writes nothing and answers a conflict, and the page sends the same run once more. No email and no personal notice leaves (a sync tells nobody; the office reads the report); *"1 neue Person ist noch nicht eingeladen"* links to the invitations. The dashboard shows the import issue (*"Import: 1 Zeile nicht übernommen"* with file, row and column), and its *Schnellzugriff* opens the import.

### `UJ-17.S14` — An Invitation Wave with Preview
1. **Action:** `UP-09` opens *Einladungen*, ticks the group *Eltern* (*2 noch nicht eingeladen*), switches the email preview between *Deutsch* and *Français* and clicks *Welle 3 senden (2)*; she reached *Einladungen* from the dashboard's *Schnellzugriff* (screens: `Dashboard`, `Invitations`).
2. **Expected:** Before sending: the recipients with group, email and language (*Deutsch 1 · Français 1*) and the email text per language. After sending: *"Welle 3 gesendet: 2 Einladungen"*, a new row under *Gesendete Wellen* (2 sent, 0 accepted, 2 open). Mailpit holds one German and one French email; neither names a child or a module. Groups without waiting people read *Alle eingeladen*. A student whose address another account already uses (families share addresses, owner 2026-12-08) is listed in the group *Schülerinnen und Schüler* as *Keine eigene Anmeldeadresse* and gets no invitation; the wave sends the others and nothing fails.

### `UJ-17.S15` — Resend Open Invitations
1. **Action:** `UP-09` clicks *Erneut senden (16)* on wave 1 (screens: `Invitations`, `PersonDetail`).
2. **Expected:** The 16 people with open invitations get a new link valid 7 days; their old links stop working (`UJ-01.E8`). The 2 undeliverable addresses are skipped. The row reads *Erneut gesendet*; accepted invitations are untouched. For one person, *Erneut einladen* on the person page does the same (*"Der neue Link gilt 7 Tage."*). The person page's *Konto und Einladung* names the wave with its sent and accepted dates.

### `UJ-17.S16` — An Address the Mail Server Rejects
1. **Action:** The SMTP server answers `550` for `besim.berisha@example.ch` during a wave. `UP-09` corrects the address on his person page (*Adresse korrigieren*) and invites him again (screens: `Invitations`, `People`, `Dashboard`, `PersonDetail`).
2. **Expected:** The wave counts 1 under *Unzustellbar* with *Adressen prüfen*; the person has the status *E-Mail unzustellbar*; the dashboard counts it. After the correction the status is *Noch nicht eingeladen*, the next wave reaches him, and the dashboard count drops.

### `UJ-17.S17` — Classes and Coaches
1. **Action:** `UP-09` opens *Klassen und Coaches* and selects the coach Lukas Meier (screens: `Classes`).
2. **Expected:** *"5 Klassen · 6 Lehrpersonen · 55 Schülerinnen und Schüler"*; the classes with grades, class teacher and size (from the import). One card per teacher with the number of coachees; the numbers sum to 55. The selected coach's coachees are listed with grade and class. Without an own assignment the class teacher is the coach. A teacher's person page leads here with *Coachees ansehen*, a student's with *Coach wechseln*. From two sites on (`UJ-17.S62`) the page offers the filter *Standort*, which narrows the classes, the coachees and the counts.

### `UJ-17.S18` — Move Coachees to Another Coach
1. **Action:** `UP-09` ticks Lara Wenger and Tim Aebi under Lukas Meier, chooses *Petra Lang* and clicks *Verschieben (2)* (screens: `Classes`, `PersonDetail`, `AuditTrail`).
2. **Expected:** *"2 Coachees zu Petra Lang verschoben. Die Änderung steht im Protokoll."* The counts change by 2, and both person pages show the new coach. Lara, Tim, their guardians, `UP-04` and Petra Lang each get a notice (*"Coach: Lukas Meier → Petra Lang"*, who changed it; `UJ-11.S17`). Two audit rows (*Coach-Wechsel*, before → after).

### `UJ-17.S19` — School Name, Short Name and Privacy Notice
1. **Action:** `UP-09` edits *Schule*: name *Freie Spiel-Schule*, short name *Spielschule*, privacy notice `https://www.example.ch/datenschutz`, and saves (screens: `SettingsSchool`, `Login`).
2. **Expected:** *"Gespeichert um …"*; the short name is in the header of every open client live, on the login page and in the next email and PDF; the login page links *Datenschutz* to the address (`UJ-01.S12`). An address that does not start with `https://` gets a field error. *Abbrechen* discards an edit. One audit row.

### `UJ-17.S20` — School Year and Holidays
1. **Action:** `UP-09` edits *Schuljahr und Ferien*: first day `17.08.2026`, last day `02.07.2027`; she adds *Schulentwicklungstag* on `13.11.2026` (only *Von*) and removes *Pfingstmontag* (screens: `SettingsSchool`).
2. **Expected:** The list is sorted by date; a single day shows one date. Entries without a name or date are not saved. One audit row.

### `UJ-17.S21` — Languages Offered
1. **Action:** `UP-09` switches *Italiano* off and sets the default language to *Français* (screens: `SettingsSchool`, `Appearance`, `Login`).
2. **Expected:** *Italiano* is no longer offered in *Darstellung*, on the login page or in the invitation. New accounts and the login page start in French. The default language is always active and cannot be unticked.

### `UJ-17.S22` — Sign-In Methods and the Login Grade
1. **Action:** `UP-09` edits *Anmeldung*: *Microsoft-Konto der Schule* on, *Google-Konto* on, *Eigenes Login ab* from *7. Klasse (Oberstufe)* to *6. Klasse* (screens: `SettingsSchool`, `People`, `Invitations`).
2. **Expected:** The 6th-graders change from *Ohne Login* to *Noch nicht eingeladen* and appear as a group to invite; younger pupils stay *Ohne Login*. *Link per E-Mail* is shown as always active. Switching a provider off is `UJ-01.E11`.

### `UJ-17.S23` — Workload Bands
1. **Action:** With `epochs` on, `UP-09` edits *Wochenstunden*: band 1 *15–18*, band 2 *22–24*, band 3 *28–28* (screens: `SettingsSchool`, `CoachPlans`).
2. **Expected:** The lowest value is the minimum (*"Minimum 15 WS"*); a fixed value shows as *28 WS*. Coaches choose among these three bands; a plan with `15.5 WS` no longer shows the minimum warning. Plans keep the band already set on them. Without `epochs` the section is not shown.

### `UJ-17.S24` — Time Windows: Add, Change, Copy a Day, Fixed Block
1. **Action:** On a school without offerings yet, whose grid already has the fixed block *Coaching* on Wednesday and Friday `11:00–11:45` (seed), `UP-09` opens *Zeitfenster*, adds a sixth window on Monday (`16:00–17:00`), changes Monday's fifth to `14:45–15:50`, ticks *Dienstag* and *Donnerstag* under *Montag auf andere Tage kopieren*, adds the fixed block *Morgenkreis* on Wednesday and Friday `08:00–08:30` and saves (screens: `SettingsSchool`, `TimeWindows`).
2. **Expected:** Each row shows start, end and *Noch nicht genutzt*; new rows are marked *Neu*. A fixed block has a label instead of a number and takes no offerings. The week preview follows every edit and shows *Coaching* and *Morgenkreis* with their labels; the header counts the windows per week. After *Kopieren* the three days are equal. Unsaved state reads *Nicht gespeichert*; *Speichern* needs no reason; *Änderungen verwerfen* restores the saved grid.

### `UJ-17.S25` — The Audit Trail
1. **Action:** `UP-09` opens *Protokoll*, filters the period `01.10.–27.10.2026`, the person *Karin Tobler* and the action *Override*, then clicks *CSV exportieren* (screens: `AuditTrail`).
2. **Expected:** Each entry: time, person with role, action, what it concerns, the change (before → after) and the reason (*keine nötig* where none is required). The filters combine; the count follows (*"n Einträge"*). `protokoll.csv` holds exactly the filtered entries. A filter without a match shows *"Für diesen Filter gibt es keine Einträge."* with *Filter zurücksetzen*. There is no edit or delete action.

## Scenarios: Epochs, Places and Exports (core + `epochs`)

### `UJ-17.S26` — The Dashboard During the Enrolment Window
1. **Action:** On `2026-10-06` with the Epoch 2 window closing Fri `2026-10-09`, 18:00, and Nora Keller's and Jonas Flury's plans submitted, `UP-09` opens *Übersicht*; coach `UP-04` confirms Nora's plan (screens: `Dashboard`, `Enrolments`).
2. **Expected:** *"55 ohne bestätigten Epochenplan"* (*2 eingereicht, 53 ohne Plan*) with the closing time (*Fenster schliesst Fr, 09.10., 18:00*); the row leads to *Einschreibungen*. The row shows only while the epoch is being enrolled, see [DATA-MODEL](../architecture/DATA-MODEL.md) *Dashboard row of unconfirmed plans*. The epoch card is the epoch being planned and shows its four phases with dates (*Einschreibung* now, *Ziehung*, *Epoche läuft*, *Abschlusswoche*; the last two are marked now only when no later epoch is left to plan) and *"0 von 55 Plänen bestätigt"*; while another epoch runs, a line under the card names it (*"Epoche 1 (17.08.–09.10.2026) ist in der Abschlusswoche."*, or *läuft*). Once every epoch of the year is over there is no card. Live: 55 → 54 and 0 → 1.

### `UJ-17.S27` — Changing a Time Window That Is in Use
1. **Action:** `UP-09` moves Monday's fourth window to `13:45–14:45` and the fifth to `15:00–16:00`, enters the reason *"Längere Mittagspause am Montag"* and clicks *Trotzdem ändern* (screens: `TimeWindows`, `MyWeek`).
2. **Expected:** The rows are marked *Geändert*; the banner lists both windows with old and new times and what uses them (*"3 Angebote mit 34 Einschreibungen"*, *"2 Angebote mit 21 Einschreibungen"*). Saved with the reason (audit row). Planner, *Meine Woche* and the calendar feeds show the new times live; no enrolment changes. The families of the students behind the 55 enrolments, their coaches and the teachers of the 5 offerings each get one notice with the old and new times, and the neutral email *Plan geändert*.

### `UJ-17.S28` — Create an Epoch
1. **Action:** With four epochs present, `UP-09` clicks *Epoche hinzufügen* and enters `03.05.–02.07.2027`, enrolment `05.04.–16.04.2027`, closing at `18:00`, closing week `28.06.–02.07.2027` (screens: `Catalog`, `Epochs`).
2. **Expected:** *Epoche 5* is in the list with duration, enrolment window, closing week, *noch keine* offerings and the state *Geplant*; the header reads *"5 Epochen"*; teachers can pick it when offering a module.

### `UJ-17.S29` — Edit an Epoch; Its State Follows the Dates
1. **Action:** On `2026-10-06` `UP-09` opens the epochs of the year; then the clock moves to `2026-10-12`, after the Epoch 2 window closed and before the epoch starts (screens: `Epochs`).
2. **Expected:** On `2026-10-06`: Epoch 1 *Läuft* with the chip *Abschlusswoche*, Epoch 2 *Einschreibung offen*, the others *Geplant*. On `2026-10-12`: Epoch 1 *Abgeschlossen*, Epoch 2 *Geplant* with the chip *Einschreibung geschlossen*. The state follows from the dates alone; the legend explains the four states. *Verwerfen* drops unsaved input.

### `UJ-17.S30` — Copy the Offerings of an Epoch
1. **Action:** `UP-09` selects Epoch 3 and clicks *21 Angebote kopieren* with the source *Epoche 2* (screens: `Epochs`, `Catalog`).
2. **Expected:** 21 `DRAFT` offerings in Epoch 3 with module, group, time windows, room, teachers, workload and places; no enrolments. Students see none of them until a teacher or the office releases them; each teacher finds theirs as *Entwurf* in *Meine Module* and gets one notice (*"Karin Tobler hat 6 Angebote aus Epoche 2 für dich kopiert."*).

### `UJ-17.S31` — The Catalog of Offerings
1. **Action:** `UP-09` opens *Module*, selects *Epoche 2*, filters *Di*, then subject *Gestalten*, then *Ohne feste Zeit* (screens: `Catalog`).
2. **Expected:** The epoch card shows range, state and the key dates. Rows are ordered by weekday and window with subject, kind, WS, teacher, places and the state (*Freigegeben*, *Entwurf*, *Abgesagt*). The hint *Unter Mindestgrösse* is on *Töpfern* (min 6). The count follows the filter (*22 Angebote*, 20 shown); *Weitere 2 laden* pages the full list; an epoch without offerings offers *Angebote aus Epoche kopieren* and *Angebot erstellen*.

### `UJ-17.S68` — The Catalog After Requests
1. **Action:** After students have requested places, `UP-09` opens *Module* for *Epoche 2* (screens: `Catalog`).
2. **Expected:** The Epoch 2 catalog after requests: rows show the rules chip and enrolled/requested; *Ziehung nötig* for *Robotik-Labor · G1*, 11 for 8; *Unter Mindestgrösse* for *Töpfern*, 3 of min 6.

### `UJ-17.S32` — The Enrolment Overview
1. **Action:** With eleven students holding a draft plan with *Robotik-Labor · G1* and nobody submitted or confirmed, `UP-09` opens *Zu den Einschreibungen* for Epoch 2 while a student requests a place in *Schulband* (screens: `Catalog`, `Enrolments`).
2. **Expected:** Tiles *Pläne bestätigt 0 / 55 · Eingereicht 0 · Ohne Plan 44 · Überbucht 1 / 6*; the 44 students without a plan with class and coach (Luca Bianchi, OS 8, Lukas Meier, among them). The six limited offerings each show requests against places and a state (*Ziehung nötig*, *Reicht für alle*, *Unter Mindestgrösse*). *Schulband* goes from 7 to 8 of 9 live.

### `UJ-17.S34` — An Offering's Detail Page
1. **Action:** On `2026-10-12`, after the draw, `UP-09` opens *Robotik-Labor · G1* from the catalog (screens: `Catalog`, `OfferingDetail`).
2. **Expected:** State, rules, time, room, teacher; *"8 / 8 Plätze bestätigt"* with the numbers on the waitlist, requested and waiting for a decision. *Teilnehmende* with class, coach and marks (*vom Coach eingeschrieben*, *Override*); *Warteliste in Losreihenfolge* with the draw note per student; *Entschieden* with decider, date and comment; *Angaben* with module code, group, workload, places and the draw's time and seed. All of it updates live. *Liste als CSV* / *Liste als PDF* give the participant list, *Bearbeiten* opens the offering form.

### `UJ-17.S35` — The Office Decides a Pending Enrolment
1. **Action:** Ben Kaufmann (6th grade) waits for a decision on *Robotik-Labor · G1* (rule *"ab OS 8"*). `UP-09` writes *"Mit Ben und seinem Coach besprochen"* and clicks *Annehmen* (screens: `OfferingDetail`).
2. **Expected:** The card shows class, coach, waiting since, the unmet rule and the note left with the enrolment. Accepted after the draw with no free place: `WAITLISTED`, listed under *Entschieden* as *Angenommen* by *Karin Tobler (Schulleitung)* with the comment; Ben's guardians see it live and get a notice with the comment, and so does his coach, because someone else decided.

### `UJ-17.S36` — The Office Enrols on a Student's Behalf
1. **Action:** `UP-12` opens Elin Bucher's plan (the link on her person page is `UJ-17.S52`) and enrols her in *Chor* (Wed W2) (screens: `PersonDetail`, `Planner`, `AuditTrail`).
2. **Expected:** `CONFIRMED`, marked *eingetragen von Andrea Brunner*; Elin, her guardians and her coach see it live and each get a notice (who enrolled her), as does the teacher of *Chor*; one audit row (*Einschreibung im Namen*, actor role *Sekretariat*).

### `UJ-17.S37` — Move a Student to Another Group
1. **Action:** After confirmation `UP-09` opens *In andere Gruppe verschieben* on *Geografie: Alpen · G1*, picks Nora Keller, target *G2 · Di 11:00–12:00* and the reason *"Empfehlung des Coachs"* (screens: `OfferingDetail`, `MyWeek`, `TeacherModule`).
2. **Expected:** The targets offered are the other group of the module and offerings in the same window. Nora's *Meine Woche* and both participant lists change live; Nora, her guardians, her coach and both teachers get a portal notice and a neutral email; one audit row (before, after, reason). Without a reason: *"Ohne Begründung wird nicht verschoben."*

### `UJ-17.S38` — Enrol over the Maximum
1. **Action:** `UP-09` opens *Über das Maximum einschreiben* on the full *Robotik-Labor · G1*, picks Selina Liechti (*Warteliste*, position 2) and the reason *"Absprache mit Simon Hunziker"* (screens: `OfferingDetail`).
2. **Expected:** Warning *"Das Angebot ist voll (8 / 8)."* with the waitlist size; the button reads *Trotzdem einschreiben*. With the reason she is `CONFIRMED` (*9 / 8*, *Override* chip on her row and on the places) and leaves the waitlist, one audit row; Selina, her guardians, her coach and the teacher Simon Hunziker each get a notice. Without a reason nothing is saved.

### `UJ-17.S39` — Add a Student to the Waitlist
1. **Action:** In the same panel `UP-09` picks Yara Sommer, who has no enrolment in *Robotik-Labor · G1*, and clicks *Auf die Warteliste* (screens: `OfferingDetail`).
2. **Expected:** `WAITLISTED` at the end of the list (*nach der Ziehung dazugekommen*), after the students ordered by the draw, marked *eingetragen von Karin Tobler*; Yara sees *Warteliste* live; the family, the coach and the offering's teacher each get a notice.

### `UJ-17.S40` — Cancel an Under-Filled Offering
1. **Action:** *Töpfern* has 3 participants (minimum 6) on `2026-10-12`, before the epoch starts. `UP-09` clicks *Angebot absagen* and *Ja, absagen* (screens: `Enrolments`, `OfferingDetail`, `Planner`).
2. **Expected:** The confirmation lists the consequences. Then: the offering is `CANCELLED`, its enrolments `CANCELLED`; the 3 students, their guardians and coaches and the teacher Ruth Ammann are told (portal + neutral email); Tue W4 is free in their plans and they pick again there. The offering stays visible as *Abgesagt* with its data. *Nicht absagen* changes nothing.

### `UJ-17.S41` — A Freed Place Promotes the Waitlist
1. **Action:** After the draw one confirmed student leaves *Robotik-Labor · G1* (the removal request was approved by the student's coach, `UJ-15.E2`) (screens: `OfferingDetail`, `MyWeek`).
2. **Expected:** In the same transaction the first waitlisted student in lottery order is `CONFIRMED` (*von der Warteliste nachgerückt*) and leaves the alternative *Töpfern*; the student sees the change live; the family and the coach get a notice and the neutral email, and the teachers of both offerings a notice; the waitlist moves up by one.

### `UJ-17.S42` — Participant Lists and the Export History
1. **Action:** `UP-12` opens *Exporte*, picks *Holzwerkstatt II* under *Teilnehmerlisten* and downloads *CSV* and *PDF (A4 hoch)* (screens: `Exports`).
2. **Expected:** The line under the choice shows time, teacher, participants and module code. The files equal the teacher's own (`UJ-16.S9`, `UJ-16.S10`). *Verlauf* gets two rows with time, export, *Andrea Brunner*, *Download* and the participant count.

### `UJ-17.S43` — An Export Target (in No Phase)
1. **Action:** `UP-09` sets up *Exportziel*: active, `https://verwaltung.example.ch/schulkern/einschreibungen` (a local `httptest` server) and a token; she clicks *Jetzt senden*; then a coach confirms a plan (screens: `Exports`).
2. **Expected:** The token is never shown again (*"gesetzt am …"*). *Jetzt senden* posts the Epoch 2 CSV with the token; the target receives the same rows as the download. After the confirmation the export runs by itself. *Verlauf* lists both with the trigger (*Karin Tobler* / *automatisch nach einer Bestätigung*), *Exportziel*, *Zugestellt* and the row count. The download keeps working.

### `UJ-17.S44` — A Person's Calendar from the Office
1. **Action:** Under *Kalender* `UP-09` searches *"meier"*, downloads Lukas Meier's `.ics`, then creates a subscription link for student Leo Keller and renews it (screens: `Exports`).
2. **Expected:** The file equals the teacher's own (`UJ-16.S14`). A new link is shown once (*"Er wird nur jetzt angezeigt."*); later the row reads *"Abo-Link aktiv seit …"* without the link. After renewing, the old link answers `404`, and Leo's guardians get a notice that his calendar link was renewed and the old one no longer works (Leo has no login). The switch *Lehrpersonen* / *Schülerinnen und Schüler* and the search narrow the list.

### `UJ-17.S45` — Requests: The School Admin Approves
1. **Action:** Coach `UP-04` asked to enrol Lara Wenger in the full *Robotik-Labor · G1* (owner: its teacher Simon Hunziker, who also has the request in *Teilnehmende*, `UJ-16.S24`). `UP-09` opens *Anfragen*, selects the request, enters the reason *"Simon Hunziker ist einverstanden"* and clicks *Annehmen* (screens: `Dashboard`, `Requests`, `TeacherModule`).
2. **Expected:** The dashboard row *"2 offene Anfragen"* leads here and names the oldest request and its owner (*"die älteste wartet bei Coach Lukas Meier"*), live. The office list shows every open request with who asks, for whom, what, the warnings and the owner; the detail adds the effect (*"Robotik-Labor 9 statt 8 Teilnehmende"*). A request for the plan of a student whose coach changed since is on the new coach's list. Approved: the stored command runs with the reason (Lara `CONFIRMED`, *Override*), the request moves to *Entschieden* (result, decider, time, reason) and leaves Simon Hunziker's list live, `UP-04` sees the outcome live and gets a notice with the decision and the reason; Lara, her guardians and Simon Hunziker get the notice of an enrolment made by staff; one audit row.

### `UJ-17.S46` — Requests: The School Admin Declines
1. **Action:** Reto asked to remove Mael's *Werken* after the window (owner: Mael's coach `UP-04`, who has the request in Mael's plan). `UP-09` enters *"Werken läuft schon, bitte mit dem Coach besprechen"* and clicks *Zurückweisen* (screens: `Requests`, `MyWeek`, `CoachPlans`).
2. **Expected:** Nothing changes in Mael's plan; the request is listed under *Entschieden* as *Zurückgewiesen* and leaves `UP-04`'s list live; Reto sees the decision and the reason live and gets a notice; nobody else is told. With no open request left: *"Keine offenen Anfragen."*

### `UJ-17.S47` — The School Admin Changes Room and Teacher of an Offering That Has Enrolments
1. **Action:** `UP-09` opens *Töpfern* (Tue W4, 3 enrolments), sets the room *Zimmer 5* and Petra Lang as its teacher instead of Ruth Ammann, and saves (screens: `OfferingDetail`, `OfferingEdit`, `Modules`).
2. **Expected:** Saved without a reason; the form names the 3 enrolments that are informed. The 3 students, their guardians and their coaches get a portal notice with the old and new room and teacher and the neutral email *Plan geändert*; both teachers are told. The offering leaves Ruth Ammann's *Meine Module* and appears in Petra Lang's; *Meine Woche* and the calendar feeds show the new room live. One audit row (before, after).

### `UJ-17.S48` — Import the Existing Modules and Offerings
1. **Action:** `UP-09` opens *Module importieren* from the catalog, chooses `modules.csv` (40 rows) and `offerings.csv` (72 rows for Epoch 3), starts the dry run and commits (screens: `Catalog`, `ModuleImport`).
2. **Expected:** Step 1 lists the expected columns and offers both templates. The dry run changes nothing and shows the counts (*Module: Neu 38 · Fehler 2*; *Angebote: Neu 66 · Fehler 6*) and every problem with file, row, column and what to do (kind not one of the five; subject *Astronomie* not in the school's list; teacher `L-99` unknown; room *Zimmer 99* unknown; epoch *Epoche 9* does not exist; time window *Mo 6* does not exist; one offering whose module was not imported; one row that gives both the windows *Do 4* to *Do 5* and the own times `13:45`–`15:15`, which is refused with *"Zeitfenster oder eigene Zeit, nicht beides."*). One of the 66 imported offerings has its own start and end time (`13:45`–`15:15`, no windows) and is imported as such. The commit is one transaction: 38 modules with generated codes, their four text blocks and their `external_id`s (the rows with the optional owner `L-04` belong to Lukas Meier, the others to the importing school admin), and 66 `DRAFT` offerings in Epoch 3 with topic, time, room, teachers and places. No student sees them; each teacher named in the files finds theirs as *Entwurf* in *Meine Module* and gets one portal notice (*"Karin Tobler hat 12 Angebote für dich importiert. Bitte prüfen und freigeben."*). The report is stored and stays retrievable.

### `UJ-17.S49` — Remove a Guardian Link
1. **Action:** `UP-09` clicks *Verknüpfung lösen* for a guardian who was linked to Elin Bucher by mistake and is signed in (screens: `PersonDetail`, `Home`).
2. **Expected:** Live, the guardian no longer sees Elin; she gets a notice that the link was removed, and earlier notices about Elin are gone from her list (`UJ-11.E14`). Elin's other guardians are not told. One audit row (before, after).

### `UJ-17.S50` — Rooms
1. **Action:** `UP-09` opens *Räume* in the settings, adds *Atelier*, renames *Zimmer 5* to *Zimmer 5 (Labor)*, removes the unused *Zimmer 9* and tries to add *Atelier* again (screens: `SettingsSchool`).
2. **Expected:** The list is sorted by name; the new and the renamed room are saved and offered wherever a room is picked; the unused room is gone. The duplicate gets *"Diesen Raum gibt es schon."* next to the field. One audit row per change; nobody is notified.

### `UJ-17.S51` — Subjects and Their Code Prefix
1. **Action:** `UP-09` opens *Fächer* in the settings, adds *Robotik* with the prefix `ROB`, renames *Naturlehre* to *Natur und Technik* and tries to add *Musik* with the prefix `MAT`, which *Mathematik* has (screens: `SettingsSchool`).
2. **Expected:** Each subject has a name and a prefix of three letters; the prefix is proposed from the name and cannot be changed once saved. The new subject and the new name are saved; the duplicate prefix gets *"Dieses Kürzel ist schon vergeben."* next to the field. One audit row per change; nobody is notified.

### `UJ-17.S62` — Sites
1. **Action:** `UP-09` opens *Standorte* in the settings, adds the sites *Hauptgebäude* and *Pavillon*, then assigns class *Basisstufe* and the room *Werkraum* to *Pavillon*, then secretary `UP-12` filters *Personen* by *Pavillon* (screens: `SettingsSchool`, `People`).
2. **Expected:** Both sites are saved; every existing class and room starts at *Hauptgebäude* (the first site); *Basisstufe* and *Werkraum* show *Pavillon*. The people list offers the filter *Standort* (the class list too, `UJ-17.S17`), and *Pavillon* shows only the students of *Basisstufe*. With a single site the lists show nothing about sites, and the settings say so. One audit row per change; nobody is notified.

### `UJ-17.S58` — A Student's Data for the Official Statistics
1. **Action:** `UP-09` clicks *Bearbeiten* on Nora Keller's person page and fills *Angaben für die Statistik*, which the import left empty: sex *weiblich*, nationality *Schweiz*, first language *Deutsch*, AHV number `756.1234.5678.97`, curriculum *Regulärer Lehrplan*; she saves (screens: `PersonEdit`, `PersonDetail`).
2. **Expected:** Saved without a reason (no imported value is changed). The person page shows the five values under *Angaben für die Statistik*; the AHV number appears only there, for the school admin and the secretary, and in the statistics export (`UJ-07.S7`), never in a list, the class list, a notice, an email or a log. One audit row naming the changed fields, with the AHV number as *geändert* and without its value; nobody is notified. *(Go)* The stored AHV number is sealed (`AAD = student_id ":" field_name`); a ciphertext copied to another student fails to open.

### `UJ-17.S59` — Address and Phone Numbers of a Family
1. **Action:** `UP-09` opens the guardian Mirjam Keller, enters the household address *Seefeldstrasse* / *42* / *8008* / *Zürich* / *Schweiz*, the mobile number `079 000 11 22` and the work number `044 000 33 44`, saves, and opens Leo Keller (screens: `PersonEdit`, `PersonDetail`).
2. **Expected:** The numbers are stored as `+41 79 000 11 22` (*Mobil*) and `+41 44 000 33 44` (*Geschäft*); the address follows the Type S rules (postal code, town and country required, street and building number optional). Leo's and Nora's person pages show her address and numbers under *Eltern*. One audit row (before, after); nobody is notified (an office correction tells nobody, PROFILES §3).

### `UJ-17.S60` — Export a Class List
1. **Action:** Secretary `UP-12` filters the students tab by the class *OS 7/8* and clicks *Liste exportieren* (screens: `People`).
2. **Expected:** `klassenliste-os-7-8.csv` (UTF-8, separator `;`) holds one row per student of the filter, sorted by last name: name, birth date, grade, class, coach, and for each guardian the name, rights, address, phone numbers and email; an info-only guardian is marked *Nur Information*. It holds no AHV number and no statistics data. One audit row with the filter and the number of rows. Teachers and guardians have no people list and no export (`UJ-17.E7`).

### `UJ-17.S61` — Print Any Screen
1. **Action:** On `2027-01-11` (`clock.Clock`) secretary `UP-12` opens *Personen*, filters class *OS 7/8* and prints the page from the browser; the test renders it with print media on A4 portrait (screens: `People`).
2. **Expected:** The printout has a header *Personen · Spiel-Schule · 11.01.2027* and the filtered list at full width with all columns; no navigation, buttons, filters or *Feedback* button; no table row is split across pages; links print as plain text; no horizontal overflow (PNG check). The same print block applies to every screen (`REQ-TECH-RPC-013`).

### `UJ-17.S67` — Print the Class List
1. **Action:** On `2026-10-06` secretary `UP-12` opens *Personen*, tab *Schüler*, chooses *Nach Klasse gruppieren* (no filter) and prints the page from the browser; the test renders it with print media on A4 portrait (screens: `People`).
2. **Expected:** The header reads *Klassenliste · Spiel-Schule · 06.10.2026*. The classes follow the school's order (*Basisstufe*, *3./4. Klasse*, *5./6. Klasse*, *OS 7/8*, *OS 8/9*); each class has a heading with its name, its class teacher and its count (*"10 Schülerinnen und Schüler"*, 9, 9, 14, 13), and rows with name, birth date, grade and the column *Coach*. After the last class the subtotals per level derived from the grade (not from the class) read *Kindergarten 4* (grade 2), *Primarschule 24* (grades 3–8: the 6 children of *Basisstufe* in grades 3 and 4, 9 and 9) and *Orientierungsschule 27* (grades 9–11: 14 and 13), and the last line *Total 55*. A class heading never stands alone at the foot of a page; no row is split; nothing overflows (PNG check). Nobody else has the list (`UJ-17.E7`).
### `UJ-17.S52` — A Student's Person Page with `epochs`
1. **Action:** With `epochs` on, `UP-09` opens Nora Keller's person page (screens: `PersonDetail`, `Planner`).
2. **Expected:** Besides the core data the page shows her target band (*"22–24 Wochenstunden"*, from her current epoch plan), the state of that plan (*"Epoche 2: eingereicht"*, live: *"Epoche 2: Entwurf"* once her coach sends it back) and the link *Epochenplan öffnen*, which opens her plan of the same epoch with the office's on-behalf actions (*"Plan von Nora Keller, bearbeitet durch Karin Tobler"*). Without `epochs` none of the three is shown (asserted in `UJ-17.S4`, project `core-only`).

### `UJ-17.S53` — A Coach Change Moves the Plans Along
1. **Action:** With `epochs` on, Lara Wenger has submitted her plan and Tim Aebi's enrolment in *Werken* waits for a decision. `UP-04` and Petra Lang have their coach list open while `UP-09` moves Lara and Tim to Petra Lang (`UJ-17.S18`) (screens: `Classes`, `CoachPlans`).
2. **Expected:** Live, both students leave `UP-04`'s coach list (10 → 8 coachees) and appear on Petra Lang's: Lara with her submitted plan, Tim with *1 Entscheid offen*, which Petra Lang sees in his plan; `UP-04`'s next request for their plans gets `PERMISSION_DENIED`, one for his coachee Elin Bucher does not.

### `UJ-17.S54` — Rights Reduced to Information Only: Planner Actions Go Live
1. **Action:** With `epochs` on and the day `2026-10-06`, Nicole Kaufmann has the Epoch 2 week of Ben (a child without a login) open, with *Chor* on Wednesday in window 2 and the action *Zum Wochenplaner*; a raw `Enrol` for Ben succeeds. `UP-09` changes her rights to *Nur Information* (`UJ-17.S8`) (screens: `PersonEdit`, `MyWeek`).
2. **Expected:** Live, she sees Ben's week read-only with the note *Du siehst den Plan von Ben. Mit einem Zugang nur zur Information kannst du ihn nicht ändern.*: the tabs and the planner actions are gone, *Chor* stays, and a raw `Enrol` for Ben answers `PERMISSION_DENIED`.

### `UJ-17.S55` — Changing the Enrolment Window of an Epoch with Released Offerings
1. **Action:** `UP-09` changes the Epoch 3 enrolment window to start on `2026-10-05` instead of `2026-11-30` and saves; then sets it back. She then changes the window of Epoch 5, which has no released offering (screens: `Epochs`, `Browse`).
2. **Expected:** Before saving, the form says who is told (*"Epoche 3 hat freigegebene Angebote: Schülerinnen und Schüler, Eltern und Lehrpersonen werden informiert."*) and offers the message field. With the earlier window Epoch 3 turns *Einschreibung offen* and students can enrol in its released offerings; students with a login, guardians and teachers get a notice with the old and the new window, and again when she sets it back. The change to Epoch 5 tells nobody.

### `UJ-17.S56` — School Statistics by Student, Subject and Grade
1. **Action:** On `2026-12-19` `UP-09` opens *Auswertungen*, chooses *Ganze Schule* and Epoch 2, filters the grades *OS 7*–*OS 9*, switches from *Pro Person* to *Pro Fach*, then to *Schuljahr*, and clicks *Als PDF*; then she filters only grade 6 (screens: `CoachReports`).
2. **Expected:** *Pro Person*: one row per student of the filter with class, coach, band, WS enrolled, WS completed, modules not completed, withdrawn and the state, as in the coach statistics; Nora: `20,5` / `19` / 1 / 0 / *Unter dem Ziel*. *Pro Fach*: one row per subject with offerings, enrolments, completed, not completed and WS completed; trial enrolments and *Lernzeit* are not counted. The grade filter narrows both views and the count (*"n Schülerinnen und Schüler"*). *Schuljahr* sums the epochs and is marked *Vorläufig* while later epochs are open. The PDF (A4 portrait) shows the chosen view with the same figures.

### `UJ-17.S57` — Enrol Several Students at Once
1. **Action:** On `2026-10-12`, after the Epoch 2 window closed, `UP-09` opens *Klassenrat* (Fri W2, Lukas Meier, no maximum), clicks *Schülerinnen und Schüler hinzufügen*, ticks Lara Wenger, Tim Aebi and Ben Kaufmann (who holds *Schach* in Fri W2) and Mia Roth (already in *Klassenrat*), enters the reason *"Klassenrat für die ganze Gruppe"* and clicks *Trotzdem einschreiben (3)* (screens: `OfferingDetail`, `MyWeek`).
2. **Expected:** Before saving the panel lists per student the warnings: all three *Einschreibefenster geschlossen*, Ben also *"Zeitfenster schon belegt: Schach"*; Mia is listed as *schon eingeschrieben* and skipped. Without a reason nothing is saved. Saved: three `CONFIRMED` enrolments marked *eingetragen von Karin Tobler* with the *Override* chip and the reason; confirmed plans stay confirmed; Ben keeps *Schach*, and his week shows Fri W2 as *Zeitfenster doppelt belegt*. Each student's family and coach get the notice of an enrolment made by staff, `UP-04` one notice naming the three; one audit row per enrolment. *Klassenrat* shows three participants more, live.

### `UJ-17.S63` — Subject Colours
1. **Action:** `UP-09` opens *Fächer* in the settings and gives *Werken* the colour *Orange*, *Mathematik* the colour *Blau* and *Technik* also *Orange* (colours may repeat) from the palette of 12; the subject *Deutsch* keeps none. `UP-04` has *Alle Module der Schule* open on a second browser (screens: `SettingsSchool`, `Modules`).
2. **Expected:** The three colours are saved, one audit row each (three); nobody is notified. Live in `UP-04`'s *Alle Module der Schule*: *Holzwerkstatt II* and *Werken* are orange, *Mathematik: Prozentrechnen* blue, *Deutsch: Rechtschreibung* neutral (the planner, search list, *My week* and week plan PDF show the same colours in `UJ-15.E14`, `S5`, `S16` and `S31`); text on the colours keeps the contrast of the theme (axe-core). The palette holds 12 named colours and no colour value is typed in.

### `UJ-17.S64` — Mark a Student as Not There
1. **Action:** On Mon `2026-11-02` (`clock.Clock`; Epoch 2 runs `2026-10-26` to `2026-12-19`) secretary `UP-12` opens *Blockzeiten*, chooses Epoch 2 and the date `02.11.2026`, and marks Lara Wenger *nicht da* in Mon W1 and W2, and school admin `UP-09` marks Ben Kaufmann in Mon W4, and by mistake Elin Bucher in Mon W3, which she removes again; the setup enrols Noah Stucki in *Mathematik: Prozentrechnen* (Mon W4); `UP-04` marks his coachee Tim Aebi and Noah Stucki, a participant of his *Mathematik: Prozentrechnen* (Mon W4) whose coach is Petra Lang, both in Mon W4 (new boards: DaySheet).
2. **Expected:** Five marks remain, each with who and when, and the count *"5 nicht da"* for the day; the other person's open event stream receives each change. Removing Elin's mark deletes it without a trace. Nobody is notified, and `UP-01` and Nora see nothing of them. The marks carry no reason field. A date outside an epoch is refused (`UJ-17.E33`).

### `UJ-17.S65` — The Day Sheet *Blockzeiten* as PDF
1. **Action:** On `2026-11-02` `UP-12` clicks *Blockzeiten als PDF* for Epoch 2, Monday, with the date `02.11.2026`, and again without a date; `UP-09` downloads the same PDF (new boards: DaySheet, DaySheetPdf).
2. **Expected:** A4 portrait, school logo and theme colour, headed *Blockzeiten · Montag 02.11.2026 · Epoche 2*: columns W1 `08:30–09:30` to W5 `14:45–15:45` and the empty column *Notizen*; the teachers of Monday offerings first, then the 55 students by class and name, so the list continues on a second page with the header repeated and no split row. Each cell shows the offering (title, group) in the subject's colour of `UJ-17.S63` (*Werken* orange, *Mathematik* blue, subjects without a colour neutral); Nora's Monday cells hold her confirmed enrolments; Lara's W1 and W2 cells and the W4 cells of Ben, Tim and Noah read *nicht da* instead of the offering. Without a date the same sheet shows no *nicht da* (PNG check of every column).

### `UJ-17.S66` — Enrol a Whole Class at Once
1. **Action:** On `2026-10-12`, after the Epoch 2 window closed, `UP-09` opens *Schulgarten* (Thu W4, `1` WS, no maximum), clicks *Ganze Klasse hinzufügen*, chooses *OS 7/8*, unticks Elin Bucher, enters the reason *"Schulgarten für die ganze Klasse"* and clicks *Trotzdem einschreiben* (screens: `OfferingDetail`). Lara Wenger is already enrolled in *Schulgarten*; apart from Lara's *Schulgarten* and Nora's *Theater*, no OS 7/8 student holds an enrolment in Thu W4.
2. **Expected:** The panel lists the 14 students of *OS 7/8*; Lara Wenger is marked *schon eingeschrieben* and skipped, Elin is not ticked, all others carry *Einschreibefenster geschlossen*, and Nora Keller, who already has *Theater* in Thu W4–W5, also carries *Zeitfenster schon belegt: Theater (Do 13:30–15:45)*. Without a reason nothing is saved. Saved: twelve `CONFIRMED` enrolments marked *eingetragen von Karin Tobler* with the *Override* chip and the reason (Nora's chip also names the clash; her *Theater* enrolment stays and she is told of the overlap), one audit row each; confirmed plans stay confirmed. Each of the twelve students' families and coaches get the notice of an enrolment made by staff, the teacher of *Schulgarten* one notice naming the twelve. *Schulgarten* shows twelve participants more, live.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-17.E1` | `UP-09` changes Nora's imported first name and saves without a reason; she also clears the last name (screens: `PersonEdit`). | *"Begründung fehlt."* and *"Nachname fehlt."* next to the fields; status *"Noch nicht gespeichert. Bitte prüfen: …"*; nothing saved. |
| `UJ-17.E2` | `UP-09` starts the dry run with only `students.csv`; then with a `staff.csv` whose header lacks `external_id` (screens: `RosterImport`). | With one file: *"Für den Probelauf braucht es beide Dateien."*, no dry run. With the wrong header: the dry run names the missing column, nothing can be committed. |
| `UJ-17.E3` | After the commit of `UJ-17.S13`, `UP-09` opens Levin Kaufmann, who was not in the file; the next upload contains him again (screens: `PersonDetail`, `RosterImport`). | He keeps all data and enrolments and carries *Fehlt im Import* until he is in the file again; nothing is deleted. When he is in the file again, the mark is gone. |
| `UJ-17.E4` | The roster is uploaded again after Milan Kovac was added by hand (`UJ-17.S7`) (screens: `RosterImport`, `PersonDetail`). | Milan is neither changed nor listed as missing: manual records have no external ID and are not touched by the import. |
| `UJ-17.E5` | `UP-09` commits the same two files twice in a row (screens: `RosterImport`). | The second dry run shows *Geändert 0* and the same error and missing rows; committing changes nothing and creates no duplicate. |
| `UJ-17.E6` | Secretary `UP-12` opens *Einstellungen* and *Protokoll*, and calls a role change, `SaveSchoolSettings` and a guardian-rights change via raw RPC (screens: `People`). | In core she has *Übersicht* and *Personen* (list, edit, import, invitations); the other entries are not in her menu and every call answers `PERMISSION_DENIED`. |
| `UJ-17.E7` | Teacher `UP-04` and guardian `UP-01` open `/people` and `/settings` and call `ListPeople` (screens: `Account`). | No office entry in their menus; both addresses lead to their start page; `PERMISSION_DENIED`; nothing about other people is returned. |
| `UJ-17.E8` | In *Klassen und Coaches* `UP-09` clicks *Verschieben* with nobody ticked, then with no target, then with the current coach as target (screens: `Classes`). | *"Zuerst Coachees auswählen."*, *"Zuerst den neuen Coach wählen."*, *"Die Auswahl ist bereits bei Lukas Meier."*; nothing changes, no audit row. |
| `UJ-17.E9` | `UP-09` unticks the last active language (screens: `SettingsSchool`). | *"Mindestens eine Sprache bleibt aktiv."*; not saved. |
| `UJ-17.E10` | `UP-09` sets a window to `10:00–09:00`, then lets two windows of a day overlap (screens: `TimeWindows`). | *"Das Ende muss nach dem Beginn liegen."*; *"Überschneidet sich mit Zeitfenster 2."*; saving says which days to correct and saves nothing. |
| `UJ-17.E11` | `UP-09` selects Luca Bianchi (*Eingeladen*) and Marco Bieri (*Ohne Login*) in the people list; later she opens *Einladungen* when nobody waits (screens: `People`, `Invitations`). | The selection bar explains: *"1 Einladung geht als neue Welle raus. 1 ohne Login (unter der Login-Stufe): Hier werden die Eltern eingeladen."*; *Einladung senden (1)* sends one; *Alle angezeigten auswählen* and *Auswahl aufheben* set and clear the selection. With nobody waiting: *"Niemand wartet auf eine Einladung."* and a link to the import. |
| `UJ-17.E12` | DPO `UP-10` opens *Protokoll* and tries to change a person; a script calls the audit RPCs for update and delete (screens: `AuditTrail`). | The DPO reads and exports the trail and can write nothing (`PERMISSION_DENIED`). No RPC changes or deletes an entry: `GovernanceService` has none, and a call of such a method is refused; the app's database role has `INSERT` only *(Go)*. |
| `UJ-17.E13` | `UP-09` clicks the bin on Monday's fourth window, which 3 offerings use (screens: `TimeWindows`, `Catalog`). | Not removed (integrity): *"Zeitfenster 4 wird von 3 Angeboten genutzt. Es kann darum nicht entfernt werden."* with *Zu den Angeboten*; start and end stay editable (`UJ-17.S27`). An unused window is removed at once. |
| `UJ-17.E14` | `UP-09` sets the end of Epoch 3 to `05.03.2027`, into Epoch 4 (screens: `Epochs`). | Warning *"Überschneidung mit Epoche 4."* with the overlapping days; the button reads *Trotzdem speichern*. Without a reason: *"Ohne Begründung wird nicht gespeichert."* With one: saved, *Override* chip on the epoch, audit row. |
| `UJ-17.E15` | `UP-09` enters an end before the start, then a closing week outside the epoch (screens: `Epochs`). | *"Das Ende liegt vor dem Beginn."*; *"Die Abschlusswoche muss innerhalb der Epoche liegen."*; not saved (integrity). |
| `UJ-17.E16` | `UP-09` clicks the copy button for a new epoch that is not saved yet (screens: `Epochs`). | *"Zuerst die Epoche speichern, dann kopieren."*; nothing is copied. Epochs without offerings are not offered as a source. |
| `UJ-17.E17` | *Schulband* (max 9) has 10 requests, none with an alternative; the window closes (screens: `Enrolments`, `CoachPlans`). | 9 are confirmed in lottery order. The tenth is `WAITLISTED`, is moved nowhere, and is listed for the coach (*an Coach*), who plans that window again with the student. |
| `UJ-17.E18` | On `2026-10-27`, after Epoch 2 started, `UP-09` cancels *Töpfern* (screens: `OfferingDetail`). | Warning *"Die Epoche läuft bereits."*; she cancels with a reason (audit row), and the effects of `UJ-17.S40` follow. Without a reason nothing is cancelled. |
| `UJ-17.E19` | Two students were added by hand and have no external ID. `UP-09` exports the Epoch 2 enrolments (screens: `Exports`). | Warning *"2 Personen haben keine externe ID."* with *Personen ansehen*; the button reads *Trotzdem exportieren*. Without a reason: *"Bitte eine Begründung angeben."* With one: the CSV is downloaded, their rows have an empty ID, *Verlauf* shows *Override*, one audit row. |
| `UJ-17.E20` | In no phase, with `UJ-17.S43`: `UP-09` saves the export target with `http://verwaltung.example.ch/…`; later the configured target answers `503` (screens: `Exports`). | *"Die Adresse muss mit https:// beginnen."*, not saved. A failed delivery is listed as *Fehlgeschlagen · Ziel nicht erreichbar* and retried by the job queue; the download still works; nothing is lost. |
| `UJ-17.E21` | `UP-09` clicks *Annehmen*, then *Zurückweisen*, without a reason; Petra Lang calls `DecideOverrideRequest` for a request owned by Simon Hunziker (screens: `Requests`). | *"Bitte eine Begründung angeben, auch beim Zurückweisen."*; the request stays open. `PERMISSION_DENIED` for Petra Lang: only the owner of the rule and the school admin decide. |
| `UJ-17.E22` | `UP-09` switches *Italiano* off while a guardian has it as her language (screens: `SettingsSchool`, `Appearance`). | The guardian's open app switches to the default language live; her next email and PDF use it; *Darstellung* shows the default as chosen; she gets a notice in the default language that *Italiano* is no longer offered. Switching *Italiano* on again does not change her back. |
| `UJ-17.E23` | After `UJ-17.S48`, `UP-04` edits the description of one imported module; `UP-09` commits the same two files again; then she uploads an `offerings.csv` whose header lacks `module_external_id` (screens: `ModuleImport`). | Second run: *Neu 0 · Schon vorhanden 104* (38 modules, 66 offerings), the same eight errors; every row whose `external_id` exists is listed as *Schon vorhanden, übersprungen* and nothing is updated, so his text is kept; no duplicate module or offering. With the wrong header the dry run names the missing column and nothing can be committed. |
| `UJ-17.E24` | Secretary `UP-12` and teacher `UP-04` open the import address and upload `modules.csv` via raw RPC (screens: `Catalog`). | No *Module importieren* action in their catalog or *Meine Module*; `PERMISSION_DENIED`; nothing is read from the file. |
| `UJ-17.E25` | With `epochs` on, secretary `UP-12` opens her menu and the catalog, and calls `MoveEnrolment`, `CancelOffering`, `CreateOffering` and `SendPlanReminder` via raw RPC (screens: `Catalog`, `Exports`). | Her menu is *Übersicht*, *Personen*, *Module* and *Exporte*. The catalog and the enrolment overview are read-only for her (no create, edit, cancel, move or reminder action); she keeps the participant lists and the enrolment on a student's behalf (`UJ-17.S36`). `PERMISSION_DENIED` for the four calls. |
| `UJ-17.E26` | `UP-09` enters workload band 2 as *24–22* (screens: `SettingsSchool`). | *"Bitte zwei Zahlen eingeben, «Von» höchstens so gross wie «Bis»."*; not saved; the other bands keep their input. |
| `UJ-17.E27` | Secretary `UP-12` enrols Elin Bucher (OS 7) on her behalf in *Robotik-Labor · G1* (rule *"Ab OS 8"*) (screens: `Planner`, `CoachPlans`). | The rule warning is shown before saving. The secretary is not a decider, so the enrolment is saved as `PENDING` (*eingetragen von Andrea Brunner · wartet auf Entscheid*) and appears live for Elin's coach `UP-04` and for Simon Hunziker, who decide it as in `UJ-16.S7`. |
| `UJ-17.E28` | `UP-09` clicks the bin on the room *Werkraum* and on the subject *Werken*, which offerings and modules use; then she renames *Werkraum* to *Holzwerkstatt* (screens: `SettingsSchool`). | Neither is removed (integrity): *"Werkraum wird von 3 Angeboten genutzt."*, *"Werken wird von 4 Modulen genutzt."*, each with a link to them. The new room name is saved and shows live on the offerings; module codes keep their prefix. |
| `UJ-17.E29` | Secretary `UP-12` opens *Klassenrat* in the catalog; she and teacher `UP-04` call `EnrolStudents` for Lara Wenger and Tim Aebi via raw RPC (screens: `OfferingDetail`). | No *Schülerinnen und Schüler hinzufügen* and no *Ganze Klasse hinzufügen* action for her; `PERMISSION_DENIED` for both calls and nobody is enrolled. Her enrolment of one student on the student's behalf stays as in `UJ-17.S36`. |
| `UJ-17.E30` | `UP-09` enters the AHV number `756.1234.5678.90` for Nora Keller, the work number `044 abc` for Mirjam Keller, and saves Mirjam Keller's address without a postal code (screens: `PersonEdit`). | *"Die AHV-Nummer ist ungültig (Prüfziffer)."*, *"Bitte eine Telefonnummer eingeben."* and *"Postleitzahl fehlt."* next to the fields; nothing is saved. |
| `UJ-17.E31` | `UP-09` calls `SetSubjectColour` with the colour 13 through the raw RPC; secretary `UP-12` and teacher `UP-04` call it with the colour 3. | `INVALID_ARGUMENT` for 13 (the palette has 12); `PERMISSION_DENIED` for the secretary and the teacher; no subject changes. |
| `UJ-17.E32` | After `UJ-17.S64`, Simon Hunziker (neither teacher of Tim Aebi's offerings nor his coach) marks Tim *nicht da*; teacher `UP-04` requests the PDF of `UJ-17.S65`; Nora and `UP-01` request the PDF and the marks of `02.11.2026` and each call `SetNotThere` for Nora (new boards: DaySheet). | `PERMISSION_DENIED` for all of them; no mark is stored and no sheet is returned. |
| `UJ-17.E33` | `UP-12` marks Lara Wenger *nicht da* on Wed `2026-10-28` in the fixed block *Coaching*, and on `2026-12-21`, which lies after Epoch 2 and before Epoch 3 (new boards: DaySheet). | `FAILED_PRECONDITION` both times (*"Für einen festen Block kann nichts markiert werden."* once, *"Das Datum liegt in keiner Epoche."* for the date outside an epoch, the rule of `REQ-CUST-ACAD-035`); nothing is stored. |
| `UJ-17.E34` | On `2027-01-04` `UP-12` clicks *Blockzeiten als PDF* for Epoch 3, Wednesday, date `06.01.2027`, and Thursday, date `07.01.2027`; the setup of this step builds exactly these Epoch 3 offerings (not in the seed; the three Thursday ones as in `UJ-15` precondition 4): *Holzwerkstatt III* (Lukas Meier, Thu `13:45–15:15`, own time), *Zeichnen* (Ruth Ammann, Thu `14:30–15:00`, own time), *Schulgarten* (Simon Hunziker, Thu W4) and the self module *Vogelbeobachtung* (no fixed time); Tim Aebi's trial enrolment in *Holzwerkstatt III* was accepted by Lukas and is `CONFIRMED`; Elin Bucher's enrolment in *Schulgarten* is still `PENDING` (new boards: DaySheet, DaySheetPdf). | Wednesday: columns W1 `08:45–09:45` and W2 `10:00–11:00`, then the shaded column *Coaching* (`11:00–11:45`) with its label, and *Notizen* last. Thursday: columns W1 to W5 and *Notizen*; the teachers of Thursday offerings first, in alphabetical order (Ruth Ammann, Simon Hunziker, Lukas Meier), then the students by class and name; every participant of *Holzwerkstatt III* has the title with the real times *13:45–15:15* in both W4 and W5, every participant of *Zeichnen* in W5 only (*14:30–15:00* touches the end of W4); Tim Aebi's cell is marked *Schnuppern*; Elin's W4 cell is empty (only `CONFIRMED` enrolments are shown); *Vogelbeobachtung* is in no column (PNG check of every column). |
| `UJ-17.E35` | With `absences` on (Phase 6) and the marks of `UJ-17.S64`, Mirjam Keller reports Leo absent for Mon `2026-11-02` morning (as in `UJ-03.S1`); `UP-12` opens the marking list and the day sheet of `02.11.2026` and the absence list of that day (new boards: DaySheet). | The day sheet shows Leo's Monday offerings without *nicht da* and the marking list is unchanged (an absence never becomes a mark); the absence list holds Leo and not Lara, whose *nicht da* marks do not count as absences. |
| `UJ-17.E36` | On `2026-10-06` `UP-09` adds Elias Frei, grade 0 (playgroup), to *Basisstufe* and sets one student of *OS 8/9* to grade 12 (the voluntary 10th year); `UP-12` then prints the class list as in `UJ-17.S67` (screens: `PersonEdit`, `People`). | *Basisstufe* counts 11 and *OS 8/9* still 13; the subtotals read *Spielgruppe 1*, *Kindergarten 4*, *Primarschule 24* and *Orientierungsschule 27* (the grade-12 student counted with OS), and the last line *Total 56*. |
| `UJ-17.E37` | On `2026-10-12` `UP-09` opens *Robotik-Labor · G1* (full, 8 / 8), clicks *Schülerinnen und Schüler hinzufügen*, filters by the class *OS 7/8*, searches *Lara* and ticks Lara Wenger, searches *Tim* and ticks Tim Aebi, enters the reason *"Zweiter Roboter ist da"* and saves (screens: `OfferingDetail`). | The class filter lists only the students of *OS 7/8* and the search narrows them by name. Before saving both carry the warnings *"Das Angebot ist voll (8 / 8)."*, *Einschreibefenster geschlossen* and the rule warning *Ab OS 8* (`RULE_GRADE`: both are in OS 7); saved: both `CONFIRMED` with the *Override* chip and the reason, the offering reads *10 / 8*, one audit row each. |
| `UJ-17.E38` | `UP-09` renames the room *Werkraum* to *Holzwerkstatt* (`UJ-17.E28`) while Nora has *Meine Woche* open, where she is confirmed in *Holzwerkstatt I · G2* in that room (screens: `MyWeek`). | Within 2 s, without a reload, the block in Nora's *Meine Woche* shows *Holzwerkstatt*. |
| `UJ-17.E39` | After the rename of `UJ-17.E28`, a calendar client fetches Nora's week-plan feed (`UJ-15.S18`). | The events of *Holzwerkstatt I · G2* carry *Holzwerkstatt* as their location. |

