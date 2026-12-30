# Changelog

The one document that keeps history besides the commit messages and the making-of (AGENTS.md §9 *Docs first*). PLAN and the other docs state only the current plan, what comes next and the fixed rules.

## 2026-12-30: the second reading stands first in the report (issue 596)

Who reads a year report of a colleague has the box *Du liest gegen* highlighted before the text. The coach has the notes of the reading there too, all in one box, each with its section, instead of one by one at the sections.

## 2026-12-30: the total of the school year stays on one line (issue 592)

In *Auswertung*, view *Schuljahr*, *Ganzes Schuljahr* and its percentage stand on one line; on a small screen only the text after them goes below.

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

## 2026-12-27

- **The end of the year reports** (issues #548, #549, #550, #553): a report ends with place, date, a line of the school, a signature and the name; the school says for each template who signs, and what is finished keeps its end. The reader of a second reading can go on until the coach does, and a feedback goes into the running text with one click.
- **Confirmations for the communes** (issue #539): the confirmations of school of all children are ready on a day the school sets, by commune; the office finishes them, sends them itself and notes that, and the parents get a copy. What is not true any more is marked and in no PDF.
- **Letters about a child** (issue #537): the office writes them from templates of the school in up to four languages, printed or sent to one household; a finished letter never changes. A child who comes for a trial stands in no list of the school.
- **Own lists of children** (issues #493, #494): the team puts any field the school keeps beside each child, filters, sorts, groups, counts and prints; own fields can be asked of exactly these parents. Who may not read a field learns nothing of it.
- **Criminal records** (issue #535): the head of the partner school confirmed one year after the exit as the start value.

## 2026-12-26

- **The next school year, for the office and the team** (issues #415, #525): class list and coach list show the year in preparation, its page lists what is open before the release, and the school admin releases the coaches and the classes to the team ahead, to be confirmed. Families learn nothing of it.
- **Documents of the children and of the team** (issue #523): the school says which documents it needs, for whom, how often, who sees them and how long they stay; people send PDF or photos, the office checks, and a list says what is missing.
- **Notes of conferences and short talks** (issue #516): internal notes for the team, notes for the parents after *Mit den Eltern teilen*, and a short talk noted after a call.
- **The check-in** (issue #521, slices 7A.1 to 7A.3): the team of a level ticks who has come, on *Wer ist da* and by module in *Tagblatt*; a missing child is a case with contacts, calls and an outcome.
- **The dates of the school year for the team** (issues #525, #526): a date says who of the team is there, and the dates of the next year are released to the team ahead, with a confirmation.
- **What the families allow, and their form once a year** (wish #450, issues #491, #492): the most careful answer holds, and no answer is never a yes; the yearly check has a deadline, reminders and a paper form.
- **One word for one thing** (issue #517): the words of the head of the partner school hold on every screen, in every PDF and notice, in all four languages; the glossary holds them, and a gate reports an old one.

## 2026-12-25

- **The week plan of a child** (wish #518): the feature `weekplans`; the coach makes the personal tasks from one coaching to the next, the child ticks them off, adds her own and looks back on her week; printed large or compact, with pictures; deleted a year after the child has left, or when the school says.
- **Rounds of conferences** (issue #516): a round comes from a template, every child has a team, and the families see only the times at which their whole team is free.
- **The form of the families** (issue #490, wish #450): the school puts it together for each level, a guardian corrects field by field, and the office takes each change over or declines it with a reason. Every value stands once, in one directory in core.
- **The next school year in preparation** (issues #413, #414, wish #401; its release is issue #418): Schulkern proposes class, level and coach for every child, the office changes them over weeks, and outside the office the year does not exist.
- **Dates** (issues #510, #511, #513, additions to #447): holidays from a calendar file, the letter with the dates by household, and a moved date that tells everybody the old and the new day.
- **Lunch** (issues #410, #411, wish #396): the weekdays by the families or by the office alone, a flat rate per month, the lunch of the staff, and *Mittagsliste*.
- **The assembly point** (issues #407, #408, #409, wish #395): a drill or an emergency is ticked off together and live, also without a network; every child missing at the end becomes a case.
- **Diagnoses** (issue #489, wish #449): one text about a child and sealed documents, read only by whom the parents agreed to.
- **One search on every list with people** (issues #502, #503, #505, #506, #507, #508, #512): the word is kept nowhere.
- **Nothing is lost between two school years** (issues #499, #105): one rule in core says who has left.
- **Notices, menu, deputies, calendar** (issues #398, #504, #509, #514, #519, #521): a notice is a page of its own, a coach enters her own deputy, guardians print the slip with the logins, a date field opens a calendar.

## 2026-12-24

- **Who is there** (issues #403, #404, #405, #406, wishes #395, #397): the midday as a part of the day, the staff plan with *Mein Einsatz*, *Wer ist da* and announced *Besuche*.
- **Absences and the rights of guardians** (issues #253, #265, #268, #363): guardians report an absence in one form, the other household learns the days and never the reason; a new guardian starts without rights, and rights can hold from a later day on.
- **Coaching over noon, targets, evaluations** (issues #484, #485, #486, wishes #465, #466, #467, #468, #469, #470, #471, #472, #473, #475, #476, #483): windows only for coaching, a target that holds from its epoch to the end of the school year, and evaluations filtered by site, level and coach; the parents never see *Ziel*.
- **Whose module it is** (issue #488, wishes #479, #480, #481, #482): the lists say who wrote a module and who teaches it.
- **The emergency list to hang up** (issue #463, wish #448) and the important information of a child, sealed, on the wall only with the parents' consent.
- **The plans of all coachees** (issue #459, wish #457) on one page and in one PDF.
- **The app starts in one wave** (issues #495, #105): the start page stands after 0.8 to 1.0 instead of 1.9 to 2.4 seconds at 100 ms latency and 10 Mbit/s.

## 2026-12-23

- **Dates of the school year and the official class** (issues #455, #456, wish #447): each date is entered once, for sites, levels and an audience; the class of the canton is seen by the school admin alone.
- **Logins of the children for external services** (issue #453, wish #398): the feature `logins`, sealed, uncovered for one minute, with a log.
- **The year report** (issues #377, #378, #379, #380, #381, #382, wishes #374, #375, #376): offerings described once for all children, one running text or a field for each subject, the four stages with their days, the second reading, and the template of the year before.
- **Who is free** (issues #440, #441) in every window of an epoch.
- **Roles of the staff** (issue #424): own names, several roles from and until a day; roles of the school's own are specified (ADR-30).
- **Coach list and phone numbers of the parents** (issues #394, #412, #434): parents release up to three numbers for the parents of the level at the site; nobody had agreed to this with the old list, so everybody was asked anew.

## 2026-12-22

- **Who enrols is set for each level** (issues #215, #423, #425, #426, #427, #428, #429, #430, #431, #432), and a student writes what she works on in her study time.
- **The feature `comm`** (issues #258, #261, #267, #271, #274, #278, #283, #287, #295): letters and events with registration, conferences, messages, push, the calendar of a child, photo consent and consent forms.
- **The feature `learning`** (issues #256, #260): the year report from a template of the school, frozen when it is finished.
- **The feature `health`** (milestone 6A, issues #250, #251, #254): consent, allergies, the emergency card and the access log.
- **The feature `meals`** (issues #220, #319, #320, #321, #323, #324, #325): subscriptions, the kitchen's list on a paired tablet, a file for the accounting.
- **The feature `schedules`** (milestone 5B, issues #242, #243, #244): a family asks for other half-days with a preview, the school admin decides.
- **Milestone 5A** (issues #238, #239, #240, #241): the look of the school, its languages and sign-in methods. **Milestone 5C** (issues #245, #246, #247, #248): passkeys, recovery with two people, the exit of staff, several roles.
- **Milestone 2G** (issues #188, #189, #190, #191, #192, #193, wishes #163, #165): evaluations per epoch and year, statistics for coaches and the school, and a demo of the size of a real school. **Milestone 2H** (issues #207, #208, #209): the anonymous surveys.
- **Completions** (issues #168, #169, #170, #171, wish #164): notices when an epoch is complete, feedback instead of a completion sheet per level, the year summary, and the reflections with the school's own questions.
- **Modules and week plan** (issues #184, #214, #215, #350, #353, #354, #355, #356, #357, #359, #360, #361): *Modulform* and *Angebot*, the timetable of all offerings, windows with real times, a level by hand from a day on.
- **Lists of the children** (issues #392, #393): the telephone list with the roles of the school and the class list; an enrolment follows a changed first or last day of the year.
- **One browser, one account, one session**, also in several tabs; pages open without a network (issue #399), and pages wait for their turn on a full connection (issue #383).
- **Two people on one settings card** (issues #238, #364) never overwrite each other. Small corrections (issue #105), demo data (issues #192, #217).
- **Size:** the release binary fell from 48.8 to 36.0 MB, and the first load holds only what every page needs.
- **Specifications and boards** for phases 3 to 11 (issues #220, #221, #222, #223, #224, #225, #226, #227, #228, #229, #230, #231, #232, #233, #234, #235, #236, #363, #367, #368, #369, #370, #371, #372, #373); the safety and health flows go to an end, and nobody is the only person.

## 2026-12-21

- **Coaching appointments** (issues #348, #349, #350, wish #176): settings of each time grid, one appointment for one or several coachees, changes from a day on.
- **Faster CI** (issue #218): the tests run in parts balanced by recorded duration.
- **Demo levels and time grids** (wish #166).

## 2026-12-18

- **Three reports of the head of the partner school** (issues #173, #175, #177) on *Meine Abschlüsse*, the links in *Alle Module* and the hours of a trial.
- **Her wishes #163, #164 and #165** became the slices 2F.9 to 2F.13 (issues #167, #168, #169, #170, #171): six statuses, completion sheet or feedback per level, the reflections and the year report.
- **Her wish #158** became slice 2F.8 (issue #159): a trial takes effect at once, and only the coach or the school admin removes an enrolment from a confirmed plan. The coach needs no reason, the school admin gives one (owner, 2026-12-18).
- **Owner, 2026-12-18:** every teacher and care person sees the chore lists of all classes.
- **Slices 2F.3 to 2F.5:** *Meine Abschlüsse* with the self-reflection, weekly and epoch reflection with time log and *Mein Ziel*, individual learning goals. Follow-ups of issue #105.

## 2026-12-17

- **Question 134 answered** (slice 2E.10, issue #147): a coach enrols several of her coachees at once. The partner school has no class teachers; the class teacher stays an optional field (owner).
- **Milestone 2E:** exports and participant lists, the calendar as a file and a subscription (issue #76), the choice how a topic is mailed (issue #77), the catalog import, the printouts (issue #79), the day sheet with *nicht da*, one level at one site (issue #128), sites (issue #135).
- **Slices 2F.1 and 2F.2:** the completions of an offering and the completion sheet.
- **Slice 2D.25:** workload targets per level and per student.
- **The head of the partner school** decided who is told when a later enrollment brings another coach (issue #35).

## 2026-12-16

- **Series of offerings** (issues #94, #95, #96; removed on 2026-12-28), several students at once by class and offering teachers (issue #92), the offerings of another level by grade (issue #89).

## 2026-12-15

- **The JSON API and the MCP server** (issues #98, #99, #100, #101): personal API keys, documentation from the proto comments, dry runs and imports.
- **Slices of milestone 2D** (issues #63, #65, #67, #69, #72, #74, #75, #84): requests to the owner of a rule, several students at once, *Arten* with colours, another grid for one student, the next school year with its epochs.

## 2026-12-14

- **The head of the partner school** answered question 40 (issue #35): a student who joins later has the coach of her coming enrollment.
- **The owner** answered question 41 (issue #43): a class the sync restores has no class teacher.
- **Planning audit** (issues #8, #11, #12, #24, #25): slices have at most six steps.

## 2026-12-13

- **The head of the partner school** decided on the workload targets per level and per student (issue #37).

## 2026-12-12

- **The head of the partner school** decided on the enrolment for the whole year (issue #36), the offerings of another level (issue #32), a deputy for a coach (issue #33) and several students at once by teachers (issue #34). Mixed-age classes need no change: the grid follows the student's level.
- **She answered questions 11 to 14 and issue #26** (issues #16, #17, #18, #19): every teacher reads personal offerings, the checks of school doctor and dentist, a read-only person page and the reason of an absence; a student from another grid is skipped until it is unlocked.
- **The owner answered questions 2, 5 and 10** (issues #13, #14, #15): he registers the sign-in with Microsoft and Google for the demo; serial letters and surveys have no priority; the old databases are imported by hand from a copy at the school. Every pull request gets his own review. The stories of issues #4, #5 and #28 follow.

## 2026-12-11

- **The head of the partner school** asked for one time grid per level and site and for own names of the levels, and answered questions 3, 6, 7, 8 and 9 (issues #20, #21, #22, #23): the colour of the *Art* comes first; offerings of other levels are not visible unless unlocked for a student; a level is a range of grades; the completion sheet needs no achieved level.
- **The owner** answered question 15: grade labels start with a data set and can all be changed.
- **Open questions and slices are GitHub issues,** each slice issue is a complete story, and the board is the order. Question 1 is answered: the school gave access to its old databases on 2026-12-08; question 4: a ruleset protects `main`.

## 2026-12-10

- **The owner:** a plan the coach confirmed is binding, also for a request to remove something from it.

## 2026-12-08

- **Milestones 0 and 1A to 1C are built:** the walking skeleton (K1 to K10, tag `v0.1.9`, 33 steps), accepted after its code and security reviews; core with sign-in, people, settings, languages and account security. Each slice went through several review rounds; `git log` holds them. The repository is public, its history was rewritten once that day.
- **Five functions of the partner school's current system** became `MUST` (`UJ-19`), like every function of it that the owner does not drop.
- **Order** (owner): the chore lists first, then Phase 2 up to milestone 2G, before the rest of 1D.
- **Answers of the owner,** in the ADRs and requirements they touch: no minimum number of answers in a survey, coach results only for the coach and the school admin; the day sheet, own times of an offering, *nicht da*, colours of the subjects, *Mein Ziel*; grades 0 and 12, sites, staff lunches, *darf allein gehen*, no ID cards; everything is printable; the second factor allows 10 attempts per 15 minutes; a module can be left out of the evaluation, a double-booked room is a warning; staff meals are billed, a statement of account may go out as a PDF by email (`REQ-CUST-FIN-*`). The payroll he described that day is not part of Schulkern (2026-12-28).
- **Hosting:** the demo and test instance runs on the owner's cluster and resets every night, the school's production on its own server with Docker Compose (head of the partner school); every accepted milestone gets a GitHub release with videos and making-of.

## 2026-12-07

- **The owner on epochs** ([ADR-27](docs/DECISIONS.md)): the target is judged on completed hours, accepting needs no comment and rejecting does, a released offering stays editable, trial participation and self-reflection belong to the first version, existing modules are imported once.
- **The owner on notices** (PROFILES §3, *Changes and who is informed*): a roster sync, a correction of master data and a change of the school year or the holidays tell nobody personally; a changed right tells only that guardian; a locked account is told neutrally.
- **Test instance:** hosted by the owner's hosting project; internal names, registry and testers' addresses stay out of the repository.
