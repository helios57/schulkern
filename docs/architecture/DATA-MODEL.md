# Data Model (PostgreSQL 18)

Rationale: [ADR-02, ADR-06, ADR-07, ADR-09](../DECISIONS.md). One database = one school, with no `tenant_id`.

## 1. Modelling Rules

1. **Keys:** `uuidv7()` primary keys. Extensions `btree_gist` and `citext`.
2. **Time:** half-open `[start, end)` ranges. `daterange` for validity, `tstzrange` for slots. Adjacent periods meet without gaps.
3. **Temporal keys:** `PRIMARY KEY (student_id, …, valid_period WITHOUT OVERLAPS)`. Children reference `student_enrollments (student_id, PERIOD active_period)` with `NO ACTION DEFERRABLE INITIALLY DEFERRED`. Withdrawal truncates child periods, then the enrollment, in one transaction. History is never deleted.
4. **Bookings with cancellation history:** `EXCLUDE USING gist (teacher_id WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')`. A guardian's overlapping bookings are checked in the service as a warning, not by a constraint ([ADR-23](../DECISIONS.md)).
5. **Payloads & money:** structured payloads are Protobuf `BYTEA`, never untyped `JSONB`. Money is `BIGINT` Rappen (`amount_minor`).
6. **Emails:** `CITEXT`. Age checks use an `age_band`. Exact birth dates stay in core records.
7. **Concurrency:** editable aggregates carry a `row_version`. Stale writes return `ABORTED`.
8. **Retention:** every personal-data table registers a category in `retention_policies` (§4).
9. **Overrides:** records whose rules can be overridden carry `override_reason`, `override_by` and `override_at` (all `NULL` normally). `CHECK` constraints for soft rules accept the row when `override_reason IS NOT NULL` ([ADR-23](../DECISIONS.md)).
10. **Features & sources:** every table belongs to core or to one feature ([ADR-24](../DECISIONS.md)); foreign keys point only to core tables, never across features. Imported core records carry `external_source` + `external_id` (`UNIQUE` together).

## 2. Families

The model never assumes *1 child → 1 family → 1 address → 1 debtor*.

```mermaid
erDiagram
    STUDENTS ||--|{ STUDENT_ENROLLMENTS : "active_period"
    STUDENTS ||--|{ STUDENT_GUARDIANS : "flags"
    GUARDIANS ||--|{ STUDENT_GUARDIANS : ""
    HOUSEHOLDS ||--|{ GUARDIANS : "Type S address"
    GUARDIANS ||--o{ BILLING_ACCOUNTS : "debtor"
    TUITION_CONTRACTS ||--|{ TUITION_CONTRACT_SHARES : "e.g. 50/50"
    BILLING_ACCOUNTS ||--|{ TUITION_CONTRACT_SHARES : ""
    STUDENTS ||--|{ BUS_SUBSCRIPTIONS : "weekday + direction + stop"
```

- **`student_guardians` flags:** `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only` + `valid_period`. Changes are written to `guardian_link_history` and emit `AuthzFactsChanged`.
- **Weekday-specific bus subscriptions** let a child use a different stop for each household.
- **Split contracts** produce one invoice per share (own debtor address, own QRR). Extras are split by percentage or by weekday custody.

## 3. Tables by Context

| Context | Tables | Key constraints |
| :--- | :--- | :--- |
| School & auth | `school_settings` (1 row), `users`, `auth_sessions`, `auth_email_tokens`, `auth_oauth_states`, `auth_oauth_links`, `auth_passkeys`, `auth_passkey_ceremonies`, `auth_totp`, `auth_recovery_codes`, `auth_ws_tickets`, `device_pairings` | Hashed tokens; `DELETE … RETURNING` redemption; `roles` bitmask |
| People | `households`, `guardians`, `students`, `student_guardians`, `authorized_pickup_persons`, `pickup_restrictions`, `emergency_contacts`, `student_enrollments`, `staff_substitutions`, `import_batches` | Type S: `postal_code`, `town`, `country_code` `NOT NULL`; `street` (70), `building_number` (16) nullable |
| Academics | `academic_years`, `epochs`, `modules`, `module_prerequisites`, `module_wishes`, `module_allocations`, `self_directed_modules`, `student_weekly_schedules`, `schedule_change_requests`, `learning_reports` | `halfdays_mask bit(10) CHECK (bit_count >= 5 OR override_reason IS NOT NULL)`; cycle check `WITH RECURSIVE … CYCLE` |
| Operations | `absences`, `meal_subscriptions`, `meal_day_overrides`, `menus`, `bus_routes`, `bus_stops`, `bus_subscriptions`, `bus_ride_overrides`, `bus_checkins`, `care_offers`, `care_bookings`, `care_checkins` | `meal_day_overrides UNIQUE (student_id, meal_date)` with separate `kitchen_attending` / `billable` |
| Safety | `attendance_sessions`, `attendance_records`, `missing_child_cases`, `leave_requests`, `emergency_broadcasts`, `broadcast_acks`, `evacuation_events`, `evacuation_marks`, `incident_reports`, `medication_plans`, `medication_administrations` | `UNIQUE (session_id, student_id)` |
| Communication | `announcements`, `announcement_responses`, `read_receipts`, `threads`, `messages`, `quiet_hours`, `conference_slots`, `conference_bookings`, `conference_booking_attendees`, `ical_feeds`, `notification_preferences`, `push_subscriptions`, `photo_tags`, `volunteer_shifts`, `volunteer_signups` | iCal tokens stored as SHA-256; push subscription deleted with its session |
| Finance | `billing_accounts`, `tariffs`, `tuition_contracts`, `tuition_contract_shares`, `invoices`, `invoice_lines`, `credit_notes`, `deposits`, `payment_plans`, `dunning_events`, `bank_transactions`, `payment_allocations`, `credit_balances`, `refunds`, `income_declarations`, `accounting_exports`, `archive_manifest` | `UNIQUE (qrr)`; `UNIQUE (bank_account_id, acct_svcr_ref)`; `CHECK (currency = 'CHF' OR reference_type <> 'QRR')`; hash-chained `archive_manifest` |
| Admissions | `applicants`, `applicant_guardians`, `applicant_links`, `info_events`, `trial_slots`, `trial_bookings`, `trial_feedback`, `offers`, `contract_acceptances` | Status state machine; `UNIQUE (applicant_id)` on acceptance |
| Health | `student_health_profiles`, `support_plans`, `consents` | Encrypted fields (ADR-07); consent per purpose with `valid_period` |
| Governance | `admin_audit_log`, `retention_policies`, `deletion_reports`, `privacy_notices`, `notice_acknowledgements`, `dsar_requests`, `recovery_requests`, `incident_records` | `admin_audit_log` `INSERT`-only; `CHECK (approver_1 <> approver_2)` |
| Infra | `domain_events`, `background_jobs`, `processed_commands`, `email_delivery_status`, `documents`, `m365_bindings`, `maintenance_notices` | `published_seq` stamped by relay; `m365_bindings.school_level CHECK (>= 'OS')` (denormalised) |
| Audit schema | `audit.entries`, `audit.append()`, `audit.read_for_dpo()` | Owned by `schulkern_audit_owner`; app role `EXECUTE` on `append` only (ADR-08) |

## 4. Retention Defaults (Configurable)

| Category | Examples | Default | At expiry |
| :--- | :--- | :--- | :--- |
| `APPLICANT` | Inquiries, trial feedback | 6 months after decision | Delete |
| `OPERATIONAL` | Absence notes, messages, roll-call details, push subscriptions | 1 year after school year | Delete, keep anonymised counts |
| `SAFETY` | Incidents, medication logs, missing-child cases | 2 years after exit | Delete |
| `HEALTH` | Health profiles, support plans | Consent revoked, or exit + 1 year | Delete |
| `ACADEMIC` | Learning reports, certificates | 10 years after exit (cantonal guidance) | Delete |
| `FINANCIAL` | Invoices, credit notes, camt files, exports | 10 years after fiscal year end (GeBüV) | Blocked, then deleted |
| `AUDIT_HEALTH` | `audit.entries` | 2 years (≥ 1 year) | Delete oldest; a checkpoint row keeps the chain verifiable |
| `AUDIT_ADMIN` | `admin_audit_log` | 10 years | Delete |
| `INCIDENT` | Breach/incident records | 2 years (Art. 15 DSV) | Delete |

## 5. QR-Bill & Bank Data Rules

- **QRR:** 26 digits (bank participant prefix if required + invoice/instalment number) + recursive mod-10 check digit. EUR invoices use SCOR (`RF…`) or no reference.
- **Address fields** are validated against the SIX character set and length limits (`70/16/16/35/2`).
- **Imports:** `camt.054`/`camt.053` `.001.08` only. Every `TxDtls` entry is deduplicated by `AcctSvcrRef`.
