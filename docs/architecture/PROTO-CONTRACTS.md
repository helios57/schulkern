# Protobuf Contracts & Wire Primitives

Rationale: [ADR-05, ADR-09, ADR-23, ADR-24](../DECISIONS.md). `proto/` is the single source of truth, generated with `protoc-gen-go`, `protoc-gen-go-grpc` and `ts-proto`; `buf breaking` runs in CI.

## 1. Where Protobuf Is Used

- **Browser ↔ server:** all application traffic over NgGoRPC v2. No ad-hoc JSON endpoints.
- **Stored payloads:** `domain_events.payload`, `background_jobs.payload`, policy configs and encrypted health messages are Protobuf `BYTEA`; queried values live in typed columns.
- **External formats only in adapters:** OAuth/Graph JSON, camt/pain XML, CSV, PDF, iCal, DSAR ZIP.

## 2. Primitives (`schulkern/common/v1/types.proto`)

- **Money:** `int64 amount_minor` + `Currency` (`CHF`, `EUR`), never floats. Splits round to 5 Rappen; the remainder goes to share 0, so `sum(shares) == total`.
- **Dates and times:** `LocalDate` ↔ `DATE`/`daterange`; `LocalTime` (`Europe/Zurich`) for stop times, cutoffs, quiet hours; `google.protobuf.Timestamp` ↔ `TIMESTAMPTZ` for instants.
- **Idempotency:** every mutating RPC carries `idempotency_key` (client UUIDv7), deduplicated in `processed_commands` in the same transaction.
- **Overrides:** every mutating RPC that touches a soft rule carries optional `override_reason` (§4).

## 3. Packages

One package per core area or feature. Feature packages are registered only when the feature is enabled.

| Package | Layer | Services · main responsibilities |
| :--- | :--- | :--- |
| `events.v1` | core | `EventService.Subscribe(last_seen_pub_seq) → stream EventBatch` (`oneof` per package, `SnapshotRequired`) |
| `core.v1` | core | `SessionService` (`WhoAmI` incl. enabled features, preferences) · `MasterDataService` (people, households, classes, enrollments, substitutions) · `AdapterService` (roster sync runs and reports, CSV dry-run/import, export targets) · `RolloverService` (rollover, pupil lists) · `GovernanceService` (consents, documents, DPO audit viewer + `VerifyChain`, DSAR, retention, deletion requests, privacy notices, breach scope) · `FeedbackService` (test builds only) |
| `account.v1` | core | Sessions/devices, passkeys/TOTP/recovery, step-up, notification settings, four-eyes recovery, staff on/offboarding, device pairing |
| `epochs.v1` | feature | Epochs and windows, rooms, modules, prerequisites, wishes, allocation preview/run/publish/move, fallbacks, *Eigenmodule* |
| `schedules.v1` | feature | Half-day schedules, change requests (preview/decide/withdraw) |
| `learning.v1` | feature | Learning reports, support plans, transition documents |
| `health.v1` | feature | Health profiles (step-up, audited) |
| `absences.v1` | feature | `ReportAbsence`, retroactive absences, leave requests |
| `meals.v1` · `bus.v1` · `care.v1` | features | Kitchen view and menus · routes, manifest, batch check-ins, delay notices · care bookings, pickup verification; print lists each |
| `safety.v1` | feature | Roll call, missing-child cases, late/early pickups, broadcasts + acks, evacuation, incidents, medication |
| `comm.v1` | feature | Announcements/RSVP, photo tags, threads with quiet hours, conferences, child calendar, iCal tokens, volunteers |
| `finance.v1` | feature | Tariffs, split contracts, billing runs, credit notes, payment plans, dunning, camt import, refunds, exports, certificates |
| `admissions.v1` | feature | Pipeline, trial days, offers, `AcceptContract`, re-enrollment |
| `m365.v1` | feature | Binding status, retry |

## 4. Errors, Warnings, Overrides

| Code | Meaning |
| :--- | :--- |
| `INVALID_ARGUMENT` | Hard validation failure (IBAN/QRR, Type S field, charset) |
| `UNIMPLEMENTED` | Feature disabled in this installation |
| `UNAUTHENTICATED` | Session expired or invalid |
| `PERMISSION_DENIED` | `authz` refusal |
| `FAILED_PRECONDITION` | Hard rule only: `MFA_REQUIRED`, `STEP_UP_REQUIRED`, immutable voucher, prerequisite cycle |
| `ALREADY_EXISTS` | Slot/seat race lost, duplicate run |
| `ABORTED` | `row_version` conflict (`STALE`): reload and retry |
| `RESOURCE_EXHAUSTED` | Rate limit or slow-consumer reset (client resyncs) |
| `UNAVAILABLE` | Server restart (client resumes) |

**Soft rules** (deadline, window, capacity, minimum, prerequisite, missing data) never error. The response lists `warnings[]` (e.g. `WINDOW_CLOSED`, `CAPACITY`). A caller allowed to override gets nothing saved until it repeats the call with `override_reason`; any other caller's request is saved as pending for the responsible staff member.

Errors carry a localisable key, never SQL or stack traces.
