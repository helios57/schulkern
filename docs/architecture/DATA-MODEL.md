# Data Model (PostgreSQL 18)

Rationale: [ADR-02, ADR-06, ADR-07, ADR-09, ADR-23, ADR-24](../DECISIONS.md). One database = one school, no `tenant_id`.

## 1. Modelling Rules

1. **Keys:** `uuidv7()` primary keys; extensions `btree_gist` and `citext`; emails `CITEXT`.
2. **Time:** half-open `[start, end)`; `daterange` for validity, `tstzrange` for slots.
3. **Temporal keys:** `PRIMARY KEY (student_id, …, valid_period WITHOUT OVERLAPS)`. Children reference `student_enrollments (student_id, PERIOD active_period)` with `NO ACTION DEFERRABLE INITIALLY DEFERRED`. Withdrawal truncates child periods, then the enrollment, in one transaction. History is never deleted.
4. **Bookings:** `EXCLUDE USING gist (teacher_id WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')`. A guardian's overlapping bookings are a service warning, not a constraint.
5. **Payloads & money:** Protobuf `BYTEA`, never untyped `JSONB`; money `BIGINT` Rappen (`amount_minor`).
6. **Concurrency:** editable aggregates carry `row_version`; stale writes return `ABORTED`.
7. **Overrides:** records with soft rules carry `override_reason`, `override_by`, `override_at` (normally `NULL`); soft `CHECK`s accept the row when `override_reason IS NOT NULL`.
8. **Ownership:** every table belongs to core or to exactly one feature. Feature tables reference only core tables, never another feature's. Imported core records carry `external_source` + `external_id` (`UNIQUE` together).
9. **Retention:** every personal-data table registers a category in `retention_policies` (§4).

## 2. Families

The model never assumes *1 child → 1 family → 1 address → 1 debtor*.

```mermaid
erDiagram
    STUDENTS ||--|{ STUDENT_ENROLLMENTS : "active_period, class"
    STUDENTS ||--|{ STUDENT_GUARDIANS : "flags"
    GUARDIANS ||--|{ STUDENT_GUARDIANS : ""
    HOUSEHOLDS ||--|{ GUARDIANS : "Type S address"
```

- **`student_guardians` flags:** `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only` + `valid_period`. Changes go to `guardian_link_history` and emit `AuthzFactsChanged`.
- Features hang their own rows off these core tables: `finance` splits a contract into shares (one debtor and QRR each); `bus` subscribes per weekday, so each household can have its own stop.

## 3. Tables

### Core (always present)

| Area | Tables | Key constraints |
| :--- | :--- | :--- |
| School & auth | `school_settings` (1 row), `users`, `auth_sessions`, `auth_email_tokens`, `auth_oauth_states`, `auth_oauth_links`, `auth_passkeys`, `auth_passkey_ceremonies`, `auth_totp`, `auth_recovery_codes`, `auth_ws_tickets`, `device_pairings` | Hashed tokens; `DELETE … RETURNING` redemption; `roles` bitmask |
| People | `households`, `guardians`, `guardian_link_history`, `students`, `student_guardians`, `academic_years`, `classes`, `student_enrollments`, `staff_substitutions`, `authorized_pickup_persons`, `pickup_restrictions`, `emergency_contacts`, `student_diet_tags` | Type S: `postal_code`, `town`, `country_code` `NOT NULL`; `street` (70), `building_number` (16) nullable. Diet/allergen tags carry no medical detail |
| Adapters | `sync_runs`, `sync_issues`, `export_targets` | Per-run report: created, updated, overridden, missing |
| Governance | `consents`, `documents`, `admin_audit_log`, `retention_policies`, `deletion_reports`, `privacy_notices`, `notice_acknowledgements`, `dsar_requests`, `recovery_requests`, `incident_records` | `admin_audit_log` `INSERT`-only; `CHECK (approver_1 <> approver_2)`; consent per purpose with `valid_period` |
| Infra | `domain_events`, `background_jobs`, `processed_commands`, `email_delivery_status`, `maintenance_notices`, `feedback_items` (written only in test builds) | `published_seq` stamped by the relay |
| Audit schema | `audit.entries`, `audit.append()`, `audit.read_for_dpo()` | Owned by `schulkern_audit_owner`; app role `EXECUTE` on `append` only (ADR-08) |

### Features

| Feature | Tables | Key constraints |
| :--- | :--- | :--- |
| `epochs` | `epochs`, `rooms`, `modules`, `module_prerequisites`, `module_wishes`, `allocation_runs`, `module_allocations`, `self_directed_modules` | Cycle check `WITH RECURSIVE … CYCLE`; one allocation per student and slot; `allocation_runs.seed` stored for reproducibility |
| `schedules` | `student_weekly_schedules`, `schedule_change_requests` | `halfdays_mask bit(10) CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)` |
| `learning` | `learning_reports`, `support_plans` | Released reports immutable (`sha256`); support plans in the health tier |
| `health` | `student_health_profiles` | Encrypted fields (ADR-07); writes refresh `student_diet_tags` |
| `absences` | `absences`, `leave_requests` | Leave decided individually, no quota (ADR-22) |
| `meals` | `meal_subscriptions`, `meal_day_overrides`, `menus` | `UNIQUE (student_id, meal_date)` with separate `kitchen_attending` / `billable` |
| `bus` | `bus_routes`, `bus_stops`, `bus_subscriptions`, `bus_ride_overrides`, `bus_checkins` | Check-ins idempotent |
| `care` | `care_offers`, `care_bookings`, `care_checkins` | Capacity is a soft rule |
| `safety` | `attendance_sessions`, `attendance_records`, `missing_child_cases`, `emergency_broadcasts`, `broadcast_acks`, `evacuation_events`, `evacuation_marks`, `incident_reports`, `medication_plans`, `medication_administrations` | `UNIQUE (session_id, student_id)` |
| `comm` | `announcements`, `announcement_responses`, `read_receipts`, `threads`, `messages`, `quiet_hours`, `conference_slots`, `conference_bookings`, `conference_booking_attendees`, `ical_feeds`, `notification_preferences`, `push_subscriptions`, `photo_tags`, `volunteer_shifts`, `volunteer_signups` | iCal tokens stored as SHA-256; push subscription deleted with its session |
| `finance` | `billing_accounts`, `tariffs`, `tuition_contracts`, `tuition_contract_shares`, `invoices`, `invoice_lines`, `credit_notes`, `deposits`, `payment_plans`, `dunning_events`, `bank_transactions`, `payment_allocations`, `credit_balances`, `refunds`, `income_declarations`, `accounting_exports`, `archive_manifest` | `UNIQUE (qrr)`; `UNIQUE (bank_account_id, acct_svcr_ref)`; `CHECK (currency = 'CHF' OR reference_type <> 'QRR')`; hash-chained `archive_manifest` |
| `admissions` | `applicants`, `applicant_guardians`, `applicant_links`, `info_events`, `trial_slots`, `trial_bookings`, `trial_feedback`, `offers`, `contract_acceptances` | Status state machine; `UNIQUE (applicant_id)` on acceptance |
| `m365` | `m365_bindings` | `school_level CHECK (>= 'OS')` |

All migrations run whatever `SCHULKERN_FEATURES` says, so enabling a feature needs no data step.

## 4. Retention Defaults (Configurable)

| Category | Examples | Default | At expiry |
| :--- | :--- | :--- | :--- |
| `APPLICANT` | Inquiries, trial feedback | 6 months after decision | Delete |
| `OPERATIONAL` | Absence notes, messages, roll-call details, wishes, push subscriptions | 1 year after school year | Delete, keep anonymised counts |
| `SAFETY` | Incidents, medication logs, missing-child cases | 2 years after exit | Delete |
| `HEALTH` | Health profiles, support plans | Consent revoked, or exit + 1 year | Delete |
| `ACADEMIC` | Allocations, learning reports, certificates | 10 years after exit (cantonal guidance) | Delete |
| `FINANCIAL` | Invoices, credit notes, camt files, exports | 10 years after fiscal year end (GeBüV) | Blocked, then deleted |
| `AUDIT_HEALTH` | `audit.entries` | 2 years (≥ 1 year) | Delete oldest; a checkpoint row keeps the chain verifiable |
| `AUDIT_ADMIN` | `admin_audit_log` | 10 years | Delete |
| `INCIDENT` | Breach/incident records | 2 years (Art. 15 DSV) | Delete |

## 5. QR-Bill & Bank Data (`finance`)

- **QRR:** 26 digits (bank prefix if required + invoice/instalment number) + recursive mod-10 check digit. EUR uses SCOR (`RF…`) or no reference ([ADR-14](../DECISIONS.md)).
- **Addresses:** SIX character set and length limits `70/16/16/35/2`.
- **Imports:** `camt.054`/`camt.053` `.001.08` only; every `TxDtls` deduplicated by `AcctSvcrRef`.
