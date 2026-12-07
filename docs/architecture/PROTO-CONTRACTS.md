# Protobuf Contracts & Wire Primitives

Rationale: [ADR-05, ADR-09](../DECISIONS.md). `proto/` is the single source of truth. Code is generated with `protoc-gen-go`, `protoc-gen-go-grpc` and `ts-proto`, and `buf breaking` runs in CI.

## 1. Where Protobuf Is Used

- **Browser ↔ server:** all interactive traffic over NgGoRPC v2. No ad-hoc JSON endpoints for application state.
- **Stored payloads:** `domain_events.payload`, `background_jobs.payload`, policy configs and the encrypted inner health messages are Protobuf `BYTEA`, with indexed values in typed SQL columns.
- **External formats live only in adapters:** OAuth/Graph/Bexio JSON, camt/pain/AbaConnect XML, booking CSV, PDF, iCal, DSAR ZIP (JSON).

## 2. Primitives (`schulkern/common/v1/types.proto`)

- **Money:** `int64 amount_minor` + `Currency` (`CHF`, `EUR`). Never `float`/`double`. Splits round to 5 Rappen, and the remainder goes to share index 0, so `sum(shares) == total`.
- **Dates and times:** `LocalDate {year, month, day}` ↔ `DATE`/`daterange` for enrollments, schedules, absences, meals and due dates. `LocalTime {hour, minute}` (`Europe/Zurich`) for stop times, cutoffs and quiet hours. `google.protobuf.Timestamp` ↔ `TIMESTAMPTZ` for instants (check-ins, messages, audit, slots).
- **Idempotency:** every mutating RPC carries `string idempotency_key` (UUIDv7, client-generated), deduplicated in `processed_commands` within the same transaction.

## 3. Services

Packages follow the core/feature split of [ADR-24](../DECISIONS.md): `events`, `core` and `account` are core; every other package belongs to one feature and is registered only when that feature is enabled. `academics.v1` splits into the `epochs`, `schedules` and `learning` services so each can be switched on alone.

| Package | Services | Main responsibilities |
| :--- | :--- | :--- |
| `events.v1` | `EventService` | `Subscribe(last_seen_pub_seq) → stream EventBatch` (`oneof` per context, `SnapshotRequired`) |
| `core.v1` | `SessionService`, `MasterDataService`, `ImportService`, `RolloverService` | `WhoAmI`, preferences, people/households CRUD, CSV dry-run/import, substitutions, rollover, pupil lists |
| `account.v1` | `AccountService`, `StaffService`, `DeviceService` | Sessions/devices, passkeys/TOTP/recovery, step-up, notification and push settings, four-eyes recovery, staff on/offboarding, out-of-office, device pairing |
| `academics.v1` | `ScheduleService`, `EpochService`, `ReportService` | Half-day schedules and change requests (preview/decide/withdraw), epochs, modules, prerequisites, wishes, allocation preview/publish/move, *Eigenmodule*, learning reports, support plans |
| `operations.v1` | `AbsenceService`, `MealService`, `BusService`, `CareService` | `ReportAbsence` (cascade), kitchen view, menus, meal overrides, routes/subscriptions, driver manifest, batch check-ins, delay notices, care bookings and pickup verification, print lists |
| `safety.v1` | `AttendanceService`, `EmergencyService`, `IncidentService` | Roll call, missing-child cases, late/early pickups, leave requests, broadcasts + acks, evacuation marks, restrictions, incidents, medication |
| `comm.v1` | `AnnouncementService`, `MessagingService`, `ConferenceService`, `CalendarService`, `VolunteerService` | Announcements/RSVP/nudges, photo tags, threads with quiet hours, conference slots/bookings, child calendar, iCal tokens, volunteer shifts |
| `finance.v1` | `TuitionService`, `BillingService`, `ReconciliationService` | Tariffs, split contracts, deposits, billing runs, waivers, credit notes, payment plans, dunning, camt import/clearing, refunds, exports, certificates |
| `admissions.v1` | `AdmissionsService` | Pipeline, waitlist, events, trial days and feedback, offers, `AcceptContract` (atomic conversion), re-enrollment |
| `compliance.v1` | `HealthService`, `DocumentService`, `AuditService`, `GovernanceService`, `M365Service` | Consents, health profiles, documents, DPO audit viewer + `VerifyChain`, DSAR, retention and deletion requests, privacy notices, breach scope export, M365 status/retry |

## 4. Error Codes

| Code | Meaning |
| :--- | :--- |
| `INVALID_ARGUMENT` | Hard validation failure (IBAN/QRR, Type S field, charset) |
| `UNIMPLEMENTED` | The feature is disabled in this installation ([ADR-24](../DECISIONS.md)) |
| `UNAUTHENTICATED` | Session expired or invalid |
| `PERMISSION_DENIED` | `authz` refusal |
| `FAILED_PRECONDITION` | Hard rule only: `MFA_REQUIRED`, `STEP_UP_REQUIRED`, immutable voucher, prerequisite cycle |
| `ALREADY_EXISTS` | Booking/slot collision, duplicate run |
| `ABORTED` | `row_version` conflict (`STALE`): reload and retry |
| `RESOURCE_EXHAUSTED` | Rate limit or slow-consumer reset (client resyncs) |
| `UNAVAILABLE` | Server restart (client resumes) |

**Soft rules ([ADR-23](../DECISIONS.md)):** mutating requests carry an optional `override_reason`. When a soft rule (deadline, window, capacity, minimum, prerequisite, missing data) is hit, the response lists `warnings[]` with codes such as `WINDOW_CLOSED` or `CAPACITY`. For a caller allowed to override, nothing is saved until it repeats the call with a reason; for any other caller, the request is saved as pending for the responsible staff member.

Errors carry a localisable key, never SQL or stack traces.
