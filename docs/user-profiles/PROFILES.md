# Personas (`UP-01`–`UP-15`)

The canonical test personas for every integration and E2E test. All names, addresses and the school *Freie Schule Aare* are fictitious.

## 1. Personas

| ID | Persona | Role(s) | Context | Device & login | Must be denied |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `UP-01` | Mirjam Keller | `GUARDIAN` | Mother of **Leo** (Primary 3) and **Nora** (OS 8); *Seefeldstrasse 42, 8008 Zürich* | iPhone + desktop; magic link → passkey | Other families, staff notes, audit logs, admin settings |
| `UP-02` | Reto & Sandra Wyss | `GUARDIAN` ×2 (shared custody) | **Mael** (Primary 4): Mon–Tue at Reto's (*Hofmatt*, no house number), Wed–Fri at Sandra's (*Bernstrasse 8, Thun*); 50/50 tuition | Reto: Android, Google. Sandra: iPhone, password + TOTP | Each other's invoices, bank data, private threads |
| `UP-03` | Nora Keller (14) | `STUDENT_OS` | OS grade 8, capable of judgement (Art. 16 ZGB); has a login because her grade is at or above the configured login grade (default OS) | School iPad; Microsoft + passkey | Sibling data, family invoices, other students |
| `UP-04` | Lukas Meier | `TEACHER`, `MENTOR` | Class teacher and mentor; Primary and OS modules; 3 tabs | Desktop Firefox; password + passkey/TOTP | Finance, audit logs, health data of non-assigned students |
| `UP-05` | Elena Rossi | `KITCHEN_STAFF` | Head of kitchen, about 60 meals/day | Paired kitchen tablet; personal password + TOTP otherwise | Diagnoses, absence reasons, addresses, phones, invoices, messages |
| `UP-06` | Beat Zimmermann | `BUS_DRIVER` | *Route Nord*, 10-min dead zone | Paired bus tablet (installed PWA) + trip PIN | Other routes, phones outside the trip, health, grades, finance |
| `UP-07` | Claudia Schmid | `CARE_STAFF` | Leads *Hort* and holiday care; duty phone `15:30–18:30` | Paired care tablet; personal password + TOTP otherwise | Contracts, academic records, audit logs |
| `UP-08` | Thomas Frei | `FINANCE_ADMIN` | Bursar, works with the fiduciary | Desktop; password + passkey | Health data, pedagogical notes, parent–teacher threads |
| `UP-09` | Dr. Karin Tobler | `SCHOOL_ADMIN` | Principal and administrator ("leadership" in the specs means this role); also a tester on the test instance | Laptop; Microsoft + TOTP/passkey | Altering GeBüV archives or the health-data access log |
| `UP-10` | Marc Bühler | `DPO_AUDITOR` | Data protection officer | Laptop; password + passkey | Any operational write |
| `UP-11` | Sarah Kunz | `TEACHER` (substitute) | Short-notice substitute, no own class | Android; magic link + TOTP | Anything outside an active substitution window; finance |
| `UP-12` | Andrea Brunner | `SECRETARY` | Front office `07:00–12:00`, admissions, master data | Desktop; password + passkey | Health beyond emergency cards, contracts/tariffs, bank imports, audit logs, roles, approving a recovery |
| `UP-13` | Sophie & Julien Dubois | `APPLICANT` → `GUARDIAN` | French-speaking, relocating; **Émile** (5), Kindergarten from `2027-08-16`, waitlisted | Applicant link (no account), then magic link → passkey | Other applicants, trial feedback, enrolled families |
| `UP-14` | Anna & Daniel Graf | Anna `GUARDIAN` (sole custody, payer); Daniel `GUARDIAN` + `info_only` | **Lina** (6, Kindergarten) lives with Anna; KESB pickup ban for Daniel | Anna: Android, Microsoft. Daniel: desktop, password | Daniel: acting for Lina, Anna's contact/invoices, the restriction record, pickup |
| `UP-15` | Ivo Steiner | `OPERATOR` (no app role) | Runs install, upgrades, backups and `recover-admin` via SSH and CI | Terminal + hardware key | Any app login, decrypted personal data, audit contents |

## 2. People Without Accounts

| Person | Stored as | Notes |
| :--- | :--- | :--- |
| Students below the login grade (**Leo**, **Mael**, **Lina**, **Émile**) | `students` | No login below the configured grade (default OS); guardians act for them, and class teachers or the office can enter module wishes on their behalf. |
| Authorised pickup persons (grandmother **Ruth Keller**) | `authorized_pickup_persons` | Name, relationship, phone, optional photo/ID note; kept by custodial guardians. |
| Emergency contacts | `emergency_contacts` | Prioritised; staff see them only in duty contexts. |
| Inquiry senders | `applicants` | Deleted after retention (`REQ-CUST-ADM-005`). |
| External therapists | `therapy_slots` (name + organisation) | On the child's schedule; no data access. |

---

## 3. Role × Capability Matrix (Authorization Source of Truth)

Source of the generated authorization test (`REQ-TECH-QA-008`). **✓** full · **◐** scoped (own children / assigned cohort / active window) · **R** read-only · **–** denied. Rows of disabled features are skipped ([ADR-24](../DECISIONS.md)); a disabled feature answers `UNIMPLEMENTED` for every role. "School admin" is the role the specs also call leadership.

| Capability | Guardian | Info-only guardian | OS student | Teacher / Mentor | Substitute | Secretary | Kitchen | Bus | Care | Finance | School admin | DPO | Applicant | Operator |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| View child schedule & calendar | ◐ | ◐ | ◐ own | ◐ | ◐ window | ✓ | – | – | ◐ care | – | ✓ | – | – | – |
| Report / cancel absence | ◐ | – | – | ◐ roll call | ◐ roll call | ✓ proxy | – | – | – | – | ✓ | – | – | – |
| Request leave / decide leave | ◐ request | – | – | – | – | – | – | – | – | – | ✓ decide | – | – | – |
| Request schedule change | ◐ custody | – | – | – | – | – | – | – | – | – | ✓ decide | – | – | – |
| Epochs: rank wishes, propose *Eigenmodul* | ◐ younger children | – | ◐ own | ◐ on behalf (own class); approve *Eigenmodul* (mentees) | – | ✓ on behalf | – | – | – | – | ✓ on behalf | – | – | – |
| Epochs: catalog and offerings | – | – | – | R | – | R | – | – | – | – | ✓ | – | – | – |
| Epochs: run, publish, move | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Epochs: participant lists (view, CSV, PDF) | – | – | – | ◐ own modules | ◐ window | R | – | – | – | – | ✓ | – | – | – |
| Meal / bus / care bookings | ◐ | – | – | ◐ own staff meal | ◐ manifest in window | ✓ | R count; ✓ menu | R manifest | ◐ care | R billable | ✓ | – | – | – |
| Diet/allergen tags (minimised) | ◐ | – | ◐ own | ◐ | ◐ window | ◐ emergency card | ✓ tags only | – | ✓ | – | ✓ | – | – | – |
| Full health profile & support plans | ◐ consent | – | ◐ own (OS) | ◐ consented, assigned | ◐ window | – | – | – | – | – | ◐ need-to-know | – | – | – |
| Incidents & medication (health tier) | ◐ own child | – | – | ◐ record, assigned | ◐ window | ◐ record incident | – | – | ◐ record, on duty | – | ◐ need-to-know | – | – | – |
| Guardian emergency phone numbers | – | – | – | ◐ | ◐ window | ✓ escalation | – | ◐ active trip | ◐ duty | – | ✓ | – | – | – |
| Pickup verification & restrictions | ◐ manage list | – | – | ◐ | ◐ window | ✓ | – | – | ✓ | – | ✓ | – | – | – |
| Announcements | R | R | R | ◐ send | ◐ urgent | ✓ send | – | ◐ delay notice | ◐ care | – | ✓ | – | – | – |
| 1:1 threads | ◐ | – | ◐ (OS) | ◐ | ◐ delegated | ◐ admin topics | – | ◐ on duty | ◐ on duty | ◐ finance topics | ✓ | – | – | – |
| Conference booking | ◐ | – | – | ◐ publish | – | ✓ | – | – | – | – | ✓ | – | – | – |
| Emergency broadcast / evacuation | R ack | R ack | R ack | ◐ headcount | ◐ headcount | ✓ call list | R ack | ◐ route | ◐ headcount | R ack | ✓ start | – | – | – |
| Invoices, QR-bills, payments | ◐ billing flag | – | – | – | – | – | – | – | – | ✓ | R | – | ◐ deposit | – |
| Tariffs, contracts, bank import, refunds | – | – | – | – | – | – | – | – | – | ✓ | R | – | – | – |
| Applicant pipeline | – | – | – | ◐ trial feedback | – | ✓ | – | – | – | R deposit | ✓ offer | – | ◐ own | – |
| Documents & learning reports | ◐ | ◐ | ◐ own (OS) | ◐ author | – | ◐ confirmations | – | – | – | ◐ finance docs | ✓ | – | ◐ contract | – |
| Roster import/sync, exports, pupil lists | – | – | – | – | – | ✓ | – | – | – | ◐ billing export | ✓ | – | – | – |
| Override a soft rule (table below) | – | – | – | ◐ own events | – | ◐ | – | – | ◐ | ◐ | ✓ | – | – | – |
| School theme | – | – | – | – | – | – | – | – | – | – | ✓ | – | – | – |
| Personal appearance | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | ◐ own | – | – |
| Roles, staff lifecycle, guardian links | – | – | – | – | – | ◐ contact changes; open a recovery | – | – | – | – | ✓ | – | – | – |
| Administrative audit trail | – | – | – | – | – | – | – | – | – | – | R | R | – | – |
| Health-data access log (`audit` schema) | – | – | – | – | – | – | – | – | – | – | – | R + verify | – | – |
| DSAR export (Art. 25/28 nDSG) | ◐ own family | ◐ own data | ◐ own (OS) | – | – | – | – | – | – | – | ✓ on behalf | ✓ verify | – | – |
| Retention, deletion, breach tools | – | – | – | – | – | – | – | – | – | – | ◐ configure | ✓ | – | – |
| Installation, upgrades, backups, `recover-admin`, feedback export | – | – | – | – | – | – | – | – | – | – | – | – | – | ✓ CLI |

### Soft Rules and Their Owners ([ADR-23](../DECISIONS.md), `REQ-CUST-GOV-021`)

Only the owner (and always the school admin) may resend a command with `override_reason`. Anyone else gets `PERMISSION_DENIED` for the override; their request is saved in `override_requests` and goes to the owner.

| Soft rule (warning) | Owner |
| :--- | :--- |
| Half-day minimum, schedule notice deadline, wish window, prerequisite, module capacity, rollover checks, admissions capacity, offer expiry, missing export data | School admin |
| Past-date absence, bus capacity | Secretary |
| Registration deadline of an event | The event's author (teacher or office) |
| Care capacity, lead time and cutoff | Care (`UP-07`) |
| *Kulanz* waiver, refund above the balance, debtor without an accepted share | Finance |

Apart from their own events, teachers own no soft rule in v1: a teacher who wants a prerequisite waived or a module over capacity sends the request to the school admin.

### Notes

- **Mandatory MFA:** every staff role on personal sessions (`REQ-TECH-SEC-002`); step-up on top for sensitive actions (`REQ-TECH-SEC-010`).
- **Four-eyes recovery** (`REQ-CUST-GOV-012`): the secretary or an admin opens it, a different admin approves; a locked-out sole admin needs the operator's `recover-admin`.
- **Paired devices** (`REQ-CUST-GOV-020`): a kitchen, care or bus tablet session has exactly the ◐/R cells of its column for that view, plus its own appearance setting. No messaging except the bus delay notice, no health profile, no other settings.
- **Test instance** ([ADR-25](../DECISIONS.md)): testers are real mailboxes bound to personas and log in normally; every signed-in persona can send feedback. Production has no feedback endpoint.
