# Protobuf Contracts & Wire Primitives

Rationale: [ADR-05, ADR-09, ADR-23, ADR-24](../DECISIONS.md). `proto/` is the single source of truth, generated with `protoc-gen-go`, `protoc-gen-go-grpc` and `ts-proto`; `buf breaking` runs in CI.

## 1. Where Protobuf Is Used

- **Browser ↔ server:** all application traffic over NgGoRPC v2. No ad-hoc JSON endpoints.
- **Stored payloads:** `domain_events.payload`, `background_jobs.payload`, `override_requests.payload`, `school_settings.theme`, `users.appearance`, `module_completions.goal_ratings`, `self_reflections.payload`, policy configs and encrypted health messages are Protobuf `BYTEA`; queried values live in typed columns.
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
| `events.v1` | core | `EventService.Subscribe(last_seen_pub_seq) → stream EventBatch` of `Event{published_seq, type, entity_id, row_version, bytes payload}`, or `SnapshotRequired`. Imports no feature message |
| `core.v1` | core | `SessionService` (`WhoAmI`: roles, enabled features, appearance) · `SettingsService` (`GetTheme`/`SetTheme`, school settings, calendar and holidays) · `MasterDataService` (people, households, classes, enrollments, rooms, diet tags, substitutions) · `AdapterService` (upload dry-run/apply per import kind: the roster, and kinds a feature registers such as the `epochs` catalog import; sync runs and issues, field overrides, invitation waves, export targets) · `OverrideService` (list and decide `override_requests`) · `RolloverService` (rollover, pupil lists) · `GovernanceService` (consents, documents, DPO audit viewer + `VerifyChain`, DSAR, retention, deletion requests, privacy notices, breach scope) · `FeedbackService` (only when `SCHULKERN_ENV=test`) |
| `account.v1` | core | `AccountService` (sessions/devices, TOTP/passkeys/recovery codes, step-up, `SetAppearance`, the notification list (`ListNotifications`, `MarkNotificationsRead`; only the caller's own, filtered by `authz` on the subject) and notification settings, iCal feed tokens) · `StaffService` (four-eyes recovery, on/offboarding) · `DeviceService` (pairing) |
| `epochs.v1` | feature | `CatalogService` (epochs with enrolment window and closing week; for a teacher's own modules and offerings, for the school admin all: `ListMyModules`, `CreateModule` (code generated; overview required, completion criteria, `repeated string learning_goals` (≤ 15) and additional information optional), `UpdateModule`, `SetModuleRules`, `CreateOffering`, `UpdateOffering` (in every state, also with enrolments; a change of time, room or teachers notifies the enrolled students, guardians and coaches with an optional `message` and returns the plans that now clash), `ReleaseOffering`, `CopyOffering` from an earlier epoch as `DRAFT` (without the topic), `CancelOffering`; a personal offering answers `NOT_FOUND` to everyone outside its circle) · `PlanService` (`GetWeekGrid`: time windows × released offerings with free places; `SearchOfferings`: the epoch's released offerings by text (module, topic, subject, teacher) and filters (subject, weekday, kind, fits the free time windows, places free), each with the student's status and expected warnings; `GetPlan`; `Enrol` (always saves; returns the status and `warnings[]`; on a removed enrolment it restores it; `trial = true` for *Schnuppern*; on a trial enrolment without the flag it turns it into a regular one), `Withdraw` (direct inside the enrolment window), `SetAlternative`; `SubmitPlan`; all also on a student's behalf; `ListPendingEnrolments` and `DecideEnrolment` (accept, or reject with a comment) for the offering's teacher, the student's coach and the school admin) · `CoachService` (`ListCoachees`: plan state, workload vs. band, pending enrolments, open requests; `SetTargetBand`; `ConfirmPlan`; `MoveEnrolment`; `SetCoachRemark`) · `DrawService` (`RunDraw(seed)` at window close, `GetEnrolmentOverview` per offering incl. waitlist) · `SelfModuleService` (propose, revise, approve) · `CompletionService` (`RecordCompletions` per offering: per participant the completion sheet with status, assessment date, percent required and achieved, assignments percent, second attempt, `repeated GoalRating{goal, level}` and comment; `GetCompletionSheet` for the participant's circle; `SaveSelfReflection` / `GetSelfReflection` per enrolment, `REQ-CUST-ACAD-020`) · `ReportService` (`GetEpochReport` per student and epoch, `GetYearReport` per student and school year, `GetCoachStatistics` per epoch or school year for the caller's coachees, for the school admin any coach's; computed on request ([DATA-MODEL §4](DATA-MODEL.md)); the same messages are rendered as PDF by the core print route `GET /api/v1/print/{list}` ([REALTIME §1](REALTIME-AND-TRANSPORT.md)) after the same `authz` check, so screen and PDF agree) · `ParticipantService` (`MyWeek`, participant lists per offering; CSV/PDF via `ExportSink` and the print route) |
| `schedules.v1` | feature | Half-day schedules, change requests (preview/decide/withdraw) |
| `learning.v1` | feature | Learning reports, support plans, therapy slots, transition documents |
| `health.v1` | feature | Health profiles (step-up, audited) |
| `absences.v1` | feature | `ReportAbsence`, retroactive absences, leave requests |
| `meals.v1` · `bus.v1` · `care.v1` | features | Kitchen view and menus · routes, manifest, batch check-ins, delay notices · care bookings, pickup verification; print lists each |
| `safety.v1` | feature | Roll call, missing-child cases, late/early pickups, broadcasts + acks, evacuation, incidents, medication |
| `comm.v1` | feature | Announcements/RSVP, photo tags, threads with quiet hours, conferences, child calendar (all `CalendarSource`s), volunteers |
| `finance.v1` | feature | Tariffs, split contracts, billing runs (consume `billable_lines`), credit notes, payment plans, dunning, camt import, refunds, exports, certificates |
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

**Soft rules** (deadline, window, capacity, minimum, missing data) never error. The response lists `warnings[]` and nothing is saved yet. Codes in `epochs.v1` on this path: `WORKLOAD_LOW`, `CAPACITY`, and `WINDOW_CLOSED` for a removal after the window. Then:

- the rule's owner ([PROFILES §3](../user-profiles/PROFILES.md)) repeats the call with `override_reason`, and it commits;
- anyone else confirms *send to the office* (in `epochs`: *send to my coach*): the command is stored in `override_requests` (payload, warnings, `PENDING`) and shown to the owner, who approves (core replays the stored command with the `override_reason`) or declines with a reason. The requester sees the outcome live.

**Enrolment warnings** in `epochs.v1` (`RULE_GRADE`, `RULE_PREREQUISITE`, `RULE_AGREEMENT`, `CLASH`, `WINDOW_CLOSED`, `TRIAL`) need no retry and no `override_requests` row: `Enrol` saves the enrolment as `PENDING` with its warnings and the optional `student_note`, and `DecideEnrolment` moves it to `CONFIRMED`, `REQUESTED`, `WAITLISTED` or `REJECTED` ([DATA-MODEL §4](DATA-MODEL.md), [ADR-27](../DECISIONS.md)). About 70 offerings per epoch: `SearchOfferings` is a plain filtered query, no search index.

Errors carry a localisable key, never SQL or stack traces.
