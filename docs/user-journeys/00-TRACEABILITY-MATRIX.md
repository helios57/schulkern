# Traceability Matrix

Every requirement maps to at least one journey step, every step appears in at least one row, and every step becomes exactly one test tagged `@UJ-xx.Sy`: a Playwright test (`e2e/uj-xx-*.spec.ts`) when the step names a screen with `(screens: …)` or is one of the raw-RPC denials named here (`UJ-07.E2`, `E7`, `E20`, `UJ-09.E2`, `E6`, `E10`, `UJ-10.E1`, `UJ-11.E17`, `UJ-17.E31`, `UJ-18.E1`, `UJ-19.E5`, `E9`, `E10` and `E21`), otherwise a Go integration test on the real binary or a CI check (UJ-12 except S6, S7 and E30, every other raw-RPC denial, forged headers, scripts; UJ-12 also runs in the automated release rehearsal). A clause marked *(Go)* inside a Playwright step is asserted by a Go test with the same tag. No step asserts timing. The boards of UJ-19 are still to be drawn; its steps get their `(screens: …)` before their milestone starts. Every customer `MUST` has at least one happy-path step and one edge or denial step. Each journey's "Features" line says which features a step needs, which defines the feature-alone runs; its "Phone" line names the steps that run a second time at 390 px. A step names its design boards as `(screens: …)`; the table board → steps is in [design/README §6](../../design/README.md). The consistency checks are in [AGENTS.md §8](../../AGENTS.md).

**366 requirements (331 MUST · 30 SHOULD · 5 COULD) · 19 journeys · 1509 steps · 15 personas**

## Journeys

| Journey | Theme | Key personas |
| :--- | :--- | :--- |
| [UJ-01](UJ-01-onboarding-and-auth.md) | Invitation acceptance, sign-in link, Google/Microsoft, second factor and recovery codes, revocation | UP-01, UP-02, UP-03, UP-04, UP-09 |
| [UJ-02](UJ-02-schedules-and-epochs.md) | Half-days; one student's epoch from plan, draw and confirmation to completion and the epoch and year reports; learning reports, support plans; the year report in full sentences (*Jahresbericht*) | UP-01, UP-03, UP-04, UP-09 |
| [UJ-03](UJ-03-absence-cascade-meals-bus-care.md) | Absence cascade, kitchen, bus, care, menus, printouts | UP-01, UP-02, UP-04–UP-07, UP-12 |
| [UJ-04](UJ-04-communication-conferences-calendar.md) | Announcements, quiet hours, conferences, calendar, consent, push | UP-01, UP-02, UP-04, UP-07, UP-14 |
| [UJ-05](UJ-05-tuition-qrbill-and-reconciliation.md) | Split tuition, QR-bills, camt, exports, refunds, dunning | UP-01, UP-02, UP-08 |
| [UJ-06](UJ-06-health-privacy-and-os-m365.md) | Health consent, access log, M365, DSAR, deletion | UP-01, UP-03, UP-04, UP-05, UP-10 |
| [UJ-07](UJ-07-import-substitutions-and-rollover.md) | CSV import, substitutions, the next school year from preparation to release, pupil lists | UP-09, UP-12, UP-04, UP-11, UP-06, UP-01, UP-03 |
| [UJ-08](UJ-08-admissions-and-enrollment.md) | Inquiry → trial day → offer → enrollment | UP-13, UP-12, UP-09 |
| [UJ-09](UJ-09-attendance-safety-and-emergencies.md) | Roll call, missing child, leave requests, emergencies | UP-04, UP-12, UP-01, UP-02, UP-14 |
| [UJ-10](UJ-10-family-changes-custody-and-withdrawal.md) | Address/guardian/custody changes, withdrawal | UP-14, UP-02, UP-08, UP-10 |
| [UJ-11](UJ-11-account-security-and-staff-lifecycle.md) | Account page: devices, sign-in addresses and linked accounts, notification list and choices, family calendar, second factor; step-up, recovery, offboarding, device pairing, school theme, personal appearance | UP-01, UP-04, UP-09, UP-12 |
| [UJ-12](UJ-12-platform-operations.md) | Install, upgrade, restore, key rotation, incidents | UP-15, UP-10 |
| [UJ-13](UJ-13-modules-alone-adapters-and-feedback.md) | Epoch modules alone, roster adapter, enrolments export, test-build feedback and gallery | UP-09, UP-03, UP-04, UP-15 |
| [UJ-14](UJ-14-teachers-modules-and-offerings.md) | Teachers: modules with text blocks and rules, offerings with topic, release, copy, change, cancel | UP-04, UP-03, UP-09, UP-01 |
| [UJ-15](UJ-15-students-search-planner-and-calendar.md) | Students and guardians: search, week planner, enrolment, undo and withdrawal, trial participation, *My week*, calendar export, completions, self-reflection | UP-03, UP-01, UP-02, UP-14 |
| [UJ-16](UJ-16-coach-and-teacher-decisions.md) | Coach and teacher: decisions, plan confirmation, on behalf, participant lists, completion sheets, coach statistics and PDFs | UP-04, UP-03, UP-01, UP-02, UP-09 |
| [UJ-17](UJ-17-office-people-setup-and-enrolment.md) | Office: people, roster sync, invitations, classes and coaches, school settings, time windows, epochs, catalog and catalog import, places and draw, exports, audit trail, requests | UP-09, UP-12, UP-10 |
| [UJ-18](UJ-18-payroll.md) | Payroll: rates, pay profiles, monthly run and approval, payslips, payment file, withholding tax, correction runs, salary certificates, AHV annual list | UP-08, UP-09, UP-04, UP-11, UP-05 |
| [UJ-19](UJ-19-school-life-lists-letters-checks-surveys.md) | School life: chore lists, transport pass lists, school doctor and dentist checks (state only), serial letters, letters and confirmations about a child with trial children, anonymous offering and coach surveys | UP-12, UP-09, UP-04, UP-01, UP-03 |

## Customer Requirements

| ID | Prio | Summary | Personas | Steps |
| :--- | :--- | :--- | :--- | :--- |
| `REQ-CUST-ACAD-001` | MUST | Multi-child overview | `UP-01` | `UJ-02.S1`, `UJ-15.S17`, `UJ-15.E7`, `UJ-01.S13` |
| `REQ-CUST-ACAD-002` | MUST | Shared-custody visibility | `UP-02` | `UJ-02.S13`, `UJ-02.S6`, `UJ-15.S15`, `UJ-10.S2`, `UJ-10.S3`, `UJ-15.E6`, `UJ-02.S94`, `UJ-02.E88`, `UJ-10.E52` |
| `REQ-CUST-ACAD-003` | MUST | 10 half-days with a minimum | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E1`, `UJ-02.S30`, `UJ-02.E31`, `UJ-02.S36`, `UJ-03.S86`, `UJ-03.E86`, `UJ-09.S82`, `UJ-03.S88` |
| `REQ-CUST-ACAD-004` | MUST | Schedule change request | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E5`, `UJ-02.S4`, `UJ-02.S13`, `UJ-02.S14`, `UJ-02.E30`, `UJ-02.S37`, `UJ-03.S86`, `UJ-03.E86` |
| `REQ-CUST-ACAD-005` | MUST | Impact preview & period split | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E2`, `UJ-02.E5`, `UJ-02.E32`, `UJ-02.E30`, `UJ-02.E37`, `UJ-02.E38`, `UJ-02.E39`, `UJ-03.E19` |
| `REQ-CUST-ACAD-006` | MUST | Epoch year | `UP-09` | `UJ-17.S24`, `UJ-17.S27`, `UJ-17.S28`, `UJ-17.S29`, `UJ-15.S16`, `UJ-15.S24`, `UJ-17.E10`, `UJ-17.E13`, `UJ-17.E14`, `UJ-17.E15`, `UJ-17.S55`, `UJ-15.S1`, `UJ-17.S85`, `UJ-17.E66`, `UJ-17.S90`, `UJ-15.E36` |
| `REQ-CUST-ACAD-007` | MUST | Module catalog & offerings | `UP-04`, `UP-09` | `UJ-14.S1`, `UJ-14.S2`, `UJ-14.S3`, `UJ-14.S4`, `UJ-14.S5`, `UJ-14.S6`, `UJ-14.S7`, `UJ-14.S8`, `UJ-14.S9`, `UJ-14.S10`, `UJ-14.S11`, `UJ-14.S12`, `UJ-14.S13`, `UJ-14.S14`, `UJ-14.S15`, `UJ-14.S16`, `UJ-14.S17`, `UJ-14.S18`, `UJ-14.S19`, `UJ-17.S30`, `UJ-17.S31`, `UJ-17.S68`, `UJ-02.E3`, `UJ-14.E1`, `UJ-14.E2`, `UJ-14.E3`, `UJ-14.E5`, `UJ-14.E6`, `UJ-14.E7`, `UJ-14.E22`, `UJ-14.E8`, `UJ-14.E9`, `UJ-17.E16`, `UJ-14.S20`, `UJ-14.S21`, `UJ-14.E10`, `UJ-14.E11`, `UJ-14.S25`, `UJ-14.E17`, `UJ-14.E18`, `UJ-15.E20`, `UJ-14.E21`, `UJ-14.E24`, `UJ-14.E25`, `UJ-14.S33`, `UJ-14.E33`, `UJ-15.S57`, `UJ-14.S35`, `UJ-14.E34`, `UJ-14.S36`, `UJ-14.E35`, `UJ-14.E36`, `UJ-14.E38`, `UJ-17.E97`, `UJ-14.S41`, `UJ-14.S42`, `UJ-14.S43` |
| `REQ-CUST-ACAD-008` | MUST | Epoch plan & enrolment | `UP-03`, `UP-02`, `UP-04` | `UJ-02.S2`, `UJ-13.S2`, `UJ-15.S1`, `UJ-15.S2`, `UJ-15.S3`, `UJ-15.S4`, `UJ-15.S5`, `UJ-15.S6`, `UJ-15.S7`, `UJ-15.S8`, `UJ-15.S9`, `UJ-15.S10`, `UJ-15.S11`, `UJ-15.S12`, `UJ-15.S13`, `UJ-15.S14`, `UJ-15.S15`, `UJ-15.S22`, `UJ-16.S2`, `UJ-16.S4`, `UJ-16.S5`, `UJ-16.S6`, `UJ-17.S36`, `UJ-15.E1`, `UJ-15.E3`, `UJ-15.E5`, `UJ-15.E8`, `UJ-16.E4`, `UJ-16.E8`, `UJ-15.S25`, `UJ-15.S26`, `UJ-15.S30`, `UJ-15.E14`, `UJ-17.S52`, `UJ-15.E20`, `UJ-15.E22`, `UJ-02.E19`, `UJ-02.E6`, `UJ-17.S22`, `UJ-15.S37`, `UJ-15.E26`, `UJ-15.E27`, `UJ-15.S36`, `UJ-15.S44`, `UJ-16.S48`, `UJ-16.E38`, `UJ-15.E64`, `UJ-02.E37`, `UJ-15.S71` |
| `REQ-CUST-ACAD-009` | MUST | Fair places & plan confirmation | `UP-03`, `UP-04`, `UP-09` | `UJ-02.S9`, `UJ-02.S10`, `UJ-15.S10`, `UJ-15.S16`, `UJ-16.S1`, `UJ-16.S3`, `UJ-16.S7`, `UJ-16.S8`, `UJ-16.S9`, `UJ-16.S10`, `UJ-17.S32`, `UJ-17.S34`, `UJ-17.S35`, `UJ-17.S38`, `UJ-17.S39`, `UJ-17.S41`, `UJ-02.E4`, `UJ-02.E11`, `UJ-15.E4`, `UJ-16.E1`, `UJ-16.E2`, `UJ-16.E3`, `UJ-16.E10`, `UJ-17.E17`, `UJ-02.S15`, `UJ-02.S16`, `UJ-16.S25`, `UJ-17.E27`, `UJ-17.E40`, `UJ-17.E43`, `UJ-16.S32`, `UJ-16.E23`, `UJ-02.S107` |
| `REQ-CUST-ACAD-010` | MUST | Self modules (*Selbstmodule*) | `UP-03`, `UP-04`, `UP-09` | `UJ-02.S3`, `UJ-15.S21`, `UJ-15.S23`, `UJ-15.E10`, `UJ-16.E5`, `UJ-16.E20`, `UJ-17.E41`, `UJ-17.E42` |
| `REQ-CUST-ACAD-011` | MUST | Change of the school year (*Schuljahreswechsel*) | `UP-09` | `UJ-07.S3`, `UJ-07.S4`, `UJ-07.S6`, `UJ-07.S25`, `UJ-07.S26`, `UJ-07.E3`, `UJ-07.E5` |
| `REQ-CUST-ACAD-012` | MUST | Changes & cancellations | `UP-09`, `UP-04`, `UP-03` | `UJ-02.S5`, `UJ-14.S16`, `UJ-17.S37`, `UJ-17.S40`, `UJ-17.S46`, `UJ-02.E6`, `UJ-14.E4`, `UJ-15.E2`, `UJ-17.E18`, `UJ-16.S1`, `UJ-17.S47`, `UJ-14.E12`, `UJ-15.E11`, `UJ-14.E13`, `UJ-16.S24`, `UJ-14.E23`, `UJ-16.S49` |
| `REQ-CUST-ACAD-013` | MUST | Reject & withdraw | `UP-01`, `UP-09` | `UJ-02.S4`, `UJ-02.S14`, `UJ-02.E14`, `UJ-02.E38` |
| `REQ-CUST-ACAD-014` | SHOULD | Learning reports (*Lernberichte*) | `UP-04`, `UP-01`, `UP-14` | `UJ-02.S6`, `UJ-02.S31`, `UJ-02.E33` |
| `REQ-CUST-ACAD-015` | SHOULD | OS transition (*Übertritt*) | `UP-03`, `UP-01` | `UJ-09.E8` |
| `REQ-CUST-ACAD-016` | SHOULD | Special needs (*Förderplanung*) | `UP-04`, `UP-01`, `UP-05`, `UP-08` | `UJ-02.E8`, `UJ-02.S32`, `UJ-02.E34`, `UJ-04.S4` |
| `REQ-CUST-ACAD-017` | COULD | Rooms | `UP-09` | `UJ-02.E7` |
| `REQ-CUST-ACAD-018` | MUST | Module completion & workload statistics | `UP-04`, `UP-03`, `UP-01` | `UJ-02.S7`, `UJ-15.S20`, `UJ-16.S11`, `UJ-16.S12`, `UJ-16.S13`, `UJ-02.E9`, `UJ-16.E6`, `UJ-16.E7`, `UJ-14.S21`, `UJ-16.S21`, `UJ-16.S22`, `UJ-16.S23`, `UJ-16.E11`, `UJ-16.E12`, `UJ-16.S50`, `UJ-16.S51`, `UJ-16.S52`, `UJ-16.E40`, `UJ-16.E41`, `UJ-15.S46`, `UJ-15.E32`, `UJ-16.S55`, `UJ-16.E45`, `UJ-16.S66`, `UJ-17.S91`, `UJ-17.E91`, `UJ-16.E61`, `UJ-16.E62` |
| `REQ-CUST-ACAD-019` | MUST | Epoch & year reports (PDF) | `UP-03`, `UP-01`, `UP-04` | `UJ-02.S8`, `UJ-02.S11`, `UJ-02.S12`, `UJ-16.S15`, `UJ-16.S16`, `UJ-16.S17`, `UJ-16.S18`, `UJ-16.S19`, `UJ-16.S20`, `UJ-02.E10`, `UJ-02.E12`, `UJ-02.E13`, `UJ-02.E15`, `UJ-16.E9`, `UJ-15.E11`, `UJ-16.S22`, `UJ-15.S68`, `UJ-15.S69`, `UJ-16.S76`, `UJ-16.S77`, `UJ-02.S98`, `UJ-16.S88`, `UJ-16.S91`, `UJ-02.S118` |
| `REQ-CUST-ACAD-020` | MUST | Self-reflection (*Selbstreflexion*) | `UP-03`, `UP-04` | `UJ-15.S27`, `UJ-15.E12`, `UJ-15.E15`, `UJ-15.E16`, `UJ-16.E17` |
| `REQ-CUST-ACAD-021` | MUST | Trial participation (*Schnuppern*) | `UP-03`, `UP-04` | `UJ-15.S28`, `UJ-15.S29`, `UJ-15.E13`, `UJ-16.S46`, `UJ-16.S47`, `UJ-16.E38`, `UJ-16.E39` |
| `REQ-CUST-ACAD-022` | MUST | Catalog import | `UP-09` | `UJ-17.S48`, `UJ-17.E23`, `UJ-17.E24`, `UJ-17.E67`, `UJ-17.E68`, `UJ-17.E69`, `UJ-17.E70` |
| `REQ-CUST-ACAD-023` | MUST | Epoch printouts: control sheet, week plan, coach overview and catalogue | `UP-04`, `UP-03`, `UP-01`, `UP-09`, `UP-12` | `UJ-16.S26`, `UJ-15.S31`, `UJ-16.S29`, `UJ-15.S34`, `UJ-16.E13`, `UJ-15.E23`, `UJ-15.S49`, `UJ-16.S67`, `UJ-15.S58`, `UJ-16.S83` |
| `REQ-CUST-ACAD-024` | MUST | Weekly and epoch reflection | `UP-03`, `UP-04`, `UP-01` | `UJ-15.S32`, `UJ-15.E17`, `UJ-15.E24`, `UJ-15.S47`, `UJ-15.E33`, `UJ-15.E34` |
| `REQ-CUST-ACAD-025` | MUST | Time log for self modules (*Zeiterfassung*) | `UP-03`, `UP-04` | `UJ-15.S33`, `UJ-15.E18`, `UJ-15.E25` |
| `REQ-CUST-ACAD-026` | MUST | School statistics and a teacher's students of the year | `UP-09`, `UP-04` | `UJ-17.S56`, `UJ-16.S27`, `UJ-16.E14`, `UJ-17.S109`, `UJ-17.S151`, `UJ-17.S172` |
| `REQ-CUST-ACAD-027` | MUST | Enrol several students at once | `UP-09`, `UP-12`, `UP-04`, `UP-03` | `UJ-17.S57`, `UJ-17.E29`, `UJ-17.S66`, `UJ-17.E37`, `UJ-16.S36`, `UJ-16.S37`, `UJ-16.E30`, `UJ-16.S42`, `UJ-16.E34`, `UJ-16.S45`, `UJ-16.E37`, `UJ-17.E101` |
| `REQ-CUST-ACAD-028` | SHOULD | Module not counted in the evaluation | `UP-04`, `UP-03` | `UJ-14.S22`, `UJ-14.E15`, `UJ-17.S108` |
| `REQ-CUST-ACAD-029` | SHOULD | Delete or archive a module | `UP-04`, `UP-09` | `UJ-14.S23`, `UJ-14.E14` |
| `REQ-CUST-ACAD-030` | MUST | Week programme of an offering (*Wochenprogramm*) | `UP-04`, `UP-03` | `UJ-14.S24`, `UJ-14.E16`, `UJ-14.E19`, `UJ-14.E20` |
| `REQ-CUST-ACAD-031` | MUST | Individual learning goals for one participant | `UP-04`, `UP-03` | `UJ-16.S28`, `UJ-16.E15`, `UJ-16.E16`, `UJ-16.E17`, `UJ-16.E18`, `UJ-16.E19` |
| `REQ-CUST-ACAD-032` | MUST | Offering survey (*Befragung Angebote*), anonymous | `UP-09`, `UP-03`, `UP-04`, `UP-02` | `UJ-19.S14`, `UJ-19.S15`, `UJ-19.S16`, `UJ-19.S41`, `UJ-19.E13`, `UJ-19.E14`, `UJ-19.E15`, `UJ-19.E17`, `UJ-19.E31`, `UJ-19.E41`, `UJ-19.E42` |
| `REQ-CUST-ACAD-033` | MUST | Coach survey (*Umfrage pro Coach*), anonymous | `UP-09`, `UP-03`, `UP-04` | `UJ-19.S17`, `UJ-19.S18`, `UJ-19.E17`, `UJ-19.E18`, `UJ-19.E35`, `UJ-19.E43` |
| `REQ-CUST-ACAD-068` | MUST | The surveys as settings of the school | `UP-09`, `UP-03` | `UJ-19.S40`, `UJ-19.E40`, `UJ-19.E18` |
| `REQ-CUST-ACAD-034` | MUST | Day sheet *Tagblatt* (PDF) | `UP-12`, `UP-09` | `UJ-17.S65`, `UJ-17.E32`, `UJ-17.E34` |
| `REQ-CUST-ACAD-035` | MUST | Marking *nicht da* per child, day and window | `UP-12`, `UP-09`, `UP-04` | `UJ-17.S64`, `UJ-17.S220`, `UJ-17.E32`, `UJ-17.E33`, `UJ-17.E35`, `UJ-17.E224`, `UJ-17.S65` |
| `REQ-CUST-ACAD-036` | MUST | Subject colours | `UP-09`, `UP-03` | `UJ-17.S63`, `UJ-17.E31`, `UJ-15.S5`, `UJ-15.S16`, `UJ-15.S31`, `UJ-15.E14`, `UJ-17.S65` |
| `REQ-CUST-ACAD-037` | MUST | My goal (*Mein Ziel*) in the week plan | `UP-03`, `UP-01`, `UP-04` | `UJ-15.S35`, `UJ-15.E19`, `UJ-15.E21` |
| `REQ-CUST-ACAD-038` | MUST | Time grids per site and level (*Zeitraster*) | `UP-09`, `UP-04`, `UP-01`, `UP-03` | `UJ-17.S69`, `UJ-17.E44`, `UJ-14.S26`, `UJ-15.S38`, `UJ-17.E50`, `UJ-15.E28`, `UJ-13.S17`, `UJ-13.S18`, `UJ-17.S90`, `UJ-17.S101`, `UJ-14.S40` |
| `REQ-CUST-ACAD-039` | MUST | Kinds per grid (*Art*) and their colours | `UP-09`, `UP-04`, `UP-03`, `UP-01`, `UP-12` | `UJ-17.S70`, `UJ-17.E45`, `UJ-14.S27`, `UJ-15.S39`, `UJ-13.S18`, `UJ-13.S19`, `UJ-14.S34`, `UJ-17.S96`, `UJ-15.S57`, `UJ-14.S35`, `UJ-14.E37`, `UJ-17.E97`, `UJ-17.E117`, `UJ-17.S182` |
| `REQ-CUST-ACAD-040` | MUST | The coach sees the plans of every epoch | `UP-04` | `UJ-16.S30`, `UJ-16.E21`, `UJ-17.S101` |
| `REQ-CUST-ACAD-041` | MUST | Every teacher sees a student's plan, read-only | `UP-04`, `UP-03`, `UP-01` | `UJ-16.S31`, `UJ-16.E22`, `UJ-16.S32`, `UJ-16.E23` |
| `REQ-CUST-ACAD-042` | MUST | Offerings of another level for one student | `UP-04`, `UP-12`, `UP-01`, `UP-03` | `UJ-15.E28`, `UJ-16.S33`, `UJ-17.S75`, `UJ-16.E24`, `UJ-16.E25`, `UJ-16.E26`, `UJ-17.E101`, `UJ-15.S58`, `UJ-15.E57` |
| `REQ-CUST-ACAD-043` | MUST | Offerings of another grid by grade, a rule of the school | `UP-09`, `UP-12`, `UP-04`, `UP-02` | `UJ-17.S79`, `UJ-16.E27`, `UJ-17.E57`, `UJ-17.E58`, `UJ-17.E62`, `UJ-13.S18`, `UJ-13.S19`, `UJ-17.E117` |
| `REQ-CUST-ACAD-044` | MUST | Unlock another level for a class or several students in one step | `UP-04`, `UP-12`, `UP-01`, `UP-02` | `UJ-16.S34`, `UJ-17.S80`, `UJ-16.E28` |
| `REQ-CUST-ACAD-045` | MUST | Enrol in every epoch of the school year | `UP-09`, `UP-12`, `UP-03`, `UP-04` | `UJ-17.S82`, `UJ-15.S40`, `UJ-15.E29`, `UJ-17.E63` |
| `REQ-CUST-ACAD-046` | MUST | Offering series over several epochs | `UP-03`, `UP-04` | `UJ-14.S28`, `UJ-14.E26`, `UJ-15.S41` |
| `REQ-CUST-ACAD-047` | MUST | Whole-year series | `UP-03`, `UP-01`, `UP-04` | `UJ-14.S29`, `UJ-14.E27`, `UJ-14.E29`, `UJ-15.S42`, `UJ-15.E30`, `UJ-16.S38`, `UJ-16.E31`, `UJ-14.S30`, `UJ-14.E28`, `UJ-15.S43`, `UJ-16.S39`, `UJ-16.E38`, `UJ-15.E64` |
| `REQ-CUST-ACAD-048` | MUST | Workload targets per level and per student | `UP-09`, `UP-04`, `UP-01`, `UP-02`, `UP-03` | `UJ-17.S83`, `UJ-17.E64`, `UJ-16.S40`, `UJ-16.S41`, `UJ-16.E32`, `UJ-16.E33`, `UJ-16.S48`, `UJ-17.E118`, `UJ-16.S89`, `UJ-16.S90`, `UJ-16.E83` |
| `REQ-CUST-ACAD-049` | MUST | Modules and offerings of one level at one site | `UP-04`, `UP-09`, `UP-12`, `UP-03`, `UP-01` | `UJ-16.S43`, `UJ-16.S44`, `UJ-16.E35`, `UJ-16.E36`, `UJ-14.S36`, `UJ-02.S108` |
| `REQ-CUST-ACAD-050` | MUST | Travel time between sites | `UP-09`, `UP-12`, `UP-03`, `UP-04` | `UJ-17.S87`, `UJ-17.E71`, `UJ-15.S45`, `UJ-15.E31`, `UJ-14.E30` |
| `REQ-CUST-ACAD-051` | MUST | Evaluation per level and offering feedback (*Rückmeldung*) | `UP-09`, `UP-12`, `UP-04` | `UJ-17.S89`, `UJ-17.E73`, `UJ-16.S53`, `UJ-16.E42`, `UJ-16.E43`, `UJ-15.S68`, `UJ-16.S77`, `UJ-17.S108`, `UJ-17.S109`, `UJ-16.E60`, `UJ-17.E118`, `UJ-02.S18` |
| `REQ-CUST-ACAD-052` | MUST | Year summary of an offering (*Jahreszusammenfassung*) | `UP-04`, `UP-01` | `UJ-16.S54`, `UJ-16.E44`, `UJ-02.S18`, `UJ-02.S85` |
| `REQ-CUST-ACAD-053` | MUST | The block *Ohne feste Zeit* above the week grid | `UP-03`, `UP-01`, `UP-04` | `UJ-15.S48`, `UJ-15.E35`, `UJ-16.S72`, `UJ-16.E72` |
| `REQ-CUST-ACAD-054` | MUST | Coaching appointments set by the coach (*Coaching-Termine*) | `UP-09`, `UP-04`, `UP-03`, `UP-01`, `UP-02` | `UJ-17.S90`, `UJ-17.E74`, `UJ-16.S56`, `UJ-16.S57`, `UJ-16.S58`, `UJ-16.S59`, `UJ-16.E46`, `UJ-16.E47`, `UJ-16.E48`, `UJ-15.S49`, `UJ-15.E36`, `UJ-13.S18`, `UJ-13.S20`, `UJ-17.E117`, `UJ-17.S150`, `UJ-16.S85`, `UJ-16.S86`, `UJ-16.S87`, `UJ-16.S92` |
| `REQ-CUST-ACAD-064` | MUST | An extra window for what lies outside the student's grid | `UP-01`, `UP-04`, `UP-14` | `UJ-15.S61`, `UJ-15.S63`, `UJ-15.E61`, `UJ-15.E63`, `UJ-16.S70`, `UJ-15.E22`, `UJ-16.S72`, `UJ-02.S100` |
| `REQ-CUST-ACAD-059` | MUST | Timetable of all offerings of an epoch | `UP-04`, `UP-03`, `UP-01`, `UP-09`, `UP-12` | `UJ-16.S67`, `UJ-15.S58`, `UJ-15.E57`, `UJ-17.S98`, `UJ-17.E96`, `UJ-02.S100`, `UJ-15.S70` |
| `REQ-CUST-ACAD-057` | MUST | The questions of the reflection as a setting | `UP-09`, `UP-03`, `UP-12`, `UP-04` | `UJ-17.S94`, `UJ-17.E94`, `UJ-17.E95`, `UJ-15.S32`, `UJ-15.S47` |
| `REQ-CUST-OPS-001` | MUST | One-tap absence | `UP-01`, `UP-04` | `UJ-03.S1`, `UJ-03.E2`, `UJ-03.E8`, `UJ-03.E15`, `UJ-03.S32`, `UJ-09.E56`, `UJ-03.S73`, `UJ-03.E73`, `UJ-09.S101` |
| `REQ-CUST-OPS-002` | MUST | Cascade | `UP-01`, `UP-04`..`UP-07` | `UJ-03.S1`, `UJ-03.E2`, `UJ-03.E4`, `UJ-03.E6`, `UJ-17.E35`, `UJ-03.S73` |
| `REQ-CUST-OPS-003` | MUST | Meal subscriptions | `UP-01`, `UP-05` | `UJ-03.S1`, `UJ-03.S2`, `UJ-03.S11`, `UJ-03.S12`, `UJ-03.E6`, `UJ-03.E12`, `UJ-03.S14`, `UJ-03.S15`, `UJ-03.S16`, `UJ-03.S17`, `UJ-03.E18`, `UJ-03.E19`, `UJ-03.S87`, `UJ-03.E87` |
| `REQ-CUST-OPS-004` | MUST | Cutoff vs. billing | `UP-01`, `UP-05`, `UP-08` | `UJ-03.S2`, `UJ-03.S11`, `UJ-03.S12`, `UJ-03.S13`, `UJ-03.E6`, `UJ-03.E11`, `UJ-03.E14`, `UJ-03.S15`, `UJ-03.S16`, `UJ-03.E16`, `UJ-03.E17`, `UJ-03.E18`, `UJ-03.S87`, `UJ-03.E87`, `UJ-03.E88` |
| `REQ-CUST-OPS-005` | MUST | Kitchen view | `UP-05` | `UJ-03.S1`, `UJ-03.S11`, `UJ-06.S1`, `UJ-03.S12`, `UJ-03.E1`, `UJ-03.S5`, `UJ-03.S9`, `UJ-03.S16`, `UJ-11.S6`, `UJ-03.S40`, `UJ-03.S87`, `UJ-03.S89` |
| `REQ-CUST-OPS-006` | MUST | Routes & stops | `UP-02`, `UP-06`, `UP-09` | `UJ-03.S3`, `UJ-03.E5`, `UJ-03.S33`, `UJ-03.S70`, `UJ-03.S71`, `UJ-03.S74`, `UJ-03.E70`, `UJ-03.E71` |
| `REQ-CUST-OPS-007` | MUST | Ride exceptions | `UP-01`, `UP-06`, `UP-12` | `UJ-09.S2`, `UJ-03.E5`, `UJ-03.S33`, `UJ-03.S32`, `UJ-03.E46`, `UJ-09.E47` |
| `REQ-CUST-OPS-008` | MUST | Driver manifest | `UP-06` | `UJ-03.S3`, `UJ-03.E7`, `UJ-03.S31`, `UJ-03.S36`, `UJ-03.E36`, `UJ-03.E37`, `UJ-03.S45`, `UJ-03.E45`, `UJ-03.E47`, `UJ-03.E48`, `UJ-03.S37`, `UJ-03.S38` |
| `REQ-CUST-OPS-009` | MUST | Trip-bound emergency numbers | `UP-06`, `UP-11` | `UJ-03.S3`, `UJ-07.E4`, `UJ-03.S31`, `UJ-03.S7`, `UJ-03.E37`, `UJ-03.S45` |
| `REQ-CUST-OPS-010` | MUST | Care booking | `UP-01`, `UP-07` | `UJ-03.S8`, `UJ-03.E9`, `UJ-03.E30`, `UJ-03.S32`, `UJ-03.S72`, `UJ-03.E72` |
| `REQ-CUST-OPS-011` | MUST | Pickup verification | `UP-07`, `UP-09` | `UJ-03.S4`, `UJ-03.E3`, `UJ-03.S30`, `UJ-09.E9`, `UJ-03.E38`, `UJ-03.E39`, `UJ-03.E46`, `UJ-03.S47`, `UJ-03.S48`, `UJ-09.E47`, `UJ-09.S46`, `UJ-09.S55`, `UJ-09.E56` |
| `REQ-CUST-ACAD-065` | MUST | Offerings of another time grid are marked | `UP-01`, `UP-04`, `UP-09` | `UJ-15.S62`, `UJ-15.E62`, `UJ-16.S71` |
| `REQ-CUST-ACAD-069` | MUST | Template of the year report | `UP-09` | `UJ-02.S80`, `UJ-02.S90`, `UJ-02.E16`, `UJ-02.E17`, `UJ-02.E89`, `UJ-02.E90`, `UJ-02.E93`, `UJ-02.S88`, `UJ-02.S124`, `UJ-02.S126` |
| `REQ-CUST-ACAD-070` | MUST | Sentence lists and placeholders | `UP-09`, `UP-04` | `UJ-02.S81`, `UJ-02.S83`, `UJ-02.S86`, `UJ-02.E93`, `UJ-02.E95` |
| `REQ-CUST-ACAD-071` | MUST | Writing one child's report together | `UP-04`, `UP-09` | `UJ-02.S82`, `UJ-02.E18`, `UJ-02.E80`, `UJ-02.E83`, `UJ-02.E91`, `UJ-02.E17` |
| `REQ-CUST-ACAD-072` | MUST | Feedback of modules and offerings in the year report | `UP-04` | `UJ-02.S84`, `UJ-02.S85`, `UJ-02.S86`, `UJ-02.E16`, `UJ-02.E81`, `UJ-02.E18` |
| `REQ-CUST-ACAD-073` | MUST | What is still open, the timeline and the overview | `UP-04`, `UP-07`, `UP-09` | `UJ-02.S87`, `UJ-02.S88`, `UJ-02.S89`, `UJ-02.S90`, `UJ-02.S92`, `UJ-02.E82`, `UJ-02.E84`, `UJ-02.E91`, `UJ-02.E92`, `UJ-02.S124` |
| `REQ-CUST-ACAD-074` | MUST | Second reading (*Gegenlesen*) | `UP-04`, `UP-09` | `UJ-02.S90`, `UJ-02.S91`, `UJ-02.E85`, `UJ-02.S122`, `UJ-02.S123`, `UJ-02.E111`, `UJ-02.E112` |
| `REQ-CUST-ACAD-075` | MUST | Finished report: frozen, for the family, on paper | `UP-04`, `UP-01`, `UP-09`, `UP-12`, `UP-14` | `UJ-02.S93`, `UJ-02.S94`, `UJ-02.S95`, `UJ-02.E82`, `UJ-02.E86`, `UJ-02.E87`, `UJ-02.E88`, `UJ-02.E92`, `UJ-02.E97`, `UJ-02.S129`, `UJ-02.E114` |
| `REQ-CUST-ACAD-076` | MUST | Year report as one running text | `UP-04`, `UP-09` | `UJ-02.S18`, `UJ-02.S96`, `UJ-02.E94`, `UJ-02.S125` |
| `REQ-CUST-ACAD-077` | MUST | Fields by subject, self modules and extra fields | `UP-04` | `UJ-02.S17`, `UJ-02.S97`, `UJ-02.E96` |
| `REQ-CUST-ACAD-078` | MUST | Module overview enclosed with the year report | `UP-04`, `UP-01` | `UJ-02.S98`, `UJ-02.S128`, `UJ-02.E113` |
| `REQ-CUST-ACAD-080` | MUST | The next school year in preparation | `UP-09`, `UP-12` | `UJ-07.S3`, `UJ-07.S6`, `UJ-07.S20`, `UJ-07.S22`, `UJ-07.S28`, `UJ-07.S33`, `UJ-07.E22`, `UJ-07.E27`, `UJ-07.E29` |
| `REQ-CUST-ACAD-081` | MUST | The proposal, changed for one child, a group or many | `UP-09`, `UP-12` | `UJ-07.S3`, `UJ-07.S6`, `UJ-07.S20`, `UJ-07.S21`, `UJ-07.S22`, `UJ-07.S34`, `UJ-07.E3`, `UJ-07.E22`, `UJ-07.E23`, `UJ-07.E24` |
| `REQ-CUST-ACAD-082` | MUST | *Noch offen* before the release | `UP-09` | `UJ-07.S21`, `UJ-07.S22`, `UJ-07.S24`, `UJ-07.E3`, `UJ-07.E23`, `UJ-07.E26`, `UJ-07.E30`, `UJ-07.E31`, `UJ-07.E34`, `UJ-07.E36`, `UJ-07.E37` |
| `REQ-CUST-ACAD-083` | MUST | Release of the school year, one notice per person | `UP-09`, `UP-01`, `UP-02`, `UP-03`, `UP-04` | `UJ-07.S25`, `UJ-07.S26`, `UJ-07.S27`, `UJ-07.S35`, `UJ-07.S36`, `UJ-07.E3`, `UJ-07.E5`, `UJ-07.E7`, `UJ-07.E24`, `UJ-07.E25`, `UJ-07.E26`, `UJ-07.E28` |
| `REQ-CUST-ACAD-084` | MUST | Epochs and enrolment of the next school year | `UP-09`, `UP-04`, `UP-03` | `UJ-07.S31`, `UJ-07.S32`, `UJ-07.E34`, `UJ-07.E35` |
| `REQ-CUST-ACAD-085` | MUST | Who enrols, set for each level | `UP-09`, `UP-04`, `UP-01`, `UP-03` | `UJ-02.S101`, `UJ-02.S102`, `UJ-02.S103`, `UJ-02.E101` |
| `REQ-CUST-ACAD-086` | MUST | The student's own text in the study time | `UP-03`, `UP-04`, `UP-01`, `UP-09` | `UJ-02.S104`, `UJ-02.S105`, `UJ-02.S106`, `UJ-02.E104` |
| `REQ-CUST-ACAD-087` | MUST | Her own enrolments in the timetable of all offerings | `UP-03`, `UP-01`, `UP-09` | `UJ-02.S111` |
| `REQ-CUST-ACAD-088` | MUST | The *Modulform* of an offering | `UP-04`, `UP-09`, `UP-03`, `UP-01` | `UJ-02.S112`, `UJ-02.S113`, `UJ-02.E106` |
| `REQ-CUST-ACAD-089` | MUST | Who is free in a time window | `UP-04`, `UP-09`, `UP-12`, `UP-01` | `UJ-02.S114`, `UJ-02.S115`, `UJ-02.S119`, `UJ-02.E107` |
| `REQ-CUST-ACAD-090` | MUST | Priority of grades for limited places | `UP-04`, `UP-09`, `UP-03`, `UP-01` | `UJ-02.S116`, `UJ-02.S117`, `UJ-02.E108` |
| `REQ-CUST-ACAD-091` | MUST | Overview of the week plans, all of them in one file | `UP-04`, `UP-09`, `UP-12`, `UP-01` | `UJ-16.S81`, `UJ-16.S82`, `UJ-16.S83`, `UJ-16.S84`, `UJ-16.E81`, `UJ-16.E82` |
| `REQ-CUST-ACAD-095` | MUST | Week plan: levels and template | `UP-09`, `UP-04` | `UJ-16.S100`, `UJ-16.S108`, `UJ-16.E103` |
| `REQ-CUST-ACAD-096` | MUST | Making a week plan: areas, tasks, open tasks, draft and release, one task for several children | `UP-04`, `UP-09`, `UP-03` | `UJ-16.S102`, `UJ-16.S104`, `UJ-16.S106`, `UJ-16.S108`, `UJ-16.E102` |
| `REQ-CUST-ACAD-097` | MUST | Working with a week plan: ticks, own tasks, the look back and hiding it | `UP-03`, `UP-04`, `UP-01` | `UJ-15.S90`, `UJ-15.S91`, `UJ-15.S92`, `UJ-16.S103`, `UJ-16.S105`, `UJ-16.E101` |
| `REQ-CUST-ACAD-098` | MUST | Who reads the week plans; the overview of the team with what is missing | `UP-04`, `UP-07`, `UP-01`, `UP-09`, `UP-12` | `UJ-16.S101`, `UJ-16.E100` |
| `REQ-CUST-ACAD-099` | MUST | Week plans on paper, large, compact and empty, and all plans of a child as one file | `UP-04`, `UP-01`, `UP-03`, `UP-09` | `UJ-16.S107`, `UJ-16.S109`, `UJ-16.E104` |
| `REQ-CUST-ACAD-100` | MUST | How long week plans stay after a child has left | `UP-09`, `UP-01` | `UJ-16.S109`, `UJ-16.E105` |
| `REQ-CUST-ACAD-101` | MUST | End of the year report: place, date, line and signature | `UP-09`, `UP-04`, `UP-01` | `UJ-02.S120`, `UJ-02.S121`, `UJ-02.S126`, `UJ-02.E109`, `UJ-02.E110` |
| `REQ-CUST-ACAD-102` | MUST | Explanation of the module overview | `UP-09`, `UP-03`, `UP-04` | `UJ-17.S215`, `UJ-17.E217`, `UJ-02.S127`, `UJ-02.S128`, `UJ-02.E113` |
| `REQ-CUST-ACAD-103` | MUST | What the school asks for a completion | `UP-09`, `UP-04` | `UJ-17.S215`, `UJ-17.E217`, `UJ-14.S44` |
| `REQ-CUST-ACAD-104` | MUST | Offerings copied with their enrolments | `UP-09`, `UP-04`, `UP-01` | `UJ-14.S46`, `UJ-14.E39`, `UJ-17.S216`, `UJ-17.S217`, `UJ-17.S219`, `UJ-17.E218`, `UJ-17.E219`, `UJ-17.E222`, `UJ-17.E223` |
| `REQ-CUST-ACAD-105` | MUST | An epoch is copied once, by whom the school names | `UP-09`, `UP-04` | `UJ-17.S216`, `UJ-17.S217`, `UJ-17.S218`, `UJ-17.E220`, `UJ-17.E221` |
| `REQ-CUST-ACAD-106` | MUST | The offerings of a module by epoch | `UP-04` | `UJ-14.S45`, `UJ-14.S46` |
| `REQ-CUST-ACAD-110` | MUST | Special days (*Spezialtage*) | `UP-09`, `UP-01` | `UJ-17.S230`, `UJ-17.S235`, `UJ-17.E231`, `UJ-17.E232`, `UJ-17.E235` |
| `REQ-CUST-ACAD-111` | MUST | Offerings of a special day | `UP-04`, `UP-09` | `UJ-17.S231`, `UJ-17.E232`, `UJ-17.E235` |
| `REQ-CUST-ACAD-112` | MUST | Enrolment in a special day | `UP-01`, `UP-04` | `UJ-17.S232`, `UJ-17.S234`, `UJ-17.E233`, `UJ-17.E238` |
| `REQ-CUST-ACAD-113` | MUST | What takes place on a day | `UP-01`, `UP-04`, `UP-09` | `UJ-17.S232`, `UJ-17.S234`, `UJ-17.S235`, `UJ-17.E230`, `UJ-17.E231`, `UJ-17.E236` |
| `REQ-CUST-ACAD-114` | MUST | A usual offering whose teacher is away | `UP-09`, `UP-04` | `UJ-17.S233`, `UJ-17.E234`, `UJ-17.E236`, `UJ-17.E237` |
| `REQ-CUST-OPS-012` | MUST | Substitution (*Stellvertretung*) | `UP-09`, `UP-04`, `UP-11` | `UJ-07.S2`, `UJ-07.E2`, `UJ-07.E4` |
| `REQ-CUST-OPS-013` | SHOULD | Menu & allergens | `UP-05`, `UP-01` | `UJ-03.S5` |
| `REQ-CUST-OPS-014` | SHOULD | Staff & guest meals | `UP-05`, `UP-04`, `UP-08`, `UP-12` | `UJ-03.S9`, `UJ-05.S19`, `UJ-05.E20`, `UJ-03.E11`, `UJ-03.E17`, `UJ-05.S41`, `UJ-03.S40`, `UJ-03.E40`, `UJ-03.S90`, `UJ-03.E87`, `UJ-03.E88` |
| `REQ-CUST-OPS-015` | SHOULD | Bus delay notice | `UP-06`, `UP-02`, `UP-01` | `UJ-03.S6`, `UJ-03.E31`, `UJ-03.S32`, `UJ-03.S38` |
| `REQ-CUST-OPS-016` | MUST | Printable fallbacks | `UP-12`, `UP-05`, `UP-06` | `UJ-03.S7`, `UJ-09.S5`, `UJ-03.E10`, `UJ-03.S45`, `UJ-03.S48` |
| `REQ-CUST-OPS-017` | SHOULD | Ad-hoc & holiday care | `UP-01`, `UP-07` | `UJ-03.S10`, `UJ-03.E30`, `UJ-03.E9`, `UJ-03.S72` |
| `REQ-CUST-OPS-018` | MUST | One-time import of the meal subscriptions | `UP-09`, `UP-01` | `UJ-03.S14`, `UJ-03.E13` |
| `REQ-CUST-OPS-019` | MUST | Chore lists (*Ämtli*) | `UP-04`, `UP-01`, `UP-02`, `UP-09` | `UJ-19.S1`, `UJ-19.S2`, `UJ-19.S3`, `UJ-19.S20`, `UJ-19.E1`, `UJ-19.E2`, `UJ-19.E23`, `UJ-19.E28`, `UJ-19.E29`, `UJ-19.S21` |
| `REQ-CUST-OPS-020` | MUST | Transport pass lists (*Abo-Listen*) | `UP-12`, `UP-09`, `UP-04`, `UP-01`, `UP-02` | `UJ-19.S4`, `UJ-19.S5`, `UJ-19.S6`, `UJ-19.E3`, `UJ-19.E4`, `UJ-19.E32`, `UJ-19.E33` |
| `REQ-CUST-COMM-001` | MUST | Announcements & letters (*Elternbriefe*) | `UP-04`, `UP-01`, `UP-02` | `UJ-04.S1`, `UJ-04.S9`, `UJ-04.E3`, `UJ-04.S41`, `UJ-04.S5`, `UJ-04.S52`, `UJ-04.S53`, `UJ-04.S54`, `UJ-04.S62`, `UJ-04.E51`, `UJ-04.E52` |
| `REQ-CUST-OPS-021` | MUST | Lunch list, week and day | `UP-05`, `UP-04`, `UP-07` | `UJ-03.S88`, `UJ-03.S89` |
| `REQ-CUST-COMM-002` | MUST | Events & camps | `UP-04`, `UP-01`, `UP-03` | `UJ-04.S1`, `UJ-04.E8`, `UJ-04.S41`, `UJ-04.S52`, `UJ-04.E50`, `UJ-17.S213` |
| `REQ-CUST-COMM-003` | MUST | 1:1 threads, no group chats | `UP-01`, `UP-04` | `UJ-04.S2`, `UJ-04.E7`, `UJ-04.S8`, `UJ-04.E60` |
| `REQ-CUST-COMM-004` | MUST | Quiet hours with duty bypass | `UP-01`, `UP-04`, `UP-07` | `UJ-04.S2`, `UJ-04.E5`, `UJ-04.S40`, `UJ-04.S60`, `UJ-04.S61` |
| `REQ-CUST-COMM-005` | MUST | Portal + privacy-safe email; changes are always communicated | `UP-01`, `UP-02`, `UP-03`, `UP-04`, `UP-09`, `UP-14` | `UJ-11.S17`, `UJ-17.S8`, `UJ-17.S18`, `UJ-17.S27`, `UJ-14.E12`, `UJ-16.S3`, `UJ-04.S1`, `UJ-11.E13`, `UJ-15.E6`, `UJ-03.E1`, `UJ-11.E14`, `UJ-11.E15`, `UJ-17.S49`, `UJ-17.S55`, `UJ-11.E18`, `UJ-18.S5`, `UJ-18.E9`, `UJ-19.S1`, `UJ-19.S7`, `UJ-19.S11`, `UJ-03.S11`, `UJ-03.S15`, `UJ-18.S11`, `UJ-18.S13`, `UJ-18.S41`, `UJ-02.S1`, `UJ-02.S4`, `UJ-02.S6`, `UJ-02.S32`, `UJ-06.E5`, `UJ-11.S4`, `UJ-11.S41`, `UJ-03.S30`, `UJ-03.S6`, `UJ-03.E6`, `UJ-09.S12`, `UJ-04.S41`, `UJ-04.S42`, `UJ-04.S9`, `UJ-08.S30`, `UJ-05.S4`, `UJ-05.S15`, `UJ-05.E6`, `UJ-15.S46`, `UJ-15.E32`, `UJ-16.S55`, `UJ-03.E36`, `UJ-03.E37`, `UJ-09.S43`, `UJ-09.S44`, `UJ-03.S46`, `UJ-09.S48`, `UJ-09.S55`, `UJ-02.S85`, `UJ-02.S91`, `UJ-02.S94`, `UJ-02.E84`, `UJ-06.S60`, `UJ-03.S71`, `UJ-03.E70`, `UJ-03.S73`, `UJ-11.S70` |
| `REQ-CUST-COMM-006` | MUST | Conference booking | `UP-01`, `UP-04`, `UP-12` | `UJ-04.S3`, `UJ-04.E1`, `UJ-04.S42`, `UJ-04.S50`, `UJ-04.S51`, `UJ-04.S93`, `UJ-04.E90` |
| `REQ-CUST-COMM-007` | MUST | Separated parents | `UP-02`, `UP-04` | `UJ-04.S10`, `UJ-04.E9`, `UJ-04.E93` |
| `REQ-CUST-COMM-008` | MUST | Child calendar | `UP-01`, `UP-03` | `UJ-04.S4`, `UJ-04.S63`, `UJ-03.S1`, `UJ-15.S16`, `UJ-15.E7` |
| `REQ-CUST-COMM-009` | MUST | Calendar export (iCal) | `UP-01`, `UP-03`, `UP-04` | `UJ-04.S4`, `UJ-04.S63`, `UJ-11.S11`, `UJ-15.S18`, `UJ-15.S19`, `UJ-16.S14`, `UJ-17.S44`, `UJ-04.E2`, `UJ-15.E9`, `UJ-15.E67` |
| `REQ-CUST-COMM-010` | MUST | Languages & bounces | `UP-02`, `UP-09` | `UJ-05.S4`, `UJ-05.S11`, `UJ-05.S14`, `UJ-05.S20`, `UJ-07.S1`, `UJ-11.S13`, `UJ-17.S14`, `UJ-17.S16`, `UJ-17.E22`, `UJ-19.S10`, `UJ-05.S7`, `UJ-17.S21`, `UJ-17.E9`, `UJ-08.S1`, `UJ-08.S3`, `UJ-06.S5`, `UJ-05.S39` |
| `REQ-CUST-COMM-011` | MUST | Notification preferences | `UP-01` | `UJ-04.S7`, `UJ-09.S1`, `UJ-09.S5`, `UJ-11.S10`, `UJ-11.E10`, `UJ-03.S46` |
| `REQ-CUST-COMM-012` | SHOULD | Web Push (opt-in per device) | `UP-01` | `UJ-04.S11`, `UJ-04.E6`, `UJ-11.S1`, `UJ-03.S46` |
| `REQ-CUST-COMM-013` | MUST | Photo consent | `UP-04`, `UP-01` | `UJ-04.S5`, `UJ-04.S55`, `UJ-04.S56`, `UJ-04.E10`, `UJ-04.E3`, `UJ-04.E54`, `UJ-04.E55` |
| `REQ-CUST-COMM-014` | SHOULD | Attachments & out-of-office | `UP-04`, `UP-01` | `UJ-04.S8`, `UJ-04.E4`, `UJ-04.S40` |
| `REQ-CUST-COMM-015` | SHOULD | Volunteer shifts (*Elternmitarbeit*) | `UP-09`, `UP-01`, `UP-08` | `UJ-04.S6`, `UJ-04.E40` |
| `REQ-CUST-COMM-016` | COULD | Parent council channel | `UP-01`, `UP-09` | `UJ-04.E7` |
| `REQ-CUST-COMM-017` | MUST | Phone numbers of the parents, so the children can arrange to meet | `UP-01`, `UP-02` | `UJ-04.S12`, `UJ-04.S64`, `UJ-04.E11`, `UJ-04.E53`, `UJ-04.E61`, `UJ-10.S51` |
| `REQ-CUST-COMM-018` | MUST | Serial letters (*Serienbriefe*) | `UP-12`, `UP-09`, `UP-01`, `UP-14` | `UJ-19.S10`, `UJ-19.S11`, `UJ-19.S12`, `UJ-19.S13`, `UJ-19.E8`, `UJ-19.E9`, `UJ-19.E10`, `UJ-19.E11`, `UJ-19.E12`, `UJ-19.E19`, `UJ-19.E21`, `UJ-19.E24`, `UJ-19.S19`, `UJ-19.E26`, `UJ-19.E27` |
| `REQ-CUST-COMM-019` | MUST | The phone numbers of the parents for the team | `UP-04`, `UP-09`, `UP-12` | `UJ-04.S64`, `UJ-04.E11` |
| `REQ-CUST-COMM-020` | MUST | The dates of the school year, by site and level | `UP-09`, `UP-12`, `UP-04`, `UP-01`, `UP-03` | `UJ-17.S142`, `UJ-17.S143`, `UJ-17.S144`, `UJ-17.S146`, `UJ-17.E142`, `UJ-17.E143`, `UJ-17.E144` |
| `REQ-CUST-COMM-021` | MUST | A date moves, is cancelled or goes into the next school year | `UP-09`, `UP-01`, `UP-04` | `UJ-17.S145`, `UJ-17.S146`, `UJ-17.S147`, `UJ-17.S156`, `UJ-17.E143`, `UJ-17.E147` |
| `REQ-CUST-COMM-022` | MUST | Which family has the letter with the dates | `UP-12`, `UP-09` | `UJ-17.S148`, `UJ-17.S155`, `UJ-17.E144` |
| `REQ-CUST-COMM-023` | MUST | Holidays from a calendar file | `UP-12`, `UP-09`, `UP-01` | `UJ-17.S152`, `UJ-17.S153`, `UJ-17.E146`, `UJ-17.E147` |
| `REQ-CUST-COMM-024` | MUST | The letter with the dates | `UP-09`, `UP-12` | `UJ-17.S154`, `UJ-17.S155`, `UJ-17.E147`, `UJ-17.E148` |
| `REQ-CUST-COMM-025` | MUST | Rounds of conferences: templates, teams, blocked times, invitation | `UP-12`, `UP-09`, `UP-04`, `UP-07` | `UJ-04.S90`, `UJ-04.S91`, `UJ-04.E90`, `UJ-04.E92` |
| `REQ-CUST-COMM-026` | MUST | How a family answers a round; reminder and assignment | `UP-01`, `UP-02`, `UP-04` | `UJ-04.S92`, `UJ-04.S93`, `UJ-04.S94`, `UJ-04.E91` |
| `REQ-CUST-COMM-027` | MUST | The list of a round, its PDF, and what stays of a conference | `UP-12`, `UP-04`, `UP-07` | `UJ-04.S91`, `UJ-04.S94`, `UJ-04.E92`, `UJ-04.E93` |
| `REQ-CUST-COMM-028` | MUST | Notes of a conference, internal and for the parents | `UP-04`, `UP-09`, `UP-01`, `UP-02`, `UP-12`, `UP-07` | `UJ-04.S95`, `UJ-04.S96`, `UJ-04.E94`, `UJ-04.E95`, `UJ-04.E96`, `UJ-04.E97` |
| `REQ-CUST-COMM-029` | MUST | Short talks, also right after a call | `UP-04`, `UP-02` | `UJ-04.S97`, `UJ-04.E95`, `UJ-04.E96`, `UJ-04.E97` |
| `REQ-CUST-COMM-030` | MUST | Who of the team is there on a date | `UP-12`, `UP-09`, `UP-04`, `UP-01` | `UJ-17.S183`, `UJ-17.S184`, `UJ-17.E165`, `UJ-17.E166` |
| `REQ-CUST-COMM-031` | MUST | Templates of letters, and who signs | `UP-09`, `UP-04` | `UJ-19.S50`, `UJ-19.E50`, `UJ-19.E52`, `UJ-11.S71`, `UJ-11.E66` |
| `REQ-CUST-COMM-032` | MUST | A letter about a child | `UP-12`, `UP-09` | `UJ-19.S51`, `UJ-19.E50`, `UJ-19.E51` |
| `REQ-CUST-COMM-033` | MUST | A child who comes for a trial | `UP-12`, `UP-09` | `UJ-19.S52`, `UJ-19.E52` |
| `REQ-CUST-COMM-034` | MUST | Letters for the parents | `UP-01`, `UP-02`, `UP-12` | `UJ-19.S53`, `UJ-19.E50` |
| `REQ-CUST-COMM-035` | MUST | The communes of the children | `UP-12`, `UP-09`, `UP-02` | `UJ-19.S54`, `UJ-19.E53` |
| `REQ-CUST-COMM-036` | MUST | The yearly confirmations for the communes | `UP-12`, `UP-09` | `UJ-19.S55`, `UJ-19.E53`, `UJ-19.E55` |
| `REQ-CUST-COMM-037` | MUST | Sending to a commune | `UP-12`, `UP-09` | `UJ-19.S55`, `UJ-19.S57`, `UJ-19.E53`, `UJ-19.E54` |
| `REQ-CUST-COMM-038` | MUST | Who enters or leaves during the year | `UP-12` | `UJ-19.S56`, `UJ-19.E55` |
| `REQ-CUST-COMM-039` | MUST | The parents get a copy | `UP-02`, `UP-12` | `UJ-19.S57`, `UJ-19.E53` |
| `REQ-CUST-FIN-001` | MUST | Family finance view | `UP-01`, `UP-02` | `UJ-05.S1`, `UJ-05.S2`, `UJ-05.S14`, `UJ-05.E4`, `UJ-05.S8`, `UJ-05.S9`, `UJ-05.S11`, `UJ-05.S17`, `UJ-05.S19`, `UJ-05.E11`, `UJ-05.E12`, `UJ-05.E6` |
| `REQ-CUST-FIN-002` | MUST | Tariffs & split debtors | `UP-08`, `UP-02` | `UJ-05.S1`, `UJ-05.S15`, `UJ-03.S13`, `UJ-05.E6`, `UJ-05.E12`, `UJ-05.E19`, `UJ-05.S4`, `UJ-08.S5` |
| `REQ-CUST-FIN-003` | MUST | Variable charges | `UP-08` | `UJ-05.S1`, `UJ-05.E8`, `UJ-05.S19`, `UJ-05.E20` |
| `REQ-CUST-FIN-004` | MUST | QR-bill PDF | `UP-08`, `UP-01`, `UP-02` | `UJ-05.S1`, `UJ-05.E2`, `UJ-05.S4`, `UJ-05.S6`, `UJ-05.S19`, `UJ-05.S31`, `UJ-05.E32` |
| `REQ-CUST-FIN-005` | MUST | Type S addresses | `UP-02`, `UP-08` | `UJ-05.S1`, `UJ-07.S1`, `UJ-05.E11`, `UJ-10.S1` |
| `REQ-CUST-FIN-006` | MUST | Bank reconciliation | `UP-08`, `UP-01`, `UP-02` | `UJ-05.S2`, `UJ-05.S17`, `UJ-05.E1`, `UJ-05.E5`, `UJ-05.E15`, `UJ-05.S8` |
| `REQ-CUST-FIN-007` | MUST | Dunning | `UP-08` | `UJ-05.S11`, `UJ-05.S6`, `UJ-05.S14`, `UJ-05.S20`, `UJ-05.E13`, `UJ-05.E21` |
| `REQ-CUST-FIN-008` | MUST | Accounting export | `UP-08` | `UJ-05.S3`, `UJ-05.E10`, `UJ-05.E31`, `UJ-05.S40`, `UJ-05.S41` |
| `REQ-CUST-FIN-009` | MUST | 10-year archive (GeBüV) | `UP-08`, `UP-09` | `UJ-05.S1`, `UJ-05.E3`, `UJ-05.S2`, `UJ-05.S3`, `UJ-05.S9` |
| `REQ-CUST-FIN-010` | MUST | Credit notes & exact splits | `UP-08`, `UP-02` | `UJ-05.S4`, `UJ-05.S9`, `UJ-05.E3` |
| `REQ-CUST-FIN-011` | MUST | Fees & deposits | `UP-13`, `UP-08` | `UJ-08.S4`, `UJ-10.S4`, `UJ-10.E8`, `UJ-08.S32` |
| `REQ-CUST-FIN-012` | MUST | Pro rata & notice | `UP-01`, `UP-08` | `UJ-10.S4`, `UJ-03.S13`, `UJ-10.E7`, `UJ-05.E13`, `UJ-03.S15`, `UJ-05.S15`, `UJ-05.E19`, `UJ-10.S30`, `UJ-08.S3` |
| `REQ-CUST-FIN-013` | MUST | Credits & refunds | `UP-08`, `UP-01` | `UJ-05.S8`, `UJ-05.S16`, `UJ-05.E7`, `UJ-05.E18`, `UJ-05.S17`, `UJ-05.E15`, `UJ-05.S40`, `UJ-05.E43`, `UJ-05.E44` |
| `REQ-CUST-FIN-014` | MUST | Income-based tuition | `UP-02`, `UP-08` | `UJ-05.S5`, `UJ-05.E22` |
| `REQ-CUST-FIN-015` | SHOULD | Payment plans | `UP-08`, `UP-02` | `UJ-05.S6` |
| `REQ-CUST-FIN-016` | MUST | Childcare cost certificate | `UP-01`, `UP-02`, `UP-08` | `UJ-05.S7`, `UJ-05.E23`, `UJ-05.S39`, `UJ-05.E41`, `UJ-05.E42`, `UJ-05.E44` |
| `REQ-CUST-FIN-017` | COULD | Debt collection dossier | `UP-08` | `UJ-05.S10` |
| `REQ-CUST-FIN-018` | COULD | eBill | `UP-08` | `UJ-05.E9` |
| `REQ-CUST-FIN-019` | MUST | Year-end deferral report | `UP-08` | `UJ-05.S12`, `UJ-05.E14`, `UJ-05.S40` |
| `REQ-CUST-FIN-020` | MUST | Office overviews | `UP-08` | `UJ-05.S13`, `UJ-05.E17`, `UJ-05.S40` |
| `REQ-CUST-FIN-021` | MUST | One-time import of the open year's ledger | `UP-08` | `UJ-05.S18`, `UJ-05.E16`, `UJ-05.E24`, `UJ-05.E25`, `UJ-05.S41` |
| `REQ-CUST-GOV-001` | MUST | Invitation-only, five login methods | `UP-01`..`UP-10` | `UJ-01.S1`, `UJ-01.S2`, `UJ-01.S3`, `UJ-01.S5`, `UJ-01.S6`, `UJ-01.S7`, `UJ-01.S8`, `UJ-01.S9`, `UJ-01.S10`, `UJ-01.S12`, `UJ-11.S12`, `UJ-11.S14`, `UJ-11.S18`, `UJ-11.S46`, `UJ-11.S47`, `UJ-01.E1`, `UJ-01.E6`, `UJ-01.E7`, `UJ-01.E8`, `UJ-01.E9`, `UJ-01.E10`, `UJ-01.E11`, `UJ-11.E11`, `UJ-11.S5`, `UJ-11.E50` |
| `REQ-CUST-GOV-002` | MUST | Document repository | `UP-04`, `UP-01`, `UP-09` | `UJ-06.S3`, `UJ-06.E8`, `UJ-10.S4` |
| `REQ-CUST-GOV-003` | MUST | Emergency contacts | `UP-01`, `UP-04`, `UP-06`, `UP-12` | `UJ-06.S1`, `UJ-09.S1`, `UJ-03.S3`, `UJ-07.E4`, `UJ-06.S20`, `UJ-03.S30`, `UJ-09.E30`, `UJ-06.S26`, `UJ-09.S41`, `UJ-03.E39`, `UJ-06.S28`, `UJ-09.S45`, `UJ-06.E32`, `UJ-09.E47`, `UJ-06.S60`, `UJ-17.S122`, `UJ-17.E121` |
| `REQ-CUST-GOV-004` | MUST | Health data with separate consent | `UP-01`, `UP-03` | `UJ-06.S1`, `UJ-06.S2`, `UJ-06.E4`, `UJ-06.E5`, `UJ-06.S21`, `UJ-06.E21`, `UJ-02.E34`, `UJ-06.S26`, `UJ-06.S27`, `UJ-06.E26`, `UJ-09.S9`, `UJ-03.S7`, `UJ-06.S30`, `UJ-06.E30`, `UJ-06.S28`, `UJ-06.S29`, `UJ-06.E28`, `UJ-06.E31`, `UJ-06.S60`, `UJ-06.E60`, `UJ-06.E63`, `UJ-06.E64`, `UJ-06.E20`, `UJ-06.S61`, `UJ-06.E61` |
| `REQ-CUST-GOV-005` | MUST | Health-data access log & export | `UP-10`, `UP-01` | `UJ-06.S1`, `UJ-06.S3`, `UJ-06.E2`, `UJ-06.E6`, `UJ-06.S21`, `UJ-06.E20`, `UJ-02.E8`, `UJ-02.S32`, `UJ-06.S26`, `UJ-06.S27`, `UJ-06.E27`, `UJ-06.S30`, `UJ-06.S28`, `UJ-06.S60`, `UJ-06.S83` |
| `REQ-CUST-GOV-006` | MUST | M365 only from the M365 grade, only with consent | `UP-03`, `UP-09` | `UJ-06.S2`, `UJ-06.E4`, `UJ-06.S42` |
| `REQ-CUST-GOV-007` | SHOULD | OS class teams | `UP-09`, `UP-03`, `UP-04` | `UJ-06.S2` |
| `REQ-CUST-GOV-008` | MUST | M365 data minimisation | `UP-03`, `UP-10` | `UJ-06.S2`, `UJ-06.E9`, `UJ-06.S5` |
| `REQ-CUST-GOV-009` | MUST | Day-1 import | `UP-09` | `UJ-07.S1`, `UJ-13.S1`, `UJ-17.S11`, `UJ-17.S12`, `UJ-17.S13`, `UJ-17.S14`, `UJ-17.S15`, `UJ-03.S14`, `UJ-05.S18`, `UJ-07.E1`, `UJ-13.E1`, `UJ-17.E2`, `UJ-17.E3`, `UJ-17.E5`, `UJ-17.E11`, `UJ-03.E13`, `UJ-05.E16`, `UJ-13.S16`, `UJ-07.E32` |
| `REQ-CUST-GOV-010` | MUST | Guardian & custody changes | `UP-14`, `UP-02`, `UP-09` | `UJ-10.S2`, `UJ-10.S3`, `UJ-04.E3`, `UJ-09.E2`, `UJ-10.E5`, `UJ-04.E11`, `UJ-04.E60`, `UJ-10.S52` |
| `REQ-CUST-GOV-011` | MUST | Self-service contact data | `UP-02`, `UP-14`, `UP-08` | `UJ-10.S1`, `UJ-10.E2` |
| `REQ-CUST-GOV-012` | MUST | Account security self-service | `UP-01`, `UP-04`, `UP-09`, `UP-12` | `UJ-11.S1`, `UJ-11.S3`, `UJ-11.S9`, `UJ-11.S16`, `UJ-11.E1`, `UJ-11.E2`, `UJ-11.S18`, `UJ-11.S46`, `UJ-11.E46`, `UJ-11.E47`, `UJ-11.E48`, `UJ-11.S40`, `UJ-11.E41`, `UJ-11.E5` |
| `REQ-CUST-GOV-013` | MUST | Staff lifecycle | `UP-09`, `UP-04`, `UP-11` | `UJ-11.S4`, `UJ-11.E4`, `UJ-11.S41`, `UJ-11.E40`, `UJ-11.S49`, `UJ-11.E49`, `UJ-11.E61`, `UJ-07.E36` |
| `REQ-CUST-GOV-014` | MUST | Retention, deletion, rectification (Art. 6, 32 nDSG) | `UP-01`, `UP-10` | `UJ-06.S4`, `UJ-10.S5`, `UJ-08.E3`, `UJ-08.S7`, `UJ-06.S40`, `UJ-06.S41` |
| `REQ-CUST-GOV-015` | MUST | Administrative audit trail | `UP-09`, `UP-10` | `UJ-17.S25`, `UJ-17.S5`, `UJ-17.S18`, `UJ-02.S9`, `UJ-16.S5`, `UJ-10.S1`, `UJ-11.S3`, `UJ-11.S7`, `UJ-17.E6`, `UJ-17.E12`, `UJ-18.S2`, `UJ-18.E11`, `UJ-05.S5`, `UJ-05.S12`, `UJ-05.S13`, `UJ-18.S1`, `UJ-18.S7`, `UJ-18.S14`, `UJ-18.S19`, `UJ-18.S40`, `UJ-11.S4`, `UJ-11.S40`, `UJ-11.S41`, `UJ-02.E1`, `UJ-02.S30`, `UJ-02.E17`, `UJ-02.S31`, `UJ-10.S3`, `UJ-10.S4`, `UJ-10.S30`, `UJ-06.S4`, `UJ-06.S5`, `UJ-06.S40`, `UJ-07.S5`, `UJ-07.S7`, `UJ-12.S6`, `UJ-17.S21`, `UJ-17.S44`, `UJ-02.S36`, `UJ-02.E36`, `UJ-02.S80`, `UJ-06.S61`, `UJ-10.S50`, `UJ-10.E50`, `UJ-07.S21` |
| `REQ-CUST-GOV-016` | MUST | Operator separation | `UP-15`, `UP-09` | `UJ-12.S1`, `UJ-11.S16`, `UJ-12.E7` |
| `REQ-CUST-GOV-017` | SHOULD | Breach response (Art. 24 nDSG) | `UP-10`, `UP-15` | `UJ-12.S6` |
| `REQ-CUST-GOV-018` | SHOULD | Processing register & privacy notice (Art. 12, 19 nDSG) | `UP-10`, `UP-09` | `UJ-06.S5` |
| `REQ-CUST-GOV-019` | COULD | Age of majority | `UP-09` | `UJ-10.E6` |
| `REQ-CUST-GOV-020` | MUST | Paired shared devices | `UP-09`, `UP-05`, `UP-07` | `UJ-11.S6`, `UJ-11.E6`, `UJ-11.E26`, `UJ-11.E27`, `UJ-06.S30`, `UJ-06.E30`, `UJ-06.S29`, `UJ-06.E28`, `UJ-11.E28` |
| `REQ-CUST-GOV-021` | MUST | Overrides instead of blocks | `UP-09`, `UP-04`, `UP-12`, `UP-08` | `UJ-02.E1`, `UJ-02.E4`, `UJ-02.E6`, `UJ-03.E8`, `UJ-03.E9`, `UJ-04.E8`, `UJ-05.E6`, `UJ-05.E10`, `UJ-05.E7`, `UJ-05.E12`, `UJ-05.E15`, `UJ-07.E3`, `UJ-08.E5`, `UJ-13.E1`, `UJ-14.E2`, `UJ-14.E4`, `UJ-15.E1`, `UJ-15.E2`, `UJ-16.E4`, `UJ-16.E6`, `UJ-17.S27`, `UJ-17.S38`, `UJ-17.S45`, `UJ-17.S46`, `UJ-17.E14`, `UJ-17.E18`, `UJ-17.E19`, `UJ-17.E21`, `UJ-16.S24`, `UJ-14.E13`, `UJ-18.S5`, `UJ-18.E8`, `UJ-19.E2`, `UJ-03.S11`, `UJ-03.E16`, `UJ-18.S21`, `UJ-18.E17`, `UJ-18.E19`, `UJ-11.E40`, `UJ-03.E5`, `UJ-03.E30`, `UJ-04.S3`, `UJ-04.E9`, `UJ-04.E40`, `UJ-08.E2`, `UJ-08.E31`, `UJ-02.S36`, `UJ-02.S37`, `UJ-04.E52`, `UJ-03.E71`, `UJ-03.E73`, `UJ-07.S25` |
| `REQ-CUST-GOV-022` | MUST | School theme | `UP-09`, `UP-01`, `UP-04` | `UJ-11.S7`, `UJ-11.S15`, `UJ-11.E7`, `UJ-11.E8`, `UJ-11.E16`, `UJ-11.E17` |
| `REQ-CUST-GOV-023` | MUST | Personal appearance | `UP-01` | `UJ-11.S8`, `UJ-11.S13`, `UJ-11.E9` |
| `REQ-CUST-GOV-024` | MUST | School settings | `UP-09` | `UJ-17.S19`, `UJ-17.S20`, `UJ-17.S21`, `UJ-17.S22`, `UJ-17.S23`, `UJ-17.S24`, `UJ-01.E11`, `UJ-17.E9`, `UJ-17.E10`, `UJ-17.E22`, `UJ-17.S50`, `UJ-17.S51`, `UJ-17.E26`, `UJ-17.E28`, `UJ-01.S12`, `UJ-17.S62`, `UJ-17.S63`, `UJ-17.E31`, `UJ-17.E38`, `UJ-17.E39`, `UJ-17.S69`, `UJ-17.E44`, `UJ-17.S71`, `UJ-17.S72`, `UJ-17.S84`, `UJ-17.E65`, `UJ-17.S85`, `UJ-17.E66`, `UJ-02.S30`, `UJ-02.E31`, `UJ-02.S31`, `UJ-02.E17`, `UJ-06.S2`, `UJ-06.S5`, `UJ-06.S40`, `UJ-06.S42`, `UJ-10.S30`, `UJ-17.S100`, `UJ-17.E100`, `UJ-17.S98`, `UJ-17.E96`, `UJ-17.E116`, `UJ-17.E117`, `UJ-17.E118`, `UJ-03.S32`, `UJ-09.E41`, `UJ-09.S47`, `UJ-06.S61`, `UJ-06.S83`, `UJ-03.S70`, `UJ-03.S72`, `UJ-09.S70`, `UJ-10.S52`, `UJ-03.S86`, `UJ-09.S95`, `UJ-07.S3`, `UJ-07.E28`, `UJ-07.S35` |
| `REQ-CUST-GOV-025` | MUST | People, classes & coaches | `UP-09`, `UP-12`, `UP-04` | `UJ-17.S1`, `UJ-17.S2`, `UJ-17.S3`, `UJ-17.S4`, `UJ-17.S5`, `UJ-17.S6`, `UJ-17.S7`, `UJ-17.S8`, `UJ-17.S9`, `UJ-17.S10`, `UJ-17.S17`, `UJ-17.S18`, `UJ-17.S26`, `UJ-01.S4`, `UJ-01.S11`, `UJ-17.E1`, `UJ-17.E4`, `UJ-17.E6`, `UJ-17.E7`, `UJ-17.E8`, `UJ-17.S49`, `UJ-17.S53`, `UJ-17.S54`, `UJ-17.E25`, `UJ-11.E18`, `UJ-17.S58`, `UJ-17.S59`, `UJ-17.S60`, `UJ-17.E30`, `UJ-17.S67`, `UJ-17.E36`, `UJ-17.S78`, `UJ-17.E55`, `UJ-17.E56` |
| `REQ-CUST-GOV-026` | MUST | School doctor and dentist checks (state and date only) | `UP-09`, `UP-12`, `UP-04`, `UP-01` | `UJ-19.S7`, `UJ-19.S8`, `UJ-19.S9`, `UJ-19.E5`, `UJ-19.E6`, `UJ-19.E7`, `UJ-19.E20`, `UJ-19.E22`, `UJ-19.E30`, `UJ-19.E34`, `UJ-19.E36` |
| `REQ-CUST-GOV-027` | MUST | Several sign-in addresses and linked accounts | `UP-01`, `UP-02`, `UP-04` | `UJ-11.S19`, `UJ-11.S20`, `UJ-11.S21`, `UJ-11.E19`, `UJ-11.E20`, `UJ-11.E21`, `UJ-11.E22` |
| `REQ-CUST-GOV-028` | MUST | The school's levels (*Stufen*) and grade labels | `UP-09`, `UP-12`, `UP-04` | `UJ-17.S71`, `UJ-17.E46`, `UJ-17.E50`, `UJ-17.S74`, `UJ-17.E52`, `UJ-17.S77`, `UJ-17.S76`, `UJ-17.E54`, `UJ-05.S13`, `UJ-17.S100`, `UJ-17.E100`, `UJ-17.S101`, `UJ-17.E102`, `UJ-07.E23` |
| `REQ-CUST-GOV-029` | MUST | Classes in the settings | `UP-09`, `UP-12` | `UJ-17.S72`, `UJ-17.S73`, `UJ-17.E47`, `UJ-17.E48`, `UJ-17.E49`, `UJ-17.E51`, `UJ-17.E53`, `UJ-17.S88`, `UJ-17.E72`, `UJ-17.E107`, `UJ-17.E116`, `UJ-07.S22` |
| `REQ-CUST-GOV-030` | MUST | A deputy for a coach for a date range | `UP-12`, `UP-04`, `UP-03`, `UP-01` | `UJ-17.S81`, `UJ-16.S35`, `UJ-16.E29`, `UJ-17.E59`, `UJ-17.E60`, `UJ-17.E61`, `UJ-17.E106`, `UJ-16.S95`, `UJ-16.S96`, `UJ-16.E85` |
| `REQ-CUST-GOV-031` | MUST | API access of the school | `UP-09`, `UP-04`, `UP-12`, `UP-01` | `UJ-17.S86`, `UJ-11.E23` |
| `REQ-CUST-GOV-040` | MUST | Rules for half-days | `UP-09`, `UP-01` | `UJ-02.S36`, `UJ-02.S37`, `UJ-02.S38`, `UJ-02.E36` |
| `REQ-CUST-GOV-046` | MUST | What a text about a child needs from her master data | `UP-12`, `UP-04` | `UJ-02.S83`, `UJ-02.E93`, `UJ-02.E95` |
| `REQ-CUST-GOV-049` | MUST | Telephone list of the children and their contact persons | `UP-04`, `UP-09`, `UP-12` | `UJ-17.S120`, `UJ-17.S121`, `UJ-17.S122`, `UJ-17.S123`, `UJ-17.E120`, `UJ-17.E121`, `UJ-17.E122`, `UJ-17.E126` |
| `REQ-CUST-GOV-050` | MUST | One filter for the school's lists: site, then level | `UP-04`, `UP-09` | `UJ-17.S120`, `UJ-17.E123`, `UJ-17.E126`, `UJ-17.S125`, `UJ-17.S128`, `UJ-04.S64` |
| `REQ-CUST-GOV-051` | MUST | Contact persons and their roles | `UP-12`, `UP-02` | `UJ-17.S122`, `UJ-17.S124`, `UJ-17.E120`, `UJ-17.E124`, `UJ-17.E125` |
| `REQ-CUST-GOV-052` | MUST | Class list with the coaches, by site, level and school year | `UP-04`, `UP-09`, `UP-12` | `UJ-17.S125`, `UJ-17.S126`, `UJ-17.S127`, `UJ-17.E127` |
| `REQ-CUST-GOV-059` | MUST | The services of the school with logins for the children | `UP-09` | `UJ-17.S130`, `UJ-17.S136`, `UJ-17.S139` |
| `REQ-CUST-GOV-060` | MUST | The logins of a child: who, covered, entering, slips | `UP-04`, `UP-12`, `UP-09`, `UP-03`, `UP-01`, `UP-02` | `UJ-17.S131`, `UJ-17.S132`, `UJ-17.S133`, `UJ-17.S134`, `UJ-17.S137`, `UJ-17.S138`, `UJ-17.E130`, `UJ-17.E131`, `UJ-17.E132`, `UJ-17.E133`, `UJ-17.E134`, `UJ-17.E136`, `UJ-17.E137`, `UJ-17.E139` |
| `REQ-CUST-GOV-061` | MUST | The log and the end of the logins | `UP-09`, `UP-10` | `UJ-17.S135`, `UJ-17.S180`, `UJ-17.S132`, `UJ-17.S137`, `UJ-17.E135`, `UJ-17.E138` |
| `REQ-CUST-GOV-062` | MUST | Which school year a person sees | everybody | `UJ-07.S23`, `UJ-07.E20`, `UJ-07.E21`, `UJ-07.E25`, `UJ-07.E26`, `UJ-07.E33`, `UJ-07.S41`, `UJ-07.S44` |
| `REQ-CUST-GOV-063` | MUST | Settings of the preparation | `UP-09` | `UJ-07.S3`, `UJ-07.S22`, `UJ-07.S34`, `UJ-07.E23`, `UJ-07.E33` |
| `REQ-CUST-GOV-064` | MUST | Every feature prepares its part of the next school year | `UP-12`, `UP-01` | `UJ-07.S25`, `UJ-07.S28`, `UJ-07.S29`, `UJ-07.S30`, `UJ-07.E30`, `UJ-07.E31`, `UJ-07.E32`, `UJ-08.S4` |
| `REQ-CUST-GOV-065` | MUST | Coach list with the change in the row and a printout for the wall | `UP-04`, `UP-07`, `UP-09`, `UP-12` | `UJ-17.S128`, `UJ-17.S129`, `UJ-17.E128`, `UJ-17.E129`, `UJ-17.S171` |
| `REQ-CUST-GOV-066` | MUST | The fixed roles: own names, several of them, from and until a day | `UP-09`, `UP-12`, `UP-04` | `UJ-01.S11`, `UJ-11.S60`, `UJ-11.S61`, `UJ-11.E60`, `UJ-11.E61`, `UJ-11.E62` |
| `REQ-CUST-GOV-067` | MUST | Own roles of the school, narrowed area by area | `UP-09`, `UP-12`, `UP-07` | `UJ-11.S62`, `UJ-11.S63`, `UJ-11.S64`, `UJ-11.S65`, `UJ-11.E63`, `UJ-11.E64`, `UJ-11.E65` |
| `REQ-CUST-GOV-068` | MUST | The official class of the canton, a hint for the school admin | `UP-09` | `UJ-17.S140`, `UJ-17.S141`, `UJ-17.E140`, `UJ-17.E141` |
| `REQ-CUST-GOV-069` | MUST | The real class of a child by hand | `UP-09`, `UP-12` | `UJ-17.S149`, `UJ-17.E145` |
| `REQ-CUST-GOV-070` | MUST | Important information of a child, entered once | `UP-12`, `UP-04`, `UP-01`, `UP-09` | `UJ-06.S80`, `UJ-06.S81`, `UJ-06.E80`, `UJ-06.E81`, `UJ-06.E82`, `UJ-09.S99` |
| `REQ-CUST-GOV-071` | MUST | Emergency list to hang up | `UP-12`, `UP-07`, `UP-04`, `UP-09`, `UP-01` | `UJ-06.S82`, `UJ-06.S83`, `UJ-06.S84`, `UJ-06.E80`, `UJ-06.E82` |
| `REQ-CUST-GOV-054` | MUST | Parts of the day | `UP-09`, `UP-01` | `UJ-03.S86`, `UJ-03.E86`, `UJ-09.S82`, `UJ-09.S92`, `UJ-09.E88` |
| `REQ-CUST-GOV-055` | MUST | Staff plan (*Einsatzplan*) | `UP-12`, `UP-04`, `UP-09` | `UJ-09.S80`, `UJ-09.S81`, `UJ-09.E80`, `UJ-09.S82`, `UJ-03.S90`, `UJ-09.S94`, `UJ-09.E89` |
| `REQ-CUST-GOV-056` | MUST | Announced visits | `UP-04`, `UP-07`, `UP-09` | `UJ-09.S87`, `UJ-09.S88`, `UJ-09.E84`, `UJ-09.E85`, `UJ-03.S89`, `UJ-09.S95`, `UJ-09.S101` |
| `REQ-CUST-GOV-072` | MUST | Diagnoses of a child | `UP-12`, `UP-09`, `UP-04`, `UP-07`, `UP-01`, `UP-10` | `UJ-06.S85`, `UJ-06.S86`, `UJ-06.S87`, `UJ-06.S88`, `UJ-06.E83`, `UJ-06.E84` |
| `REQ-CUST-GOV-073` | MUST | Sealed store for the documents of a child | `UP-01`, `UP-12`, `UP-09`, `UP-04` | `UJ-06.S85`, `UJ-06.S88`, `UJ-06.E83`, `UJ-06.E84`, `UJ-06.E85` |
| `REQ-CUST-GOV-074` | MUST | One directory of a child's data, and the form that the school puts together | `UP-09`, `UP-12`, `UP-04`, `UP-01` | `UJ-17.S160`, `UJ-17.S163`, `UJ-17.S164`, `UJ-17.E160`, `UJ-17.E162` |
| `REQ-CUST-GOV-075` | MUST | A guardian fills in the form and confirms it | `UP-01`, `UP-02` | `UJ-17.S161`, `UJ-17.S164`, `UJ-17.E160`, `UJ-17.E161` |
| `REQ-CUST-GOV-076` | MUST | The office checks what a family changed | `UP-12`, `UP-09`, `UP-01` | `UJ-17.S162`, `UJ-17.S163`, `UJ-17.S164`, `UJ-17.E160`, `UJ-17.E161`, `UJ-17.E163`, `UJ-17.E164` |
| `REQ-CUST-GOV-078` | MUST | One search on every list with people | `UP-12`, `UP-09`, `UP-04`, `UP-07` | `UJ-17.S170`, `UJ-17.S171`, `UJ-17.S172`, `UJ-17.E150`, `UJ-09.S97`, `UJ-04.S94` |
| `REQ-CUST-GOV-079` | MUST | Parts of the next school year, early for the team | `UP-09`, `UP-04`, `UP-12`, `UP-01` | `UJ-07.S37`, `UJ-07.S38`, `UJ-07.E38`, `UJ-07.E39`, `UJ-07.S41`, `UJ-07.S44`, `UJ-07.E33` |
| `REQ-CUST-GOV-080` | MUST | A part is confirmed and answered | `UP-04`, `UP-09`, `UP-12` | `UJ-07.S38`, `UJ-07.S39`, `UJ-07.S40`, `UJ-07.E39`, `UJ-07.S42`, `UJ-07.S43` |
| `REQ-CUST-GOV-081` | MUST | Every family looks through the form once a year | `UP-09`, `UP-12`, `UP-01` | `UJ-17.S190`, `UJ-17.S191`, `UJ-17.E190` |
| `REQ-CUST-GOV-082` | MUST | The form on paper, and once for brothers and sisters | `UP-12`, `UP-01` | `UJ-17.S192`, `UJ-17.S193`, `UJ-17.E191` |
| `REQ-CUST-GOV-083` | MUST | What the school asks a family, and who answers | `UP-09`, `UP-01`, `UP-03`, `UP-12` | `UJ-17.S194`, `UJ-17.S195`, `UJ-17.S197`, `UJ-17.E192`, `UJ-17.E193` |
| `REQ-CUST-GOV-084` | MUST | What is allowed, for the team | `UP-04`, `UP-12`, `UP-07` | `UJ-17.S195`, `UJ-17.S196`, `UJ-17.S197`, `UJ-17.E192`, `UJ-17.E193` |
| `REQ-CUST-GOV-085` | MUST | The coaches and the classes of the next school year, early for the team | `UP-09`, `UP-04`, `UP-12`, `UP-01` | `UJ-07.S41`, `UJ-07.S42`, `UJ-07.S43`, `UJ-07.S44`, `UJ-07.E40` |
| `REQ-CUST-GOV-086` | MUST | Kinds of documents | `UP-09`, `UP-01`, `UP-04` | `UJ-17.S203`, `UJ-17.E204` |
| `REQ-CUST-GOV-087` | MUST | The documents of a child, and what is missing | `UP-01`, `UP-12`, `UP-09`, `UP-04` | `UJ-17.S200`, `UJ-17.S201`, `UJ-17.S202`, `UJ-17.E200`, `UJ-17.E201`, `UJ-17.E202` |
| `REQ-CUST-GOV-088` | MUST | Deleting, archiving and keeping documents | `UP-12`, `UP-09` | `UJ-17.S201`, `UJ-17.E203` |
| `REQ-CUST-GOV-089` | MUST | Documents of the team | `UP-04`, `UP-09`, `UP-12` | `UJ-17.S204`, `UJ-17.S205`, `UJ-17.S206`, `UJ-17.S207`, `UJ-17.E205`, `UJ-17.E206` |
| `REQ-CUST-GOV-090` | MUST | Lists that the team puts together itself | `UP-12`, `UP-04` | `UJ-17.S210`, `UJ-17.E210` |
| `REQ-CUST-GOV-091` | MUST | Own lists and templates | `UP-12`, `UP-04` | `UJ-17.S210`, `UJ-17.S211`, `UJ-17.E210` |
| `REQ-CUST-GOV-092` | MUST | Who reads what in a list, and its numbers | `UP-04`, `UP-09`, `UP-07` | `UJ-17.S211`, `UJ-17.E210`, `UJ-17.E211`, `UJ-17.E212` |
| `REQ-CUST-GOV-093` | MUST | Own fields of a list, filled in by the team | `UP-04`, `UP-12` | `UJ-17.S212`, `UJ-17.S214`, `UJ-17.E213`, `UJ-17.E216` |
| `REQ-CUST-GOV-094` | MUST | Ask the parents | `UP-04`, `UP-01`, `UP-12` | `UJ-17.S213`, `UJ-17.E213`, `UJ-17.E214`, `UJ-17.E215` |
| `REQ-CUST-ADM-001` | MUST | Public inquiry form | `UP-13`, `UP-12` | `UJ-08.S1`, `UJ-08.E1` |
| `REQ-CUST-ADM-002` | MUST | Pipeline & waitlist | `UP-12`, `UP-09` | `UJ-08.S2`, `UJ-08.S3`, `UJ-08.E3`, `UJ-08.S1`, `UJ-08.S7`, `UJ-08.S31`, `UJ-08.S32` |
| `REQ-CUST-ADM-003` | MUST | Info events & trial days | `UP-13`, `UP-04`, `UP-12` | `UJ-08.S2`, `UJ-08.S6`, `UJ-08.E6`, `UJ-08.S30`, `UJ-08.E30`, `UJ-08.E31`, `UJ-08.S32` |
| `REQ-CUST-ADM-004` | MUST | Offer & digital acceptance | `UP-13`, `UP-09`, `UP-08` | `UJ-08.S4`, `UJ-08.E2`, `UJ-08.E4`, `UJ-08.E5`, `UJ-08.S3`, `UJ-08.S31`, `UJ-08.S32` |
| `REQ-CUST-ADM-005` | MUST | Applicant deletion | `UP-13`, `UP-10` | `UJ-08.S7`, `UJ-08.E3`, `UJ-08.E2`, `UJ-08.S31` |
| `REQ-CUST-ADM-006` | SHOULD | Re-enrollment (*Wiedereinschreibung*) | `UP-01`, `UP-09` | `UJ-07.S4`, `UJ-07.S3` |
| `REQ-CUST-ADM-007` | MUST | Withdrawal & exit checklist | `UP-01`, `UP-09`, `UP-08` | `UJ-10.S4`, `UJ-10.E1`, `UJ-10.E4`, `UJ-10.S30`, `UJ-07.E37` |
| `REQ-CUST-ADM-008` | MUST | Repetition, skipping, stage change | `UP-09` | `UJ-07.S6`, `UJ-07.E7`, `UJ-07.S3`, `UJ-07.S20` |
| `REQ-CUST-ADM-009` | SHOULD | School confirmations (*Schulbestätigung*) | `UP-01`, `UP-03` | `UJ-10.S4`, `UJ-09.E8` |
| `REQ-CUST-ADM-010` | SHOULD | Siblings | `UP-01`, `UP-12` | `UJ-08.S5` |
| `REQ-CUST-ADM-011` | MUST | Pupil lists and statistics export on request | `UP-09`, `UP-12`, `UP-04` | `UJ-07.S5`, `UJ-07.S7`, `UJ-07.E6`, `UJ-07.E8` |
| `REQ-CUST-SAFE-001` | MUST | Check-in (roll call) | `UP-04`, `UP-11`, `UP-07` | `UJ-09.S1`, `UJ-09.E1`, `UJ-09.S31`, `UJ-09.S11`, `UJ-09.E45`, `UJ-09.S50`, `UJ-09.S46`, `UJ-09.E52`, `UJ-06.S28`, `UJ-09.E5`, `UJ-09.E7`, `UJ-09.S98`, `UJ-09.S99` |
| `REQ-CUST-SAFE-002` | MUST | Missing-child alert | `UP-04`, `UP-01`, `UP-12` | `UJ-09.S1`, `UJ-09.E3`, `UJ-09.E1`, `UJ-09.E30`, `UJ-09.S31`, `UJ-09.S41`, `UJ-09.E41`, `UJ-09.E42`, `UJ-09.E45`, `UJ-09.E46`, `UJ-03.E36`, `UJ-09.S47`, `UJ-09.S49`, `UJ-09.S50`, `UJ-09.S51`, `UJ-09.S52`, `UJ-09.S54`, `UJ-09.E48`, `UJ-09.E51`, `UJ-03.E47`, `UJ-09.S45`, `UJ-09.E52`, `UJ-09.E53`, `UJ-09.E54`, `UJ-09.E56`, `UJ-09.E55`, `UJ-09.S89`, `UJ-09.E86`, `UJ-09.S91`, `UJ-09.S11`, `UJ-09.E7`, `UJ-09.S98` |
| `REQ-CUST-SAFE-003` | MUST | Late arrival & early pickup | `UP-01`, `UP-04` | `UJ-09.S2`, `UJ-09.S11`, `UJ-09.E9`, `UJ-03.E46`, `UJ-09.E56`, `UJ-09.E5` |
| `REQ-CUST-SAFE-004` | MUST | Proxy absence | `UP-12`, `UP-02` | `UJ-09.S3`, `UJ-09.E10`, `UJ-09.S30`, `UJ-09.E56` |
| `REQ-CUST-SAFE-005` | MUST | Planned leave requests | `UP-01`, `UP-09` | `UJ-09.S4`, `UJ-09.E2`, `UJ-09.E8`, `UJ-09.E56` |
| `REQ-CUST-SAFE-006` | SHOULD | Attendance overview | `UP-04`, `UP-09` | `UJ-09.S10`, `UJ-09.S31` |
| `REQ-CUST-SAFE-007` | MUST | Emergency broadcast | `UP-09`, `UP-12`, `UP-01` | `UJ-09.S5`, `UJ-09.E4`, `UJ-09.S70`, `UJ-09.E70` |
| `REQ-CUST-SAFE-008` | MUST | Evacuation and assembly point | `UP-09`, `UP-04`, `UP-11`, `UP-07`, `UP-12` | `UJ-09.S6`, `UJ-09.E5`, `UJ-09.S42`, `UJ-09.E43`, `UJ-09.S51`, `UJ-09.E48`, `UJ-09.E49`, `UJ-09.E53`, `UJ-09.E54`, `UJ-09.E55`, `UJ-09.S84`, `UJ-09.S85`, `UJ-09.S86`, `UJ-09.E81`, `UJ-09.E82`, `UJ-09.E83`, `UJ-09.E84`, `UJ-09.S89`, `UJ-09.S90`, `UJ-09.S91`, `UJ-09.S92`, `UJ-09.E87`, `UJ-09.E88`, `UJ-09.E90`, `UJ-09.E91`, `UJ-09.E92`, `UJ-09.S96`, `UJ-09.S97` |
| `REQ-CUST-SAFE-009` | SHOULD | Incident reports (*Unfallmeldung*) | `UP-04`, `UP-01` | `UJ-09.S7`, `UJ-09.E6` |
| `REQ-CUST-SAFE-010` | SHOULD | Medication | `UP-07`, `UP-01` | `UJ-09.S12`, `UJ-09.S33`, `UJ-09.S43`, `UJ-09.S44`, `UJ-09.E44`, `UJ-09.S48`, `UJ-09.S53`, `UJ-09.E50` |
| `REQ-CUST-SAFE-011` | SHOULD | Excursion mode | `UP-04` | `UJ-09.S9`, `UJ-09.E46`, `UJ-09.S55` |
| `REQ-CUST-SAFE-012` | MUST | Pickup restrictions | `UP-07`, `UP-14`, `UP-09` | `UJ-09.S8`, `UJ-10.S3`, `UJ-03.E3`, `UJ-19.E21`, `UJ-09.S32`, `UJ-09.E9`, `UJ-09.E42`, `UJ-06.E27`, `UJ-03.E45`, `UJ-03.E46`, `UJ-09.E47`, `UJ-09.E51`, `UJ-09.S46`, `UJ-09.S45`, `UJ-09.E56`, `UJ-06.E32`, `UJ-09.S55`, `UJ-02.E88`, `UJ-17.E120`, `UJ-17.E121`, `UJ-04.E61`, `UJ-06.E82`, `UJ-03.E73`, `UJ-10.S50`, `UJ-10.S51`, `UJ-10.E50`, `UJ-10.E51`, `UJ-10.E52`, `UJ-10.E53`, `UJ-10.E54`, `UJ-09.E81`, `UJ-09.E86`, `UJ-09.E90`, `UJ-09.E92`, `UJ-07.E25`, `UJ-07.E33`, `UJ-07.E40` |
| `REQ-CUST-SAFE-013` | MUST | Attendance list (*Wer ist da*) | `UP-07`, `UP-09`, `UP-04` | `UJ-09.S82`, `UJ-09.S83`, `UJ-09.S88`, `UJ-09.E81`, `UJ-09.E83`, `UJ-09.S92`, `UJ-09.S93`, `UJ-09.E88`, `UJ-09.E90`, `UJ-09.S98` |
| `REQ-CUST-SAFE-014` | MUST | Week overview for the emergency folder | `UP-09` | `UJ-09.S83`, `UJ-09.E81` |
| `REQ-CUST-SAFE-015` | MUST | A child missing after an alarm: who is told first | `UP-09`, `UP-07` | `UJ-09.S89`, `UJ-09.E86`, `UJ-09.S91`, `UJ-09.E91`, `UJ-09.E87`, `UJ-09.S96`, `UJ-09.S98` |
| `REQ-CUST-SAFE-016` | MUST | Check-in of a module | `UP-04` | `UJ-09.S100` |
| `REQ-CUST-SAFE-017` | MUST | Week of the absences | `UP-04`, `UP-12` | `UJ-09.S101` |
| `REQ-CUST-PAY-001` | MUST | Pay profile per staff member | `UP-08`, `UP-04`, `UP-11` | `UJ-18.S2`, `UJ-18.S3`, `UJ-18.S8`, `UJ-18.S17`, `UJ-18.S22`, `UJ-18.E7`, `UJ-18.E11`, `UJ-18.E15`, `UJ-18.E19`, `UJ-18.E21`, `UJ-18.S23`, `UJ-18.S12`, `UJ-18.S16`, `UJ-18.S21` |
| `REQ-CUST-PAY-002` | MUST | Rates as settings, per calendar year | `UP-08` | `UJ-18.S1`, `UJ-18.S7`, `UJ-18.S17`, `UJ-18.S21`, `UJ-18.E6`, `UJ-18.S40`, `UJ-18.E40` |
| `REQ-CUST-PAY-003` | MUST | Monthly payroll run | `UP-08` | `UJ-18.S4`, `UJ-18.S9`, `UJ-18.S10`, `UJ-18.S12`, `UJ-18.S23`, `UJ-18.S18`, `UJ-18.S21`, `UJ-18.S22`, `UJ-18.E3`, `UJ-18.E8`, `UJ-18.E18`, `UJ-18.E19`, `UJ-18.E17`, `UJ-18.E21` |
| `REQ-CUST-PAY-004` | MUST | Approval and payslips | `UP-09`, `UP-04` | `UJ-18.S5`, `UJ-18.S6`, `UJ-18.S23`, `UJ-18.S18`, `UJ-18.S20`, `UJ-18.E4`, `UJ-18.E9`, `UJ-18.S11`, `UJ-18.E8` |
| `REQ-CUST-PAY-005` | MUST | Payment file | `UP-08` | `UJ-18.S7`, `UJ-18.S10`, `UJ-18.E7`, `UJ-18.S11`, `UJ-18.S40`, `UJ-18.E12`, `UJ-18.E40` |
| `REQ-CUST-PAY-006` | MUST | Approved means final; correction runs | `UP-08`, `UP-09`, `UP-12` | `UJ-18.S11`, `UJ-18.E5`, `UJ-18.E12`, `UJ-18.S41` |
| `REQ-CUST-PAY-007` | MUST | Salary certificate (form 11) | `UP-08`, `UP-04`, `UP-05` | `UJ-18.S13`, `UJ-18.E10`, `UJ-18.S40`, `UJ-18.S41` |
| `REQ-CUST-PAY-008` | MUST | AHV annual salary list | `UP-08` | `UJ-18.S14`, `UJ-18.E10` |
| `REQ-CUST-PAY-009` | MUST | Withholding tax by a rate entered by hand | `UP-08`, `UP-05` | `UJ-18.S8`, `UJ-18.E10` |
| `REQ-CUST-PAY-010` | MUST | Confidential by default | `UP-04`, `UP-12`, `UP-10` | `UJ-18.S2`, `UJ-18.S6`, `UJ-18.E1`, `UJ-18.E2`, `UJ-18.E9`, `UJ-18.E11`, `UJ-18.S7`, `UJ-18.S14` |
| `REQ-CUST-PAY-011` | MUST | Accounting export | `UP-08` | `UJ-18.S15`, `UJ-18.S24`, `UJ-18.E20` |
| `REQ-CUST-PAY-012` | MUST | One-time import of the pay profiles | `UP-08` | `UJ-18.S16`, `UJ-18.E13`, `UJ-18.E14` |
| `REQ-CUST-PAY-013` | MUST | Annual list for the accident and sickness insurers | `UP-08` | `UJ-18.S19`, `UJ-18.E16` |
| `REQ-CUST-PAY-014` | SHOULD | Daily benefit with net compensation | `UP-08`, `UP-09` | `UJ-18.S20`, `UJ-18.E17`, `UJ-18.E22`, `UJ-18.S14`, `UJ-18.S19` |

## Technical Requirements

| ID | Prio | Summary | Verified by |
| :--- | :--- | :--- | :--- |
| `REQ-TECH-SYS-001` | MUST | Footprint | Per-release benchmark (`REQ-TECH-QA-009`) + CI idle-RSS check |
| `REQ-TECH-SYS-002` | MUST | One binary + PostgreSQL | CI build/size gate |
| `REQ-TECH-SYS-003` | MUST | Dependency gate | CI dependency allow-list gate |
| `REQ-TECH-SYS-004` | MUST | Bundle and start | CI bundle-size gate, start gate (`ci/start-files.mjs`: files, size and waves of each start page) + `e2e/smoke/start.spec.ts` (a start page asks for nothing the lists do not name) + Lighthouse on the CI mobile profile |
| `REQ-TECH-SYS-005` | MUST | Streaming I/O | `UJ-05.S2`, `UJ-07.S1`, `UJ-17.S11`, `UJ-04.E4`, `UJ-04.S40` |
| `REQ-TECH-SYS-006` | MUST | Typed data | `UJ-05.S4`, `UJ-05.S1` + proto lint (`buf breaking`) in CI |
| `REQ-TECH-SYS-007` | MUST | Time correctness | `UJ-04.E5`, `UJ-09.E7`, `UJ-09.S31`, `UJ-04.S2`, `UJ-04.S8`, `UJ-08.E2` |
| `REQ-TECH-SYS-008` | MUST | Supply chain | `UJ-12.S1` + CI `govulncheck` / `npm audit` |
| `REQ-TECH-SYS-009` | MUST | In-house PDF | `UJ-16.S10`, `UJ-02.S11`, `UJ-02.S12`, `UJ-16.S17`, `UJ-16.S18`, `UJ-03.S7`, `UJ-05.S1`, `UJ-05.S7`, `UJ-05.S4`, `UJ-05.S9`, `UJ-05.S11`, `UJ-05.S14`, `UJ-05.E2`, `UJ-10.S4`, `UJ-08.S3`, `UJ-17.S42`, `UJ-18.S5`, `UJ-18.S13`, `UJ-05.S12`, `UJ-05.S13`, `UJ-18.S8`, `UJ-18.S14`, `UJ-18.S18`, `UJ-18.S19`, `UJ-18.S41`, `UJ-02.S6`, `UJ-02.S17`, `UJ-02.S18`, `UJ-02.E33`, `UJ-09.S5`, `UJ-09.S7`, `UJ-09.E8`, `UJ-06.S3`, `UJ-06.S5`, `UJ-07.S5`, `UJ-10.E7`, `UJ-05.S39`, `UJ-02.S93`, `UJ-02.S95`, `UJ-02.S98` |
| `REQ-TECH-SYS-010` | MUST | Independent features | `UJ-13.S1`, `UJ-13.S2`, `UJ-13.E2`, `UJ-13.E3` |
| `REQ-TECH-SYS-011` | MUST | Adapters | `UJ-13.S1`, `UJ-13.S3`, `UJ-17.S13`, `UJ-17.S42`, `UJ-17.S43`, `UJ-16.S9`, `UJ-07.S1`, `UJ-15.S18`, `UJ-17.S48`, `UJ-18.S16`, `UJ-03.S14`, `UJ-05.S18`, `UJ-13.E1`, `UJ-17.E4`, `UJ-17.E19`, `UJ-17.E20`, `UJ-18.E13`, `UJ-03.E13`, `UJ-05.E16`, `UJ-17.S73`, `UJ-17.E48`, `UJ-17.E51`, `UJ-13.S16`, `UJ-03.E11`, `UJ-18.E14`, `UJ-07.E32`, `UJ-07.E28` |
| `REQ-TECH-RPC-001` | MUST | NgGoRPC v2 baseline | All `UJ-*` E2E specs |
| `REQ-TECH-RPC-002` | MUST | Flow control | Go integration test: slow subscriber is reset, others unaffected |
| `REQ-TECH-RPC-004` | MUST | Multi-tab | `UJ-01.S4`, `UJ-11.S1` |
| `REQ-TECH-RPC-005` | MUST | Lossless resume | `UJ-03.E4`, `UJ-12.S2`, `UJ-12.E2` |
| `REQ-TECH-RPC-006` | MUST | Zoneless signals | CI check: no `zone.js` in bundle; Vitest browser suite |
| `REQ-TECH-RPC-007` | MUST | Graceful shutdown | `UJ-12.S2` + Go integration test (SIGTERM drain) |
| `REQ-TECH-RPC-008` | MUST | UX baseline | `UJ-07.S1`, `UJ-01.S12`, `UJ-11.S8` + `axe-core` on every E2E page + the 390 px runs of `REQ-TECH-QA-003`, `UJ-02.S109`, `UJ-02.S110`, `UJ-02.E105` |
| `REQ-TECH-RPC-009` | SHOULD | Web Push | `UJ-04.S11`, `UJ-04.E6`, `UJ-11.S1`, `UJ-03.S46` |
| `REQ-TECH-RPC-010` | SHOULD | Offline vault | `UJ-09.S6`, `UJ-09.S9`, `UJ-03.S3`, `UJ-09.S42`, `UJ-09.E43`, `UJ-09.E46`, `UJ-09.S55`, `UJ-11.E51`, `UJ-09.S85`, `UJ-09.E83`, `UJ-09.S90` |
| `REQ-TECH-RPC-011` | SHOULD | New-version reload | `UJ-12.S7` |
| `REQ-TECH-RPC-012` | MUST | Design tokens & theme delivery | `UJ-11.S7`, `UJ-11.S8`, `UJ-11.S15`, `UJ-11.E7`, `UJ-11.E8` + CI token lint (no raw colours outside `tokens.css`), `UJ-11.E16`, `UJ-11.E17` |
| `REQ-TECH-RPC-013` | MUST | Print view of every screen | `UJ-17.S61`, `UJ-17.S67` |
| `REQ-TECH-RPC-014` | MUST | JSON API | `UJ-11.E24`, `UJ-11.E25`, `UJ-13.S13`, `UJ-13.S15` |
| `REQ-TECH-RPC-015` | MUST | API documentation | `UJ-13.S14`, `UJ-13.E10` |
| `REQ-TECH-RPC-016` | MUST | MCP server | `UJ-13.S15`, `UJ-13.E11` |
| `REQ-TECH-RPC-017` | MUST | Dry run and imports through the API and MCP | `UJ-13.S16`, `UJ-13.E12` |
| `REQ-TECH-RPC-018` | MUST | Moving between loaded pages without a network | `UJ-06.E65`, `UJ-06.E63`, `UJ-01.E12`, `UJ-11.E51`, `UJ-11.E52` |
| `REQ-TECH-RPC-019` | MUST | A calendar at every date field | `UP-09` | `UJ-17.S181` |
| `REQ-TECH-RPC-020` | MUST | The width of the menu | `UP-09` | `UJ-13.S21` |
| `REQ-TECH-DB-001` | MUST | Temporal keys | `UJ-02.E2`, `UJ-10.S4`, `UJ-07.S3`, `UJ-07.S26` |
| `REQ-TECH-DB-002` | MUST | Schema invariants | `UJ-02.E1`, `UJ-02.E3`, `UJ-04.E1`, `UJ-14.S8` |
| `REQ-TECH-DB-003` | MUST | Commit-ordered outbox | `UJ-03.E4`, `UJ-12.E6` + Go concurrency test (50 writers) |
| `REQ-TECH-DB-004` | MUST | Job queue | `UJ-04.S2`, `UJ-06.S2`, `UJ-09.E4`, `UJ-04.E5` |
| `REQ-TECH-DB-006` | MUST | Blob store | `UJ-05.S1`, `UJ-05.S3`, `UJ-05.S2`, `UJ-05.S9`, `UJ-05.E3`, `UJ-06.S3`, `UJ-18.S5`, `UJ-18.S7`, `UJ-05.S5`, `UJ-18.S13`, `UJ-18.S18`, `UJ-18.S41`, `UJ-04.S1`, `UJ-04.E4` |
| `REQ-TECH-DB-007` | MUST | Idempotency & mail tracking | `UJ-07.E1`, `UJ-08.E4`, `UJ-07.S1`, `UJ-17.S16`, `UJ-17.E5`, `UJ-19.E12` |
| `REQ-TECH-DB-008` | MUST | Retention job | `UJ-08.E3`, `UJ-10.S5`, `UJ-06.S4`, `UJ-08.S7`, `UJ-06.S40`, `UJ-06.S41`, `UJ-06.E2` |
| `REQ-TECH-DB-009` | MUST | Compatible migrations | `UJ-12.S2`, `UJ-12.S3` |
| `REQ-TECH-DB-010` | MUST | Admin audit table | `UJ-17.S25`, `UJ-10.S1`, `UJ-11.S3`, `UJ-17.E12`, `UJ-02.S9`, `UJ-11.S4` |
| `REQ-TECH-SEC-001` | MUST | In-house auth (lernja port) | `UJ-01.S1`, `UJ-01.S2`, `UJ-01.S6`, `UJ-01.S8`, `UJ-01.S10`, `UJ-01.E6`, `UJ-01.E7`, `UJ-11.E1`, `UJ-11.E3`, `UJ-11.S18` |
| `REQ-TECH-SEC-002` | MUST | No takeover, staff MFA | `UJ-01.S2`, `UJ-01.S3`, `UJ-01.S7`, `UJ-01.S9`, `UJ-01.E1`, `UJ-01.E5`, `UJ-01.E9`, `UJ-01.E10`, `UJ-11.S6`, `UJ-11.E5`, `UJ-11.S20`, `UJ-11.E21`, `UJ-11.E22`, `UJ-11.S3`, `UJ-11.S5`, `UJ-11.S18`, `UJ-11.S46`, `UJ-11.S47`, `UJ-11.E46`, `UJ-11.E47` |
| `REQ-TECH-SEC-003` | MUST | WebSocket auth & revocation | `UJ-01.S4`, `UJ-01.S11`, `UJ-11.S9`, `UJ-01.E2`, `UJ-01.E3`, `UJ-10.E3`, `UJ-11.E4`, `UJ-11.S3`, `UJ-11.S4`, `UJ-10.E2`, `UJ-12.S6` |
| `REQ-TECH-SEC-004` | MUST | CSRF & iCal tokens | `UJ-01.E4`, `UJ-04.E2`, `UJ-15.S19`, `UJ-15.E9`, `UJ-11.S11` |
| `REQ-TECH-SEC-005` | MUST | Field encryption | `UJ-06.S1`, `UJ-06.E1`, `UJ-06.E7`, `UJ-06.E62`, `UJ-18.S2`, `UJ-18.E11`, `UJ-17.S58` |
| `REQ-TECH-SEC-006` | MUST | Health-data access log | `UJ-06.S1`, `UJ-06.E2`, `UJ-12.E4`, `UJ-06.S21`, `UJ-06.E20`, `UJ-02.S32`, `UJ-02.E8`, `UJ-06.S26`, `UJ-06.S27`, `UJ-06.S30`, `UJ-06.S28`, `UJ-06.S60` |
| `REQ-TECH-SEC-007` | MUST | Ephemeral lists without a network | `UJ-03.S3`, `UJ-09.S6`, `UJ-09.S9`, `UJ-09.S55` |
| `REQ-TECH-SEC-008` | MUST | Headers & log hygiene | Go header test on every route + log-scanner test |
| `REQ-TECH-SEC-009` | MUST | Central authorization | `UJ-10.S3`, `UJ-11.S5`, `UJ-11.E50`, `UJ-11.E6`, `UJ-11.E13`, `UJ-09.E6`, `UJ-14.E3`, `UJ-14.E7`, `UJ-14.E22`, `UJ-15.E7`, `UJ-16.E8`, `UJ-17.E7`, `UJ-14.E11`, `UJ-17.E24` + `REQ-TECH-QA-008` matrix test, `UJ-11.E15`, `UJ-15.E16`, `UJ-17.E25`, `UJ-17.E55`, `UJ-19.E36`, `UJ-17.E56`, `UJ-02.S13`, `UJ-06.E20`, `UJ-06.E21`, `UJ-06.S26`, `UJ-06.E30`, `UJ-09.E48`, `UJ-03.E46`, `UJ-09.E56`, `UJ-06.E60`, `UJ-11.S61`, `UJ-11.S63`, `UJ-11.E60`, `UJ-11.E61`, `UJ-11.E63`, `UJ-11.E64`, `UJ-10.E50`, `UJ-10.E52` |
| `REQ-TECH-SEC-010` | MUST | Sessions & step-up | `UJ-11.S1`, `UJ-11.S2`, `UJ-11.S48`, `UJ-11.E12`, `UJ-05.S5`, `UJ-05.S2`, `UJ-05.S8`, `UJ-05.S31`, `UJ-05.E7`, `UJ-18.S7`, `UJ-18.E4`, `UJ-11.S6`, `UJ-18.S5`, `UJ-18.S11`, `UJ-06.S3`, `UJ-12.S6`, `UJ-06.S27`, `UJ-09.S9`, `UJ-06.S28`, `UJ-06.S60`, `UJ-11.E61`, `UJ-10.S50`, `UJ-10.E54` |
| `REQ-TECH-SEC-011` | MUST | Operator separation | `UJ-12.S1`, `UJ-11.S16` |
| `REQ-TECH-SEC-012` | MUST | Public endpoints | `UJ-08.E1`, `UJ-13.E4`, `UJ-13.E5`, `UJ-08.S1`, `UJ-08.S2`, `UJ-08.E30` |
| `REQ-TECH-SEC-013` | MUST | Health tier scope | `UJ-09.S7`, `UJ-06.S1`, `UJ-02.S32`, `UJ-02.E8`, `UJ-09.S12`, `UJ-09.S33`, `UJ-08.S6`, `UJ-08.E6`, `UJ-09.S43`, `UJ-09.S44`, `UJ-06.S26`, `UJ-06.S27`, `UJ-06.S30`, `UJ-09.S53`, `UJ-09.E50`, `UJ-06.S28`, `UJ-06.E28`, `UJ-06.S60` |
| `REQ-TECH-SEC-014` | MUST | Personal API keys | `UJ-11.S22`, `UJ-11.E23`, `UJ-11.E24`, `UJ-11.E25`, `UJ-13.S13`, `UJ-13.E11`, `UJ-13.E12`, `UJ-12.S6` |
| `REQ-TECH-QA-001` | MUST | No mocks, no bypasses | CI forbidden-symbol scan on every push |
| `REQ-TECH-QA-002` | MUST | Coverage | CI `go test -cover` gate (≥ 90 % on core packages) |
| `REQ-TECH-QA-003` | MUST | Journey suite | CI: every step ID of a started phase has exactly one tagged test; the screen-coverage check of AGENTS.md §8; the phone project runs the steps listed under *Phone* in each journey header |
| `REQ-TECH-QA-004` | MUST | Offline & restart | `UJ-03.S3`, `UJ-03.E4`, `UJ-09.S6`, `UJ-09.S85`, `UJ-09.E83`, `UJ-12.E2` (Playwright offline + server restart), `UJ-06.E28`, `UJ-09.E52`, `UJ-09.E53`, `UJ-06.E31` |
| `REQ-TECH-QA-005` | MUST | Leak check | Teardown hook of every integration/E2E test |
| `REQ-TECH-QA-006` | SHOULD | Observability | `UJ-12.S4` + `/metrics` contract test (loopback only) |
| `REQ-TECH-QA-007` | MUST | A11y & hygiene gates | CI `axe-core`, sharp-s scan, PII/secret scan |
| `REQ-TECH-QA-008` | MUST | Authorization matrix test | CI authorization matrix test (`PROFILES.md` §3) |
| `REQ-TECH-QA-009` | SHOULD | Release benchmark | Per-release benchmark with 1 vCPU / 1 GB limits |
| `REQ-TECH-QA-010` | MUST | Time travel | `UJ-09.S1`, `UJ-10.S5`, `UJ-04.E5`, `UJ-09.S12`, `UJ-08.S7`, `UJ-08.E3`, `UJ-06.S41`, `UJ-06.E6`, `UJ-10.E2`, `UJ-03.E48`, `UJ-09.S47`, `UJ-03.S37`, `UJ-09.S55`, `UJ-07.S26` |
| `REQ-TECH-QA-011` | MUST | Test instance & feedback | `UJ-13.S4`, `UJ-13.S5`, `UJ-13.S6`, `UJ-13.S7`, `UJ-13.E4`, `UJ-13.E5`, `UJ-13.E6`, `UJ-13.S8`, `UJ-13.S9`, `UJ-13.S10` |
| `REQ-TECH-QA-012` | MUST | Demo mode | `UJ-13.S11`, `UJ-13.S12`, `UJ-13.S17`, `UJ-13.S6`, `UJ-13.E7`, `UJ-13.E8`, `UJ-15.E67`, `UJ-13.S18`, `UJ-13.S19`, `UJ-13.S20`, `UJ-02.E100`, `UJ-07.S33` |
| `REQ-TECH-OPS-001` | MUST | Install | `UJ-12.S1`, `UJ-12.E1` |
| `REQ-TECH-OPS-002` | MUST | Upgrade & rollback | `UJ-12.S2`, `UJ-12.S3` |
| `REQ-TECH-OPS-003` | MUST | School init | `UJ-12.S1`, `UJ-12.E7` |
| `REQ-TECH-OPS-004` | MUST | Backups | `UJ-12.S4`, `UJ-12.E5` |
| `REQ-TECH-OPS-005` | MUST | Probes & alerts | `UJ-12.E2`, `UJ-12.E3`, `UJ-12.E5`, `UJ-12.S6`, `UJ-12.E30` |
| `REQ-TECH-OPS-006` | MUST | PII-free logs | CI log-scanner test |
| `REQ-TECH-OPS-007` | MUST | Secret rotation | `UJ-12.S5`, `UJ-06.E7`, `UJ-06.E62` |
| `REQ-TECH-OPS-008` | MUST | Incident response | `UJ-12.S6` |
| `REQ-TECH-OPS-009` | SHOULD | Maintenance notice | `UJ-12.S7` |
| `REQ-TECH-OPS-010` | MUST | Housekeeping | Go retention/pruning integration tests + load suite |
