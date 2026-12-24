# Personas

The fictional people of the *Spiel-Schule*: use them in examples, never real people.

| ID | Persona | Role(s) | Context | Device & login | Must be denied |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `UP-01` | Mirjam Keller | `GUARDIAN` | Mother of **Leo** (Primary 3) and **Nora** (OS 8); *Seefeldstrasse 42, 8008 Zürich* | iPhone + desktop; magic link → passkey | Other families, staff notes, audit logs, admin settings |
| `UP-02` | Reto & Sandra Wyss | `GUARDIAN` ×2 (shared custody) | **Mael** (Primary 4): Mon–Tue at Reto's (*Hofmatt*, no house number), Wed–Fri at Sandra's (*Bernstrasse 8, Thun*); 50/50 tuition | Reto: Android, Google. Sandra: iPhone, password + TOTP | Each other's invoices, bank data, private threads |
| `UP-03` | Nora Keller (14) | `STUDENT_OS` | OS grade 8, capable of judgement (Art. 16 ZGB); has a login because her grade is at or above the configured login grade (default OS). Coachee of `UP-04`, workload target 22–24 WS per epoch | School iPad; Microsoft + passkey | Sibling data, family invoices, other students |
| `UP-04` | Lukas Meier | `TEACHER` (coach) | Class teacher, coach (*Lernbegleitung*) of a group of students incl. Nora, teacher of several module offerings; 3 tabs | Desktop Firefox; password + passkey/TOTP | Finance, audit logs, health data of non-assigned students (except *Notfall* on duty, `REQ-CUST-GOV-004`) |
| `UP-05` | Elena Rossi | `KITCHEN_STAFF` | Head of kitchen, about 60 meals/day | Paired kitchen tablet; personal password + TOTP otherwise | Diagnoses, absence reasons, addresses, phones, invoices (except for her own staff meals), messages |
| `UP-06` | Beat Zimmermann | `BUS_DRIVER` | *Route Nord*, 10-min dead zone | Paired bus tablet (installed PWA) + trip PIN | Other routes, phones outside the trip, health, grades, finance |
| `UP-07` | Claudia Schmid | `CARE_STAFF` | Leads *Hort* and holiday care; duty phone `15:30–18:30` | Paired care tablet; personal password + TOTP otherwise | Contracts, academic records (except year reports of a team the school puts her in), audit logs, the parents' health note |
| `UP-08` | Thomas Frei | `FINANCE_ADMIN` | Bursar, works with the fiduciary | Desktop; password + passkey | Health data, pedagogical notes, parent–teacher threads |
| `UP-09` | Dr. Karin Tobler | `SCHOOL_ADMIN` | Principal and administrator ("leadership" in the specs means this role); also a tester on the test instance | Laptop; Microsoft + TOTP/passkey | Altering GeBüV archives or the health-data access log |
| `UP-10` | Marc Bühler | `DPO_AUDITOR` | Data protection officer | Laptop; password + passkey | Any operational write |
| `UP-11` | Sarah Kunz | `TEACHER` (substitute) | Short-notice substitute, no own class | Android; magic link + TOTP | Anything outside an active substitution window; finance |
| `UP-12` | Andrea Brunner | `SECRETARY` | Front office `07:00–12:00`, admissions, master data | Desktop; password + passkey | Health beyond emergency cards and the important information of a child, contracts/tariffs, bank imports, audit logs, roles, approving a recovery |
| `UP-13` | Sophie & Julien Dubois | `APPLICANT` → `GUARDIAN` | French-speaking, relocating; **Émile** (5), Kindergarten from `2027-08-16`, waitlisted | Applicant link (no account), then magic link → passkey | Other applicants, trial feedback, enrolled families |
| `UP-14` | Anna & Daniel Graf | Anna `GUARDIAN` (sole custody, payer); Daniel `GUARDIAN` + `info_only` | **Lina** (6, Kindergarten) lives with Anna; KESB pickup ban for Daniel | Anna: Android, Microsoft. Daniel: desktop, password | Daniel: acting for Lina, Anna's contact/invoices, the restriction record, pickup |
| `UP-15` | Ivo Steiner | `OPERATOR` (no app role) | Runs roll-outs, backups and `recover-admin` through the cluster (tag bumps, one-off Jobs) and CI | Terminal + hardware key | Any app login, decrypted personal data, audit contents |
