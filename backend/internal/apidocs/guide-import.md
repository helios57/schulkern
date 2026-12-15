The conversion of the old system's data into the two roster files happens outside Schulkern. A key helps with the takeover but never writes it: the tool checks the files with a dry run and reads the report, the person applies the run in the browser (applying creates staff with roles, which asks for her second factor), and the tool then corrects single cases through the normal calls and checks.

- **Files:** `students.csv` and `staff.csv`, UTF-8, the separator `;` or `,`, each at most 120 KiB. The header of `students.csv`: `external_id;first_name;last_name;birth_date;grade;class;student_email;guardian1_first_name;guardian1_last_name;guardian1_email;guardian2_first_name;guardian2_last_name;guardian2_email`; of `staff.csv`: `external_id;first_name;last_name;email;roles;class`. A row without a `grade` is a problem of its line, and only that row is left out.
- **Dry run:** MCP `import_file` with `kind: "roster"`, the two files as text and `dry_run: true`; over `/api/v1` `AdapterService/DryRunRoster` with the files as base64 in `studentsCsv` and `staffCsv`. Nothing of the school's people changes. The answer is the run's ID, the counts (new, changed, unchanged, errors, missing), the problems by file, line and column, and the link to *Personen-Import* with this run. A dry run replaces your earlier one; the files are removed after 24 hours.
- **Apply:** `import_file` with `dry_run: false` (or `AdapterService/ApplyRoster`) answers `step_up_required` with the same link: the person opens it, reads *Probelauf über API: <name of the key>*, continues with *Weiter zum Übernehmen* and *Jetzt übernehmen* and confirms the code. Nobody else is told: a sync informs no one personally.
- **Afterwards:** `AdapterService/GetSyncRun` answers the applied run and its report; `ListPeople` shows the new people; single cases are corrected through the normal calls (`UpdateStudent` and the others), each with an `Idempotency-Key`.

**Example "Datenübernahme"** at the *Spiel-Schule*: Karin Tobler (school admin) has the key *Claude Datenübernahme* (*Lesen und ändern*). The second export of the school's administration holds all students of the roster and two new ones, *Mia Beispiel* and *Noah Muster* in the *3./4. Klasse*, and one row without a grade.

1. **Make the files.** Add the two rows to `students.csv` (`S-2001;Mia;Beispiel;2015-03-02;5;3./4. Klasse;;Anna;Beispiel;anna.beispiel@example.ch;;;` and `S-2002;Noah;Muster;2014-09-30;6;3./4. Klasse;;Peter;Muster;peter.muster@example.ch;;;`); `staff.csv` stays as it is.
2. **Dry run.** Tell Claude Code: *"Check these two files with import_file as a dry run and tell me what would change."* Or by hand:

   ```sh
   curl -X POST -H "Authorization: Bearer $SCHULKERN_KEY" -H "Content-Type: application/json"      -d "{\"studentsCsv\":\"$(base64 -w0 students.csv)\",\"staffCsv\":\"$(base64 -w0 staff.csv)\"}"      $SCHULKERN_URL/api/v1/schulkern.core.v1.AdapterService/DryRunRoster
   ```

3. **Read the report.** The answer says 2 new, 0 changed and one problem with the line of the row without a grade and the column `grade`. Correct the file or leave the row out, and make a new dry run; a problem never blocks the other rows.
4. **Apply in the browser.** Open the link of the answer. The page shows the run with *Probelauf über API: Claude Datenübernahme*; click *Weiter zum Übernehmen* and *Jetzt übernehmen*, confirm the code of the second factor and read the report.
5. **Correct and check.** `ListPeople` with `{"kind":"PERSON_KIND_STUDENT","query":"Beispiel"}` finds *Mia Beispiel*; `GetSyncRun` with the run's ID answers the applied run. A wrong class of one student is corrected with `UpdateStudent` (a new `Idempotency-Key`), then read again.
