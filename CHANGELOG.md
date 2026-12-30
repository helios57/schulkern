# Changelog

The one document that keeps history besides the commit messages and the making-of (AGENTS.md §9 *Docs first*). PLAN and the other docs state only the current plan, what comes next and the fixed rules.

## 2026-12-30: the check-in is always ticked, and a begun year report keeps its template (issue 586)

At the check-in every level ticks who is there; the choice *Am Anfang sind alle da* is gone. *Anwesenheitsübersicht* with its counts per child, the mark for frequent late arrivals and the file without names is gone too (`REQ-CUST-SAFE-006`, migration 0736); the week of the absences and the results of the half-days stay.

A year report that is begun keeps its template when the child changes the level, without *Vorlage wechseln* and *Nicht im Bericht*; one that nobody has begun follows the new level. *Erinnern* at a single field of a report is gone; the reminders before the end of each stage stay (migration 0737).

## 2026-12-30: two questions about photos, and everybody makes her own calendar link (issue 586)

About photos the school asks two questions, *Schulintern* and *Öffentlich*, and they stand with everything else it asks: the families answer under *Konto → Einwilligungen*, the school admin sets their words under *Einstellungen → Einwilligungen*. The question for the own class is gone, and with it what an announcement worked out about how far a photo goes and the page of the consents for families; a consent form is answered where it was sent. Migration 0734 takes the answers over: a no to the class is a no inside the school, a yes to the class alone leaves the question open.

The office no longer downloads another person's calendar or makes a link for it (*Personen → Kalender*, `OfficeCalendarService`). Everybody does it in her own account, and the calendar of the family holds that of a child without a login. Migration 0735 ends the links the office had made for children without a login.

## 2026-12-30: one quiet time for the school, and conferences as a round or a single appointment (issue 586)

The quiet hours are one setting of the school for every teacher. A teacher's own hours, the stand-in during an absence, the automatic answer and who else reads a thread are gone (migration 0732, which also deletes the automatic answers); what a colleague wrote in a thread stays hers. A changed quiet time is told to every teacher.

Conferences for many families are a round. Beside it a teacher or the office offers one appointment for one child. The series of slots for a class, the coachees, a group or an offering is gone, with *Ganzen Tag absagen* and the setting *Getrennte Termine für getrennte Eltern*: an appointment is for one household, and separated parents get one each. Migration 0733 keeps every booked slot of a series as an appointment of its own and deletes the free ones.

## 2026-12-30: invitations, the change of a coach and the deputy become simpler (issue 586)

*Einladungen* is one list of who has no account yet, *Einladen* for who was not invited and *Nochmals senden* for who has not answered, for one person or everybody shown. The numbered waves with their table, the choice of groups with recipients and the preview of the email are gone (migration 0731); an address that cannot be reached stays marked until it is corrected.

A change of the coach is told at once on every way. The minute with *Rückgängig* in the coach list is gone, also for the year in preparation; a wrong choice is put right by choosing again.

The parents hear of a coach's deputy only when *Eltern informieren* is ticked for that entry or that change. What the program worked out on its own for families who had been told once, a shorter time, the end or that the deputy does not come, is gone. Whoever was told still sees at the child who stands in.

## 2026-12-30: the import of the people is for the start (issue 586)

The files with the children, their parents and the team fill the school at the start and can be uploaded again until the school works with Schulkern; each time they hold for what they say, an empty cell takes nothing away, and nobody is deleted. From then on Schulkern leads. So the local corrections with their reasons are gone (table `field_overrides`, *Korrektur aufheben*, *Im Import*, *Ausnahme bleibt*), the source and the last sync of a person, the mark *Fehlt im Import* and the name a class has in the files (migration 0730, which also deletes the reports of the imports so far). Whoever changes a name, a class or an address gives no reason. The tool `import_file` of the MCP server is gone; `/api/v1` still takes the files for a dry run.

*Vorbereitung zurücksetzen* for a whole school year is gone. What was set by hand goes back to the proposal at the single child, and a year in which nothing is planned can still be removed.

## 2026-12-30: no school bus and no booked after-school care (issue 586)

The school of the partner runs no bus of its own and books no after-school care in the program, and nobody had ordered either. Both features go completely: the lines with stops and timetables, who rides when, the groups of the care with places and price, their settings, notices, calls, tables and example data (migrations 0720 and 0721), and everything planned on top of them: the trip with the list in the bus, delays, the alarms of a trip, booking and waitlist of the care. The slices 6C.0, 6C.3, 6C.4 and 6C.12 are dropped, 6C.5 keeps the settings of daily operation. The role *Betreuung* stays with the check-in, the attendance, the lists and what is planned for picking up a child; the transport passes stay too.

The role *Busfahrdienst* goes with it, because nothing else hung on it (migration 0722): whoever has other roles keeps them, an account with this role alone is locked.

## 2026-12-30: lunch costs a flat rate per month, nothing else (issue 586)

A subscription for the lunch has one way of billing: an amount per month for the number of weekdays, taken from the first meal day of the month, for the children and for the team. Gone are the price per meal under a subscription, the billing periods, the reduction in percent, the question to confirm the weekdays, the weekly menu with its allergens and the import of subscriptions from a file (migration 0723), with their pages, calls and tables, and the column `discount_percent` in the file for the accounting (migration 0724). The slice 3A.7 is dropped.

Everything the head of the school ordered stays: the weekdays, a single day cancelled or added until the cutoff, an absence that cancels the lunch, the lists of the day and the week, *Eigenes Essen* and the hint in the kitchen's list. A meal without a subscription keeps its own price, for children, the team and guests. *Kulanz* takes back a whole month.

## 2026-12-30: the pickup restriction shrinks to a hint (issue 587)

Nobody had ordered the pickup restriction (owner, 2026-12-30). What stays: the office notes at a child whom she is not handed over to, one of her guardians or a name, and removes the note again. Whoever hands her over reads *Nicht an … übergeben* in red, without a reason. It blocks nothing and tells nobody. The person stands neither on the telephone list nor on the emergency list to hang up; as a guardian she sees no list of the parents' phone numbers with the child on it, enters nothing there for her, and her number is not on it; and she sees no logins of the child, as the head of the partner school answered.

Everything else is gone: the page *Abholverbote* with document, days, end and history, the guard in front of every call with its views per person, what was hidden or closed for the named person, what waited for a confirmation, the search for accounts with a similar name, and the tests over every call. The slice that would have taken it everywhere (7A.12) is dropped. The table `pickup_restrictions` and its function are dropped with the notes in them (migration 0710). From now on a function grows only when the head of the partner school or the owner orders it.

## 2026-12-29: epochs and enrolment become smaller (issue 586)

What came neither from the head of the partner school nor from how the school works today leaves the epochs.

The travel time between two sites is gone: two offerings overlap by their times alone.

*In andere Gruppe verschieben* is gone: a student is taken out of one offering and enrolled in the other.

Nobody names a substitute for the draw any more: whoever gets no place stays on the waitlist, and her coach plans the window with her again. *Ersatz für dieses Zeitfenster*, what else is at the time of an offering one gave up, stays.

Nobody sends a request to somebody at the same school any more for a removal after the window, a place over the maximum or the cancelling of an offering with enrolments: the page says whom to talk to, by name, and that person decides with a reason. The page *Anfragen* stays for what comes from the families and the office: a past absence, a full bus, a late registration, a full volunteer shift, an export with missing data. Requests of the three removed kinds are deleted (migration 0703).

The page *Exporte* no longer gives enrolments and participant lists as files and keeps no history of them: no other system takes them. The control sheet stays and is printed from the participant list of an offering, by a teacher, the secretary and the school admin alike. The calendars of other people are the tab *Kalender* of *Personen*, and *Exporte* is there while the lunch is on. The list of a teacher's students and the year reports of a site leave their trace in the audit trail. The history of the exports that are gone is deleted (migration 0704).

The existing modules and offerings of a school come in with the command `schulkern import-catalog` instead of a page: the same checks, the report is its output, and `--dry-run` writes nothing (`UJ-17.S48`, `E23`; OPERATIONS-AND-DEPLOYMENT §5). The page *Module importieren*, its three calls and the stored runs are gone.

Nobody sends the reminder of missing epoch plans by hand any more: the coach is still told by herself a week before the epoch which plans are missing. Families always see *Angebote nach Zeitfenstern*, without a switch. The reminders of open completions come on three fixed days: 7 days after the closing week, 14 days after that and 7 days before the next epoch. Two epochs can no longer run at the same time; the page names the other epoch and the days, and saves nothing until the dates are right. Migration 0706 ends an epoch that ran into the next one the day before that one begins; two epochs of a year that begin on the same day stop the start with a message that names them, and nothing is changed.

The surveys keep their questions, the five statements about the coaches and the words of the scale in four languages, but have no settings any more: a student with a login answers herself, a guardian for a child without one, the closing week is proposed, the reminder goes out by hand, and the school admin sees who is missing while a survey is open. Every coach survey has the same five statements; one with another number of statements is deleted with its answers (migration 0707).

What a copy of an epoch takes along stands in the plan of the family from the release on. The family still hears nothing of it before the coach confirms the plan, on every level: no notice, email or push about the release, a change, a decision, the draw, a swap, a removal or a cancellation (`REQ-CUST-ACAD-104`). The hint to the coach at a copied module and the walk over every call that proved it invisible are gone. A family that submitted such a plan itself hears that it came back.

What is decided about a lesson of one day stands in one table: it drops out, or somebody stands in for a person who holds it. A dropped lesson stays dropped until the school admin takes it back, which goes until that day is over, also when the special day is moved or deleted; where its reason is gone, the page of the special day and the view *Team* of the day say so and offer *Findet doch statt*, of which the same children and coaches hear (`UJ-17.S253`). Once the day is over nothing about it is decided any more, and a click takes back only what the page showed, on both pages (`UJ-17.E234`). Whether whoever stands in still fits is asked whenever it is read: when the offering, the coaching, the special day or the people change so that she does not, the lesson is open again and nobody is told; changed back, she counts again. She sees the participants only as long as she fits. The next decision tells whoever stood in, also when she did not fit any more.

Two choices made quickly one after the other both hold, in the search list of offerings (a filter and the search word) and on the view *Team* (the site and the level).

## 2026-12-29: what nobody noticed is gone (issue 582)

Functions that a second way already covers, or that nobody could reach, are removed. The page of an offering has no field of its own any more for a place over the maximum or on the waitlist: *Kinder hinzufügen* enrols over the maximum with a reason, and the search enrols a child for the family and puts her on the waitlist when the offering is full. Everybody who is told of such an entry reads now what the child has: a place, a request before the draw, or a rank on the waitlist, also when a coach replaces a module in a confirmed plan or ends a trial. An offering without children that a special day covers drops out by itself; nobody keeps it as an exception any more. The program no longer reads completion sheets in the form they had before the six statuses, and the database and the texts keep nothing any more that no page reads.

Finance has no task *Vertrag prüfen* and no page *Familienänderungen* any more, because Schulkern writes no invoices yet, and the messages know no duty: no feature says who is on one. The old telephone list with a consent for each number and the workload bands of the whole school, both replaced long ago, are gone too.

The settings have no page *Vorlagen für Rundmeldungen* any more: nothing sends an urgent message yet, and its templates come with the sending (issue 312).

## 2026-12-29: what may go, and the target of the data model (issues 586, 587)

The owner answered question 586: whatever came only from him or an agent, and neither from the head of the partner school nor from how the school works today, may go. The parts leave one bundle after the other (PLAN §1b). The pickup restriction becomes simpler with issue 587; until then its protection stays as it is. The data model is to be clear, optimized and easy to extend, which does not mean the fewest tables.

## 2026-12-28: fewer special cases in epochs and enrolment (issue 581)

After her answers in issue 576 the undo of a removal is gone: whoever wants a module back enrols again. No grade comes before the others at a limited offering any more, the lot alone decides. Series over several epochs are gone, *Nur für alle Epochen* and their common draw too: an offering belongs to its epoch, and whoever attends all year is enrolled in each epoch, for example by copying the epoch with its enrolments. After the enrolment window a student and her parents enrol and propose nothing any more, the pages say whom to ask; the coach, the school admin and the offering's teacher enrol then, and the coach reads it when it was the teacher. The reminder of a trial nobody decided goes to the school admin for a child without a coach.

## 2026-12-28: no command tells about a kept child (issue 566)

A test calls every command in two schools that differ only in where a child is whom a pickup restriction keeps from the caller, and the answers must be the same. It found numbers and a name that gave the child away (reminders of announcements, the cancel and the change of an offering, classes, dates, surveys, slips with logins), and two calls that ended in an error; all are corrected.

## 2026-12-28: small faults found by walking through the product (issue 572)

A completion sheet can be taken back. After an absence is reported the page says first what the family still has to do, and below it what follows by itself. Plan and search name the child, and a guardian changes the child in the search. The epochs page opens on the next epoch, the day sheet on the reader's grid, and it says when nobody is in a grid. The start page of a teacher shows places asked for and the grid of offerings without a time. The office is called *Sekretariat* everywhere.

## 2026-12-28: the team in the day sheet (issue 565, issue 561)

Beside *Kinder* the day sheet has the view *Team*: who is there on a day and what they do, what is open and who is free, substitutes for a day, meetings and notes, on the screen and as a PDF. A substitute, a meeting or a new time of an offering asks before it is saved when the teacher already has something then or does not work then. Whoever stands in checks the module in on this day, also without being a teacher. The blocks are called W1, W2 and so on everywhere; fixed blocks have no number. Whose children a teacher marks *nicht da* follows from the staff plan.

## 2026-12-28: chores by level (issue 520, issue 205)

The school sets for each level whether a chore list belongs to a class or to a site and level, how long a chore lasts (school weeks, epoch, day), whether it is checked, how a skipped one is made up for and what parents see. Free places and who stands in are proposed; counts and skipped chores are read by the team only. The chores are deleted a year after the end of the school year.

## 2026-12-28: the menu declares all 14 allergens (issue 322)

The kitchen can declare sesame seeds for a dish, and the emergency card calls this allergy by the same name.

## 2026-12-28: payroll is not part of Schulkern (issues 575, 578)

The owner decided that Schulkern has no payroll until further notice; existing software is looked at first. Payroll was planned as Phase 4 and nothing of it was built. Its 14 requirements, the journey `UJ-18` with 49 steps, its boards and its milestones 4A and 4B are out of the documents, and ADR-28 holds the decision. Schulkern keeps no salaries, bank accounts and AHV numbers of the team, so the statistics of the staff are exported without an AHV number. A personnel number and the file *Adressen des Teams* for a payroll program stay planned.

## 2026-12-28: special days with their own offerings (issue 562, wish 542)

The school makes a special day, for example a project week, for chosen sites, levels, classes or children, with its own times and its own enrolment window. Every teacher enters her offerings and releases them herself. From the release of the special day on, the children it holds for have only its offerings on those days, beside the fixed blocks and their coaching appointments: in the week plan, the calendar, the day sheet, the emergency list and for who teaches whom; for everybody else the usual plan goes on. Children and parents get one notice. When a teacher is away from a usual offering that goes on, the school leadership lets it drop out on that day or names a substitute; an offering whose children are all at the special day drops out by itself, unless the school decides that it takes place. Changing an epoch names the special days that would lie outside of it. The line in the year report and the copy into the next year follow.

## 2026-12-28: faster pages and queries (issue 563)

With a school of 570 children all reading calls together take 6.5 s; before they took 24.2 s in the first measurement and 17.6 s in the second one. Calls above 100 ms: 8, before 53 and 46. The slowest ones were the week overview of the coaches as a PDF (2.6 s, now 0.2 s), the list of the permissions (1.0 s, now 0.03 s) and the enrolments of an offering (0.9 s, now 0.01 s). What the pages show is unchanged. `ci/speed.sh` repeats the measurement.

## 2026-12-28: diagnoses go one year after a child left (issue 547)

The diagnoses of a child, their documents and the consent for them are deleted one year after the child left. The school can set another time, or that nothing is deleted.

## 2026-12-28: *nicht da* for the own site and level (issue 561)

A teacher marks every child of the own site and level as *nicht da* on the day sheet, not only participants and coachees, and takes away a mark there that somebody else set. Site and level belong together: they are where the teacher has a class, coachees or offerings or stands in for somebody.

## 2026-12-28: the offerings of a module by epoch, and an epoch copied with its enrolments (issues 540, 541 and 559)

On *Meine Module* the offerings of a module stand by epoch; only the running epoch is open, and the other teachers who give the module stand at their offerings. A list of participants can be downloaded only for a released offering.

A copy of an epoch or of a single offering can take the enrolments along where the school allows it for the level. The children stand in a list beside the drafts, which the teacher, the coach and whoever prepares the epochs can change; the release enrols them, and the families see it when the coach has confirmed the plan; what they choose meanwhile is judged without it, and the coach has a hint when both are at the same time. An epoch is copied into once, the page says by whom, and the copy can be taken back while nothing of it is released. The school admin names who prepares the epochs.

## 2026-12-28: the module overview of the year (issues 552, 553, 554 and 557)

The school leadership writes what stands beside the module overview of the year, with a preview, paragraphs, lists, bold words and two placeholders. It is read in the evaluation, in its PDF and in the enclosure of the year report; an empty text shows nothing. What the school asks for a completion is a setting, 60 per cent at first, and a new offering begins with it.

A template of the year report encloses the module overview alone or the whole evaluation of the year. The table has the column *nicht abgeschl.* Whoever corrects a finished report can withdraw the earlier version: once the new one is finished the family reads only that, and the school leadership keeps the old one. A PDF of all finished reports that holds a withdrawn version is not given out any more; the page offers a new one.

Questions answered by the owner on 2026-12-28: the school sends the confirmations to the communes without asking the parents, and the form tells them, with the copy they get (543). Schulkern sends no emails to communes, also none with a protected link (544). The federal data protection act applies to the school, and the periods and templates stay (545). Before the first real payroll the school calculates two months in parallel (546).

## 2026-12-27: the end of the year reports (issues 548, 549, 550 and 553)

A year report can end with place, date, a line of the school, a signature and the name. The school says for each template who signs: nobody, the school leadership or the child's coach. Everybody who signs keeps the picture of the own signature in the account; without one there is room to sign by hand. What is finished keeps its end.

*Gegengelesen* asks before it ends the reading, and the reader can go on until the coach does. The coach and the school leadership read the notes also beside the finished report. A feedback goes into the running text with one click. A template of last year comes along with its days on the same weekday. Ready words with three forms stand beside the placeholders, and *Noch offen* shows the day and the class of a child clearly.

## 2026-12-27: confirmations for the communes (issue 539)

The office keeps the communes and says to which one each child belongs; families name it in their form. On a day that the school sets once, the confirmations of school of all children are ready, listed by commune, with who still lacks a commune or a date of birth. A click finishes those of a commune. Whoever enters later, moves to another commune, comes back or leaves during the year brings a hint, but nobody at the regular end after the last grade. The parents get the same confirmation as a copy among their letters once it is noted as sent. What was finished and is not true any more, because the last day, the commune or the name changed, is marked and in no PDF (migration 0641).

The office loads one PDF for each commune, sends it itself and notes that, also for a single child. Schulkern sends no email to a commune.

## 2026-12-27: how long a criminal record stays (issue 535)

The head of the partner school confirmed the start value: the criminal record of somebody of the team is deleted one year after the exit. The school can set another number.

## 2026-12-27: letters and confirmations (issue 537)

The office writes letters about a child from templates of the school: *Schnupperbestätigung*, *Anmeldebestätigung*, *Schulbestätigung* and *Austrittsbestätigung* are there to begin with, and the school leadership changes them and adds others, in up to four languages. Name, dates, school year, salutation and address are filled in; what is missing is named and typed once. The letter carries the logo, the place and the date, and the signature that the person of the leadership stored herself. A finished letter never changes. It is printed, or sent to the parents of one household, who open it after signing in.

A child who comes for a trial is entered with her name, days and the address of her parents, and stands in no list of the school. When she is enrolled, her data and her letters are taken over; the office says her first day and for which of her parents the address of the trial holds. Without an enrolment they are deleted after the time the school sets, and the letters of a child some years after she has left or after the letter was written, whichever is later, and never within 30 days of writing or sending it (migration 0640).

## 2026-12-27: own fields on a list, questions to the parents, lists shared in the team (issue 494)

An own list takes fields for what the school does not know yet, with one answer for each child or each family. The team fills them in, or the list asks the parents of exactly its children: a notice and an email, a last day that can be moved, a reminder by click, and a hint to whoever asked while answers are missing. Parents see only their own answers. A list can be shared with single people of the team.

## 2026-12-27: lists of children that the team puts together itself (issue 493)

Under *Personen* the team has *Eigene Listen*: every child with name and class, and beside them any field that the school keeps about a child, and empty columns to tick. A list is filtered by every answer, sorted, grouped, counted, shown with or without names, and printed in portrait or landscape. The office saves templates for all, everybody her own lists. Who may not read a field sees that it is missing, and no row and no number tells its value.

## 2026-12-26: the next school year: lists, what is open, settings, and two parts for the team (issue 415, issue 525 second step)

The class list and the coach list show the school year in preparation, on the page and in the PDF, marked as such; a coach changed there stands in the preparation and nobody is told. The page of that year lists what is still open before the release, each point with its children, and the overview of the school admins says how many points there are. None of them prevents anything. The school sets its last grade, whether the coach stays at a change of the level, whether half-days and lunch are checked every year, and how long a release can be taken back. An exit hands over nothing of a year in preparation, and the page of the exit says so.

The school admin can release two more parts of that year for the team (migration 0610): which coach has which child, and the classes with their children. Every coach reads all children of her level at her site, never her own child. A part released for a site or level shows only its children, and goes to whoever works there or has a child or a class there. She confirms, and writes back about a child or the whole; what changes afterwards is told in one notice. Families learn nothing of it.

## 2026-12-26: documents of the team (issue 523, second step)

Whoever keeps the documents of a kind for a shorter time reads first how many the next night deletes, and confirms it. Somebody who starts on a later day stands in the list of the team, so her contract is filed ahead. Every refused access to a document stands in the log.

The same kinds of documents exist for the people who work at the school, by site and function: they send theirs under *Meine Dokumente* in the menu of the account, the school leadership checks them, and the secretariat sees only the kinds that are opened to it. The list *Was fehlt noch?* has the team beside the children, and a reminder comes before a certificate runs out (migration 0632). The start template has *Arbeitsvertrag*, *Diplome*, *Strafregisterauszug* and *Erste-Hilfe-Diplom*; the contract stays ten years after the exit, the others one, until the school sets its own number.

A family, and a member of the team, now read the reason why a document is not needed.

## 2026-12-26: documents of the children (issue 523, first step)

The school says which documents it needs of a child: for whom, how often, who sees them, whether they are archived or go into a bin, and how many years they stay after the child has left (a contract starts with ten years, every other kind with one). Families send PDF or photos and see what is missing; the office checks, gives back with a remark, enters paper and *nicht nötig*, prints what is missing and sends a message with a deadline and reminders to those from whom it is missing (migration 0631).

The start template has *Vertrag* and *Zahnarztbestätigung*. The documents about the diagnoses stay where they are; the new page leads there.

## 2026-12-26: notes of the conferences and short talks (issue 516, second step)

Whoever was at a conference writes internal notes for the team of the level and the head of school, and notes for the parents. The parents see theirs after *Mit den Eltern teilen*; from then on they are only added to. With separate conferences each household reads its own. Two people who write at once see both texts (migration 0590).

A call, a word at the gate or an email becomes a short talk: after a tap on a number in the telephone list the page asks *Gespräch notieren?* with everything but the text filled in. The page of the child has the conferences and the talks in one list, as long as the child is at the school.

Care staff read the notes of the conferences they were at and the talks they wrote themselves; a setting under *Kommunikation*, off by default, lets them read those of their level (migration 0591).

The demo has a conference with both kinds of notes, one of them shared, and two short talks.

## 2026-12-26: the check-in on *Wer ist da*, of a module, and the week of the absences (issue 521, with slices 7A.1 to 7A.3)

The team of a level ticks on *Wer ist da* who has come: her own level is open, *e* stands for a reported absence, everybody sees live who ticked, and *Fertig* names whoever is missing. The school sets for every level of a site whether each child is ticked or everybody counts as there, whether the parents are told at once or when somebody of the team or a school admin decides it, and the deadlines. A missing child is a case with the contacts, *Ich übernehme*, each call with its result and the outcome; a late arrival closes it, and *Ein Kind fehlt seither* opens one after the check-in. A tap on a name shows whom to call, who may fetch the child and, for whoever may read it, the important information. The overview counts reported, unreported and late half-days and marks who is often late (migration 0421).

*Tagblatt* sorts by module too: its teacher ticks and finishes the list, and only the module's teachers and the coach hear who is missing (migration 0422). Under *Absenzen* a page shows the week with the half-days and the visits.

*Ein Kind fehlt* on the care tablet (`UJ-09.S49`) waits for that tablet (6C.6). The alerts go by portal, email and, on a device where it is switched on, as an urgent push.

The demo has the check-in where every child is ticked and the parents wait, with four weeks behind it.

## 2026-12-26: the dates of the school year for the team (issue 526, issue 525 first step)

Every date can say who of the team is there (migration 0580). The office enters anybody, everybody of the team herself with *Ich bin dabei*, and *Nur wo ich dabei bin* shows one's own dates. Whoever is entered or taken off by somebody else gets a notice, the school admins a hint when somebody does it herself. Families do not read it anywhere.

While the next school year is in preparation the school admin can release its dates for the team: for everybody, for sites and levels or for single persons, with a day until when they confirm (migration 0581). The team confirms the dates as a whole and writes back about one or all of them; the school admin sees who is missing. What changes afterwards is collected and told in one notice, and only that is confirmed again. Families learn nothing of it, also when drafts are finished. The switch that would have shown the whole preparation to the staff is dropped for this; the coaches, the classes and the epochs follow in the same way.

## 2026-12-26: what the families allow (wish 450, third step, issue 492)

The school sets what it asks the families beside the photos, for example the village at noon or taking away a phone, on which level, with which answers and whether the child answers too. The most careful answer holds, and no answer is never a yes. An answer holds once the office has taken it over; until then a more careful one is shown as *Widerruf gemeldet*, and a setting lets it hold at once. *Was ist erlaubt* shows the team what is allowed for each child, never who said no, with filters and as a PDF. The photo consent follows the same rule, so a guardian's answer about photos waits for the office too (migration 0601).

## 2026-12-26: the form of the families once a year (wish 450, second step, issue 491)

The school admin starts a yearly check with a deadline, and every family is asked to look through its form. Whoever has not confirmed is reminded a week before and on the day (a setting) and by hand from the list of those who are open, by site and level. A family that comes later gets the form at entry. The form can be printed with what the school has, and the office enters what comes back on paper in the name of the guardian. What is the same for brothers and sisters is entered once (migration 0600).

## 2026-12-26: one word for one thing (issue 517)

The words of the head of the partner school hold on every screen, in every PDF and in every notice, in all four languages: *Epochenplan* for the modules a child chose, *Belegung* for the half-days and middays she is at school, *Angebote nach Zeitfenstern* for all offerings of an epoch, *Tagblatt* for the day sheet, *Blockzeit* for the *Modulform* of supervised work time, and *Alltag* for the pages of the day in the menu of every role. *Wochenplan* now means only the personal tasks of a week, and *Einschreibung* only a place in an offering. How the *Modulform Blockzeit* is called is a setting of the school in *Epochen* (migration 0570). The glossary holds the words, and the gate of the dictionaries reports an old one.

## 2026-12-25: the week plan of a child, second part (wish 518)

Week plans are printed large, one week to a page with pictures, or compact, two weeks to a page, also empty to fill in by hand, with or without the look back and for several children at once. A task can have a picture, one of the school's collection or one the coach uploads, and a small table that the child fills in (migration 0561). The family downloads all plans of a child as one PDF. A hidden look back is on no paper and in no file. The plans are deleted one year after a child has left; the school admin can set another time, and the family sees the day.

## 2026-12-25: notices, the menu, who is free, deputies, slips and the calendar (issues 509, 504, 514, 519, 398 and a part of 521)

A notice opens as a page of its own with the whole text and one button that says where it leads; the page it leads to has the arrow back to the same place in the list. Unread notices stand in bold. The email about one notice leads to its page.

The menu beside the page is as wide as its longest entry, and a handle at its right edge makes it wider or narrower, down to the icons alone.

*Frei* in the timetable of all offerings counts only children who are at the school in that half-day by their half-days.

A coach enters, changes and ends her own deputy, for all or for single coachees; the families are told only when somebody chooses it, and then see at their child who stands in (migration 0493). The deputy does everything the coach may, the important information and the rest of the health tier included.

Guardians with custody print the slip with the logins of their own child. A school can keep only changes in the log of the logins (migration 0492); the demo does.

A click on any date field opens a calendar; typing stays.

## 2026-12-25: rounds of conferences with slots the families choose (issue 516, first step)

The office keeps templates for the conferences with parents and makes a round from one (migration 0540): the day comes from the dates of the school year, and each level has its own slots, rules and texts. Every child has a team, proposed from the last round; everybody blocks the times she is not there, single children are not invited, and the office opens the slots.

The families see only the times at which their whole team is free, for brothers and sisters also times that follow each other. They can ask for another date or say that they want none. The program reminds them, assigns a slot after the deadline where the school wants it, and tells the school admins for whom there was none. The list stands by team or by person and prints as a PDF. The booking that was there stays the only one: a teacher's own slots and those of a round share the rule that nobody of the school is in two places.

The demo has two templates, a round that is open and one in preparation.

## 2026-12-25: the form of the families (issue 490, wish 450)

The school admin puts *Organisatorisches* together for each level: which blocks, in which order, and blocks of the school's own with text, number, yes or no and choice. A guardian finds it on the start page filled with what the school knows, corrects field by field, goes on later, and confirms. The office sees old and new side by side and takes each field over or declines it with a reason; half-days and lunch begin with the new school year or on a day it chooses. The other parent reads what changes (migrations 0491 and 0530).

Under each block stands who reads it. A phone number is agreed to for the readers of that day; other readers need a new yes. A week that breaks a rule of the school the secretary gives to the school admins.

Every value stands once, where it always stood: a directory in core names what there is about a child, its kind and who reads it. The first language, the nationality and the answers to the school's own questions stand on the page of the child, each only for those who may read them.

Half-days and lunch can begin with the next school year once it is released; while it is in preparation the office reads that the change can wait for that. In the summer the form shows the half-days and the lunch of the year that ended. What the office takes over holds for every later day, also where another week, an end or a later school year was planned already. When a child leaves, what still waits is closed and the guardians are told.

The demo has a form with a block of its own, one family that is half way and one whose changes wait.

## 2026-12-25: the week plan of a child, first part (wish 518)

A new feature `weekplans` (migration 0560): the coach makes the personal tasks of a child from one coaching to the next, and the child ticks them off online. The school admin switches it on for each level and gives each level the areas a new plan begins with; until then no level has it.

A new plan begins with the template or like the last one. What is not done is proposed, also from older plans, until the coach takes it over or leaves it out. A task can have steps, a learning goal, material and a link, and one task can go to several children in one step. A plan is a draft until it is released; nobody else knows of a draft, and nobody gets a notice about a plan. The child adds tasks of her own and looks back on her week; the coach can hide a look back that is too personal, then only the child, the coach and the school admin know of it. It is stored encrypted.

The team sees the released plans of the site and the level where it works or coaches, by site, level and coach, and the coach sees whose plan is missing this week. The menu entry of the office for the weeks of the epoch plans is called *Epochenpläne*, so the two do not have the same name.

## 2026-12-25: holidays from a calendar file, the letter with the dates, and new and moved dates (issues 510, 511 and 513, additions to 447)

School admin and secretary read the holidays of the canton from an .ics file (migration 0514). The preview says what is new, changed, unchanged or edited by the school; what is taken over is a draft that changes nothing until the school admin releases it. The same file twice adds nothing.

*Brief ansehen* shows the letter with the dates for a family or for a site and a level, with a text the school admin writes once for a school year, and prints it. A household gets one letter that names the child at each date, and no letter names a child to somebody who may not read about her. *Zurücknehmen* is called *Haken entfernen*.

A date that is entered after the dates of the year were released tells everyone it is for. When the day of a released date changes, *Termin verschieben* decides: with it the date says *verschoben vom* and everybody reads the old and the new day, without it the change is a correction. *Alle ins nächste Schuljahr kopieren* always stands there and says when the next school year is missing.

## 2026-12-25: the next school year in preparation (issues 413 and 414, wish 401)

The school admin creates the next school year while the current one runs, and it is in preparation (migrations 0510 to 0513). Schulkern copies the classes and proposes for every child whether she stays or finishes, her grade, class, level and coach, by the settings of the school. The proposal follows the current year by itself, and nothing of it stands where the rest of the program reads who is enrolled. A year created before this change that has no children yet is in preparation too.

School admin and secretary change it over weeks: who goes, repeats or skips, class, level and coach, for one child or for many in one step with *Rückgängig*, where a group goes, the classes with their places, and children who enter. Two people at the same child do not overwrite each other. The whole preparation can be reset, and an empty year removed.

Nobody else learns of it. For families, students, finance, kitchen, bus and the data protection officer the year does not exist; teachers and care staff read its epochs and offerings, as they plan them, and nothing about a child. Its dates and holidays are the office's until the release, which comes with issue 418: until then a prepared year cannot be released, and the current year stays the one of today.

The demo always has a year in preparation.

## 2026-12-25: one search on every list with people, and small faults of the lists (issues 502, 503, 505 to 508, 512)

Every list with people has the same search field: first name, last name and class, for adults the role as well, in any order and without accents. The numbers, the sums of the evaluations and the PDF follow, the PDF names the word, and the word is kept nowhere; an export of the class list wrote it into the trail until now. The missing at the assembly point and the portions of the kitchen stay whole. A check fails when a list has no search or a new page does not say whether it lists people.

*Fall öffnen* opens the case of this child: the page did open, but below the red boxes of all others, and the names changed places. Several cases of one alarm stand in one box with the number, the alarm and every name.

The lines of the telephone list begin below the name, and the class list has one column for the name with the coach right beside it. The demo has the classes and coaches of the year before. The whole team reads *3. Klasse, 5H*; the official class stays with the school admin. The weekly hours of the levels stand beside their names, and before a class or a coach is changed the page says who will be told.

## 2026-12-25: the lunch list (issue 411, wish 396)

*Mittagsliste* shows the kitchen, the care staff, the teachers and the office who is registered for lunch, by level, then the staff, the guests and the visits, each with first name and initial, and who is there at midday with her own food. The week is what is registered and prints as a PDF without hints; the day takes absences, single days, trips and visits into account, live, and counts by the same function as the kitchen. Menus and consented allergy tags stand there for the kitchen and the care staff alone.

Announced visitors who eat along are now in the count of the kitchen too.

## 2026-12-25: lunch by weekday through the office, a flat rate, and the lunch of the staff (issue 410, wish 396)

The school sets who enters the weekdays of a lunch, the families and the office or the office alone; single days stay with the families until the cutoff. From the first day of a month on it bills per meal, a flat rate per month by the number of weekdays, or not at all. With the flat rate a month costs what the weekdays on its first lunch day cost, whatever happens in it, new weekdays count from the next month, and *Kulanz* takes back the whole month. A month that has begun keeps its way of billing.

The office signs a colleague in or off for a single day too. The staff eat by weekday too, also people of the staff plan without a login, whose meals go to the cost centre. An absence in the staff plan takes the lunch off its days by itself (migration 0418).

The demo bills a flat rate since the beginning of the month, its office enters the weekdays, and a teacher eats every week.

## 2026-12-25: the assembly point, a child missing after an alarm, and both without a network (issues 407 to 409, wish 395)

Teachers, care and the office start a drill or an emergency for their site from *Wer ist da*. Everybody concerned is told and sees a red bar on every page; they tick off together and live, the missing stand on top, and a tick is a fact with the time of the tap, so the list is the same in whatever order the ticks arrive. Ending needs an answer about everybody who is open. A list nobody ends reminds every half hour, and the next start closes it. The log is for the office and the school admin (migration 0416).

Every child missing at the end becomes a case. The school sets who is told at once besides the school admins, and whether the parents wait until a school admin decides it; until then every school admin is reminded, and later the coach reads the numbers of the parents. The parents answer whether the child is with them, the police is noted and called off, and a tick that arrives after the end stands on the case (migration 0417). Whoever a pickup restriction names hears nothing.

Without a network the ticks wait on the phone and go out once it is back. When the phone has dropped the page meanwhile, the portal opens again without a network, only on the running alarm; what it keeps for that is shortened to first name and initial and goes with the end of the alarm, the sign-out and the sign-in of somebody else.

The demo has a finished drill of the last school day.

## 2026-12-25: the diagnoses of the children, with a sealed store for their documents (issue 489, wish 449)

The office keeps one text about the diagnoses of a child and whether the documents have been handed in (migration 0471). Guardians send a PDF or a photo, see that it arrived, and take it back until the office has checked it; the office is told. The coach reads the text and opens the documents; the teachers and the care staff of the level read the text once the parents agree, and no longer as soon as they take it back. Under *Personen* there is a list with filters and a search in the texts, which only the school admin prints. After a child has left, only the school admin finds anything; how long it stays is a setting, and without one nothing is deleted.

The documents lie sealed in a store that later features use as well (migration 0470). Every look, change, upload, opening, deletion and print is in the access log.

## 2026-12-25: nothing is lost between two school years (issue 499)

Until the classes of a new school year are entered, every child counted as gone from its first day on: the morning run deleted the numbers of *Telefonnummern zum Abmachen* for good, nobody could enter one, and the telephone and emergency lists, the important information of the coach and the notices of the staff lost the children for a while. One rule in core (`attending.At`) now says who has left, and all of them ask it. So do the events and the conferences, which marked children as gone and cancelled booked slots, the logins for external services (migration 0472, comments only), which were deleted too early after a late import, and the calendar links. The logins no longer go 120 days after the end of a school year when no next one is entered.

On the first day of school parents can report a child absent whose new class is not entered yet, and the office sees it; such a child can be put on the bus, stands in the choice for the lunch, and her family hears when the school year moves (migration 0490, issue 105).

## 2026-12-24: who is there: the midday, the staff plan, the list and visits (issues 403 to 406, wishes 395 and 397)

A school day has a morning, a midday and an afternoon. The school sets from when to when each lasts, or that it has no midday, and how long before and after a border a list also shows the people of the part next to it (migrations 0411 and 0414). In the week of a child, a midday on a day with one half-day is added with a tap (migration 0412).

The office enters for every member of the staff at which site, with which level and in which parts of the week she works; the week of a colleague can be taken over, single days differ, and somebody without a login has a last day. Everybody in the plan reads her own week under *Mein Einsatz* and enters her own days and absences, never with a reason (migration 0413).

*Wer ist da* opens for teachers, care and the office on now, at the own site: who is there, by level, the adults first, with the numbers, who is somewhere else, who has just left and who is about to come. It follows absences, the staff plan and visits live; a module at another site stands there when the page is opened or a part of the day begins. The week of a site is a PDF for the emergency folder. Somebody a pickup restriction names finds the child on no list and reads no number for the site of the child's class, on any day.

*Besuche* announces somebody who comes for a day, for example to try the school. The team of the level at the site is reminded on the last school day before, at a time the school sets; the name is deleted after the day (migration 0415).

## 2026-12-24: the app starts in one wave (issue 495)

The device remembers its last start page and loads everything it needs at once, instead of one part after the other; at 100 ms latency and 10 Mbit/s the start page stands after 0.8 to 1.0 instead of 1.9 to 2.4 seconds. The files travel with Brotli, about a tenth smaller than with gzip. CI runs have shorter jobs. On the demo every subject has a colour of its own.

A call that its person leaves while its query runs causes no error in the server's log any more; a query that the database stops itself still does. On the evaluations of the coachees, a question about a typed remark goes when a newer answer has overtaken it, and the PDF is of the figures on the screen (issue 105).

## 2026-12-24: absences, the school bus, the care groups, urgent messages and the pickup restriction (issues 253, 265, 268 and 363)

Guardians report an absence in one form under *Alltag*: half a day, a day or several, with a reason and a note for the teachers. The form names the school days that count and what follows; the lunch follows by itself. The other household learns the days, never the reason; days that are over go to the secretary as a request (migrations 0403 and 0408). Every teacher and the office read who is absent on a day and why, and the day sheet shows them apart from the marks *nicht da*. The office's phone number and *Mittag*, the border between morning and afternoon, are settings of the school (migrations 0404 and 0405).

The school admin keeps the lines of the school bus with their stops and times, the groups of the care with places and prices, and the prepared texts of an urgent message; the office enters which child rides when, and the families and the driver are told (migrations 0400 to 0402, 0406 and 0407). The trips themselves, the bookings of the care and sending an urgent message follow with later slices.

A new guardian starts without rights, or with those the school proposes, and can be invited in the same step; rights can hold from a later day on (migration 0409). The child's own calendar link ends with a pickup restriction (migration 0410). A pickup restriction has one form under *Personen*. The care staff, whose view starts on the new list *Abholen*, and the office see it in red at once. The person it names, whatever she is at the school, finds nothing of where the child is, on no page, in no notice, calendar, file or live event, and is never told why; what she had reported waits for a call of the office. The emergency list to hang up follows the same rules: she finds the child on no list and prints none, also when the restriction begins later, and *Nicht an … übergeben* stands on the paper from its first day on.

The demo shows all features, with a few invented examples of each. In the year reports, a text suggestion keeps what is typed while it is being saved, and closing an editor no longer asks about words that were saved meanwhile.

## 2026-12-24: coaching over noon, targets from an epoch on, and the evaluations (issues 484, 485 and 486, wishes 465 to 473, 475, 476 and 483)

A time grid may have windows only for coaching, for example over noon, and a colour for the coaching cards (migration 0450); such a window stands in a week plan only where a coaching takes place. The coach's week shows her module and a coaching of the same time together, and says in which epoch two of them overlap. *Ausnahme* and its reason stand only at the child they are about, with the cause (migration 0451 sorts the ones that exist); what overlaps in the coach's own week, and a child who is not at school at the time, are hints without a reason. After a coaching for several children the list of all coachees is back, and after one opened from the timetable of the start page that timetable is.

A target the coach sets holds from that epoch to the end of the school year. An epoch that is over keeps the one it had. In the new school year the coach is reminded of an own target and takes it over with one click.

The evaluations are filtered by site, level and coach, and the choice is kept (migration 0452). The details of a child open below her row. The coach decides for each child whether *Ziel* is printed; the parents never see it. The year evaluation has the epochs one below the other in the colours of the school and of the subjects, on the screen and in the PDF.

## 2026-12-24: whose module it is, and where a click leads (issue 488, wishes 479 to 482)

The lists of the modules say who wrote a module and who teaches it, and the search finds both. *Meine Module* has what she wrote and what she teaches this school year, with the way to each offering, also in another epoch; a colleague's module of an earlier year is no longer there. The PDF of the list and of the timetable stand at the same place. Whoever chose an offering in the place of one she gave up is in the week plan afterwards, with *Rückgängig*.

## 2026-12-24: the emergency list to hang up, and the important information of a child (issue 463, wish 448)

*Wichtige Infos* are written down once at the child, by the secretary, the school admin or her coach, sealed like the health profile and with every access in the log. Parents report a change under *Gesundheit und Notfall*; it holds once the office has confirmed it. They also say whether the text may stand on the list on the wall.

*Personen* has *Notfallliste* for teachers, the care staff and the office: whom to call about each child, from the telephone list, and the important information in a frame, or *im Sekretariat nachfragen* without the consent. The PDF has the date in the title and the emergency numbers and the sentence for the team on every page, which are settings. When something on a printed list has changed since, the office reads it on the dashboard until the list is printed anew or taken down (migrations 0430 and 0431). The demo has a few invented examples.

## 2026-12-24: the week plans of all coachees, and all of them in one PDF (issue 459, wish 457)

Coaches have *Übersicht* under *Coachees*, the office *Wochenpläne* in the menu: a small table for each child with a line per day, the windows, times and noon of her own time grid, *frei* where nothing stands and grey where she is not at school. It opens with the own coachees and the running epoch; site, level, coach and class are kept for the next time. *Alle Wochenpläne als PDF* prints the week plans of the children on the page in one file, a page each, and single children can be left out.

The school admin switches the overview on for each level in *Epochen* (migration 0399); without a setting there is none, and the file exists everywhere. A coach reads the children of every site and level where she has coachees, also those of other coaches. The demo has the overview for the Mittelstufe.

## 2026-12-23: the dates of the school year and the official class (issues 455 and 456, wish 447)

Everybody has *Termine* in the menu. The school admin enters each date once, with a kind of the school's own list, the sites and levels it holds for and whether it is for team and parents or the team alone. Families see the dates of their children, the staff those of the places where they work, in Schulkern and in the subscription on the phone, which now everyone of the staff has. Holidays and days off are among them and still stand in the settings: it is one entry (migration 0398 keeps those that exist). A date or a holiday that moves or is cancelled tells everyone it is for, with the old and the new day. All dates of a school year go into the next one on the same weekday, as drafts until they are released. The office ticks which family has received the letter with the dates.

The school admin sees beside a child's class the official one of the canton, computed from the birth date by a cut-off day and an age of the settings (migration 0397). Nobody else gets it, and it changes nothing. The school admin and the secretary change the real grade and class on the child's page; everyone concerned is told, and the next imports keep it until the end of the school year.

The notices about the children's logins have a topic of their own among the choices for emails.

## 2026-12-23: the logins of the children for external services (issue 453, wish 398)

A new feature `logins`, which can be switched off. The school admin keeps the list of the services, with their fields and the levels they hold for. Coach and secretary enter user names and passwords for a whole class in one go, paste a copied column and let missing passwords be made up; slips are printed for a child or a class. A teacher looks up the children she teaches in the running epoch, students and guardians with custody look up their own.

A password is stored sealed, appears only after *Aufdecken* and for one minute, with a second factor of the last ten minutes. A log says who looked at, changed or printed which login, for a year. The logins of a child are deleted 30 days after she left (migration 0396). The demo has made-up logins, which the nightly reset seals anew when its job has the field keys.

## 2026-12-23: what is still open, the second reading and the next school year (issues 380, 381 and 382, wishes 374, 375 and 376)

*Noch offen* has everything a person writes in the reports, also for the care staff a template names, and a line on the start page of a teacher leads there. A coach sees for each child what is missing and from whom, and reminds once a day. The school sets the days of the four stages, may name them and switch two of them off; on the day the reports open and some days before a stage ends whoever still has something open gets one notice. When a child changes the level, her begun report keeps its template until the coach changes it, and no text is lost.

For each coach the school chooses who reads the reports as the second. That person corrects in the text and writes notes beside it, which the coach ticks off; they never stand in the report. The overview counts the reports by stage and says who has no coach.

A template can be taken over from the year before: everything but the days, with its standard texts to check and its suggestions as drafts. Reports are finished over the summer by the coach of the last school day, and every teacher finds the finished reports of a child on her person page. A finished report that takes back the words of a year summary no longer accepts words typed before.

The demo has the days of the stages, a report to read as the second, one that was read with a note, and the template of last year.

## 2026-12-23: the year report by subject, self modules and the module overview (issue 379, wish 375)

A report can have a field for each subject the student had modules in, without anybody setting it up; its teachers write in it, and what is written stays when her last module of the subject goes. The self modules are suggested as a sentence. A coach adds a field to one report and gives it to a teacher. The table of the yearly evaluation is the last page of the report and stays as it was on the day it was finished (migration 0393).

## 2026-12-23: the year report as one running text (issue 378, wish 376)

A new starting template *Fliesstext*: the coach writes one text of up to 12000 characters. The text suggestions of the school, for one site or for all, go in at the cursor with a click; the feedback of the offerings stands beside the text, and the coach ticks what she put into her words. A feedback that changes after the tick says so, and one without a tick needs a reason at the finish (migration 0392).

## 2026-12-23: the modules and offerings in the year report (issue 377, wish 374)

The teachers of a subject write in one field of the report, and its first sentence comes from the enrolments. An offering is described once for all children; the feedback of the epochs is the draft of the personal sentences, which are written only in the report from then on. *Noch offen* lists what a teacher still has to write, by offering. The school sets when a sentence of a list is suggested: for a module of another level, or for one from a grade on (migrations 0390 and 0391).

## 2026-12-23: who is free, and priority for grades (issues 440 and 441)

The timetable of all offerings says in every window how many students are free then, for the teachers and the office; a click names them with class and coach, with a hint at whoever is on a waitlist or was rejected, and the list narrows to a site, a level or any coach. Families never see it.

A limited offering can give grades a place first, by a default of the school (nobody, the last grade of each level, or chosen grades) or by a rule of its own. The lot decides among them and then among the others, the waitlist and a freed place follow the same order, and whoever waits because of it reads so. Without a setting the draw is unchanged, and an offering whose places are settled keeps what held then (migration 0389).

The demo has data for the lunch: subscriptions, days signed off, meals of the staff and a menu for this week and the next.

## 2026-12-23: the roles of the staff (issue 424, first part)

The school gives each role of the staff its own name, the same in every language. The office gives and takes every role, also several for one person, each from and until a day if it wants; *Schulleitung*, *Finanzen* and *Datenschutz* are given by the school leadership alone. The person is told when it is entered and when it takes effect. When a person's last role ends, her access ends and what she holds is handed over, as at an exit (migration 0388). A role that is not in the form any more ends when it is saved; before, only three roles could be set there.

Specified: roles of the school's own, narrowed area by area from a fixed role (ADR-30, slices 9B.10 and 9B.11).

## 2026-12-23: the coach list and the phone numbers of the parents (issues 394, 412 and 434)

Under *Personen* the list *Mein Coach ist:* shows the children under their coach, for teachers, care staff and the office, and prints for the wall. The office changes a coach in the row of the child and can undo it for a minute; the notices leave after it. The school sets whether every teacher can be a coach or only a person with the role *Coach*; the child's page shows her former coaches (migration 0321).

*Telefonnummern zum Abmachen* takes the place of the phone list of a class: parents release up to three numbers with a label for a child, and the parents of the level at the site and the team read them. The school sets whether a list is for a level or a class and how many numbers a child has. The office enters numbers for parents who agreed, and they hear of it. Nobody has agreed to this list with the old one, so everybody is asked anew (migration 0322).

Fixed: a text for the whole epoch also holds in the week that had its own; the notice of a swap says when the new module still waits for a decision; the form of an offering names no hours for a module that does not count.

## 2026-12-22: feedback of the head of the partner school on enrolment and the week plan (issues 215, 423 and 425 to 432)

Who enrols is set for each level: the student, her parents or only the coach; where only the coach enrols, the family hears once when the plan is confirmed and once per change after that. In the study time the student writes what she works on, for the epoch or for one week; it stands in the week plan and prints. The timetable of all offerings marks her own enrolments with a word and a sign, also for the parents and in the PDF. The *Modulform* is chosen at the offering, the module is only the template; with enrolments the form names who falls below the target hours.

Fixed: a module that begins over noon stands in the week; nothing of another demo person stays on the screen; the search of an epoch finds every offering; the replacement chosen is the one enrolled in; the menu marks one entry; the arrow back leads to the page she came from.

## 2026-12-22: messages, stand-ins, push and the calendar of a child (issues 267, 271, 274 and 283)

The feature `comm`: families and the school write to each other about a child. Messages wait for the end of a teacher's quiet hours, the office and finance answer together, files go with them, and whoever loses the right reads nothing any more. A teacher writes to the participants of her offerings, and the server leaves out of every photo where and when it was taken. A teacher who is away names a colleague who reads and answers for her until the last day; families get an automatic answer in their language. Every notice that is mailed at once can come as a push on one device, without a name (not on the demo). The calendar of a child stands as agenda, week and month, with the same entries in the subscription (migrations 0300 to 0303).

## 2026-12-22: a finished year report (issue 260, wishes 374, 375 and 376)

The coach reads the preview as a PDF and finishes the report; from then on it is frozen, and a correction is a new version. The families read it from the day the school sets, and the office prints a whole site in one PDF. Names print with their own letters in every PDF (migration 0278).

## 2026-12-22: the telephone list and the class list of the children (issues 392 and 393)

Every teacher and the office find a child's contact persons with their roles and numbers, by site and level, by name or by the number that called, and print the list; the roles are a list of the school's own. The class list shows the children by level and class with their coach, also for another school year, on paper without the coach. When the first or last day of a school year changes, the enrolments, the timetables and the lunch that began or ended with it follow, and the families are told of the lunch (migrations 0255, 0310 and 0320).

## 2026-12-22: pages without a network (issue 399)

Without a network the pages still open, also *Notfall*, and a page connects at once when the device has its network back. Signing out works without a network too: what was on the screen goes at once in every tab, and the sign-out is sent before anything else when the network is back. The kitchen tablet keeps the lists it has read for a time and says how old they are.

## 2026-12-22: signing in anew keeps the session of the other tabs

A refresh of another tab that was on its way during a new sign-in no longer signs the person out.

## 2026-12-22: the release binary is a quarter smaller

It holds the web assets and the API documents only packed, and links no template package: 36.0 instead of 48.8 MB.

## 2026-12-22: a page belongs to one account

Two people who use one browser in turn never act on each other's account: every request of a page names its account, the server refuses one that does not fit the cookies, and the page is loaded anew and says who is signed in now. Signing out closes every tab of the person in that browser. A page that was open before the update stays signed in and can sign out; whoever is in the middle of a sign-in, or saves a password, a passkey or a file on such a page, sees *Das hat nicht geklappt* and loads the page once. One browser has one session: signing in again renews it, and what is open in another tab goes on.

## 2026-12-22: milestone 6A, health data and the emergency card (issues 250, 251 and 254)

The feature `health`, off by default: guardians consent and enter allergies, an emergency hint, a voluntary note and the emergency contacts; the class teacher and the coach open the emergency card with their second factor, every teacher on duty in an emergency without. The data protection officer reads who read or changed what and when, never the content, and checks that nobody has altered the log; every night the system checks it too. The keys of the sealed fields are changed while the school works (`schulkern rotate-keys`); `schulkern restore` needs `--by`.

## 2026-12-22: the year report, a template of the school (issue 256, wishes 374, 375 and 376)

The feature `learning`, off by default and switched on on the demo with this version: the school admin builds a template per level and site with sections, sentences to choose and free texts; the coach and the team write one report per child together, and nothing typed is lost. Finishing, the PDF and the family's view follow.

## 2026-12-22: photo consent and consent forms (issue 287)

Guardians decide per audience how far the photos of their child may go, and answer consent forms. A yes holds for the text they read, one no is enough, and everybody concerned is told; a photo that is hidden for want of a consent comes back only with the consent; the office enters papers and checks the public photos (migration 0235).

## 2026-12-22: milestone 5C, passkeys, recovery, exit of staff, several roles (issues 245 to 248)

A person adds, names and removes passkeys in her account, signs in with one and, as staff, uses one as the second factor. A staff member who has lost every second factor gets back in with two people: the office opens the recovery after a check in person, a school admin approves it. The exit of a staff member is planned with a last day and a successor; on that day classes, coachees, offerings and modules go over, and everyone concerned is told. A person with several roles switches between her views, and a notice opens the view it belongs to.

## 2026-12-22: the demo has the size of a real school (issue 192)

Every past epoch of the demo school has confirmed plans, completions and feedbacks, so *Abschlüsse*, *Auswertung*, *Auswertungen* and *Rückmeldungen* can be tried with believable figures. Milestone 2G is complete.

## 2026-12-22: lunch, the larger part of milestone 3A (issues 319, 320, 321, 323, 324, 325 and 220)

The feature `meals`, off by default: guardians subscribe their children to lunch per weekday, cancel or add a single day, and see what it costs; the office waives, reduces and changes with a reason; the kitchen reads its list on a paired tablet; the lines for the accounting leave as a CSV, each once; the subscriptions of before are imported once. The menu plan follows complete in a later pull request. On the phone, more than five entries of the navigation stand behind *Mehr* (migrations 0170 to 0179 and 0270 to 0272).

## 2026-12-22: the first part of milestone 8A, communication (issues 258, 261, 278 and 295)

The feature `comm`, off by default: the school writes letters and events with a registration to an audience, sees which households have read them and reminds the others; guardians book conferences with teachers, one time for siblings, separate times for separated parents where the school allows it; the guardians of a class share their phone number if they want to (migrations 0226 to 0234).

## 2026-12-22: fewer waits and less memory (issue 383)

A page that asks for more than its connection holds waits for its turn instead of leaving a card empty, also with several tabs open. The address of an area a person has no page in leads to the start page. The server needs about 32 MB idle instead of 43. A person with several roles who switches the view stays at the address: the page of the new view opens there, or the start page where it has none.

## 2026-12-22: milestone 2G, reports and statistics (issues 188 to 191 and 193, wishes 163 and 165)

*Auswertung* of a student per epoch and for the school year, on screen and as A4 PDFs: weekly hours enrolled and completed against the target, the sums by subject, every module with its status. A coach reads one row per coachee, writes a remark that the family is told about (migration 0167) and downloads the group as PDFs; teachers and the school admin read the statistics of the school per student and per subject and a teacher's students of the year with a CSV (migration 0169). A module can be marked *Zählt nicht in der Auswertung*: it is in no sum and on no report, unless the school shows such modules for a level (migration 0168).

## 2026-12-22: milestone 2H, the anonymous surveys (issues 207 to 209)

The school admin opens or plans a survey on the offerings of an epoch; students, or the parents of children without a login, rate and comment, teachers read their own results after it has closed and the school admin all of them, with CSV and PDF. A survey on the coaching has up to eight statements of the school. An answer holds no person, time or order, the counts are taken once at closing, and a closed survey never opens again; questions, who answers, period and reminder are settings in four languages (`REQ-CUST-ACAD-068`, migration 0240).

## 2026-12-22: the first load holds only what every page needs

The styles and texts of an area load with its pages, not with the first page of the app, so the app starts faster and new areas do not slow it down.

## 2026-12-22: small corrections of the second train (issues 238 and 364)

When two admins change the evaluation of the same level, the second is told and nothing is overwritten, as on the other cards of the settings. A logo just under 200 KB is no longer refused because the server writes it again a little larger (migration 0201). The nightly reset of the demo queues the reminders and the notice after each epoch. The slices 6C.11 to 6C.13 and 7A.11 to 7A.14 have their story issues (367 to 373), and PLAN states the build order of the milestones 6C and 7A.

## 2026-12-22: milestone 5B, half-day timetables (issues 242 to 244)

The feature `schedules`, off by default: a guardian with custody asks for other half-days with a preview of what they change, and the school admin approves, rejects with a reason or, over a rule of the school, approves with a reason; every household sees it live. The school sets the minimum per week, mandatory half-days per level, a notice period and the start with an epoch (`REQ-CUST-GOV-040`, migration 0200). With `epochs` on, a plan names what lies outside the child's half-days, and the preview names the modules a change would leave outside.

## 2026-12-22: the week plan with real times (issues 353, 215, 214, 355)

An offering, self module or coaching appointment outside the windows of a student's grid gets an extra window with its real time (`REQ-CUST-ACAD-064`). *Rückgängig* in the week plan also undoes a swap and brings several modules back exactly as they were, or as a new pick when something new stands against them (migration 0164); before a pick takes more than one module out of the plan, a sheet names them. Offerings of another time grid carry a coloured frame and the name of their grid (`REQ-CUST-ACAD-065`). The cards of the teacher's timetable open the offering or the coaching appointment, *Ohne feste Zeit* stands above it, and the list below is on the phone only. In the week plan PDF a module has the colour of its *Art* also without a label of its own, and the text no longer stands on the time. The form of a new offering starts on a time grid the teacher's students use, first on one that has the *Art* of the module, and says when no class uses the chosen one. Fixed on the way: an offering with its own time was missing in the teacher's timetable; a guardian for information only got the coaching appointments in the week plan PDF.

## 2026-12-22: the safety and health flows go to their end (specs and boards of phases 6 and 7)

Every flow has a next person, a time limit and an end, and nobody is the only person: the police when nobody is reached, a taken case without an entry opens again, an evacuation from every phone and the care tablet, the bus trip with handover, a check of the empty bus and an alarm when it is not ended, *Notfall* on the care tablet, overdue doses clarified first. There is one form for *Abholverbot*, also for the driver, and the school admin reads health data only with a reason. 57 new steps in `UJ-03`, `UJ-06` and `UJ-09`; the slices 6C.11 to 6C.13 and 7A.11 to 7A.14 are new.

## 2026-12-22: milestone 5A, the look of the school, its languages and sign-in methods, calendars from the office (issues 238 to 241)

The school admin sets the look of the school: a preset or hue, intensity and accent, corners, font and logo, with a preview in light and dark. Every open app, the login page, the emails and the printouts follow, and new accounts start in the scheme the school chose (migration 0180). The school chooses which languages it offers and the default one; whoever loses her language gets the default and is told (migration 0181). Switching the sign-in with Google or Microsoft off tells everyone who uses it that the sign-in link works. The office downloads the calendar of a teacher or a student and makes or renews the subscription link, also for a child without a login (migration 0182). The pages of every PDF are compressed. On the public demo the upload of a logo is refused.

## 2026-12-22: completions after an epoch, feedback instead of a completion sheet, the year summary (slices 2F.10, 2F.12, 2F.13; issues 168, 170, 171)

A teacher gets up to three reminders of open completions on the days the school sets; when every module of the epoch has a status, the student and the coach get one notice, and the coach tells the guardians with *Eltern benachrichtigen* (migration 0155). The school sets per level whether children get an *Abschlussblatt* or a *Rückmeldung*, with or without a part in the *Jahresbericht*; the feedback of an offering has a general part and personal sentences for the coach and the teachers (migration 0156). The teachers of an offering write a *Jahreszusammenfassung* for the *Jahresbericht* (migration 0157). When two teachers fill in the same sheet, the second is told and nothing is overwritten. The demo school has the feedback on *Basisstufe* and *Mittelstufe*.

## 2026-12-22: two admins on one settings card (issue 364)

When two admins change the same class, site, *Art*, grade rule, coaching setting or range of weekly hours, the second is told, keeps what she typed and can load the new state; nobody's change is overwritten. *Neuen Stand laden* puts the cursor into the form.

## 2026-12-22: *Modulform*, the *Modulform Angebot*, the catalog and the timetable of an epoch (issues 184, 354, 357, 356)

The kind of a module is called *Modulform* everywhere; *Art* is the school's own label of a time grid. A sixth *Modulform Angebot* always has a fixed time and counts no weekly hours, but is a module with a completion sheet. The *Art* is chosen at the module and its offerings take it over, with a hint when their grid has none of that name. An ended epoch keeps the *Modulform*, hours and *Art* it was held with; a change that takes weekly hours from confirmed plans needs a reason and is told (migration 0159). *Angebote der Epoche* is the main button of *Module*, with a search field and *Bearbeiten* on every offering one may change. *Alle Module der Schule* has one row per module with who offers it and opens on the running epoch. The new *Stundenplan* shows all offerings of an epoch on one time grid, for staff with number and names of the participants, for students and guardians without any, and as a PDF to hang up; the school decides whether families see it (`REQ-CUST-ACAD-059`, on by default; migration 0160). The demo school offers four *Angebote* in every epoch.

## 2026-12-22: coaching appointments and their time windows (slice 2F.9e, issue 350)

An ended coaching appointment no longer holds its time window, and a new time of a window no longer changes past coaching appointments; whom an offering and an appointment in the same window concern gets one notice of the change. A change of coach writes an audit row for each coaching appointment the student leaves, and the row of a child taken out of a group names the day she leaves. *Ändern* takes the window of the child's present time grid, and a one-off turned into a weekly appointment has no last day (migration 0220).

## 2026-12-22: settings that answer at the button, why nobody can be enrolled, a level from a day on (issues 359, 360, 361)

Every card of the settings says at its button that it is saved, or why not, and the first save is no longer lost when another card was saved meanwhile; when somebody else changed the same part, the form keeps what was typed and offers *Neuen Stand laden*. A new *Art* stands at the bottom with the cursor in its name, and date fields set their dots. When nobody can be enrolled, the panel for several students says why, person by person, and what to do first. A child's level by hand holds from a day on (*Gilt ab*): an epoch that had begun keeps the level it began with, and the form names the enrolments that stay in the old grid (migrations 0162, 0163; `student_level_id`, `student_level_in_epoch`). Steps `UJ-17.S100`, `S101`, `E100`, `E101`, `E102`.

## 2026-12-22: slice 2F.11, the weekly and epoch reflection with the school's questions (issue 169, wish 164)

The weekly reflection asks for the satisfaction with each module and for the statements of the school, the epoch reflection for the questions of the school. The school admin keeps the statements, their answers and the questions in the settings (*Reflexion*, `REQ-CUST-ACAD-057`; migration 0158, `reflection_catalogs`): each save is a new version, so what is answered keeps its wording, and entries with the three earlier questions stay readable. Two admins who edit at once never drop each other's questions, and an answer the server refuses is named with its text while the others are saved. Two reads of the self-reflection that answer in the other order no longer show the older state. Steps `UJ-15.S47`, `E33`, `E34`, `UJ-17.S94`, `E94`, `E95`.

## 2026-12-22: demo data ready to test (issue 217)

The demo school can be tested at once after the nightly reset: the OS classes use the grid *Oberstufe Lernwil* (five windows of 60 minutes, *Auch sichtbar für* the *6. Klasse*), every grid has coloured *Arten*, every grid a student uses has released offerings, and *Coaching-Termine* are set per grid with some appointments entered. The reset also puts the default grid back (name, *Arten*, coaching settings). Steps `UJ-13.S18`, `S19`, `S20`, slice 2F.9f.

## 2026-12-22: boards and specs for phases 4 to 11

Every phase up to v1.0 has its boards, and its journeys name them and have a *Phone* line; only the boards of `UJ-19` (milestones 1D and 2H) and of slice 6C.0 (master data for bus, care and broadcasts, issue 363) are still to be drawn. PLAN lists the 82 slices of phases 4 to 11 with their issues (250 steps, section 6b), and the step gate reads two-digit phases. 44 new steps:

- **Payroll, 4A and 4B** (issues 223, 224): `UJ-18.S40`, `S41`, `E40`. The salary certificate takes whole francs and is replaced after a late correction; the person's data for the certificate and the employer's address have a place.
- **5B, 5C, 6A, 6B** (issues 226 to 229): 16 steps. The minimum of half-days is a setting of the school; a recovery can be declined, a planned exit changed or lifted; support plans need the health consent.
- **Absences, bus, care, substitutes and safety, 6C and 7A** (issues 230, 231): 11 steps. The driver's trip PIN, the pickup list, the settings of the daily features, a missing roll call is a task and alerts no parent. Where a rule names the teacher of a class, a class without a class teacher has the coaches of its children.
- **Communication and admission, 8A and 9A** (issues 232, 233): 9 steps. Changed and cancelled events, conference slots by the teacher, the office's dates and settings of the admission, an expired applicant link.
- **Family changes, privacy, release, 9B, 10A, 11A** (issues 234 to 236): 5 steps. The dates of `UJ-10` lie after the fixture date; a data export takes at most 30 days or names its new date; a private school tells the municipality of an entry or exit.

A sixth menu entry always goes under *Mehr*, for every role.

## 2026-12-22: collected minors of the reviews (issue 105)

Only a held place ends as *withdrawn* while its epoch runs; an entry that still waited ends as removed, also when another pick replaces it, and migration 0166 corrects the older rows whose own columns prove it. A change of a student's coach also tells the old coach's deputy, and the line that says who is told names her. A demo visitor gets no calendar link: the server refuses it and the page says why. A second factor that lies in the future, after the clock was set back, is not fresh. The list *Klassen und Coaches* keeps the class-teacher column when it is filtered to a site without class teachers, and the coaching settings of a grid say *1 Fenster* in the singular. New steps `UJ-15.E67`, `UJ-17.E106`, `E107`. CI keeps one Go cache per day instead of one per commit and runs the Go tests in two parts.

## 2026-12-22: boards and specs for milestones 2G, 3A, 3B, 3C and 5A

**2G, reports and statistics** (issues 188 to 193): the boards show the six statuses, what is not counted, the year list with the percentage, a child without weekly hours (her modules are counted) and a child whose level has feedback instead of a report; the coach statistics with the remark, the deputy and the coachees with feedback; the school statistics per student and per subject with their PDF (`StatisticsPdf`). A module marked *Zählt nicht in der Auswertung* is not on the epoch and year reports unless its level shows it (wish 163). New steps `UJ-15.S68`, `S69`, `UJ-16.S76`, `S77`, `UJ-17.S108`, `S109`.

**3A, lunch** (issue 220): boards for the subscription, the kitchen's tablet, the weekly menu, staff and guest meals, the import, shared devices and the pairing screen. A meal cancelled before the cutoff stays billed (credit only as *Kulanz*); month and quarter are one line over all weekdays; a guest meal is a line with the cost centre and no debtor. New steps `UJ-03.S15`, `S16`, `E16`, `E17`, `UJ-11.E26`, `E27`.

**3B, invoices, QR-bill, payments and dunning** (issue 221): ten boards, three of them PDFs with the measures of the SIX guidelines v2.4. The dunning stages start by themselves; refunds need a normal IBAN of the school; a character outside the SIX set is transliterated, *Łódź* stays; the school admin reads the accounting export and creates none. New steps `UJ-05.S31`, `E31`, `E32`.

**3C, reports, year end, opening items and certificates** (issue 222): boards for the overviews, the year-end report, the import of the open items, the income declaration, the finance settings and the childcare certificate. The billing account gets an external number for the import; the end of the fiscal year is a finance setting; only the declaring guardian and finance see an income declaration.

**After the review of 3A to 3C:** the childcare certificate leaves the meals out and is made per debtor; a credit is offset with the next invoice, also across the change of the school year; a carry-over never counts as revenue; staff meals are open to every staff member. New steps `UJ-03.S40`, `E40`, `UJ-05.S39` to `S41`, `E41` to `E44`.

**5A** (issue 225): the missing states of the theme studio, the login, the languages, the sign-in methods and the calendar links.

A role with more than five menu entries keeps four and *Mehr* in the phone's bottom bar. PLAN lists the 26 slices of Phase 3 (72 steps), and `e2e/steps.tsv` holds their steps.

## 2026-12-21: slice 2F.9e, group appointments, changes from a day on and coachees without coaching (issue 350, wish 176)

A coach selects several coachees of one grid in *Coachees* and enters one coaching appointment for all of them (*Coaching eintragen (n)*; a choice from different grids offers none). Changing an appointment asks *Ab* (the weeks before stay as they were) and *Entfernen* of a group appointment takes out one child or all from a day on; the appointment ends the day before and the changed one is new, so only the children concerned are told. A day before the current week or after the last appointment, and a one-off moved before *Ab*, are refused next to the field. The warning over *Höchstens pro Woche* names the child, the week, the count and the maximum. Every change of a student's coach, also by a roster import, takes her out of the old coach's appointments from that day on. A deputy enters a group appointment for the coach's coachees in her period; a grid with *Coaching-Termine* off offers none. *Coachees* marks *Coaching nicht eingetragen* and filters *ohne Coaching*, live; cards say *ab* and *bis* where an appointment does not hold the whole epoch. `from_day` on `SaveCoachingAppointment` and `DeleteCoachingAppointment` (today when it is not set); no migration.

## 2026-12-21: slice 2F.9d, the coach enters a coaching appointment (issue 349, wish 176)

A coach enters a coaching appointment for one coachee in her plan (*Coaching eintragen*: weekday, a window of the grid or an own time, repetition, first and last day, note); the card *Coaching* shows in the coach's plan, on her *Start*, in the student's and guardians' *Meine Woche* and in the week plan PDF, without WS. Warnings (outside the windows *Coaching wählbar*, over *Höchstens pro Woche*, overlap) are saved with a reason; the child, and the guardians where the grid says so, are told. New service `CoachingService` (`ListCoachingAppointments`, `SaveCoachingAppointment`, `DeleteCoachingAppointment`), migration 0154; a window that becomes a fixed block loses its mark *Coaching wählbar*.

## 2026-12-21: slice 2F.9c, coaching settings of a time grid (issue 348, wish 176)

The school admin sets per time grid whether coaches enter *Coaching-Termine*, the windows that take offerings in which coaching may lie (*Coaching wählbar*; a fixed block cannot be marked), *Höchstens pro Woche* (1 to 10 or empty) and *Eltern benachrichtigen* (`CatalogService.ListCoachingSettings`, `SaveCoachingSettings`; `coaching_grid_settings` and `coaching_windows`, migration 0153; `REQ-CUST-ACAD-054`; `UJ-17.S90`, `E74`). The page *Zeitfenster* shows the summary of each grid and marks the windows. One audit row per grid, open pages follow live, nobody is told. The appointments themselves follow in slices 2F.9d and 2F.9e.

## 2026-12-21: faster CI runs (issue 218)

The Go tests run in three parallel jobs and the journey suite in twelve; both are split by the durations recorded in `ci/shard-durations.json` (`ci/shard-plan.mjs`) instead of by count, and the job `gates` fails unless every Go package ran exactly once and every collected journey test is in the merged report. The database-heavy Go tests of `internal/seed`, `cmd/schulkern`, `internal/app` and the epoch plans run in parallel (`t.Parallel`); tests that set the server-wide app role or count the goroutines of the process stay serial. The jobs restore the Go build, module and npm caches of `main`. The topic table of the notices is guarded by a lock, because several servers start in one test process; the test PostgreSQL allows 256 locks per transaction for parallel demo resets.

## 2026-12-21: demo levels and time grids (wish 166)

The public demo school has the levels *Basisstufe* (grades 0 to 4), *Mittelstufe* and *Oberstufe* and, at both sites, the time grids of the *Basisstufe* and the *Mittelstufe* with six windows of 45 minutes (*Blockzeiten*) each; step `UJ-13.S17`, slice 2F.9b. Seed data and configuration only.

## 2026-12-18: three reports of the head of the partner school (issues 173, 175, 177)

In *Meine Abschlüsse* *Ansehen* opens the sheet directly below its module row, and a second click closes it. In *Alle Module* each *Teilnehmende* link names its offering (epoch, weekday and start time, *Gruppe* and the label) and the links stand one per line, grouped by epoch; `OfferingLink` carries `weekday` and `starts_at`. A trial in an offering without a fixed time counts neither a module nor a WS in the planner (a test now holds it).

## 2026-12-18: wishes #163, #164 and #165 specified, slices 2F.9 to 2F.13 planned

The head of the partner school walked through the planned steps of milestones 2F and 2G and filed three wishes ([#163](https://github.com/helios57/schulkern/issues/163), [#164](https://github.com/helios57/schulkern/issues/164), [#165](https://github.com/helios57/schulkern/issues/165)), to be built before the reports of 2G. A completion sheet now has six statuses (*Abgeschlossen*, *Abgeschlossen mit Upgrade*, *Nicht abgeschlossen*, *Besucht*, *LK oder Produkt fehlt*, *Bitte abmelden*), any number of upgrades replace the second attempt, a late entry needs no reason (the teacher gets three reminders), the sheet saves as it is filled in, and a single entry tells nobody: the student and the coach get one notice when the epoch's completions are recorded, the parents when the coach clicks *Eltern benachrichtigen* or at the latest on the next epoch's first day. The year report lists the modules by epoch in four columns with the percentage of WS completed. The weekly reflection is optional, with the satisfaction per module and 16 statements, and the epoch reflection asks the school's six questions. Each level of the school is set to completion sheets or to feedback (*Rückmeldung*, with or without the year report); on a feedback level the offering's teachers write a general part and personal sentences per child for the coach and every teacher, never the family, and on the *Mittelstufe* a year summary per offering that the coach may adapt and the *Jahresbericht* prints. New requirements `REQ-CUST-ACAD-051` and `-052`; 20 new journey steps; changed steps of finished slices `UJ-16.S11`, `S12`, `S13`, `S21`, `E6`, `E7`, `E11`, `UJ-02.S7`, `UJ-15.S32`, `E17`, `E24`, whose tests the new slices change. Slices 2F.9 to 2F.13 (issues #167 to #171), migrations `0152` to `0155`.

## 2026-12-18: follow-ups of package A (issue 105)

The API frees its slots with `defer`, answers `422` `RESOURCE_EXHAUSTED` `answer_too_large` for an answer over 1 MiB (never `INTERNAL`) and `import_file` names a file with another name (`unknown_file`); `SaveTimeWindows` answers `INVALID_ARGUMENT` `grid_id` for a bad grid ID and `ApplyRoster` `FAILED_PRECONDITION` `no_field_keys` as the dry run does; the dry-run examples of the API documentation keep a placeholder for a file. A grid rule tells a family once per school year that changes and counts the students it reaches in the break; a deputy handed over after the old one's last day does not tell the old one a new end, and a started period keeps its first day; deciding on an enrolment of an earlier school year is `year_over`; the clash of several students names a self module by its title; a pick of another grid is never removed by a two-window offering; an offering holds its grid while it is written (a removal at the same time is `grid_in_use` or `grid`); a class of a finished school year is not saved (`class_year_over`); the notice of a reset to a grade without a level has its own text; *Ohne Stufe* skips students with a level by hand. CI: the journey matrix is derived from `JOURNEY_SHARDS`, a part's gallery upload only warns when it holds no screenshot while the upload of the whole gallery in `gates` fails, the gitleaks exception covers only generated files. Owner decisions of 2026-12-18: every teacher and care person sees the chore lists of all classes (`REQ-CUST-OPS-019`, PROFILES §3), and `student_sees_offering` belongs to a migration of `epochs` (ADR-24).

## 2026-12-18: wish #158 specified, slice 2F.8 planned

The head of the partner school asked in wish [#158](https://github.com/helios57/schulkern/issues/158) for the trial (*Schnuppern*) and the removal after confirmation as they work at her school. A trial now takes effect at once without anyone's approval and counts no WS yet; after the trial it is enrolled definitively or removed entirely; until the coach confirms the plan the student, the offering's teacher or the coach decides, afterwards only the coach or the school admin; the trial runs to the end of the epoch's first week, then the coach gets a reminder, and a later decision stays possible (`REQ-CUST-ACAD-021`; `UJ-15.S28`, `S29`, `E13` changed; `UJ-16.S46`, `S47`, `E38`, `E39`). Once the coach confirmed a plan, only the coach (and her deputy) or the school admin removes an enrolment, never the offering's teacher or the secretary, and a removal below the minimum workload warns: the coach (and her deputy) removes always at once and without a reason, also after the enrolment window, and sees the warning only as a hint, the school admin gives a reason (owner, 2026-12-18; `REQ-CUST-ACAD-008`, `-047`, `-048`; `UJ-16.S48`). Seven days before an epoch the coach is reminded of the plans not yet confirmed (`REQ-CUST-ACAD-012`; `UJ-16.S49`); the enrolment three weeks before an epoch is its enrolment window, already a setting. A trial holds no place and takes no part in the draw, as before, so it never waits. ADR-27, PROFILES §3, DATA-MODEL and PROTO-CONTRACTS follow; slice 2F.8 ([#159](https://github.com/helios57/schulkern/issues/159)) builds it with migration `0150_epochs_trial_at_once`.

## 2026-12-18: slice 2F.5, individual learning goals

The teachers of an offering and the school admin replace the learning goals of one participant (`CompletionService.SetIndividualGoals`; migration `0149_epochs_individual_goals`, `enrolments.individual_goals`) in the editor *Individuelle Lernziele* on the sheet in *Abschluss*: reword, remove and add goals (at most 15 lines of 200 characters), or *Auf Modulziele zurücksetzen*. Her sheet and, live, her self-reflection show the goals as *individuell*; a self-rating of a goal worded the same stays, a reworded goal is unrated with the hint *Neue Lernziele: bitte neu einschätzen.* The student, her guardians and her coach are told (never the caller); a recorded completion refuses the call (`completion_recorded`); another teacher, a coach who does not teach it and the family are `PERMISSION_DENIED`. A module edit leaves individual goals alone. The offering page `/modules/offering/:id` opens for the school admin too. Steps `UJ-16.S28`, `E15`, `E16`, `E17`, `E18`, `E19`.

## 2026-12-18: slice 2F.4, weekly and epoch reflection, time log, *Mein Ziel*

*Selbstreflexion* (`/plan/reflections`, board `SelfReflection`) lists the school weeks of an epoch, each *ausgefüllt* or *leer*, with three questions per week and three for the epoch, saved as typed; an earlier empty week can still be written, and once the epoch is over everything is read-only (the epoch choice shows Epoch 2 while Epoch 3 runs). The time log of an approved self module (*Zeiterfassung*, boards `SelfModule` and `SelfModuleReview`) takes a day inside the epoch not after today, 5 to 600 minutes and a note, shows *Diese Woche … · insgesamt … · geplant … WS*, lets the student change and delete entries until the coach records the completion, and shows the coach the log live. *Mein Ziel* (200 characters, never printed) is a field of *Meine Woche* and of *Selbstreflexion*; a draft plan is made when the student has none. The coach sees goal and "1 von 8 Wochen" under *Coachees*; every teacher and the school admin read, another student and an information-only guardian are `PERMISSION_DENIED`; saving tells nobody. `CompletionService` gets `GetPlanReflections`, `SavePlanReflection`, `GetMyGoal`, `SaveMyGoal`, `GetTimeLog`, `SaveTimeEntry`, `DeleteTimeEntry`; migration `0148` adds `plan_reflections`, `self_module_time_entries` and `epoch_plans.my_goal`.

## 2026-12-18: slice 2F.3, completions and self-reflection for the student

*Meine Abschlüsse* (`/plan/completions`, board `Completions`) shows the student, and a guardian for each child, the tiles of the epochs and *Schuljahr bisher* (WS completed of enrolled, modules completed) and the list of an epoch with teacher, WS, state, *Tests · Aufträge* and the teacher's comment; a completion saved in *Abschluss* appears live, and *Nicht abgeschlossen* counts as enrolled only (`CompletionService.GetMyCompletions`). The self-reflection of a module (`/plan/reflection/:enrolment`, board `SelfReflection`; `GetSelfReflection`, `SaveSelfReflection`; migration `0147_epochs_self_reflections`) rates the learning goals on three levels and answers three questions, saved as it is typed; once the completion is recorded the first part is read-only (`reflection_locked`) and the review opens. The teacher sees the self-rating next to his own on the sheet; every teacher and the school admin read, another student and an information-only guardian are denied. Steps `UJ-15.S20`, `S27`, `E12`, `E15`, `E16` and `UJ-02.S7`.

## 2026-12-17: slice 2F.2, the completion sheet

The sheet of a participant in the tab *Abschluss* gets the assessment date, *Verlangt* (pre-filled with the offering's pass mark, shown and never enforced), the second attempt (date and percent) and a three-level rating of each learning goal (`CompletionService`: `GetCompletionSheet`, `goal_levels`; migration `0146_epochs_completion_sheet`, `goal_ratings` as a Protobuf payload with the goal text copied when the sheet is first saved). A second attempt before the assessment and a percent without a date are field errors while the other rows are saved. The coach (and the school admin) records the completion of an approved self module in `SelfModuleReview` (`GetSelfModuleCompletion`, `RecordSelfModuleCompletion`, table `self_module_completions`). The start page of a teacher lists *Abschlüsse eintragen* for each offering with open participants from the closing week on (`completions_to_record`). Steps `UJ-16.E11`, `S11` and `S12` moved from 2F.6 into this slice.

## 2026-12-17: slice 2F.1, the completions of an offering

A teacher opens the tab *Abschluss* of her offering and records per participant *Abgeschlossen* or *Nicht abgeschlossen* with a comment and the percents of the tests and the assignments (`CompletionService`: `GetCompletions`, `RecordCompletions`; `internal/domain/epochs/completions`; migration `0145_epochs_completions`, table `module_completions`). A value that does not fit is not saved while the other rows are; after the closing week the call needs a reason, which is stored with the completion (the *Ausnahme* badge) and written to the audit trail (`COMPLETION_RECORDED_LATE`), and it is never blocked. The student, her guardians and her coach are told in the same transaction, never the person who recorded it; the open screens follow live. The week plan PDF shows *Abgeschlossen*, *Nicht abgeschlossen* or *Offen* per module from the first day of the closing week. Every teacher reads, a teacher records for her own offerings, the school admin for every one (PROFILES §3, *Module completion*).

## 2026-12-17: question #134 answered, slice 2E.10 planned

The head of the partner school answered question [#134](https://github.com/helios57/schulkern/issues/134): a coach enrols several of her coachees at once into an offering, also when she is not their class teacher, with the class teacher's rules and warnings (`REQ-CUST-ACAD-027`, `UJ-16.S45`, `E37`). Her school has no class teachers, only people who offer modules and coaches; by owner decision the class teacher stays an optional field of a class, and a school without class teachers never sees the term (`REQ-CUST-GOV-029`, `UJ-17.S88`, `E72`). ADR-27 holds both as dated facts; slice 2E.10 ([#147](https://github.com/helios57/schulkern/issues/147)) builds them, without a migration.

## 2026-12-17: milestone 2E done

Slices 2E.1 to 2E.9 (with 2E.5a) are built and accepted: lists and exports, calendar file and subscription, notification choice, catalog import, printouts, day sheet, catalog scope per level and site, travel time between sites. The security review of the milestone found no blockers. `docs/STAND.md` and PLAN Status say 2A to 2E are built; 2F follows, then 2G.

## 2026-12-17: slice 2E.9, travel time between sites

The school admin sets the travel time in minutes for each pair of sites in *Standorte* (`REQ-CUST-ACAD-050`, [#135](https://github.com/helios57/schulkern/issues/135), `UJ-17.S87`, `E71`, `UJ-15.S45`, `E31`, `UJ-14.E30`; table `site_travel`, migration 0144, set with `SaveSchoolSettings`). A same-day gap between two offerings at different sites that is shorter than it is the warning `CLASH` of an enrolment and `TEACHER_BUSY` of a teacher's offerings; never a block. The demo school has 40 minutes between its two towns.

## 2026-12-17: slice 2E.8, modules and offerings of one level at one site

A teacher and the school admin narrow *Alle Module der Schule* and the offerings of an epoch to one level at one site (`REQ-CUST-ACAD-049`, [#128](https://github.com/helios57/schulkern/issues/128), `UJ-16.S43`, `S44`, `E35`, `E36`). The default follows from the class she is class teacher of; the choice is kept per person on the server (`catalog_scopes`, migration 0143) and set with `SetCatalogScope`. The catalog of an epoch is now open to teachers, read-only. The secretary has no filter.

## 2026-12-17: slice 2E.7, the denials across the epoch screens

Tests only, no new RPC and no migration (`UJ-16.E8`, `UJ-17.E25`): a teacher who is neither coach nor teacher reads another student's plan, the participant list of a colleague's offering as CSV and PDF and the enrolment overview, and `Enrol` for her is `PERMISSION_DENIED` (Go test `teacher_read_test.go`); the secretary's menu, the read-only catalog, overview and offering page and the four refused admin calls are one Playwright step (`secretary-scope.epochs.spec.ts`). The journey step `UJ-16.E8` names the plan, the lists and the overview; the report and the statistics row are read-only in the slice that builds them (`UJ-02.E10`). `UJ-17.E25` lists *Blockzeiten* in the secretary's menu.

## 2026-12-17: slice 2E.6, the day sheet and the marks *nicht da*

The secretary, the school admin and every teacher open *Blockzeiten* (`DaySheetService`: `GetDaySheet`, `SetNotThere`, `ClearNotThere`, `ListNotThere`, `GetDaySheetPdf`; `internal/domain/epochs/daysheet`, the layout in `printouts` on `internal/pdf`; migration 0142: `not_there_marks`; `REQ-CUST-ACAD-034`, `-035`, `-036`; `UJ-17.S64`, `S65`, `E32`, `E33`, `E34`). Per time window the screen lists the students of a grid with the switch *nicht da*; the office marks every student, a teacher the participants of her offerings and her coachees (`authz.MarksNotThere`), and a mark is live to the staff only, tells nobody and is deleted without a trace. The day sheet is an A4 PDF with one row per person (the staff first), one column per window of the weekday, a shaded fixed block and the empty column *Notizen*; with a date the marks of that day replace the offering. The colour of an offering follows its *Art* before its subject (`REQ-CUST-ACAD-039`). Boards `DaySheet` and `DaySheetPdf`; four locales.

## 2026-12-17: slice 2E.5, the printouts

The control sheet of an offering, the week plan of a student, the week overview of a coach and the module catalogue of an epoch are server PDFs, A4 portrait, with the school's mark in its theme colour and in the language of the reader (`ExportService.ExportControlSheet`, `PlanService.GetWeekPlanPdf` and `GetCataloguePdf`, `CoachService.GetWeekOverviewPdf`; the layouts in `internal/domain/epochs/printouts` on `internal/pdf`, which gains page primitives, text wrapping and turned text; `REQ-CUST-ACAD-023`; `UJ-16.S26`, `UJ-16.S29`, `UJ-16.E13`, `UJ-15.S34`, `UJ-15.E23`; issue #79; no migration; boards `ControlSheetPdf`, `WeekPlanPdf`, `WeekOverviewPdf`, `CataloguePdf`). The control sheet has four empty boxes per participant and school week, four weeks to a page, the names on every page. The week plan places each enrolment by its window (an own time by its real times), colours it by its Art or subject, marks what waits for a decision, and prints the fixed blocks, the modules without a fixed time and the total against the target. The catalogue lists the released offerings the reader sees by subject and title with the places left (the maximum less confirmed and asked-for places), own time, teachers, description and learning goals. Whoever may read a plan may print it (every teacher for a student enrolled today); nothing is stored or sent. Actions: *Kontrollblatt als PDF* in `TeacherModule` and `Exports`, *Wochenplan als PDF* in `MyWeek` and `CoachPlans`, *Wochenübersicht als PDF* in `CoachPlans`, *Katalog als PDF* in `Browse`.

## 2026-12-17: who is told when a later enrollment brings another coach

The head of the partner school decided the open point of [#35](https://github.com/helios57/schulkern/issues/35) ([ADR-27](docs/DECISIONS.md) *Coach*, [PROFILES §3](docs/user-profiles/PROFILES.md)): when a student's coach changes on the first day of her next enrollment, the student, her guardians, the old and the new coach each get a notice that day. The journey step and the code follow in [#35](https://github.com/helios57/schulkern/issues/35).

## 2026-12-17: slice 2E.4, the catalog import

The school admin imports the existing modules and offerings once from two CSV files (`CatalogImportService`: `DryRunCatalogImport`, `ApplyCatalogImport`, `GetCatalogImportRun`; a kind `catalog` of the core runner in `internal/domain/epochs/importer`; migration 0141: `external_source` and `external_id` on `modules` and `module_offerings`, `sync_issues.detail`; `REQ-CUST-ACAD-022`; `UJ-17.S48`, `UJ-17.E23`, `UJ-17.E24`; board `ModuleImport` at `/modules/import`, action *Module importieren* in the catalog). The dry run changes nothing and names every problem by file, line, column and what to do; the commit is one transaction (modules with generated codes, offerings as `DRAFT`, one portal notice per teacher named in the files); a row whose `external_id` exists is skipped and never updated. Teachers are matched by the external ID of the roster.

## 2026-12-17: slice 2E.3, the choice how a topic is mailed and feedback with the epoch route

A person chooses per topic how the email of a notice comes: *Sofort*, *Täglich* (one neutral summary at 18:00 Europe/Zurich, one job per person and day) or *Portal* (no email); the entry in the portal always comes at once (`GetNotificationPreferences`, `SetNotificationPreference`; `notification_preferences` and `notifications.mail_state`, migration 0140; `REQ-CUST-COMM-011`; `UJ-11.S10`, `UJ-11.E10`; issue #77). A topic is the category of a notice kind (`epochs.*` is *Module und Einschreibung*, listed only while `epochs` is on); core's own notices cannot be muted. The feedback sheet of the enrolment overview names its page `/epochs/<number>/enrolments` (`REQ-TECH-QA-011`, `UJ-13.S10`). Without `epochs` every RPC of `epochs.v1` answers `UNIMPLEMENTED`, and enabling it later needs no migration (`UJ-13.E2`). Two findings of the security review of milestone 2D: a series holds the offerings of one time grid, `JoinSeries` enrols only students who see the offering's grid, and the right to change the anchor is read before the plan locks (#105).

## 2026-12-17: slice 2E.2, the calendar as a file and a subscription

A student, a guardian and a teacher download their calendar as a `.ics` file and subscribe to it from *Meine Woche*, *Meine Woche* of the teacher and *Konto* (`CalendarService`, core `internal/core/ical` with its own RFC 5545 writer; `ical_feeds`, migration 0139; `GET /ical/v1/<secret>.ics`; `REQ-CUST-COMM-009`, `REQ-TECH-SEC-004`; `UJ-15.S18`, `UJ-15.S19`, `UJ-15.E9`, `UJ-16.S14`, `UJ-11.S11`, `UJ-17.E39`; issue #76). The secret is stored as a SHA-256 only, shown once, renewed at once, answered `private, no-store`, and the log shows `/ical/v1/[REDACTED].ics`. The `epochs` feature fills the calendars through the core `CalendarSource`: confirmed enrolments of released offerings with a fixed time and approved self modules with a time, a teacher's released offerings and the fixed blocks of the time grids, for every epoch that is not over; title, time and room only.

## 2026-12-17: slice 2D.25, workload targets per level and per student

The school admin sets up to three workload bands for each level (`CatalogService.SaveLevelWorkloadBands`, `ListLevelWorkloadBands`; `level_workload_bands`, migration 0138; `REQ-CUST-ACAD-048`; `UJ-17.S83`, `UJ-17.E64`); a level without bands, also one created later, uses 16–18 / 22–24 / 28 WS, and the change is audited and live only. The coach, her deputy and the school admin set a band of the student's level or an individual target (`SetTargetBand` with `target`, *Eigene Vorgabe*; `epoch_plans.target_individual`, `target_level_id`); the family (and the coach, when someone else changed it) is told. A new plan copies the latest target when it is an individual target set for her current level or equals a band of it, else it takes the lowest band of her level; the minimum of a plan (`WORKLOAD_LOW`) is the lowest band value of her level or the from of her individual target (`UJ-16.S40`, `UJ-16.S41`, `UJ-16.E32`, `UJ-16.E33`). The previous binary keeps working on `school_settings.workload_bands`, which the new one no longer reads; `ListCoacheesResponse.bands` and `minimum_tenths` are no longer filled (`Coachee.bands`, `Coachee.minimum_tenths`). The hint below the minimum no longer says *der Schule*.

## 2026-12-16: slice 2D.24, one draw for a whole-year series, a later epoch and one epoch removed

A whole-year series (*Nur für alle Epochen*) has one maximum for all its offerings and one draw (`REQ-CUST-ACAD-047`; `UJ-15.S43`, `UJ-14.S30`, `UJ-14.E27`, `UJ-14.E28`, `UJ-16.S39`; issue #96). The maximum set on one offering is written on all of them (an offering without one that joins takes it, another maximum, a draft or an offering drawn alone is `series_invalid`); the draw is due at the close of the earliest enrolment window of the series' epochs after it got the maximum (`offering_series.max_set_at`, `settled_at`; migration 0137), runs inside the draw job of that epoch, orders the requests by `sha256(seed ‖ first offering ‖ student)` and confirms or waitlists each student in every offering at once (`draw_runs.series_id`); the epoch draws leave the series out. From then on the places are settled: an enrolment takes a free place in all offerings or waits at the end of the series' waitlist, the waitlist moves up only when every offering whose epoch has not ended has a free place (a pending student is skipped), and a place freed in one epoch stays free for it. A maximum set after every window closed needs no draw. `SaveOfferingSeries` adds the offering of a later epoch to a series with enrolments (its students are enrolled in it in their series state, audited, told once), and clears the mark, removes an offering or dissolves a whole-year series with enrolments (they stay as plain ones, told once; requests that wait for the series' draw go to their epoch's draw). `RemoveFromSeries` with `only_this_epoch` (*Für diese Epoche abmelden*) ends one epoch. `EnrolOverMaximum` and `AddToWaitlist` on a member answer `series_whole_year`.

## 2026-12-16: slice 2D.23, whole-year series

A series can be marked *Nur für alle Epochen* (`SaveOfferingSeries` with `whole_year`; `REQ-CUST-ACAD-047`; `UJ-14.S29`, `UJ-14.E29`, `UJ-15.S42`, `UJ-15.E30`, `UJ-16.S38`, `UJ-16.E31`; issue #95) by the offering's teacher or the school admin, only before anyone is enrolled (`series_has_enrolments`) and only from released offerings without a maximum (`series_invalid`, also for a later maximum on a member). A raw `Enrol` or `EnrolSeries` enrols in every offering whose epoch has not ended (a closed window waits as `PENDING` with `WINDOW_CLOSED`); `Withdraw`, `SetAlternative`, `MoveEnrolment` and `EnrolStudents` of one epoch answer `series_whole_year` (also to a guardian of a student with her own login). `PlanService.RemoveFromSeries` and `GetSeriesEnrolments` let the coach of the day (also her deputy), the offering's teachers (for what they teach) and the school admin end the enrolments from an epoch that has not ended on, with a required reason: `REMOVED` before the start, `WITHDRAWN` in the running epoch, one audit row each, one notice to the family, the coach and the offering's teachers, never to the person who did it. Cancelling an offering takes it out of its series; a series left with one offering ends. Until slice 2D.24 marking, clearing, changing or dissolving a whole-year series with enrolments is refused.

## 2026-12-16: slice 2D.22, offering series over several epochs

A teacher (for her own offerings) or the school admin links the offerings of one module in several epochs of a school year as a series (*Reihe*, `CatalogService.SaveOfferingSeries`, `DissolveOfferingSeries`; `REQ-CUST-ACAD-046`; `UJ-14.S28`, `UJ-14.E26`; issue #94): at most one offering per epoch, another module, another school year or a second offering of one epoch is `series_invalid`, the change is audited and live only. Every offering shows *Reihe: Epoche … – …* on the offering page, the search list and the planner; `PlanService.EnrolSeries` enrols from a chosen epoch on in one action, each enrolment under the rules of its epoch, and a confirmed plan of one of the epochs refuses the whole action (`UJ-15.S41`). Migration `0136_epochs_offering_series`.

## 2026-12-16: slice 2D.20, class teachers and offering teachers enrol several students

`EnrolStudents` takes a teacher of the offering (any students, every warning hers, `CONFIRMED` with the exception) and a class teacher (students of her own class in any offering; the warnings of her own coachees are hers, every other entry with a warning is saved `PENDING` with her optional note and waits for the offering's teacher or the coach); a student outside her class or any other teacher refuses the whole run (`PERMISSION_DENIED`; `UJ-16.S36`, `S37`, `E30`; issue #92). `TeacherModule` offers *Schülerinnen und Schüler hinzufügen* and *Ganze Klasse hinzufügen* from `GetTeacherOffering.pool`, and *Alle Module der Schule* links to each released offering's participants.

## 2026-12-16: slice 2D.17, the offerings of another level by grade

The school admin gives a grid other than the default grid a list *Auch sichtbar für* in *Zeitfenster*: the grades, each for a site (fixed for a grid of one site, chosen for a grid of all sites), whose students see the grid's released offerings without an unlock, in every epoch whose school year gives them that grade at that site (`REQ-CUST-ACAD-043`; `UJ-17.S79`, `E57`, `E58`, `E62`, `UJ-16.E27`; issue #89). Migration `0133` adds `grid_grade_rules` and the SQL functions `student_grade_on`, `student_grid_by_rule` and `student_sees_grid`, which `student_sees_offering` now uses. `CatalogService.ListGridGradeRules` and `SaveGridGradeRules` (school admin only; `grid_not_unlockable`, `rule_site`) save the whole list, write one audit row, reach open clients through `PlanChanged` and `AuthzFactsChanged`, and tell the family of each student who now sees or no longer sees the grid (the coaches and a new school year or a move of the class tell nobody). `GridUnlocks.by_rule` carries the grids by rule to the coach's and the office's plan (*Sichtbar nach Regel der Schule: …*, without *Aufheben*); `SetGridUnlock` refuses such a grid and the choice no longer offers it.

## 2026-12-15: slice 1D.23, imports and dry run through the API and MCP

The header `Schulkern-Dry-Run: 1` of `/api/v1` and the argument `dry_run` of the MCP tool `call` ask a method with a `preview` for its preview (`epochs`: `UpdateOffering`, `CancelOffering`, `EnrolStudents`); any other method answers `INVALID_ARGUMENT` `dry_run_unsupported`, and a dry run counts as a read, with a throwaway idempotency key that is removed after the call, so it leaves no row (`REQ-TECH-RPC-017`; `UJ-13.S16`, `UJ-13.E12`; issue #101). The MCP tool `import_file(kind, files, dry_run)` checks the roster files with `DryRunRoster` (now readable by a key *Nur lesen*) and answers the counts, the problems and the link to *Personen-Import* with the run; applying needs the second factor and so stays in the browser (`step_up_required` with the link). A stored run remembers its key (`sync_runs.created_via_api_key`, migration 0132, `SyncRun.created_via_api_key`), and *Personen-Import* opens it with `?run=<id>` and reads *Probelauf über API: <name>*. New resource `schulkern://guide/import` and the section *Importing People* of `docs/api/README.md`.

## 2026-12-15: slice 1D.22, the MCP server

Claude Code connects with one command (`claude mcp add --transport http schulkern https://<school>/mcp --header "Authorization: Bearer skt_…"`) and works in the key's person's name (`REQ-TECH-RPC-016`; `UJ-13.S15`, `UJ-13.E11`; issue #100). `POST /mcp` (`internal/httpapi/mcp.go`) speaks the MCP revision `2026-07-28` statelessly on the standard library (`server/discover`, `tools/list`, `tools/call`, `resources/list`, `resources/read`, the version in `_meta`, the headers `MCP-Protocol-Version`, `Mcp-Method` and `Mcp-Name` checked, `-32022` and `-32020`) and answers `initialize` of the earlier revisions statelessly, since Claude Code still opens with it outside its v2 runtime (ADR-29). Four tools, `whoami`, `find_methods`, `describe_method` and `call`, over the very path of `/api/v1` (same key, limits, hard stops, `authz`, trail and notices); the guides, the glossary and the personas are resources copied by `tools/apidocs`. A key's last use names its channel, and *API-Zugang* shows *· MCP* or *· API*. `401` answers carry `WWW-Authenticate: Bearer`.

## 2026-12-15: slice 1D.21, API documentation

The JSON API documents itself from the proto comments and from `authz` (`REQ-TECH-RPC-015`; `UJ-13.S14`, `UJ-13.E10`; issue #99). `backend/tools/apidocs` writes `openapi.json` (OpenAPI 3.1), `methods.json` and `llms.txt` into `backend/internal/apidocs`, served at `GET /api/v1/openapi.json`, `GET /api/v1/methods.json` and `GET /llms.txt` to a session or a key (`401` otherwise) and shown on the page `/api/docs` (*Konto › API-Zugang › Dokumentation*) with search, filtered to what the person may call. Rights per method come from `authz` (action, row of PROFILES §3, roles, *Nur lesen erlaubt*, *nur im Browser*, *Step-up*). The comment gate is `buf lint` with the `COMMENT_*` rules (all 1180 missing comments of the existing proto added) and a check that every RPC comment names an error code or is listed in `ci/apidocs-no-errors.txt`; the drift check of the generated code covers the documentation. `docs/api/README.md` is the guide. No migration, no new dependency.

## 2026-12-15: slice 1D.20, personal API keys and the JSON API

Every unary RPC is also `POST /api/v1/{package.Service}/{Method}` with a personal key, the request and the response as `protojson`, through the same feature switch and `authz` as over the socket (`internal/httpapi/api.go`; ADR-29, `REQ-TECH-RPC-014`, `REQ-TECH-SEC-014`, `REQ-CUST-GOV-031`; `UJ-11.S22`, `E23`, `E24`, `E25`, `UJ-17.S86`, `UJ-13.S13`; issue #98). A person creates keys under *Konto › API-Zugang* after the step-up (`skt_` and 52 characters, stored as SHA-256, shown once, at most 90 days, *Nur lesen* or *Lesen und ändern*, a part of her roles); the school admin switches the access on under *Einstellungen › API-Zugang* (off by default, *Nur Mitarbeitende* or *Alle Rollen*), sees every key of the school and revokes any of them. Step-up actions, the keys themselves, the live stream, the own sign-in, sessions and appearance and test-build feedback stay in the browser; a *Nur lesen* key only reads; 20 calls a second per key with a burst of 40; 512 KiB of JSON. Every audit row of a call with a key names it (*über API: <name>*), and a command without a row of its own gets one (`API_CALL`). A lock of the account and *Alle Sitzungen abmelden* revoke the person's keys. Table `api_keys`, `school_settings.api_access` and `admin_audit_log.via_api_key` (migration 0131). PLAN: the rows of 2D.17–2D.25 and 1D.20–1D.23 link their story issues.

## 2026-12-15: slice 2E.1, participant lists and exports

Teachers download the participants of an offering as CSV and as A4 PDF (*Liste als CSV*, *Liste als PDF* in *TeacherModule* and on the office's offering page; `UJ-16.S9`, `S10`, `UJ-17.S34`), and the office has *Exporte* in its menu (`UJ-17.S42`, `E19`, `UJ-13.S3`; issue #75): the participant lists of every released offering, the enrolments of an epoch as `einschreibungen-epoche-<n>.csv` (with the warning about people without an external ID, the school admin's override with a reason and one audit row) and the history of the downloads (table `export_runs`, migration 0130; `ExportSink` in `internal/core/adapters`). The files come back from `ExportService` as bytes and the browser saves them (a file over 240 KiB is refused, the limit of one answer). `internal/pdf` gets its letterhead layout: the school's initials in the theme colour, the facts under the title, the print time and the page in the footer; the school has no logo upload yet, so the mark is the initials. The offering page shows the module code, the group and the seed of the draw.

## 2026-12-15: slice 2D.27, the review follow-ups of milestone 2D

The small findings of the reviews of 2D.4, 2D.5, 2D.11, 2D.13 and 2D.26 and of the event stream (issues #63, #65, #67, #69, #72, #84), in one change without a new journey step. *Arten*: a failed load of the kinds no longer clears an offering's *Art* on save, and removing an *Art* or choosing another grid keeps the unsaved rows. A removal after the window closed meanwhile says so on the planner and the offering page instead of *entfernt, rückgängig*. Requests: a request whose record is gone is left out of the list and the dashboard line (and logged); a failing stored command answers `replay_failed`; a caller who owns nothing hears `PERMISSION_DENIED` for an unknown request; a decision and a second person who asks for the same take the plan lock before the request lock (`Kind.Lock`); the people who asked for the same request are all left out of the notice of the command; a request to cancel closes itself as approved when the offering is cancelled directly; a teacher who asked and also coaches an enrolled student has the notice of the cancel as that coach. The preview of *EnrolStudents* makes no plan and takes no lock. A coach, the secretary and the school admin can unlock a grid for a student who joins later. The next school year: the window jobs come again on the first day after the running year, `SaveEpoch` also locks the running year, the epochs list warns of an epoch outside its year and of a window that opens too early, and the refusal names the right reason. The resume contract of the event stream (`last_seen_pub_seq` `0` and `-1`) is written into the proto comment and REALTIME-AND-TRANSPORT and tested. ADR-27 states that entries of the school admin are confirmed at once inside an open window.

## 2026-12-15: slice 2D.26, the epochs of the next school year

While the next school year exists (`UJ-17.S84`), the school admin picks it under *Epochen* and prepares its epochs and enrolment windows (`REQ-CUST-ACAD-006`, `REQ-CUST-GOV-024`; `UJ-17.S85`, `E66`; issue #74, numbered 2D.26 because the step gate takes the phase from the slice number and the epochs screen exists only with the feature). `ListEpochs` and `SaveEpoch` take an optional `year_id` (the year that holds today or the one after it, else `INVALID_ARGUMENT` `year_id`); an epoch whose days are not inside its school year is refused with `outside_year`, and the enrolment window of an epoch of a year that is not the year of today yet must open after the last day of the year of today (`window_before_year`). Planner, catalog, offerings and the family's week plan keep reading the year that holds today. The enrolment-open notice and the draw of an epoch do nothing only while another year still holds today; in the summer gap the next year is the year of today and its windows work as usual.

## 2026-12-15: slice 1D.19, the next school year while the current one runs

The school admin creates the school year after the current one under *Einstellungen › Schuljahr und Ferien* and picks between *Laufendes Schuljahr* and *Nächstes Schuljahr*; the next year begins after the last day of the current one, at most one lies ahead, and it changes until its first day (owner, 2026-12-15, `REQ-CUST-GOV-024`; `UJ-17.S84`, `E65`). `SchoolSettings` carries `next_calendar` and `can_create_next_year`; every reader of the school year of today keeps reading the year that holds today, so the next year acts from its first day. The year-change assistant (`REQ-CUST-ACAD-011`) stays in milestone 11.

## 2026-12-15: slice 2D.5, several students at once

`EnrolmentAdminService.EnrolStudents` enrols several students in one offering in one transaction, after the window and over the maximum, with one reason for the run (`REQ-CUST-ACAD-027`; `UJ-17.S57`, `S66`, `E37`, `E29`): each is confirmed on her behalf with the *Ausnahme* chip and one audit row, her plan keeps its state, a student who holds a place, whose grid does not show the offering or who is not enrolled today is left out and named, and the offering's teachers get one notice per run. `OfferingDetail` gets the panels *Schülerinnen und Schüler hinzufügen* and *Ganze Klasse hinzufügen* (a sheet over the screen on the phone). A teacher's cancel of an offering with enrolments is the third kind of request on `core/override` (`UJ-14.E4`) instead of `has_enrolments`; the promotion after an approved removal is tested (`UJ-17.S41`) and counts the places again in every round.

## 2026-12-15: slice 2D.4, requests to the owner of a rule

A command that someone may not override herself is stored in the new core table `override_requests` (migration `0129`) and goes to the owner of the rule; the school admin decides every request ([ADR-23](docs/DECISIONS.md), `REQ-CUST-GOV-021`). Two kinds are registered by `epochs`: the removal of an enrolment after the window (`PlanService.Withdraw` answers the warning `WINDOW_CLOSED` and removes nothing; the student or guardian sends it to the coach, the coach or the school admin removes it with a reason, a confirmed plan stays confirmed and gives `plan_confirmed` to the student and her guardians) and a place over the maximum (the student's coach sends it to the offering's teachers through `EnrolOverMaximum`). `OverrideService` lists and decides requests: approving replays the stored command with the decider's reason in the same transaction, declining changes nothing, both need a reason, a second decision answers `decided`. The requester is told the decision, an approved command tells whom it concerns without the requester, a decline tells nobody else; one audit row each. The dashboard names the open requests and the oldest one, the new screen `/requests` lists them (open and decided, a card per request on the phone), and the lists of the coach (*1 Anfrage offen*), the offering's teachers (*Anfragen* in *Teilnehmende*, *Zu erledigen*) and the student (*Anfrage gesendet*) follow live. The chip is *Ausnahme* everywhere.

## 2026-12-15: slice 2D.11, kinds per grid and their colours

The school admin keeps the *Arten* of each time grid (label, kind fixed once saved, colour 1-12 or none) under *Zeitfenster*; the label of an offering's *Art* replaces its kind's built-in label and its colour the subject's on the planner, the search list (filter *Art*), the offering page, *Meine Woche*, *Meine Module*, the teacher's week and the coach's plan. An offering without a chosen *Art* shows the first *Art* of its kind and follows the list live. Built-in labels are never stored, so the built-in label of the study-time kind is *Lernzeit/Blockzeit* ([REQ-CUST-ACAD-039](docs/requirements/customer/01-core-academics-and-schedules.md)). Steps `UJ-17.S70`, `UJ-17.E45`, `UJ-14.S27` and `UJ-15.S39` (migration 0128, `ListOfferingTypes` added to `SaveOfferingTypes` and `DeleteOfferingType`).

## 2026-12-15: slice 2D.13, the offerings of another level for one student

The coach, the secretary and the school admin unlock one more time grid for one student for the school year of her plan and take that back ([REQ-CUST-ACAD-042](docs/requirements/customer/01-core-academics-and-schedules.md)). The removal notice reads «Die Einschreibungen bleiben.» (the journey no longer says «Seine», which would guess the child's gender). Staff whose enrolment of a student is refused with `NOT_FOUND` because she does not see the offering's grid read that the grid is to be unlocked first.

## 2026-12-14: the coach of a student who joins later

The head of the partner school answered the question [#40](https://github.com/helios57/schulkern/issues/40) ([ADR-27](docs/DECISIONS.md)): a student without an enrollment at the school active today has the coach of her enrollment with the earliest start after today, who reads her plan, decides on it and is named in the planner. The code follows in [#35](https://github.com/helios57/schulkern/issues/35).

## 2026-12-14: class teacher after a restore by the sync

The owner answered the question [#41](https://github.com/helios57/schulkern/issues/41) ([ADR-24](docs/DECISIONS.md)): when the roster sync restores an archived class, it sets no class teacher, even when `staff.csv` names one; the school admin sets it anew. Step `UJ-17.E51` asserts it (slice 1D.18, [#43](https://github.com/helios57/schulkern/issues/43)).

## 2026-12-14: planning audit

An external audit of the plan found gaps between PLAN, the journeys, the board and the issues; the verified findings are applied.

- **Slices have at most six steps:** `UJ-14.E4` (a teacher's cancellation with enrolments becomes a request to the school admin) moves from slice 2D.4 ([#11](https://github.com/helios57/schulkern/issues/11)) to 2D.5 ([#12](https://github.com/helios57/schulkern/issues/12)); `UJ-17.E51` (an archived class in the roster sync) leaves 1D.17 ([#8](https://github.com/helios57/schulkern/issues/8)) for the new slice 1D.18 ([#43](https://github.com/helios57/schulkern/issues/43), after #8 on the board). Phases 0–2 now hold 118 slices.
- **PLAN:** 2D.5 also needs 2D.10 and 2D.13; the matrix notes of 2F.3, 2F.4 and 2F.6 give every teacher read access (ADR-27); the *Phases* table lists `UJ-19.E36` (Phase 1) and `UJ-17.S68` (Phase 2) and equals the step table; the exit of 1A counts against 134 steps; the risk rows state the current facts (the full suite runs on every push with zero retries).
- **Journeys and boards:** `UJ-19.S21` lists every class of the current school year; `UJ-17.E54` runs on the phone; `UJ-17.E56` names the guardian's start board `MyWeek` instead of `PersonDetail`; the *Features* line of UJ-17 lists `E38` and `E39` in Phase 2.
- **`REQ-CUST-ACAD-039`:** how an offering of an unlocked grid matches the filter *Art*, when an *Art* counts as used, and that an offering without its own *Art* shows the first *Art* of its kind.
- **Issues:** [#24](https://github.com/helios57/schulkern/issues/24) and [#25](https://github.com/helios57/schulkern/issues/25) use `2026-12-08` (window of Epoch 3 open), like the journeys.

## 2026-12-13: workload targets per level and per student

The head of the partner school decided on the wish [#37](https://github.com/helios57/schulkern/issues/37) ([ADR-27](docs/DECISIONS.md)): the school admin sets the workload bands of each level (default 16–18 / 22–24 / 28 WS), a plan copies the latest plan's target when it is an individual target for the student's current level or one of that level's bands, else starts with the lowest band of her level, and the coach chooses another band of that level or enters an individual target; the minimum follows the level or the individual from (`REQ-CUST-ACAD-048`, slice 2D.25). Steps `UJ-17.S83`, `E64`, `UJ-16.S40`, `S41`, `E32`, `E33`; `UJ-17.S23` and `UJ-16.S4` now speak of the bands of a level.

## 2026-12-12: the school plans the whole year: early enrolment and series

The head of the partner school decided on the wish [#36](https://github.com/helios57/schulkern/issues/36) ([ADR-27](docs/DECISIONS.md)).

- **Every epoch from the start of the year (`REQ-CUST-ACAD-045`, slice 2D.21):** from the date *Einschreibung für das ganze Schuljahr ab* that the school admin sets per school year, every epoch whose window has not closed takes enrolments; each keeps its window, draw and plan. Steps `UJ-17.S82`, `E63`, `UJ-15.S40`, `E29`.
- **Series (`REQ-CUST-ACAD-046`, slice 2D.22):** the offerings of one module in several epochs form a series, enrolled in one action from a chosen epoch; single epochs can be removed. Steps `UJ-14.S28`, `E26`, `UJ-15.S41`.
- **Whole-year series (`REQ-CUST-ACAD-047`, slice 2D.23):** *Nur für alle Epochen* is enrolled as a whole; the student and her guardians cannot leave it (`series_whole_year`, a hard stop by her decision, AGENTS.md §5); the coach, the offering's teachers or the school admin remove her from an epoch on with a reason, and the family, the coach and the teachers are told. Steps `UJ-14.S29`, `E27`, `UJ-15.S42`, `E30`, `UJ-16.S38`, `E31`.
- **Her answers on the open points (slice 2D.24):** the date per school year and its one notice are confirmed; a whole-year series may have a maximum, drawn once for all its offerings at the earliest window close still to come, keyed by its first offering; joining while an epoch runs, that epoch waits for a decision and the later ones are enrolled at once; a later epoch's offering may be added to a series with enrolments, which enrols its students and tells them. Steps `UJ-15.S43`, `UJ-14.S30`, `E28`.
- **Her answer of 2026-12-13:** the coach, the offering's teachers or the school admin may remove a student from a single epoch of a whole-year series, with a reason; in a series with a maximum that place stays free for that epoch. Step `UJ-16.S39` (slice 2D.24). The removal of an epoch of a whole-year series by the family is also listed among the hard stops of ADR-23.
- **The owner's review of 2026-12-14:** the offering's teachers or the school admin may remove an offering from a whole-year series with enrolments, clear *Nur für alle Epochen* or dissolve the series; the enrolments stay as plain ones, and the students, guardians, coaches and the series' teachers are told (ADR-23: rules warn); only marking a series with enrolments *Nur für alle Epochen* stays refused (`series_has_enrolments`). `UJ-14.E27` now asserts the cleared mark (slice 2D.24), the new `UJ-14.E29` the refusal (slice 2D.23). Phase 2 has one exit, at milestone 2G (318 steps outside 2H).

## 2026-12-12: the school decides on three wishes from its review of the risks

The head of the partner school decided on the wishes [#32](https://github.com/helios57/schulkern/issues/32), [#33](https://github.com/helios57/schulkern/issues/33) and [#34](https://github.com/helios57/schulkern/issues/34); the pull request that specifies them closes the three issues.

- **Offerings of another level (#32):** a rule of the school per grade and site (*Auch sichtbar für* on a time grid, `REQ-CUST-ACAD-043`, slice 2D.17) and the unlock for a whole class or several coachees in one step (`REQ-CUST-ACAD-044`, slice 2D.18); a change of the rule tells the families it reaches (her answer to the follow-up question); the unlock for one student (`REQ-CUST-ACAD-042`, 2D.13) stays. Steps `UJ-17.S79`, `S80`, `E57`, `E58`, `E62`, `UJ-16.S34`, `E27`, `E28`.
- **A deputy for a coach (#33):** the office appoints a teacher for a date range, who acts as the coach on the coachees meanwhile; appointing, changing and removing tell the deputy, the coach and the coachees' families, the end of the period nobody (`REQ-CUST-GOV-030`, slice 2D.19). Steps `UJ-17.S81`, `E59`–`E61`, `UJ-16.S35`, `E29`.
- **Several students at once by teachers (#34):** the class teacher for her own class and the offering's teacher for her own offering (`REQ-CUST-ACAD-027`, slice 2D.20); the class teacher's entries with a warning she does not own wait as `PENDING`; `UJ-17.E29` now names a teacher who is neither. Steps `UJ-16.S36`, `S37`, `E30`.
- **Dates:** the unlock steps (`UJ-16.S33`, `S34`, `E28`, `UJ-17.S75`, `S76`, `S79`, `S80`) run on `2026-12-08`, a day inside the Epoch 3 window both of the seed and of the journeys.
- **No change:** mixed-age classes (the grid follows the student's level, set by hand where needed) and the notes on students, which every teacher keeps reading.

## 2026-12-12: the owner answers questions 2, 5 and 10; his own review of every pull request

The owner answered his three open questions; the pull request that records them closes [#13](https://github.com/helios57/schulkern/issues/13), [#14](https://github.com/helios57/schulkern/issues/14) and [#15](https://github.com/helios57/schulkern/issues/15).

- **Question 2, Microsoft and Google sign-in on the test instance:** yes; the owner registers Schulkern with both for the demo instance, so the sign-in is tested there ([ADR-25](docs/DECISIONS.md)).
- **Question 5, serial letters before the surveys:** neither is a priority; 1D.4 and 2H wait with the rest of milestone 1D, and Phase 3 follows milestone 2G ([ADR-24](docs/DECISIONS.md), PLAN Status).
- **Question 10, the old databases:** yes; the import runs by hand, once or several times, on a copy at the school outside the repository, and an agent may write the transformation scripts it needs ([ADR-24](docs/DECISIONS.md)).
- **Reviews:** every pull request also gets an Opus review by the owner's session before the merge, which never trusts commit messages or the pull-request text (AGENTS §10).
- **Slice 2D.16** has its story issue [#28](https://github.com/helios57/schulkern/issues/28), after 2D.12 on the board; the acceptance criteria of [#4](https://github.com/helios57/schulkern/issues/4) (2D.9) and [#5](https://github.com/helios57/schulkern/issues/5) (2D.12) follow the answer to question 11.

## 2026-12-12: the school answers questions 11 to 14 and #26

The head of the partner school answered the open questions for the school; the pull request that records them closes the issues [#16](https://github.com/helios57/schulkern/issues/16), [#17](https://github.com/helios57/schulkern/issues/17), [#18](https://github.com/helios57/schulkern/issues/18), [#19](https://github.com/helios57/schulkern/issues/19) and [#26](https://github.com/helios57/schulkern/issues/26). All four answers widen what every teacher reads (ADR-27, *Every teacher reads every student's school data*):

- **Question 11, personal offerings:** no, they are not hidden from the other teachers: every teacher reads a student's personal offerings like her other choices (`REQ-CUST-ACAD-007`, `-041`; `UJ-16.E22`). `UJ-14.E11` keeps the denial for another student.
- **Question 12, school doctor and dentist:** every teacher reads the entries of every class, state and date only (`REQ-CUST-GOV-026`; `UJ-19.E36`, slice 1D.3).
- **Question 13, person page:** teachers get a read-only person page of every student with the master data, the student's and the guardians' addresses, phone numbers and email, and the statistics data; the AHV number, the external ID, the local corrections, the account details, the guardians' rights and every action stay with the office (`REQ-CUST-GOV-025`; `UJ-17.S78`, `E55`, `E56`, new slice 2D.16).
- **Question 14, the reason of an absence:** every teacher reads the category and the note of an absence (`REQ-CUST-OPS-001`, `UJ-03.E15`, Phase 6); they still never go into a notice, email, push, iCal, kitchen or bus payload, nor to the other guardians.
- **#26, several students from another grid:** no; a student whose grid does not show the offering is skipped until her grid is unlocked, as specified (`REQ-CUST-ACAD-027`).

## 2026-12-11: a level by hand, HarmoS labels and one time grid per site and level

The head of the partner school asked for one time grid per level and site and for levels the school names itself: «ich brauche ein eigenes raster für jede Stufe pro Standort. Ich möchte auch die Stufen selber benennen können». The levels and the grade labels of `REQ-CUST-GOV-028` (slice 1D.16) already do the naming; her pull request adds what they lacked. A child's level can be set by hand during the year («einige Kinder der 3H wechseln schon während dem Jahr in eine neue Stufe»): the student's coach and the school admin set it, and it ends with the school year (her answers to two follow-up questions, the same day; new slice 2D.15, `UJ-17.S76`, `E54`). *HarmoS-Bezeichnungen* sets the grade labels *1H* to *11H* at once (`UJ-17.S77`, slice 1D.16). Each level at each site has at most one grid, and a site can also have one grid without a level (`REQ-CUST-ACAD-038`). Student logins and Microsoft 365 start at a grade the school sets, by default *OS 7* for both (`REQ-CUST-GOV-024`, `-006`, ADR-17).

## 2026-12-11: the school answers questions 3, 6, 7, 8 and 9

The head of the partner school answered the open questions for the school in pull request #2, which closes the issues #20, #21, #22 and #23:

- **3:** yes, a 13th salary in a partial year is pro rata by months of employment (ADR-28, `REQ-CUST-PAY-001`).
- **6:** the colour of the *Art* comes first, else the subject's colour (ADR-27).
- **7:** no: «nein, die Angebote sind prinzipiell anderer Stufen und Standorte sind nicht sichtbar. Es wäre aber gut, wenn für einzelne Schülerinnen die Angebote anderer Stufen sichtbar gemacht werden könnten». A student and her guardians see only the offerings of her own time grid; the school admin, the coach and the office unlock another grid that covers the student's site for her (one of her site, or one of all sites with a level). New `REQ-CUST-ACAD-042`, `UJ-15.E28` in slice 2D.10 and the new slice 2D.13 (`UJ-16.S33`, `UJ-17.S75`, `UJ-16.E24`, `E25`, `E26`); `UJ-15.S38` shows only the offerings of the student's grid. Two follow-up questions, both answered no on the same day: the default grid (*Standardraster*, no site and no level) cannot be unlocked, while a grid of all sites with a level can, and an unlock holds only in its school year (`UJ-16.E26`).
- **8:** yes, the level of a time grid is a range of grades; the school's levels of `REQ-CUST-GOV-028` already are such ranges.
- **9:** yes, the completion sheet stays without an achieved level and without *Abgabe fehlt* until the school asks for them (ADR-27).

## 2026-12-11: slice issues are complete stories, and the board is the order

The owner asked that every slice issue be a complete Scrum story («schaue dass jedes Issue eine vollständige scrum-story ist … das plan.md funktioniert wenn man alleine arbeitet aber nicht bei einem gemeinsamen projekt»), because two contributors now share the work, one slice at a time, and need a shared story format. The issues #4–#12 (slices 2D.9, 2D.12, 1D.15, 1D.16, 1D.17, 2D.10, 2D.11, 2D.4, 2D.5) now hold story, scope, acceptance criteria, tests, technique, dependencies, review notes and the definition of done; their PLAN rows shrank to the ID, a title, the steps, the issue link and the *Needs*, and PLAN Status lost the row *Next slice*: the topmost *Bereit* card of the board is next (AGENTS §10 *Board*). A new form *Slice* (`.github/ISSUE_TEMPLATE/slice.yml`) gives every story the same sections. Three owner rules of the same day joined it: every story has at least one tagged Playwright e2e test («jede story muss einen e2e tests haben», AGENTS §10 *Unit*); every page can be used on a phone, mobile first («JEDE seite kann auf dem Telefon angesehen werden → mobile first», AGENTS §6.3 *Phone*), and the existing screens without a phone step get one when a story touches them; and a slice is done only with a new or changed green e2e test for exactly its change («dass für das neue feature/die änderung ein grüner E2E test erstellt wurde», AGENTS §10 *Done per slice*). The review of the stories fixed three spec defects: `UJ-15.E2` keeps the request on a plan that is not confirmed, and the confirmed plan after the window is the new `UJ-15.E27` (slice 2D.4); the module *Werken* has one rule, grades 1–6, as the test fixtures set it; and `UJ-19.S21` names its data and is a Playwright raw-RPC step.

## 2026-12-11: open questions and slices move to GitHub issues

The owner asked to coordinate the work on GitHub («mach das sauber»): the project board [Schulkern](https://github.com/users/helios57/projects/2) tracks every slice as an issue under its milestone issue (AGENTS §10 *Board*), and the open questions moved from `docs/FRAGEN.md` to [issues with label `frage`](https://github.com/helios57/schulkern/issues?q=is%3Aissue+label%3Afrage), the one place for them now (AGENTS §9 *Open questions*); `docs/FRAGEN.md` is deleted. The questions keep their numbers in the titles: 2 → #13, 5 → #14, 10 → #15, 11 → #16, 12 → #17, 13 → #18, 14 → #19, 3 → #20, 6 → #21, 7 → #22, 9 → #23. Questions 3, 6, 7 and 9 are answered in pull request #2; the session that merges it records the answers and closes the issues. New issue forms in `.github/ISSUE_TEMPLATE/` take wishes (`wunsch`), bugs (`technik`) and questions (`frage`). The answers recorded before this move stay in the entries below.

## 2026-12-11: grade labels are a school setting

The owner answered question 15 («Reicht es, wenn die Schule ihre Stufen selbst benennt und die einzelnen Klassenstufen ihre heutigen Bezeichnungen behalten?») with «initiales Datenset ja, aber alles anpassbar». The built-in grade labels are the initial data set, and the school admin can give every grade a label of her own in the same settings section as the levels (`REQ-CUST-GOV-028`, slice 1D.16, `UJ-17.S74`, `E52`); the import keeps the grade number. The fact is in ADR-24.

## 2026-12-11: the school's levels and classes in the settings

The head of the partner school asked on the demo to name the levels (*Stufen*) and the classes herself (two notes; the owner confirmed them and their priority on 2026-12-11). The levels became a school setting (`REQ-CUST-GOV-028`) and the classes can be created, renamed and archived in the settings (`REQ-CUST-GOV-029`); the facts are in ADR-24, the slices are 1D.16 and 1D.17, built before the time grids of 2D.10. Question 8 («Stufen über die Klassenstufe festlegen») is answered by this feedback: a time grid names one of the school's levels, and each level is a range of grades. New question 15 asks whether the single grades keep their labels.

## 2026-12-11: open questions in FRAGEN.md

The owner asked for one German document with all open questions, so the head of the partner school can answer them in one go: `docs/FRAGEN.md` replaces the list in PLAN Status. Question 4 (branch protection against force pushes to `main`) is settled: a ruleset on `main` exists since 2026-12-10. Question 1 (the field lists of the partner school's old databases) is answered: the school delivered access to its old databases and their field lists on 2026-12-08; ADR-24 and ADR-27 state it.

## 2026-12-10: no removal request on a confirmed plan

The owner answered the question «may the student send a removal request after the window on a plan the coach confirmed?» with no: «nein, das konzept ist, dass man zwar wählen kann was man machen will, es aber dann durchziehen muss. wenn man das ändern will muss man mit seinem coach sprechen». The fact is in ADR-27; `UJ-15.E2` and `UJ-15.E11` start from a submitted plan.

## 2026-12-08: epoch modules before the rest of 1D

The owner answered open question 5 with yes: after milestone 1C only slice 1D.1 (chore lists, with the PDF writer that 2E.1 needs) is built, then Phase 2 up to milestone 2G; the other 1D slices follow before the surveys of 2H. Status *Milestone* is `1D, 2A`.

## 2026-12-08: plan in lanes, use cases first

- PLAN Status lists the milestones being built (*Milestone*) and the finished slices explicitly (*Finished slices*, a set that only grows); the step gate (`ci/steps.mjs`) reads both, compares the set with its bases and checks the board builders of §1a and an acyclic *Needs* graph from milestone 1D on.
- PLAN §1a: at most two lanes at once, one lane table per milestone, the boards and the slice that builds each; the *Needs* column holds only what a slice needs.
- Use cases first: in 1D the class list (1D.6) leads lane A; the edge steps `UJ-19.E2`, `E7`, `E19` and `E32` moved from 1D.1, 1D.3, 1D.5 and 1D.2 into the late slices 1D.8, 1D.7, 1D.11 and 1D.12, so 1D.12 builds code instead of being tests-only. In 2A the module rules (2A.3) and the edge slices follow the offering path; in 2C the family week (2C.4) comes before the on-behalf slice.
- The answered owner questions moved from PLAN Status into this file; the decisions stay as dated facts in the ADRs and requirements.

## 2026-12-08: owner answers and school-life functions on `main` (`5b59985`)

Five functions of the partner school's current system became `MUST` (chore lists, pass lists, school checks, serial letters, surveys: `UJ-19`, milestones 1D and 2H), with the owner's ten answers on surveys and epochs (day sheet, own offering times, *nicht da*, subject colours, *Mein Ziel*) and the payroll details of `UJ-18`; PLAN got the step-placement rule, retired slice IDs and the 1D slices; 32 review rounds.

## 2026-12-08: slice 1C.3 account security on `main` (`ccfd140`)

Session list and remote sign-out, optional second factor for guardians, step-up, `schulkern recover-admin` (`UJ-11.S1`, `S2`, `S9`, `S12`, `S16`, `E12`); 16 review rounds ending in one global lock order for the auth tables. Milestones 1A–1C are built.

## Phase row of PLAN Status (to 2026-12-08)

1, in progress. Phase 0 (milestone 0, K1–K10) is built and accepted (2026-12-08) and tagged `v0.1.9` (`914af62`); the GitHub release carries the journey videos and the making-of (V1, `8b511fd`, review fixes `334ee90`). Slice 1A.1 is built in `80662ff`; the findings of its review are fixed in `a1090aa`, those of the confirmation review (audit TRUNCATE guard `0029`, new step `UJ-13.S12`) in the commit after it; the last review was clean, so 1A.1 is accepted. Slice 1C.2 (languages and appearance) was built ahead of order in parallel and is merged in `c4769e8`; its review fixes are in progress. Slices 1A.2 and 1B.1 are being built in parallel. The repository is public since 2026-12-08; its history was rewritten once that day, so the commit hashes in the K1–K10 history below are those before the rewrite (the slices now are K1 `a4deab7`, K2 `0ef1965`, K3 `939cc9c`, K4 `daac160`, K5 `85e3857`, K6 `2c9a22f`, K7 `29e2827`, K8 `0684343`, K9 `4fd711d`, K10 `a833342`; `git log` holds every review round). History of phase 0: slice K1 is built (commit `9f22afe`) and accepted after six review rounds and a clean confirmation review (2026-12-08): scaffold, per-test harness, `ci/gates.sh` (21 gates plus the database sweep, all green locally), `ci/profile.sh` with the baseline. Review round 1 found 25 points (the gate runner judged only a gate's last command), fixed in `b79ae15`. Round 2 found 13 more (skipped tests passed, the release binary was never run, two runs at once destroyed each other's databases), fixed in `d9e82cc`. Round 3 found 7 more and no blocker (texts lost on a locale switch, unwatched second browser contexts, a test clock at the real time, fixed waits and the browser clock passing the gates), fixed in `cceacc3`. Round 4 found 3 more and no blocker (two control calls at once counted as a leak, `clean.sh --stale` could remove foreign projects, the text gate missed bound attributes and rejected ordinary code); repeated gate runs then showed two flaky tests (the leak check saw the goroutine of its own deadline context; the test build cut the control listener before `POST /shutdown` was answered); all fixed in `5149435`. Round 5 found nothing in the product code, the harness or the tests, and 2 points with 4 nits in the scripts and checkers (a plain run of the toolchain image counted as a gate run, the time gate rejected `time.Sleep` in a `testing/synctest` bubble), fixed in `3da90a8`. Round 6 was clean with nits: no blocker and nothing that had to be fixed (three gate runs, Go tests with `-race` ten times, 75 of 75 smoke runs, profile without a regression); the nits (the lock of a killed run stalled the next run for two minutes, a too wide exemption in the text gate, the profile build on the gate's binary path) are fixed in `19abe64`, and the profile baseline is rewritten for the 15 tests. A confirmation review of `19abe64` found no defect; its two one-line nits are fixed in `8655b10`. `ci/selftest.sh` now plants 255 violations the gates must catch; there are 109 Go tests and 15 Playwright smoke tests. The GitHub workflow first ran on 2026-12-08, after the owner allowed pushing `main`. K2 (login chain) is built in `946a32d` and accepted after one clean review. K3 (transport and identity) is built in `6babadb`: three steps green, gates green, release binary 17.7 MB (grpc linked by `wsgrpc`), initial bundle 76.8 KB; accepted after one clean review (two harmless nits: the authz matrix test sees only imported proto packages, handled in K4; no self-test plant for the release-binary gate yet). K4 (live chain with feedback) is built in `8ab9226`: four steps green, gates green, initial bundle 79.2 KB, release binary 18.0 MB; accepted after one clean review (nits: a subscriber matching more than 64 events of one relay batch is reset and resumes — revisit when a feature writes many school-wide events at once, e.g. the draw; up to 30 s without a relay leader during a rolling deploy — K8; a double slash in feedback image links with a trailing-slash base URL — fixed in K5). K5 (staff MFA) is built in `ef5b5fa`: six steps green, gates green, initial bundle 79.7 KB, release binary 18.25 MB, Argon2 the CPU hot spot as intended; accepted after one clean review (36 generated QR codes decoded by an independent decoder; three harmless nits left as is). K6 (init and boot checks) is built in `419b064`; it also fixed a K4 bug that stopped the release binary from starting in production (the disabled feedback routes clashed with `GET /`). K7 (feature registry) is built in `12bcd60`: 22 gates including `import-graph`, 259 self-test plants. Their review: K7 clean; K6 had one real defect (bootstrap kept its version inside the school database, so a backup as the app role failed and a restore skipped the role set-up), fixed in K8. K8 (image, manifests, backup) is built in `fb12499`; its review found one real defect (the bootstrap Job was an ArgoCD PreSync hook, so the first sync into an empty namespace found no database), fixed in `7142373` (Sync hook in wave 1, app in wave 2). K9 (upgrade and rollback) is built in `e809ccb`; its review found that the shutdown reset was asserted only on the old binary, fixed in `2b73f44`. K10 (test instance and demo mode) is built in `8f82460`: the owner's demo mode (`REQ-TECH-QA-012`, `SCHULKERN_DEMO=1`, role picker without login, nightly `schulkern demo-reset`, optional videos link) and migration `0007_auth_demo`; three new steps (`UJ-13.S11`, `E7`, `E8`). **Milestone 0 is built:** K1–K10 green, the step gate reports 33 of 33 steps; the K10 code review, the milestone-0 security review and two confirmation reviews followed (see *Last green commit*). The first GitHub gates run failed only because the hosted runner's disk was over 90 % full (`/readyz` refused), fixed in `a1dc948`. Making-of: `docs/making-of/PROMPTS.md`, regenerated with `ci/making-of.sh` at the end of each session.

## Last green commit row of PLAN Status (to 2026-12-08)

`914af62` (tag `v0.1.9`; local gates by the orchestrator; pushed). Milestone 0 accepted (2026-12-08): K10 review (2 findings, fixed in `0cfff57`), milestone-0 security review (5 findings, fixed in `ea24ce8`), confirmation review (3 findings: demo feedback instance cap and image removal, atomic limits, per-package coverage gate; fixed in `914af62`), second confirmation review clean (nit: the blob lock has no interleaving test). Later commits are recorded here once the orchestrator's gates pass.

## Answered owner questions as recorded in PLAN Status (to 2026-12-08)

- Owner answers of 2026-12-08 (ten answers on surveys and epochs, recorded 2026-12-08):
  - Surveys (milestone 2H): (a) no minimum number of answers, the results are visible whatever the count (`REQ-CUST-ACAD-032`); (b) coach-survey results are seen only by the coach and the school admin, for now (`REQ-CUST-ACAD-033`); (c) the class teacher may read and send serial letters to the own class (`REQ-CUST-COMM-018`, `UJ-19.E10`, slice 1D.4; `UJ-19.S19`, slice 1D.5); (d) guardians record their children's transport subscriptions and excuses themselves in their account (confirmed, already `REQ-CUST-OPS-020`, `REQ-CUST-GOV-026`, `UJ-19.S5`, `S8`).
  - Epochs (Phase 2): (1) the day sheet *Blockzeiten* as a server PDF (`REQ-CUST-ACAD-034`, `UJ-17.S65`, slice 2E.6); (2) each offering may have its own start and end time, the clash check uses the real times ([ADR-27](docs/DECISIONS.md), `REQ-CUST-ACAD-007`, [DATA-MODEL](docs/architecture/DATA-MODEL.md), `UJ-14.S25`, `E17`, slice 2A.12; `UJ-15.E20`, slice 2B.9); (3) *nicht da* is marked explicitly by staff per child, day and window (`REQ-CUST-ACAD-035`, `UJ-17.S64`, `E32`, `E33`, slice 2E.6); (4) subject colours chosen by the school admin (`REQ-CUST-ACAD-036`, `UJ-17.S63`, `E31`, slice 2A.11, used in the planner and the day sheet); (5) no goal box on the printed week plan, a field *Mein Ziel* in the portal's week plan (`REQ-CUST-ACAD-037`, `UJ-15.S35`, `E19`, slice 2F.4); (6) the year report has fixed sections written by the coach and a generated section *Rückmeldungen aus den Angeboten* (`REQ-CUST-ACAD-014`, `UJ-02.S17`, Phase 6).
  - Adopted by the orchestrator as clear extensions: the school admin may enrol a whole class in a fixed-time offering (`REQ-CUST-ACAD-027`, `UJ-17.S66`, slice 2D.5); the printed class list gets a coach column, a count per class and subtotals per stage (`REQ-CUST-GOV-025`, `REQ-TECH-RPC-013`, `UJ-17.S67`, slice 1D.6).
- Owner decision of 2026-12-08: everything the partner school's current system offers is required unless the owner drops it ([AGENTS §9](AGENTS.md)). The first five functions are `MUST`: chore lists, transport pass lists, school doctor and dentist checks (state and date only, not the health tier), serial letters (all core, milestone 1D, [`UJ-19`](docs/user-journeys/UJ-19-school-life-lists-letters-checks-surveys.md)) and the offering and coach surveys (`epochs`, milestone 2H). The survey details were decided by the owner the same day: no minimum number of answers, coach results only for the coach and the school admin (see the answers above).
- Findings from the current administration database (owner, 2026-12-08; question 14, all yes): grades 0 (playgroup) and 12 (a voluntary 10th school year) besides HarmoS 1–11 (AGENTS §5, DATA-MODEL); sites in the school settings, each class and room belongs to one, the people, class, kitchen and bus views filter by site (`REQ-CUST-GOV-024`, `UJ-17.S62`, slice 1B.2); the childcare cost certificate ships in Phase 3, paid care joins with `care` (`REQ-CUST-FIN-016`, `UJ-05.S7`); lunch is billed in advance per weekday and period (year, until Christmas, until Easter), a cancelled meal is credited only as *Kulanz* (`REQ-CUST-OPS-004`, `UJ-03.S11`, `UJ-03.E11`); staff lunches with their own price in Phase 3 (`REQ-CUST-OPS-014`, now `SHOULD`, `UJ-03.S9`); the statistics export also covers staff (`REQ-CUST-ADM-011`, `UJ-07.S7`); each child has a *darf allein gehen* setting shown with the pickup persons (`REQ-CUST-OPS-011`, `UJ-03.S4`, Phase 6); a class phone list with consent only (`REQ-CUST-COMM-017`, `UJ-04.S12`, `UJ-04.E11`, Phase 8); the day-1 import skips stored passwords of external platforms (`REQ-CUST-GOV-009`, `UJ-07.S1`); no ID cards unless the school asks (requirements, out of scope).
- Owner answers of 2026-12-08 (questions 12 and 13, addresses, demo):
  - Payroll ([ADR-28](docs/DECISIONS.md)): the payslip is a download after sign-in, finance prints it for staff without an account, never a mail attachment; a change of a pay profile notifies nobody; the AHV annual list goes through the fund's portal or on paper; the pay profiles are imported once from the field list of the old staff database. The salary certificate carries the 2D barcode of Swissdec *Anhang 5*, generated by Schulkern (`internal/pdf417`, ported from `boombuler/barcode/pdf417`, MIT); if the tax office ever rejects it, the office enters the certificates in the free SSK program; no values export.
  - Module details: no achieved level on the completion sheet; a missing test or hand-in goes into the comment while the completion stays *Offen* (for now); the signed paper module choice is dropped; the year report with a remark per subject belongs to the learning reports (`REQ-CUST-ACAD-014`) and teachers use the list of their students until then (for now); the enrolment window defaults to four weeks before to one week after the epoch start.
  - Printing: everything is printable. Every screen prints, or saves as PDF, through one print stylesheet (`REQ-TECH-RPC-013`, `UJ-17.S61`, slice 1A.10); the module catalogue and the coach's week overview become server PDFs (`REQ-CUST-ACAD-023`, `UJ-15.S34`, `UJ-16.S29`, slice 2E.5); no folder labels.
  - Addresses: a student's address may equal a guardian's, a staff member's or another student's; a student gets her own sign-in only with an address no other account uses.
  - Demo addresses: the demo personas use fictional role addresses on the demo domain (`SCHULKERN_DEMO_MAIL_DOMAIN`); the demo accepts and mails no other domain; `SCHULKERN_TESTERS` is not used on the public demo.
- Findings from the partner school's current school-fee, lunch-money and staff databases (structure only, 2026-12-08; adopted by the orchestrator as clear extensions, not owner decisions): meals get meal weekdays per site, month and quarter periods, a percentage reduction, pro rata starts, sites and an import of the subscriptions (`REQ-CUST-OPS-003`–`005`, `-014`, `-018`, `UJ-03.S12`–`S14`, `E12`–`E14`); finance gets billable months and a first and last billed month, manual payments, statements of account with a letter salutation and batch print, dunning for leavers, carry-over of open items, the year-end deferral report, office overviews and the import of the open year's ledger (`REQ-CUST-FIN-002`, `-006`, `-007`, `-012`, `-013`, `-019`–`-021`, `UJ-05.S12`–`S18`, `E13`–`E19`); payroll gets a daily sickness benefit insurance, holiday pay on monthly salaries, a 13th salary in two payments, pay grade and cost centre, a run overview, an insurers' list and import details (`REQ-CUST-PAY-001`–`-004`, `-011`–`-013`, `UJ-18.S17`–`S19`, `E14`–`E16`). Rounding stays at 5 Rappen ([ADR-28](docs/DECISIONS.md)).
- Owner answers of 2026-12-08 on those findings (eight questions, all yes): staff meals are billed (an invoice to the staff member at the staff price, no monthly export; `REQ-CUST-OPS-014`, `UJ-05.S19`, `E20`); the payslip line *Taggeld mit Netto-Ausgleich* is built as `SHOULD` (`REQ-CUST-PAY-014`, `UJ-18.S20`, `E17`); the payroll run warns when the BVG entry threshold is reached without a BVG deduction (`UJ-18.S21`, `E18`) and when the birth year contradicts the AHV status, warnings only, never blocking ([ADR-28](docs/DECISIONS.md) in place, `UJ-18.S22`, `E19`); a statement of account may go as a PDF attachment with amounts by email to every guardian with `billing` (`REQ-CUST-FIN-007`, `UJ-05.S20`, `E21`); holiday pay on a monthly salary is computed on the monthly salary only, not on the 13th; the daily sickness benefit insurance is counted up to the same maximum as the NBU; the insurers' list has no gender column and no grouping by 20 % workload (`REQ-CUST-PAY-013`).
- Payroll (owner, 2026-12-08): the partner school runs its salaries through its old staff database and wants to drop it ("nothing complicated": monthly salaries of a few teachers and staff). A small `payroll` feature becomes Phase 4, directly after `finance` and `meals`; the later phases move down by one. Scope and facts: [ADR-28](docs/DECISIONS.md), `REQ-CUST-PAY-001`–`011`, [UJ-18](docs/user-journeys/UJ-18-payroll.md).
- Production hosting (school's head, 2026-12-08): the partner school hosts its production instance on its own server with docker compose (`deploy/compose.production.yaml`); the domain is set at installation ([ADR-25](docs/DECISIONS.md)). It will send the field lists of its databases.
- Video subtitles, care certificate, Google linking (owner, 2026-12-08): the journey-video subtitles are translated into `fr-CH`, `it-CH` and `en` after Phase 2; the childcare cost certificate (`UJ-05.S7`) ships with `finance` in Phase 3 (revised the same day with question 14; paid care joins with `care` in Phase 6); linking a Google account from the account page stays with passkeys in Phase 5 (`UJ-11.S18`), sign-in with Google through an invitation comes in 1C.4.
- Owner answers of 2026-12-08 (questions 2, 5, 7–11):
  - The five items from the screenshots of the current module system (`REQ-CUST-ACAD-023`–`027`) are part of Phase 2 (slices 2D.5, 2E.5, 2F.4, 2G.6); the control sheet stays a printout filled in by hand; only the school admin enrols several students at once; removing all enrolments of a student at once is covered by the withdrawal (Phase 9); an offering occupies at most two consecutive time windows; teachers see guardians' addresses only with `comm` (Phase 8), until then the office has them.
  - A module can be marked *Zählt nicht in der Auswertung*: it stays in the plan and the reports and is left out of the WS and completion sums, like study time (`REQ-CUST-ACAD-028`, `UJ-14.S22`, `UJ-14.E15`, slice 2G.6). A teacher may delete her own module while it was never offered; once offered it can only be archived (`REQ-CUST-ACAD-029`, `UJ-14.S23`, `UJ-14.E14`, slice 2A.9).
  - The room double-booking warning (`REQ-CUST-ACAD-017`, `UJ-02.E7`) is built in Phase 2 (slice 2A.8); it stays a warning, never a block.
  - The school theme studio comes after the new Phase 3 (finance and meals), in Phase 4 (Phase 5 since payroll became Phase 4); personal appearance stays in Phase 1.
  - Second factor: 10 attempts per account per 15 minutes (TOTP or recovery code, right or wrong); the recovery-code list is its own view after activation, drawn on the `Totp` board.
  - Operations: the field keys are required on the test instance too; every run of `schulkern bootstrap` sets the app role's password from the Secret (rotation = Secret change + sync); the first admin's default name is "Schul Admin" until she changes it.
  - Features: a feature's HTTP routes sit under one prefix `/api/v1/<feature>/…`, checked from the first feature on; the registration point for maintenance hooks comes with `epochs`.
  - Sign-in order: sign-in link and password first, Microsoft and Google afterwards. Password sign-in moves into Phase 1 as slice 1C.1 (`UJ-11.S14`, `UJ-11.E3`, `UJ-11.E11`); Microsoft and Google follow as slice 1C.4 at the end of Phase 1; passkeys stay with the theme studio, now Phase 5 (`UJ-11.S18`, split from `UJ-11.S14`). SMTP for the demo: the hosting side uses Google's SMTP relay.
  - Phase order: Phase 3 is `finance` and `meals` (see the Status row); the old Phases 3–6 become 4–7 and the old Phase 7 (`finance`) becomes part of 3. Later the same day `payroll` became Phase 4, and these phases moved to 5–8.
  - GitHub releases: every accepted milestone gets a GitHub release (`v0.1.9` for milestone 0) with the journey videos and the making-of attached (V1).
- Review decisions (2026-12-07, recorded in [ADR-27](docs/DECISIONS.md) and [DATA-MODEL §4](docs/architecture/DATA-MODEL.md)): a change by the student or a guardian returns a submitted or confirmed plan to a draft and tells the coach (`UJ-15.S30`); a removal after the window is decided by the coach in the coachee's plan, a place over the maximum by the offering's teacher in the participant list, and the school admin sees all requests (`UJ-15.E2`, `UJ-16.S24`); the draw runs by itself at window close, without preview or manual run; the catalog import is one-time; the school theme studio, switching languages or sign-in providers off and the office's handling of other people's calendar links are Phase 4 (Phase 5 since payroll became Phase 4).
- Epoch modules (owner, 2026-12-07; recorded in [ADR-27](docs/DECISIONS.md)): *in the target* is judged on WS completed; accepting a pending enrolment needs no comment, rejecting needs one; the offering's teacher and the school admin may always change the time, room or teachers of a released offering, also with enrolments, and everyone concerned is informed (`UJ-14.S15`, `UJ-14.E12`, `UJ-17.S47`); trial participation is wanted and confirmed as specified in `REQ-CUST-ACAD-021`; the self-reflection is part of the first `epochs` version (`REQ-CUST-ACAD-020`, `MUST`, Phase 2); a one-time import of the existing modules and offerings is wanted (`REQ-CUST-ACAD-022`, `UJ-17.S48`).
- Change notices (owner, 2026-12-07; table *Changes and who is informed* in [PROFILES §3](docs/user-profiles/PROFILES.md)): a roster sync and the office's corrections of master data tell nobody personally (the office reads the sync report, `UJ-17.S13`); a change of the school year or the holidays tells nobody personally (calendar and feeds follow live); when a guardian's link or rights change, only that guardian is told (`UJ-17.S8`); locking or unlocking an account sends that person a neutral email without the reason (`UJ-01.S4`, `UJ-17.S10`); work for staff arrives as a notice besides the to-do list (`UJ-16.S1`); every recorded completion is a notice of its own for the family and the coach, bundled by the daily digest (`UJ-16.S11`).
- Hosting (2026-12-07): the owner's hosting project runs the test instance as containers on the owner's Kubernetes cluster in Switzerland and provides the namespace, DNS name, TLS, secret store and off-site backup mirror ([ADR-25](docs/DECISIONS.md), [OPERATIONS §4](docs/architecture/OPERATIONS-AND-DEPLOYMENT.md)). Internal host names, the registry and secrets stay out of this repository; the public demo domain may be linked (owner, 2026-12-08). When a first image exists, send its tag + digest and the `deploy/k8s/` path to the hosting project.
- Hosting and roll-out (owner, 2026-12-08; questions 3, 4 and 6): the demo and test instance runs on the owner's k3s cluster, rolled out by argocd from the image plus `deploy/k8s`; the school's production runs `deploy/compose.production.yaml` with docker compose on the school's own server ([ADR-20](docs/DECISIONS.md), [ADR-25](docs/DECISIONS.md)). GitHub Actions builds the image and pushes it to the registry named by repository secrets. Standing permission to push `main` after green local gates (AGENTS.md §9).
- Test instance, demo and publication (owner, 2026-12-08; questions 11 and 12): the test instance resets every night like the demo (feedback and tester accounts survive); demo visitors may choose all ten roles; the partner school approved open-sourcing the repository (MIT), which is published once the history holds no forbidden name.
- Testers (2026-12-07): the owner, bound to the school-admin and guardian personas, and one student tester, bound to the OS-student persona. Their email addresses live only in the cluster's secret store (`SCHULKERN_TESTERS`), never in the repository.
