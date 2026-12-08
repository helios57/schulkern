# User Journey `UJ-19`: School Life — Chore Lists, Pass Lists, School Checks, Serial Letters and Surveys

- **Actors:** `UP-12` (Secretary Andrea), `UP-09` (School Admin Karin), `UP-04` (Teacher and class teacher Lukas), `UP-01` (Mirjam Keller), `UP-02` (Reto and Sandra Wyss), `UP-03` (OS student Nora), `UP-14` (Anna and Daniel Graf), `UP-05` (Kitchen Elena), `UP-10` (DPO Marc), teachers Daniel Ryser, Simon Hunziker, Petra Lang and Ruth Ammann (synthetic colleagues)
- **Requirements:** `REQ-CUST-OPS-019`, `REQ-CUST-OPS-020`, `REQ-CUST-GOV-026`, `REQ-CUST-COMM-018`, `REQ-CUST-ACAD-032`, `REQ-CUST-ACAD-033`, `REQ-CUST-COMM-005`, `REQ-CUST-COMM-010`, `REQ-CUST-GOV-021`, `REQ-TECH-DB-007`, `REQ-TECH-QA-012`, `REQ-TECH-RPC-013`
- **Features:** core (Phase 1, milestone 1D): S1–S13, S19, S20, E1–E12, E19. Core + `epochs` (Phase 2, milestone 2H): S14–S18, E13–E15, E17, E18. `E16` was dropped (no minimum of answers).
- **Boards:** none of the screens is drawn yet. They are drawn before their slice starts ([design/README §6](../../design/README.md), *Boards to draw*): `ChoreList`, `PassList`, `CheckRounds`, `LetterComposer`, `LetterPdf`, `SurveyAdmin`, `SurveyAnswer`, `SurveyResults`. Until then the steps name them as *new boards*, and every step is a Go integration test on the real binary; `(screens: …)` will name the boards when they exist.
- **Phone (390 px):** none until the boards exist; then S2 (the class teacher's weekly check), S5, S8, S15 (the screens guardians and students use).
- **Preconditions:**
  1. *Spiel-Schule* as in `UJ-17` (the seeded roster of 55 students); today is `2026-10-06` (`clock.Clock`) unless a step sets another date; the local correction of `UJ-17.S5` applies (Nora's first name is *Nora*, the roster says *Norah*). In this journey Lukas Meier (`UP-04`) is class teacher of *3./4. Klasse* (9 students, among them Leo Keller, Primary 3, and Mael Wyss, Primary 4, no login), Daniel Ryser of *5./6. Klasse* (9 students); Petra Lang is class teacher of *OS 7/8* and coach of 11 students, Simon Hunziker class teacher of *OS 8/9*, Ruth Ammann has no class and teaches *Töpfern*.
  2. The two Primary classes hold 18 students in 18 households. The seed has no household column and no postal address: the journey's fixture groups the guardians of a student into one household, except Reto and Sandra Wyss, who live apart and form two households for Mael ([UJ-05](UJ-05-tuition-qrbill-and-reconciliation.md)); the siblings Levin and Ben Kaufmann share one household, Mirjam Keller's household also holds Norah (OS, not in this audience), and the fixture enters a postal address for each of the 18 households. Seventeen households have at least one guardian with an active account (25 accounts: Keller 1, Wyss 1 + 1, Nussbaum 2, Oberli 1, Pfister 2, Rüegg 2, Schär 1, Suter 2, Tanner 1, Vogel 2, Kaufmann 2, Widmer 1, Zaugg 1, Bieri 2, Dubach 1, Eggenberger 2); in the Zaugg household only Simone has an account, because the mail server rejected Thomas' address. The one household without any account is Favre's: Hélène Favre (`fr-CH`, *5./6. Klasse*) is not yet invited ([UJ-17](UJ-17-office-people-setup-and-enrolment.md), precondition 2), so it is reached by post only. The counts of S7, S10, S11, S12 and S19 are per household, notices and emails per account. All other guardians read `de-CH`.
  3. `UP-14`: Lina Graf (Kindergarten, class *Basisstufe*, added by hand as in `UJ-11.E13`, so the class holds the 10 students of the roster and Lina) lives with Anna (custody, billing); Daniel is info-only and named by a KESB pickup restriction ([PROFILES §3](../user-profiles/PROFILES.md)). The fixture also sets Marco Aeschlimann, the second guardian of Ben Aeschlimann (*Basisstufe*), to info-only; the other 16 guardians of the class (the 15 of the roster and Anna) have `custody` or `academic_view`.
  4. For the survey steps: Epoch 2 `[2026-10-26, 2026-12-19)`, closing week 14.–18.12.2026; 52 students have at least one confirmed enrolment (the 3 without a plan have none); Nora's confirmed offerings are the 13 modules of the fixture in `UJ-02`, among them *Holzwerkstatt II* (Lukas), *Theater* (Daniel Ryser) and *Geografie: Alpen* (Petra Lang); *Holzwerkstatt II* has 11 participants, *Töpfern* (Ruth Ammann) 3; Lukas has 10 coachees (Nora among them, Leo and Mael without a login), Petra Lang 11.

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary ([matrix](00-TRACEABILITY-MATRIX.md)). Mail goes to Mailpit in the journey runs (`SCHULKERN_ENV=development`).

## Scenarios: Chore Lists, Pass Lists, School Checks and Serial Letters (core)

### `UJ-19.S1` — Chores of a Class and Their Assignment
1. **Action:** On `2026-09-21` (school week 39) class teacher `UP-04` adds the chores *Tafel putzen*, *Pflanzen giessen* and *Znüni-Tisch abräumen* to *3./4. Klasse* and assigns Leo Keller to *Tafel putzen* for the weeks of `2026-09-21` to `2026-09-28` (weeks 39–40) and Mael Wyss to *Pflanzen giessen* for the weeks `2026-09-21` to `2026-10-05` (weeks 39–41); the autumn holidays (`2026-10-12` to `2026-10-23`, weeks 42–43) lie after both periods (new boards: ChoreList).
2. **Expected:** Both assignments are saved with their weeks; each chore shows its students. Mirjam Keller gets a notice *"Leo hat ein Ämtli: Tafel putzen (Wochen 39–40)"* and the neutral email; Reto and Sandra Wyss each get the notice for Mael; nobody else is told (class teacher is the actor, he gets none). Leo and Mael have no login: Mirjam's view of Leo lists only *Tafel putzen*, Reto's and Sandra's view of Mael only *Pflanzen giessen*.

### `UJ-19.S2` — The Weekly Check
1. **Action:** On `2026-09-28` (week 40) `UP-04` marks Leo's *Tafel putzen* for the week of `2026-09-21` *erledigt* and Mael's *Pflanzen giessen* for the same week *nicht erledigt*; he then tries the week of `2026-10-05` (week 41, inside Mael's period) for Mael (new boards: ChoreList).
2. **Expected:** The class view shows *erledigt* for Leo and *nicht erledigt* for Mael, with the counts of the school year (*"1 nicht erledigt"* beside Mael); Mirjam's account shows Leo's check live and no notice is written. The week of `2026-10-05` is refused (`FAILED_PRECONDITION`, *"Diese Woche ist noch nicht vorbei."*); nothing is saved.

### `UJ-19.S3` — Printout and Family View
1. **Action:** `UP-04` prints the weekly grid of *3./4. Klasse* and Mirjam opens her account (new boards: ChoreList).
2. **Expected:** The A4 portrait PDF lists the class's students in rows and the weeks `2026-09-21`–`2026-10-05` (39–41) in columns with the chores and the checks (*erledigt*, *nicht erledigt*, open); it is one page for 9 students. Mirjam sees only Leo's chores and checks, Reto and Sandra only Mael's.

### `UJ-19.S20` — Archiving a Chore
1. **Action:** `UP-04` removes *Pflanzen giessen* from the list of *3./4. Klasse*, which has a check for Mael (new boards: ChoreList).
2. **Expected:** The chore is archived, not deleted: it leaves the active list, stays in the view of past weeks and in the PDF of that period, and Reto and Sandra get a notice *"Mael: Ämtli Pflanzen giessen beendet"*; nobody else is told.

### `UJ-19.S4` — Pass Kinds and the Office Enters a Pass
1. **Action:** `UP-09` adds the pass kind *Jugendabo* to the three seeded kinds (*GA*, *Halbtax*, *Regionalabo*); `UP-12` enters for Nora Keller the pass *Halbtax*, valid until `2027-03-31`; `UP-09` then deletes the kind *Jugendabo*, on which no pass exists (new boards: PassList).
2. **Expected:** The kinds are saved; Nora's pass is listed; Mirjam and Nora get a notice *"Abo für Nora erfasst: Halbtax bis 31.03.2027"*. Deleting *Jugendabo* archives it instead (a kind is never deleted): it is no longer offered for new passes, while *Halbtax* stays on Nora's pass and on offer.

### `UJ-19.S5` — A Guardian Enters a Pass
1. **Action:** Mirjam opens Leo's page in her account and enters *Regionalabo*, valid until `2026-10-31` (new boards: PassList).
2. **Expected:** The pass is saved and shown with the mark *läuft ab* (25 days from today, within 30); nobody is told (live only), `UP-12` and `UP-04` see it in their lists. Reto may do the same for Mael; Mirjam cannot see or change Mael's passes.

### `UJ-19.S6` — The Pass List for an Excursion Day
1. **Action:** Reto has entered *Halbtax* for Mael (valid until `2027-03-31`) in his account. Leo's *Regionalabo* of S5 is still entered, valid until `2026-10-31`. The office has entered passes for the other seven students of *3./4. Klasse*: *Halbtax* for two, *Regionalabo* (valid until `2027-03-31`) for one, none for four. For an excursion on `2026-11-12` `UP-04` opens the pass list of *3./4. Klasse* with that date and downloads CSV and PDF (new boards: PassList).
2. **Expected:** Per student: Leo *abgelaufen (31.10.2026)*, Mael *Halbtax* and the others as entered; counts *"Halbtax 3 · Regionalabo 1 · abgelaufen 1 · keines 4"* for the 9 students. Without a date the list shows the passes valid today; CSV and PDF (A4 portrait) carry the same rows and counts and no pass number.

### `UJ-19.S7` — Plan a School Dentist Round
1. **Action:** `UP-09` plans a round *Schulzahnarzt* on `2026-11-10` for *3./4. Klasse* and *5./6. Klasse* (new boards: CheckRounds).
2. **Expected:** 18 entries *offen* exist (one per student). Of the 18 households the 17 with an account (25 accounts) get a notice *"Schulzahnarzt-Kontrolle am 10.11.2026"* and the neutral email, the Favre household gets nothing digital; the text names neither the child nor the class nor a state. The planning is in the administrative audit trail (kind, date, classes).

### `UJ-19.S8` — Excuse and Mark
1. **Action:** Mirjam sets Leo's entry *entschuldigt* (the child is checked by an own dentist) in her account; on `2026-11-10` `UP-12` marks 14 present students *erfolgt* (date `2026-11-10`) (new boards: CheckRounds).
2. **Expected:** The round shows *"erfolgt 14 · entschuldigt 1 · offen 3"*. Entries store only state and date (no text field exists); each change is in the audit trail with the field name and no value beyond the state. Mirjam sees only Leo's entry; Mirjam's own change tells nobody.

### `UJ-19.S9` — The List for the Dentist
1. **Action:** `UP-12` downloads the round's list as A4 portrait PDF and as CSV (new boards: CheckRounds).
2. **Expected:** One row per student of the 18 with name, birth date, class and state, grouped by class; no finding or result column. The downloads are in the audit trail. Class teacher `UP-04` can open the same list for *3./4. Klasse* only.

### `UJ-19.S10` — Write a Serial Letter and Preview the Recipients
1. **Action:** `UP-12` writes the letter *"Informationen Schulanfang Mittelstufe"* with a `de-CH` and a `fr-CH` text, the merge fields *Anrede* and *Vorname des Kindes*, the attachment `Stundenplan.pdf` (120 KB), audience guardians of *3./4. Klasse* and *5./6. Klasse* (custody or academic view), and opens the preview; she then types the field `{{Diagnose}}` into the text (new boards: LetterComposer).
2. **Expected:** The preview says *"18 Haushalte: 17 über Portal und E-Mail, 1 nur per Post"* and lists them (the Favre household as *nur per Post*, Mael in both of his households; a line with 0 is not shown); the draft is saved. The unknown field is refused at saving: *"Unbekanntes Feld: Diagnose"*; the allowed fields are listed.

### `UJ-19.S11` — Send the Letter
1. **Action:** `UP-12` confirms *Senden* (new boards: LetterComposer).
2. **Expected:** The letter is `SENT`: 25 notices (one per account of the 17 households) appear live in the recipients' lists (Mirjam's, Reto's, Sandra's), 25 neutral emails are in Mailpit (*"Neuer Brief der Schule"* with a link; no child, no name, no attachment); the letter and `Stundenplan.pdf` download in the portal. The sender sees *"17 gesendet · 1 nur Post"*; she gets no notice. A sent letter has no *Bearbeiten*, only *Kopie erstellen*.

### `UJ-19.S12` — Print the Letters
1. **Action:** `UP-12` downloads the print PDF in the two-sided mode (new boards: LetterPdf).
2. **Expected:** A4 portrait, 18 letters (every household has a postal address, the Favre household's too). Each letter starts on a new sheet with the address block for a window envelope and the salutation *Liebe Familie Keller*; a letter of three pages gets a blank fourth page, so no two households share a sheet; the attachment is not merged. In the one-sided mode no blank page is added.

### `UJ-19.S13` — A Letter to Staff
1. **Action:** `UP-09` sends *"Schulhausregeln"* to the audience staff with the role *Lehrperson* (new boards: LetterComposer).
2. **Expected:** The preview shows *"6 Personen"* (no households, no print mode); after sending, each of the six has the notice and the neutral email, `UP-04` among them; the sender gets none.

### `UJ-19.S19` — A Class Teacher Writes to the Own Class
1. **Action:** On `2026-10-13` class teacher `UP-04` writes the letter *"Elternabend 3./4. Klasse"* (`de-CH` text with the field *Vorname des Kindes*, no attachment); the audience offers only *3./4. Klasse*; he previews, sends and downloads the print PDF. Daniel Ryser (class teacher of *5./6. Klasse*) then opens his letters list (new boards: LetterComposer, LetterPdf).
2. **Expected:** The preview lists the 10 households of *3./4. Klasse* (Mael in both of his) with the reach count *"10 über Portal und E-Mail"*; the audience has no staff option and no other class. Sent: the 14 accounts of the 10 households (Mirjam, Reto and Sandra among them) get the notice and the neutral email, Lukas none. The print PDF holds only households of his class that have a postal address. Lukas sees the sent counts of his own letter and reads the earlier letter of `UJ-19.S11` too, since it went to households of his class. Daniel's list holds the letter of `UJ-19.S11` (it reached households of his class) and not *"Elternabend 3./4. Klasse"*.
## Scenarios: Surveys (core + `epochs`)

### `UJ-19.S14` — The School Admin Opens the Offering Survey
1. **Action:** On `2026-12-14` `UP-09` opens the offering survey of Epoch 2 from `2026-12-14` to `2026-12-18` (new boards: SurveyAdmin).
2. **Expected:** The survey is open. The 52 students with a confirmed enrolment (and the guardians of the children without a login) get a notice and the to-do entry *"Befragung Angebote"*; nobody else. The admin sees *"0 von 52 haben geantwortet"*; on `2026-12-16` her reminder reaches only those who have not answered.

### `UJ-19.S15` — A Student Answers
1. **Action:** Nora rates *Holzwerkstatt II* 5 with the comment *"Mehr Zeit an der Drechselbank wäre gut."*, *Theater* 4, *Geografie: Alpen* 3, leaves the other 10 of her 13 offerings unrated (a rating per offering is optional, `REQ-CUST-ACAD-032`), writes no comment on the surroundings and sends (new boards: SurveyAnswer).
2. **Expected:** The form lists all 13 offerings, three rated and ten left open; it says *"Deine Antworten sind anonym und können nach dem Senden nicht geändert werden. Bei wenigen Antworten können Bewertung und Kommentar erkennbar sein."*; after sending, Nora's entry reads *Abgeschickt*. The admin's participation count is *"1 von 52"* and lists everyone else by name as missing, but no screen, export or RPC connects Nora to an answer.

### `UJ-19.S16` — Results After Closing
1. **Action:** On `2026-12-19` (44 of 52 answered; 10 of the 11 *Holzwerkstatt II* participants, 2 of the 3 *Töpfern* participants) the survey has closed; `UP-04`, Ruth Ammann and `UP-09` open the results (new boards: SurveyResults).
2. **Expected:** At closing every teacher of an offering of Epoch 2 with at least one answer gets one notice *"Befragung Angebote: Ergebnisse liegen vor"* (no count, no name, no answer) and the neutral email, Lukas and Ruth Ammann among them; a teacher none of whose offerings has an answer gets none (her results page says *"0 Antworten"*); no student, guardian or admin is told. Lukas sees *Holzwerkstatt II*: *"10 Antworten · Durchschnitt 4,5"*, distribution 5★ 6 · 4★ 3 · 3★ 1 and the comments in random order, without names or times; he sees the offerings of his that have answers, among them *Holzwerkstatt II* and *Klassenrat* (the latter with its own aggregate), and no offering of another teacher. Ruth Ammann sees *Töpfern*: *"2 Antworten · Durchschnitt 4,0"*, distribution 5★ 1 · 3★ 1 and the comments in random order, and nothing of other offerings. The admin sees the same aggregates for all offerings, whatever the number of answers, and the CSV and PDF export without any student.

### `UJ-19.S17` — The Coach Survey
1. **Action:** On `2026-12-14` `UP-09` edits the five seeded statements (the second becomes *"Mein Coach nimmt sich Zeit für mich."*) and opens the coach survey for Epoch 2 until `2026-12-18`; Nora rates each statement 4 or 5 and comments *"Gute Gespräche."* (new boards: SurveyAdmin, SurveyAnswer).
2. **Expected:** Students with a coach (and guardians of children without a login) get the notice; Nora's answer is accepted once. The admin edits the texts in the four locales.

### `UJ-19.S18` — The Coach Sees the Result
1. **Action:** On `2026-12-19` (8 of Lukas's 10 coachees answered, 4 of Petra Lang's 11) the coach survey has closed; Lukas, Petra Lang and `UP-09` open the coach results (new boards: SurveyResults).
2. **Expected:** At closing Lukas and Petra Lang each get one notice *"Umfrage zum Coaching: Ergebnisse liegen vor"* (no count, no name, no answer) and the neutral email; `UP-09` gets none. Lukas sees *"8 von 10"*, the average and distribution per statement and the comments in random order; the admin sees the same for Lukas. Petra Lang sees *"4 von 11"* and for each statement the average and distribution (statement 1: 5★ 1 · 4★ 3, Durchschnitt 4,25) and the comments, and so does the admin, who also sees *"4 von 11 haben geantwortet"* for her; nobody else sees coach results (for now): students, guardians and other teachers get none.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-19.E1` | Daniel Ryser (class teacher of *5./6. Klasse*) assigns a chore in *3./4. Klasse* and checks one; `UP-04` assigns Simon Eggenberger of *5./6. Klasse* to *Tafel putzen*; `UP-09` assigns in both classes. | Daniel: `PERMISSION_DENIED`; `UP-04`: `FAILED_PRECONDITION` (*"Der Schüler gehört nicht zur Klasse."*); `UP-09` may; nothing is saved for the first two (new boards: ChoreList). |
| `UJ-19.E2` | `UP-04` assigns Leo *Tafel putzen* again for the weeks `2026-09-28` to `2026-10-05`, which overlaps his first assignment (week 40). | Warning *OVERLAP*; saved only with a reason, which is stored and audited; without it nothing is saved (new boards: ChoreList). |
| `UJ-19.E3` | `UP-12` enters a pass valid from `2026-11-01` until `2026-10-31`. | Refused: *"Das Enddatum liegt vor dem Beginn."*; nothing saved (new boards: PassList). |
| `UJ-19.E4` | Sandra (`UP-02`) enters a pass for Nora; Daniel Graf (info-only) enters one for Lina; Elena (`UP-05`) opens the pass list of a class. | `PERMISSION_DENIED` for all three; the list holds no data of the denied (new boards: PassList). |
| `UJ-19.E5` | Elena opens the round's list; Simon Hunziker opens *3./4. Klasse*'s list; Mirjam opens an entry of Mael; `UP-04` tries to set Leo's entry *erfolgt* through the raw RPC. | `PERMISSION_DENIED` each; the class teacher only reads (new boards: CheckRounds). |
| `UJ-19.E6` | After S7 and S8 the Mailpit email, the push text and the notice of the round are read. | They name the kind and the date only: no child, no class, no state, no result; the guardian's own excuse (S8) writes no notice and no email. |
| `UJ-19.E7` | After S7 a new student joins *3./4. Klasse* on `2026-10-20`, and Tobias Suter of the same class withdraws on `2026-10-27` with an open entry. | The new student gets an *offen* entry (19 entries), Tobias' entry is removed (back to 18); the new student's household gets the round's notice if it has an account; the counts follow (new boards: CheckRounds). |
| `UJ-19.E8` | In the preview of S10 the audience holds Hélène Favre (`fr-CH`), and the letter has only the `de-CH` text. | Warning *"1 Empfänger ohne Übersetzung (Französisch)"*; sending is allowed; she receives the `de-CH` text and the sent report counts it (new boards: LetterComposer). |
| `UJ-19.E9` | `UP-12` sends twice at once (same `idempotency_key`), then edits the sent letter through the raw RPC, then copies it. | One send: 25 notices, 25 emails; the edit is `FAILED_PRECONDITION`; the copy is a new draft with the same text and audience (new boards: LetterComposer). |
| `UJ-19.E10` | Lukas calls `LetterService.Send` with the raw RPC client for an audience of *5./6. Klasse* and for the audience staff; Ruth Ammann (no class) calls it for any audience; Mirjam opens the letter URL of another household. | `PERMISSION_DENIED`; HTTP 403; Mirjam's list holds only her own letters. |
| `UJ-19.E11` | `UP-12` writes a letter to class *Basisstufe*, once without and once with *auch Info-Eltern*. | Without: *"11 Haushalte, 16 Empfänger"*, Anna Graf alone for Lina; with: Marco Aeschlimann is added to Ben's household (*"11 Haushalte, 17 Empfänger"*); Daniel Graf is a recipient in neither case (pickup restriction) (new boards: LetterComposer). |
| `UJ-19.E12` | In a `SCHULKERN_ENV=test` run the guardian Esther Nussbaum has the address `esther.nussbaum@example.ch`; the letter of S11 is sent. | The recipient is listed *nicht gesendet (Testumgebung)* and `email_delivery_status` says *recorded*; no connection to an SMTP host is made; the portal notice is still written. |
| `UJ-19.E13` | Nora sends her answers a second time; Reto answers for Mael, then Sandra tries too. | `ALREADY_EXISTS` for Nora's second and for Sandra's attempt; Reto's answer counts once for Mael (new boards: SurveyAnswer). |
| `UJ-19.E14` | Nora answers for *Töpfern*, in which she has no confirmed enrolment; on `2026-12-19` she tries to answer *Theater* after closing. | `FAILED_PRECONDITION` both times; nothing is stored (new boards: SurveyAnswer). |
| `UJ-19.E15` | On `2026-12-16` Lukas opens the results; a student, Simon Hunziker and Ruth Ammann open the results of *Holzwerkstatt II*. | `FAILED_PRECONDITION` (*"Die Ergebnisse liegen nach Abschluss vor."*) for Lukas; after closing `PERMISSION_DENIED` for the student, Simon and Ruth (new boards: SurveyResults). |
| `UJ-19.E17` | After S16 and S18 a Go test reads the schema, the RPC responses and both exports of the survey. | `survey_answers` has no column naming the answering student or guardian, no time and no sequence, and a random key (for the coach survey `coach_user_id` names the rated coach, not the answering person); `GetSurveyResults` and the exports carry no student and no time; comments come in random order; an offering with a single answer returns that answer (no minimum) and still no student, time or sequence. |
| `UJ-19.E18` | In the coach survey of S17 `UP-09` has eight statements and adds a ninth. | Refused (*"Höchstens 8 Aussagen."*); the eight stay unchanged (new boards: SurveyAdmin). |
| `UJ-19.E19` | Before S10 the office deletes the postal address of the Favre household (Hélène Favre has no account yet); `UP-12` previews, sends and prints the letter. | The preview says *"18 Haushalte: 17 über Portal und E-Mail, 1 nicht erreichbar"* and names the Favre household as *nicht erreichbar* with the hint *"Einladen oder Adresse erfassen"*; sending is allowed, the sent report reads *"17 gesendet · 1 nicht erreichbar"*, and the print PDF holds 17 letters, none for the Favre household (new boards: LetterComposer, LetterPdf). |
