# Year Report (*Jahresbericht*, feature `learning`)

How the year report works: the template of the school, the fields of one child, the texts that come from `epochs`, the stages, the versions and the starting templates. Requirements: `REQ-CUST-ACAD-069`–`REQ-CUST-ACAD-078`, `REQ-CUST-GOV-046`. Rights and notices: [PROFILES §3](../user-profiles/PROFILES.md). Tables: [DATA-MODEL §3](DATA-MODEL.md) *Year Report*. Why: [ADR-27](../DECISIONS.md) *Year report as a template*. Not to be confused with the *Jahresauswertung* of the epochs (`REQ-CUST-ACAD-019`).

**One rule above all:** nothing about a school, level, site or stage is code. A level that reports in chosen sentences, one that reports by subject and one that reports in a single running text differ only in their template: there is one kind of report, one page to write it, one way to finish it.

## 1. Template

A template belongs to one school year and to a **scope**: a level or *Alle Stufen*, and a site or *Alle Standorte*. One template per year and scope. A student's template is the most specific one of her level and site (the site of her class): level and site, then level, then site, then all. Without a template there is no year report for her, and nobody is asked for anything.

- **Origin:** a new template starts from one of the three starting templates (§8), or from any template of this or an earlier year, which is copied with all its lists, texts, suggestions, writers and pairs. Dates are not copied. Every standard text of a copy carries the mark *Aus 2026/27, bitte prüfen* and stays out of the reports, where it reads *Noch leer*, until the school admin saves or confirms it (*Passt so*); a text suggestion of a copy is a draft that no coach sees until then.
- **Title:** the name of the report (*Jahresbericht* by default; a school may call one *Ausbildungsbericht*). The **header** is the same in every report and no block: logo and name of the school, the title with the child's name (*Jahresbericht Julia Widmer*), *Schuljahr 2026/27*. The level is not named.
- **Enclosure:** *Modulübersicht beilegen* adds the table of the year's modules (§3a).
- **Language:** a template has one of the languages the school offers. Its texts are written in that language, and the words Schulkern adds (placeholders, opening sentences, the fixed words of the PDF) follow it. The screens around it stay in the reader's language.
- **Sections** have a title and an order; a section holds **blocks** in an order. There are seven kinds:

| Block | In the report | Settings of the block |
| :--- | :--- | :--- |
| `SENTENCE` *Satz aus einer Liste* | One sentence of the list, then free to edit | The list (§2), how it begins (*Vorname*, *sie/er*, nothing) |
| `STANDARD_TEXT` *Standardtext* | The text of the school, editable for one child | The text; an empty one, or one of last year that nobody confirmed, is not printed and reads *Noch leer* |
| `FREE_TEXT` *Freies Textfeld* | What the responsible person writes | Greatest length (default 1500, 100 to 4000), *freiwillig* |
| `MODULES` *Rückmeldungen der Module* | An opening sentence that names the modules, then one text in which all their teachers write | Which modules: one subject; *Jedes Fach mit Modulen*, which makes one field per subject the child had; or *Module einer anderen Stufe* (§3); the two opening sentences |
| `OFFERINGS` *Rückmeldungen aller Angebote* | Per module: opening sentence, general description, personal sentences | The opening sentence |
| `SELF_MODULES` *Selbstmodule und Projekte* | A suggested opening sentence that names the approved self modules, then a free text | The opening sentence, greatest length |
| `RUNNING_TEXT` *Fliesstext* | One text without fixed parts (§4a) | Greatest length (default 6000, at most 12000), whether the feedback of the offerings stands beside it |

- `SENTENCE` blocks that follow each other are printed as one paragraph. Every other block begins a new one, with its heading when the block has a *Titel im Bericht*.
- **Writers.** Each block names who is **responsible** (*Zuständig*): the coach, the class teacher, the teachers of the modules (always so for `MODULES` and `OFFERINGS`), or named people (the leader of a group coaching, care staff). A responsible person writes her field and sees it under *Noch offen*. The template also names a **team**, the people who may read, write and change every field of every report of the template: teachers, care staff, or both. The school ticks which of the two groups belong to it and names the people; *Vorschlag übernehmen* proposes the class teachers and coaches of its students and the teachers of their modules, care staff are added by name, and the editor shows which teachers are missing. Care staff of a team work with their own login, never on the paired device. With neither group ticked there is no team: only the responsible people and the coach write.
- **Guide** (*Wegleitung*): a text of the school (≤ 4000); every page on which somebody writes has the button *Wegleitung* in view, which opens it beside the text without leaving it.
- **Changes after reports have begun** apply at once: an automatic text that nobody edited shows the new text, a chosen sentence that nobody edited follows its correction. What somebody wrote stays. A block, a sentence or a section without blocks that is removed is archived, not deleted: the editor first says in how many reports a block holds text, a chosen sentence stays, and *Wiederherstellen* brings it back with its texts, at the end of its list; an archived section comes back before its blocks. A whole template can be deleted while no report was begun with it, also one of an earlier year; otherwise the page says how many reports hold it. A finished report never changes.
- Two school admins on one template: each section, block, list and text has its own `row_version` (`ABORTED` `stale`; what was typed stays).

## 2. Sentence Lists and Placeholders

*Mehrere einfügen* takes a whole list, one sentence per line. Empty lines and leading bullets or numbers are dropped, a sentence that stands in the list already is skipped, and a preview shows what is added and each problem before anything is saved. A sentence has at most 600 characters, a list at most 60 sentences.

Placeholders stand in braces and are written in the language of the template:

| Meaning | `de-CH` | `fr-CH` | `it-CH` | `en` |
| :--- | :--- | :--- | :--- | :--- |
| First name | `{Vorname}` | `{Prénom}` | `{Nome}` | `{First name}` |
| Last name | `{Name}` | `{Nom}` | `{Cognome}` | `{Last name}` |
| Pronoun | `{sie/er}` | `{elle/il}` | `{lei/lui}` | `{she/he}` |
| First day at the school | `{Eintrittsdatum}` | `{Date d'entrée}` | `{Data d'entrata}` | `{Start date}` |
| Name of the school | `{Schule}` | `{École}` | `{Scuola}` | `{School}` |
| School year | `{Schuljahr}` | `{Année scolaire}` | `{Anno scolastico}` | `{School year}` |
| Form of address: *Frau*, *Herr* | `{Anrede}` | `{Civilité}` | `{Titolo}` | `{Title}` |
| Date of birth | `{Geburtsdatum}` | `{Date de naissance}` | `{Data di nascita}` | `{Date of birth}` |
| Month and year of the first day | `{Eintritt Monat Jahr}` | `{Mois d'entrée}` | `{Mese d'entrata}` | `{Start month}` |
| Only in opening sentences: the modules | `{Module}` | `{Modules}` | `{Moduli}` | `{Modules}` |
| Only in opening sentences: for how long | `{Dauer}` | `{Durée}` | `{Durata}` | `{Duration}` |

- **The student's form** (`REQ-CUST-GOV-046`): the sex of her master data (`students.sex`) takes the first part for `F` and the second for `M`. With the tick *Im Bericht Vorname statt sie/er* (`students.report_first_name`), and as long as no sex is entered, the first name stands for the pronoun and the form of address is left out with the space after it. Nothing is ever derived from the name, and the tick does not touch the sex of the statistics. The tick is seen and set only by the office (person page) and the child's coach (in the report, *Angaben zu Julia*); no other reader, team member or list learns of it, and the audit trail says that it changed, not to what.
- **Other words that agree:** three parts, `{ihre/seine/die}`: for *sie*, for *er*, for the first name. This is how French and Italian participles and possessives work: `{encouragée/encouragé/encouragé·e}`, `{l'abbiamo incoraggiata/l'abbiamo incoraggiato/abbiamo incoraggiato Nome}`, `{her/his/their}`. In the third part the word of the first-name placeholder stands for the first name: `{qu'elle/qu'il/que Prénom}`; it stands alone and without braces, so `{ihre/seine/Vornames}` and `{ihre/seine/{Vorname}}` are refused next to the line. Every sentence and standard text shows its example for a girl, a boy and with the first name, and so does the preview of the template. Two parts that are not the pronoun are refused next to the line (*"Es fehlt die dritte Form, wenn der Vorname steht: {ihre/seine/…}"*), so words that agree can be filled in for every child.
- **A missing fact** is never guessed. The date of birth can be missing, and so can the first day at the school: only the field *Eintritt in die Schule* counts, and no day of an enrolment ever stands in for it, because an enrolment says only since when Schulkern knows her. `students.csv` can bring the days, so the office need not type them. The text that needs a missing fact is open for the coach (*Geburtsdatum fehlt*, *Eintritt prüfen*, each with the link to the person page) and not printed until the date is there or somebody edits the text. The overview counts these children like those without a sex (*"Bei 1 Kind fehlt das Geschlecht, bei 2 der Eintritt."*).
- **Capital letter:** a placeholder at the beginning of a text or after `.`, `!` or `?` begins with a capital letter.
- An unknown name in braces is refused next to the line with the nearest known one (*"{Vornahme} gibt es nicht. Meinst du {Vorname}?"*).
- Placeholders are filled in on the server when a text is read. As soon as somebody edits a text of one child, the words are stored as they stood, so a later change of the student's name or form does not touch it; the coach then reads once at the top of the report which edited texts to check (*"Name oder Form hat geändert. 3 Texte wurden von Hand bearbeitet, bitte prüfen."*).
- **Suggested sentence:** the school can set for a sentence when it is suggested: the child attended *ein Modul einer anderen Stufe*, or *ein Modul ab Klassenstufe n*, or either (§3, `other_level`, `from_grade`). The second looks at the module, not at the child: with *ab 8 · 6. Klasse* a child of the 6. Klasse in a module of the 6. Klasse gets it as well as a younger one. The field then shows the sentence as *Vorschlag* with the module that led to it and *Übernehmen*. A suggestion is not in the report until somebody takes it.

## 3. Texts from Modules and Offerings

`learning` never imports `epochs`. Core declares `people.OfferingTexts`; `epochs/evaluation` implements it, and the default while `epochs` is off gives nothing.

```go
// OfferingTexts gives the year report what the students attended in a school year and what was written about it.
type OfferingTexts interface {
	// OfYear reads for many students at once their modules of the year, in the order of their first epoch.
	OfYear(ctx context.Context, db Querier, now time.Time, yearID string, students []string) (map[string][]AttendedModule, error)
	// TaughtIn are the modules a person teaches in the school year.
	TaughtIn(ctx context.Context, db Querier, yearID, userID string) (map[string]bool, error)
	// SavePersonal writes the year summary of an offering, SaveGeneral the general description of the year; both check only the
	// version (ErrTextStale), the caller has checked who may write. An empty text takes it back to the draft.
	SavePersonal(ctx context.Context, tx pgx.Tx, now time.Time, by, studentID, moduleID, yearID, text string, version int64) (int64, error)
	SaveGeneral(ctx context.Context, tx pgx.Tx, now time.Time, by, moduleID, yearID, text string, version int64) (int64, error)
	// Overview is the table of the yearly evaluation in the words of a language; nil on a level without completion sheets.
	Overview(ctx context.Context, db Querier, now time.Time, lang i18n.Locale, studentID, yearID string) (*YearOverview, error)
}
```

An `AttendedModule` holds: module ID, title, subject, the numbers of the epochs attended and of the year's epochs, the teachers (user IDs), `self`, `other_level`, `from_grade`, `counts`, how its texts come (`SHEET` or `SUMMARY`, from the level's evaluation in the epoch), the general description, the personal text with its versions, and the epoch sentences as material.

- **Attended** means a `CONFIRMED` enrolment, not a trial, in an epoch that has begun. A withdrawn or removed enrolment, and *Lernzeit* are not listed; self modules only in `SELF_MODULES`. A module that does not count (*zählt nicht*) stands in no `MODULES` block, and in `OFFERINGS` only when it has a text.
- **Other level** (`other_level`): an offering of a grid of another level than the student had in that epoch. **From a grade** (`from_grade`): the grade at which the module's grade rule begins, none without such a rule. No level is named anywhere.
- A module stands in the first block of the template it fits: a block for its subject goes before *Jedes Fach mit Modulen*, and `OFFERINGS` takes what no `MODULES` block took. With *Jedes Fach* the fields come in the order of the school's subjects, a module without a subject under *Weitere Module*.
- **Opening sentence** (one function for `MODULES`, `OFFERINGS` and `SELF_MODULES`): computed from the block's setting, one sentence for one module and one for several. `{Dauer}` reads *in der 2. Epoche*, *während zwei Epochen* or, when she attended it in every epoch of the year, *während des ganzen Schuljahrs*. `{Module}` in the sentence for several modules lists them with their epochs: *«Bruchrechnen» in der 1. und 2. Epoche und «Prozentrechnen» in der 3. Epoche*. Numbers up to twelve are words. **Refreshed at every read:** a new enrolment, a withdrawal or an epoch that begins changes it at once, until somebody edits it. An edited one stays; the field shows the new suggestion with *Übernehmen*.
- **Personal text of an offering:** one text per student, module and school year, wherever it is written. While nobody wrote or confirmed it, the field holds a **draft** put together from the texts of the epochs, in their order; it changes with them. *Passt so* confirms it, typing replaces it. A draft is open (*Entwurf prüfen*) and is printed when the coach finishes the report without the confirmation, because she has read it there; the finish names it with its author (§6).

| Evaluation of the level (`REQ-CUST-ACAD-051`) | Personal text in the report | Who changes it |
| :--- | :--- | :--- |
| *Rückmeldung*, with or without *im Jahresbericht* | The year summary (`REQ-CUST-ACAD-052`): the one row in `epochs`, written in the report or under *Noch offen*. Once a template takes the text over there is no second editor: *Jahreszusammenfassung* in the tab *Rückmeldung* and in *Coachees* shows the text and leads to its field (*Im Bericht schreiben*). The draft is made of the personal sentences of the epochs. A child whose template has `OFFERINGS` or `RUNNING_TEXT` has year summaries, whichever of the two is set: the template decides what becomes of them | Whoever may write the field; when another person changes it, its last writer is told |
| *Abschlussblatt* | The comments of the completion sheets. The family knows them, so in `OFFERINGS` they are not a draft and never open | The teacher on the sheet; in the report the text is adapted for this report only |

- **Text of a `MODULES` field:** one text per subject and student, a field of the report. All teachers of the listed modules write in it. When she leaves the last of these modules, a written text stays, without an opening sentence. Its draft is made of the texts of these modules (the year summaries, else the sentences of the epochs, or the comments of the sheets).
- **How long a text may be:** every part of a report holds at most **4000 characters**, whatever its kind (an edited sentence, standard text or opening sentence, the text of a subject, the general description, the personal text of an offering), a running text up to the 12000 the school allows. For a `FREE_TEXT`, `SELF_MODULES` or `RUNNING_TEXT` block the school sets a smaller limit. 4000 hold the longest draft of an offering (400 characters in each epoch). A draft is **never cut**: when the texts of several modules together are longer, the field shows all of it with *Zu lang: 4210 von 4000 Zeichen*, *Passt so* is refused next to it, and it stays open until somebody shortens it; a coach who finishes anyway prints it whole. A typed text over the limit is not saved and stays in the field. When the school lowers a limit, longer saved texts stay and only the next save must keep it.
- **`SELF_MODULES`:** the opening sentence is a suggestion the coach takes, changes or leaves out; the free text is hers, *freiwillig*. Without a self module there is only the text.
- **General description** (`OFFERINGS`): one text per module and school year for all children. It begins as the general part of the feedback of the latest epoch that has one, which a teacher wrote for families' eyes already, so it is open only while there is none at all; a teacher of the module writes it once under *Noch offen*; adapted for one child it is a text of her report.
- A feedback reaches a family only as part of a finished report that is visible to them (§6), never by itself. The tab *Rückmeldung* says so under its fields: *"Die Familie liest das nicht. Am Jahresende ist es der Entwurf für den Jahresbericht."*
- **`epochs` switched off:** the editor offers the sentence, the standard text, the free text and the running text (without feedback beside it), no enclosure. The other blocks of a template stay stored, marked *Ruht, solange «Module» ausgeschaltet ist*; they are in no report and open for nobody.
- For the link of the tab *Rückmeldung* `epochs` asks a second core interface, `people.YearReportFields` (`TakesOver(db, year, students)`: for each student the modules whose summary has its own field in her report), implemented by `learning`, default: nobody. These are the modules among her offerings; the summary of a module that stands in the text of a subject is only the draft of that text and is written in the tab as before. `SaveYearSummary` then answers `FAILED_PRECONDITION` `in_year_report`.
- An open report follows the live events of `epochs` (a plan, a feedback, a summary or a completion sheet changed; IDs only, to every teacher and the office) in the browser and reads itself again; `learning` needs no event of its own for them.

### 3a. The Enclosure *Modulübersicht*

The table of the yearly evaluation (`REQ-CUST-ACAD-019`, the *Jahresauswertung*), not a second one: `epochs` computes it for `Overview` as finished rows (`reports.Overview`), and `pdf.StatusRow` draws the lines of both. By epoch: module, subject and its WS in one of the four columns *abgeschlossen*, *mit Upgrade*, *besucht*, *nicht abgeschlossen*, the percentage of WS completed per epoch and for the year; always without modules that do not count, whatever the setting of the level for its own reports says. It is the last part of the PDF, on its own page, and of the family's page; on the writing page it stands closed at the end. The finished version keeps its own copy. On a level without completion sheets there is no such table: the editor says so at the setting, and nothing is enclosed.

## 4. Report of One Child

A report begins with its first saved field; before that it is computed from the template. One per student and school year.

- **Fields:** a field is a block, for module texts with the module and the part (`OPENING`, `GENERAL`, `PERSONAL`). It is *Automatisch* (nobody edited it), *Offen*, *Geschrieben* or *Weggelassen*. *Weglassen* takes a block, a sentence or one offering out of this report, and *Wieder aufnehmen* brings it back. An edited automatic text carries *Angepasst* and *Zurück zum Standardtext*.
- **Open** are: a `SENTENCE` without a choice, a `FREE_TEXT` that is not *freiwillig*, and the text of a `MODULES` block and of each offering (§3), each until it is written, confirmed or left out. When nobody responsible has an active account, the coach is responsible; without a coach the school admin.
- **Saved as typed**, field by field, when typing pauses or the field is left. Each save sends the version it was opened with. When somebody else saved meanwhile, nothing is overwritten (`ABORTED` `stale`): the typed text stays, the saved one stands below it with its writer, and *Gespeicherten Text übernehmen* or *Meinen Text speichern* decides. A live event changes only fields nobody is typing in; it never resets a form (the draft is bound to the report's ID, the field and the version).
- Filled placeholders are marked in the field, so the writer sees what Schulkern put in.
- **A student changes the level or site** after the report began: it keeps its template. The coach reads it at the top and may click *Vorlage wechseln*; the fields of the other template come, texts that have no place there stay listed under *Nicht im Bericht* until the report is finished, and changing back brings them back.
- **She leaves during the year:** her report asks nobody for anything; the coach of her last day can still write and finish it under *Ausgetreten*.
- **After the school year** a report can still be written and finished by the coach of the year's last day and the school admin. A new coach reads the finished ones: the list of the reports has the school years, and in each of them every teacher finds the finished reports, care staff those of the templates whose team they are in.

- **Extra field for one child:** *Feld hinzufügen* at the end of a section adds a field with a title to this report only, for the coach or a teacher she names, who then finds it under *Noch offen*. Whoever may write the whole report adds, renames and removes it; removing one with text asks first.

### 4a. Running Text

One text in one field, saved and guarded like every other. Beside it (on a phone behind the two buttons *Vorschläge* and *Rückmeldungen*, which open over the text and close again where the cursor was):

- **Text suggestions** of the school: rows of the template with a title, a text with placeholders and a site or all sites (≤ 60, each ≤ 4000). *Einfügen* puts the text at the cursor with the placeholders filled in; from then on it is the coach's text, and a later change of the suggestion does not reach it. Suggestions belong to one school year; a copy for the next year brings them as drafts (§1).
- **Feedback of the offerings:** per offering the opening sentence, the general description and the year summary (or its draft) of its teachers. It is never put into the text by Schulkern. The coach ticks *Eingebaut* by hand; Schulkern does not guess it from the words. The number *2 von 3 eingebaut* stands at the text; when a feedback changes after the tick, the tick stays and reads *seither geändert*. A feedback without a tick is an open part of the coach, *Weglassen* closes it with a tick of its own (*Nicht verwendet*).

## 5. Stages

The template holds a timeline: *Offen ab* (the first day writers see the reports, by default the first day of the year's last epoch, without `epochs` 60 days before the year ends) and four stages, each with a name the school can change and a date. *Rückmeldungen* and *Gegenlesen* can be switched off.

| Stage | A report is in it while |
| :--- | :--- |
| `FEEDBACK` *Rückmeldungen* | a field is open whose responsible person is not the coach |
| `WRITING` *Verfassen* | only the coach's fields are open, or everything is written and not handed on |
| `READING` *Gegenlesen* | the coach clicked *Zum Gegenlesen geben*, until the reader clicks *Gegengelesen* |
| `FINISHED` *Fertig* | the coach finished it |

The timeline also has the day *Sichtbar für Familien ab* (§6). The first two stages follow from the fields and are never stored. A date that has passed marks the report *überfällig*; it blocks nothing. The reminder (days before the date, default 7, 0 for none) is one job per template and stage: it tells each person with something open in that stage how many there are and until when, names no child, and tells nobody else. A job on the day *Offen ab* tells the same people once that the reports are open. *Erinnern* of a coach at a missing field tells its responsible people, once a day per field (`year_report_reminders`).

**Reading pairs:** for each coach one reader. Choosing one sets the reverse pair as long as the other coach has none; three coaches can read in a ring. While a report is in `READING`, its reader reads it as a whole and corrects small mistakes directly (marked with her name like any change). For anything larger she writes a **note** (*Bemerkung*, ≤ 1000) at a section; the coach decides what to take over and ticks each one *Erledigt*. Notes are never in the report and are deleted when it is finished.

## 6. Finished

The coach (her deputy, the school admin) opens the preview, which is the PDF with *Entwurf* across it, and clicks *Fertigstellen*. The call sends the SHA-256 of the content she saw: when a text changed since, nothing is finished (`ABORTED` `stale`), and the page names who changed which field last, and asks for a new look at the preview. It also sends the day from which the family reads the report as the dialog named it; when the school moved that day meanwhile, the call is `stale` too, and it holds the template while it writes, so no version keeps a day that has moved. While the question stands the fields rest, and words that wait to be saved are saved first. The dialog names every empty field with who is responsible, every **draft nobody confirmed** with its author (*"Entwurf, nicht bestätigt: Deutsch (Petra Lang)"*) and a missing second reading; with any of them the coach goes on only with a reason (stored, audited, *Ausnahme* in the overview).

- **Version:** a finished report is a row of `year_report_versions` with a full copy of its own: every text with its heading, the title, the names of the child, the class, the coach and the school, the logo, the enclosure, the date, and the PDF with its `sha256`. A trigger refuses to change the content, to delete it and to empty the table. Nothing it was made from can change it any more. Only the retention job deletes a version, after the years of `ACADEMIC`.
- **Correction:** *Korrektur als neue Version* opens a draft with the texts of the last version, all as written text, so nothing automatic creeps in; a module's personal text is then a text of the report and no longer the year summary. Each text stands for itself then: no list to choose from, no count of parts, and the tick *Vorname statt sie/er* is not offered, because it changes no text any more. The versions of its fields go on, so words typed into the old version without a connection never replace a new text, and a name that changed since is checked as in a draft. What was empty when the report was finished with a reason is open again and asks for a reason again; what might stay empty still may. Only whoever writes the whole report writes in the correction (a person responsible for one field reads the finished text); the others read the version that stands, marked *Wird berichtigt*, without its PDF, so nobody hands it out any more. The family keeps reading the last version until the new one is finished, is told, and finds the earlier one marked *Frühere Version*. **Before the visible day** a correction takes version 1 back: from its first click on version 1 never becomes readable for the family, also when the day comes while the correction is open. Version 2 is then the first they see, with the first notice (*Der Jahresbericht … ist da*), and nothing says that there was another: the family counts only the versions it could read, on its pages and in the PDF, so theirs is version 1; the staff see their own count and, where it differs, that of the family.
- **Family:** the report on its own page and as PDF, from the day *Sichtbar für Familien ab* on, or at once when it is finished later or the timeline has no such day; earlier years below it. They are told on that day (a job at 07:00, which skips a report under correction: until the correction is finished the report counts as not finished) or when a later one is finished. Before that nothing tells them that a report exists. *Dokumente* shows one child at a time, taken from the links of the reader and not from the reports: a child without a report reads *Noch leer*, never the report of a sibling. Told is told: when the school admin enters a day that has come, or none, the server says how many reports and families that concerns instead of saving, and the timeline asks.
- **Printing:** the coach prints one report as a PDF. The secretary and the school admin print all finished reports of a site or class, never one under correction, as one PDF (*Alle fertigen drucken*), by class and name, each beginning on a front page for two-sided printing, also before the day families see them; the secretary sees finished reports for this, never a draft. This PDF is made by a background job, because a site can have a hundred reports: the page says *wird erstellt*, then offers it; it is rendered page by page into the blob store (at most 32 MB of memory, tested with 120 reports of four pages) and deleted after a day. The card and the file name say what was printed (school year, site, class, level); one that failed is marked also when its job ran out of time, and *Nochmals versuchen* repeats that same print.
- **PDF** (`internal/pdf`): A4 portrait; the header (§1), the sections, the enclosure on its own page; no section title stands alone at the foot of a page; footer with version, day, coach and page. Texts are in the language of the template, which the file names for a screen reader, with its title. Names stand with their own letters (`internal/pdf/letters.go`).

## 7. Privacy

A draft, a feedback and a note are read only by the people [PROFILES §3](../user-profiles/PROFILES.md) names; every call of a family for a draft answers `PERMISSION_DENIED`, and the documents list does not mention it. Someone who is responsible for one field without being in the team reads that field, the child's name and class, and nothing else of the report. Notices, emails, pushes, live events and logs carry IDs and counts, never a text, a stage of a named child in an email, or a reason. A report names no address, day, time or room, so it tells a person with a pickup restriction nothing about where the child is (`REQ-CUST-SAFE-012`); her right to the report follows her flags alone, and when the school admin takes them away, the pages and the PDFs of every year answer `PERMISSION_DENIED` at once. Retention `ACADEMIC`.

## 8. Starting Templates

Three shapes, data of the program in neutral words, copied into the school's own template when one is chosen, in the language the school picks. The school changes everything in it.

**Fliesstext:** one `RUNNING_TEXT` block of the coach with the feedback of the offerings beside it, and no section title. It begins without text suggestions.

**Nach Fächern:** the introduction (`STANDARD_TEXT`), *Das Schuljahr im Überblick* (`FREE_TEXT`, up to 4000, coach), *Rückmeldungen aus den Fächern* (`MODULES`, *Jedes Fach mit Modulen*), *Selbstmodule und Projekte* (`SELF_MODULES`, coach), and *Modulübersicht beilegen* switched on. Section titles in the other languages: *L'année en bref*, *Retours des branches*, *Modules personnels et projets* · *L'anno in breve*, *Riscontri dalle materie*, *Moduli personali e progetti* · *The year at a glance*, *Feedback from the subjects*, *Self modules and projects*.

**Mit Satzlisten:** the sections and blocks below; *V* begins with the first name, *P* with the pronoun. The school adds its subjects as `MODULES` blocks and names the people of the blocks marked †.

| # | Section | Block | Kind | Responsible |
| :--- | :--- | :--- | :--- | :--- |
| 1 | – | Opening | `STANDARD_TEXT` | – |
| 2 | *Lernen und Arbeiten* | *Interesse* (V), *Ziele* (P), *Verstehen* (V), *Üben* (P), *Planen* (V) | `SENTENCE` | Coach |
| 3 | *Rückmeldungen aus den Modulen* | one per subject | `MODULES` | Teachers of the modules |
| 3 | | *Gruppencoaching* † | `FREE_TEXT` | Named people |
| 3 | | *Module einer anderen Stufe* | `MODULES`, other level | Teachers of the modules |
| 3 | | *Weitere Rückmeldungen* | `FREE_TEXT`, optional | Coach |
| 4 | *Besondere Wochen und Anlässe* | Text of the school | `STANDARD_TEXT`, empty | – |
| 5 | *Entwicklung im Schulalltag* | Text of the school | `STANDARD_TEXT` | – |
| 5 | | *Beobachtungen aus dem Schulalltag* † | `FREE_TEXT` | Named people |
| 6 | *Angebote* | Introduction | `STANDARD_TEXT` | – |
| 6 | | *Rückmeldungen aller Angebote* | `OFFERINGS` | Teachers of the modules |
| 7 | *Zum Schluss* | Closing sentence | `STANDARD_TEXT` | – |
| 7 | | *Persönlicher Schlusssatz* | `FREE_TEXT`, optional | Coach |

Section titles in the other languages, 2 to 7: *Apprendre et travailler*, *Retours des modules*, *Semaines et événements particuliers*, *Évolution au quotidien*, *Offres*, *Pour conclure* · *Imparare e lavorare*, *Riscontri dai moduli*, *Settimane ed eventi speciali*, *Sviluppo nella vita scolastica*, *Offerte*, *In conclusione* · *Learning and working*, *Feedback from the modules*, *Special weeks and events*, *Development in daily school life*, *Offerings*, *In closing*.

| Text | `de-CH` | `fr-CH` | `it-CH` | `en` |
| :--- | :--- | :--- | :--- | :--- |
| Opening | {Vorname} {Name} kam am {Eintrittsdatum} an unsere Schule ({Schule}). | {Prénom} {Nom} fréquente notre école ({École}) depuis le {Date d'entrée}. | {Nome} {Cognome} frequenta la nostra scuola ({Scuola}) dal {Data d'entrata}. | {First name} {Last name} has been at our school ({School}) since {Start date}. |
| Introduction (*Nach Fächern*) | {Anrede} {Vorname} {Name} wurde am {Geburtsdatum} geboren und ist seit {Eintritt Monat Jahr} an unserer Schule. | {Civilité} {Prénom} {Nom}, {née/né/né·e} le {Date de naissance}, fréquente notre école depuis {Mois d'entrée}. | {Titolo} {Nome} {Cognome}, {nata/nato/nato·a} il {Data di nascita}, frequenta la nostra scuola da {Mese d'entrata}. | {Title} {First name} {Last name} was born on {Date of birth} and has been at our school since {Start month}. |
| Interest 1 | war an fast allen Themen sehr interessiert und arbeitete aus eigenem Antrieb. | a montré un grand intérêt pour presque tous les thèmes et a travaillé de sa propre initiative. | ha mostrato grande interesse per quasi tutti i temi e ha lavorato di propria iniziativa. | was very interested in almost all topics and worked without being asked. |
| Interest 2 | war an vielen Themen interessiert und arbeitete gerne mit. | a montré de l'intérêt pour beaucoup de thèmes et a participé volontiers. | ha mostrato interesse per molti temi e ha partecipato volentieri. | was interested in many topics and joined in gladly. |
| Interest 3 | war an einzelnen Themen interessiert und arbeitete mit, wenn wir {sie/ihn/Vorname} dazu ermunterten. | a montré de l'intérêt pour certains thèmes et a participé après avoir été {encouragée/encouragé/encouragé·e}. | ha mostrato interesse per alcuni temi e ha partecipato quando {l'abbiamo incoraggiata/l'abbiamo incoraggiato/abbiamo incoraggiato Nome}. | was interested in some topics and joined in when we encouraged {her/him/them}. |
| Goals 1 | setzte sich eigene Ziele und erreichte sie meistens ohne Hilfe. | a choisi ses propres objectifs et les a atteints le plus souvent sans aide. | ha scelto i propri obiettivi e li ha raggiunti quasi sempre senza aiuto. | set {her/his/their} own goals and mostly reached them without help. |
| Goals 2 | setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran. | a choisi des objectifs avec nous et y a travaillé de manière autonome. | ha scelto gli obiettivi insieme a noi e ci ha lavorato in modo autonomo. | set goals together with us and worked on them independently. |
| Goals 3 | brauchte beim Setzen und beim Erreichen der Ziele unsere Begleitung. | a eu besoin de notre accompagnement pour choisir et atteindre ses objectifs. | ha avuto bisogno del nostro sostegno per scegliere e raggiungere gli obiettivi. | needed our support to set and to reach goals. |
| Understanding 1 | verstand Neues schnell und konnte es anderen erklären. | a vite compris les nouveautés et a su les expliquer aux autres. | ha capito in fretta le cose nuove e ha saputo spiegarle agli altri. | understood new things quickly and could explain them to others. |
| Understanding 2 | verstand Neues gut, wenn genug Zeit zum Üben blieb. | a bien compris les nouveautés quand il restait assez de temps pour pratiquer. | ha capito bene le cose nuove quando c'era abbastanza tempo per esercitarsi. | understood new things well when there was enough time to practise. |
| Understanding 3 | verstand Neues besser, wenn wir es Schritt für Schritt zusammen anschauten. | a mieux compris les nouveautés quand nous les avons regardées ensemble, pas à pas. | ha capito meglio le cose nuove quando le abbiamo guardate insieme, passo dopo passo. | understood new things better when we looked at them together, step by step. |
| Practice 1 | übte regelmässig und wählte dafür passendes Material. | a pratiqué régulièrement et a choisi un matériel adapté. | ha fatto esercizio regolarmente e ha scelto materiale adatto. | practised regularly and chose suitable material. |
| Practice 2 | übte am liebsten mit Spielen und zusammen mit anderen. | a aimé apprendre par le jeu et avec les autres. | ha imparato volentieri giocando e insieme agli altri. | liked best to practise with games and together with others. |
| Practice 3 | übte, wenn wir die Zeit dafür gemeinsam planten. | a pratiqué quand nous avons planifié ce temps ensemble. | ha fatto esercizio quando abbiamo pianificato insieme il tempo. | practised when we planned the time for it together. |
| Planning 1 | plante {ihre/seine/die} Woche selbst und hielt sich an den Plan. | a planifié sa semaine et a suivi son plan. | ha pianificato la settimana e ha seguito il piano. | planned {her/his/the} week alone and kept to the plan. |
| Planning 2 | plante {ihre/seine/die} Woche mit uns und passte den Plan unterwegs an. | a planifié sa semaine avec nous et a adapté le plan en cours de route. | ha pianificato la settimana con noi e ha adattato il piano strada facendo. | planned {her/his/the} week with us and adapted the plan along the way. |
| Planning 3 (suggested: module of another level) | besuchte auch Module einer anderen Stufe. | a aussi suivi des modules d'un autre niveau. | ha frequentato anche moduli di un altro livello. | also attended modules of another level. |
| Modules, one | {Vorname} war {Dauer} im Modul {Module}. | {Prénom} a suivi le module {Modules} {Durée}. | {Nome} ha seguito il modulo {Moduli} {Durata}. | {First name} attended the module {Modules} {Duration}. |
| Modules, several | {Vorname} war in diesen Modulen: {Module}. | {Prénom} a suivi ces modules : {Modules}. | {Nome} ha seguito questi moduli: {Moduli}. | {First name} attended these modules: {Modules}. |
| Self modules | {Vorname} arbeitete an eigenen Modulen: {Module}. | {Prénom} a travaillé à ses propres modules : {Modules}. | {Nome} ha lavorato a moduli propri: {Moduli}. | {First name} worked on modules of {her/his/their} own: {Modules}. |
| Daily school life | Auch neben den Modulen lernte {Vorname} viel: beim Spielen, beim Werken, draussen und im Zusammensein mit anderen Kindern. | {Prénom} a aussi beaucoup appris en dehors des modules : en jouant, en bricolant, dehors et au contact des autres enfants. | {Nome} ha imparato molto anche fuori dai moduli: giocando, costruendo, all'aperto e stando con gli altri. | {First name} also learned a lot outside the modules: playing, making things, outdoors and in the company of other children. |
| Offerings, introduction | Diese Angebote hat {Vorname} im Schuljahr {Schuljahr} gewählt: | Voici les offres que {Prénom} a choisies pendant l'année scolaire {Année scolaire} : | Queste sono le offerte che {Nome} ha scelto nell'anno scolastico {Anno scolastico}: | These are the offerings {First name} chose in the school year {School year}: |
| Offering | {Vorname} machte {Dauer} beim Angebot {Module} mit. | {Prénom} a participé à l'offre {Modules} {Durée}. | {Nome} ha partecipato all'offerta {Moduli} {Durata}. | {First name} took part in the offering {Modules} {Duration}. |
| Closing | Wir haben {Vorname} gerne durch dieses Schuljahr begleitet. | Nous avons eu plaisir à accompagner {Prénom} durant cette année scolaire. | Abbiamo accompagnato con piacere {Nome} in quest'anno scolastico. | We enjoyed accompanying {First name} through this school year. |
| Guide | Schreibe in der Vergangenheit, in ganzen Sätzen und so, dass das Kind den Bericht selbst lesen kann. Beschreibe, was du gesehen hast, statt zu werten. Keine Gesundheitsangaben und keine Namen anderer Kinder. | Écris au passé, en phrases complètes et de façon que l'enfant puisse lire le rapport. Décris ce que tu as vu au lieu de juger. Pas de données de santé ni de noms d'autres enfants. | Scrivi al passato, con frasi complete e in modo che l'alunno possa leggere il rapporto. Descrivi quello che hai visto invece di giudicare. Niente dati sulla salute e niente nomi di altri alunni. | Write in the past tense, in full sentences and so that the child can read the report. Describe what you saw instead of judging. No health details and no names of other children. |

`{Durée}` reads *durant la 2e époque*, *durant deux époques*, *durant toute l'année scolaire*; `{Durata}` *nella 2ª epoca*, *per due epoche*, *per tutto l'anno scolastico*; `{Duration}` *in the 2nd epoch*, *for two epochs*, *for the whole school year*: always the word the app uses for an epoch in that language. `{Civilité}` reads *Madame*, *Monsieur*; `{Titolo}` *Signora*, *Signor*; `{Title}` *Ms*, *Mr*.
