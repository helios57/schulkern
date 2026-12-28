# Glossary — Swiss School, Legal & Technical Terms

English is the working language; Swiss terms stay where a translation would lose meaning. Code uses the English column, the UI the localised term.

## School Domain

| Term (de-CH) | English / Code Name | Meaning |
| :--- | :--- | :--- |
| *Abholberechtigte* | `authorized_pickup_persons` | People allowed to pick up a child (e.g. grandparents), maintained by custodial guardians. |
| *Abholverbot* | `pickup_restrictions` | Decision of the KESB or a court that a person may not collect a child; the one word on every screen, no exception by the school (`REQ-CUST-SAFE-012`). |
| *Abmeldung* | `absence` | A parent's notice that a child will not attend (half-day, day or range). |
| *Anwesenheitsliste* · *Wer ist da* | attendance list (`core/onsite`) | Who is expected at a site in a part of the day: children, adults, visits, with the numbers per level (`REQ-CUST-SAFE-013`). The team checks in on the same page (next row). |
| *Check-in* · *Check-in-Liste* · *Präsenzkontrolle* | roll call (`safety.roll_calls`) | The list of a level at a site for a half-day: who has come, ticked by the team, finished with *Fertig* (`REQ-CUST-SAFE-001`). The one of a module on *Tagblatt* is a list of its own (`REQ-CUST-SAFE-016`). |
| *Belegung* | `student_weekly_schedules` | An welchen Halbtagen und Mittagen ein Kind in der Schule ist. Sie ist die Grundlage für das Schulgeld und für die Mittagsliste. (The half-days and middays a child is at school, per weekday, `REQ-CUST-ACAD-003`; the basis for the school fees and the lunch list.) In the other languages *demi-journées réservées*, *mezze giornate prenotate*, *booked half-days*. Never the modules she chose (*Einschreibung*). |
| *Übergang* | `overlap_minutes` | The minutes before and after a border of the school day in which a list also shows the people of the neighbouring part, *Eben noch da* and *Kommen gleich* (`REQ-CUST-GOV-054`, `REQ-CUST-SAFE-013`). |
| *Besuch* | `visits` | A visitor announced for a day at a site; the name is deleted after the day (`REQ-CUST-GOV-056`). |
| *Einsatzplan* | `staff_plans` | At which site, with which level and in which parts of the day a member of the staff works, per weekday (`REQ-CUST-GOV-055`). |
| *Sammelplatz* | assembly point (`evacuation_events`) | Where everybody meets in an evacuation or a drill, and the list on which they are ticked off (`REQ-CUST-SAFE-008`). |
| *Darf allein gehen* | may leave alone | Per child: always, only with a note for the day, or never; shown with the pickup persons in care and safety (`REQ-CUST-OPS-011`). |
| *Dienstnummer* | duty number | The phone of the school that somebody answers as long as children are at school, in care or on the bus (`REQ-CUST-GOV-024`). |
| *Abschlusswoche* | closing week | The last week of an epoch: tests and hand-ins ([ADR-27](DECISIONS.md)). |
| *Dispensationsgesuch* / *Urlaubsgesuch* | `leave_request` | Advance request for planned leave. Leadership decides each one individually; there is no quota ([ADR-22](DECISIONS.md)). |
| *Einschreibung* | `enrolment` | A student's place in an offering for one epoch, from which the *Epochenplan* comes; never that a child is at the school at all, which a text says in words (*ist bis … an der Schule*); a trial is an enrolment with a flag (*Schnuppern*). States, warnings and the draw: [DATA-MODEL §4](architecture/DATA-MODEL.md). |
| *Elternmitarbeit* | `volunteer_shift` | Parent volunteer work, often with yearly hour obligations. |
| *Elternrat* | parent council | Elected parent representatives. |
| *Epoche* | `epoch` | A teaching block of the school year (5 by default, 7–8 weeks between holidays) with an enrolment window before it and a closing week at its end. |
| *Epochenauswertung* | epoch report | Per student and epoch: WS enrolled vs. completed, every module with status, percentages and comment, a summary by subject and the coach's remark; on screen and as A4 PDF (`REQ-CUST-ACAD-019`). |
| *Epochenplan* | `epoch_plan` | Which modules and offerings a student has chosen, for one whole epoch: a week by time window, `DRAFT → SUBMITTED → CONFIRMED` by the coach. A confirmed plan is binding: the student and her guardians no longer change it; the coach changes it on her behalf or sends it back. |
| *Jahresplanung* | `epoch_year_settings.year_planning_from` | The date from which every epoch of the school year whose window has not closed takes enrolments (`REQ-CUST-ACAD-045`). |
| *Modul* | `module` | Course in the catalog, created by a teacher (generated code, title, subject, kind, weekly hours, description, optional rules). Not a software **feature** ([ADR-24](DECISIONS.md)); the `epochs` feature contains the modules. |
| *Modulregel* | `module_rule` | Optional rule of a module: grade range (*"ab OS 8"*), prerequisite (modules attended before) or agreement (*"nur nach Absprache"*). It never blocks an enrolment; it warns, and the teacher or coach decides ([ADR-27](DECISIONS.md)). |
| *Angebot* | `module_offering` | A module offered in one epoch: group (G1, G2), weekday and time window(s) or no fixed time, room, teacher(s), workload, optional minimum and maximum places. `DRAFT → RELEASED → CANCELLED`. |
| *Art* | `offering_type` | The school's own label and optional colour for one kind of offering (e.g. a kind of meeting, the block times), kept per time grid; it changes only how an offering is shown, never a rule (`REQ-CUST-ACAD-039`). |
| *freigeben* | `release` | The teacher's step that turns a draft offering into a `RELEASED` one: visible to students and guardians at once and open for enrolment during the enrolment window. |
| *Reihe* · *Nur für alle Epochen* | `offering_series` · `whole_year` | Offerings of one module in several epochs of a school year, enrolled in one action; a whole-year series is enrolled as a whole and ended only by the coach, the offering's teachers or the school admin, with a reason (`REQ-CUST-ACAD-046`, `-047`). |
| *Spezialtag* | `special_day` | One or several days in a row with a timetable of their own, for example a project week, for chosen sites, levels, classes or children; from its release on it takes the place of the usual timetable of these children (`REQ-CUST-ACAD-110`). |
| *wartet auf Entscheid* | `PENDING` | State of an enrolment that carries a warning (module rule, clash, window closed; never a trial, which takes effect at once) until the offering's teacher or the student's coach accepts or rejects it ([DATA-MODEL §4](architecture/DATA-MODEL.md)). |
| *Modulabschlussblatt* | `module_completion` | The completion sheet per participant of a level with completion sheets: one of six statuses (`COMPLETED`, `COMPLETED_UPGRADE`, `NOT_COMPLETED`, `ATTENDED`, `WORK_MISSING`, `REMOVAL_REQUESTED`), optional assessment date, percent required and achieved, any number of upgrades, a rating per learning goal and a comment; it saves as it is filled in. Feeds the epoch and year reports and is shown next to a prerequisite rule. |
| *Upgrade* | `module_completions.upgrades` | A later attempt on a completion sheet, also to improve a passed result: any number, each with an optional date and percent. It is a fact on the sheet; the status *Abgeschlossen mit Upgrade* (`COMPLETED_UPGRADE`) says the result and needs no upgrade entry (`REQ-CUST-ACAD-018`). |
| *Bitte abmelden* | `REMOVAL_REQUESTED` | A completion status: the teacher reports a wrong enrolment, and the coach's *Abmelden* takes the student out of the module entirely (`cancel_reason = REMOVED`), also while the epoch runs (`REQ-CUST-ACAD-018`). |
| *Eltern benachrichtigen* | guardians' completion notice | The coach's button per coachee once every module of the epoch has a status; without it the guardians are told on the next epoch's first day (`REQ-CUST-ACAD-018`). |
| *Rückmeldung* | `offering_feedback` | On a level whose evaluation is feedback (`level_evaluations`, `REQ-CUST-ACAD-051`): the offering's general part and personal sentences per participant instead of a completion sheet; read by the coach and every teacher, never by the student or her family. |
| *Schnuppern* | `enrolments.trial` | A trial enrolment: `CONFIRMED` at once without anyone's approval, counts no WS, holds no place, takes no part in the draw and gets no completion; afterwards enrolled definitively (*Definitiv einschreiben*) or removed (*Ausschreiben*) (`REQ-CUST-ACAD-021`). Not the *Schnupperlehre*. |
| *Ohne feste Zeit* | block of the week view | The block above the week grid of the planner, *My week* and the coach's plan with the modules of a plan that hold no time window, and above a teacher's own timetable with her offerings without one; a view, no data of its own (`REQ-CUST-ACAD-053`). |
| *Zählt nicht in der Auswertung* | `excluded_from_evaluation` | Mark of a module (e.g. *Klassenrat*): its offerings run as usual, but like *Blockzeit* it is left out of every sum of plans, reports and statistics, and the epoch and year reports do not list it unless the level's setting shows it (`REQ-CUST-ACAD-028`, `REQ-CUST-ACAD-051`). |
| *Eigener Text* | `plan_texts` | What a student writes into her study time in the week plan, for every week of the epoch or for one (`REQ-CUST-ACAD-086`). |
| *Wer schreibt ein* | `level_enrolment_rules` | Per level: whether the student enrols herself, and whether her parents may; the coach and the office always do (`REQ-CUST-ACAD-085`). |
| *Frei* | `ListFreeStudents` | A student who holds nothing at the time of a window: no enrolment, trial, study time, self module or repeated coaching appointment, and who is at the school in that half-day (`REQ-CUST-ACAD-089`). |
| *Epochenpläne* (*Übersicht*) | `PlanOverviewService` | The epoch plans of many children below each other, a line per day, on the levels where the school switched it on; all of them print in one file (`REQ-CUST-ACAD-091`). |
| *Wochenplan* | week plan (`week_plans`, feature `weekplans`) | Die persönlichen Aufgaben eines Kindes für eine Woche. (The personal tasks of a child for a week, usually from one coaching to the next, made by her coach, `REQ-CUST-ACAD-096`.) Not the plan of an epoch (*Epochenplan*), which holds the modules she chose. |
| *Rückblick* | look back (`week_plan_reflections`) | What a child writes about a week in her week plan: insights, progress, challenges (`REQ-CUST-ACAD-097`). The reflection of an epoch is another one (`plan_reflections`). |
| *Vortritt für Klassenstufen* | `priority_grades` | The grades that get the places of a limited offering first, before the lot decides among the others (`REQ-CUST-ACAD-090`). |
| *Zusätzliches Zeitfenster* | `extra_windows` | A window of one student's week with the real time of what overlaps no window of her time grid, or of the part that begins well before the first one it reaches; derived, never stored, no window of the grid (`REQ-CUST-ACAD-064`). |
| *Förderplan* | `support_plan` | Individual special-needs support plan (sensitive data). |
| *Halbtag* | half-day | The unit of the `schedules` feature: 10 per week (Mon–Fri, morning and afternoon); the minimum per student is a school setting (default 5), as are the mandatory half-days of a level (*Pflicht-Halbtage*). Modules use time windows instead. |
| *Hort* | after-school care | Supervised care before/after lessons and in holidays, booked and billed separately. |
| *Jahresauswertung* | year report | Per student and school year: the epochs with WS enrolled and completed, totals for the school year, WS completed by subject and all modules with status; on screen and as A4 PDF. Not the *Lernbericht* of `learning`. |
| *Jahresbericht* | year report (`year_reports`) | The report in full sentences (a school may give it another title, for example *Ausbildungsbericht*) that the school writes for a child at the end of the school year from the school's own template; the family reads it once it is finished ([YEAR-REPORT](architecture/YEAR-REPORT.md)). Not the *Jahresauswertung*, which is made of figures. |
| *Kindergarten* (KG) | default level (`school_levels`) | Pre-primary stage, 2 years (HarmoS 1–2, ages 4–6). |
| *Klassenlager* | camp | Multi-day class trip. |
| *Schulgemeinde* | `communes` | The commune a child belongs to, a list of the school. It gets a *Schulbestätigung* for the child every year and an *Austrittsbestätigung* when she leaves during it (`REQ-CUST-COMM-035` to `-039`); the parents get a copy. |
| *Klassenstufe* | grade (`student_enrollments.grade`) | A student's year, 0–12 (playgroup, HarmoS 1–11, the voluntary 10th year); labelled by the school (`grade_labels`, `REQ-CUST-GOV-028`), else by the built-in labels *Spielgruppe*, *Kindergarten*, *1. Klasse* … *6. Klasse*, *OS 7* … *OS 9*, *10. Schuljahr*; grade pickers show the number with the label (*1 · Kindergarten*, *2 · Kindergarten*), so the two Kindergarten years can be told apart. Files and rules carry the number. |
| *Spielgruppe* | grade `0` | Playgroup year before Kindergarten; `student_enrollments.grade = 0` ([DATA-MODEL](architecture/DATA-MODEL.md)). |
| *Standort* | `sites` | A site of the school (school setting); each class and room belongs to one, and the people, class, kitchen and bus views filter by it (`REQ-CUST-GOV-024`). |
| *Stufe* | level (`school_levels`) | One of the school's own levels: a name and a range of grades (`REQ-CUST-GOV-028`; defaults *Spielgruppe*, *Kindergarten*, *Primarschule*, *Orientierungsschule*); a student's level follows from her grade, unless her coach or the school admin set it by hand from a day of the school year on (`student_levels`). Each level has its time grids, workload bands and evaluation (completion sheet or *Rückmeldung*, `level_evaluations`, `REQ-CUST-ACAD-051`). The Swiss school types below are the default levels; student logins and Microsoft 365 start at a grade the school sets, never at a level. |
| *10. Schuljahr* | grade `12` | Voluntary tenth school year after OS 9. |
| *KESB* | child protection authority | *Kindes- und Erwachsenenschutzbehörde*; may issue contact or pickup restrictions. |
| *Mitgenommene Kinder* | `taken_along` | The children a copy of an offering takes along into another epoch; they are enrolled when the draft is released (`REQ-CUST-ACAD-104`). |
| *Epochen vorbereiten* | `epoch_preparers` | The right to make an epoch and copy into it, given by the school admin to single persons (`REQ-CUST-ACAD-105`). |
| *Coach* / *Lernbegleitung* | `coach` (`coach_user_id`) | The teacher who accompanies a student: plans each epoch with them, confirms the epoch plan, approves self modules, decides pending enrolments (as does the offering's teacher) and owns the workload rule. |
| *Modulform* | `modules.kind`, `module_offerings.kind` | What a module is, and the template for its offerings, of which each may have another one for its epoch: *Treffpunkt*, *Treffpunkt mit Aufträgen*, *Selbstauftrag*, *Selbstmodul*, *Blockzeit* or *Angebot*; rules depend on it. The word on every screen. |
| *Art* | `offering_types`, `modules.type_label` | The school's own label (and colour) for one *Modulform* on one time grid; chosen at the module, taken over by its offerings; it changes only how an offering is shown. |
| *Angebot* (*Modulform*) | kind `OFFER` | A course of interest, for example dance or cooking: always a fixed time, no weekly hours. Written *Modulform Angebot* where it could be confused with an offering of an epoch (`module_offerings`). |
| *Blockzeit* | kind `STUDY_TIME` | The *Modulform* for supervised work time for module assignments; no workload of its own. |
| *Angebote nach Zeitfenstern* | `TimetableService` | All released offerings of an epoch on one time grid, by weekday and time window, on the screen and as a PDF (`REQ-CUST-ACAD-059`). |
| *Tagblatt* | day sheet (`DaySheetService`) | Who is where in each time window of a day, on the screen and as a PDF (`REQ-CUST-ACAD-034`). |
| *Lernbericht* | learning report | Qualitative report on a student's learning (often instead of grades). |
| *Baustein* | `year_report_blocks` | One part of a year report's template: a sentence from a list, a standard text, a free text, the feedback of modules, that of all offerings, self modules, or one running text. |
| *Fahrplan* | `year_report_stages` | The timeline of the year reports of a template: *Rückmeldungen*, *Verfassen*, *Gegenlesen*, *Fertig*, each with its day, and the day families see them. |
| *Gegenlesen* | second reading | Another coach reads a report before it is finished, corrects small mistakes and writes notes. |
| *Noch offen* | open fields | The fields of year reports that a person still has to write. |
| *Textvorschlag* | `year_report_suggestions` | A text of the school that a coach puts into a running text and adapts. |
| *Wegleitung* | guide | The school's own text on how a report is written, one click away while writing. |
| *Modulübersicht* | year overview | The table of the *Jahresauswertung* enclosed with a year report. |
| *Mittagstisch* | lunch service | School lunch with recurring subscriptions and cutoffs. |
| *Orientierungsschule* (OS) | default level (`school_levels`) | Lower secondary, grades 7–9 and the voluntary 10th year (HarmoS 9–11 and 12). By default M365 and student logins start at OS 7 (role `STUDENT_OS`); both grades are settings (`REQ-CUST-GOV-024`). |
| *Primarschule* | default level (`school_levels`) | Primary school, grades 1–6 (HarmoS 3–8). |
| *Schnupperlehre* | trial apprenticeship | An OS student's trial days at a company. |
| *Schulbestätigung* | school confirmation | Official enrollment/attendance confirmation PDF. |
| *Schulleitung* | leadership | The people who decide (leave, overrides, admissions). In Schulkern this is the `SCHOOL_ADMIN` role, not a separate one. |
| *Schuljahreswechsel* | change of the school year | The next school year, prepared and released, takes effect on its first day by the calendar ([SCHOOL-YEAR](architecture/SCHOOL-YEAR.md)). |
| *Schuljahr in Vorbereitung* · *freigeben* | year in preparation · release (`academic_years.released_at`) | The next school year between its creation and its release: a proposal with what the office set by hand, seen by the office only. The release makes it facts and tells each person once. |
| *Plätze* (einer Klasse) | `classes.places` | How many children a class of a year in preparation should have at most; more of them warn. |
| *Letzte Klassenstufe* | `school_settings.last_grade` | The grade after which a child finishes the school (default OS 9). |
| *Selbstauftrag* | kind `TASKS` | Module with weekly assignments done at a time of the student's choice; no time window. |
| *Selbstmodul* | kind `SELF` | Module the student designs (title, goals, commitments, workload), approved by the coach. |
| *Selbstreflexion* | `self_reflection` | The student's own rating of a module's learning goals and short answers before the assessment, with a review after it (`REQ-CUST-ACAD-020`). |
| *Stellvertretung* | `staff_substitution` | Temporary replacement of an absent staff member, with time-bound access. |
| *Stellvertretung im Coaching* | `coach_deputies` | A teacher who holds a coach's rights on the coach's coachees from a first to a last day, while the coach stays assigned (`REQ-CUST-GOV-030`). |
| *Thema* (of an epoch) | `module_offerings.topic` | What an offering covers in that epoch; the module's description stays the same from epoch to epoch. |
| *Treffpunkt* | kind `GUIDED` | Teacher-led module at a fixed time, no assignments outside it. |
| *Treffpunkt mit Aufträgen* | kind `GUIDED_TASKS` | The teacher is present at a fixed time; students work on assignments. |
| *Übertritt* | transition | Move from OS to upper secondary school or apprenticeship. |
| *Unfallmeldung* | `incident_report` | Accident report for insurance. |
| *Verantwortliche Person einer Klasse* | responsible adult of a class | Who gets the tasks and the overview of a class: its class teacher when one is set, else the coaches of its children, each for her own coachees; during a substitution or a deputy period also the substitute or the deputy (`REQ-CUST-SAFE-001`). |
| *Wiedereinschreibung* | re-enrollment | Families confirm continuation for the next school year. |
| *Wochenreflexion*, *Epochenreflexion* | `plan_reflections`, `reflection_catalogs` | What a student notes for a school week (satisfaction per module, answers to the school's statements) and at the end of an epoch (the school's questions); the statements and questions are a setting (`REQ-CUST-ACAD-024`, `-057`). |
| *Wochenstunden* (WS) | `workload_ws` | Expected work per week for a module (meetings and assignments), e.g. 1, 1.5, 2 or 3. A plan's total is compared with the student's target: a band of her level (default bands 16–18, 22–24, 28) or an individual target (`REQ-CUST-ACAD-048`). |
| *Zeitfenster* | `time_window` | A lesson window in the week grid (weekday, position, start, end), set by the school. An offering takes one window or two consecutive ones. |
| *Zeitraster* | `time_grid` | A school's set of time windows for one site and one of its levels (*Stufe*), or the default grid (*Standardraster*) for everyone else; a student's planner and *Meine Woche* draw the grid of her class's site and her level (`REQ-CUST-ACAD-038`). |
| Draw | — | The seeded, repeatable lottery that runs by itself at the close of the enrolment window and fills an oversubscribed offering with a maximum; everyone else is waitlisted. |

## Finance

| Term | Meaning |
| :--- | :--- |
| *QR-Rechnung* (QR-bill) | Swiss payment slip with a QR code, standardised by SIX (IG v2.4, ADR-14). |
| `QR-IBAN` / `QRR` | Special IBAN for QR references; 27-digit QR reference with mod-10 recursive check digit. CHF only in Schulkern. |
| `SCOR` | ISO 11649 creditor reference (`RF…`), used for EUR invoices. |
| Type S address | Structured address (street, building number, postal code, town, country) as required in the QR-bill. |
| `camt.053` / `camt.054` | ISO 20022 statement / notification XML for reconciliation (`.001.08`). |
| `pain.001` | ISO 20022 credit transfer file used for refunds (`.001.09`). |
| `AcctSvcrRef` | Bank-assigned unique reference per booking; used for idempotent imports. |
| *Rappen* | 1/100 CHF. All money is stored as integer Rappen; cash amounts round to 5 Rappen. |
| *Gutschrift* / *Storno* | Credit note / reversal; finalized invoices are never edited. |
| *Kulanz* | Goodwill waiver of a charge (e.g. a late-cancelled meal). |
| GeBüV | *Geschäftsbücherverordnung*: 10-year unalterable retention of business records (with Art. 958f OR). |
| Bexio / Abacus / Banana | Common Swiss accounting systems (ADR-16). |
| *Lohnlauf* (`payroll_run`) | The payroll of one month, `DRAFT → APPROVED`; a *Korrekturlauf* (`CORRECTION`) fixes an approved month ([ADR-28](DECISIONS.md)). |
| AHV/IV/EO, ALV | Federal old-age, disability and income-compensation insurance; unemployment insurance. Salary contributions, half employee and half employer; rates are settings per year. |
| BVG / NBU / BU | Occupational pension (deduction from the pension fund's statement); non-occupational and occupational accident insurance (rates from the insurer). |
| FAK | Family compensation fund; employer contribution, allowances paid out with the salary. |
| *Quellensteuer* | Withholding tax on the pay of foreign staff without a C permit; Schulkern deducts a rate entered by hand and lists it monthly. |
| *Lohnausweis* | Salary certificate, official form 11, issued per person and year. |

## Privacy & Law

| Term | Meaning |
| :--- | :--- |
| nDSG / revDSG | Revised Swiss Federal Act on Data Protection (in force since 1 Sep 2023). Applies directly to private schools. |
| DSV | Data Protection Ordinance; Art. 4 (access logging) and Art. 15 (incident records), see ADR-08 and ADR-20. |
| DSchG | Data protection act of the canton of Fribourg (SGF 17.1): applies to public bodies and to private institutions as far as they fulfil public tasks ([AUTH-AND-SECURITY §6](architecture/AUTH-AND-SECURITY.md)). |
| Art. 5 lit. c nDSG | Defines sensitive personal data (health, among others). |
| Art. 12 nDSG | Register of processing activities. |
| Art. 24 nDSG | Data breach notification to the FDPIC (*EDÖB*). |
| Art. 25 / 28 nDSG | Right of access (30 days, Art. 18 DSV) / right to data portability. |
| Art. 32 nDSG | Claims for rectification, deletion, restriction. |
| Art. 16 ZGB | Capacity of judgement (*Urteilsfähigkeit*), which lets adolescents consent themselves. |
| Art. 275a ZGB | Information right of a parent without parental custody, granted on request. |
| EDÖB / FDPIC | Federal Data Protection and Information Commissioner. |
| LIV | Swiss food information ordinance (allergen declaration). |

## Technical

| Term | Meaning |
| :--- | :--- |
| Feature | A switchable part of Schulkern on top of the core (e.g. `epochs`, `meals`, `finance`), usable alone ([ADR-24](DECISIONS.md)). |
| Adapter | A small Go package connecting the core to an existing system (roster in, exports out, billing out). |
| Roster | People, classes and enrollments from the school's existing system (`students.csv`, `staff.csv`). Day-1 import and later syncs are the same code path. |
| Soft rule / override | A business rule that only warns; the owning staff role overrides it with a reason ([ADR-23](DECISIONS.md)). |
| School theme | Logo, brand hue, intensity, accent, corners and font, set by the admin for everyone ([ADR-26](DECISIONS.md)). |
| Personal appearance | Scheme, high contrast, text size and language, set by each user for themselves. |
| Test build | The container image of a green `main` build; the same image later runs in production ([ADR-25](DECISIONS.md)). |
| Test instance | The installation where test builds run with the synthetic demo school, a *Feedback* button and the screenshot gallery. |
| Owner | The person who commissions Schulkern, sets priorities and answers open questions (the [`frage` issues](https://github.com/helios57/schulkern/issues?q=is%3Aissue+is%3Aopen+label%3Afrage)). |
| Tester | A school user bound to a demo persona on the test instance (`SCHULKERN_TESTERS`); accepts a phase on the test instance; the owner then approves the production roll-out. |
| NgGoRPC v2 | First-party gRPC-over-WebSocket library (`wsgrpc/v2` + `nggorpc`). |
| `published_seq` | Commit-ordered event sequence stamped by the single-leader outbox relay. |
| `resilientStream` | Client stream that resumes from `lastSeenPubSeq` after reconnect. |
| `testdb` | PostgreSQL template-clone helper ported from `lernja`. |
| `clock.Clock` | Injected time source; all time-dependent logic uses it. |
| Step-up | Fresh second-factor check required before sensitive actions. |
| Paired device | A shared tablet (kitchen, care, bus) with a long-lived, view-limited session created by an admin (ADR-18). |
| DFAC / SEJ (FR) | Fribourg education directorate and its compulsory-schooling office; they authorize and supervise private schools (ADR-22). |
