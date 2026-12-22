# Personas (`UP-01`–`UP-15`)

The canonical test personas for every integration and E2E test. All names, addresses and the school *Spiel-Schule* are fictitious.

## 1. Personas

| ID | Persona | Role(s) | Context | Device & login | Must be denied |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `UP-01` | Mirjam Keller | `GUARDIAN` | Mother of **Leo** (Primary 3) and **Nora** (OS 8); *Seefeldstrasse 42, 8008 Zürich* | iPhone + desktop; magic link → passkey | Other families, staff notes, audit logs, admin settings |
| `UP-02` | Reto & Sandra Wyss | `GUARDIAN` ×2 (shared custody) | **Mael** (Primary 4): Mon–Tue at Reto's (*Hofmatt*, no house number), Wed–Fri at Sandra's (*Bernstrasse 8, Thun*); 50/50 tuition | Reto: Android, Google. Sandra: iPhone, password + TOTP | Each other's invoices, bank data, private threads |
| `UP-03` | Nora Keller (14) | `STUDENT_OS` | OS grade 8, capable of judgement (Art. 16 ZGB); has a login because her grade is at or above the configured login grade (default OS). Coachee of `UP-04`, workload target 22–24 WS per epoch | School iPad; Microsoft + passkey | Sibling data, family invoices, other students |
| `UP-04` | Lukas Meier | `TEACHER` (coach) | Class teacher, coach (*Lernbegleitung*) of a group of students incl. Nora, teacher of several module offerings; 3 tabs | Desktop Firefox; password + passkey/TOTP | Finance, audit logs, health data of non-assigned students |
| `UP-05` | Elena Rossi | `KITCHEN_STAFF` | Head of kitchen, about 60 meals/day | Paired kitchen tablet; personal password + TOTP otherwise | Diagnoses, absence reasons, addresses, phones, invoices (except for her own staff meals), messages |
| `UP-06` | Beat Zimmermann | `BUS_DRIVER` | *Route Nord*, 10-min dead zone | Paired bus tablet (installed PWA) + trip PIN | Other routes, phones outside the trip, health, grades, finance |
| `UP-07` | Claudia Schmid | `CARE_STAFF` | Leads *Hort* and holiday care; duty phone `15:30–18:30` | Paired care tablet; personal password + TOTP otherwise | Contracts, academic records, audit logs |
| `UP-08` | Thomas Frei | `FINANCE_ADMIN` | Bursar, works with the fiduciary | Desktop; password + passkey | Health data, pedagogical notes, parent–teacher threads |
| `UP-09` | Dr. Karin Tobler | `SCHOOL_ADMIN` | Principal and administrator ("leadership" in the specs means this role); also a tester on the test instance | Laptop; Microsoft + TOTP/passkey | Altering GeBüV archives or the health-data access log |
| `UP-10` | Marc Bühler | `DPO_AUDITOR` | Data protection officer | Laptop; password + passkey | Any operational write |
| `UP-11` | Sarah Kunz | `TEACHER` (substitute) | Short-notice substitute, no own class | Android; magic link + TOTP | Anything outside an active substitution window; finance |
| `UP-12` | Andrea Brunner | `SECRETARY` | Front office `07:00–12:00`, admissions, master data | Desktop; password + passkey | Health beyond emergency cards, contracts/tariffs, bank imports, audit logs, roles, approving a recovery |
| `UP-13` | Sophie & Julien Dubois | `APPLICANT` → `GUARDIAN` | French-speaking, relocating; **Émile** (5), Kindergarten from `2027-08-16`, waitlisted | Applicant link (no account), then magic link → passkey | Other applicants, trial feedback, enrolled families |
| `UP-14` | Anna & Daniel Graf | Anna `GUARDIAN` (sole custody, payer); Daniel `GUARDIAN` + `info_only` | **Lina** (6, Kindergarten) lives with Anna; KESB pickup ban for Daniel | Anna: Android, Microsoft. Daniel: desktop, password | Daniel: acting for Lina, Anna's contact/invoices, the restriction record, pickup |
| `UP-15` | Ivo Steiner | `OPERATOR` (no app role) | Runs roll-outs, backups and `recover-admin` through the cluster (tag bumps, one-off Jobs) and CI | Terminal + hardware key | Any app login, decrypted personal data, audit contents |

## 2. People Without Accounts

| Person | Stored as | Notes |
| :--- | :--- | :--- |
| Students below the login grade (**Leo**, **Mael**, **Lina**, **Émile**) | `students` | No login below the configured grade (default OS); guardians build their epoch plan, and the coach (class teacher) or the office can enrol them on their behalf. |
| Authorised pickup persons (grandmother **Ruth Keller**) | `authorized_pickup_persons` | Name, relationship, phone, optional photo/ID note; kept by custodial guardians. |
| Emergency contacts | `emergency_contacts` | Prioritised; staff see them only in duty contexts. |
| Inquiry senders | `applicants` | Deleted after retention (`REQ-CUST-ADM-005`). |
| External therapists | `therapy_slots` (name + organisation) | On the child's schedule; no data access. |

---

## 3. Role × Capability Matrix (Authorization Source of Truth)

Source of the generated authorization test (`REQ-TECH-QA-008`). **✓** full · **◐** scoped (own children / assigned cohort / active window) · **R** read-only · **–** denied. Rows of disabled features are skipped ([ADR-24](../DECISIONS.md)); a disabled feature answers `UNIMPLEMENTED` for every role. **Every teacher reads the school and academic data of every student** (owner, 2026-12-11, [ADR-27](../DECISIONS.md), *Every teacher reads every student's school data*): the *R every …* cells of the teacher column come from that rule, and its restricted classes keep their narrower cells (health tier, the AHV number, payroll and staff data, billing, custody and the guardians' rights, consent-gated data). "School admin" is the role the specs also call leadership.

| Capability | Guardian | Info-only guardian | OS student | Teacher / Coach | Substitute | Secretary | Kitchen | Bus | Care | Finance | School admin | DPO | Applicant | Operator |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| View child schedule & calendar | ◐ | ◐ | ◐ own | R every student | ◐ window | ✓ | – | – | ◐ care | – | ✓ | – | – | – |
| Report / cancel absence | ◐ | – | – | ◐ roll call; R every student's absences with category and note | ◐ roll call | ✓ proxy | – | – | – | – | ✓ | – | – | – |
| Request leave / decide leave | ◐ request | – | – | – | – | – | – | – | – | – | ✓ decide | – | – | – |
| Request a schedule change (withdraw: only the guardian who sent it) | ◐ custody | – | – | – | – | – | – | – | – | – | ✓ decide | – | – | – |
| Epoch plan: build and submit | ◐ children without login; R others | R | ◐ own | ◐ on behalf (own coachees; accepts her own entry) | – | ✓ on behalf | – | – | – | – | ✓ on behalf | – | – | – |
| Change an epoch plan the coach confirmed (enrol, remove, undo, alternative, trial, self module; a removal below the minimum workload: the coach always at once without a reason, also after the window, with a hint (owner, 2026-12-18), the school admin with a reason, `REQ-CUST-ACAD-008`) | – (`plan_confirmed`; ask the coach) | – | – (`plan_confirmed`; ask the coach) | ◐ on behalf (own coachees); send it back; as the offering's teacher no removal (`plan_confirmed`) | – | ◐ enrol on behalf; no removal (`plan_confirmed`) | – | – | – | – | ✓ on behalf; send it back | – | – | – |
| Decide a trial: enrol it definitively or remove it (*Definitiv einschreiben*, *Ausschreiben*, `REQ-CUST-ACAD-021`) | ◐ children without login, while the plan is not confirmed | – | ◐ own, while the plan is not confirmed | ◐ own coachees; own offerings while the plan is not confirmed | – | – | – | – | – | – | ✓ | – | – | – |
| Confirm an epoch plan, send it back, set the target band of her level or an individual target (`REQ-CUST-ACAD-048`) | – | – | – | ◐ own coachees | – | – | – | – | – | – | ✓ | – | – | – |
| Coaching appointments: enter, change from a day on, remove (`REQ-CUST-ACAD-054`) | R own child | – | R own | ◐ own coachees (her deputy during her period); R the students she sees | – | R | – | – | – | – | ✓ all coaches | – | – | – |
| Coach list in any epoch: the plans of the own coachees in every epoch of every school year, past, current and future, also from before the coach change; which plans take actions: `REQ-CUST-ACAD-040`; a former coach reads them like every teacher | – | – | – | ◐ own coachees | – | – | – | – | – | – | ✓ | – | – | – |
| Decide a pending enrolment (accept / reject) | – | – | – | ◐ own offerings or own coachees | – | – | – | – | – | – | ✓ | – | – | – |
| Self modules: propose / decide | ◐ propose (children without login) | – | ◐ propose own | ◐ decide (own coachees) | – | – | – | – | – | – | ✓ | – | – | – |
| Epochs: catalog and offerings | R released of the child's grid, unlocked grids and the grids the school's rule shows to her grade (`REQ-CUST-ACAD-042`, `-043`) | R released of the child's grid, unlocked grids and the grids the school's rule shows to her grade | R released of the own grid, unlocked grids and the grids the school's rule shows to her grade | ◐ own (create, edit also when released and enrolled, release, copy, link as a series and mark *Nur für alle Epochen*; cancel without enrolments; mark *zählt nicht*; delete if never offered, else archive); R others | – | R | – | – | – | – | ✓ all | – | – | – |
| Timetable of all offerings of an epoch (view, PDF; `REQ-CUST-ACAD-059`; the setting whether families see it is a school setting) | R the child's grids, without participants, while the school shows it | R the child's grids, without participants, while the school shows it | R the own grids, without participants, while the school shows it | R every grid, with number and names of participants | – | R every grid, with number and names of participants | – | – | – | – | R every grid, with number and names of participants; ✓ setting | – | – | – |
| Narrow *Alle Module der Schule* and the offerings of an epoch to one level at one site (*Stufe und Standort*; a view setting kept per person, her class gives the default, `REQ-CUST-ACAD-049`; nobody is told, no audit row) | – | – | – | ✓ own choice | – | – (no filter) | – | – | – | – | ✓ own choice | – | – | – |
| Unlock the offerings of another level for one student (*Andere Stufe freischalten*: another grid that covers her class's site, for the school year of the plan, `REQ-CUST-ACAD-042`) | – | – | – | ◐ own coachees; R every student | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Unlock another level for several students in one step (the coach in *Coachees* for own coachees, the office in *Klassen und Coaches* for a class; for the current school year, `REQ-CUST-ACAD-044`) | – | – | – | ◐ own coachees | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Move, add to the waitlist, cancel an offering with enrolments, import the catalog (the draw is a job, nobody runs it) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Enrol several students at once (*Schülerinnen und Schüler hinzufügen*, *Ganze Klasse hinzufügen*, `REQ-CUST-ACAD-027`) | – | – | – | ◐ class teacher: students of the own class into any offering; coach: own coachees into any offering (also as a deputy); teacher of the offering: any students into own offerings | – | – | – | – | – | – | ✓ | – | – | – |
| Remove a student from one epoch of a whole-year series or from an epoch on (*Für diese Epoche abmelden*, *Aus der Reihe abmelden*; an epoch that has not ended, with a reason, `REQ-CUST-ACAD-047`) | – | – | – | ◐ own coachees (coach of the day, also her deputy); teacher of the offering: its participants, from epochs whose plan the coach has not confirmed | – | – | – | – | – | – | ✓ | – | – | – |
| `Withdraw` of an enrolment of a whole-year series (removing an epoch or stopping during the year as the family, `REQ-CUST-ACAD-047`) | – (`series_whole_year`; ask the coach) | – | – (`series_whole_year`; ask the coach) | – (`series_whole_year`; *Für diese Epoche abmelden* or *Aus der Reihe abmelden* instead) | – | – (`series_whole_year`) | – | – | – | – | – (`series_whole_year`; *Für diese Epoche abmelden* or *Aus der Reihe abmelden* instead) | – | – | – |
| Enrolment overview; reminder | – | – | – | R overview | – | R overview | – | – | – | – | ✓ | – | – | – |
| Participant lists and control sheet (view, CSV, PDF) | – | – | – | R every offering, with CSV and PDF download | ◐ window | R | – | – | – | – | ✓ | – | – | – |
| Day sheet *Blockzeiten* (PDF) | – | – | – | R | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Marking *nicht da* (per child, day and window) | – | – | – | ◐ own offerings' participants and own coachees | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Subject colours (settings) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| *Mein Ziel* of an epoch plan: write / view | ◐ write (children without login: every guardian with `custody` or `academic_view`, in every household); R others with `custody` or `academic_view` | – | ◐ own | R every student | – | – | – | – | – | – | ✓ | – | – | – |
| Module completion (with a participant's individual learning goals): record / view | R own children | – | R own | ◐ record own offerings and the self modules of own coachees; *Abmelden* after *Bitte abmelden* and *Eltern benachrichtigen* for own coachees (in the summer, when nobody is enrolled, the coach at the end of the school year that ended; a deputy only during her own period); R every student | – | – | – | – | – | – | ✓ | – | – | – |
| Offering feedback (*Rückmeldung*) and year summary (`REQ-CUST-ACAD-051`, `-052`): write / view | – | – | – | ◐ write own offerings (whoever runs an offering, care staff included, does so as one of its teachers with the teacher role and writes its feedback; the year summary: a teacher of the module's offerings that school year; the coach also changes her coachees' summaries); R every student | – | – | – | – | – | – | ✓ | – | – | – |
| Evaluation per level, and whether its reports show modules that do not count (`REQ-CUST-ACAD-051`): set | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Questions of the reflection (`REQ-CUST-ACAD-057`): set (whoever fills in or reads a reflection reads its questions with it) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Self-reflection: fill in / view | ◐ fill in (children without login: every guardian with `custody` or `academic_view`, in every household); R others | – | ◐ own | R every student | – | – | – | – | – | – | ✓ | – | – | – |
| Weekly and epoch reflection, self-module time log: write / view | ◐ write (children without login: every guardian with `custody` or `academic_view`, in every household); R others | – | ◐ own | R every student | – | – | – | – | – | – | ✓ | – | – | – |
| *My week* and the week plan PDF | ◐ | ◐ | ◐ own | R every student | – | – | – | – | – | – | ✓ | – | – | – |
| Plan of any student, read-only, in any epoch (*Wochenplan ansehen*: the coach's plan view without its actions, personal offerings included; `REQ-CUST-ACAD-041`) | – | – | – | R any student | – | – | – | – | – | – | ✓ | – | – | – |
| Epoch and year reports (view, PDF) | R own children (`custody` or `academic_view`) | – | R own | ◐ own coachees and, as deputy, the coach's (remark, group PDFs); R every student | – | – | – | – | – | – | ✓ | – | – | – |
| School statistics (whole school, per subject, grade filter); a teacher's students of the year | – | – | – | R | – | – | – | – | – | – | ✓ | – | – | – |
| Surveys (`epochs`): answer an offering or coach survey (one answer per student) | ◐ children without login | – | ◐ own | – | – | – | – | – | – | – | – | – | – | – |
| Surveys (`epochs`): open, remind, read who has answered (names) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Survey results after closing, whatever the number of answers (never who answered); the coach survey result only the coach and the school admin, for now; the *Umgebung* comments go only to the school admin, in random order, also in the CSV and PDF | – | – | – | ◐ own offerings and own coach result | – | – | – | – | – | – | ✓ | – | – | – |
| Own staff meal and the meal of a guest: sign up, cancel (`REQ-CUST-OPS-014`; signed in personally, never on a paired device) | – | – | – | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – | – |
| Meal / bus / care bookings | ◐ | – | – | – | ◐ manifest in window | ✓ | R count; ✓ menu | R manifest | ◐ care | ✓ meals; R bus and care billable | ✓ | – | – | – |
| Meals: percentage reduction, *Kulanz* | – | – | – | – | – | – | – | – | – | ✓ | ✓ | – | – | – |
| Meals: settings (prices, cutoff, periods, meal weekdays), one-time import | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Meals: staff and guest overview | – | – | – | – | – | ✓ | – | – | – | ✓ | ✓ | – | – | – |
| Shared devices: pair, list, revoke (step-up to pair) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Diet/allergen tags (minimised) | ◐ | – | ◐ own | ◐ | ◐ window | ◐ emergency card | ✓ tags only | – | ✓ | – | ✓ | – | – | – |
| Emergency card: allergy tag, emergency hint (health tier), emergency contacts in order | ◐ own children: keep (`custody`, health consent) | – | ◐ own (OS) | ◐ class teacher and coach | ◐ window | – (tag and contacts through their own rows) | – | – | – | – | ◐ need-to-know, with a reason | – | – | – |
| Full health profile (with the parents' note) & support plans (`REQ-CUST-GOV-004`, `REQ-CUST-ACAD-016`; staff with step-up, every access logged, a denied one too) | ◐ consent | – | ◐ own (OS) | ◐ consented; class teacher and coach (they also write the support plan) | – | – | – | – | – | – | ◐ need-to-know, with a reason | – | – | – |
| Close the to-do after a revoked health consent (the safety flag, `REQ-CUST-GOV-004`) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Incidents & medication (health tier) | ◐ own child | – | – | ◐ record, assigned | ◐ window | ◐ record incident | – | – | ◐ record, on duty | – | ◐ need-to-know | – | – | – |
| Guardian emergency phone numbers | – | – | – | ◐ | ◐ window | ✓ escalation | – | ◐ active trip | ◐ duty | – | ✓ | – | – | – |
| Pickup verification & restrictions | ◐ manage list | – | – | ◐ | ◐ window | ✓ | – | – | ✓ | – | ✓ | – | – | – |
| Pickup restriction (court or KESB): record, end; emergency authorization of a pickup: record (`REQ-CUST-SAFE-012`; the restricted person gets `NOT_FOUND`) | – | – | – | R assigned | R window | R | – | – | R on duty | – | ✓ | – | – | – |
| Early pickup: announce / record (`REQ-CUST-SAFE-003`) | ◐ announce (`custody`) | – | – | ◐ record, own class or offering, own coachees | ◐ record, window | ✓ | – | – | ◐ record, on duty | – | ✓ | – | – | – |
| Substitution of a class or a bus route: set, end (`REQ-CUST-OPS-012`) | – | – | – | R own | R own | R | – | R own | – | – | ✓ | – | – | – |
| Attendance overview of a class (counts without reasons, anonymous CSV; `REQ-CUST-SAFE-006`) | – | – | – | ◐ responsible adult: own class, else own coachees (`REQ-CUST-SAFE-001`) | ◐ window | R | – | – | – | – | ✓ | – | – | – |
| Printouts for an outage (`REQ-CUST-OPS-016`) | – | – | – | – | – | ✓ emergency cards with a step-up | ◐ kitchen list | – | – | – | ✓ | – | – | – |
| Settings of absences, bus, care and roll call | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Announcements: read; send, change, cancel, read receipts and the registration list (author and school admin only) | R | R | R | ◐ send | ◐ urgent | ✓ send | – | ◐ delay notice | ◐ care | – | ✓ | – | – | – |
| Register a child for an event, answer its options (`REQ-CUST-COMM-002`) | ◐ own children (`custody`) | – | – | – | – | – | – | – | – | – | – | – | – | – |
| Photo consent and consent forms: give, revoke, answer (`REQ-CUST-COMM-013`) | ◐ own children (`consent_authority`) | R own children | – | – (the author sees which tagged child has none) | – | R | – | – | – | – | R | – | – | – |
| Serial letters: write, preview, send, print | – | – | – | ◐ class teacher: guardians and students of the own class | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Serial letters: read the letters received (portal) | R own household | R only when included | R own | R staff letters; a class teacher also every letter sent to the own class | R staff letters | R | R staff letters | R staff letters | R staff letters | R staff letters | R | R staff letters | – | – |
| Chore lists (*Ämtli*): keep chores, assign, check | R own children | – | R own | ◐ keep, assign and check: the class teacher of the own class (a school without class teachers, as the partner school, has none); R every class, every teacher and care person (owner, 2026-12-18) | – | R | – | – | R | – | ✓ | – | – | – |
| Transport pass lists: enter and view | ◐ own children (`custody`) | – | ◐ own | R every student | – | ✓ | – | – | – | – | ✓ | – | – | – |
| School doctor and dentist checks: plan, mark, list (state only, no findings) | ◐ own children: view, excuse (`custody`) | – | – | R every class | – | ✓ | – | – | – | – | ✓ | – | – | – |
| 1:1 threads | ◐ | – | ◐ (OS) | ◐ | ◐ delegated | ◐ admin topics | – | ◐ on duty | ◐ on duty | ◐ finance topics | ✓ | – | – | – |
| Quiet hours and out-of-office with a delegate (`REQ-CUST-COMM-004`, `-014`) | – | – | – | ◐ own | ◐ own | – | – | – | – | – | ✓ school default | – | – | – |
| Volunteer shifts: sign up, swap, own household's hours; publish, enter over the places; year-end report with draft lines (`REQ-CUST-COMM-015`) | ◐ own household | – | – | – | – | R | – | – | – | R; ✓ report and drafts | ✓ | – | – | – |
| Class phone list (`REQ-CUST-COMM-017`) | ◐ classes of own children; own number | – | – | – | – | – | – | – | – | – | – | – | – | – |
| Conference booking | ◐ | – | – | ◐ publish | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Emergency broadcast / evacuation | R ack | R ack | R ack | ◐ headcount | ◐ headcount | ✓ call list | R ack | ◐ route | ◐ headcount | R ack | ✓ start | – | – | – |
| Invoices, QR-bills, payments, statements | ◐ billing flag | ◐ own share, when finance made him its debtor with a reason (`REQ-CUST-FIN-002`); nothing else of the contract or the child | – | ◐ own staff meals | ◐ own staff meals | ◐ own staff meals | ◐ own staff meals | ◐ own staff meals | ◐ own staff meals | ✓ | R | – | ◐ deposit | – |
| Tariffs, contracts with their care share, billing runs, bank import, manual payments, refunds, dunning, statements, finance reports, opening balances, accounting export (the school admin reads and downloads a batch, she creates none) | – | – | – | – | – | – | – | – | – | ✓ | R | – | – | – |
| Finance settings (creditor, accounts, payment term, dunning days, days of grace for instalments, account mapping, end of the fiscal year, childcare certificate, income bands) | – | – | – | – | – | – | – | – | – | ✓ step-up to change an account | R | – | – | – |
| Income declaration, its tax assessment and the level set from it (`REQ-CUST-FIN-014`; the reduced amount on the contract is visible without its reason) | ◐ own declaration (never the other debtor's) | – | – | – | – | – | – | – | – | ✓ step-up to set the level | – | – | – | – |
| Childcare cost certificate, one per child, year and debtor (`REQ-CUST-FIN-016`) | ◐ of the own share, with `billing` (never the other debtor's) | ◐ of the own share, as the row *Invoices* | – | – | – | – | – | – | – | ✓ | R | – | – | – |
| Payroll: settings and rates, pay profiles (also their one-time import), runs (prepare, recompute), correction runs, payment files (step-up), manual payments, withholding tax lists, run overviews, booking export, salary certificates, AHV list and insurers' list of all staff (`payroll`) | – | – | – | – | – | – | – | – | – | ✓ | ✓ | – | – | – |
| Approve a payroll run or a correction run (step-up) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Own payslips and salary certificates (`payroll`) | – | – | – | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – |
| Sibling application in the portal (`REQ-CUST-ADM-010`) | ◐ `custody` | – | – | – | – | – | – | – | – | – | – | – | – | – |
| Trial feedback: record / read (`REQ-CUST-ADM-003`) | – | – | – | ◐ children assigned to her, reads only her own | – | R | – | – | – | – | R | – | – | – |
| Admission settings and the deletion report of applicants (codes only) | – | – | – | – | – | – | – | – | – | – | ✓ | R report | – | – |
| Applicant pipeline (making, extending, declining and converting over the capacity: school admin only) | – | – | – | ◐ trial feedback | – | ✓ | – | – | – | R deposit | ✓ offer | – | ◐ own | – |
| Address of the own household from a date (`REQ-CUST-GOV-011`): enter / confirm (with `finance` on) | ◐ enter (`custody`, own household) | – | – | – | – | ✓ enter | – | – | – | ✓ confirm | ✓ enter | – | – | – |
| Withdrawal (`REQ-CUST-ADM-007`): request / confirm, checklist | ◐ request (`custody`) | – | – | – | – | ✓ request | – | – | – | – | ✓ confirm | – | – | – |
| Re-enrollment (`REQ-CUST-ADM-006`): answer / open, remind, extend | ◐ answer (`custody`) | – | – | – | – | R | – | – | – | – | ✓ | – | – | – |
| Repetition or skipping of a grade (`REQ-CUST-ADM-008`); school-year rollover (`REQ-CUST-ACAD-011`) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Consent to Microsoft 365 (`REQ-CUST-GOV-004`): give / revoke | ◐ `consent_authority`; from the co-deciding grade together with the student, revoke alone | – | ◐ own, from the co-deciding grade | – | – | – | – | – | – | – | R who has consented | – | – | – |
| Documents & learning reports (never a tax assessment: its own row) | ◐ | ◐ | ◐ own (OS) | ◐ author; R every student's released learning reports | – | ◐ confirmations | – | – | – | ◐ finance docs | ✓ | – | ◐ contract | – |
| Write a learning report (author: class teacher or coach; comment: a teacher the author asked) and the year report (coach, her deputy during her period), release them | – | – | – | ◐ | – | – | – | – | – | – | – | – | – | – |
| Roster import/sync, exports, pupil lists | – | – | – | – | – | ✓ | – | – | – | ◐ billing export | ✓ | – | – | – |
| Catalog import (modules and offerings from two files) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| People list, manual entry, local corrections, editing addresses and phone numbers and the statistics data (AHV number only here and in the statistics export), class list export, coach assignment, invitation waves | – | – | – | – | – | ✓ | – | – | – | – | ✓ | – | – | – |
| A student's person page, read-only (master data, class, coach, her address, the guardians with address, phone numbers and email, statistics data without the AHV number, the external ID and the list of local corrections (the fields show the corrected values); no account, no guardian rights, no action; `REQ-CUST-GOV-025`) | – | – | – | R every student | – | ✓ | – | – | – | – | ✓ | – | – | – |
| A student's level by hand from a day of the school year on (*Stufe ändern*, *Auf Klassenstufe zurücksetzen*, `REQ-CUST-GOV-028`) | – | – | – | ◐ own coachees | – | – | – | – | – | – | ✓ | – | – | – |
| Appoint a deputy for a coach for a date range, change or remove it (*Stellvertretung im Coaching*, `REQ-CUST-GOV-030`) | – | – | – | – | – | ✓ | – | – | – | – | ✓ | – | – | – |
| School settings, rooms, subjects (also the minimum of half-days, the template of the learning report and the sections of the year report), the school's levels and grade labels, classes (create, rename, archive, site, class teacher), time windows and time grids, the grades that also see a grid (*Auch sichtbar für*, `REQ-CUST-ACAD-043`), the *Arten* of a grid (label, *Modulform*, colour), the coaching settings of a grid (`REQ-CUST-ACAD-054`), the reminders of open completions (`REQ-CUST-ACAD-018`), epochs of the year | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Override a soft rule (table below) | – | – | – | ◐ own coachees, offerings, events | – | ◐ | – | – | ◐ | ◐ | ✓ | – | – | – |
| School theme | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Own account and notifications (sessions, second factor, further sign-in addresses and linked Google or Microsoft accounts, notification list and choices, own calendar links) | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – |
| Own API keys (create with a step-up, list, revoke; `REQ-TECH-SEC-014`), while the school's API access allows the role (`REQ-CUST-GOV-031`) | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – |
| API access of the school and every key of the school (list without the value, revoke; `REQ-CUST-GOV-031`) | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Calendar links of other people | – | – | – | – | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Feedback on the test instance | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – |
| Personal appearance | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – |
| Roles, staff lifecycle, guardian links and flags, account locks | – | – | – | – | – | ◐ contact changes; open a recovery | – | – | – | – | ✓ | – | – | – |
| Administrative audit trail | – | – | – | – | – | – | – | – | – | – | R | R | – | – |
| Health-data access log (`audit` schema) | – | – | – | – | – | – | – | – | – | – | – | R + verify | – | – |
| DSAR export (Art. 25/28 nDSG) | ◐ request own family | ◐ request own data | ◐ request own | – | – | – | – | – | – | – | ✓ request on behalf | ✓ release, tell a new date | – | – |
| Correction or deletion of data (`REQ-CUST-GOV-014`): request / decide | ◐ request own family | ◐ request own data | ◐ request own | – | – | – | – | – | – | – | – | ✓ decide | – | – |
| Retention periods (settings); retention report | – | – | – | – | – | – | – | – | – | – | ✓ set | R report | – | – |
| Processing register; privacy notice (`REQ-CUST-GOV-018`) | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ◐ acknowledge | ✓ publish the notice | ✓ register: edit, export | – | – |
| End all sessions, incident export and templates (`REQ-CUST-GOV-017`) | – | – | – | – | – | – | – | – | – | – | – | ✓ step-up | – | ✓ CLI (sessions) |
| Maintenance notice (`REQ-TECH-OPS-009`): announce / see | R | R | R | R | R | R | R | R | R | R | ✓ | R | – | – |
| Installation, upgrades, backups, `recover-admin`, feedback export | – | – | – | – | – | – | – | – | – | – | – | – | – | ✓ CLI |

### Soft Rules and Their Owners ([ADR-23](../DECISIONS.md), `REQ-CUST-GOV-021`)

Only the owner (and always the school admin, who sees every request in the office inbox) may resend a command with `override_reason`. Anyone else gets `PERMISSION_DENIED` for the override; their request is saved in `override_requests` and goes to the owner. An enrolment with a warning needs no override: it is saved as `PENDING`, and the deciders in the first row accept or reject it ([ADR-27](../DECISIONS.md)).

| Soft rule (warning) | Owner |
| :--- | :--- |
| On an enrolment: module rule not met (grade range, prerequisite, agreement), clash in a time window, enrolment window passed | Decided by the offering's teacher or the student's coach (own coachees) |
| Removing an enrolment after the enrolment window | The student's coach (own coachees), decided in the coachee's plan |
| Workload below the minimum (confirming a plan, or a removal from a confirmed plan) | The student's coach (own coachees); her removal from a confirmed plan needs no reason and shows only a hint, the school admin's needs a reason (owner, 2026-12-18) |
| Offering over its maximum (add a student with a reason; a maximum below the confirmed count) | The offering's teacher, decided in the participant list |
| Releasing an offering in a window in which its teacher already teaches (or in a booked room, `REQ-CUST-ACAD-017`) | The offering's teacher |
| A *Modulform* without weekly hours for a module that counts in confirmed plans of the running or a coming epoch (`REQ-CUST-ACAD-007`) | The module's author, with a reason |
| On a coaching appointment (`REQ-CUST-ACAD-054`): outside the windows *Coaching wählbar* of the grid, over the grid's *Höchstens pro Woche*, overlapping an enrolment, an offering of the coach or another appointment, or with no day outside the school holidays | The student's coach (own coachees; her deputy during her period), with a reason |
| Missing data in the statistics export (AHV number, nationality and the other fields of `REQ-CUST-ADM-011`), half-day minimum, schedule notice deadline, rollover checks, admissions capacity, offer expiry, a successor of a planned exit without the teacher role, overlapping epochs, a changed time window that is in use (offerings, self modules or coaching appointments), cancelling an offering with enrolments after the epoch started | School admin |
| Missing export data (people without an external ID in the enrolments export, pupils without a home municipality in the pupil lists) | Office (secretary, school admin) |
| Past-date absence, bus capacity | Secretary |
| Registration deadline of an event | The event's author (teacher or office) |
| Second conference for a child while separate slots are off; a guardian's overlapping conferences | The teacher of the slot (a second slot, entered by her); the guardian herself (the overlap) |
| Volunteer shift over its places | School admin |
| Information evening or trial day over its seats | Office (secretary, school admin) |
| Care capacity, lead time and cutoff | Care (`UP-07`) |
| *Kulanz* waiver, refund above the balance, debtor without an accepted share, a contract amount set by hand, a payment that may be entered twice, an accounting export with a charge type without an account | Finance |
| Approving a payroll run with warnings (no IBAN, an hourly person without hours, no AHV number, the BVG entry threshold reached without a BVG deduction, a birth year that contradicts the AHV status, a *Taggeld* line without daily sickness benefit insurance) | School admin |

A teacher decides or overrides only as coach of the student, as teacher of the offering or as author of the event; any other teacher gets `PERMISSION_DENIED`, and their request goes to that owner. A teacher's request to cancel an own offering that has enrolments goes to the school admin; changing it (time, room, teachers, places) is the teacher's own right, also with enrolments.

### Changes and Who Is Informed ([ADR-23](../DECISIONS.md), `REQ-CUST-COMM-005`)

Every change, decision, cancellation or override that affects other people writes a notice for each person in the right-hand column, in the same transaction: an entry in the notification list (what changed, before → after; who did it; the optional message) and, by the person's choice, the neutral email. The person who made the change gets none. This table is the only place that says who is told; a change that is missing here is a specification gap.

- **Family** = the student (with an own login) and the guardians with `custody` or `academic_view`, in every household. A notice about a child goes once per child, so a guardian of two children concerned gets two; a notice that names no child (the open window, the enrolment for the whole school year) goes once per person. An info-only guardian gets no notice about a child; when finance made him the debtor of a share, he is told about that share, as a debtor.
- **Coach** and **teachers** are the student's coach and the teachers of the offering concerned; no other teacher is told. The coach's deputy (`REQ-CUST-GOV-030`) is told only where a row names her; when she acts, the coach is told as when another person acts.
- **Live only** = every open client that may see it follows live; nobody gets a notice.
- A notice never carries health-tier data or an absence reason, its push text never names a child (also the notices of a grade rule, an unlock, a coach's deputy and an enrolment by staff), is never sent to a person a pickup restriction names, and is listed only while the person may still see its subject (for staff: while the student is enrolled, in the summer between two school years while she was on the last day of the one that ended).
- The rows under *Later features* fix the recipients now; the journeys of those features (`UJ-03`–`UJ-10`) assert the notices when their phase starts.

| Change | Who is informed |
| :--- | :--- |
| **Core** | |
| A student's coach changed (also by an offboarding, and on the first day of her next enrollment when it names another coach, [ADR-27](../DECISIONS.md) *Coach*; a student left without a coach counts as a change) | Family, the old and the new coach, and the old coach's deputy during her period (owner, 2026-12-18); through the roster import nobody (row *Master data corrected by the office, roster sync, …*) |
| A deputy for a coach appointed, its dates or its deputy changed, or removed (`REQ-CUST-GOV-030`; the end of its period tells nobody) | The deputy (the old one only when her days change: a hand-over that starts after her last day tells her nothing; and the new one), the coach and the family of each of the coach's coachees, with who is responsible from and to which day |
| The class teacher of a class set or changed in the settings (`REQ-CUST-GOV-029`; no coach data changes; a student without an own coach assignment has the class teacher as coach by default, [DATA-MODEL §2](../architecture/DATA-MODEL.md), so for her the row above applies) | The old and the new class teacher |
| A guardian linked to a child, the guardian's flags changed, the link removed | That guardian only (also an info-only guardian: it is about the own access); finance gets the task *Vertrag prüfen* when a debtor's rights change (with `finance` on), without the reason |
| A pickup restriction recorded, changed or ended (`REQ-CUST-SAFE-012`) | Nobody by notice: staff views show the red banner live; the restricted person never learns of it, not in a view, a notice or a data export |
| The sign-in email changed with *E-Mail ändern* (`REQ-CUST-GOV-011`) | The person, by email in any case (not mutable) to the old and the new address; the old one can stop the change for 24 h |
| The address of a household entered or changed (`REQ-CUST-GOV-011`) | Finance (to-do and a notice, with `finance` on), the school admin (the task *Haltestelle prüfen*, with `bus` on), and the guardians of that household when the office entered it; never the other household. Finance confirms: the row *Invoice …, address confirmed* below |
| A recovery opened / approved or declined | School admins who can approve it: to-do list live and a notice / the opener (the person herself: next row) |
| An exit of a staff member planned, changed or lifted | That person and the successor (the old one too when the successor changes); on the day itself the successor gets what she took over, and the rows for a changed coach and a changed teacher apply |
| Roles changed; account locked or unlocked; second factor reset by a recovery | The person; by email in any case (not mutable); after `recover-admin` also the DPO by email (`UJ-11.S16`) |
| A language or a sign-in method switched off | The users who used it: a language by a notice with its neutral email, in the default language they have from then on; a sign-in method by a notice and an email of its own that names the sign-in link as the way in (not mutable). Whoever has not accepted the invitation yet is told nothing |
| A password set or replaced, or a second factor added by a guardian or student, on the own account | The person, by email in any case (not mutable), with what to do if it was not her (`UJ-11.S12`, `UJ-11.S14`) |
| A sign-in address or a Google or Microsoft account added to or removed from the own account | The person only, by email in any case (not mutable) to every sign-in address the account had before the change, a removed one included, with what to do if it was not her (`UJ-11.S19`–`S21`); nobody else, also not when the address or provider account belongs to another account (`UJ-11.E19`, `E22`) |
| A personal API key created (`REQ-TECH-SEC-014`) | The person, by email in any case (not mutable): the name, the expiry and what to do if it was not her |
| A personal API key revoked by the school admin (`REQ-CUST-GOV-031`; revoked by the person herself: nobody) | The person (notice and email: the key's name and who revoked it) |
| The school's API access switched off or narrowed to the staff (`REQ-CUST-GOV-031`) | Each person with a valid key that stops working (notice and neutral email); switched on or widened: nobody |
| Calendar link renewed by the office (created: nobody) | The person (for a student: the guardians with custody or academic view, and the student with a login) |
| Override request approved or declined | The requester; an approved command then follows its own row (a removal after the window: the student's circle and the offering's teachers, without the requester, who has the decision notice; a place over the maximum: the student's circle and the offering's teachers, as an enrolment by staff, without the requester) |
| Offerings created, copied or imported for a teacher by someone else; a teacher added to or removed from an offering; the lead and the second teacher swap their places | That teacher, and the owner of the module (catalog import); one notice per run; a swap tells both, one notice each |
| Master data corrected by the office, roster sync (also where a new class or class teacher changes a student's coach), school name and short name, privacy notice address, school year and holidays (also the next school year), a sign-in method switched on, the login grade and the Microsoft 365 grade, sites, the travel time between sites and the site of a class or room, rooms, subjects, workload bands of a level, whether families see the timetable of all offerings, unused time windows, time grids and their site and level, the school's levels and their grades, the grade labels (a student's views redraw on her new grid; no time of an offering changes), a class created, renamed, archived or restored, theme | Live only, with an audit row (the office sees the sync report; students the login grade reaches get their invitation with a wave, `UJ-17.S14`) |
| A student assigned to or removed from a chore | Family; the class teacher when the school admin did it (a check is live only) |
| A transport pass entered or changed by the office | Family (a pass the family entered itself: live only) |
| A school doctor or dentist round planned or its date changed | Families of the classes (kind and date only; no child, no class, no state) |
| A check entry marked *erfolgt* by the office, *entschuldigt* by a guardian, or removed when the student leaves the class or the school; added by a class change: the joining family gets the round's notice (kind and date only) | Marked, removed or added: live (the office's and the guardian's views follow); removed: nobody is told; no email, no push except the joining family's round notice; only the state and the date are stored |
| A serial letter sent | Each recipient (notice and neutral email); the sender gets none |
| Another level unlocked for a student, also for several at once, or the unlock removed (`REQ-CUST-ACAD-042`, `-044`) | Family, and the coach when someone else did it (several at once: each such coach one notice per run naming her students) |
| A student's level set by hand or reset (`REQ-CUST-GOV-028`; at once, with the day it holds from, also for a later day; a reset to a grade without a level says that she has no level of her own) | Family, and the coach when someone else did it |
| A grade added to or removed from the grades that also see a grid (*Auch sichtbar für*, `REQ-CUST-ACAD-043`) | The family of each student who sees the grid's offerings because of the change, or no longer sees them (her enrolments stay), once for each school year in which it changes, with the outcome and the grade of that year; nobody else; a new school year that brings a student into or out of such a grade tells nobody |
| *Nicht da* mark set or removed; a goal (*Mein Ziel*) saved; a subject colour changed; a kind (*Art*) of a grid added, renamed, recoloured or removed | Live only (staff and family views follow; nobody is told; families do not see the marks) |
| **`epochs`** | |
| The enrolment window opens, or the enrolment for the whole school year opens on the date the school admin set (`REQ-CUST-ACAD-045`); the admin's reminder | Students with a login and their guardians with custody or academic view, never an information-only one (reminder: only those whose plan is missing or a draft, each student through her own account and those guardians; for a submitted plan its coach, once) |
| Dates, enrolment window or closing week of an epoch with released offerings changed | Students with a login, guardians and teachers |
| A time window that offerings, self modules or coaching appointments use changed; time, room or teachers of a released offering changed | Families of the enrolled students and of the students whose self module holds the window (any state), the students of the coaching appointments in it and, where the grid's *Eltern benachrichtigen* is on, their guardians with academic view, their coaches, the coaches of those appointments, the offering's teachers (old and new), each person once; a teacher who is added or removed, or who changes her place, gets the teacher notice instead, and the change as well when she is the coach or a guardian of an enrolled student (the new time and room for the child) |
| Offering cancelled (with enrolments only by the school admin; its enrolments end and the window is free again) | Families of the enrolled students, their coaches, the offering's teachers, each person once (a teacher who coaches or is a guardian of an enrolled student gets the family's notice only) |
| *Modulform* of a module changed to one without weekly hours, when confirmed plans of the running or a coming epoch lose them | The students of these plans, their guardians with custody or academic view and their coaches, each person once: module, epochs and the weekly hours so far; never the person who changed it |
| Personal offering released | That student's family and coach |
| Offering released; topic, *Art*, week programme, pass mark, places, module texts, rules, *Modulform* (without a loss of weekly hours in a confirmed plan) or *Art* of a module changed; draft changed; a series linked, changed, dissolved or marked *Nur für alle Epochen* (a whole-year series with enrolments changed or dissolved: its own row below); the date of the enrolment for the whole school year set or removed; a module marked *zählt nicht*, deleted, archived or restored | Live only |
| Plan submitted; enrolment waiting for a decision; self-module proposal or resubmission | The deciders (coach, the offering's teachers, and the coach's deputy during her period): to-do list live and a notice |
| Removal request after the window (a plan that is not confirmed) | The student's coach of the day and the coach's deputy during her period: to-do list live and a notice; the school admin sees it live in *Anfragen* (slice 2D.4) |
| Request for a place over the maximum | The offering's teachers: to-do list live and a notice; the school admin sees it live in *Anfragen* (slice 2D.4) |
| Pending enrolment accepted, put on the waitlist or rejected | Family (the comment included); the coach when someone else decided; the offering's teachers live |
| A student removed from one epoch of a whole-year series or from an epoch on (`REQ-CUST-ACAD-047`) | Family, the coach and the offering's teachers, each once, naming who did it, with the epochs and the reason; the person who did it is not told |
| An offering of a later epoch added to a whole-year series with enrolments, which enrols its students in it (`REQ-CUST-ACAD-047`) | Family and coach of each student enrolled, with the epoch, the time and who did it; the offering's teachers live |
| An offering removed from a whole-year series with enrolments, its mark *Nur für alle Epochen* cleared or the series dissolved (the enrolments stay as plain ones, `REQ-CUST-ACAD-047`) | Family and coach of each student enrolled and the teachers of the series' offerings, each once, with the offerings concerned and who did it; the person who did it is not told |
| Enrolment added, removed or moved by staff, or a plan submitted by staff (on behalf, a series in one action, several at once, over the maximum, waitlist, other group, approved removal, a removal from a confirmed plan (with the school admin's reason), a trial enrolled definitively or removed, `REQ-CUST-ACAD-021`) | Family, coach, the teachers of the offerings concerned (several at once: the teachers one notice per run, never the person who made the run (the school admin, a class teacher, a coach or a teacher of the offering), which also stands for the coach's notices of a teacher who coaches some of the students; a plan submitted on behalf: family and coach, who submitted it) |
| The student's or guardian's own changes while the window is open (enrol, start a trial, remove, undo, withdraw a pending enrolment, enrol a trial definitively or remove it) | Live only (the coach's and the teachers' lists follow) |
| A trial still undecided at the end of the epoch's first week (`REQ-CUST-ACAD-021`; a job, once per epoch) | The student's coach, and her deputy during her period: one notice listing her coachees and their offerings; nobody else |
| Seven days before an epoch starts, coachees without a confirmed plan for it (`REQ-CUST-ACAD-012`; a job, once per epoch) | The coach, and her deputy during her period: one notice naming the coachees; nobody else |
| A student's or guardian's change returns a submitted plan to a draft (a confirmed plan refuses the change and nobody is told) | The coach |
| Draw at window close, also the one draw of a whole-year series (one result notice per student for all its offerings; requests that all fit are confirmed without a lottery, with the plain confirmation notice of an accepted enrolment); promotion from the waitlist (a freed place, or a maximum raised or removed) | Family (result); the coach for a student left without a place and for a promotion; for a promotion also the teachers of the offerings concerned (`UJ-17.S41`), never the person whose change freed the place |
| Plan confirmed or sent back; target band or individual target changed | Family; the coach when the school admin or the coach's deputy did it |
| Self module proposed or resubmitted by staff on a student's behalf | Family and coach |
| Self module approved or sent back for revision | Family; the coach when the school admin or the coach's deputy decided |
| Completion recorded or changed (any status, an upgrade, a late entry) | Live only; the one notice per epoch below |
| Every module of a student's epoch has a status (`REQ-CUST-ACAD-018`) | The student and her coach: one notice; never the person whose entry completed the set |
| The coach (or her deputy) clicks *Eltern benachrichtigen* for a coachee | The guardians with `custody` or `academic_view`, at most once per epoch |
| First day of the next epoch, for the last epoch of a school year the first epoch of the next school year once it is saved (a job, once per epoch) | Whoever of the student, her coach and her guardians has not been told of that epoch's completions yet, with the state then; a student on a feedback level gets no completion notices |
| *Bitte abmelden* recorded on a completion sheet | The student's coach, and her deputy during her period (a notice and the to-do *Abmelden*); the family only when the coach removes the enrolment |
| Completions or feedback still open on the days of the school's reminders (none to three; by default 7 days after the closing week, 14 days after that and 7 days before the next epoch; `REQ-CUST-ACAD-018`; a job each, once per epoch) | Each offering's teacher with open entries, and the coach for an open self-module completion; nobody else |
| Offering feedback (*Rückmeldung*) saved | Live only (the coach and every teacher read it; never the family) |
| Year summary (*Jahreszusammenfassung*) changed by another person than its last writer | Its last writer; never the family |
| Evaluation of a level changed (*Abschlussblatt*, *Rückmeldung*, *Rückmeldung, im Jahresbericht*); modules that do not count shown on its reports or not | Nobody (audit row; open views follow live) |
| Reminders of open completions changed (number and days) | Nobody (audit row; the days still to come move) |
| Coach's remark on a report saved | Family |
| Individual learning goals of a participant set, changed or reset | Family and the coach (never the person who made the change) |
| The questions of the reflection changed (`REQ-CUST-ACAD-057`) | Nobody (audit row; open reflections without an answer follow live, answered ones keep their questions) |
| Self-reflection, weekly or epoch reflection, or a self-module time entry saved | Live only (the coach sees them; the offering's teachers see the module self-reflection) |
| A coaching appointment entered, changed (time, repetition, days, students) or removed (`REQ-CUST-ACAD-054`; a change of the note alone tells nobody) | Each student it adds, removes or moves (old → new, the coach's name); her guardians with academic view where the grid's *Eltern benachrichtigen* is on, (where it is off, only the student, also one without a login) |
| The coaching settings of a time grid changed (`REQ-CUST-ACAD-054`) | Live only (existing appointments stay; a new or changed one follows the new settings) |
| Survey opened; the admin's reminder | Students with a login and guardians of children without one (reminder: those who have not answered) |
| Survey results available after closing | The offering's teachers or the coach; nobody else, and never a name |
| **Later features** | |
| Schedule change requested | School admins: to-do list live and a notice; withdrawn: live only |
| Minimum of half-days, template of the learning report, sections of the year report changed | Nobody (audit row) |
| Schedule change approved or rejected; repetition or skipping set, changed or cancelled; rollover run (new class and grade) | Guardians with `custody`, the class teacher and the coach (old and new) |
| Absence reported, changed or cancelled by one guardian or by the office; leave decided | The other guardians with `custody`, never the reason; staff views live |
| Meal, bus or care booking changed by staff; waitlist promotion; overbooking; meal reduction; *Kulanz* | The guardians of that booking (the reduction and the waiver: guardians with `billing`; never the reason) |
| A guardian's own meal subscription or single-day meal change; a staff or guest meal; the weekly menu published or changed; the lunch settings changed | Live only (the kitchen count and the other guardians' views follow) |
| Shared device paired or revoked | Nobody (audit trail; the device shows it) |
| A ride exception or an own care booking or cancellation by a guardian | Live only (manifest and care roster follow) |
| A bus trip delayed or cancelled (`REQ-CUST-OPS-015`) | The guardians of today's riders of that trip, without a child's name; a cancelled trip also the office; the notice ends with the trip |
| A child's pickup list or *darf allein gehen* changed by a guardian | The other guardians with `custody`; care and teachers live |
| A child picked up, checked in or going home alone | Live only (her guardians see it) |
| An emergency authorization asked for, given or refused | The school admin (asked for) and whoever asked (the decision), live and as a notice; the guardians live |
| A pickup restriction recorded or ended | Staff views live; nobody gets a notice, the restricted person learns nothing |
| Early pickup announced or withdrawn | The responsible adult of the class (`REQ-CUST-SAFE-001`; a substitute during her period) |
| Leave requested | The school admin |
| Alert that a child is missing; the case escalated or closed (`REQ-CUST-SAFE-002`) | Guardians with `custody` (info-only only when the school switches it on), not mutable; on escalation the office; on closing both |
| Roll call missing at the deadline | The teacher of the lesson, for a class its responsible adult (a substitute during her period), and the office |
| Emergency broadcast | Everyone in the audience, in her language, not mutable |
| Evacuation started or ended | Everyone who supervises children at that moment |
| Medication plan entered or changed; a dose not recorded | The care staff on duty, without the child and the drug; a recorded dose: live only |
| Settings of absences, bus, care and roll call changed | Nobody (audit row) |
| Substitution set or ended | The substitute and the person replaced |
| Announcement or event published; reminder to unread households | The guardians of the audience with `custody` or `academic_view` (and its OS students with a login); the reminder only the households that have not opened it |
| Registration for an event entered or changed in time; consent form answered; photo tagged | Live only (the author's list) |
| Registration after the deadline: asked / decided | The event's author: to-do list live and a notice / the guardians of the child with `custody`, with the reason |
| Event changed or cancelled | The registered families |
| Message delivered in a thread | The other participants of the thread (after the quiet hours of each; an urgent one the person on duty at once) |
| Out-of-office set, changed or ended | The delegate (and the teacher at the end); guardians get the auto-reply once per thread |
| The school's quiet hours changed | Teachers without own hours |
| Conference slots published | The guardians who may book |
| Conference slot changed or cancelled by the teacher / booked, joined or cancelled by a guardian | The guardians booked / the teacher, and on joining the guardian already booked |
| Volunteer shift published / changed or cancelled / sign-up or swap / request over the places decided or a household entered by the school admin | All guardians with `custody` / the households signed up / live only / that household, with the reason |
| Year-end draft lines for missing volunteer hours created; phone number shared or withdrawn | Nobody (the invoice shows the line; the list follows live) |
| Invoice, credit note, dunning stage, statement of account, payment plan, refund, address confirmed | The debtor of that share only: its guardians with `billing`, a person finance made its debtor with a reason (also an info-only guardian), or the staff member who owes her staff meals; a statement sent by email with the PDF attached goes to each of them |
| Manual payment entered or reversed; bank file imported; dunning hold set or lifted; carry-over at the year change | Live only (the family's finance view follows; the next invoice or statement shows it) |
| Opening balances or meal subscriptions imported | Nobody (the office reads the import report, like a roster sync) |
| A contract's monthly amount, its shares or its first or last billed month set by finance; a tariff's amount or billable months changed | The debtors of the contracts it changes (as in the row *Invoice …*), each about the own share only (old → new), without an amount in the email |
| Income declaration submitted (`REQ-CUST-FIN-014`) | Finance: to-do list live and a notice; nobody else |
| Level set from an income declaration (`REQ-CUST-FIN-014`) | The declaring guardian only, without the income; the other debtor is not told and sees nothing of it |
| Finance settings (the row *Finance settings* of the matrix) or the care share on a contract changed | Nobody (audit row; issued invoices stay as they are) |
| A teacher asked to comment on a learning report / her comment sent | That teacher / the author |
| Learning report or year report released, also a new version; incident recorded | Guardians with `custody` or `academic_view` (a report also the student with an own login), without the content; the info-only guardian finds the report in her documents without a notice; an incident notice has no details |
| Support plan created or changed | Guardians with `custody`, the class teacher and the coach (never the person who changed it): that it changed, never what |
| Inquiry or sibling application received; application withdrawn or offer declined by the family; request after an expired offer | The office: board live and a notice |
| Information evening or trial day moved or cancelled; applicant entered over the seats | The families booked, by email with a new calendar invitation; the teacher of the trial day |
| Offer made or extended, application decided (declined, put on the waitlist, converted) | The applicant's or custodial guardians (applicants by email) |
| Applicant state set by the office; admission settings changed; applicants deleted by the nightly job | Live only (the family's page shows the state; the deletion report lists codes) |
| Withdrawal requested; confirmed (`REQ-CUST-ADM-007`; also its last day changed) | Requested: the school admin (to-do list live and a notice). Confirmed: the guardians with `custody`, the class teacher, the coach (and her deputy during her period) and the teachers of the student's offerings, with the last day, never the reason; an info-only guardian is not told; the entry of a check round is removed without a notice |
| Re-enrollment opened; its reminder; a wish sent (`REQ-CUST-ADM-006`) | Opened: the guardians with `custody` of the households asked. Reminder: those of the households without an answer. A wish: the school admin live (overview and rollover preview) |
| Microsoft 365 consent given or revoked by one of the two | The other one (guardian or student); on a revocation also the teachers of the teams the student leaves |
| Health consent revoked | The requester only, with what stays visible (`REQ-CUST-GOV-004`). While the flag of a life-threatening allergy stays, the school admins have the follow-up task (to-do list live and a notice that names the student and no health detail); when it is closed, the guardian who revoked |
| Data export or correction and deletion requested; released, answered or given a new date | Requested: the DPO (to-do list live and a notice). Then the requester only |
| New version of a document in a student's repository (`REQ-CUST-GOV-002`) | Whoever may read it in the family: the guardians with `custody` or `academic_view`, and the student with a login |
| Privacy notice published; maintenance announced; all sessions ended; retention periods changed | Nobody by notice: everybody acknowledges the notice at the next sign-in or at once, sees the maintenance banner, or signs in again |
| **`payroll`** ([ADR-28](../DECISIONS.md)) | |
| Payroll run or correction run approved (payslip ready); salary certificate issued or re-issued | Each person paid in it, about the own payslip or certificate only; the notice and the email carry no amount |
| Run started or recomputed (until it is approved); one-off lines, hours, rates, payroll settings or pay profiles changed; pay profiles imported; a manual payment recorded | Live only (finance and the school admin; the person sees the result on the next payslip, the salary itself is agreed outside the system) |

### Notes

- **Coach** ([ADR-27](../DECISIONS.md)): "own coachees" are the students whose coach is the teacher (the coach fact of [ADR-27](../DECISIONS.md) *Coach*; before her coming enrollment starts, only for the cells that read *own coachees*, never the health tier or another *assigned* cell) and, from the first to the last day of her period as a coach's deputy (`REQ-CUST-GOV-030`), that coach's coachees on that day (only for the cells that read *own coachees*, never for the health tier or another *assigned* cell); "own offerings" are the module offerings the teacher is assigned to; "own modules" are the catalog modules the teacher created (`modules.owner_user_id`). A teacher may offer any catalog module, with themselves as its teacher. Draft offerings are visible only to their teachers, the office and the school admin. A personal offering (one student) is visible only to that student, the student's guardians and coach, its teachers, the office and the school admin, and read by every teacher; for everyone else it does not exist. A trial enrolment (*Schnuppern*) follows the rows of a regular one, except that it takes effect at once and is decided as the row *Decide a trial* says.
- **On behalf** (*Epoch plan: build and submit*): staff enrol, remove and submit for a student whose enrolment is active today or starts later (for one whose enrolment ended the plan stays readable, changing it is `PERMISSION_DENIED`); staff act only on epochs of the school year that holds today: enrolling in an epoch of any school year but the current one (earlier or later) and deciding on its enrolments is `FAILED_PRECONDITION` `year_over`, and the other actions cannot name such an epoch (`NOT_FOUND`), except *Abmelden* of what a teacher reported with *Bitte abmelden* in a school year that ended (`REQ-CUST-ACAD-018`); each is audited and told as the row of *Changes and who is informed* says. Staff do not choose an alternative for a limited offering or start a trial; these stay with the student and her guardians (`PERMISSION_DENIED` for staff, no control in the planner on behalf). A trial is decided as the row *Decide a trial* says. A staff member who is also a guardian of a student with a login keeps her staff rights for that student.
- **Payroll** ([ADR-28](../DECISIONS.md), `REQ-CUST-PAY-010`): a staff member sees only her own payslips and certificates, also when she holds the finance role for the school (her colleagues' data she sees in the finance views, which are audited). Finance prepares a run and the school admin approves it; a school admin who prepares a run herself approves it with the same step-up. A paired device never shows payroll data.
- **API keys** ([ADR-29](../DECISIONS.md), `REQ-TECH-SEC-014`): a call with a key is decided like a call of its person, with her roles of that moment (only those the key holds) and her facts, through the same cells; it never reaches the hard stops: step-up actions, the keys themselves, the live stream, the own sign-in methods, sessions and appearance, test-build feedback, the school's API access and sign-in settings, health-tier data and sealed fields (payroll, the AHV number) stay in the browser. A *Nur lesen* key reads only.
- **Mandatory MFA:** every staff role on personal sessions (`REQ-TECH-SEC-002`); step-up on top for sensitive actions (`REQ-TECH-SEC-010`).
- **Four-eyes recovery** (`REQ-CUST-GOV-012`): the secretary or an admin opens it, a different admin approves; a locked-out sole admin needs the operator's `recover-admin`.
- **Paired devices** (`REQ-CUST-GOV-020`): a kitchen, care or bus tablet session has exactly the ◐/R cells of its column for that view, plus its own appearance setting. No messaging except the bus delay notice and the duty inbox of the care tablet (urgent messages to the *Hort* while the duty runs: read and answer), no health-tier data (a dose of medication is recorded with the personal login), no other settings. Decisions with a reason (a care request over the capacity) need the personal login too, so the audit row names a person; a bus trip carries the driver whose trip PIN started it.
- **Test instance** ([ADR-25](../DECISIONS.md)): testers are real mailboxes bound to personas and log in normally; every signed-in persona can send feedback. Production has no feedback endpoint.
