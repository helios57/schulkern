# PostgreSQL 18 Temporal Data Model, Split-Family Billing & Audit Log

## 1. PostgreSQL 18 as the Invariant Engine

Schulkern pushes temporal and structural invariants directly into PostgreSQL 18 (`CREATE EXTENSION btree_gist`) so race conditions and invalid states are impossible regardless of concurrency:

1. **`uuidv7()` Primary Keys:** Time-ordered UUIDv7 identifiers give sequential B-tree index locality on minimal RAM/SSD hardware without leaking auto-increment row counts.
2. **Half-Open Temporal Ranges (`[start, end)`):** All date-bounded entities (`daterange`) and time-slot entities (`tstzrange`) use inclusive-lower, exclusive-upper bounds so adjacent periods (`[2026-08-17, 2026-10-12)` and `[2026-10-12, 2026-12-18)`) join seamlessly without 1-day gaps or overlaps.
3. **`WITHOUT OVERLAPS` Keys:** Enforces non-overlapping timelines natively on active records (empty ranges are automatically rejected by PostgreSQL 18).
4. **Deferrable `PERIOD` Foreign Keys + Soft-Termination:** Child temporal tables reference `student_enrollments (tenant_id, student_id, PERIOD active_period)` with **`DEFERRABLE INITIALLY DEFERRED`** (`ON DELETE NO ACTION ON UPDATE NO ACTION`, per PostgreSQL 18's restriction). When a student withdraws mid-year, the withdrawal transaction truncates future child periods (`student_weekly_schedules`, `module_allocations`, `meal_subscriptions`, `bus_subscriptions`) and shortens `student_enrollments.active_period` atomically—preserving historical records without FK errors.
5. **GiST Exclusion Constraints for Soft-Cancelled Slots:** Because `WITHOUT OVERLAPS` does not support partial `WHERE` predicates, booking tables that retain cancelled history (`conference_bookings`, `conference_booking_attendees`, `after_school_bookings`) use `EXCLUDE USING gist (... WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')`.
6. **Protobuf `BYTEA` Payloads (`ADR-LJ-015`) & Integer Rappen (`BIGINT`):** Zero untyped `JSONB` columns are used for application state—structured blobs (`domain_events.payload`, `background_jobs.payload`, `school_policies.config_proto`) are Protobuf-encoded `BYTEA`. All monetary columns (`amount_minor`, `unit_price_minor`) are stored strictly as **`BIGINT` Rappen/Cents** (never floating-point), applying deterministic Swiss 5-Rappen rounding on percentage splits.
7. **`CITEXT` Case-Insensitive Emails & Birth-Year Minimization:** User and invitation emails use PostgreSQL `CITEXT`. Where student age thresholds are evaluated (e.g., Art. 16 ZGB adolescent co-consent), exact birthdates are access-restricted to core enrollment records while operational auth checks expose only `age_band` (`under_14`, `14_to_17`, `18_or_older`).

---

## 2. Modeling Real-World Family Topologies (Patchwork & Separated Parents)

A frequent flaw in school software is assuming `1 Student → 1 Nuclear Family → 1 Address → 1 Invoice Debtor`. In Swiss private schools, shared custody (*Wechselmodell*) and patchwork households are everyday reality. Schulkern separates **Guardians/Households**, **Student Relationships**, and **Billing Accounts**:

```mermaid
erDiagram
    STUDENTS ||--|{ STUDENT_ENROLLMENTS : "active_period WITHOUT OVERLAPS"
    STUDENTS ||--|{ STUDENT_GUARDIANS : "custody, pickup, comms"
    GUARDIANS ||--|{ STUDENT_GUARDIANS : "cares for"
    HOUSEHOLDS ||--|{ GUARDIANS : "Type S address"
    BILLING_ACCOUNTS ||--|{ TUITION_CONTRACT_SHARES : "e.g. 50% / 50% split"
    GUARDIANS ||--o{ BILLING_ACCOUNTS : "debtor"
    TUITION_CONTRACTS ||--|{ TUITION_CONTRACT_SHARES : "allocates %"
    STUDENTS ||--|{ TUITION_CONTRACTS : "contract_period"
    STUDENTS ||--|{ BUS_SUBSCRIPTIONS : "weekday + direction + stop"
```

- **Two Households, Two Bus Stops:** Because `bus_subscriptions` uses `PRIMARY KEY (tenant_id, student_id, weekday, direction, valid_period WITHOUT OVERLAPS)`, a child can ride to Mother's bus stop on Mon–Tue and Father's bus stop on Wed–Fri without overrides.
- **Split Tuition & Nebenkosten Billing:** A `tuition_contract` can split base tuition (e.g., 50% / 50%) across two `billing_accounts` (generating two independent Swiss QR-bill invoices with distinct Type S debtor addresses and distinct 27-digit QRR numbers), while routing variable meal/bus/care items either by split percentage or by weekday custody assignment.
- **Separate or Joint Parent Conferences:** Preventing conference double-booking is enforced per attending `guardian_id` (`conference_booking_attendees`), allowing separated parents to book independent slots or co-parenting partners to divide simultaneous sibling conferences. Because an exclusion constraint can only see its own table, `conference_booking_attendees` carries denormalised copies of `slot_period` and `status` (kept in sync in the booking transaction) so that `EXCLUDE USING gist (tenant_id WITH =, guardian_id WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')` works.
- **Guardian Permission Flags:** `student_guardians` holds explicit booleans `custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only` and a `valid_period daterange`. Every change is appended to `guardian_link_history`, and the `authz` cache is invalidated through a `domain_events` entry (see [REALTIME-AND-TRANSPORT.md](REALTIME-AND-TRANSPORT.md)).

---

## 3. Core Domain Schema Overview

| Bounded Context | Core PostgreSQL 18 Tables | Key DB Constraints & Invariants | Privacy & Retention Tier |
| :--- | :--- | :--- | :--- |
| **Tenancy & Auth** | `tenants`, `users`, `auth_sessions`, `auth_mfa_sessions`, `auth_email_tokens`, `auth_oauth_states`, `auth_oauth_links`, `auth_passkey_ceremonies`, `auth_passkeys`, `auth_totp`, `auth_recovery_codes`, `auth_ws_tickets` | `CITEXT` email; `roles` integer bitmask; `SHA-256` hashed tokens; atomic `DELETE ... RETURNING` on tickets, magic links, OAuth states & passkey ceremonies | Internal security; ephemeral tokens auto-pruned every 5 min |
| **People, Households & Substitutions** | `households`, `guardians`, `students`, `student_guardians`, `authorized_pickup_persons`, `student_enrollments`, `staff_substitutions`, `onboarding_import_batches` | `PRIMARY KEY (tenant_id, student_id, active_period WITHOUT OVERLAPS)`; Type S address (`postal_code`, `town`, `country_code` `NOT NULL`; `street`, `building_number` nullable `VARCHAR(70)`/`VARCHAR(16)`); temporal `staff_substitutions` (`daterange`) | Personal data; guardian sees strictly linked children; substitute sees assigned cohort only during active `daterange` |
| **Epochs & Academics** | `academic_years`, `epochs` (1–6), `module_catalog`, `module_prerequisites`, `module_preferences`, `module_allocations`, `self_directed_modules` | `WITH RECURSIVE ... CYCLE` DAG check; `PERIOD` FK to `student_enrollments`; capacity `CHECK` | Academic record; configurable 10–20y retention |
| **Weekly Schedules** | `student_weekly_schedules`, `schedule_change_requests` | `PRIMARY KEY (tenant_id, student_id, valid_period WITHOUT OVERLAPS)`; `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5)` | Operational / Academic |
| **Meals & Kitchen** | `meal_plans`, `meal_subscriptions`, `meal_day_overrides` | `PRIMARY KEY (tenant_id, student_id, weekday, valid_period WITHOUT OVERLAPS)`; `UNIQUE (tenant_id, student_id, meal_date)` with separate `kitchen_attending` vs `billable` booleans | Minimized kitchen projection (diet + allergy tags only) |
| **School Bus** | `bus_routes`, `bus_stops`, `bus_subscriptions`, `bus_ride_overrides`, `bus_checkins` | `PRIMARY KEY (tenant_id, student_id, weekday, direction, valid_period WITHOUT OVERLAPS)`; `UNIQUE (tenant_id, student_id, ride_date, direction)` | Driver sees emergency phone only during active route |
| **Care (`Hort`)** | `care_offers`, `after_school_bookings`, `holiday_care_bookings`, `care_checkins` | `EXCLUDE USING gist (...) WHERE (status = 'CONFIRMED')`; pickup verification FK to `authorized_pickup_persons` | Operational + billing feed |
| **Comms & Absences** | `absences`, `announcements`, `announcement_responses`, `read_receipts`, `message_threads`, `messages`, `quiet_hours_policies`, `ical_feeds` | Atomic absence cascade to meals/bus/care + `domain_events`; `SHA-256` iCal token hash | Absence medical notes hidden from SMTP/iCal |
| **Conferences** | `conference_campaigns`, `parent_conference_slots`, `conference_bookings`, `conference_booking_attendees` | `EXCLUDE USING gist (teacher_id WITH =, slot_period WITH &&) WHERE (status = 'CONFIRMED')` + guardian overlap exclusion | Visible to booked teacher & attending guardian(s) |
| **Tuition & Finance** | `billing_accounts`, `tuition_contracts`, `tuition_contract_shares`, `tariffs`, `invoices`, `credit_notes`, `invoice_lines`, `deposits`, `payment_plans`, `dunning_events`, `bank_transactions`, `payment_allocations`, `credit_balances`, `refunds`, `income_declarations`, `accounting_exports` | `BIGINT` Rappen minor units; `UNIQUE (tenant_id, qrr_reference)`; `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)`; immutable PDF `sha256` hash | Confidential debtor/finance access; **10y GeBüV retention** |
| **Health & Consents** | `emergency_contacts`, `student_health_profiles`, `consents` | `AES-256-GCM` ciphertext + `AAD (tenant_id:student_id:field)` + `key_version`; granular per-purpose consent records | **Sensitive personal data (Art. 5 lit. c nDSG)**; hash-chained `audit` schema (`≥ 1y`, D-04) |
| **Admissions** | `applicants`, `applicant_guardians`, `applicant_links`, `info_events`, `trial_day_slots`, `trial_day_bookings`, `trial_feedback`, `offers`, `contract_acceptances` | Status `CHECK` state machine; `UNIQUE (tenant_id, applicant_id)` on acceptances (idempotent conversion); `SHA-256` applicant link tokens with expiry | Applicant data; **6-month retention** after decision; trial feedback encrypted (sensitive tier) |
| **Attendance & Safety** | `attendance_sessions`, `attendance_records`, `missing_child_cases`, `case_events`, `leave_requests`, `leave_quotas`, `pickup_announcements`, `pickup_restrictions`, `emergency_broadcasts`, `broadcast_acks`, `evacuation_events`, `evacuation_marks`, `incident_reports`, `medication_plans`, `medication_administrations`, `therapy_slots`, `support_plans` | `UNIQUE (tenant_id, session_id, student_id)` per roll call; quota `CHECK (used <= granted)` per school year; restrictions with `daterange` validity; multi-witness evacuation marks (no unique constraint by design) | Incidents, medication, support plans and restriction documents: **sensitive tier** (AES-GCM + DSV audit) |
| **Notifications & Participation** | `notification_preferences`, `push_subscriptions`, `digest_queue`, `photo_tags`, `volunteer_shifts`, `volunteer_signups`, `volunteer_obligations`, `out_of_office` | One push subscription per device/session (deleted with session); `EXCLUDE` on volunteer signups per shift capacity via counter `CHECK` | Push payloads PII-free; photo visibility derived from `consents` at read time |
| **Governance** | `admin_audit_log`, `retention_policies`, `deletion_reports`, `privacy_notices`, `notice_acknowledgements`, `dsar_requests`, `recovery_requests`, `break_glass_events`, `guardian_link_history` | `admin_audit_log` `INSERT`-only grant; four-eyes `CHECK (approver_1 <> approver_2)`; retention category `NOT NULL` registry for every personal-data table | Business audit (separate from DSV sink) |
| **Docs, M365 & Infra** | `documents`, `m365_sync_bindings`, `processed_commands`, `domain_events`, `background_jobs`, `email_delivery_status`, `maintenance_notices` | `m365_sync_bindings` carries a denormalised `school_level` column with `CHECK (school_level >= 'OS')` (enum ordering), filled from the student's enrollment in the same transaction because a `CHECK` cannot read other tables; commit-ordered `published_seq` on `domain_events`; `BYTEA` Protobuf payloads | Strict M365 data minimization |

---

## 4. Swiss QR-Bill (SIX IG 2.4) & ISO 20022 Data Rules

- **Structured Addresses (Type S):** Stored in discrete fields (`street`, `building_number`, `postal_code`, `town`, `country_code`). Because valid Swiss rural/hamlet and *Postfach* addresses lack a house number, `street` and `building_number` are nullable at DB level while enforced against SIX IG 2.4 character sets and max lengths (`70` / `16` / `16` / `35` / `2`).
- **CHF vs. EUR Reference Integrity:** Under SIX IG 2.4 (valid from 14 Nov 2026; v2.3 still accepted until Nov 2027), invoices in `CHF` pair the school's `QR-IBAN` with a 27-digit `QRR` (6-digit bank participant prefix + 20-digit encoded tenant/invoice/installment ID + recursive mod-10 check digit). Optional `EUR` invoices enforce regular `IBAN` + `SCOR` (ISO 11649 `RF...`) via a DB `CHECK` constraint.
- **Idempotent Bank Reconciliation (`camt.054`):** Every `<TxDtls>` sub-entry inside collective QR batch bookings (`Sammelbuchungen`) carries a bank-guaranteed `AcctSvcrRef`. Enforcing `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)` makes re-uploading the same or overlapping `camt.054` / `camt.053` XML files 100% idempotent.

---

## 5. Retention Categories (Default Values, Configurable per Tenant)

| Category | Examples | Default Retention | Action at Expiry |
| :--- | :--- | :--- | :--- |
| `APPLICANT` | Inquiries, trial feedback | 6 months after decision | Delete |
| `OPERATIONAL_SHORT` | Absence notes, messages, push subscriptions, roll-call details | 1 year after school year end | Delete; keep anonymised counts |
| `SAFETY` | Incident reports, medication logs, missing-child cases | 2 years after exit (insurance claims) | Delete |
| `SENSITIVE_HEALTH` | Health profiles, support plans | Until consent revoked, or exit + 1 year | Delete |
| `ACADEMIC` | Learning reports, certificates, transition documents | Per cantonal guidance (default 10 years after exit) | Delete |
| `FINANCIAL` | Invoices, credit notes, camt files, exports | 10 years after fiscal year end (GeBüV) | Block → delete after expiry |
| `AUDIT_DSV` | Art. 4 DSV sensitive log | ≥ 1 year (default 2 years) | Delete oldest entries (a checkpoint row keeps the last hash, so the chain stays verifiable) |
| `AUDIT_ADMIN` | Administrative audit trail | 10 years (financial relevance) | Delete |
