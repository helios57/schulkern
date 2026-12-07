# Data Model (PostgreSQL 18)

Rationale: [ADR-02, ADR-06, ADR-07, ADR-09, ADR-23, ADR-24](../DECISIONS.md). One database = one school, no `tenant_id`.

## 1. Modelling Rules

1. **Keys:** `uuidv7()` primary keys; extensions `btree_gist` and `citext`; emails `CITEXT`.
2. **Time:** half-open `[start, end)`; `daterange` for validity, `tstzrange` for slots.
3. **Temporal keys:** `PRIMARY KEY (student_id, …, valid_period WITHOUT OVERLAPS)`. Children reference `student_enrollments (student_id, PERIOD active_period)` with `NO ACTION DEFERRABLE INITIALLY DEFERRED`. Withdrawal truncates child periods through every feature's `Lifecycle` hook, then the enrollment, in one transaction. History is never deleted.
4. **Bookings:** `EXCLUDE USING gist (teacher_id WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')`. A guardian's overlapping bookings are a service warning, not a constraint.
5. **Payloads & money:** Protobuf `BYTEA`, never untyped `JSONB`; money `BIGINT` Rappen (`amount_minor`).
6. **Concurrency:** editable aggregates carry `row_version`; stale writes return `ABORTED`.
7. **Overrides:** records with soft rules carry `override_reason`, `override_by`, `override_at` (normally `NULL`); soft `CHECK`s accept the row when `override_reason IS NOT NULL`. A request from someone who may not override is stored in `override_requests` ([PROTO §4](PROTO-CONTRACTS.md)).
8. **Ownership:** every table belongs to core or to exactly one feature. Feature tables reference only core tables, never another feature's. What features need from each other goes through core ([OVERVIEW](OVERVIEW.md)).
9. **External records:** imported core records carry `external_source` + `external_id` (`UNIQUE` together). A local correction of an imported field is a `field_overrides` row and survives the next sync.
10. **Retention:** every personal-data table registers a category in `retention_policies` (§5). Retention, DSAR and key-rotation hooks of every feature run even when the feature is disabled.

## 2. Families and People

The model never assumes *1 child → 1 family → 1 address → 1 debtor*.

```mermaid
erDiagram
    STUDENTS ||--|{ STUDENT_ENROLLMENTS : "active_period, grade, class, mentor"
    CLASSES ||--o{ STUDENT_ENROLLMENTS : ""
    STUDENTS ||--|{ STUDENT_GUARDIANS : "flags"
    GUARDIANS ||--|{ STUDENT_GUARDIANS : ""
    HOUSEHOLDS |o--|{ GUARDIANS : "Type S address (optional)"
```

- **`student_enrollments`:** `grade` (HarmoS 1–11; the level Primary/OS is derived), `class_id`, nullable `mentor_user_id` (default: the class teacher from `classes.class_teacher_user_id`).
- **Staff** are `users` with roles and `external_*`; there is no separate staff table.
- **`guardians.household_id`** is nullable (a roster gives only names and emails). Imported guardians default to `custody` + `academic_view`.
- **`student_guardians` flags:** `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only` + `valid_period`. Changes go to `guardian_link_history` and emit `AuthzFactsChanged`.
- Features hang their own rows off these core tables: `finance` splits a contract into shares (one debtor and QRR each); `bus` subscribes per weekday, so each household can have its own stop.

## 3. Tables

### Core (always present)

| Area | Tables | Key constraints |
| :--- | :--- | :--- |
| School & auth | `school_settings` (1 row, incl. `theme`), `users` (incl. `roles`, `preferred_locale`, `appearance`), `auth_sessions`, `auth_email_tokens`, `auth_oauth_states`, `auth_oauth_links`, `auth_passkeys`, `auth_passkey_ceremonies`, `auth_totp`, `auth_recovery_codes`, `auth_ws_tickets`, `device_pairings`, `recovery_requests` | Hashed tokens; `DELETE … RETURNING` redemption; `roles` bitmask; `CHECK (opened_by <> approved_by)` on recovery; `theme` and `appearance` are Protobuf ([FRONTEND §3](FRONTEND-AND-UX.md)) |
| People | `households`, `guardians`, `guardian_link_history`, `students`, `student_guardians`, `academic_years`, `classes`, `student_enrollments`, `rooms`, `staff_substitutions`, `authorized_pickup_persons`, `pickup_restrictions`, `emergency_contacts`, `student_diet_tags` | Type S: `postal_code`, `town`, `country_code` `NOT NULL`; `street` (70), `building_number` (16) nullable. `rooms` are plain names. Diet/allergen tags: see below |
| Adapters | `sync_runs`, `sync_issues`, `field_overrides (entity, id, field, reason, by, at)`, `export_targets` | Per-run report: created, updated, overridden, missing. An export target is a download plus an optional HTTPS `POST` with a token |
| Cross-feature | `billable_lines`, `override_requests` | Features write billable lines; `finance` or the `BillingSink` consumes them once (`consumed_at`). `override_requests`: command, payload `BYTEA`, warnings, status, decider |
| Notifications & calendar | `notification_preferences`, `push_subscriptions`, `email_delivery_status`, `ical_feeds` | iCal tokens stored as SHA-256; a push subscription is deleted with its session; a hard bounce is a synchronous SMTP rejection |
| Governance | `consents`, `documents`, `admin_audit_log`, `retention_policies`, `deletion_reports`, `privacy_notices`, `notice_acknowledgements`, `dsar_requests`, `incident_records` | `admin_audit_log` is `INSERT`-only and stores IDs, field names and values; consent per purpose with `valid_period` |
| Infra | `domain_events`, `outbox_cursor` (1 row), `background_jobs`, `processed_commands`, `maintenance_notices`, `feedback_items` | `published_seq` stamped by the relay; `processed_commands` is written in the command's own transaction; `feedback_items` is written only when `SCHULKERN_ENV=test` and survives the nightly reset |
| Audit schema | `audit.entries` + functions `append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune` | Owned by `schulkern_audit_owner`; the app role has `EXECUTE` on these five `SECURITY DEFINER` functions and no table privilege ([OPERATIONS §1](OPERATIONS-AND-DEPLOYMENT.md)) |

**Diet/allergen tags** (`student_diet_tags`) are a core projection for kitchen, care and trips: consent-gated, no medical detail, not health tier, not written to the access log. The office maintains them; `health` refreshes them when it is enabled. A tag marked life-threatening stays visible to supervising staff after consent is revoked (vital interest).

### Features

| Feature | Tables | Key constraints |
| :--- | :--- | :--- |
| `epochs` | `epochs`, `modules`, `module_prerequisites`, `module_offerings`, `module_offering_teachers`, `module_wishes`, `allocation_runs`, `module_allocations`, `self_directed_modules` | See §4 |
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

All migrations run whatever `SCHULKERN_FEATURES` says, so enabling a feature needs no data step. The `audit` schema DDL is frozen and applied by `install.sh`, not by the app's migration runner.

## 4. Epoch Modules (`epochs`)

- **Catalog vs. offering:** `modules` is the catalog (`code`, title, description, eligible grades, prerequisites, optional `external_id`). `module_offerings` is one module in one epoch: `slot_mask bit(10)` (which of the 10 half-days it uses), `room_id`, teachers, min/max, status (`PLANNED`, `CANCELLED`). Six epochs per year is the default, not a constraint.
- **Wishes:** `module_wishes` holds one ranked list per student and epoch (`entered_by` marks wishes entered on the student's behalf). Wishes sent after the window wait in `override_requests` until the office accepts them.
- **Runs:** `allocation_runs` stores `seed` and status (`DRAFT`, `PUBLISHED`); a re-run replaces the draft. `module_allocations` has one row per run, student and slot (`UNIQUE (run_id, student_id, slot)`), with `AUTO_ASSIGNED` and the override columns.
- **Algorithm** (deterministic, in-process): students are ordered by `sha256(seed ‖ student_id)`. In that order each takes their highest-ranked wishes that have a free place and do not clash in a slot; each remaining slot used by offerings eligible for the student's grade is filled with the emptiest eligible offering (`AUTO_ASSIGNED`). Students who cannot be placed appear in the board's *unplaced* column. Same input + seed = same result. With `schedules` enabled, slots the student does not attend (`Presence`) are skipped.
- **Prerequisites:** `WITH RECURSIVE … CYCLE` rejects cycles. A prerequisite counts as completed with a published allocation in an ended epoch, or a staff waiver (override).
- **Eigenmodul:** `self_directed_modules` targets one slot; approval replaces the student's allocation in that slot with the *Lernatelier* offering (audited).

### Roster files (`RosterSource` CSV)

One code path for the day-1 import and every later sync. UTF-8 (BOM tolerated), `;` or `,` detected, dates `YYYY-MM-DD`, fixed headers:

| File | Columns |
| :--- | :--- |
| `students.csv` | `external_id`, `first_name`, `last_name`, `birth_date`, `grade`, `class`, `student_email` (optional), `guardian1_first_name`, `guardian1_last_name`, `guardian1_email`, `guardian2_first_name`, `guardian2_last_name`, `guardian2_email` |
| `staff.csv` | `external_id`, `first_name`, `last_name`, `email`, `roles`, `class` (optional, class teacher) |

Students and staff are matched only on `external_id`; guardians by email. Valid rows are applied, invalid rows become `sync_issues`. A record missing from the source is flagged, never deleted. Invitations are sent in waves the admin starts, never by the sync.

## 5. Retention Defaults (Configurable)

| Category | Examples | Default | At expiry |
| :--- | :--- | :--- | :--- |
| `APPLICANT` | Inquiries, trial feedback | 6 months after decision | Delete |
| `OPERATIONAL` | Absence notes, messages, roll-call details, wishes, push subscriptions, override requests | 1 year after school year | Delete, keep anonymised counts |
| `SAFETY` | Incidents, medication logs, missing-child cases | 2 years after exit | Delete |
| `HEALTH` | Health profiles, support plans | Consent revoked, or exit + 1 year | Delete |
| `ACADEMIC` | Allocations, learning reports, certificates | 10 years after exit (cantonal guidance) | Delete |
| `FINANCIAL` | Invoices, credit notes, camt files, exports | 10 years after fiscal year end (GeBüV) | Blocked, then deleted |
| `AUDIT_HEALTH` | `audit.entries` | 2 years (≥ 1 year) | `audit.prune` deletes the oldest; a checkpoint row keeps the chain verifiable |
| `AUDIT_ADMIN` | `admin_audit_log` | 10 years | Delete. Values of personal data that was deleted earlier are purged with it; IDs and field names stay |
| `INCIDENT` | Breach/incident records | 2 years (Art. 15 DSV) | Delete |

## 6. QR-Bill & Bank Data (`finance`)

- **QRR:** 26 digits (bank prefix if required + invoice/instalment number) + recursive mod-10 check digit. EUR uses SCOR (`RF…`) or no reference ([ADR-14](../DECISIONS.md)).
- **Addresses:** SIX character set and length limits `70/16/16/35/2`.
- **Imports:** `camt.054`/`camt.053` `.001.08` only; every `TxDtls` deduplicated by `AcctSvcrRef`.
