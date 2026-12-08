# Data Model (PostgreSQL 18)

Rationale: [ADR-02, ADR-06, ADR-07, ADR-09, ADR-23, ADR-24](../DECISIONS.md). One database = one school, no `tenant_id`.

## 1. Modelling Rules

1. **Keys:** `uuidv7()` primary keys (`PRIMARY KEY DEFAULT uuidv7()`, the one allowed use of the database clock); extensions `btree_gist` and `citext`; emails `CITEXT`.
2. **Time:** half-open `[start, end)`; `daterange` for validity, `tstzrange` for slots.
3. **Temporal keys:** `PRIMARY KEY (student_id, …, valid_period WITHOUT OVERLAPS)`. Children reference `student_enrollments (student_id, PERIOD active_period)` with `NO ACTION DEFERRABLE INITIALLY DEFERRED`. Withdrawal truncates child periods through every feature's `Lifecycle` hook, then the enrollment, in one transaction. History is never deleted.
4. **Bookings:** `EXCLUDE USING gist (teacher_id WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')`. A guardian's overlapping bookings are a service warning, not a constraint.
5. **Payloads & money:** Protobuf `BYTEA`, never untyped `JSONB`; money `BIGINT` Rappen (`amount_minor`).
6. **Concurrency:** editable aggregates carry `row_version`; stale writes return `ABORTED`.
7. **Overrides:** records with soft rules carry `override_reason`, `override_by`, `override_at` (normally `NULL`); soft `CHECK`s accept the row when `override_reason IS NOT NULL`. A request from someone who may not override is stored in `override_requests` ([PROTO §4](PROTO-CONTRACTS.md)); an `epochs` enrolment with a warning is stored as `PENDING` instead (§4).
8. **Ownership:** every table belongs to core or to exactly one feature. Feature tables reference only core tables, never another feature's. What features need from each other goes through core ([OVERVIEW](OVERVIEW.md)).
9. **External records:** imported records (core people, and `modules` and `module_offerings` from the catalog import) carry `external_source` + `external_id` (`UNIQUE` together). A local correction of an imported field is a `field_overrides` row and survives the next sync.
10. **Retention:** every personal-data table registers a category in `retention_policies` (§5). Retention, DSAR and key-rotation hooks of every feature run even when the feature is disabled.

## 2. Families and People

The model never assumes *1 child → 1 family → 1 address → 1 debtor*.

```mermaid
erDiagram
    STUDENTS ||--|{ STUDENT_ENROLLMENTS : "active_period, grade, class, coach"
    CLASSES ||--o{ STUDENT_ENROLLMENTS : ""
    STUDENTS ||--|{ STUDENT_GUARDIANS : "flags"
    GUARDIANS ||--|{ STUDENT_GUARDIANS : ""
    HOUSEHOLDS |o--|{ GUARDIANS : "Type S address (optional)"
```

- **`student_enrollments`:** `grade` (HarmoS 1–11; the level Primary/OS is derived), `class_id`, nullable `coach_user_id` (the student's coach, *Lernbegleitung*; default: the class teacher from `classes.class_teacher_user_id`). A change emits `AuthzFactsChanged`.
- **Staff** are `users` with roles and `external_*`; there is no separate staff table.
- **`guardians.household_id`** is nullable (a roster gives only names and emails). Imported guardians default to `custody` + `academic_view`.
- **`student_guardians` flags:** `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only` + `valid_period`. Changes go to `guardian_link_history` and emit `AuthzFactsChanged`.
- Features hang their own rows off these core tables: `finance` splits a contract into shares (one debtor and QRR each); `bus` subscribes per weekday, so each household can have its own stop.

## 3. Tables

### Core (always present)

| Area | Tables | Key constraints |
| :--- | :--- | :--- |
| School & auth | `school_settings` (1 row, incl. `theme`), `users` (incl. `roles`, `preferred_locale`, `appearance`), `auth_sessions` (incl. `second_factor_at`), `auth_email_tokens`, `auth_oauth_states`, `auth_oauth_links`, `auth_passkeys`, `auth_passkey_ceremonies`, `auth_totp` (secret sealed, `last_used_totp_step`), `auth_recovery_codes` (Argon2id hashes, single use), `auth_ws_tickets`, `device_pairings`, `recovery_requests` | Hashed tokens; `DELETE … RETURNING` redemption; `roles` bitmask; `CHECK (opened_by <> approved_by)` on recovery; `theme` and `appearance` are Protobuf ([FRONTEND §3](FRONTEND-AND-UX.md)) |
| People | `households`, `guardians`, `guardian_link_history`, `students`, `student_guardians`, `academic_years`, `classes`, `student_enrollments`, `rooms`, `subjects`, `time_windows`, `staff_substitutions`, `authorized_pickup_persons`, `pickup_restrictions`, `emergency_contacts`, `student_diet_tags` | Type S: `postal_code`, `town`, `country_code` `NOT NULL`; `street` (70), `building_number` (16) nullable. `rooms (name UNIQUE)` and `subjects (name UNIQUE, prefix char(3) UNIQUE)` are school settings (`REQ-CUST-GOV-024`); a row in use cannot be deleted, a subject's prefix never changes. `time_windows (weekday, position, starts_at, ends_at, kind, label)`, `UNIQUE (weekday, position)`, is the school's weekly grid: `kind` ∈ `MODULE` (takes offerings) and `FIXED` (a labelled block such as *Coaching*: takes no offerings, shown in every week grid and calendar). Diet/allergen tags: see below |
| Adapters | `sync_runs`, `sync_issues`, `field_overrides (entity, id, field, reason, by, at)`, `export_targets` | Per-run report: created, updated, overridden, missing. An export is a download with a history row; `export_targets` (an HTTPS `POST` with a token) is built only when the school's administration system is known (in no phase) |
| Cross-feature | `billable_lines`, `override_requests` | Features write billable lines; `finance` or the `BillingSink` consumes them once (`consumed_at`). `override_requests`: command, payload `BYTEA`, warnings, status, decider |
| Notifications & calendar | `notifications`, `notification_preferences`, `push_subscriptions`, `email_delivery_status`, `ical_feeds` | `notifications`: one row per recipient, written by core `notify` in the transaction of the change (category, notice kind, subject: a student, an offering or the own account; Protobuf payload with the kind's parameters: before, after, actor and message; `read_at`); the text is rendered on the server from the Go catalogs when the list is read ([PROTO §3](PROTO-CONTRACTS.md)); the email is a `background_jobs` row of the same transaction; a row is listed only while `authz` still allows its subject ([PROFILES §3](../user-profiles/PROFILES.md), *Changes and who is informed*). iCal tokens stored as SHA-256; a push subscription is deleted with its session; a hard bounce is a synchronous SMTP rejection |
| Governance | `consents`, `documents`, `admin_audit_log`, `retention_policies`, `deletion_reports`, `privacy_notices`, `notice_acknowledgements`, `dsar_requests`, `incident_records` | `admin_audit_log` is `INSERT`-only and stores IDs, field names and values; consent per purpose with `valid_period` |
| Infra | `domain_events`, `outbox_cursor` (1 row), `background_jobs`, `processed_commands`, `maintenance_notices`, `feedback_items` | `published_seq` stamped by the relay; `processed_commands` is written in the command's own transaction; `feedback_items` is written only when `SCHULKERN_ENV` is `test` or `development` and survives the nightly reset (an item of a demo visitor, `from_demo` with its `demo_session_id`, for 7 days) |
| Audit schema | `audit.entries` + functions `append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune` | Owned by `schulkern_audit_owner`; the app role has `EXECUTE` on these five `SECURITY DEFINER` functions and no table privilege ([OPERATIONS §1](OPERATIONS-AND-DEPLOYMENT.md)) |

**Diet/allergen tags** (`student_diet_tags`) are a core projection for kitchen, care and trips: consent-gated, no medical detail, not health tier, not written to the access log. The office maintains them; `health` refreshes them when it is enabled. A tag marked life-threatening stays visible to supervising staff after consent is revoked (vital interest).

### Features

| Feature | Tables | Key constraints |
| :--- | :--- | :--- |
| `epochs` | `epochs`, `modules`, `module_rules`, `module_offerings`, `module_offering_teachers`, `epoch_plans`, `enrolments`, `draw_runs`, `self_modules`, `module_completions`, `self_reflections`, `plan_reflections`, `self_module_time_entries` | See §4 |
| `schedules` | `student_weekly_schedules`, `schedule_change_requests` | `halfdays_mask bit(10) CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)`; implements `Presence` |
| `learning` | `learning_reports`, `support_plans`, `therapy_slots` | Released reports immutable (`sha256`); support plans in the health tier |
| `health` | `student_health_profiles` | Encrypted fields (ADR-07) |
| `absences` | `absences`, `leave_requests` | Leave decided individually, no quota (ADR-22); emits the core fact `StudentAbsenceChanged` |
| `meals` | `meal_subscriptions`, `meal_day_overrides`, `menus` | `UNIQUE (student_id, meal_date)` with separate `kitchen_attending` / `billable` |
| `bus` | `bus_routes`, `bus_stops`, `bus_subscriptions`, `bus_ride_overrides`, `bus_checkins` | Check-ins idempotent |
| `care` | `care_offers`, `care_bookings`, `care_checkins` | Capacity and its own cutoff are soft rules |
| `safety` | `attendance_sessions`, `attendance_records`, `missing_child_cases`, `emergency_broadcasts`, `broadcast_acks`, `evacuation_events`, `evacuation_marks`, `incident_reports`, `medication_plans`, `medication_administrations` | `UNIQUE (session_id, student_id)`; expected children come from `Presence` |
| `comm` | `announcements`, `announcement_responses`, `read_receipts`, `threads`, `messages`, `quiet_hours`, `conference_slots`, `conference_bookings`, `conference_booking_attendees`, `photo_tags`, `volunteer_shifts`, `volunteer_signups` | Conference slots may name a core `rooms` row |
| `finance` | `billing_accounts`, `tariffs`, `tuition_contracts`, `tuition_contract_shares`, `invoices`, `invoice_lines`, `credit_notes`, `deposits`, `payment_plans`, `dunning_events`, `bank_transactions`, `payment_allocations`, `credit_balances`, `refunds`, `income_declarations`, `accounting_exports`, `archive_manifest` | `UNIQUE (qrr)`; `UNIQUE (bank_account_id, acct_svcr_ref)`; `CHECK (currency = 'CHF' OR reference_type <> 'QRR')`; hash-chained `archive_manifest`; implements `FeePreview` |
| `admissions` | `applicants`, `applicant_guardians`, `applicant_links`, `info_events`, `trial_slots`, `trial_bookings`, `trial_feedback`, `offers`, `contract_acceptances` | Status state machine; `UNIQUE (applicant_id)` on acceptance |
| `m365` | `m365_bindings` | Only for enrollments at OS level |

All migrations run whatever `SCHULKERN_FEATURES` says, so enabling a feature needs no data step. The database roles are created by the idempotent, versioned `schulkern bootstrap` ([OPERATIONS §4](OPERATIONS-AND-DEPLOYMENT.md)), not by the app's migration runner; the `audit` schema DDL is applied the same way and arrives with its first user (`health`, Phase 5).

## 4. Epoch Modules (`epochs`)

Model and rationale: [ADR-27](../DECISIONS.md). Offerings use the core `time_windows`, not half-days.

| Table | Columns that matter | Constraints |
| :--- | :--- | :--- |
| `epochs` | `academic_year_id`, `number`, `active_period`, `enrolment_window tstzrange`, `closing_week daterange`, `draw_seed bigint` | Any number per year (default 5); `closing_week` inside `active_period`; `draw_seed` is random, set when the epoch is created and shown to the school admin only |
| `modules` (catalog) | `code`, `title`, `subject_id` (core `subjects`, nullable = *ohne Fach*), `description` (the overview), `completion_criteria`, `learning_goals text[]`, `additional_info`, `kind`, `workload_ws numeric(3,1)` (default for its offerings), `owner_user_id` (the teacher who created it), `excluded_from_evaluation boolean NOT NULL DEFAULT false` (`REQ-CUST-ACAD-028`), `archived_at` (`REQ-CUST-ACAD-029`), optional `external_source` + `external_id` | `UNIQUE (code)`, generated once and never changed or reused (also not after a deletion): the subject's prefix (`MOD` without a subject), a hyphen and the next running number of that prefix with at least three digits, e.g. `WER-014` (this is the only place that defines the rule); `kind` ∈ `GUIDED`, `GUIDED_TASKS`, `TASKS`, `SELF`, `STUDY_TIME`; the author must enter only `title`, subject, `kind`, `workload_ws` (none for `STUDY_TIME`) and `description`; `learning_goals` holds at most 15 lines of at most 200 characters, in the author's order |
| `module_rules` | `module_id`, `kind`, `grade_from`, `grade_to`, `requires_module_id` | `kind` ∈ `GRADE_RANGE` (HarmoS grades, one bound may be `NULL`), `PREREQUISITE` (one row per required module; `WITH RECURSIVE … CYCLE` rejects cycles), `AGREEMENT`; all optional, none blocks an enrolment |
| `module_offerings` | `module_id`, `epoch_id`, `group_label`, `topic`, `weekday`, `first_window`, `last_window` (all three `NULL` = no fixed time), `room_id`, `workload_ws numeric(3,1)`, `pass_percent`, `min_participants`, `max_participants`, `personal_for_student_id`, `status`, `released_at`, optional `external_source` + `external_id` | `first_window <= last_window`, both exist in `time_windows` for that weekday; `status` ∈ `DRAFT`, `RELEASED`, `CANCELLED`; only `RELEASED` offerings are visible to students and guardians and take enrolments; `STUDY_TIME` has no workload; `topic` (the epoch's theme, optional text) and `pass_percent` (0–100, optional) can be changed in every state |
| `module_offering_teachers` | `offering_id`, `user_id` | One or two teachers per offering |
| `epoch_plans` | `student_id`, `epoch_id`, `state`, `target_min_ws`, `target_max_ws`, `submitted_at`, `confirmed_by`, `confirmed_at`, `coach_remark`, override columns | `UNIQUE (student_id, epoch_id)`; `state` ∈ `DRAFT`, `SUBMITTED`, `CONFIRMED`; `coach_note` (the coach's note on confirming or sending back) and `returned_at`, `returned_by` (set when the coach sends the plan back, cleared on the next submit) are further columns; `coach_remark` is optional text (≤ 500 characters) for the epoch report |
| `enrolments` | `plan_id`, `offering_id`, `status`, `warnings text[]`, `student_note`, `decided_by`, `decided_at`, `decision_comment`, `alternative_offering_id`, `entered_by`, `draw_run_id`, `trial boolean`, `cancelled_at`, `cancel_reason`, override columns (a place over the maximum) | `UNIQUE (plan_id, offering_id)`; `status` ∈ `PENDING`, `REQUESTED`, `CONFIRMED`, `WAITLISTED`, `REJECTED`, `CANCELLED`; `PENDING` only with at least one warning; `trial` enrolments are never `REQUESTED` or `WAITLISTED`; `REJECTED` only with a `decision_comment`; `cancel_reason` ∈ `REMOVED` (before the epoch started), `WITHDRAWN` (after it started), `MOVED`, `PROMOTED`, `OFFERING_CANCELLED` |
| `draw_runs` | `epoch_id`, `offering_id`, `run_at`, `requests`, `result_sha256` | `UNIQUE (offering_id)`: one per limited offering, written by the draw job at window close; the same seed and input give the same hash |
| `self_modules` | `student_id`, `epoch_id`, `title`, `goals`, `commitments`, `workload_ws`, optional weekday + window, `state`, `decided_by`, `decision_comment` | `state` ∈ `PROPOSED`, `REVISION_REQUESTED`, `APPROVED`; approved ones count toward the workload |
| `module_completions` | `enrolment_id` or `self_module_id`, `status`, `assessed_on`, `required_percent`, `tests_percent`, `tasks_percent`, `retake_on`, `retake_percent`, `goal_ratings bytea`, `comment`, `recorded_by` | `status` ∈ `COMPLETED`, `NOT_COMPLETED`; one per participant and offering (the completion sheet); percentages 0–100; `retake_on >= assessed_on`; `goal_ratings` is a Protobuf list of goal text + level (1–3), copied from `modules.learning_goals` when recorded |
| `self_reflections` | `enrolment_id`, `payload bytea`, `updated_at` | `UNIQUE (enrolment_id)`; Protobuf payload: goal text + level (1–3) per learning goal, three answers before and the review after the assessment (`REQ-CUST-ACAD-020`) |
| `plan_reflections` | `student_id`, `epoch_id`, `week_start date` (`NULL` = the epoch reflection), `payload bytea`, `updated_at` | `UNIQUE NULLS NOT DISTINCT (student_id, epoch_id, week_start)`; `week_start` is a Monday inside the epoch; Protobuf payload: three answers; read-only after the epoch's end (`REQ-CUST-ACAD-024`) |
| `self_module_time_entries` | `self_module_id`, `worked_on date`, `minutes`, `note` | `minutes` 5–600; `worked_on` inside the epoch and not after the business date of the write; `note` ≤ 200 characters; read-only once the self module's completion is recorded (`REQ-CUST-ACAD-025`) |

- **Authoring:** a teacher writes only modules with their `owner_user_id` and offerings they are assigned to (`module_offering_teachers`); the school admin writes all. A new offering takes the module's `workload_ws` and starts as `DRAFT`. Copying an offering creates a `DRAFT` in the target epoch with the same module, group, weekday and windows, room, teachers, workload, pass mark and min/max; the `topic` is not copied; the school admin can copy all offerings of an epoch this way. Lowering `max_participants` below the number confirmed is the soft rule `CAPACITY` (reason; nobody loses a place). An offering with `personal_for_student_id` is returned only to that student, the student's guardians and coach, its teachers, the office and the school admin; for everyone else it does not exist (`NOT_FOUND`, never in search, week grid or lists). A teacher cancels an own offering only while it has no enrolments. A module is deleted only while none of its offerings was ever released (its drafts and the prerequisite rules naming it go with it); otherwise it is only archived (`archived_at`), which hides it from the module lists and refuses new or copied offerings (`FAILED_PRECONDITION`) and changes nothing that exists.
- **Enrolment warnings:** computed when the enrolment is saved and stored in `warnings`: `RULE_GRADE` (the student's `grade` is outside a `GRADE_RANGE`), `RULE_PREREQUISITE` (no `CONFIRMED` enrolment in an offering of the required module in an earlier epoch; its completion is shown, not required), `RULE_AGREEMENT` (always), `CLASH` (the weekday and window overlap another enrolment in `PENDING`, `REQUESTED` or `CONFIRMED`, a trial or an approved self module with a window; offerings without a fixed time never clash; a pick that names the enrolment it replaces in that window swaps atomically and does not clash), `WINDOW_CLOSED` (after the epoch's `enrolment_window`) and `TRIAL` (always, on a trial enrolment). When a teacher of the offering or the school admin changes the time of a released offering, `CLASH` is added to the enrolments that now overlap; their status does not change, and the students, guardians and coaches are notified in the same transaction.
- **Pending and decision:** an enrolment with a warning is stored as `PENDING` with the optional `student_note`; it holds no place and takes no part in the draw. A teacher of the offering, the student's coach or the school admin decides (`decided_by`, `decided_at`, optional `decision_comment`): accepted → `CONFIRMED` (no maximum, or a free place after the draw), `REQUESTED` (maximum, draw still ahead) or `WAITLISTED` (maximum, no free place after the draw); rejected → `REJECTED`, comment required. An accepted enrolment keeps its warnings and shows them as a badge with the decider and comment. Someone who may decide and enrols on a student's behalf accepts in the same step; an enrolment with a warning entered by the secretary stays `PENDING`. A plan can be confirmed while enrolments are pending.
- **Plan states:** submitting sets `SUBMITTED`; the coach confirms (`CONFIRMED`, `coach_note`) or sends back (`DRAFT`, `returned_*`, `coach_note`). A change by the student or a guardian inside the window returns a `SUBMITTED` or `CONFIRMED` plan to `DRAFT` and notifies the coach; changes by staff (on behalf, move, promotion) and accepted pending enrolments leave the state as it is.
- **Other plan warnings:** with `schedules` enabled, a window outside the student's half-days (`Presence`) is a hint on the plan.
- **Trial** (`enrolments.trial`, *Schnuppern*; [ADR-27](../DECISIONS.md)): always saved as `PENDING` with `TRIAL`; accepted → `CONFIRMED`. A trial enrolment occupies its window for `CLASH`, but is left out of the plan total, the places, the draw, the completions and the prerequisite check. Turning it into a regular enrolment clears the flag and runs the normal `Enrol` path (warnings, places, window).
- **Workload:** the school's bands are a setting (`school_settings.workload_bands`, default 16–18 / 22–24 / 28 WS; the lowest value is the minimum). A new plan copies `target_*` from the student's latest plan, else the school's lowest band; the coach changes it to another of the school's bands. The plan total is the sum of `workload_ws` over active enrolments (`REQUESTED`, `CONFIRMED`) and approved self modules, leaving out offerings of a module with `excluded_from_evaluation` (counted like `STUDY_TIME`); `PENDING` enrolments are shown next to it as open. Below the minimum is `WORKLOAD_LOW`, which the coach confirms with a reason (override columns of `epoch_plans`, [ADR-23](../DECISIONS.md)).
- **Places:** an enrolment without a warning in an offering without `max_participants` is `CONFIRMED` at once. With a maximum it is `REQUESTED` while the window is open. The draw is one `background_jobs` row due at the end of the epoch's `enrolment_window` (moved when the window is edited before it ran); it runs in one transaction and there is no RPC to preview, start or repeat it. Step 1, for every limited released offering without a `draw_runs` row, in the order of their `id`: order its `REQUESTED` enrolments by `sha256(draw_seed ‖ offering_id ‖ student_id)`, confirm up to the maximum, set the rest to `WAITLISTED`, write the `draw_runs` row. Step 2, for the waitlisted enrolments in the order (offering `id`, lottery position): move the student to `alternative_offering_id` if it has a free place after step 1, otherwise list the plan for the coach. Once an offering has its `draw_runs` row, a free place is taken directly (`CONFIRMED`) and a full offering waitlists at the end of its list, also when the window is extended later. A cancellation promotes the first waitlisted enrolment (lottery order) in the same transaction; the enrolment the student leaves for it gets `cancel_reason = PROMOTED`.
- **Removal:** removing an enrolment sets it to `CANCELLED` with `cancelled_at` and `cancel_reason`; inside the enrolment window the student or guardian does it directly. Enrolling again in the same offering (the *Rückgängig* of the removal, or later) re-uses the row: with unchanged warnings an earlier acceptance (`decided_by`, comment) still holds and the enrolment is active again in the state it would have now; otherwise it is treated as new.
- **After the window:** a new enrolment by a student or guardian is `PENDING` with `WINDOW_CLOSED`; a removal is stored in `override_requests` for the coach (decided in the coachee's plan; a place over the maximum is decided by the offering's teacher in the participant list; the school admin sees all in the office inbox). Only an enrolment with `cancel_reason = WITHDRAWN` counts as withdrawn (*abgebrochen*). Plans that are not `CONFIRMED` at window close are listed for the coach, enrolments still `PENDING` for the coach and the offering's teachers; nothing is assigned automatically.
- **Cancelling an offering** sets its enrolments to `CANCELLED` (`OFFERING_CANCELLED`) and re-opens that window for the affected plans.
- **Reports** (`REQ-CUST-ACAD-019`, `REQ-CUST-ACAD-026`): the epoch report, the year report, the coach statistics, the school statistics and a teacher's students of the year are queries over `epoch_plans`, `enrolments`, `self_modules` and `module_completions`, run on request. There is no report table, no stored aggregate and no stored PDF; the only stored field is `epoch_plans.coach_remark`.
  - **Figures:** WS enrolled is the plan total (see Workload); WS completed sums the modules with `COMPLETED`; a module without a `module_completions` row is *offen*; a completion with `retake_on` is marked *im 2. Versuch*. Withdrawn enrolments (see After the window) are listed as *abgebrochen* with their WS and are in neither sum. `STUDY_TIME` and a module with `excluded_from_evaluation` are listed without WS and not counted as a module, completed or not completed; the flag is read at query time, so changing it applies to every epoch. Goal ratings and self-reflections are not part of a report.
  - **Provisional:** a report that covers an epoch whose `active_period` has not ended is *vorläufig*.
  - **Below the target:** WS completed (WS enrolled while the epoch runs) is under `target_min_ws`.

### Roster files (`RosterSource` CSV)

One code path for the day-1 import and every later sync. UTF-8 (BOM tolerated), `;` or `,` detected, dates `YYYY-MM-DD`, fixed headers:

| File | Columns |
| :--- | :--- |
| `students.csv` | `external_id`, `first_name`, `last_name`, `birth_date`, `grade`, `class`, `student_email` (optional), `guardian1_first_name`, `guardian1_last_name`, `guardian1_email`, `guardian2_first_name`, `guardian2_last_name`, `guardian2_email` |
| `staff.csv` | `external_id`, `first_name`, `last_name`, `email`, `roles`, `class` (optional, class teacher) |

Students and staff are matched only on `external_id`; guardians by email. Valid rows are applied, invalid rows become `sync_issues`. A record missing from the source is flagged, never deleted. Invitations are sent in waves the admin starts, never by the sync.

### Catalog files (import kind `catalog`, registered by `epochs`)

The same runner, file rules, dry run and report as the roster (`REQ-CUST-ACAD-022`); school admin only.

| File | Columns |
| :--- | :--- |
| `modules.csv` | `external_id`, `title`, `subject`, `kind`, `workload_ws`, `description`, `completion_criteria`, `learning_goals` (lines separated by `\|`), `additional_info`, `owner_staff_external_id` (optional; empty = the importing school admin) |
| `offerings.csv` | `external_id`, `module_external_id`, `epoch` (number), `group`, `topic`, `weekday`, `first_window`, `last_window` (all three empty = no fixed time), `room`, `teacher1_staff_external_id`, `teacher2_staff_external_id`, `workload_ws`, `pass_percent`, `min_participants`, `max_participants` |

Modules and offerings are matched only on `external_id`; codes are generated. Offerings are created as `DRAFT`. A row whose module, teacher, room, subject, kind, epoch or time window is unknown becomes a `sync_issues` entry and is not imported. The import is one-time: a row whose `external_id` already exists is skipped and listed, nothing is updated or deleted, and no personal offering is imported. Each teacher named in the files gets one notice per run with the number of new drafts.

## 5. Retention Defaults (Configurable)

| Category | Examples | Default | At expiry |
| :--- | :--- | :--- | :--- |
| `APPLICANT` | Inquiries, trial feedback | 6 months after decision | Delete |
| `OPERATIONAL` | Absence notes, messages, roll-call details, draft plans, pending and rejected enrolments, waitlist entries, self-reflections, notifications, push subscriptions, override requests | 1 year after school year | Delete, keep anonymised counts |
| `SAFETY` | Incidents, medication logs, missing-child cases | 2 years after exit | Delete |
| `HEALTH` | Health profiles, support plans | Consent revoked, or exit + 1 year | Delete |
| `ACADEMIC` | Confirmed plans, enrolments, module completions, learning reports, certificates | 10 years after exit (cantonal guidance) | Delete |
| `FINANCIAL` | Invoices, credit notes, camt files, exports | 10 years after fiscal year end (GeBüV) | Blocked, then deleted |
| `AUDIT_HEALTH` | `audit.entries` | 2 years (≥ 1 year) | `audit.prune` deletes the oldest; a checkpoint row keeps the chain verifiable |
| `AUDIT_ADMIN` | `admin_audit_log` | 10 years | Delete. Values of personal data that was deleted earlier are purged with it; IDs and field names stay |
| `INCIDENT` | Breach/incident records | 2 years (Art. 15 DSV) | Delete |

## 6. QR-Bill & Bank Data (`finance`)

- **QRR:** 26 digits (bank prefix if required + invoice/instalment number) + recursive mod-10 check digit. EUR uses SCOR (`RF…`) or no reference ([ADR-14](../DECISIONS.md)).
- **Addresses:** SIX character set and length limits `70/16/16/35/2`.
- **Imports:** `camt.054`/`camt.053` `.001.08` only; every `TxDtls` deduplicated by `AcctSvcrRef`.
