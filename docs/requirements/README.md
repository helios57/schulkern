# Requirements Index & Conventions

Schulkern separates **what the school needs** (customer requirements, `REQ-CUST-*`) from **how the system must behave technically** (technical requirements, `REQ-TECH-*`). Every requirement is traced to personas (`UP-*`), journey steps (`UJ-*`) and planned tests in the [traceability matrix](../user-journeys/00-TRACEABILITY-MATRIX.md).

---

## 1. Catalogue

| Area | Prefix | File | Count |
| :--- | :--- | :--- | ---: |
| Academics, half-day schedules, 6 epochs | `REQ-CUST-ACAD` | [customer/01](customer/01-core-academics-and-schedules.md) | 17 |
| Daily operations: absence cascade, meals, bus, care, substitutions | `REQ-CUST-OPS` | [customer/02](customer/02-daily-operations-meals-bus-care.md) | 17 |
| Communication, conferences, calendar, notifications | `REQ-CUST-COMM` | [customer/03](customer/03-communication-and-calendar.md) | 16 |
| Tuition, QR-bill, reconciliation, accounting | `REQ-CUST-FIN` | [customer/04](customer/04-tuition-billing-and-accounting.md) | 18 |
| Governance, privacy, M365, accounts, retention | `REQ-CUST-GOV` | [customer/05](customer/05-governance-privacy-and-m365.md) | 19 |
| Admissions, enrollment & student lifecycle | `REQ-CUST-ADM` | [customer/06](customer/06-admissions-and-student-lifecycle.md) | 10 |
| Attendance, child safety & emergencies | `REQ-CUST-SAFE` | [customer/07](customer/07-attendance-safety-and-emergencies.md) | 12 |
| Runtime, hardware, KISS, supply chain | `REQ-TECH-SYS` | [technical/01](technical/01-runtime-hardware-and-kiss.md) | 9 |
| Transport, realtime, frontend | `REQ-TECH-RPC` | [technical/02](technical/02-transport-realtime-and-frontend.md) | 11 (1 withdrawn) |
| Database, jobs, storage, retention | `REQ-TECH-DB` | [technical/03](technical/03-database-jobs-and-storage.md) | 10 |
| Auth, crypto, authorization, compliance | `REQ-TECH-SEC` | [technical/04](technical/04-auth-crypto-and-compliance.md) | 13 |
| Testing & quality gates | `REQ-TECH-QA` | [technical/05](technical/05-testing-quality-and-operations.md) | 10 |
| Operations & platform lifecycle | `REQ-TECH-OPS` | [technical/06](technical/06-operations-and-lifecycle.md) | 10 |
| **Total** | | | **172 IDs · 171 active** (136 `MUST`, 29 `SHOULD`, 6 `COULD`) |

---

## 2. Conventions

- **IDs are permanent.** A requirement ID is never renumbered or reused. Dropped requirements stay in place, marked ~~struck through~~ with a note `WITHDRAWN (reason, date)`.
- **Priorities (MoSCoW):**
  - `MUST`: required for v1.0. Release is blocked until its journey steps pass.
  - `SHOULD`: planned for v1.x. The design must not prevent it (schema and proto leave room for it).
  - `COULD`: optional. It may be built when a partner school needs it.
- **Keep it implementable.** Before adding or upgrading a requirement to `MUST`, ask: *would a 50-student school miss this in its first year?* If not, it is a `SHOULD` or `COULD`. Prefer a printed list, a runbook step or a CSV export over a new subsystem. Architectural trade-offs are recorded in [DECISIONS.md](../DECISIONS.md).
- **Acceptance criteria are testable.** Every requirement states observable behaviour (numbers, states, roles). Vague words like "fast" or "secure" must be turned into thresholds.
- **One requirement, one home.** Customer requirements describe outcomes in school language; technical requirements describe mechanisms. When both exist, the customer requirement links to the technical one, not the other way round.
- **Adding a requirement:** append it with the next free number in the right file, add it to the traceability matrix with at least one journey step, and update the count above. A requirement without a journey step is not done.

---

## 3. Definition of Done for a Requirement

1. Every journey step that references it has an automated Playwright spec tagged `@UJ-xx.Sy` / `@UJ-xx.Ez`.
2. The positive and negative (denied) paths for every affected persona are covered by the authorization matrix test (`REQ-TECH-QA-008`).
3. Go integration tests run against real PostgreSQL 18 (`testdb`), with no mocks (`REQ-TECH-QA-001`).
4. The UI renders at `320 px`, passes `axe-core`, and has `de-CH`, `fr-CH` and `en` strings.
5. If personal data is touched: a retention category is registered (`REQ-TECH-DB-008`), and it is decided whether the data belongs to the health tier (`REQ-TECH-SEC-013`).

---

## 4. Explicitly Out of Scope (v1)

Stating what Schulkern will **not** do is as important as listing what it does. These are deliberate non-goals. Schools use specialised tools for them, and Schulkern may integrate with them through exports:

| Not in Scope | Why / What to Use Instead |
| :--- | :--- |
| Staff payroll, HR files, time tracking, salary statements | Specialised Swiss payroll (Abacus, Bexio Payroll, Swissdec-certified tools). Schulkern exports staff meal deductions only (`REQ-CUST-OPS-014`). |
| Full timetable optimisation (lesson-by-lesson *Stundenplan* solver) | Schulkern models half-days, epochs and modules, which is what an epoch-based private school needs. Lesson-level timetabling for large secondary schools is a different product. |
| Learning management (assignments, quizzes, e-learning content) | Microsoft Teams / OneNote for OS students (`REQ-CUST-GOV-007`). Schulkern links to them and does not replace them. |
| Grade books with numeric averages for Gymnasium-level schools | Optional OS grades live inside learning reports (`REQ-CUST-ACAD-014`). There is no weighted grade calculation engine. |
| Open group chats, social feeds, likes, comments on announcements | Deliberately excluded to protect teachers and prevent escalation (see `REQ-CUST-COMM-003`). |
| Online card payments, TWINT, direct debit (LSV+/CH-DD) | QR-bill + bank reconciliation covers Swiss school billing without PCI scope. LSV+/CH-DD is being phased out by Swiss banks. eBill is a `COULD` (`REQ-CUST-FIN-018`). |
| Direct bank connectivity (EBICS) | Files (`camt.05x` in, `pain.001` out) are uploaded/downloaded by finance staff. This avoids storing bank credentials. |
| Library, inventory, facility management, cafeteria point-of-sale | Out of the core school-family workflow. |
| Native iOS/Android apps | The installable PWA covers all roles, including offline bus/evacuation modes. |
| SMS gateway | Avoids an external paid dependency. Emergency reach uses portal, Web Push and email plus the printable call list (`REQ-CUST-SAFE-007`). May be added as a `COULD` adapter later. |
| Cantonal public-school administration systems (e.g. LehrerOffice/Scolaris sync) | Private schools report to cantons through simple exports. A sync adapter may be added once a partner school needs it. |
| Multi-school federations with shared students | One tenant = one school. Running several schools on one installation is supported, but sharing data between them is not. |
