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
