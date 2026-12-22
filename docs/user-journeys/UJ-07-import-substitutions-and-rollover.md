# User Journey `UJ-07`: Day-1 CSV Onboarding, Substitutions (*Stellvertretung*) & School Year Rollover

- **Actors:** `UP-09` (School Admin), `UP-04` (Teacher Lukas), `UP-11` (Substitute Sarah Kunz), `UP-06` (Bus Driver Beat), `UP-01` / `UP-02` (Parents)
- **Requirements:** `REQ-CUST-ACAD-011`, `REQ-CUST-OPS-009`, `REQ-CUST-OPS-012`, `REQ-CUST-COMM-010`, `REQ-CUST-FIN-005`, `REQ-CUST-GOV-003`, `REQ-CUST-GOV-009`, `REQ-CUST-GOV-021`, `REQ-CUST-ADM-006`, `REQ-CUST-ADM-008`, `REQ-CUST-ADM-011`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-011`, `REQ-TECH-RPC-008`, `REQ-TECH-DB-001`, `REQ-TECH-DB-007`
- **Features:** all enabled. S1, E1: the full import (roster adapter plus each enabled feature's files); the core-only import is asserted in `UJ-13.S1`/`E1`. S2, E2, E4: core substitution with `safety`, `health`, `bus` views. S3, S4, S6, E3, E5, E7: core rollover and grade changes calling each feature's hook. S5, S7, E6, E8: core.
- **Phone (390 px):** S1, S3, S4 and S5 also run in the phone project (boards `RosterImport`, `Rollover`, `ReEnrollment`, `Exports`). A step without `(screens: …)` is a Go integration test on the real binary, except `E7`, which is a raw-RPC denial in Playwright.
- **Preconditions:** fresh installation, 2026/27. CSV bundle: `students.csv` and `staff.csv` (roster adapter, matched on `external_id`) plus one file per enabled feature (half-day masks, bus stops, contracts): 40 households (`fr-CH`/`it-CH`/`en` guardians, separated households, Type S addresses without house number), 55 students; the first version has 3 problems.

- **Phone (390 px):** S2 also runs in the phone project (board `Substitutions`).

## Scenarios

### `UJ-07.S1` — CSV Dry-Run, Atomic Import & Invitation Wave
1. **Action:** `UP-09` uploads the bundle as a dry run (screens: `RosterImport`).
2. **Expected:** The page lists the file of each enabled feature with its template; only `students.csv` and `staff.csv` are required. Nothing committed. Errors: `contracts.csv` row 24 IBAN checksum, `students.csv` row 31 missing postal code. Warning: `halfdays.csv` row 12 below 5 half-days. The column *Passwort Lernplattform* is listed as *ignoriert* and never stored.
3. **Action:** `UP-09` fixes the two errors, confirms row 12 with the override reason *"agreed reduced week"*, commits, and starts invitation wave 1 (primary guardians) (screens: `RosterImport`, `Invitations`).
4. **Expected:** Everything in one transaction; row 12 carries the override badge. Invitations in each guardian's language (`de-CH` with `ss`, `fr-CH`, `it-CH`, `en`). No invitation leaves before the wave is started. A rejected address is `UJ-17.S16`.

### `UJ-07.S2` — Sick-Leave Substitution with Automatic Expiry
1. **Action:** Wednesday `06:50`, `UP-04` reports sick for Wednesday and Thursday. `UP-09` assigns `UP-11` to his primary class for `[2026-11-04, 2026-11-06)` (first day `04.11.`, last day `05.11.2026` on the form) (screens: `Substitutions`).
2. **Expected:** The form says what `UP-11` will see and until when. `UP-11` sees the class list with Leo's allergy tag and opens his emergency card (health tier, read logged via `audit.append`) live, with `safety` on also the roll call and with `comm` on the urgent logistics threads; `UP-04` keeps ownership and is told, like `UP-11`, when the substitution is set and when it ends. From `2026-11-06 00:00` her requests get `PERMISSION_DENIED` and her open streams deliver nothing more (`valid_until`); her page reads *Diese Vertretung ist beendet.*, and the substitution stands under *Abgelaufen* for `UP-09`.

### `UJ-07.S3` — Rollover Wizard (*Schuljahreswechsel* `2026/27` → `2027/28`)
1. **Action:** On `2027-06-14` `UP-09` opens *Einstellungen → Schuljahreswechsel*, reads the preview and runs the rollover for `[2027-08-16, 2028-08-01)` (screens: `SettingsSchool`, `Rollover`).
2. **Expected:** The preview changes nothing and shows how many move up, finish and repeat, the new class of each class, what continues per feature and the changes pending from `2027-08-16`. *6. Klasse* → *OS 7* with M365 consent requests queued (no provisioning before consent). The last grade graduates on `2027-07-31`, M365 removal scheduled, records kept. Continuing students' schedules, subscriptions and contracts continue seamlessly in the new period. The epochs of 2026/27 with their plans and completions are archived: still readable in the reports, no longer editable (`FAILED_PRECONDITION`). The guardians with `custody`, the class teachers and the coaches are told the new class and grade; the report names who ran it and when.

### `UJ-07.S4` — Re-Enrollment for the Next Year
1. **Action:** `UP-09` opens re-enrollment for 2027/28 from `2027-04-01` to `2027-04-30`. 37 of 40 households confirm; on `2027-04-12` `UP-01` opens the notice, confirms Nora and asks to add `Wed PM` for Leo; 3 do not respond by the deadline (screens: `SettingsSchool`, `ReEnrollment`, `Dashboard`, `Rollover`, `Notifications`).
2. **Expected:** `UP-01` answers per child (*bleibt, alles wie bisher*, *bleibt, mit einer Änderung*, or on to the withdrawal) and can change her answer until the deadline. On `2027-05-03` the dashboard lists the 3 non-responders, and the office can remind them or extend the deadline. The rollover preview shows Leo's change as pending from `2027-08-16`.

### `UJ-07.S5` — Pupil Lists on Request
1. **Action:** A municipality asks for the list of its pupils at the start of the school year. `UP-09` exports with reference date `2026-09-01` (screens: `Exports`, `PupilListPdf`).
2. **Expected:** One PDF + CSV per home municipality: name, birth date, grade, guardians' address. Pupils with two households appear under the municipality recorded on the enrollment. The export is in the admin audit trail.

### `UJ-07.S6` — Grade Repetition, Effective-Dated
1. **Action:** On `2027-06-07` `UP-09` opens Mael (*4. Klasse*) and sets *Klassenstufe wechseln* to *4. Klasse (wiederholt)* from `2027-08-16` (screens: `PersonDetail`, `Rollover`, `Notifications`).
2. **Expected:** Until that date nothing changes; his page shows the change as *Geplant*, and `UP-09` can change or cancel it. The rollover preview keeps him in *4. Klasse* (tariff of *4. Klasse*; module rules use this grade for the epochs of 2027/28); the history of 2026/27 is not rewritten. His guardians with `custody`, the class teacher and the coach are told.

### `UJ-07.S7` — Yearly Export for the Official Pupil Statistics
1. **Action:** `UP-09` exports the pupil statistics with the reference date `2026-09-15` (screens: `Exports`).
2. **Expected:** One CSV with a row per pupil enrolled on that date: name, birth date, sex, nationality, first language, home municipality (postal code and town of the household recorded on the enrollment), grade, class, curriculum status and AHV number (`UJ-17.S58`). Pupils who left before the date or enter after it are not in it. A second CSV for staff on the same date holds birth date, sex, nationality, first language and AHV number. The export is in the admin audit trail with the reference date and the number of rows, never with the AHV numbers.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-07.E1` | The import command is replayed with the same `idempotency_key`. | Cached result; no duplicates. |
| `UJ-07.E2` | `UP-11` opens tuition invoices or another class's health records. | `PERMISSION_DENIED`. |
| `UJ-07.E3` | The preview finds 2 students (Finn Gerber, Lara Wenger) whose contract ends before the new year, without a withdrawal (screens: `Rollover`, `Dashboard`). | Both flagged with *Austreten* / *Verlängern*. `UP-09` may proceed with a reason: they are left out of the new year, listed in the report with the reason, and stay in her overview until she decides. Nothing partially committed. |
| `UJ-07.E4` | Driver `UP-06` is sick; `UP-11` covers *Route Nord* for one day, on her own phone (screens: `Substitutions`, `BusTrip`). | Manifest and emergency numbers visible only in that day's trip window; the next day `PERMISSION_DENIED` and the page *Heute ist dir keine Fahrt zugeteilt.* |
| `UJ-07.E5` | The rollover process is killed halfway. | Full rollback; a re-run with the same `idempotency_key` succeeds once. |
| `UJ-07.E6` | 2 pupils have no home municipality; `UP-04` also tries to export (screens: `Exports`, `PupilListPdf`). | Warning listing the 2 pupils with a fix link; `UP-09` can export anyway (a sheet of their own, *Wohngemeinde unbekannt*). `UP-04` gets `PERMISSION_DENIED`. |
| `UJ-07.E7` | Teacher `UP-04` tries to set a grade change (skipping a grade) for a pupil of his class. | `PERMISSION_DENIED`; grade changes are made by the school admin and are effective-dated. |
| `UJ-07.E8` | 3 pupils lack an AHV number and 1 a nationality when `UP-09` exports the statistics of `UJ-07.S7`; secretary `UP-12` and teacher `UP-04` call the export too (screens: `Exports`, `Requests`). | Warning listing the 4 pupils and the missing fields with a link to each person page; `UP-09` exports anyway with a reason (the fields stay empty in those rows, audit row with the reason). Secretary `UP-12` gets the same warning, and her export with a reason is saved as a request for the school admin (missing export data is the school admin's rule, PROFILES §3), and once `UP-09` accepts it `UP-12` can download the file; `UP-04` gets `PERMISSION_DENIED`. |
