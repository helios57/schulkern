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

   Then tell Claude Code: *"Read `$SCHULKERN_URL/llms.txt` with the key in `$SCHULKERN_KEY` and tell me which calls you can make for me."* The answer shows the person's name and roles: that is who the tool acts as.

What a tool reads through a key goes to the provider of the tool, often abroad. Health data, payroll fields and actions that need a second factor never go through a key (section 4).

## 2. How to Work: Read, Dry Run, Write, Check

1. **Read first.** Call the calls marked *Nur lesen erlaubt* (`List…`, `Get…`) and look at what exists. Take every ID from an answer; never guess one.
2. **Dry run.** Where a call has a preview (for example `preview` in `EnrolStudents`), use it: it answers what would change and writes nothing. Where there is none, try on a copy of the data or with one record. Warnings (section 3) are the second dry run: they say what is unusual before it is done.
3. **Write.** Send the command with an `Idempotency-Key` (a new UUID per intended change; header or field `idempotency_key`). The same key never does a command twice, so a call that timed out can be repeated safely. A command without a key is `400` `idempotency_key`.
4. **Check.** Read again and compare with what you meant to do. Every command made with a key is in the audit trail (*Protokoll*) as *über API: <name of the key>*, and the people concerned get their notices as if you had clicked.

## 3. Errors and Warnings

An error is JSON `{ "code", "reason", "message", "next_step", "fields" }`; the HTTP status follows the code of gRPC.

| Status | `code` | What it means and what to do |
| :---: | :--- | :--- |
| 400 | `INVALID_ARGUMENT` | A field is wrong; `reason` and `fields` name it. Correct it and call again. |
| 401 | `UNAUTHENTICATED` | No key, an unknown, expired or revoked key, or a locked account. Create a new key. |
| 403 | `PERMISSION_DENIED` | `permission_denied`: the person may not do this. `api_disabled`: the school's setting does not allow her roles. `browser_only`: this action stays in the browser. `read_only_key`: the key only reads. |
| 404 | `NOT_FOUND` | No such ID, or the person may not see it. |
| 409 | `ALREADY_EXISTS`, `ABORTED` | It exists already, or another change came first: read again. |
| 412 | `FAILED_PRECONDITION` | A rule stops it, for example `plan_confirmed`, or `step_up_required`: do this in the browser, where Schulkern asks for the code (`next_step` says so). |
| 413 | `RESOURCE_EXHAUSTED` | The body is over 512 KiB. |
| 429 | `RESOURCE_EXHAUSTED` | `rate_limited` (wait `retry_after` seconds, also in the header `Retry-After`) or `busy` (too many calls at once). |

**Warnings are no errors.** A response can hold `warnings[]` (for example `CLASH`, `RULE_GRADE`, `CAPACITY`): each says what is unusual, as in the browser (ADR-23). What a call does with a warning is in its description: some calls stop until the warning is overridden, some make the change and report it. Staff who own the rule repeat the same call with `override_reason` (a reason in words; it is stored and shown). Everyone else repeats it with `send_request`, and the request goes to the person who owns the rule. Read the warning to the person before you override it. Never override to make a script "pass".

## 4. What Never Goes Through a Key

- The keys themselves, the live stream (`EventService/Subscribe`), the own sign-in methods, sessions and appearance, feedback of the test build, the school's API and sign-in settings: `403` `browser_only`.
- Actions that need a second factor (`SetRoles`, `CreateStaff` with roles, `ApplyRoster`, signing every session out): `412` `step_up_required`. The calls are marked *Step-up: nur im Browser* in the documentation.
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

   ```sh
   curl -X POST -H "Authorization: Bearer $SCHULKERN_KEY" -H "Content-Type: application/json" \
     -H "Idempotency-Key: 6f1c2d3e-4a5b-4c6d-8e7f-9a0b1c2d3e4f" \
     -d '{"firstName":"Mia","lastName":"Beispiel","locale":"de-CH","grade":5,"classId":"<the id of step 1>"}' \
     $SCHULKERN_URL/api/v1/schulkern.core.v1.MasterDataService/CreateStudent
   ```

   The answer holds the `id` of the new student. Sending the same request again with the same `Idempotency-Key` returns the same answer and adds nobody.

3. **Check:** read her again (`ListPeople` with `"query":"Beispiel"`) and look at *Personen* in the browser: one *Mia Beispiel*, in the right class. The audit trail says *über API: Claude Datenübernahme*.

A tool does the same through the OpenAPI file: it finds `CreateStudent`, reads its rights (*Sekretariat, Schulleitung*), builds the body from the schema and sends the call. The worked example of a data import with a dry run follows with the import through the API.

## 7. For Those Who Maintain the API

Nothing here is written twice. A new RPC is in the API with its rights as soon as it is registered; its documentation is its comment in `proto/`. The gates fail on a service, RPC, message, field, enum, value or oneof without a comment (`buf lint`), on an RPC without a rule in `authz`, and on an RPC comment that names no error code unless the RPC is on `ci/apidocs-no-errors.txt`. `ci/gen.sh` regenerates `backend/internal/apidocs/` from the comments and `authz`; the generated-code gate fails when the committed files differ. Write a comment as the page shows it: what the call does, which errors it raises (`INVALID_ARGUMENT "name"`), which warnings it can answer.
