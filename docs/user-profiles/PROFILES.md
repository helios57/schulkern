# User Profiles & Test Personas (`UP-01` – `UP-15`)

These fifteen profiles serve as our **canonical E2E seed personas**. Every automated integration and Playwright test uses these exact roles, household topologies, devices, and permission boundaries to verify both positive workflows and negative access denials. All names, addresses and the school *Freie Schule Aare* are fictitious.

---

## 1. Summary Matrix

| ID | Persona | Role(s) | Household / Context | Primary Device & Auth | Positive Access Scope | Strict Negative Boundary (Must Be Denied) |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `UP-01` | **Mirjam Keller** | `GUARDIAN` | Nuclear household (Zürich, structured address *Seefeldstrasse 42*). Mother of **Leo** (Primary, Grade 3) and **Nora** (OS, Grade 8). | iPhone Safari + Desktop Chrome; **Magic Link → Passkey** | Own children's schedules, absences, meals, bus, care, 1:1 threads, conferences, family invoices, iCal feeds, health consents. | Other families' children; internal staff notes; DSV audit log; admin settings. |
| `UP-02` | **Reto & Sandra Wyss** | `GUARDIAN` (Separated, Shared Custody) | **Two households:** Reto lives at rural Bern farmstead ***Hofmatt* (no house number, `building_number = NULL`)**; Sandra lives in *Thun, Bernstrasse 8*. Parents of **Mael** (Primary, Grade 4, Mon–Tue with Reto, Wed–Fri with Sandra; 50%/50% split tuition). | Reto: Android Firefox (**Google OAuth2**); Sandra: iPhone (**Email + Password + TOTP**) | Both see Mael's schedule/academics/calendar; each sees **only their own 50% debtor invoices & QR-bills**; independent conference booking allowed. | Reto MUST NOT see Sandra's invoices, bank details, or private 1:1 threads (unless added), and vice versa. |
| `UP-03` | **Nora Keller** (Age 14) | `STUDENT_OS` | Enrolled in `Orientierungsschule (OS)` Grade 8; capable of judgment (*urteilsfähig*, Art. 16 ZGB). | School iPad / Laptop (**Microsoft OAuth2 + Passkey**) | Own schedule, epoch wish ranking, `Eigenmodul` proposals, personal calendar, M365 Class Team / OneNote deep links, adolescent co-consent. | Younger sibling Leo's data; family tuition invoices; other students' health/grades. |
| `UP-04` | **Lukas Meier** | `TEACHER`, `MENTOR` | Homeroom teacher & learning mentor (*Lernbegleitung*); teaches Primary & OS epoch modules; multi-tab desktop user. | Desktop Firefox (4 open tabs via `nggorpc/multi-tab`); **Password + Mandatory Passkey/TOTP** | Assigned classes/modules, attendance, `Eigenmodul` approvals, announcements, 1:1 threads (protected by Quiet Hours), conference slots, emergency contacts & consented medical action plans for taught students. | Tuition contracts/invoices, bank imports, DSV audit log, unconsented health records of unassigned cohorts. |
| `UP-05` | **Elena Rossi** | `KITCHEN_STAFF` | Head of school kitchen (*Mittagstisch*); prepares 120 daily meals on wall-mounted tablet. | Older iPad on Kitchen Wi-Fi; **Password + Mandatory TOTP** | Live daily meal counts (Standard / Veg / Vegan) and per-child checklist showing **only** name, menu type, and allergy/anaphylaxis tags. | Medical diagnoses, absence reasons, grades, addresses, phone numbers, invoices, messages. |
| `UP-06` | **Beat Zimmermann** | `BUS_DRIVER` | Drives *Route Nord* across rural hills with a 10-minute cellular dead zone. | Rugged Android Tablet (PWA + WebCrypto offline cache); **Password + Mandatory Passkey** | Active-route stop manifest, boarding/alighting check-in, and guardian emergency phone numbers **only during active trip window**; on-duty urgent trip inbox. | Inactive routes, post-trip emergency numbers, health diagnoses, grades, finances. |
| `UP-07` | **Claudia Schmid** | `CARE_STAFF` | Leads Afternoon Care (*Hort*) & Holiday Care (*Ferienbetreuung*); holds after-hours duty phone (`15:30–18:30`). | Shared Tablet; **Password + Mandatory TOTP** | Care bookings, waitlists, check-in/out, **authorized pickup persons** (inkl. restrictions), allergy alerts, active-duty parent messages during Quiet Hours. | Tuition contracts, unrelated academic records, DSV audit log. |
| `UP-08` | **Thomas Frei** | `FINANCE_ADMIN` | School bursar / accounting administrator interfacing with fiduciary (*Treuhand*). | Desktop Chrome; **Password + Mandatory Passkey** | Tariffs, split `tuition_contracts`, billing runs, Kulanz meal waivers, SIX IG 2.4 QR-bill PDFs, `camt.054` reconciliation, dunning, Bexio/Abacus/Banana exports. | Student medical/allergy profiles (`student_health_profiles`), pedagogical notes, 1:1 parent-teacher threads. |
| `UP-09` | **Dr. Karin Tobler** | `SCHOOL_ADMIN`, `LEADERSHIP` | School principal & operational administrator. | Laptop Safari; **Microsoft OAuth2 + Mandatory Passkey** | Invitations, role assignments, schedule change approvals, epoch allocation runs, school-wide announcements, emergency overrides, OS M365 sync dashboard, retention policies. | Direct tampering/deletion of GeBüV 10y archives or separated Art. 4 DSV audit logs. |
| `UP-10` | **Marc Bühler** | `DPO_AUDITOR` | External/internal Data Protection Officer (*Datenschutzberater*). | Laptop Firefox; **Password + Mandatory Passkey** | Read-only verification of the **Art. 4 Abs. 5 DSV hash-chained audit log**, consent audit status, and Art. 25/28 nDSG subject data export verification. | Modifying any operational school data, schedules, messages, or finances. |
| `UP-11` | **Sarah Kunz** | `TEACHER` (substitute pool) | Part-time substitute teacher (*Stellvertretung*) called in at short notice; no permanent class. | Own Android phone; **Magic Link + Mandatory TOTP** | **Only during an active `staff_substitutions` window:** the substituted cohort's roll call, attendance, consented emergency cards, urgent duty threads, or the substituted bus manifest. | Anything outside the window (expires automatically); tuition/finance; non-substituted classes; permanent class ownership. |
| `UP-12` | **Andrea Brunner** | `SECRETARY` | Front office (*Sekretariat*); answers the school phone `07:00–12:00`; runs admissions and master data changes. | Desktop Edge + headset; **Password + Mandatory Passkey** | Proxy absence entry, missing-child escalation tasks with emergency contacts, applicant pipeline, trial-day scheduling, contact/address change requests, school confirmations, emergency broadcast call lists. | Health profiles beyond emergency cards, support plans, tariffs/contracts editing, bank imports, DSV audit log, role administration. |
| `UP-13` | **Sophie & Julien Dubois** | `APPLICANT` → `GUARDIAN` | Expat family relocating from Lausanne to Bern; French-speaking (`fr-CH` / `en`). Applying for **Émile** (age 5, Kindergarten, entry `2027-08-16`), on the waitlist at first. | MacBook Safari; **applicant link (no account)**, then **Magic Link → Passkey** after acceptance | Before acceptance: own inquiry, info-event and trial-day bookings, offer and contract PDF via expiring applicant link. After acceptance: standard guardian scope (as `UP-01`). | Any enrolled family's data; trial-day feedback written by teachers; other applicants; waitlist positions of others. |
| `UP-14` | **Anna & Daniel Graf** | Anna: `GUARDIAN` (sole custody). Daniel: `GUARDIAN` with **info-only** flag (Art. 275a ZGB) | Divorced; **Lina** (age 6, Kindergarten) lives with Anna in *Burgdorf*. A KESB decision restricts Daniel from picking Lina up. Anna is the sole billing debtor. | Anna: Android Chrome (**Microsoft OAuth2**). Daniel: Desktop Firefox (**Email + Password**) | Anna: full guardian scope. Daniel: learning reports, calendar events, general announcements and conference booking for Lina. | Daniel MUST NOT report absences, book services, give consents, see Anna's address/phone/invoices, see the pickup restriction itself, or appear as an authorised pickup person. |
| `UP-15` | **Ivo Steiner** | `OPERATOR` (no application role) | Volunteer IT parent / small hosting provider operating the VPS; SSH + CLI only. | Linux terminal over SSH (hardware key) | `schulkern tenant create`, `backup`, `restore`, `rotate-keys`, `revoke-all-sessions`, binary upgrades, alert emails. | Any in-app login; decrypted personal data; health/audit contents. Direct production DB access only per runbook, with a written reason shared with the DPO (`REQ-TECH-SEC-011`). |

---

## 2. People Without Accounts

Not everyone in the school's orbit logs in. These people exist only as **data**, managed by guardians or staff:

| Person | Stored As | Notes |
| :--- | :--- | :--- |
| Kindergarten & Primary students (e.g. **Leo**, **Mael**, **Lina**, **Émile**) | `students` | No login below `OS`. Guardians act for them. |
| Authorised pickup persons (e.g. grandmother **Ruth Keller**) | `authorized_pickup_persons` | Name, relationship, phone, optional photo/ID note; maintained by custodial guardians. |
| Emergency contacts | `emergency_contacts` | Prioritised; visible to staff only in duty contexts. |
| Inquiry senders before an applicant link exists | `applicants` | Deleted automatically after the retention (`REQ-CUST-ADM-005`). |
| External therapists | `therapy_slots` (name + organisation) | Appear on the child's schedule; no data access. |

---

## 3. Role × Capability Matrix (Authorization Source of Truth)

This matrix is the human-readable source of the generated authorization test (`REQ-TECH-QA-008`). Legend: **✓** full · **◐** scoped (own children / assigned cohort / active window only) · **R** read-only · **–** denied. Rows are capabilities, columns are roles.

| Capability | Guardian | Info-only guardian | OS student | Teacher / Mentor | Substitute | Secretary | Kitchen | Bus | Care | Finance | School admin | DPO | Applicant | Operator |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| View child schedule & calendar | ◐ | ◐ | ◐ own | ◐ | ◐ window | ✓ | – | – | ◐ care | – | ✓ | – | – | – |
| Report / cancel absence | ◐ | – | – | ◐ roll call | ◐ roll call | ✓ proxy | – | – | – | – | ✓ | – | – | – |
| Request schedule change | ◐ custody | – | – | – | – | – | – | – | – | – | ✓ decide | – | – | – |
| Rank epoch wishes / Eigenmodul | ◐ | – | ◐ own | ◐ approve | – | – | – | – | – | – | ✓ allocate | – | – | – |
| Meal / bus / care bookings | ◐ | – | – | – | – | ✓ | R count | R manifest | ◐ care | R billable | ✓ | – | – | – |
| Allergy tags (minimised) | ◐ | – | ◐ own | ◐ | ◐ window | ◐ emergency card | ✓ tags only | – | ✓ | – | ✓ | – | – | – |
| Full health profile & support plans | ◐ consent | – | ◐ own (OS) | ◐ consented, assigned | ◐ window | – | – | – | – | – | ◐ need-to-know | – | – | – |
| Guardian emergency phone numbers | – | – | – | ◐ | ◐ window | ✓ escalation | – | ◐ active trip | ◐ duty | – | ✓ | – | – | – |
| Pickup verification & restrictions | ◐ manage list | – | – | ◐ | ◐ window | ✓ | – | – | ✓ | – | ✓ | – | – | – |
| Announcements | R | R | R | ◐ send | ◐ urgent | ✓ send | – | ◐ delay notice | ◐ care | – | ✓ | – | – | – |
| 1:1 threads | ◐ | – | ◐ (OS) | ◐ | ◐ delegated | ◐ admin topics | – | ◐ on duty | ◐ on duty | ◐ finance topics | ✓ | – | – | – |
| Conference booking | ◐ | ◐ | – | ◐ publish | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Emergency broadcast / evacuation | R ack | R ack | R ack | ◐ headcount | ◐ headcount | ✓ call list | R ack | ◐ route | ◐ headcount | R ack | ✓ start | – | – | – |
| Invoices, QR-bills, payments | ◐ billing flag | – | – | – | – | – | – | – | – | ✓ | R | – | ◐ deposit | – |
| Tariffs, contracts, bank import, refunds | – | – | – | – | – | – | – | – | – | ✓ | R | – | – | – |
| Applicant pipeline | – | – | – | ◐ trial feedback | – | ✓ | – | – | – | R deposit | ✓ offer | – | ◐ own | – |
| Documents & learning reports | ◐ | ◐ | ◐ own (OS) | ◐ author | – | ◐ confirmations | – | – | – | ◐ finance docs | ✓ | – | ◐ contract | – |
| Roles, staff lifecycle, guardian links | – | – | – | – | – | ◐ contact changes | – | – | – | – | ✓ | – | – | – |
| Administrative audit trail | – | – | – | – | – | – | – | – | – | – | R | R | – | – |
| Art. 4 DSV sensitive audit log | – | – | – | – | – | – | – | – | – | – | – | R + verify | – | – |
| DSAR export (Art. 25/28 nDSG) | ◐ own family | ◐ own data | ◐ own (OS) | – | – | – | – | – | – | – | ✓ on behalf | ✓ verify | – | – |
| Retention, deletion, breach tools | – | – | – | – | – | – | – | – | – | – | ◐ configure | ✓ | – | – |
| Tenant provisioning, upgrades, backups | – | – | – | – | – | – | – | – | – | – | – | – | – | ✓ CLI |

**Mandatory MFA:** every role except Guardian, Info-only guardian, OS student and Applicant (`REQ-TECH-SEC-002`). Step-up re-authentication applies on top for sensitive actions (`REQ-TECH-SEC-010`).
