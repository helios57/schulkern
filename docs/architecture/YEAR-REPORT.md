# Year Report (*Jahresbericht*, feature `learning`)

How the year report works: the template of the school, the fields of one child, the texts that come from `epochs`, the stages, the versions and the starting templates. Requirements: `REQ-CUST-ACAD-069`–`REQ-CUST-ACAD-078`, `REQ-CUST-ACAD-101`, `REQ-CUST-ACAD-102`, `REQ-CUST-GOV-046`. Rights and notices: [PROFILES §3](../user-profiles/PROFILES.md). Tables: [DATA-MODEL §3](DATA-MODEL.md) *Year Report*. Why: [ADR-27](../DECISIONS.md) *Year report as a template*. Not to be confused with the *Jahresauswertung* of the epochs (`REQ-CUST-ACAD-019`).

**One rule above all:** nothing about a school, level, site or stage is code. A level that reports in chosen sentences, one that reports by subject and one that reports in a single running text differ only in their template: there is one kind of report, one page to write it, one way to finish it.

## 1. Template

A template belongs to one school year and to a **scope**: a level or *Alle Stufen*, and a site or *Alle Standorte*. One template per year and scope. A student's template is the most specific one of her level and site (the site of her class): level and site, then level, then site, then all. Without a template there is no year report for her, and nobody is asked for anything.

- **Origin:** a new template starts from one of the three starting templates (§8), or from any template of this or an earlier year, which is copied with all its lists, texts, suggestions, writers and pairs. The days of the timeline and the date of the reports come along, moved by whole weeks to the same weekday of the new school year (`dates.Moved` of core, the rule of the dates of the school year; a month alone moves by the years); what was taken out is not copied; people who left come along and are marked, and the copy keeps the language. Every standard text of a copy carries the mark *Aus 2026/27, bitte prüfen* and stays out of the reports, where it reads *Noch leer*, until the school admin saves or confirms it (*Passt so*); a text suggestion of a copy is a draft that no coach sees until then.
- **Title:** the name of the report (*Jahresbericht* by default; a school may call one *Ausbildungsbericht*). The **header** is the same in every report and no block: logo and name of the school, the title with the child's name (*Jahresbericht Julia Widmer*), *Schuljahr 2026/27*. The level is not named.
- **End** (*Schluss des Berichts*, `REQ-CUST-ACAD-101`): `signed_by` says who signs, `NOBODY` (the default), `LEADERSHIP` or `COACH`, with `sign_line` (≤ 120) above the signature. The date of the reports (`dated_on`, a day or only its month) stands in the timeline. With a signer the report ends with *Spielhausen, Juli 2027* (the site of the child and the date), the line, the picture and the name. Who that is answers core `letters` (`Leadership`: whom the settings of the letters name for the site; `Person`: the coach), and nobody is put in the place of one who is missing (§6).
- **Enclosure:** *Beilage zum Bericht* is *Keine*, *Nur die Modulübersicht* or *Die ganze Jahresauswertung* (§3a).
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
- **Changes after reports have begun** apply at once: an automatic text that nobody edited shows the new text, a chosen sentence that nobody edited follows its correction. What somebody wrote stays. Which modules a `MODULES` block takes cannot change while a report that is not finished holds a text of it (`has_text:<n>`), because the text would stand under another subject and before its teachers: the block is removed and a new one added. A block, a sentence or a section without blocks that is removed is archived, not deleted: the editor first says in how many reports a block holds text, a chosen sentence stays, and *Wiederherstellen* brings it back with its texts, at the end of its list; an archived section comes back before its blocks. A whole template can be deleted while no report was begun with it, also one of an earlier year; otherwise the page says how many reports hold it. A finished report never changes.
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
- **Other words that agree:** three parts, `{ihre/seine/die}`: for *sie*, for *er*, for the first name. This is how French and Italian participles and possessives work: `{encouragée/encouragé/encouragé·e}`, `{l'abbiamo incoraggiata/l'abbiamo incoraggiato/abbiamo incoraggiato Nome}`, `{her/his/their}`. In the third part the word of the first-name placeholder stands for the first name: `{qu'elle/qu'il/que Prénom}`; it stands alone and without braces, so `{ihre/seine/Vornames}` and `{ihre/seine/{Vorname}}` are refused next to the line. Every sentence and standard text shows its example for a girl, a boy and with the first name, and so does the preview of the template. Two parts that are not the pronoun are refused next to the line (*"Es fehlt die dritte Form, wenn der Vorname steht: {ihre/seine/…}"*), so words that agree can be filled in for every child. The words a school needs most stand ready as buttons in the language of the template (`readyForms`).
- **A missing fact** is never guessed. The date of birth can be missing, and so can the first day at the school: only the field *Eintritt in die Schule* counts, and no day of an enrolment ever stands in for it, because an enrolment says only since when Schulkern knows her. `students.csv` can bring the days, so the office need not type them. The text that needs a missing fact is open for the coach (*Geburtsdatum fehlt*, *Eintritt prüfen*, each with the link to the person page) and not printed until the date is there or somebody edits the text. The overview counts these children like those without a sex (*"Bei 1 Kind fehlt das Geschlecht, bei 2 der Eintritt."*).
- **Capital letter:** a placeholder at the beginning of a text or after `.`, `!` or `?` begins with a capital letter.
- An unknown name in braces is refused next to the line with the nearest known one (*"{Vornahme} gibt es nicht. Meinst du {Vorname}?"*).
- Placeholders are filled in on the server when a text is read. As soon as somebody edits a text of one child, the words are stored as they stood, so a later change of the student's name or form does not touch it; the coach then reads once at the top of the report which edited texts to check (*"Name oder Form hat geändert. 3 Texte wurden von Hand bearbeitet, bitte prüfen."*).
- **Suggested sentence:** the school can set for a sentence when it is suggested: the child attended *ein Modul einer anderen Stufe*, or *ein Modul ab Klassenstufe n*, or either (§3, `other_level`, `from_grade`). The second looks at the module, not at the child: with *ab 8 · 6. Klasse* a child of the 6. Klasse in a module of the 6. Klasse gets it as well as a younger one. The field then shows the sentence as *Vorschlag* with the module that led to it and *Übernehmen*. A suggestion is not in the report until somebody takes it.

## 3. Texts from Modules and Offerings

`learning` never imports `epochs`. Core declares `people.OfferingTexts`; `epochs/evaluation` implements it, and the default while `epochs` is off gives nothing.

`OfYear` reads for many students at once their modules of the year, `TaughtIn` the modules a person teaches in it; `SavePersonal` and `SaveGeneral` write the year summary of an offering and the general description of the year, check only the version (`ErrTextStale`) and take an empty text back to the draft: the caller has checked who may write; `Overview` is the table of §3a, nothing on a level without completion sheets.

- **Attended** means a `CONFIRMED` enrolment, not a trial, in an epoch that has begun. A withdrawn or removed enrolment, and *Blockzeit* are not listed; self modules only in `SELF_MODULES`. A module that does not count (*zählt nicht*) stands in no `MODULES` block, and in `OFFERINGS` only when it has a text.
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

The table of the yearly evaluation (`REQ-CUST-ACAD-019`, the *Jahresauswertung*), not a second one: `epochs` computes it for `Overview` as finished rows (`reports.Overview`), and `pdf.StatusRow` draws the lines of both. By epoch: module, subject and its WS in one of the four columns *abgeschlossen*, *mit Upgrade*, *besucht*, *nicht abgeschlossen*, the percentage of WS completed per epoch and for the year; always without modules that do not count, whatever the setting of the level for its own reports says. With the table goes the explanation of the school (`REQ-CUST-ACAD-102`) in its frame (`pdf.TextBox`, on the pages `core/formatted-box`); the words of the program are read in the language of the template. *Die ganze Jahresauswertung* adds before it the figures, the epochs and the sums by subject, drawn by the same code as the PDF of the evaluation (`pdf/evaluation.go`); check marks, comments and open modules of the evaluation are not in it. It is the last part of the PDF, on its own page, and of the family's page; on the writing page it stands closed at the end. The finished version keeps its own copy of all of it, and a correction takes it over from the version it corrects. On a level without completion sheets there is no such table: the editor says so at the setting, and nothing is enclosed.

## 4. Report of One Child

A report begins with its first saved field; before that it is computed from the template. One per student and school year.

- **Fields:** a field is a block, for module texts with the module and the part (`OPENING`, `GENERAL`, `PERSONAL`). It is *Automatisch* (nobody edited it), *Offen*, *Geschrieben* or *Weggelassen*. *Weglassen* takes a block, a sentence or one offering out of this report, and *Wieder aufnehmen* brings it back. An edited automatic text carries *Angepasst* and *Zurück zum Standardtext*.
- **Open** are: a `SENTENCE` without a choice, a `FREE_TEXT` that is not *freiwillig*, and the text of a `MODULES` block and of each offering (§3), each until it is written, confirmed or left out. When nobody responsible has an active account and the role of a teacher (named people: teacher or care staff) on that day, the coach is responsible, also for the general description of an offering; without a coach the school admin. Nobody is responsible for a field about her own child.
- **Saved as typed**, field by field, when typing pauses or the field is left. Each save sends the version it was opened with. When somebody else saved meanwhile, nothing is overwritten (`ABORTED` `stale`): the typed text stays, the saved one stands below it with its writer, and *Gespeicherten Text übernehmen* or *Meinen Text speichern* decides. A live event changes only fields nobody is typing in; it never resets a form (the draft is bound to the report's ID, the field and the version).
- Filled placeholders are marked in the field, so the writer sees what Schulkern put in.
- **A student changes the level or site** after the report began: it keeps its template. A report nobody began follows her by itself. A template that a report follows cannot be deleted.
- **She leaves during the year:** her report asks nobody for anything; the coach of her last day can still write and finish it under *Ausgetreten*.
- **After the school year** a report can still be written and finished by the coach of the year's last day and the school admin; they then answer for every field, and *Noch offen* lists the unfinished reports of the school year before apart (*Aus 2026/27*). A new coach reads the finished ones: the list of the reports has the school years, and in each of them every teacher finds the finished reports, care staff those of the templates whose team they are in. The person page of a child links her finished reports for every teacher and the office.

- **Extra field for one child:** *Feld hinzufügen* at the end of a section adds a field with a title to this report only, for the coach or a teacher she names, who then finds it under *Noch offen*. Whoever may write the whole report adds, renames and removes it; removing one with text asks first.

### 4a. Running Text

One text in one field, saved and guarded like every other. Beside it (on a phone behind the two buttons *Vorschläge* and *Rückmeldungen*, which open over the text and close again where the cursor was):

- **Text suggestions** of the school: rows of the template with a title, a text with placeholders and a site or all sites (≤ 60, each ≤ 4000). *Einfügen* puts the text at the cursor with the placeholders filled in; from then on it is the coach's text, and a later change of the suggestion does not reach it. Suggestions belong to one school year; a copy for the next year brings them as drafts (§1).
- **Feedback of the offerings:** per offering the opening sentence, the general description and the year summary (or its draft) of its teachers. It is never put into the text by Schulkern. The coach ticks *Eingebaut* by hand; Schulkern does not guess it from the words. The number *2 von 3 eingebaut* stands at the text; when a feedback changes after the tick, the tick stays and reads *seither geändert*. A feedback without a tick is an open part of the coach, *Weglassen* closes it with a tick of its own (*Nicht verwendet*).

## 5. *Noch offen*, Stages and the Second Reading

**Noch offen** lists for each person the fields she is responsible for, by offering, subject or named block, with the child in place, until her report is finished; what is written stays there to be changed, and the number falls. Below it whoever answers for whole reports (the coach, her deputy, for a child without a coach who may write the school admin) finds each child with how much is done and what is missing, from whom and by when. The start page of everybody who writes (a teacher, care staff a template names, the school admin on *Übersicht*) has one line with the number and the first day. *Berichte* stands in the menu of every teacher, and of care staff only while a template of the school year names them (`WhoAmIResponse.year_reports`).

The template holds a timeline: *Offen ab* (the first day writers see the reports, by default the first day of the year's last epoch, without `epochs` 60 days before the year ends) and four stages, each with a name the school can change and a date. *Rückmeldungen* and *Gegenlesen* can be switched off.

| Stage | A report is in it while |
| :--- | :--- |
| `FEEDBACK` *Rückmeldungen* | a field is open whose responsible person is not the coach |
| `WRITING` *Verfassen* | only the coach's fields are open, or everything is written and not handed on |
| `READING` *Gegenlesen* | the coach clicked *Zum Gegenlesen geben*, until the reader clicks *Gegengelesen* |
| `FINISHED` *Fertig* | the coach finished it |

The timeline also has the day *Sichtbar für Familien ab* (§6). The first two stages follow from the fields and are never stored; without *Rückmeldungen* the open parts of others belong to *Verfassen*. A report that was read is back in *Verfassen*, due with the last stage. The days are checked in their order (*"«Verfassen» endet nicht vor «Rückmeldungen»"*). A date that has passed marks the report *überfällig*; it blocks nothing. The reminder (days before the date, default 7, 0 for none) is one job per template and stage at 07:00: it tells each person with something open in that stage how many there are and until when, names no child, and tells nobody else. A job on the day *Offen ab* tells the same people once that the reports are open. The jobs read the template when they run, so a moved day takes its notice along, and a notice that went out never goes out again, unless the school closes the reports again with a day *Offen ab* that lies ahead; no reminder goes out before the reports are open, it then comes on that day; a template made after its first day tells nobody that it is open.

**Reading pairs:** for each coach one reader, any active teacher. A template has a second reading once the stage is used and has a day or a pair; without one nobody is asked for it. Choosing one sets the reverse pair as long as the other coach has none; three coaches can read in a ring. While a report is in `READING`, its reader reads it as a whole and corrects small mistakes directly (marked with her name like any change). For anything larger she writes a **note** (*Bemerkung*, ≤ 1000) that names its section; the coach decides what to take over and ticks each one *Erledigt*. Notes are never in the report. When it is finished they stay beside it, to read only: for the coach, her deputy and the school admin, never for another teacher, the reader or the family, and they go with the report.

**The end of the reading:** *Gegengelesen* asks first and names who is told. The reader can take the report up again (*Weiter gegenlesen*, `ReopenYearReportReading`), and the coach is told, as long as nobody with the rights of the coach has changed it since `read_at` (`changed_since_read`, set by every save of such a person in the state `READ`) and it is not finished. One statement decides it under the lock of the report, so a change at the same moment comes before or after it, never beside it. What another teacher of the team changes does not close the way back.

| State | Reader | Coach | Notes |
| :--- | :--- | :--- | :--- |
| With the reader (`READING`) | writes, notes, ends it | writes | reader and coach read them |
| Read (`READ`) | reads her notes, goes on reading | writes, ticks, hands on again, finishes | coach ticks |
| Going on (`READING` again) | as in the first row | is told, writes | as before |
| Read, the coach changed something | reads her notes; the page says that the coach can hand it on again | as when read | coach ticks |
| Finished | reads what every teacher reads | reads the notes | read only |
| Under correction | as when finished | writes; no second reading | read only |

Another reader takes over what is being read, with its corrections and notes (she changes only her own), and is told; without a new one the report stays with the person who has it; a reader outside the team reads and writes only while the report is with her. A correction needs no second reading.

## 6. Finished

The coach (her deputy, the school admin) opens the preview, which is the PDF with *Entwurf* across it, and clicks *Fertigstellen*. The call sends the SHA-256 of the content she saw: when a text changed since, nothing is finished (`ABORTED` `stale`), and the page names who changed which field last, and asks for a new look at the preview. It also sends the day from which the family reads the report as the dialog named it; when the school moved that day meanwhile, the call is `stale` too, and it holds the template while it writes, so no version keeps a day that has moved. While the question stands the fields rest, and words that wait to be saved are saved first. The dialog names every empty field with who is responsible, every **draft nobody confirmed** with its author (*"Entwurf, nicht bestätigt: Deutsch (Petra Lang)"*) and a missing second reading, and at the end a missing date, a site without anybody who signs and a child without a coach; with any of them the coach goes on only with a reason (stored, audited, *Ausnahme* in the overview). Without a stored picture the dialog says that there is room to sign by hand; one that does not open stops the preview and the finishing (`unreadable:<name>`), and the page says whose it is and that she stores it again or removes it in her account.

- **Version:** a finished report is a row of `year_report_versions` with a full copy of its own: every text with its heading, the title, the names of the child, the class, the coach and the school, the logo, the enclosure, the end with its date, line and name, a copy of the signature of its own (sealed with `AAD = report_id ":" version`), the date, and the PDF with its `sha256`. A trigger refuses to change the content, to delete it and to empty the table. Nothing it was made from can change it any more. Only the retention job deletes a version, after the years of `ACADEMIC`.
- **Correction:** *Korrektur als neue Version* opens a draft with the texts of the last version, all as written text, so nothing automatic creeps in; a module's personal text is then a text of the report and no longer the year summary. Each text stands for itself then: no list to choose from, no count of parts, and the tick *Vorname statt sie/er* is not offered, because it changes no text any more. The versions of its fields go on, so words typed into the old version without a connection never replace a new text, and a name that changed since is checked as in a draft. What was empty when the report was finished with a reason is open again and asks for a reason again; what might stay empty still may. Only whoever writes the whole report writes in the correction (a person responsible for one field reads the finished text); the others read the version that stands, marked *Wird berichtigt*, without its PDF, so nobody hands it out any more. The family keeps reading the last version until the new one is finished, is told, and finds the earlier one marked *Frühere Version*. **Before the visible day** a correction takes version 1 back: from its first click on version 1 never becomes readable for the family, also when the day comes while the correction is open. Version 2 is then the first they see, with the first notice (*Der Jahresbericht … ist da*), and nothing says that there was another: the family counts only the versions it could read, on its pages and in the PDF, so theirs is version 1; the staff see their own count and, where it differs, that of the family.
- **Withdrawing the earlier version** (`REQ-CUST-ACAD-075`): the choice is `year_reports.withdraws_earlier`, made by whoever writes the correction and only while one is open; the finish sends what the dialog said, and another choice meanwhile is `stale`. In the transaction of the finish every version with a day for the family gets `withdrawn_at` and `withdrawn_by`, once and for good. `version.readable` is the one place that says whether the family reads a version, asked at every read: list, page, address, file, print and live event. A withdrawn version keeps its number, so no other one ever stands at its address.

  | State | The family reads | The coach | The school leadership |
  | :--- | :--- | :--- | :--- |
  | version 1 finished, its day has come | 1 | 1 | 1 |
  | correction open, nothing chosen or unchosen again | 1 | writes | 1 |
  | correction open, chosen | 1 | writes, unchooses | 1 |
  | version 2 finished, not chosen | 2, and 1 as *Frühere Version* | 2 | 2 |
  | version 2 finished, chosen | 2 alone | 2, and that 1 was withdrawn, by whom and when | 2, and 1 to read |
  | the same, the day of version 2 lies ahead | none until then, then 2 | as above | as above |
  | corrected again, not chosen | 3 and 2, never 1 | 3, and 1 as withdrawn | 3, and 1 to read |
  | corrected again, chosen | 3 alone | 3, and 1 and 2 as withdrawn | 3, and 1 and 2 to read |
  | corrected before the day of version 1 | the new one alone, with the first notice | as without a choice | as without a choice |
- **The end of a correction** follows from the version it corrects (`Reports.ends`), not from who leads the site, who coaches the child or what the template says by then:

  | The version it corrects | The end of the correction |
  | :--- | :--- |
  | without a signature: nobody signed, or finished before there were signatures | none either |
  | with a date and a signer, with a picture | the same, with the same picture |
  | with a date and a signer, without a picture (or its copy does not open) | the same date, line and name, with the picture that this person has stored since; without one, room by hand and the hint |
  | the date or the signer was missing (finished with a reason) | worked out anew |
- **Family:** the report on its own page and as PDF, from the day *Sichtbar für Familien ab* on, or at once when it is finished later or the timeline has no such day; earlier years below it. They are told on that day (a job at 07:00, which skips a report under correction: until the correction is finished the report counts as not finished) or when a later one is finished. Before that nothing tells them that a report exists. *Dokumente* shows one child at a time, taken from the links of the reader and not from the reports: a child without a report reads *Noch leer*, never the report of a sibling. Told is told: when the school admin enters a day that has come, or none, the server says how many reports and families that concerns instead of saving, and the timeline asks.
- **Printing:** the coach prints one report as a PDF. The secretary and the school admin print all finished reports of a site or class, never one under correction, as one PDF (*Alle fertigen drucken*), by class and name, each beginning on a front page for two-sided printing, also before the day families see them; the secretary sees finished reports for this, never a draft. This PDF is made by a background job, because a site can have a hundred reports: the page says *wird erstellt*, then offers it; it is rendered page by page into the blob store (at most 32 MB of memory, tested with 120 reports of four pages) and deleted after a day. A report whose copy of the signature does not open is not in it: the card names the child, and when none is left the print has failed. The card and the file name say what was printed (school year, site, class, level); one that failed is marked also when its job ran out of time, and *Nochmals versuchen* repeats that same print. The row keeps which versions the PDF holds (`holds`); one that holds a version withdrawn since is given out to nobody any more, the school leadership included, which reads the version on its page. `printOutdated` decides it at every read, of the list and of each part of the file, never a job; a PDF whose row does not say what it holds counts as holding every version of its school year. The card says that it is out of date and offers *Neu drucken*.
- **PDF** (`internal/pdf`): A4 portrait; the header (§1), the sections, the enclosure on its own page; no section title stands alone at the foot of a page; footer with version, day, coach and page. Texts are in the language of the template, which the file names for a screen reader, with its title. Names stand with their own letters (`internal/pdf/letters.go`).

## 7. Privacy

A draft, a feedback and a note are read only by the people [PROFILES §3](../user-profiles/PROFILES.md) names; staff, also the school admin, read about their own child only what they read as a guardian (`people.OwnChildren`), in the lists, the pages, the PDFs and *Alle fertigen drucken*; every call of a family for a draft answers `PERMISSION_DENIED`, and the documents list does not mention it. Someone who is responsible for one field without being in the team reads that field, the child's name and class, and nothing else of the report. Notices, emails, pushes, live events and logs carry IDs and counts, never a text, a stage of a named child in an email, or a reason. The right of a guardian to the report follows her flags alone, and when the school admin takes them away, the pages and the PDFs of every year answer `PERMISSION_DENIED` at once. Retention `ACADEMIC`.

## 8. Starting Templates

Three shapes, data of the program in neutral words, copied into the school's own template when one is chosen, in the language the school picks. The school changes everything in it.

**Fliesstext:** one `RUNNING_TEXT` block of the coach with the feedback of the offerings beside it, and no section title. It begins without text suggestions.

**Nach Fächern:** the introduction (`STANDARD_TEXT`), *Das Schuljahr im Überblick* (`FREE_TEXT`, up to 4000, coach), *Rückmeldungen aus den Fächern* (`MODULES`, *Jedes Fach mit Modulen*), *Selbstmodule und Projekte* (`SELF_MODULES`, coach), and *Modulübersicht beilegen* switched on.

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

The texts and the section titles in the four languages stand in `yearreport/starts.go` alone. What they keep to: the past tense, whole sentences a child can read herself, what was seen instead of a judgement, no health details and no names of other children (the *Wegleitung* says so to the writers); every sentence has its three forms where a word agrees; *Planning 3* is suggested for a module of another level.

`{Durée}` reads *durant la 2e époque*, *durant deux époques*, *durant toute l'année scolaire*; `{Durata}` *nella 2ª epoca*, *per due epoche*, *per tutto l'anno scolastico*; `{Duration}` *in the 2nd epoch*, *for two epochs*, *for the whole school year*: always the word the app uses for an epoch in that language. `{Civilité}` reads *Madame*, *Monsieur*; `{Titolo}` *Signora*, *Signor*; `{Title}` *Ms*, *Mr*.
