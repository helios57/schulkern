# The Next School Year (*Schuljahr in Vorbereitung*, core)

How a school prepares the next school year over weeks while the current one runs, and how it takes effect. Requirements: `REQ-CUST-ACAD-011`, `REQ-CUST-ACAD-080`–`REQ-CUST-ACAD-084`, `REQ-CUST-GOV-062`–`REQ-CUST-GOV-064`, `REQ-CUST-GOV-079`, `-080`, `-085`. Why: [ADR-31](../DECISIONS.md). Rights and notices: [PROFILES §3](../user-profiles/PROFILES.md). Tables: [DATA-MODEL §2](DATA-MODEL.md) *The next school year*. Calls: [PROTO §3](PROTO-CONTRACTS.md) `SchoolYearService`.

**One rule above all:** what is prepared about a child is not a fact yet. It never stands in a table that the rest of the app reads. The release writes the facts, once, with their first day; from then on they are ordinary facts, and the calendar does the rest.

## 1. States

| State | When | Children, coaches, half-days, lunch | Epochs, offerings, holidays |
| :--- | :--- | :--- | :--- |
| *In Vorbereitung* | From *Nächstes Schuljahr anlegen* to the release (`academic_years.released_at` is `NULL`) | Only in the preparation (§3) | In their own tables; families and students get none of them (§2) |
| *Freigabe läuft* | From *Schuljahr freigeben* until the waiting time is over (§5) | As in preparation, and nothing can be changed | As in preparation |
| *Freigegeben* | From the release on | Ordinary rows from the first day of the year on | Readable like those of the current year |
| *Läuft*, *vorbei* | By the calendar | As today | As today |

- **One at a time.** At most one school year lies ahead (`REQ-CUST-GOV-024`, `next_year_exists`), so at most one is in preparation. It can be created at any time of the year.
- **The first school year** of an installation has no year before it: there is nothing to prepare from and nobody to keep it from, so it counts as released. A school that starts with Schulkern in June either imports the current year and prepares the next one, or begins with the next year as its first; its families read nothing before their invitation in either case.
- **A school that wants no preparation** does the same in one sitting: create the year, look at the proposal, release. There is no second way.
- **Nothing runs on the first school day.** Facts have days: on the first day the new enrolments hold and the old ones have ended. No job moves a child.
- **Not released in time.** Every school admin is told 21, 7 and 1 days before the first day, and the overview shows it in red. A release on or after the first day still works; the facts then hold from the first day of the year. Until then nobody is enrolled, `Current` (§2) stays with the year before, also on and after the first day, and the pages of the day (roll call, kitchen, bus, attendance list) say *Das Schuljahr 2027/28 ist noch nicht freigegeben* with the way there for a school admin. Schulkern never releases by itself: it would tell every family something that nobody has checked.

## 2. Which Year Does a Reader See?

This question is answered in **one place**, the package `core/schoolyear` and the SQL view `released_years`, in which a year in preparation does not exist:

| Function | Answer | Asked by |
| :--- | :--- | :--- |
| `Readable(reader)` | The years a person may choose or name, with their state: every released year; the one in preparation only for its readers (below) | Every list with a school year to choose, every call with a `year_id`, every export and PDF. Any other year is `NOT_FOUND` `year`, exactly like one that does not exist |
| *Current* (day): a query on the view `released_years` | The year that holds the day **when it is released**; between two years the next one when it is released; else the one that ended last. A year that is not released is never the year of today, also not after its first day | Everything that asks what year it is, what year comes next, or whether today is a school day (list below) |
| `Open(year)` | Whether the year takes enrolments: it is current, or it lies ahead and is released | Windows, draws, the date of the year planning, *year_over* (they ask `catalog.YearAheadUntil` today) |
| `year_enrolments(year, day)` (SQL) | One row per child of the year: grade, class, coach, level, state. Released: from `student_enrollments` on the day. In preparation: the proposal with what was set by hand (§3) | The class list, the coach list and every other list that can show the year in preparation |

- **Readers of the preparation** (`REQ-CUST-GOV-062`): the school admin and the secretary, with every child, also their own, because they prepare it. Nobody else reads it; there is no switch for the staff.
- **Released parts** (`REQ-CUST-GOV-079`, `-080`, `-085`; package `core/yearparts`, tables `year_parts` and its children): the school admin gives the staff single parts of the year in preparation early. The parts are a closed list (`DATES`, `COACHES`, `CLASSES`, `EPOCHS`), and a part can be released once its owner has registered its content; today the dates, the coaches and the classes. **Who may read a part is one rule**, the query `readers` behind `yearparts.Readers` and `Years`: the audience (whole team, sites and levels, persons) against who she is and where she works at that moment, never a stored right and never as a guardian. Where she works is the SQL function `staff_works` for the audience and for the children she reads (`yearparts.WorksOf`), and a part released by site and level shows no child of another one (`yearparts.Within`). A part gives its own content and nothing else of the year. What the team was last told stands per entry in `year_part_told`; the collected notice is the difference to what holds now, so what is back where it was falls out by itself, and a confirmation is the number of the last notice she confirmed. The content comes from the owner of the part through `yearparts.Content`; for the dates it is `core/dates`, for the coaches and the classes `core/lists`. A part goes only to roles that read the same list of a year that runs (`yearparts.ReadBy`).
- **One child is left out** of every row and number for the school admin and the secretary too: a child from whom a pickup restriction keeps this person (`people.Keeper`, for every role she has, `REQ-CUST-SAFE-012`: she reads in a school without the child, and a request that names her is refused). Nothing says that a child is missing. A released part that names children (coaches, classes) also leaves out the reader's own child, unless she is of the office, and shows a member of the staff the children of the levels at the sites where she works (`seesOf` in `core/lists`, the one answer for the pages, the PDFs, the changes and the notices).
- **Epochs and offerings** of a year in preparation are read and written by staff as in the current year, whatever the setting: teachers must write them. They name no child. For guardians and students they do not exist, also when an offering is already `RELEASED`.
- **Who asks `Current`.** Today about forty queries read `academic_years` themselves. Those that ask for the year of today, the next year or a school day read `released_years`: `settings` (`yearOf`, `nextYear`, `SaveCalendar`, the grids), `people` (`createClass`, `Classes`, `ReadCoaching`, the classes in the staff list, the handover), `adapters.readSnapshot`, `duty.SchoolDay`, `notify.schoolDaySQL`, `ical.lastSchoolDay`, `auth.SchoolYearOn`, `chores` (access and lists), `comm` (`school_day`, `atSchool`, `holidays`, the phone list), `meals` (calendar, `settleJob`), `schedules` (the name of the year), `epochs` (`catalog.YearOf`, `SchoolYearOf`, `NextYear`, `YearAheadUntil`, scopes, coaching appointments, reports, the handover of offerings) and `learning` (the year of a report). A test reads the Go sources and the SQL functions of the database and fails for every query on `academic_years` outside the package that is not on its list with a reason (a year by its ID, a lock, a name).
- **Every other reader is safe without knowing it.** Queries that ask for "active today", "today or later" or "the earliest coming enrolment" read `student_enrollments`, `student_weekly_schedules`, `meal_subscriptions` and the other tables of facts, where nothing prepared stands. No query gets a condition *released*; a new one cannot forget it.

What this means page by page:

| Where | Before the release |
| :--- | :--- |
| Start page, *Meine Woche*, timetable, planner, search, lunch, bus, documents of a family or a student | The current year. Nothing says that a preparation exists |
| Calls with a `year_id`, epoch, offering or class of that year, also with an API key | `NOT_FOUND`, like an unknown ID |
| Live events | `schulkern.core.v1.YearPreparationChanged`: the year's ID and nothing else, to the scope `office`. `YearPartChanged` and `SchoolDatesChanged` about that year: without any content, to everybody of the staff on her own scope, whether she reads the part or not, never to the scope of the school. `SchoolSettingsChanged` goes to the scope `office` when only the calendar of that year changed (its days, a holiday) |
| Notices, emails, push | None about the preparation, to nobody, also not to a new coach; only the reminders of §1 to the school admins, and to the staff what concerns a part released for them ([PROFILES §3](../user-profiles/PROFILES.md)) |
| Calendar feeds, calendar links | Read facts only: the current year |
| Person page, *Coachees*, participant lists, telephone list, day sheet, dashboard counts | Facts only. The person page shows the card *Schuljahr 2027/28* only to readers of the preparation |
| Class list, coach list (`REQ-CUST-GOV-062`) | The year stands in the filter only for its readers and for whoever has the part; page and PDF carry *In Vorbereitung*, the PDF also the day. Without the other part the coach list has no classes and the class list no coaches. The office changes a coach in the row, which writes the choice of the preparation and tells nobody |
| Exports, PDFs, statistics | The year cannot be chosen in the exports of `REQ-CUST-ADM-011`; the two lists above are the only prints |
| Dates of the school year (`REQ-CUST-COMM-020`), holidays | The office enters and copies them and reads the holidays from a calendar file (`REQ-CUST-COMM-023`); a draft it releases is seen from the release of the year on, or by the staff from the release of the dates for the team on. Without that part teachers and care staff do not find the year either. No calendar has its dates or holidays before the release of the year, not even that of the staff, and a new, moved or cancelled date tells families nothing and the staff only in the collected notice |
| Who has left (`attending.At`, in SQL `attending_stays(day)`, `REQ-CUST-GOV-072`) | Asks released years only: a year in preparation makes nobody leave, enrols nobody, and its 30 days begin with the release at the earliest |
| The form of the families (`REQ-CUST-GOV-074` to `-076`, `-081`) | The yearly check names no school year and asks about the children who are here or enrolled for a later day; a child of a year in preparation is new on the morning after its release. A child who waits has no guardian and so no form. The half-days and the lunch of a child stay those of her last school day until an enrolment for a later year is entered (`childdata.AsOf`). A change of them can begin with the new year only once it is released: until then the office finds no day proposed, reads why, and the change waits |
| What the families allow (`REQ-CUST-GOV-083`) | Names no school year: the answers go on, and which level is asked follows the level a child has today, in the summer that of the year that has ended. A child who comes to a level where she answers too is *noch nicht beantwortet* until she has |
| Search for people, *Einladungen*, the counts of the overview (`CountAttention`) | A child who enters next year and her guardians are there only for readers of the preparation (*Eintritt 2027/28*), and among the open or missing invitations only when an accepted offer has invited the guardians |
| Lists and overviews that come later (staff plan, attendance and lunch of [#395](https://github.com/helios57/schulkern/issues/395) and [#396](https://github.com/helios57/schulkern/issues/396)) | Facts only; their week overview of a coming year follows after their slices and asks `year_enrolments` |
| Error texts and refusals | Never name a class, a coach or a child of the preparation, also not in *belegt* or *schon vergeben* |
| Stored answers (`processed_commands`), logs | IDs and versions only |
| Audit trail | Every change with its values, for the school admin and the DPO, as always |
| Data export of a person (Art. 25 DSG) | Before the release the export says that planning for the next school year exists and is not final; the DPO sees the prepared entries of the child and decides about them |

## 3. The Preparation

### 3.1 What Is Stored

Only what somebody **set by hand** and where the groups go is stored; everything else is computed from the current year when it is read. That is why the preparation follows the current year by itself.

- **Classes** are copied when the year is created: name, site, class teacher (not one whose exit is planned before the first day), *Plätze*. From then on they are classes of their own year: renaming, adding, removing or giving another teacher touches the current year in no way. A class of the year in preparation that nobody is assigned to can be removed.
- **Moves of a group** (`year_class_moves`): the children of one class who reach the same grade go to this class, or *einzeln entscheiden*: the group is open, child by child. **They are worked out and stored once, when the year is created.** From then on a group goes where its row says, also when a child who arrives or leaves would turn the rule of §3.2 to another class. When the rule would now say something else, the group is marked *Vorschlag wäre jetzt …*; a group that comes up later gets its row with the change of the current year that brought it, at the end of its transaction (a trigger on the enrolments), so the order in which an import writes the children changes nothing, so it goes nowhere else silently either, and is marked *Neue Gruppe*. Both are open points until somebody confirms them. No class changes silently.
- **Choices for a child** (`year_student_choices`): *bleibt*, *geht*, grade, class, level, coach, each only when set by hand, with who and when.
- **Children who enter** (`student_entries`): a student without an enrolment, with her first day, her grade and, when known, class and coach. The entry belongs to a day, not to a year: a child who is accepted before the year is created waits with it and joins the preparation on the day the year is there. A guardian whom the office enters with her is part of the entry too, as name and address, and nothing else: no account is made, gets a role or opens again, and nobody is her guardian, also not on the first day of a year that is not released. The enrolment makes the account and the link, in its transaction. After an accepted offer (§6) the family knows of the place at once, and her guardians are linked before.
- **Checked** (*geprüft*): that the office has gone through the half-days and lunch of a child for the new year, with who and when.
- **What a feature prepares** stands in a table of that feature (§6).

### 3.2 The Proposal

For every child who is enrolled on the last day of the year before, and for every entry whose first day lies in the new year (with what the entry says), in this order; a choice by hand always wins:

1. **Goes or stays.** She goes when she is in the school's **last grade** or above it (`REQ-CUST-GOV-063`, default OS 9): *schliesst ab*. Otherwise she stays. (With `REQ-CUST-ADM-007`, slice 9B.3, also when a withdrawal before the first day is confirmed.)
2. **Grade:** one up. *Wiederholt* keeps the grade, *überspringt* goes two up.
3. **Class:** the move of her group. When the year is created, the move of a group is its own class, when somebody in it has her new grade or a higher one in the current year (a mixed class keeps its children until they outgrow it); else the one class of the same site where children have her new grade; with several such classes or none the group is open.
4. **Level:** the level of the new grade (`school_levels`). A level set by hand in the current year is kept while it stands above the level of the new grade, so nobody falls back; the child is marked *Stufe von Hand übernommen*.
5. **Coach:** her own coach stays; without one it is the class teacher of the new class, as always ([ADR-27](../DECISIONS.md) *Coach*). An own coach is dropped, with the reason, when her exit is planned before the first day, when she may not be a coach any more (role *Coach*), or when the child changes the level and the setting *Coach beim Stufenwechsel* is *neu bestimmen*.

Nothing here knows a name: grades, levels, classes, sites and the last grade are the school's settings.

**The current year goes on meanwhile.** A child who changes class in June goes with the group of her new class at once; one who leaves disappears; one who arrives is there. What was set by hand stays, and when the proposal behind it has changed since, the child is marked *Laufendes Jahr hat sich geändert* until somebody confirms or resets it.

### 3.3 Changing It

- **One child:** a panel with *bleibt / geht*, grade, class, level, coach and what the features add (half-days, lunch). Each field says *Vorschlag* or *von Hand* and goes back with *Auf Vorschlag zurücksetzen*.
- **A group:** *Basisstufe → 3. Klasse, 3 Kinder* gets its class in one select.
- **Many children:** filter, tick, *Ändern*: class, coach, *geht*, *bleibt*, reset. One call, one transaction. *Rückgängig* right after it brings back exactly what stood there, unless somebody has changed one of the children since.
- **Half-days and lunch, class by class.** A school that records them anew every year goes through one table per class: a row per child with the ten half-days, the midday and the days with lunch, filled with *wie bisher*, and the tick *geprüft*. *Speichern* writes the whole table in one transaction, through the feature that owns each part. While the setting *Halbtage und Mittagessen jedes Jahr prüfen* is on, a child without the tick is an open point; a tick falls when the week behind it changes in the current year.
- **Two people at once:** a save carries the version of each child it was opened with; `ABORTED` `stale` changes nothing, names who saved, and keeps what was typed.
- Nobody is told. Every change is one audit row per child.
- **Start again:** *Vorbereitung zurücksetzen* (school admin, with the numbers of what goes; when something has changed since she read them, `ABORTED` `stale` and the new numbers) deletes the choices, the moves, the entries of the features and copies the classes again. Children who enter, holidays, epochs and offerings stay. A year in preparation in which nothing is planned (an epoch or the date of the year planning, a date of the school year, a template of the year reports) and with which no child enters can be removed entirely, with its holidays, whose number the page names first. When dates of the year were released to the team, the page says so before the click, and whoever has them gets the notice of a release taken back (`REQ-CUST-GOV-079`).

## 4. Before the Release: *Noch offen*

The page lists what is open (`schoolyear.Open`), each with its number, its children and the way to fix it: `/school-year/children?point=…` shows exactly them, and the overview of the school admins shows how many points there are. It warns and never blocks ([ADR-23](../DECISIONS.md)).

| Point | Meaning |
| :--- | :--- |
| *Ohne Klasse* | The proposal is open and nobody chose. **These children are left out of the release** (§5) |
| *Ohne Coach* | No own coach and a class without a class teacher, with the reason (exit, role, level) |
| *Klasse zu gross* | More children than its *Plätze* |
| *Ohne Stufe* · *Stufe von Hand übernommen* | No level holds the grade · to confirm |
| *Laufendes Jahr hat sich geändert* | The proposal behind a choice by hand is another one now |
| *Neu ohne Angaben* | A child who enters without a guardian or a date of birth |
| *Coach oder Klassenlehrperson tritt aus* | Her exit is planned before the first day, whether the proposal, a class or somebody by hand names her. An exit hands over nothing of a year that is not released (the page of the exit says so); the decision is made here |
| *Neue Gruppe* · *Vorschlag wäre jetzt …* | See §3.1 |
| *Noch nicht geprüft* (from slice 11A.2f on) | Half-days and lunch of these children (§3.3) |
| *Austritt noch nicht erfasst* (from slice 9B.3 on) | *geht* by hand, but no withdrawal (`REQ-CUST-ADM-007`), so contract and account go on. Until then *geht* only means: not in the new year |
| Points of the features | Half-days below the minimum or without a mandatory one of the new level; lunch on a day the child is not there; epoch 1 without a released offering; an enrolment window that closes before the planned release; a contract that ends before the first day |

Shown beside them without a warning: how many go up, enter, repeat, change the level, go and finish; siblings at different sites; how many half-days and lunches were recorded and how many go on *wie bisher*.

## 5. The Release

*Schuljahr freigeben*, by the school admin, with the second factor (at most 10 minutes old). The dialog names who of the team has not confirmed a released part (`yearparts.Service.Missing`, it holds nothing back) and shows how many people are told and what they read, an example of the notice, what is still open, one field for the reason when something is open, and the optional message.

**A waiting time first.** The click releases nothing yet: the page says *Wird um 09:30 freigegeben* with *Zurücknehmen*, for every school admin, for as long as the school sets (default 30 minutes, 0 to 24 hours; 0 releases at once). Until then no fact and no notice exists, and the preparation cannot be changed without taking it back. At the end a job releases in the name of whoever clicked and tells her that it is done.

**One transaction, all or nothing:**

1. Lock the year, then the students in the order of every other change of them (`people.LockStudents`), so neither the preparation nor the current year moves any more. Work the result out **once** into a temporary table (`ON COMMIT DROP`): `year_enrolments` and the parts of the features. Everything below reads this table and nothing is worked out again.
2. Compare its **fingerprint** (`sha256`) with the one the dialog showed. A difference, for example a coach changed in the current year during the waiting time, releases nothing: whoever clicked is told what changed (or sees it in the dialog, without a waiting time) and releases again.
3. Write `student_enrollments` for each child with a class, for the days of the year, and the levels by hand; start the links of guardians whose child enters; let every feature write its part (§6), in the order enrolment, half-days, everything that depends on them.
4. Tell the staff what waited for the dates of the year (who was entered on one, `dates`), set `released_at`; one audit row for the release with the reason and one per child; one notice per person; the events; the report.

**Every enabled feature must be ready.** A feature that keeps something per school year and does not take part yet would lose it silently on the first day. So each feature either implements `NextYear` or declares, with a reason, that it keeps nothing per year; a test goes over the registry, and a release with an enabled feature that did neither is `FAILED_PRECONDITION` `feature_not_ready`.

A child without a class is not in it: her row stays in the preparation, marked *nicht freigegeben*, the report and the overview name her, and setting her class later releases her alone, with her family's notice.

**Once.** The same `idempotency_key` returns the same answer; any other second release is `FAILED_PRECONDITION` `year_released`, or `year_releasing` during the waiting time. A process that dies in between has released nothing; the job starts again.

**Size.** 300 children and 600 guardians are a few thousand rows, written set by set, not child by child; the emails are jobs as always.

### One Notice per Person

| Who | Reads |
| :--- | :--- |
| A guardian with `custody` or `academic_view`, a student with an own login | One notice, however many children: *Das Schuljahr 2027/28 ist bereit*, and per child class, coach and half-days. A child in the last grade: *Jonas schliesst die Schule ab.* A child who goes: *ist im Schuljahr 2027/28 nicht mehr eingeteilt. Stimmt das nicht, melde dich bei der Schule.* A sibling who was left out: *Zu Leo meldet sich die Schule noch.* When the enrolment for epoch 1 is open at that moment, one line says so, and the notice of the window is not sent |
| Two households | Each guardian her own notice; neither says what the other household gets |
| An information-only guardian | No notice (PROFILES §3); the page shows class and coach from the release on |
| A person whom a pickup restriction names (`REQ-CUST-SAFE-012`) | Nothing about that child, neither in the notice nor in its number of children; with no other child no notice. The page shows her only what PROFILES §3 leaves her |
| A family whose only child is left out | No notice; the report names it |
| A family whose only child goes with a confirmed withdrawal (from slice 9B.3 on) | No notice: it was told then |
| Coaches and class teachers, old and new | One notice each: *Schuljahr 2027/28: 13 Coachees, 4 neu* and the class |
| An account not yet invited | No notice; whoever is invited later finds everything on the page |

The email is neutral like every other one (*Schuljahr 2027/28 · Im Portal ansehen*), the push text names no child. The list renders the text when it is read, from the facts, so it never shows an old state and nothing a reader may no longer see.

**The page of the family** (*Schuljahr 2027/28*, from the start page until the first school day): per child class, grade, coach, half-days, lunch, the first school day and the holidays.

### After the Release

- **It is not taken back** once the waiting time is over. Families have read it; an "undo" would be a second message to everybody. What is wrong is changed for the children concerned, and only they are told.
- **Every change is told**, as in the current year: the page stays, with the same panel and the same selection of many children, but a save now writes the facts from the first day on and tells family, old and new coach and class teachers (one notice per person and save), with the optional message. From the first school day on the ordinary pages do this.
- **A change of the current year** between the release and the last school day never changes the next one silently: when both had the same value, the answer to the save offers *Auch für 2027/28 übernehmen*.
- **A child who leaves** is taken out of the next year here; with slice 9B.3 the withdrawal ends both years (`REQ-CUST-ADM-007`). One who arrives is entered for the next year too.
- **An import** between two years changes the coming enrolment from its first day on, never a day of the holidays, and tells the family like every other change after the release.
- **The days of the year** can still be moved until the first day; enrolments, half-days and everything else that begins or ends with the year move with it in the same transaction, and every family is told the new first school day once.
- **The first-day notice** of another coach ([ADR-27](../DECISIONS.md) *Coach*) is not sent for a coach the release or a later change has told already.

## 6. What the Features Do

Core declares `NextYear`, a feature that keeps something for the year implements it (ADR-24):

| Method | When |
| :--- | :--- |
| `Prepared(tx, year, students)` | What the feature shows and stores for a child in the preparation, *wie bisher* included |
| `Save(tx, year, rows)` | Stores its part of one child or of the table of a class, in the transaction of that save |
| `Open(tx, year, enrolments)` | Its points of §4 |
| `Release(tx, now, actor, year, enrolments)` | Writes its facts from the first day on, without a notice of its own |
| `Reset(tx, year)` | Deletes what it prepared |

A feature that is switched off is not asked; what it had prepared stays, and *Reset* reaches it like every maintenance hook.

| Feature | In the preparation | At the release |
| :--- | :--- | :--- |
| `schedules` | The week of half-days (and the midday); without an entry the week of the last school day goes on. A week below the rules of the new level is kept and is an open point; the reason of the release counts for it | A row for the year for every child with a week of her own; the followers of a changed week (`halfdays.Follower`) are not called, because each feature writes its own part |
| `meals` | The weekdays and the menu; without an entry a subscription that runs to the end of the school year goes on, one until Christmas or Easter does not; days on which she is not there fall away | A subscription from the first day; a guardian ends or changes it free of charge until then |
| `epochs` | Epochs and the date of the year planning, as in the current year; offerings and series from slice 11A.2h on | The windows open (§7); before 11A.2h as today, after the last day of the current year |
| `bus`, `care` | Go on as they are on the days on which the child is there; own entries when these features are built | Rows for the year |
| `finance` | Contracts run until further notice and need nothing; a point for each contract that ends, and for each whose tariff belongs to the old grade | The new tariff from the first billable month, for finance to check before the first billing run |
| `m365` | — | The consent is asked on the page of the family, not in a notice of its own; nobody is provisioned before it |
| `learning` | The template of the year report is copied when the school admin wants it (`REQ-CUST-ACAD-069`) | Nothing |

**Import.** While the preparation is open, the import page asks *Für welches Schuljahr?*. The current year is chosen; an upload by a scheduled job or an API key always means it. For the year in preparation grade and class of `students.csv` become choices by hand (source *Import*), a new row a child who enters, and a child who is missing gets the mark *fehlt in der Datei*, never *geht*. Between two years, while the next one is not released, every import goes there.

**Admissions.** The acceptance of an offer (`REQ-CUST-ADM-004`) ends in one call, `schoolyear.Enter`, with the child, her first day, her grade and, when the office chose them, class and coach. In a released year with a class she is enrolled at once, and her coach acts before her first day as for every later start ([ADR-27](../DECISIONS.md) *Coach*). In every other case, a year in preparation, one that does not exist yet or no class, her entry waits (§3.1). Her family knows of the place at once in either case: account, contract and link are live, and the page says *Émile hat einen Platz ab 16.08.2027. Klasse und Coach werden noch mitgeteilt.* Before the release class and coach are shown to nobody but the readers of the preparation, also not to the coach. When an entry becomes an enrolment, by the release or by a class set later, core tells the enabled features in the same transaction (`StudentEnrolled` with the child and her first day), so `admissions` can write the half-days of the contract; `schoolyear.Entering(year)` counts the children who enter per level, waiting or enrolled, for its places.

**Re-enrollment** (`REQ-CUST-ADM-006`). *geht* becomes a proposal *geht* once the withdrawal is confirmed, a wish stands at the child's half-days, a missing answer is a point of §4.

## 7. Epochs and Enrolment

Families choose modules by the grade, the level and the site of the new year, and a coach confirms the plan. All three are what the release tells them. So **enrolment opens with the release and never before it**; there is no release of the epochs alone: a planner with the offerings of the *Mittelstufe* would tell a family the change of level before the school does.

- A school that wants the plans before the summer holidays releases earlier. The page says so from the day the year is created, with the date of the first enrolment window: *Für Einschreibungen vor den Sommerferien bis etwa Mitte Juni freigeben.* Nothing forces it to wait for the last detail: a coach or a half-day still open can follow, and whoever is concerned is told.
- A window of a year in preparation may open on any day before its epoch, also while the current year runs. Its notice, the date of the year planning and its draw wait for the release; a window that is over by then is a point of §4.
- From the release on families and students see the epochs of both years in the planner while the current one runs. A plan of an epoch belongs to the grade, level, grid and coach of the day the epoch begins, so the new coach confirms it, also before the first school day.
- Staff write offerings and series for the new year at any time; enrolling a child, also on her behalf, is `FAILED_PRECONDITION` `year_in_preparation` before the release.

## 8. Closing the Old Year

Derived from the calendar, no step for anybody: from the first day of the new year the epochs, plans and completions of the old one are read-only (`FAILED_PRECONDITION` `year_over`, with the exceptions of `REQ-CUST-ACAD-018`); a school admin still corrects a completion with a reason. Reports and lists keep reading the old year. Children who finished keep their data (retention `ACADEMIC`); their accounts and their Microsoft 365 end through the exit (`REQ-CUST-ADM-007`). Unpaid items are carried over by the first billing run (`REQ-CUST-FIN-013`).

## 9. Roll-Out and Demo

- **Migration.** Every year that has begun or has enrolments is marked released. A year ahead without enrolments becomes *in Vorbereitung*, with its holidays, epochs and offerings.
- **The previous binary** during a roll-out neither reads nor writes the new tables. A next year it creates has no `released_at` and so is in preparation: the safe side. It shows nobody a prepared child, because none stands in a table it knows.
- **Demo.** The demo school always has its next year in preparation, with a few choices, a child who enters, two open points and its epochs (offerings from slice 11A.2h on). It waits one minute, so that a visitor sees *Zurücknehmen* and the result. A visitor may change and release it; the nightly reset brings it back. Other visitors of the same day see what she did, as everywhere on the demo.
