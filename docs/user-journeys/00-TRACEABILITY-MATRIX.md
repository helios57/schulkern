# Master Traceability Matrix (`UP` ↔ `REQ` ↔ `UJ` ↔ Tests)

This matrix guarantees **zero untested requirements** and **zero orphan code**. Every customer requirement maps to at least one journey step, and every journey step maps to an automated Playwright spec (tagged `@UJ-xx.Sy` / `@UJ-xx.Ez`) plus Go `testdb` integration tests. The matrix was checked by script: every referenced step exists, and every requirement has at least one step.

**Totals:** 172 requirements (142 `MUST`, 24 `SHOULD`, 6 `COULD`), covered by 12 journeys with 153 scenario and edge steps, and 15 personas.

---

## 1. Journey Overview

| Journey | Theme | Key Personas | E2E Spec |
| :--- | :--- | :--- | :--- |
| [`UJ-01`](UJ-01-onboarding-and-auth.md) | Invitation onboarding, 5 login methods, MFA, instant revocation | `UP-01`, `UP-02`, `UP-04`, `UP-09` | `e2e/uj-01-auth-onboarding.spec.ts` |
| [`UJ-02`](UJ-02-schedules-and-epochs.md) | Half-day schedules, 6 epochs, allocation, learning reports, support plans | `UP-01`, `UP-03`, `UP-04`, `UP-09` | `e2e/uj-02-schedules-epochs.spec.ts` |
| [`UJ-03`](UJ-03-absence-cascade-meals-bus-care.md) | Absence cascade, kitchen, bus, care, menus, outage fallbacks | `UP-01`, `UP-02`, `UP-04`–`UP-07` | `e2e/uj-03-absence-cascade.spec.ts` |
| [`UJ-04`](UJ-04-communication-conferences-calendar.md) | Announcements, quiet hours, conferences, iCal, media consent, push, volunteers | `UP-01`, `UP-02`, `UP-04`, `UP-07`, `UP-14` | `e2e/uj-04-comms-calendar.spec.ts` |
| [`UJ-05`](UJ-05-tuition-qrbill-and-reconciliation.md) | Split tuition, QR-bill, camt reconciliation, exports, refunds, dunning | `UP-01`, `UP-02`, `UP-08` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| [`UJ-06`](UJ-06-health-privacy-and-os-m365.md) | Health consent, DSV audit, M365 for OS, DSAR, deletion, processing register | `UP-01`, `UP-03`, `UP-04`, `UP-05`, `UP-10` | `e2e/uj-06-privacy-m365.spec.ts` |
| [`UJ-07`](UJ-07-import-substitutions-and-rollover.md) | Day-1 CSV import, substitutions, re-enrollment, school year rollover | `UP-09`, `UP-04`, `UP-11` | `e2e/uj-07-import-rollover.spec.ts` |
| [`UJ-08`](UJ-08-admissions-and-enrollment.md) | Inquiry, trial days, waitlist, offer, digital contract, conversion | `UP-13`, `UP-12`, `UP-09` | `e2e/uj-08-admissions.spec.ts` |
| [`UJ-09`](UJ-09-attendance-safety-and-emergencies.md) | Roll call, missing-child alert, leave quotas, emergencies, evacuation, incidents | `UP-04`, `UP-12`, `UP-01`, `UP-14` | `e2e/uj-09-attendance-safety.spec.ts` |
| [`UJ-10`](UJ-10-family-changes-custody-and-withdrawal.md) | Address/guardian changes, custody, withdrawal, retention after exit | `UP-14`, `UP-02`, `UP-08`, `UP-10` | `e2e/uj-10-family-lifecycle.spec.ts` |
| [`UJ-11`](UJ-11-account-security-and-staff-lifecycle.md) | Devices, step-up auth, 4-eyes recovery, offboarding, multi-role | `UP-01`, `UP-04`, `UP-09`, `UP-12` | `e2e/uj-11-account-security.spec.ts` |
| [`UJ-12`](UJ-12-platform-operations.md) | Install, tenant provisioning, upgrade/rollback, restore, key rotation, breach | `UP-15`, `UP-10` | `e2e/infra/uj-12-platform-ops.spec.ts` |

---

## 2. Customer Requirements Coverage (`REQ-CUST-*`)

| Requirement ID | Prio | Summary | Personas | Verified in Journey Step(s) | Planned E2E Spec |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `REQ-CUST-ACAD-001` | MUST | Multi-Child Parent Overview | `UP-01` | `UJ-01.S1`, `UJ-02.S1` | `e2e/uj-01-auth-onboarding.spec.ts` |
| `REQ-CUST-ACAD-002` | MUST | Separated / Shared-Custody Visibility | `UP-02` | `UJ-03.S3`, `UJ-04.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-ACAD-003` | MUST | 10 Half-Days Model & Minimum 5 Rule | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E1` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-004` | MUST | Schedule Change Request Workflow | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E5` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-005` | MUST | Impact Preview & Seamless Period Split | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E2` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-006` | MUST | 6-Epoch Academic Year Structure | `UP-09` | `UJ-02.S2` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-007` | MUST | Module Catalog & Prerequisite Rules | `UP-04`, `UP-09` | `UJ-02.S2`, `UJ-02.E3` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-008` | MUST | Ranked Wish Submission | `UP-03`, `UP-01` | `UJ-02.S2`, `UJ-02.E4` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-009` | MUST | Fair Capacity Allocation & Teacher Review | `UP-09`, `UP-03`, `UP-04` | `UJ-02.S2` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-010` | MUST | Self-Directed Modules (`Eigenmodule` / `Lernatelier`) | `UP-03`, `UP-04` | `UJ-02.S3` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-011` | MUST | School Year Rollover Wizard (`Schuljahreswechsel`) | `UP-09`, `UP-03` | `UJ-07.S3` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-ACAD-012` | MUST | Allocation Fallbacks & Post-Publication Corrections | `UP-09`, `UP-03` | `UJ-02.S5`, `UJ-02.E6` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-013` | MUST | Schedule Change Rejection & Withdrawal | `UP-01`, `UP-09` | `UJ-02.S4` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-014` | SHOULD | Learning Reports & Progress Conversations (`Lernberichte` / `Standortgespräche`) | `UP-04`, `UP-01`, `UP-14` | `UJ-02.S6` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-015` | SHOULD | OS Transition Support (`Übertritt`) | `UP-03`, `UP-01` | `UJ-09.E8` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-ACAD-016` | SHOULD | Special Educational Needs & Therapies (`Förderplanung`) | `UP-04`, `UP-01`, `UP-05`, `UP-08` | `UJ-02.S6`, `UJ-02.E8` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-017` | COULD | Rooms & Resource Conflicts | `UP-09` | `UJ-02.E7` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-OPS-001` | MUST | One-Tap Child Absence Submission | `UP-01` | `UJ-03.S1`, `UJ-03.E2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-002` | MUST | Instant Multi-Role Cascade (Zero Duplicate Reporting) | `UP-01`, `UP-04`..`UP-07` | `UJ-03.S1`, `UJ-03.E4` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-003` | MUST | Recurring Meal Subscriptions & Single-Day Overrides | `UP-01`, `UP-05` | `UJ-03.S1`, `UJ-03.S2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-004` | MUST | Cutoff Deadlines vs. Billing Separation | `UP-01`, `UP-05`, `UP-08` | `UJ-03.S2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-005` | MUST | Privacy-Minimized Live Kitchen Tablet View | `UP-05` | `UJ-03.S1`, `UJ-03.E1`, `UJ-06.S1` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-006` | MUST | Routes, Ordered Stops & Alternating Custody Stops | `UP-02`, `UP-06`, `UP-09` | `UJ-03.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-007` | MUST | Single-Ride Exceptions | `UP-01`, `UP-06` | `UJ-03.S1`, `UJ-03.E2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-008` | MUST | Mobile Driver Live Manifest & Offline Dead-Zone Mode | `UP-06` | `UJ-03.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-009` | MUST | Purpose-Bound Emergency Numbers on Bus | `UP-06` | `UJ-03.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-010` | MUST | Care Slot Booking, Capacities & Waitlists | `UP-01`, `UP-07` | `UJ-03.S1`, `UJ-03.S4` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-011` | MUST | Check-In & Authorized Pickup Verification | `UP-07`, `UP-09` | `UJ-03.S4`, `UJ-03.E3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-012` | MUST | Date-Bounded Staff Substitution (`Stellvertretung`) | `UP-09`, `UP-04` | `UJ-07.S2`, `UJ-07.E2` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-OPS-013` | SHOULD | Weekly Menu Plan with Allergen Declaration | `UP-05`, `UP-01` | `UJ-03.S5` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-014` | COULD | Staff & Guest Meals | `UP-05`, `UP-04` | `UJ-03.S5` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-015` | MUST | Bus Delay & Disruption Notices | `UP-06`, `UP-02`, `UP-01` | `UJ-03.S6` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-016` | MUST | Printable Outage Fallbacks | `UP-12`, `UP-05`, `UP-06` | `UJ-03.S7`, `UJ-09.S5` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-017` | SHOULD | Ad-Hoc Care & Holiday Camp Booking | `UP-01`, `UP-07` | `UJ-03.S8` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-COMM-001` | MUST | Targeted Announcements & Digital Letters (`Elternbriefe`) | `UP-04`, `UP-01`, `UP-02` | `UJ-04.S1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-002` | MUST | Events, Excursions, Project Weeks & Camps (`Klassenlager`) | `UP-04`, `UP-01`, `UP-03` | `UJ-04.S1`, `UJ-04.S2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-003` | MUST | Structured 1:1 Threads (No Chaotic Group Chats) | `UP-01`, `UP-04` | `UJ-04.S2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-004` | MUST | Teacher Quiet Hours with Active-Duty Emergency Bypass | `UP-01`, `UP-04`, `UP-07` | `UJ-04.S2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-005` | MUST | Dual Portal + Privacy-Safe Email Delivery | `UP-01`, `UP-02` | `UJ-04.S1`, `UJ-03.E1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-006` | MUST | Collision-Free Conference Slot Booking | `UP-01`, `UP-04` | `UJ-04.S3`, `UJ-04.E1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-007` | MUST | Separated Parents Support | `UP-02`, `UP-04` | `UJ-04.S3` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-008` | MUST | Single Aggregated Calendar per Child | `UP-01`, `UP-03` | `UJ-02.S2`, `UJ-03.S1`, `UJ-04.S4` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-COMM-009` | MUST | Revocable Privacy-Safe `.ics` Subscription | `UP-01` | `UJ-04.S4`, `UJ-04.E2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-010` | MUST | Swiss Multilingual Portal (`de-CH`, `fr-CH`, `it-CH`, `en`) & Bounce Visibility | `UP-02`, `UP-09` | `UJ-05.S4`, `UJ-07.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-COMM-011` | MUST | Notification Preference Centre | `UP-01` | `UJ-04.S7`, `UJ-09.S1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-012` | SHOULD | Web Push Notifications (Opt-In per Device) | `UP-01` | `UJ-04.S7`, `UJ-04.E6`, `UJ-11.S1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-013` | MUST | Photo & Media Consent Enforcement | `UP-04`, `UP-01` | `UJ-04.S5` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-014` | SHOULD | Message Attachments, Absence Replies & Delegation | `UP-04`, `UP-01` | `UJ-04.S8`, `UJ-04.E4` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-015` | SHOULD | Parent Volunteer Shifts (`Elternmitarbeit`) | `UP-09`, `UP-01`, `UP-08` | `UJ-04.S6` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-016` | COULD | Moderated Parent Council Channel (`Elternrat`) | `UP-01`, `UP-09` | `UJ-04.E7` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-FIN-001` | MUST | Transparent Parent Finance Overview | `UP-01`, `UP-02` | `UJ-05.S1`, `UJ-05.S2`, `UJ-05.E4` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-002` | MUST | Tariffs, Discounts & Split-Debtor Contracts | `UP-08`, `UP-02` | `UJ-05.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-003` | MUST | Automated Variable Charge Aggregation | `UP-08` | `UJ-05.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-004` | MUST | Norm-Compliant Swiss QR-Bill PDF (SIX IG 2.4) | `UP-08`, `UP-01`, `UP-02` | `UJ-05.S1`, `UJ-05.E2` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-005` | MUST | Type S Structured Addresses (Including Rural Swiss Addresses) | `UP-02`, `UP-08` | `UJ-05.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-006` | MUST | Automated `camt.054` / `camt.053` Reconciliation | `UP-08`, `UP-01`, `UP-02` | `UJ-05.S2`, `UJ-05.E1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-007` | SHOULD | Configurable Dunning Workflow (`Mahnwesen`) | `UP-08` | `UJ-05.S2` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-008` | MUST | Swiss Fiduciary Exports (Bexio, Abacus, Banana) | `UP-08` | `UJ-05.S3` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-009` | MUST | 10-Year Immutable Financial Archive (Art. 958f OR / GeBüV) | `UP-08`, `UP-09` | `UJ-05.S1`, `UJ-05.E3` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-010` | MUST | Formal Credit Notes (`Gutschrift` / `Storno`) & Exact 5-Rappen Split Rounding | `UP-08`, `UP-02` | `UJ-05.S4` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-011` | MUST | Enrollment Fees & Deposits (`Einschreibegebühr` / `Kaution`) | `UP-13`, `UP-08` | `UJ-08.S4`, `UJ-10.S4` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-FIN-012` | MUST | Mid-Year Entry & Exit (Pro-Rata & Notice Periods) | `UP-01`, `UP-08` | `UJ-10.S4` | `e2e/uj-10-family-lifecycle.spec.ts` |
| `REQ-CUST-FIN-013` | SHOULD | Overpayments, Credit Balances & Refunds | `UP-08`, `UP-01` | `UJ-05.S8`, `UJ-05.E7` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-014` | SHOULD | Income-Based Tuition (`Einkommensabhängiges Schulgeld`) | `UP-02`, `UP-08` | `UJ-05.S5` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-015` | SHOULD | Payment Plans & Deferrals | `UP-08`, `UP-02` | `UJ-05.S6` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-016` | SHOULD | Annual Childcare Cost Certificate (`Bescheinigung Betreuungskosten`) | `UP-01` | `UJ-05.S7` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-017` | COULD | Debt Collection Handover (`Betreibung`) | `UP-08` | `UJ-05.S6` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-018` | COULD | eBill Delivery | `UP-08` | `UJ-05.E9` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-GOV-001` | MUST | Invitation-Only Onboarding & Five Login Choices | `UP-01`..`UP-10` | `UJ-01.S1`..`UJ-01.S4`, `UJ-01.E1`..`E5` | `e2e/uj-01-auth-onboarding.spec.ts` |
| `REQ-CUST-GOV-002` | MUST | Secure School Document Repository | `UP-04`, `UP-01`, `UP-09` | `UJ-06.S3` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-003` | MUST | Prioritized Emergency Contacts | `UP-01`, `UP-04`, `UP-06` | `UJ-03.S3`, `UJ-06.S1` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-GOV-004` | MUST | Granular Consent & Sensitive Health Data (Art. 5 lit. c nDSG) | `UP-01`, `UP-03` | `UJ-06.S1`, `UJ-06.S2`, `UJ-06.E4` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-005` | MUST | Full Read/Write Audit Trail & Subject Data Export (Art. 4 DSV, Art. 25/28 nDSG) | `UP-10`, `UP-01` | `UJ-06.S1`, `UJ-06.S3`, `UJ-06.E2` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-006` | MUST | Strict Stage & Consent Gate (`OS` Only) | `UP-03`, `UP-09` | `UJ-06.S2`, `UJ-06.E4` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-007` | MUST | Automated OS Class & Epoch Team Lifecycle | `UP-09`, `UP-03`, `UP-04` | `UJ-06.S2` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-008` | MUST | Strict M365 Data Minimization (Swiss Tenant) | `UP-03`, `UP-10` | `UJ-06.S2` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-009` | MUST | Day-1 CSV Bulk Import & Dry-Run Onboarding | `UP-09` | `UJ-07.S1`, `UJ-07.E1` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-GOV-010` | MUST | Guardian Relationship & Custody Changes | `UP-14`, `UP-02`, `UP-09` | `UJ-10.S2`, `UJ-10.S3`, `UJ-04.E3`, `UJ-09.E2` | `e2e/uj-10-family-lifecycle.spec.ts` |
| `REQ-CUST-GOV-011` | MUST | Self-Service Contact Data with Controlled Changes | `UP-02`, `UP-14`, `UP-08` | `UJ-10.S1`, `UJ-10.E2` | `e2e/uj-10-family-lifecycle.spec.ts` |
| `REQ-CUST-GOV-012` | MUST | Account Security Self-Service & Assisted Recovery | `UP-01`, `UP-04`, `UP-09`, `UP-12` | `UJ-11.S1`, `UJ-11.S3`, `UJ-11.E2` | `e2e/uj-11-account-security.spec.ts` |
| `REQ-CUST-GOV-013` | MUST | Staff Lifecycle (Onboarding, Role Changes, Offboarding) | `UP-09`, `UP-04`, `UP-11` | `UJ-11.S4`, `UJ-11.E4` | `e2e/uj-11-account-security.spec.ts` |
| `REQ-CUST-GOV-014` | MUST | Retention, Deletion & Rectification (Art. 6 Abs. 4, Art. 32 nDSG) | `UP-01`, `UP-10` | `UJ-06.S4`, `UJ-10.S5`, `UJ-08.E3` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-015` | MUST | Administrative Audit Trail | `UP-09`, `UP-10` | `UJ-02.S5`, `UJ-10.S1`, `UJ-11.S3` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-GOV-016` | MUST | Operator Separation & Tenant Provisioning | `UP-15`, `UP-09`, `UP-10` | `UJ-12.S1`, `UJ-12.E4` | `e2e/infra/uj-12-platform-ops.spec.ts` |
| `REQ-CUST-GOV-017` | MUST | Data Breach Response Support (Art. 24 nDSG) | `UP-10`, `UP-15` | `UJ-12.S6` | `e2e/infra/uj-12-platform-ops.spec.ts` |
| `REQ-CUST-GOV-018` | SHOULD | Processing Register & Privacy Notice (Art. 12, Art. 19 nDSG) | `UP-10`, `UP-09` | `UJ-06.S5` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-019` | COULD | Age of Majority | `UP-09` | `UJ-10.E6` | `e2e/uj-10-family-lifecycle.spec.ts` |
| `REQ-CUST-ADM-001` | MUST | Public Inquiry Form (the Only Public Data Entry Point) | `UP-13`, `UP-12` | `UJ-08.S1`, `UJ-08.E1` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-ADM-002` | MUST | Applicant Pipeline & Waitlist | `UP-12`, `UP-09` | `UJ-08.S2`, `UJ-08.S3` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-ADM-003` | MUST | Information Events & Trial Days (`Infoabende` / `Schnuppertage`) | `UP-13`, `UP-04`, `UP-12` | `UJ-08.S2` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-ADM-004` | MUST | Offer, Digital Contract Acceptance & Conversion Without Retyping | `UP-13`, `UP-09`, `UP-08` | `UJ-08.S4`, `UJ-08.E4`, `UJ-08.E5` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-ADM-005` | MUST | Applicant Data Minimisation & Deletion | `UP-13`, `UP-10` | `UJ-08.E2`, `UJ-08.E3` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-ADM-006` | SHOULD | Re-Enrollment Confirmation (`Wiedereinschreibung`) | `UP-01`, `UP-09` | `UJ-07.S4` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-ADM-007` | MUST | Mid-Year Withdrawal & Exit Checklist | `UP-01`, `UP-09`, `UP-08` | `UJ-10.S4`, `UJ-10.E1`, `UJ-10.E4` | `e2e/uj-10-family-lifecycle.spec.ts` |
| `REQ-CUST-ADM-008` | MUST | Grade Repetition, Skipping & Stage Changes | `UP-09` | `UJ-07.S4` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-ADM-009` | SHOULD | On-Demand School Confirmations (`Schulbestätigung`) | `UP-01`, `UP-03` | `UJ-10.S4`, `UJ-09.E8` | `e2e/uj-10-family-lifecycle.spec.ts` |
| `REQ-CUST-ADM-010` | SHOULD | Siblings & Returning Families | `UP-01`, `UP-12` | `UJ-08.S5` | `e2e/uj-08-admissions.spec.ts` |
| `REQ-CUST-SAFE-001` | MUST | Roll Call per Half-Day / Module | `UP-04`, `UP-11` | `UJ-09.S1`, `UJ-09.E1` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-002` | MUST | Missing-Child Alert & Escalation | `UP-04`, `UP-01`, `UP-12` | `UJ-09.S1`, `UJ-09.E3` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-003` | MUST | Late Arrival & Early Pickup | `UP-01`, `UP-04` | `UJ-09.S2` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-004` | MUST | Proxy Absence Entry by Staff | `UP-12`, `UP-02` | `UJ-09.S3` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-005` | MUST | Planned Leave Requests & Joker Day Quotas (`Dispensationsgesuch` / `Jokertage`) | `UP-01`, `UP-09` | `UJ-09.S4`, `UJ-09.E2` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-006` | SHOULD | Attendance Overview & Reports | `UP-04`, `UP-09` | `UJ-09.S10` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-007` | MUST | Emergency Broadcast with Acknowledgement Tracking | `UP-09`, `UP-12`, `UP-01` | `UJ-09.S5`, `UJ-09.E4` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-008` | MUST | Evacuation & Lockdown Headcount | `UP-09`, `UP-04`, `UP-11`, `UP-07` | `UJ-09.S6`, `UJ-09.E5` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-009` | SHOULD | Accident & Incident Reports (`Unfallmeldung`) | `UP-04`, `UP-01` | `UJ-09.S7`, `UJ-09.E6` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-010` | SHOULD | Medication Plans & Administration Log | `UP-07`, `UP-01` | `UJ-09.S7` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-011` | SHOULD | Excursion & Camp Mode | `UP-04` | `UJ-09.S9` | `e2e/uj-09-attendance-safety.spec.ts` |
| `REQ-CUST-SAFE-012` | MUST | Pickup Restrictions & Custody Alerts | `UP-07`, `UP-14`, `UP-09` | `UJ-09.S8`, `UJ-10.S3` | `e2e/uj-09-attendance-safety.spec.ts` |

---

## 3. Technical Requirements Coverage (`REQ-TECH-*`)

| Technical ID | Prio | Summary | Verified By |
| :--- | :--- | :--- | :--- |
| `REQ-TECH-SYS-001` | MUST | Minimal Hardware Footprint | Phase 7 load suite (`REQ-TECH-QA-009`) + CI RSS gate |
| `REQ-TECH-SYS-002` | MUST | Two-Process Single-Binary Deployment | CI build/size gate |
| `REQ-TECH-SYS-003` | MUST | Stdlib-First / Zero-Bloat Dependency Gate | CI dependency allow-list gate |
| `REQ-TECH-SYS-004` | MUST | Initial Bundle & Low-End Tablet Efficiency | CI bundle-size gate + Lighthouse on throttled tablet profile |
| `REQ-TECH-SYS-005` | MUST | Streaming I/O Without Heap Spikes | `UJ-05.S2`, `UJ-07.S1`, `UJ-04.E4` + heap profile in load suite |
| `REQ-TECH-SYS-006` | MUST | Protobuf-Everywhere `BYTEA` Discipline (`ADR-LJ-015`) & Integer Rappen | `UJ-05.S4` + proto lint (`buf breaking`) in CI |
| `REQ-TECH-SYS-007` | MUST | `Europe/Zurich` Wall-Clock Correctness & DST | `UJ-04.E5`, `UJ-09.E7` |
| `REQ-TECH-SYS-008` | MUST | Supply-Chain Hygiene & Reproducible Releases | `UJ-12.S1`, `UJ-12.E6` + CI `govulncheck` / `npm audit` / SBOM |
| `REQ-TECH-SYS-009` | MUST | Pure-Go Print-Ready A4 PDFs | `UJ-03.S7`, `UJ-05.S1`, `UJ-05.S7`, `UJ-10.S4` |
| `REQ-TECH-RPC-001` | MUST | `NgGoRPC v2.0.0` Contract & Transport Baseline | All `UJ-*` E2E specs |
| `REQ-TECH-RPC-002` | MUST | Two-Layer Flow Control & Slow-Consumer Isolation | Chaos suite (`e2e/chaos.spec.ts`) |
| `REQ-TECH-RPC-003` | MUST | Opt-In HTTP/3 WebTransport with 2s WS Fallback | Chaos suite (UDP blocked → WS fallback < 2 s) |
| `REQ-TECH-RPC-004` | MUST | Multi-Tab Socket Sharing (`nggorpc/multi-tab`) | `UJ-01.S4`, `UJ-11.S1` |
| `REQ-TECH-RPC-005` | MUST | Lossless Reconnect Resumption (`resilientStream`) | `UJ-02.S2`, `UJ-03.E4`, `UJ-12.S2` |
| `REQ-TECH-RPC-006` | MUST | 100% Zoneless Signal Reactivity | CI check: no `zone.js` in bundle; Vitest browser suite |
| `REQ-TECH-RPC-007` | MUST | Coordinated Graceful Shutdown | `UJ-12.S2` + Go integration test (SIGTERM drain) |
| `REQ-TECH-RPC-008` | MUST | `320 px` Mobile-First UX, Pointer Events, Swiss `i18n` & Accessibility | `UJ-07.S1` + `axe-core` on every E2E page |
| `REQ-TECH-RPC-009` | SHOULD | Pure-Go Web Push (RFC 8030 / 8291 / 8292) | `UJ-04.S7`, `UJ-04.E6` |
| `REQ-TECH-RPC-010` | MUST | Offline-Capable Rosters Beyond the Bus | `UJ-09.S6`, `UJ-09.S9`, `UJ-03.S3` |
| `REQ-TECH-RPC-011` | MUST | Maintenance & Version Signalling | `UJ-12.S2` |
| `REQ-TECH-DB-001` | MUST | PostgreSQL 18 Temporal Keys & Deferrable `PERIOD` FKs | `UJ-02.E2`, `UJ-10.S4`, `UJ-07.S3` |
| `REQ-TECH-DB-002` | MUST | Schema-Enforced Domain Invariants | `UJ-02.E1`, `UJ-02.E3`, `UJ-04.E1` |
| `REQ-TECH-DB-003` | MUST | Commit-Ordered Outbox Relay (Zero Skipped Events) | `UJ-03.E4` + Go concurrency test (50 writers) |
| `REQ-TECH-DB-004` | MUST | Native PostgreSQL Job Queue (Zero External Queue Libs) | `UJ-04.S2`, `UJ-06.S2`, `UJ-09.E4` |
| `REQ-TECH-DB-005` | MUST | Mandatory Tenant Row-Level Security (`FORCE RLS` inside `InTenantTx`) | `UJ-06.E3` |
| `REQ-TECH-DB-006` | MUST | Content-Addressed Local Blob Store & Pure-Go Formats | `UJ-05.S1`, `UJ-05.S3`, `UJ-04.S4` |
| `REQ-TECH-DB-007` | MUST | Command Idempotency & SMTP Delivery Tracking | `UJ-07.E1`, `UJ-08.E4`, `UJ-07.S1` |
| `REQ-TECH-DB-008` | MUST | Retention & Deletion Engine | `UJ-08.E3`, `UJ-10.S5`, `UJ-06.S4` |
| `REQ-TECH-DB-009` | MUST | Online-Safe Migrations (Expand / Contract) | `UJ-12.S2`, `UJ-12.S3` |
| `REQ-TECH-DB-010` | MUST | Append-Only Administrative Audit Table | `UJ-02.S5`, `UJ-10.S1`, `UJ-11.S3` |
| `REQ-TECH-SEC-001` | MUST | In-House Go Auth & OAuth2 Engine (Ported from `C:\workspace\lernja`) | `UJ-01.S1`, `UJ-01.S2`, `UJ-11.E3` |
| `REQ-TECH-SEC-002` | MUST | Pre-Account-Takeover & Mandatory Staff MFA | `UJ-01.S3`, `UJ-01.E1` |
| `REQ-TECH-SEC-003` | MUST | PostgreSQL `wsgrpc.TicketStore`, CSWSH & Instant Revocation | `UJ-01.S4`, `UJ-01.E2`, `UJ-01.E3`, `UJ-10.E3` |
| `REQ-TECH-SEC-004` | MUST | HTTP Sidecar CSRF & iCal Token Hardening | `UJ-01.E4`, `UJ-04.E2` |
| `REQ-TECH-SEC-005` | MUST | AES-256-GCM Column Encryption with AAD & Key Versioning | `UJ-06.S1`, `UJ-06.E1`, `UJ-06.E7` |
| `REQ-TECH-SEC-006` | MUST | Art. 4 Abs. 5 DSV System-Separated Hash-Chained Audit Log | `UJ-06.S1`, `UJ-06.E2` |
| `REQ-TECH-SEC-007` | MUST | Ephemeral WebCrypto Offline Bus Cache | `UJ-03.S3` |
| `REQ-TECH-SEC-008` | MUST | HTTP Security Headers Baseline & Secret Log Hygiene | Go header test on every route + log-scanner test |
| `REQ-TECH-SEC-009` | MUST | Central Deny-by-Default Authorization Policy | `UJ-10.S3`, `UJ-11.S5` + `REQ-TECH-QA-008` matrix test |
| `REQ-TECH-SEC-010` | MUST | Session Inventory & Step-Up Re-Authentication | `UJ-11.S2`, `UJ-05.S5` |
| `REQ-TECH-SEC-011` | MUST | Operator / Application Separation & Break-Glass | `UJ-12.S1`, `UJ-12.E4` |
| `REQ-TECH-SEC-012` | MUST | Public Endpoint Abuse Protection | `UJ-08.E1` |
| `REQ-TECH-SEC-013` | MUST | Sensitive Data Tiering Beyond Health | `UJ-08.S2`, `UJ-09.S7`, `UJ-02.S6` |
| `REQ-TECH-QA-001` | MUST | Zero-Mock & Zero-Bypass Testing (`ADR-LJ-016`) | Enforced on every PR (forbidden-symbol scan) |
| `REQ-TECH-QA-002` | MUST | 100% Handwritten Code Coverage Gate (Unit + E2E Merged) | CI merged coverage gate |
| `REQ-TECH-QA-003` | MUST | 1:1 User Journey E2E Suite (`UJ-01` – `UJ-12`) | CI: every `UJ-xx.Sy/Ez` ID in docs has a tagged spec |
| `REQ-TECH-QA-004` | MUST | Toxiproxy Network Chaos & Resync Verification | `UJ-03.S3`, `UJ-03.E4`, `UJ-09.S6` + chaos suite |
| `REQ-TECH-QA-005` | MUST | Goroutine, Stream & Subscriber Leak Gate | Teardown hook of every integration/E2E test |
| `REQ-TECH-QA-006` | MUST | Observability & Simple Backup/Restore | `UJ-12.S4` + `/metrics` contract test |
| `REQ-TECH-QA-007` | MUST | Automated Accessibility (`axe-core`) & Pre-Open-Source PII Gate | CI `axe-core`, `ß` scan, PII/secret scan |
| `REQ-TECH-QA-008` | MUST | Generated Authorization Matrix Test | CI authorization matrix test (`PROFILES.md` §3) |
| `REQ-TECH-QA-009` | MUST | Morning-Rush Performance Gate | Phase 7 release gate on 1 vCPU / 1 GB VM |
| `REQ-TECH-QA-010` | MUST | Time-Travel Scenario Tests | `UJ-09.S1`, `UJ-10.S5`, `UJ-04.E5` |
| `REQ-TECH-OPS-001` | MUST | Single-Command Installation | `UJ-12.S1` |
| `REQ-TECH-OPS-002` | MUST | Safe Upgrades & Rollback | `UJ-12.S2`, `UJ-12.S3` |
| `REQ-TECH-OPS-003` | MUST | Tenant Provisioning CLI | `UJ-12.S1` |
| `REQ-TECH-OPS-004` | MUST | Backups with Proven Restore | `UJ-12.S4`, `UJ-12.E5` |
| `REQ-TECH-OPS-005` | MUST | Monitoring, Alerting & Health | `UJ-12.E2`, `UJ-12.E3` |
| `REQ-TECH-OPS-006` | MUST | PII-Free Structured Logging | CI log-scanner test |
| `REQ-TECH-OPS-007` | MUST | Key & Secret Rotation Runbooks | `UJ-12.S5` |
| `REQ-TECH-OPS-008` | MUST | Incident & Breach Runbook | `UJ-12.S6` |
| `REQ-TECH-OPS-009` | SHOULD | Planned Maintenance Announcements | `UJ-12.S2` |
| `REQ-TECH-OPS-010` | SHOULD | Capacity & Disk Hygiene | Go retention/pruning integration tests + load suite |

---

## 4. Maintaining This Matrix

- When you add a requirement, add its row here **in the same commit**, with at least one journey step.
- When you add a journey step, reference the requirement IDs it proves in the journey header.
- Once code exists, CI cross-checks three sets: requirement IDs in `docs/requirements/`, step IDs in `docs/user-journeys/`, and `@UJ-*` tags in `e2e/`. Any ID found in only one of them fails the build (`REQ-TECH-QA-003`).
