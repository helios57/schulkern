# Customer Requirements: Governance, Health Privacy (nDSG) & OS Microsoft 365

Each requirement carries a unique identifier (`REQ-CUST-GOV-*`) referenced by User Journeys (`UJ-*`) and E2E tests.

---

## 1. Access Control, Onboarding & Document Repository

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-GOV-001` | MUST | **Invitation-Only Onboarding & Five Login Choices:** Nobody can self-register publicly. Invited parents and OS students can sign in frictionlessly via **Email Magic Link**, **Email + Password**, **Passkey (FaceID/TouchID)**, **Google Login**, or **Microsoft Login**, with optional 2FA for parents and **mandatory 2FA/Passkey** for all school staff, leadership, administration, and finance roles. |
| `REQ-CUST-GOV-002` | MUST | **Secure School Document Repository:** Staff upload and share learning reports (*Lernberichte*), report cards (*Zeugnisse*), enrollment contracts, and official confirmations per student with role-based visibility, versioning, download audit trails, and configurable cantonal retention periods. |
| `REQ-CUST-GOV-009` | MUST | **Day-1 CSV Bulk Import & Dry-Run Onboarding:** School administration can onboard an existing school (or incoming class cohort) by uploading structured CSV templates (Households/Guardians, Students & Enrollments, Weekly Schedules, Bus Stops/Subscriptions, Tuition Contracts). A mandatory **dry-run validation step** highlights every schema, Type S address, or `< 5` half-day error line-by-line before committing atomically, followed by controlled invitation-email waves. |

---

## 2. Emergency Contacts, Health Profiles & Swiss nDSG Compliance

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-GOV-003` | MUST | **Prioritized Emergency Contacts:** Guardians maintain prioritized emergency contacts (name, relationship, phone numbers, pickup authorization) accessible rapidly to authorized staff during school hours, excursions, or emergencies. |
| `REQ-CUST-GOV-004` | MUST | **Granular Consent & Sensitive Health Data (Art. 5 lit. c nDSG):** Allergies, dietary intolerances, emergency action plans (e.g., EpiPen/anaphylaxis), and ongoing medication require an **explicit, separate, revocable consent** distinct from photo/media, excursion, or Microsoft 365 consents. From `Orientierungsschule (OS)` upward, consent workflows support co-consent or sole consent of capable adolescents (*Urteilsfähigkeit*, Art. 16 ZGB). |
| `REQ-CUST-GOV-005` | MUST | **Full Read/Write Audit Trail & Subject Data Export (Art. 4 DSV, Art. 25/28 nDSG):** Every read, creation, modification, export, or deletion of sensitive health data is logged in a tamper-evident audit trail (who, when, action, purpose) accessible solely to the school's Data Protection Officer / auditor. Guardians (and capable OS students) can receive a complete, machine-readable + human-readable export of their stored personal data within statutory deadlines. |

---

## 3. Microsoft Teams & OneNote Integration from `Orientierungsschule (OS)`

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-GOV-006` | MUST | **Strict Stage & Consent Gate (`OS` Only):** Kindergarten and Primary students receive **no** Microsoft 365 provisioning. Microsoft Teams and OneNote Class Notebook sync activates strictly when `student.school_level >= OS` **and** digital-workspace consent is active. |
| `REQ-CUST-GOV-007` | MUST | **Automated OS Class & Epoch Team Lifecycle:** When OS homeroom classes or OS epoch allocations are published, Schulkern asynchronously provisions/updates the corresponding Microsoft Education Class Teams, assigns teachers as explicit Team Owners, syncs enrolled OS students, surfaces live deep-links inside the OS portal/calendar once ready, archives epoch Teams to read-only after epoch completion, and revokes access upon student withdrawal. |
| `REQ-CUST-GOV-008` | MUST | **Strict M365 Data Minimization (Swiss Tenant):** Only school email, display name (or school pseudonym policy), and class/epoch membership are synchronized to the Swiss-hosted Microsoft 365 Education tenant—never allergies, medical notes, absence reasons, home addresses, or financial data. |

---

## 4. Family Relationships, Account Self-Service & Staff Lifecycle

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-GOV-010` | MUST | **Guardian Relationship & Custody Changes:** Administration can add a guardian (e.g. a new partner in a patchwork family), change custody and permission flags (`custody`, `academic_view`, `billing`, `pickup`, `consent_authority`), or remove a guardian with an effective date. Removal or restriction takes effect **immediately**: open sessions lose access to the child within one second, and pending tickets are discarded. A non-custodial parent can hold an **information-only right** (Art. 275a ZGB): they see learning reports, calendar events and general announcements, but cannot report absences, book services, give consents, or see the other parent's contact or financial data. |
| `REQ-CUST-GOV-011` | MUST | **Self-Service Contact Data with Controlled Changes:** Guardians update phone numbers, notification email and language themselves. Address changes to a household or billing account are submitted as a change request that takes effect from a chosen date and applies to every invoice issued after that date, after finance confirmation. A login email change requires confirmation from both the old and the new address. |
| `REQ-CUST-GOV-012` | MUST | **Account Security Self-Service & Assisted Recovery:** Every user sees their active sessions and devices (browser, approximate location, last activity) and can revoke them individually or all at once. Users manage their passkeys, TOTP and recovery codes. Staff who lose every second factor can be recovered only through a **four-eyes procedure** (two administrators, one of them `SCHOOL_ADMIN`), with mandatory re-enrolment and an entry in the administrative audit trail. |
| `REQ-CUST-GOV-013` | MUST | **Staff Lifecycle (Onboarding, Role Changes, Offboarding):** Administration invites staff, assigns roles and class or route responsibilities, and offboards them on an effective date. Offboarding revokes all sessions immediately, reassigns open threads, conference slots, mentor groups and duty rosters to a chosen successor, and keeps the person's historical actions attributable in audit trails. |
| `REQ-CUST-GOV-014` | MUST | **Retention, Deletion & Rectification (Art. 6 Abs. 4, Art. 32 nDSG):** Each data category has a configured retention period (e.g. applicant data 6 months after a decision, absence notes 1 year after the school year ends, learning reports per cantonal guidance, financial vouchers 10 years under GeBüV). A nightly job deletes or anonymises expired data and logs a deletion report. Guardians can request rectification or deletion; the DPO decides, and legally retained records (GeBüV) are blocked from processing instead of deleted. |
| `REQ-CUST-GOV-015` | MUST | **Administrative Audit Trail:** Every administrative change (roles, permission flags, contracts, tariffs, allocation moves, Kulanz waivers, credit notes, retention overrides, recoveries) is recorded in an append-only audit trail (who, when, what, before/after summary, reason) that leadership and the DPO can search. This trail is separate from the Art. 4 DSV sensitive-data log. |
| `REQ-CUST-GOV-016` | MUST | **Operator Separation & Tenant Provisioning:** The hosting operator provisions a school tenant (name, base URL, first `SCHOOL_ADMIN` invitation, creditor bank data entered by the school itself) through the command line, without an application account. The operator has no in-app access to personal data. Any emergency access to production data requires a documented break-glass procedure that is visible to the school's DPO. |
| `REQ-CUST-GOV-017` | MUST | **Data Breach Response Support (Art. 24 nDSG):** On a suspected breach, the DPO can revoke all sessions school-wide, export the affected-record scope from the audit trails, and generate pre-filled notification drafts for the Federal Data Protection Commissioner (FDPIC/EDÖB) and for the affected families. |
| `REQ-CUST-GOV-018` | SHOULD | **Processing Register & Privacy Notice (Art. 12, Art. 19 nDSG):** The school can maintain and export its register of processing activities, generated from the configured data categories, purposes, retention rules and processors (e.g. Microsoft 365, SMTP provider). The current privacy notice is shown at first login and re-acknowledged after material changes. |
| `REQ-CUST-GOV-019` | COULD | **Age of Majority:** When a student turns 18, their personal data rights move to the student. Guardians keep access only where the adult student consents or where they remain the billing party. |
