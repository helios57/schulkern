# Protobuf Contracts & Wire Primitives

Rationale: [ADR-05, ADR-09, ADR-23, ADR-24](../DECISIONS.md). `proto/` is the single source of truth, generated with `protoc-gen-go`, `protoc-gen-go-grpc` and `ts-proto`; `buf breaking` runs in CI.

## 1. Where Protobuf Is Used

- **Browser ↔ server:** all application traffic over NgGoRPC v2. No ad-hoc JSON endpoints, except the steps before a socket exists: sign-in link, refresh, WebSocket ticket, and the second-factor set-up and verification (`/auth/*`, [AUTH §1](AUTH-AND-SECURITY.md)).
- **Stored payloads:** `domain_events.payload`, `background_jobs.payload`, `override_requests.payload`, `school_settings.theme`, `users.appearance`, `module_completions.goal_ratings`, `self_reflections.payload`, `plan_reflections.payload`, policy configs and encrypted health messages are Protobuf `BYTEA`; queried values live in typed columns.
- **External formats only in adapters:** OAuth/Graph JSON, camt/pain XML, CSV, PDF, iCal, DSAR ZIP.
- **Not Protobuf:** the Go interfaces between core and features (`Presence`, `FeePreview`, `CalendarSource`, `Lifecycle`, fact handlers; [OVERVIEW](OVERVIEW.md)) are in-process only.

## 2. Primitives (`schulkern/common/v1/types.proto`)

- **Money:** `int64 amount_minor` + `Currency` (`CHF`, `EUR`), never floats. Splits round to 5 Rappen; the remainder goes to share 0, so `sum(shares) == total`.
- **Dates and times:** `LocalDate` ↔ `DATE`/`daterange`; `LocalTime` (`Europe/Zurich`) for stop times, cutoffs, quiet hours; `google.protobuf.Timestamp` ↔ `TIMESTAMPTZ` for instants.
- **Idempotency:** every mutating RPC carries `idempotency_key` (client UUIDv7). The `processed_commands` row is written in the command's own transaction, so only a committed command deduplicates. A response with warnings or `STEP_UP_REQUIRED` writes nothing, and the retry with the same key runs.
- **Overrides:** every mutating RPC that touches a soft rule carries optional `override_reason` (§4).

## 3. Packages

One package per core area or feature. Feature packages are registered only when the feature is enabled.

| Package | Layer | Services · main responsibilities |
| :--- | :--- | :--- |
| `events.v1` | core | `EventService.Subscribe(last_seen_pub_seq) → stream SubscribeResponse` (a batch) of `Event{published_seq, type, entity_id, row_version, bytes payload}`, or `SnapshotRequired`. Imports no feature message |
| `core.v1` | core | `SessionService` (`WhoAmI`: roles, enabled features, today on the server clock, appearance, locale, `env`, `build`) · `SettingsService` (`GetTheme`/`SetTheme`, school settings, calendar and holidays, rooms, subjects, time windows) · `MasterDataService` (people, households, classes, enrollments, rooms, diet tags, substitutions, invitation waves) · `AdapterService` (upload dry-run/apply per import kind: the roster, and kinds a feature registers such as the `epochs` catalog import; sync runs and issues, field overrides, export targets) · `OverrideService` (list and decide `override_requests`) · `RolloverService` (rollover, pupil lists) · `GovernanceService` (consents, documents, DPO audit viewer + `VerifyChain`, DSAR, retention, deletion requests, privacy notices, breach scope) · `ChoreService` (chore lists of a class: chores, assignments, weekly checks, the weekly grid PDF) · `FeedbackService` (only when `SCHULKERN_ENV=test`) |
| `account.v1` | core | `AccountService` (sessions/devices, TOTP/passkeys/recovery codes, step-up, `SetAppearance`, `GetSignInMethods` (with the connected Google and Microsoft accounts; the password itself is set and the providers are connected over plain HTTP, AUTH-AND-SECURITY §1), the notification list (`ListNotifications`, `MarkNotificationsRead`; only the caller's own, filtered by `authz` on the subject; each entry comes with its text rendered on the server in the caller's language from the Go catalogs, through a renderer every feature registers for its notice kinds, so the shell loads no feature dictionary) and notification settings, iCal feed tokens) · `StaffService` (four-eyes recovery, on/offboarding) · `DeviceService` (pairing) |
| `epochs.v1` | feature | `ModuleService` in its own file `modules.proto` (the module catalog; every teacher, the secretary and the school admin read it: `ListMyModules`, `ListAllModules`, `GetModule`; for a teacher's own modules, for the school admin all: `CreateModule` (code generated from the subject's prefix; title, subject, kind, weekly hours and overview required; completion criteria, `repeated string learning_goals` (≤ 15) and additional information optional), `UpdateModule` (the code stays), `SetModuleRules`, `DeleteModule` (only while none of its offerings was ever released, else `FAILED_PRECONDITION`), `ArchiveModule`, `RestoreModule`; the two lists show the modules in use, with `archived = true` the archived ones) · `CatalogService` (`ListEpochs`: the epochs of the school year with the state from their dates; `SaveEpoch`: date range, enrolment window and closing week; `CopyEpochOfferings`: the offerings of an epoch that are not cancelled into another as drafts, one notice per teacher; `SearchStudents`: the person picker of a personal offering (students enrolled today by name, at most 20); `ListEpochOfferings`: the office catalog, the epochs of the year with their number of offerings and every offering of one epoch the caller may see; `ListMyOfferings` (the offerings the caller teaches and the epochs of the year to offer in); `GetOffering` (also for students and guardians; a draft is `NOT_FOUND` outside its teachers and the office); for a teacher's own offerings, for the school admin all: `CreateOffering` (a `DRAFT` with the caller as its teacher; the school admin may name another teacher, who is told), `UpdateOffering` (in every state, also with enrolments; a change of time, room or teachers notifies the enrolled students, guardians and coaches with an optional `message` and returns the plans that now clash), `ReleaseOffering`, `CopyOffering` from an earlier epoch as `DRAFT` (without the topic), `CancelOffering`; `GetWeekProgramme` (every school week of the epoch with its five texts and the *Abschlusswoche* and *Diese Woche* marks, for everyone who may see the offering) and `SaveWeekProgramme` (replaces the programme in every state, tells nobody; `INVALID_ARGUMENT "week:<n>:<field>"` for a text over 200 characters); `CopyOffering` also returns the programme weeks it had no room for; a personal offering answers `NOT_FOUND` to everyone outside its circle) · `PlanService` (`GetWeekGrid`: time windows × released offerings with free places; `SearchOfferings`: the epoch's released offerings by text (module, topic, subject, teacher) and filters (subject, weekday, kind, fits the free time windows, places free), each with the student's plan beside the list, the choices of the plan that hold one of its windows (`clash_with`, with the enrolment each action replaces) and expected warnings (from slice 2B.4); `GetOfferingInfo` (the offering page: module texts, topic, the weeks of the week programme that have a text with `current`, the module's rules each with `met` for the caller, her enrolment and `clash_with`; `NOT_FOUND` for a draft; undo of a removal is `Enrol` again); `GetPlan`; `Enrol` (always saves; returns the status and `warnings[]`; the optional `student_note` (at most 500 characters) is kept on a pending enrolment; `SearchOfferings` and `GetOfferingInfo` return the same `warnings[]` a pick would be saved with (and `SearchOfferings` the rules per hit), so the page shows them before the tap; `clash_with` compares real times, touching ends are no clash; a pending enrolment can be withdrawn at any time; with `replace_enrolment_id` it swaps the choice of a window atomically; on a removed enrolment it restores it; `trial = true` for *Schnuppern*; on a trial enrolment without the flag it turns it into a regular one), `Withdraw` (direct inside the enrolment window), `SetAlternative`; `SubmitPlan` (`DRAFT` to `SUBMITTED` with `submitted_at`, the coach is told; `FAILED_PRECONDITION` `empty_plan` without an active enrolment and `not_draft` otherwise; every change by the student or a guardian of a submitted or confirmed plan returns it to `DRAFT` and tells the coach; the live event `PlanChanged{student_id}` goes to the office); every call takes an optional `student_id`: a guardian names the child and reads the plan of every child she is linked to (also information only), `GetPlan` answers `can_act` (the student herself, or a guardian with `custody` or `academic_view`, not information only, of a child without a login) and `coach_name`, and every change by anyone else is `PERMISSION_DENIED`, as is a student who is not hers; all also on a student's behalf (a decider's own entry with a warning is accepted in the same call); `ListPendingEnrolments` and `DecideEnrolment` (accept, or reject with a comment) for the offering's teacher, the student's coach and the school admin) · `CoachService` (`ListCoachees`: plan state, workload vs. band, pending enrolments, open requests; `SetTargetBand`; `ConfirmPlan` and `ReturnPlan` with a note; `SetCoachRemark`) · `EnrolmentAdminService` in `enrolments.proto` (`GetEnrolmentOverview` for an epoch's limited offerings with requests, places, waitlist and whether the draw ran, the plans confirmed and submitted, the students without a plan (no active enrolment) with class and coach and the offerings that ask for the draw (`overbooked`), and `GetOfferingEnrolments` for one offering's participants, waitlist in lottery order and the time of the draw: secretary and school admin read; the school admin alone changes: `AddToWaitlist` (`not_limited`, `not_drawn`, `ALREADY_EXISTS`), `EnrolOverMaximum` (reason required, `not_full`; saved `CONFIRMED` with the warning `CAPACITY`, the Override chip and one audit row) and, with later slices, `MoveEnrolment`, `SendPlanReminder`; the draw itself is a job at window close and has no RPC) · `SelfModuleService` (propose, revise, approve) · `CompletionService` (`RecordCompletions` per offering: per participant the completion sheet with status, assessment date, percent required and achieved, assignments percent, second attempt, `repeated GoalRating{goal, level}` and comment; `GetCompletionSheet` for the participant's circle; `SaveSelfReflection` / `GetSelfReflection` per enrolment, `REQ-CUST-ACAD-020`) · `ReportService` (`GetEpochReport` per student and epoch, `GetYearReport` per student and school year, `GetCoachStatistics` per epoch or school year for the caller's coachees, for the school admin any coach's; computed on request ([DATA-MODEL §4](DATA-MODEL.md)); the same messages are rendered as PDF by the core print route `GET /api/v1/print/{list}` ([REALTIME §1](REALTIME-AND-TRANSPORT.md)) after the same `authz` check, so screen and PDF agree) · `ParticipantService` (`MyWeek`, participant lists per offering; CSV/PDF via `ExportSink` and the print route) |
| `schedules.v1` | feature | Half-day schedules, change requests (preview/decide/withdraw) |
| `learning.v1` | feature | Learning reports, support plans, therapy slots, transition documents |
| `health.v1` | feature | Health profiles (step-up, audited) |
| `absences.v1` | feature | `ReportAbsence`, retroactive absences, leave requests |
| `meals.v1` · `bus.v1` · `care.v1` | features | Kitchen view and menus · routes, manifest, batch check-ins, delay notices · care bookings, pickup verification; print lists each |
| `safety.v1` | feature | Roll call, missing-child cases, late/early pickups, broadcasts + acks, evacuation, incidents, medication |
| `comm.v1` | feature | Announcements/RSVP, photo tags, threads with quiet hours, conferences, child calendar (all `CalendarSource`s), volunteers |
| `finance.v1` | feature | Tariffs, split contracts, billing runs (consume `billable_lines`), credit notes, payment plans, dunning, camt import, refunds, exports, certificates |
| `payroll.v1` | feature | `PayrollService`: rate sets, pay profiles and their one-time import, runs (start, recompute, approve with step-up, correction runs), payslips, payment files, withholding tax lists, salary certificates, AHV annual list ([ADR-28](../DECISIONS.md)) |
| `admissions.v1` | feature | Pipeline, trial days, offers, `AcceptContract`, re-enrollment |
| `m365.v1` | feature | Binding status, retry |

## 4. Errors, Warnings, Overrides

| Code | Meaning |
| :--- | :--- |
| `INVALID_ARGUMENT` | Hard validation failure (IBAN/QRR, Type S field, charset) |
| `UNIMPLEMENTED` | Feature disabled in this installation |
| `UNAUTHENTICATED` | Session expired or invalid |
| `PERMISSION_DENIED` | `authz` refusal, including an override by someone who does not own the rule |
| `FAILED_PRECONDITION` | Hard rule only: `MFA_REQUIRED`, `STEP_UP_REQUIRED`, immutable voucher, prerequisite cycle |
| `ALREADY_EXISTS` | Slot/seat race lost, duplicate run |
| `ABORTED` | `row_version` conflict (`STALE`): reload and retry |
| `RESOURCE_EXHAUSTED` | Rate limit or slow-consumer reset (client resyncs) |
| `UNAVAILABLE` | Server restart (client resumes) |

**Soft rules** (deadline, window, capacity, minimum, missing data) never error. The response lists `warnings[]` and nothing is saved yet. Codes in `epochs.v1` on this path: `WORKLOAD_LOW` (`ConfirmPlan`), `CAPACITY` (an enrolment over the maximum; `UpdateOffering` with a maximum below the confirmed count), `WINDOW_CLOSED` (`Withdraw` after the window), `TEACHER_BUSY` and `ROOM_BUSY` (`ReleaseOffering`), `CLOSING_WEEK_PASSED` (`RecordCompletions`), `EPOCHS_OVERLAP` (`SaveEpoch`), `TIME_WINDOW_IN_USE` (`SaveTimeWindows`, a time change of a window in use), `EPOCH_STARTED` (`CancelOffering`) and `MISSING_EXTERNAL_ID` (the enrolments export). Then:

- the rule's owner ([PROFILES §3](../user-profiles/PROFILES.md)) repeats the call with `override_reason`, and it commits;
- anyone else confirms *send to the office* (in `epochs`: to the student's coach or the offering's teacher): the command is stored in `override_requests` (payload, warnings, `PENDING`) and shown to the owner, who approves (core replays the stored command with the `override_reason`) or declines with a reason. The requester sees the outcome live.

**Enrolment warnings** in `epochs.v1` need no retry and no `override_requests` row: `Enrol` saves the enrolment as `PENDING` and `DecideEnrolment` settles it. The warnings and the state machines are defined only in [DATA-MODEL §4](DATA-MODEL.md). About 70 offerings per epoch: `SearchOfferings` is a plain filtered query, no search index.

Errors carry a localisable key, never SQL or stack traces. Integrity stops are `INVALID_ARGUMENT` with the key `room_in_use`, `subject_in_use` or `time_window_in_use` (a removal, renumbering or conversion into a fixed block of a window in use; its start and end stay editable and warn instead).

## 5. RPC Groups and Their Authorization Rows

Every RPC belongs to one row of [PROFILES §3](../user-profiles/PROFILES.md); the authorization matrix test (`REQ-TECH-QA-008`) is generated from this table, and an RPC that is in no group fails CI. Groups of later features are added when their phase starts.

| Service · RPCs | PROFILES §3 row |
| :--- | :--- |
| `SessionService.WhoAmI`; `AccountService` (own sessions, second factor, appearance, notification list and choices, own calendar links) | Own account and notifications; Personal appearance |
| `SettingsService` reads (theme, languages, time windows, rooms, subjects) | every signed-in role (data the UI needs) |
| `SettingsService` writes (`SaveSchoolSettings`, `SaveTimeWindows`, rooms, subjects) | School settings, rooms, subjects, time windows, epochs of the year |
| `SettingsService.SetSubjectColour` (school admin only; colour 0–12, else `INVALID_ARGUMENT "colour"`; one audit row, live, no notice) | Subject colours (settings) |
| `SettingsService.SetTheme` | School theme |
| `MasterDataService` (people list, person, manual entry, corrections, coach assignment) | People list, manual entry, local corrections, coach assignment, invitation waves |
| `MasterDataService` (guardian links and flags, roles, lock and unlock); `StaffService` | Roles, staff lifecycle, guardian links and flags, account locks |
| `AdapterService` (roster upload, sync runs, enrolments export) | Roster import/sync, exports, pupil lists |
| `AdapterService` (import kind `catalog`) | Move, cancel an offering with enrolments, import the catalog |
| `AdapterService` (calendar links of other people) | Calendar links of other people |
| `OverrideService` (list and decide requests) | Override a soft rule |
| `GovernanceService` (audit trail viewer, export) | Administrative audit trail |
| `ChoreService` (`ListChoreClasses`, `GetClassChores`, `ListFamilyChores`, `ExportChoreGrid`; `AddChore`, `AssignChore`, `SetChoreCheck`, `RemoveChore`) | Chore lists (*Ämtli*): keep chores, assign, check (the service decides on the class and the family) |
| `FeedbackService` (`Send`, `ListMine`; messages `FeedbackServiceSendRequest/Response`, `FeedbackServiceListMineRequest/Response`; the image travels in `Send`, at most 200 KiB) | Feedback on the test instance |
| `ModuleService` (reads: R teacher, R secretary, ✓ school admin; writes: ◐ own for a teacher, ✓ school admin); `CatalogService` offering RPCs, `ListEpochOfferings`, `ReleaseOffering`, `CopyOffering`, `CancelOffering` (without enrolments), `GetWeekProgramme` (like `GetOffering`), `SaveWeekProgramme` | Epochs: catalog and offerings |
| `CatalogService.ListEpochs`, `SaveEpoch`, `CopyEpochOfferings` | School settings, rooms, subjects, time windows, epochs of the year |
| `CatalogService.CancelOffering` (with enrolments); `EnrolmentAdminService.MoveEnrolment`, `AddToWaitlist` | Move, cancel an offering with enrolments, import the catalog |
| `EnrolmentAdminService.GetEnrolmentOverview`, `SendPlanReminder` | Enrolment overview; reminder |
| `PlanService.GetWeekGrid`, `SearchOfferings`, `GetOfferingInfo`, `GetPlan`, `Enrol` (optional `alternative_offering_id`), `Withdraw`, `Enrol` with `trial` (saved `PENDING` with `TRIAL`), `ConvertTrial` (a `PENDING` or `CONFIRMED` trial becomes a regular enrolment: warnings, places and window run again; `FAILED_PRECONDITION` `not_trial`), `SetAlternative` (a `REQUESTED` enrolment inside the window; `INVALID_ARGUMENT` for an offering that `GetOfferingInfo.alternatives` does not list), `SubmitPlan` | Epoch plan: build and submit |
| `PlanService.ListPendingEnrolments`, `DecideEnrolment` | Decide a pending enrolment |
| `CoachService.ListCoachees`, `SetTargetBand`, `ConfirmPlan`, `ReturnPlan` | Confirm an epoch plan |
| `SelfModuleService` | Self modules: propose / decide |
| `CompletionService.RecordCompletions`, `GetCompletionSheet` | Module completion: record / view |
| `CompletionService.SaveSelfReflection`, `GetSelfReflection` | Self-reflection: fill in / view |
| `ReportService`, `CoachService.SetCoachRemark`, the report PDFs | Epoch and year reports |
| `ParticipantService.MyWeek`, the own calendar file | View child schedule & calendar |
| `ParticipantService` participant lists, their CSV and PDF | Participant lists |
