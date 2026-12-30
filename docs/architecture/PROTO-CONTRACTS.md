# Protobuf Contracts & Wire Primitives

Rationale: [ADR-05, ADR-09, ADR-23, ADR-24](../DECISIONS.md). `proto/` is the single source of truth: **what an RPC takes, answers and refuses stands in the comment of its proto element** (a gate asks for one on every element, and the API documentation is made from them), never here. It is generated with `protoc-gen-go`, `protoc-gen-go-grpc` and `ts-proto`; `buf breaking` runs in CI.

## 1. Where Protobuf Is Used

- **Browser ↔ server:** all application traffic over NgGoRPC v2. No ad-hoc JSON endpoints, except the steps before a socket exists: sign-in link, refresh, WebSocket ticket, and the second-factor set-up and verification (`/auth/*`, [AUTH §1](AUTH-AND-SECURITY.md)); and the upload of a file, which is streamed ([REALTIME §1](REALTIME-AND-TRANSPORT.md)).
- **Stored payloads:** `domain_events.payload`, `background_jobs.payload`, `override_requests.payload`, `school_settings.theme`, `users.appearance`, `module_completions.goal_ratings`, `self_reflections.payload`, `plan_reflections.payload`, `reflection_catalogs.payload`, policy configs and encrypted health messages are Protobuf `BYTEA`; queried values live in typed columns.
- **External formats only in adapters:** OAuth/Graph JSON, camt/pain XML, CSV, PDF, iCal, DSAR ZIP.
- **Not Protobuf:** the Go interfaces between core and features (`Presence`, `FeePreview`, `CalendarSource`, `Lifecycle`, fact handlers; [OVERVIEW](OVERVIEW.md)) are in-process only.

## 2. Primitives (`schulkern/common/v1/types.proto`)

- **Money:** `int64 amount_minor` + `Currency` (`CHF`, `EUR`), never floats. Splits round to 5 Rappen; the remainder goes to share 0, so `sum(shares) == total`.
- **Dates and times:** `LocalDate` ↔ `DATE`/`daterange`; `LocalTime` (`Europe/Zurich`) for stop times, cutoffs, quiet hours; `google.protobuf.Timestamp` ↔ `TIMESTAMPTZ` for instants.
- **Idempotency:** every mutating RPC carries `idempotency_key` (client UUIDv7). The `processed_commands` row is written in the command's own transaction, so only a committed command deduplicates. A response with warnings or `STEP_UP_REQUIRED` writes nothing, and the retry with the same key runs. The transport binds the key to the content of the request (`bindKey` in `internal/httpapi`): the same request again is the same command, one with the same key and another content is another command, so a form that keeps its key after a change is never answered with what it said before.
- **Overrides:** every mutating RPC that touches a soft rule carries optional `override_reason` (§4).
- **View:** a request that one person could make in two capacities (as the coach or as a guardian of her own child) carries `optional schulkern.core.v1.Role view`. The server narrows the caller's roles to it before the service runs (`session.WithView`); unset, unknown or a role she does not have leaves them as they are, so it never gives a right. No other field says in which capacity she calls.

## 3. Packages

One package per core area or feature; a feature's package is registered only when the feature is enabled. A large service has a proto file of its own.

| Package | Services |
| :--- | :--- |
| `events.v1` | `EventService.Subscribe(last_seen_pub_seq) → stream SubscribeResponse` (a batch) of `Event{published_seq, type, entity_id, row_version, bytes payload}`, or `SnapshotRequired`. Imports no feature message |
| `core.v1` | `SessionService` (`WhoAmI`: who is signed in, enabled features, today on the server clock) · `SettingsService` · `MasterDataService` (people, classes, coaches, deputies, roles, invitations) · `StaffService` (recovery, exits) · `FamilyService` · `ContactListService`, `EmergencyContactService`, `PickupService` · `ChildListService`, `FamilyFormService`, `DocumentService`, `PermissionService` · `LetterService`, `CommuneService` · `SchoolYearService`, `YearPartService`, `SchoolDatesService` · `StaffPlanService`, `VisitService` · `ChoreService` · `AdapterService` (dry run and commit per import kind) · `OverrideService` · `GovernanceService` · `FeedbackService` (only on a test instance) |
| `account.v1` | `AccountService` (own sessions, second factor, appearance, notifications and their choices, API keys) · `DeviceService` (the shared tablets; `authz.deviceRPCs` lists what a paired one may call) · `CalendarService` (the own `.ics` file and links; `GET /ical/v1/<secret>.ics` serves a link without a session) |
| `epochs.v1` | `ModuleService`, `CatalogService` (epochs, offerings, week programme, *Arten*, grid rules, coaching settings), `EpochCopyService`, `TimetableService` · `PlanService`, `PlanTextService`, `SelfModuleService`, `EnrolmentAdminService`, `EnrolmentRuleService` · `CoachService`, `CoachingService`, `PlanOverviewService`, `TeacherService` · `DaySheetService`, `TeamDayService`, `SpecialDayService` · `CompletionService`, `EvaluationService`, `ReflectionCatalogService`, `ReportService`, `ExportService` · `SurveyService` |
| `schedules.v1`, `absences.v1`, `meals.v1` | `ScheduleService` (a week is a text of ten characters 0 or 1) · `AbsenceService` · `MealService`, `StaffMealService`, `LunchListService`, `MealBillingService` (without `finance`) |
| `safety.v1` | `RollCallService`, `MissingCaseService`, `AttendanceService` |
| `health.v1` | `HealthService`, `HealthAccessLogService`, `EmergencyListService`, `DiagnosisService` |
| `logins.v1`, `weekplans.v1` | `LoginsService`, `LoginServicesService` · `WeekPlanService`, `WeekPlanSettingsService` |
| `learning.v1` | `YearReportTemplateService`, `YearReportService` |
| `comm.v1` | `AnnouncementService`, `ListRequestService`, `ConsentService`, `ConferenceService`, `ConferenceRoundService`, `ConferenceNoteService`, `MessageService`, `PhoneListService`, `ChildCalendarService`, `CommSettingsService` |

**Built with their slices:**
- `core.v1` `SchoolYearService`: `ListSchoolYears` (every signed-in role: the years the caller may choose, with their state, for every filter), `SaveYearWeeks` (the table of a class with half-days, lunch and *geprüft*, one transaction over the features), `PreviewYearRelease` (whom it tells, an example, what is open), `ReleaseSchoolYear` (step-up, `fingerprint`, `override_reason`, `message`; answers with the time at which it takes effect), `TakeBackYearRelease`, `GetMySchoolYear` (the page of the family) ([SCHOOL-YEAR](SCHOOL-YEAR.md)); `PupilExportService` (pupil lists and statistics); `GovernanceService`: `VerifyChain`, DSAR, retention, deletion requests, privacy notices, breach scope.
- `learning.v1`: learning reports (draft, comment, release, new version), `SaveLearningSettings` (the template; school admin), support plans and therapy slots (step-up, audited), transition documents.
- `safety.v1`: early pickups, broadcasts and acknowledgements, excursions (count, hand over, new return time, end), incidents, medication (record a dose once, given or not given).
- `comm.v1`: volunteers. `absences.v1`: leave requests.
- `finance.v1`: tariffs, split contracts, billing runs (consume `billable_lines`), credit notes, payment plans, dunning, camt import, refunds, exports, certificates.
- `admissions.v1`: pipeline, waitlist and capacity, information evenings and trial days, trial feedback, offers, `AcceptContract` (applicant link), sibling application, settings, re-enrollment; the inquiry itself is the public HTTP route `/inquiry`.
- `m365.v1`: binding status, retry.

**Rules every service follows:**
- **Stored answers** (`processed_commands`) hold IDs, versions and days, never a content, a name, a category, a note or a reason; a repeated command reads those from the rows.
- **Live events** carry IDs alone, and an event whose very ID would tell its readers too much is empty: `LunchListChanged` names neither a day nor a person, because the lists of the team have readers who must not learn where a child is; `TeamDayChanged`, `MealSettingsChanged` and `StaffMealsChanged` are empty too, `OnsiteChanged` names no person.
- **Refusals that must not tell** answer like something that does not exist: `NOT_FOUND` for a draft, a personal offering of another circle, a special day before its release, an own list of somebody else, a letter not sent to the caller.
- **Preview before a change that reaches others:** `preview`, `check_only` or an answer with `warnings` writes nothing and says what the change would do and whom it tells; the change itself takes the state that was seen (`row_version`, `opened`, `seen`, `fingerprint`, or the number to be deleted in `confirmed_…`) and answers `ABORTED` `stale` when it moved.
- **Notices** are rendered on the server in the caller's language from the Go catalogs, through a renderer every feature registers for its kinds, so the shell loads no feature dictionary.
- **Files:** one message carries at most 240 KiB (the transport 256 KiB), a larger file travels as a stream of pieces, each authorized anew; a file over the limit of a single message is `too_large` and leaves no trace. Uploads go over plain HTTP. A CSV is UTF-8 with a byte order mark and `,` as the separator (one format for every export); a cell that a spreadsheet would run as a formula (leading `=`, `+`, `-`, `@`, tab or carriage return, also after blanks) gets a leading apostrophe, except the `external_id` column, which must round-trip. Screen and PDF render the same messages after the same `authz` check; the layouts of the epochs are in `internal/domain/epochs/printouts` on `internal/pdf`. A printout tells nobody; a file the school admin downloads from the reports writes an audit row.
- **Browser only:** an RPC that uncovers a login, reads health or phone data in a list, sends an answer of a survey or streams a document is `browser_only` and refused for an API key ([API-AND-MCP](API-AND-MCP.md)).
- **Search:** about 70 offerings per epoch, so `SearchOfferings` is a plain filtered query, no search index.

## 4. Errors, Warnings, Overrides

| Code | Meaning |
| :--- | :--- |
| `INVALID_ARGUMENT` | Hard validation failure (IBAN/QRR, Type S field, charset) |
| `UNIMPLEMENTED` | Feature disabled in this installation |
| `UNAUTHENTICATED` | Session expired or invalid |
| `PERMISSION_DENIED` | `authz` refusal, including an override by someone who does not own the rule |
| `FAILED_PRECONDITION` | Hard rule only: `MFA_REQUIRED`, `STEP_UP_REQUIRED`, immutable voucher, prerequisite cycle |
| `ALREADY_EXISTS` | Slot/seat race lost, duplicate run |
| `ABORTED` | `row_version` conflict (`STALE`): reload and retry; `stale`: the settings moved on (`expected_version`), or somebody else changed what the form was opened with (`opened` in `SaveClass`, `SaveOfferingTypes`, `SaveGridGradeRules`, `SaveCoachingSettings` and `SaveLevelWorkloadBands`, `from_site_id` of a moved class or room; a request without it is not compared) |
| `RESOURCE_EXHAUSTED` | Rate limit or slow-consumer reset (client resyncs) |
| `UNAVAILABLE` | Server restart (client resumes) |

**Soft rules** (deadline, window, capacity, minimum, missing data) never error. The response lists `warnings[]`, and nothing is saved yet. Then:

- the rule's owner ([PROFILES §3](../user-profiles/PROFILES.md)) repeats the call with `override_reason`, and it commits;
- in `epochs` anyone else reads whom to talk to (ADR-23): the answers carry the names (`coach_name`, the offering's teachers, `decider_names`), and an `override_reason` of somebody who does not own the rule is `PERMISSION_DENIED` `override`;
- elsewhere anyone else confirms *send to the office*: the command is stored in `override_requests` and shown to the owner, who approves or declines with a reason. The requester sees the outcome live.

| Code | Where | Held back until |
| :--- | :--- | :--- |
| `SPECIAL_DAYS_OUTSIDE` | `SaveEpoch` with dates that leave a released special day outside the epoch | the reason |
| `WORKLOAD_LOW` | `ConfirmPlan`; `Withdraw` from a confirmed plan (for the coach a hint, never a hold: owner, 2026-12-18); `UpdateOffering` with another *Modulform* that leaves plans below their target (`effect.short` names them) | the reason of the coach or the school admin |
| `WORKLOAD_LOSS` | `UpdateModule` to a kind without weekly hours that takes them from confirmed plans | the reason |
| `CAPACITY` | an enrolment over the maximum; `UpdateOffering` with a maximum below the confirmed count | the reason |
| `WINDOW_CLOSED` | `Withdraw` after the window on a plan that is not confirmed (a confirmed one answers `plan_confirmed`) | the reason of the coach or the school admin |
| `TEACHER_BUSY`, `ROOM_BUSY` | `ReleaseOffering` | the reason |
| `EPOCH_STARTED` | `CancelOffering` with enrolments | the school admin's reason |
| `TIME_WINDOW_IN_USE` | `SaveTimeWindows`, a time change of a window in use; the families, coaches and teachers concerned are told | the reason |

**Requests** (`OverrideService`): the owner sees the open requests of her rules, the school admin all, oldest first, and the decided ones of the last 30 days; both answers need a reason. A feature registers its kinds with the core registry (the owners, what the request changes, the replay, the notice kinds). An approved request replays the stored command as the decider in the same transaction; when that fails, nothing changes and the request stays open with the command's own error. Only `OverrideRequestsChanged` (the request's ID) goes to the owners, the requester and the office.

**Enrolment warnings** in `epochs.v1` need no retry and no `override_requests` row: `Enrol` saves the enrolment as `PENDING` and `DecideEnrolment` settles it; the warnings and state machines stand in [DATA-MODEL §4](DATA-MODEL.md). Staff act only on epochs of the current school year and a released next one, else `FAILED_PRECONDITION` `year_over`, or `year_in_preparation` (`REQ-CUST-ACAD-040`, `-084`); the one change of a plan of a school year that ended is `Withdraw` of an enrolment a teacher reported with *Bitte abmelden* (`REQ-CUST-ACAD-018`).

**School years** (`REQ-CUST-GOV-062`): any call that names a year, an epoch, an offering or a class of a year the caller may not see answers `NOT_FOUND`, the same for a year in preparation and for an ID that never existed. `FAILED_PRECONDITION` `year_in_preparation` (an enrolment before the release; only to staff, who know the year), `year_released` (a second release, a reset after it), `year_releasing` (any change while a release waits), `feature_not_ready:<feature>` (an enabled feature keeps something per year and does not take part), `year_begun` (a change on the page of the year from its first day on); `ABORTED` `stale` when a child, or for the release anything of the result, changed since it was read.

Errors carry a localisable key, never SQL or stack traces. Integrity stops are `INVALID_ARGUMENT` with the key `room_in_use`, `subject_in_use`, `grid_overlap:<name>` (the name of the grid that has the site and level), `level_in_use:<level>:<grids>:<students>` (the counts of grids and of students that hold it by hand), `type_in_use`, `label_taken` or `time_window_in_use` (a removal, renumbering or conversion into a fixed block of a window in use; its start and end stay editable and warn instead); a grid that offerings or self modules name is `FAILED_PRECONDITION` `grid_in_use:<count>` (also while `epochs` is off, its data stays).

## 5. Authorization of the RPCs

Every RPC belongs to one row of [PROFILES §3](../user-profiles/PROFILES.md). `core/authz/rpc.go` maps each RPC to its action, the comment of the action in `core/authz/authz.go` names the row, and the authorization matrix test (`REQ-TECH-QA-008`) has a line per RPC and persona: an RPC without a rule or a line fails CI.

- Data every page needs (theme, languages, levels and grade labels, time windows and grids, rooms, subjects, *Arten*, the list of school years) is read by every signed-in role.
- Where a row says *own* (◐), the action lets the role in and **the service decides about whom**: a guardian for the children she acts for, a coach for her coachees, a teacher for her offerings, somebody in a list only for what she reads. So does `EventService.Subscribe`, whose scopes the server chooses.
- `StaffMealService` with a `person_id`, `DocumentService` with a `user_id` and `FamilyFormService` with a `for_user_id` act for somebody else and are the office's alone.
