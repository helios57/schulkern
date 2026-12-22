# Schulkern API: Setting Up and Working With It

Every call of Schulkern is also a JSON call. A tool such as Claude Code acts **in the name of a person**, with exactly her rights of that moment and never more. This guide is for the person who sets it up and for the tool that reads it. The page `/api/docs`, the file `/api/v1/openapi.json` and `/llms.txt` are generated from the same source as the server (the comments of `proto/` and the rules of `authz`), so they are always current; this guide holds what no generator knows. Background and decisions: [ADR-29](../DECISIONS.md), [API-AND-MCP](../architecture/API-AND-MCP.md).

## 1. Set Up in Three Steps

1. **Create a key.** Sign in, open *Konto › API-Zugang* and choose *Schlüssel erstellen*. Give it a name (*Claude Datenübernahme*), the days until it expires (30 by default, at most 90), the mode and the roles it holds. Confirm with your second factor. The key (`skt_…`) is shown **once**: copy it now. Without a switched-on school setting (*Einstellungen › API-Zugang*, off by default, set by the school admin) the page says why you cannot create one.
   - *Nur lesen* can only read: every other call answers `403` `read_only_key`. Start with this mode.
   - *Lesen und ändern* does what you could do yourself by clicking.
2. **Read the documentation.** *Konto › API-Zugang › Dokumentation* (`/api/docs`) lists every call with its purpose, who may make it, the fields of the request and the answer, the errors and an example. A tool reads `/llms.txt` first (a short guide with one line per call) and `/api/v1/openapi.json` for the details; both need your session or your key.
3. **Make the first call.** Give the key to your tool, for example in Claude Code (a shell, with the address of your school):

   ```sh
   export SCHULKERN_URL=https://schule.example.ch
   export SCHULKERN_KEY=skt_…            # the key of step 1, never in a file of a repository
   curl -X POST -H "Authorization: Bearer $SCHULKERN_KEY" -H "Content-Type: application/json" \
     -d '{}' $SCHULKERN_URL/api/v1/schulkern.core.v1.SessionService/WhoAmI
   ```

   The two files are read with the key too, for example `curl -H "Authorization: Bearer $SCHULKERN_KEY" $SCHULKERN_URL/llms.txt`. Then tell Claude Code: *"Read `$SCHULKERN_URL/llms.txt` with the key in `$SCHULKERN_KEY` and tell me which calls you can make for me."* The answer shows the person's name and roles: that is who the tool acts as.

**Or connect Claude Code through MCP** (one command instead of step 3; the key stays in Claude Code's configuration, never in a file of a repository):

```sh
claude mcp add --transport http schulkern https://schule.example.ch/mcp --header "Authorization: Bearer skt_…"
```

Claude Code then has five tools: `whoami` (who the key acts as, the school year and the school's date), `find_methods` (the calls this key may make), `describe_method` (purpose, rights, errors, example and the JSON Schema of a call) `call` (the call itself, exactly as `POST /api/v1/…`, with an `idempotency_key` for a command, and `dry_run` to only check) and `import_file` (the roster files of the old system, section 7). This guide, its sections on errors and warnings and on importing people, the glossary and the personas are its resources (`schulkern://guide/start`, `schulkern://guide/warnings`, `schulkern://guide/import`, `schulkern://guide/glossary`, `schulkern://personas`). Ask it first: *"Call whoami and tell me who you act as."* On *Konto › API-Zugang* the key's last use then names the channel (*· MCP* or *· API*).

What a tool reads through a key goes to the provider of the tool, often abroad. Health data, payroll fields and actions that need a second factor never go through a key (section 4).

## 2. How to Work: Read, Dry Run, Write, Check

1. **Read first.** Call the calls marked *Nur lesen erlaubt* (`List…`, `Get…`) and look at what exists. Take every ID from an answer; never guess one.
2. **Dry run.** Where a call has a preview (for example `preview` in `EnrolStudents`), use it: it answers what would change and writes nothing. Set the header `Schulkern-Dry-Run: 1` (in MCP the argument `dry_run: true` of `call`) and the call is asked as a preview; `describe_method` says `dryRun: true` for the calls that have one, and any other call answers `400` `dry_run_unsupported` and changes nothing. A dry run counts as a read, so a *Nur lesen* key may make it. Where there is none, try on a copy of the data or with one record. Warnings (section 3) are the second dry run: they say what is unusual before it is done.
3. **Write.** Send the command with an `Idempotency-Key` (a new UUID per intended change; header or field `idempotency_key`). The same key never does a command twice, so a call that timed out can be repeated safely. A key that was already used returns the answer of the first call and changes nothing, even when the body differs: use a new key for every new change; with another method, a used key answers `400` `idempotency_key`. A command without a key is `400` `idempotency_key`.
4. **Check.** Read again and compare with what you meant to do. Every command made with a key is in the audit trail (*Protokoll*) as *über API: <name of the key>*, and the people concerned get their notices as if you had clicked.

The examples of the documentation are templates, not calls: for a command every ID, every switch and every free text is a placeholder in angle brackets (`<id from a List... answer>`, `<true or false: ask the person>`), what would change or remove data is left out, and copied as it stands the call is refused (`400` for a placeholder that is no UUID, `404` for an ID that a service looks up) and changes nothing. Replace each placeholder with a value you have read and checked; where a call saves a list or the flags of a guardian whole, read the current one first. Reads show examples that work as they stand.

## 3. Errors and Warnings

An error is JSON `{ "code", "reason", "message", "next_step", "fields" }`; the HTTP status follows the code of gRPC. `reason` is a plain key, optionally with a count (`plan_confirmed`, `grid_in_use:3`). A key that carries a field, a list or a name (`reason:first_name`, `room_in_use:A1`, `no_coach:<name>`) and a sentence of a service come in `message` with `reason` empty (and `fields` empty): read `message` then, and the description of the call lists the keys it can answer.

| Status | `code` | What it means and what to do |
| :---: | :--- | :--- |
| 400 | `INVALID_ARGUMENT` | A field is wrong. Where the reason is a plain key (`idempotency_key`, `body`), `reason` and `fields` name it; otherwise read `message`. Correct it and call again. |
| 401 | `UNAUTHENTICATED` | No key, an unknown, expired or revoked key, or a locked account (a locked account's keys are revoked for good: ask the school admin to unlock the account, then create a new key). |
| 403 | `PERMISSION_DENIED` | `permission_denied`: the person may not do this. `api_disabled`: the school's setting does not allow her roles. `browser_only`: this action stays in the browser. `read_only_key`: the key only reads. |
| 404 | `NOT_FOUND` | No such ID, or the person may not see it; `no_such_method`: the path names no method. |
| 501 | `UNIMPLEMENTED` | The method belongs to a feature that is switched off on this installation. |
| 409 | `ALREADY_EXISTS`, `ABORTED` | It exists already, or another change came first: read again. |
| 412 | `FAILED_PRECONDITION` | A rule stops it, for example `plan_confirmed`, or `step_up_required`: do this in the browser, where Schulkern asks for the code (`next_step` says so). |
| 408 | `DEADLINE_EXCEEDED` | `body_timeout`: the body came too slowly (the whole call has 30 seconds). Send it again. |
| 413 | `RESOURCE_EXHAUSTED` | The body is over 512 KiB. |
| 429 | `RESOURCE_EXHAUSTED` | `rate_limited` (wait `retry_after` seconds, also in the header `Retry-After`) or `busy` (too many calls at once). |

**Warnings are no errors.** A response can hold `warnings[]` (for example `CLASH`, `RULE_GRADE`, `CAPACITY`): each says what is unusual, as in the browser (ADR-23). What a call did with a warning is in its description: some calls save the change as `PENDING`, some change nothing until the warning is overridden. Where the request has `override_reason`, staff who own the rule repeat the same call with a reason in words (it is stored and shown). Where it has `send_request`, anyone else repeats the call with it, which only sends a request to the owner of the rule and changes nothing yet. Read the warning to the person before you override it. Never override to make a script "pass".

## 4. What Never Goes Through a Key

- The keys themselves, the live stream (`EventService/Subscribe`), the answer to an anonymous survey (`SurveyService/AnswerSurvey`) and the file of its results (`SurveyService/ExportSurveyResults`, a stream), the own sign-in methods, sessions and appearance, feedback of the test build, the school's API and sign-in settings: `403` `browser_only`.
- Signing sessions out (`EndSession`, `EndAllSessions`), removing a passkey (`RemovePasskey`), a staff member's recovery (`OpenStaffRecovery`, `ApproveStaffRecovery`, `DeclineStaffRecovery`, `WithdrawStaffRecovery`) and creating keys: `403` `browser_only`.
- Actions that need a second factor (`SetRoles`, `CreateStaff` with roles, `ApplyRoster`): `412` `step_up_required`. The calls are marked *Step-up: nur im Browser* in the documentation.
- Health data and the sealed fields of payroll never leave the school through a key; a student's AHV number is left out of every answer to a key.

A key stops at once when it expires, is revoked, the account is locked, the person signs every session out, or the school switches the API off or narrows it to the staff.

## 5. Limits

20 calls a second per key (a burst of 40), at most 4 calls of one key at once, a body of at most 512 KiB (`413`), 30 seconds for one call. A person holds at most 10 valid keys and creates at most 10 a day. Over a limit the answer is `429` with `retry_after`; wait, do not retry at once.

## 6. A Worked Example

The *Spiel-Schule* has a student, *Mia Beispiel*, who joins the *3./4. Klasse*. Karin Tobler (school admin) has the key *Claude Datenübernahme* in *Lesen und ändern* mode.

1. **Read:** the class (a call that only reads, so a *Nur lesen* key works for this step).

   ```sh
   curl -X POST -H "Authorization: Bearer $SCHULKERN_KEY" -H "Content-Type: application/json" -d '{}' \
     $SCHULKERN_URL/api/v1/schulkern.core.v1.MasterDataService/ListClasses
   ```

   The answer lists the classes with their `id`; take the `id` of *3./4. Klasse*.

2. **Write:** add the student, once.

   Make one new key for this change first (`KEY=$(uuidgen); echo "Idempotency-Key: $KEY"`) and keep it: **on a retry set `KEY` to the printed value, never run `uuidgen` again for the same change.** The curl examples of the documentation start with that line. On Windows use Git Bash (it has `uuidgen`), or in PowerShell `$KEY = [guid]::NewGuid().ToString()` and `"Idempotency-Key: $KEY"` with the body in double quotes; a tool such as Claude Code does this itself.

   ```sh
   curl -X POST -H "Authorization: Bearer $SCHULKERN_KEY" -H "Content-Type: application/json" \
     -H "Idempotency-Key: $KEY" \
     -d '{"firstName":"Mia","lastName":"Beispiel","locale":"de-CH","grade":5,"classId":"<the id of step 1>"}' \
     $SCHULKERN_URL/api/v1/schulkern.core.v1.MasterDataService/CreateStudent
   ```

   The answer holds the `id` of the new student. Sending the same request again with the same `Idempotency-Key` returns the same answer and adds nobody; a different body under the same key returns that first answer too and changes nothing, so a new change needs a new key.

3. **Check:** read her again (`ListPeople` with `{"kind":"PERSON_KIND_STUDENT","query":"Beispiel"}`) and look at *Personen* in the browser: one *Mia Beispiel*, in the right class. The audit trail says *über API: Claude Datenübernahme*.

A tool does the same through the OpenAPI file: it finds `CreateStudent`, reads its rights (*Sekretariat, Schulleitung*), builds the body from the schema and sends the call. The worked example of a data import with a dry run is section 7.

## 7. Importing People

The conversion of the old system's data into the two roster files happens outside Schulkern. A key helps with the takeover but never writes it: the tool checks the files with a dry run and reads the report, the person applies the run in the browser (applying creates staff with roles, which asks for her second factor), and the tool then corrects single cases through the normal calls and checks.

- **Files:** `students.csv` and `staff.csv`, UTF-8, the separator `;` or `,`, each at most 120 KiB. The header of `students.csv`: `external_id;first_name;last_name;birth_date;grade;class;student_email;guardian1_first_name;guardian1_last_name;guardian1_email;guardian2_first_name;guardian2_last_name;guardian2_email`; of `staff.csv`: `external_id;first_name;last_name;email;roles;class`. A row without a `grade` is a problem of its line, and only that row is left out.
- **Dry run:** MCP `import_file` with `kind: "roster"`, the two files as text and `dry_run: true`; over `/api/v1` `AdapterService/DryRunRoster` with the files as base64 in `studentsCsv` and `staffCsv`. Nothing of the school's people changes. The answer is the run's ID, the counts (new, changed, unchanged, errors, missing), the problems by file, line and column, and the link to *Personen-Import* with this run. A dry run replaces your earlier one (also with a key *Nur lesen*), so only the newest can be applied. Besides that it stores only the run itself, the job that removes its files after 24 hours and a row in the admin trail marked as a dry run (for a success, a refusal of the rights or a failed precondition; at most one a minute per person and channel).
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

## 8. For Those Who Maintain the API

Nothing here is written twice. A new RPC is in the API with its rights as soon as it is registered; its documentation is its comment in `proto/`. The gates fail on a service, RPC, message, field, enum, value or oneof without a comment (`buf lint`), on an RPC without a rule in `authz`, and on an RPC comment that names no error code unless the RPC is on `ci/apidocs-no-errors.txt`. `ci/gen.sh` regenerates `backend/internal/apidocs/` from the comments and `authz`; the generated-code gate fails when the committed files differ. Write a comment as the page shows it: what the call does, which errors it raises (`INVALID_ARGUMENT "name"`), which warnings it can answer.
