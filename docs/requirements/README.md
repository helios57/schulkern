# Requirements

**Customer requirements** (`REQ-CUST-*`) say what the school needs; **technical requirements** (`REQ-TECH-*`) say how the system behaves. Each is traced to personas, journey steps and tests in the [traceability matrix](../user-journeys/00-TRACEABILITY-MATRIX.md); trade-offs are in [DECISIONS.md](../DECISIONS.md).

## Catalogue: 352 Requirements (322 MUST · 25 SHOULD · 5 COULD)

| Area | Prefix | File | # |
| :--- | :--- | :--- | ---: |
| Academics, half-days, epoch modules | `REQ-CUST-ACAD` | [customer/01](customer/01-core-academics-and-schedules.md) | 93 |
| Absences, meals, pickup, lists | `REQ-CUST-OPS` | [customer/02](customer/02-daily-operations-absences-lunch-pickup.md) | 17 |
| Communication, conferences, calendar | `REQ-CUST-COMM` | [customer/03](customer/03-communication-and-calendar.md) | 39 |
| Tuition, QR-bills, accounting | `REQ-CUST-FIN` | [customer/04](customer/04-tuition-billing-and-accounting.md) | 21 |
| Governance, privacy, accounts, people, settings, theme, M365 | `REQ-CUST-GOV` | [customer/05](customer/05-governance-privacy-and-m365.md) | 80 |
| Admissions & lifecycle | `REQ-CUST-ADM` | [customer/06](customer/06-admissions-and-student-lifecycle.md) | 11 |
| Attendance, safety, emergencies | `REQ-CUST-SAFE` | [customer/07](customer/07-attendance-safety-and-emergencies.md) | 16 |
| Runtime, footprint, dependencies | `REQ-TECH-SYS` | [technical/01](technical/01-runtime-hardware-and-kiss.md) | 11 |
| Transport, realtime, frontend | `REQ-TECH-RPC` | [technical/02](technical/02-transport-realtime-and-frontend.md) | 19 |
| Database, jobs, storage | `REQ-TECH-DB` | [technical/03](technical/03-database-jobs-and-storage.md) | 9 |
| Auth, authorization, crypto, privacy | `REQ-TECH-SEC` | [technical/04](technical/04-auth-crypto-and-compliance.md) | 14 |
| Testing & quality | `REQ-TECH-QA` | [technical/05](technical/05-testing-quality-and-operations.md) | 12 |
| Operations | `REQ-TECH-OPS` | [technical/06](technical/06-operations-and-lifecycle.md) | 10 |

Each customer file names the feature that owns each ID ([ADR-24](../DECISIONS.md)); unlisted IDs and all technical requirements belong to the core platform. File names such as `01-core-academics-…` predate the core/feature split; the "Features" line in each file is what counts.

## Conventions

- **IDs are never reused.** Dropped requirements are deleted; gaps such as `REQ-TECH-RPC-003` are intentional. The area `REQ-CUST-PAY` (`-001` to `-014`, file 08) and the journey `UJ-18` are dropped as a whole ([ADR-28](../DECISIONS.md)).
- **Priority:** `MUST` = needed when its feature ships (core `MUST`s for every release). `SHOULD` = v1.x; leave room in the design. `COULD` = built only when the school asks for it; in no phase of the plan.
- **The 50-student test:** a `MUST` is something a 50-student school would miss in its first year. Prefer a printout, a CLI command or a CSV export over a subsystem.
- **Rules warn, staff override** ([ADR-23](../DECISIONS.md)): write business rules as warnings; hard stops only for access, consent, integrity, and bank/authority formats, plus the decision of [ADR-27](../DECISIONS.md): a change by the student or a guardian to a plan the coach confirmed, and their enrolment after the enrolment window.
- **Sources:** `(head, 2026-12-18, #163)` is a decision or wish of the head of the partner school on that day, `(owner, …)` one of the owner; `#n` is `https://github.com/helios57/schulkern/issues/n`.
- **Testable wording:** numbers, states and roles; no "fast" or "secure".
- **Adding one:** next number, a journey step (happy path + denial or edge case), a matrix row, and the counts (AGENTS.md §8).
- **One clause, one check:** every clause of a requirement is asserted by a journey step; a clause no step can assert is reworded or removed. A customer `MUST` has at least one happy-path and one edge or denial step.

## Definition of Done

1. Every journey step referencing the requirement has one tagged Playwright test (UJ-12: Go integration test), green with only core + its feature enabled and with all features; the steps marked for the phone also at 390 px (`REQ-TECH-QA-003`).
2. Allow and deny paths per persona, and who may override which soft rule, are in the authorization matrix test.
3. Go tests run against real PostgreSQL, no mocks.
4. The UI works at 320 px, passes `axe-core` and has `de-CH`, `fr-CH`, `it-CH` and `en` strings.
5. Personal data has a retention category and a health-tier decision.
6. The users accepted it on the test instance; the acceptance is recorded in [PLAN.md](../PLAN.md) Status ([ADR-25](../DECISIONS.md)).

## Out of Scope (v1)

| Not built | Instead |
| :--- | :--- |
| Multi-tenancy, school federations | One installation per school ([ADR-02](../DECISIONS.md)) |
| Payroll: salaries, payslips, salary payments, salary certificates, declarations to the funds and the tax office | A payroll program outside Schulkern ([ADR-28](../DECISIONS.md)) |
| HR (recruiting, appraisals, staff absences and leave), time tracking | Outside Schulkern; staff meals are billed like any other meal |
| Lesson-level timetable solver | Half-days; module offerings that the school places in time windows ([ADR-27](../DECISIONS.md)) |
| Learning platform (assignments, quizzes) | Microsoft Teams for OS students ([ADR-17](../DECISIONS.md)) |
| Numeric grade books with weighting | Module completion with optional percentages (`REQ-CUST-ACAD-018`); optional OS grades inside learning reports |
| Group chats, feeds, likes | Deliberately excluded (`REQ-CUST-COMM-003`) |
| Card payments, TWINT, direct debit | QR-bill + bank reconciliation; eBill is a `COULD` |
| Direct bank connection (EBICS) | camt/pain files uploaded by finance |
| Library, inventory, point of sale | Not school–family workflow |
| Pupil and staff ID cards, folder labels | Built only if the school asks (owner, 2026-12-08); every screen prints through the print view (`REQ-TECH-RPC-013`) |
| Native mobile apps, SMS gateway | Installable PWA, email, Web Push, printed call lists |
| Built-in sync with every existing system | Adapters + CSV/iCal; one package per named system on request (`REQ-TECH-SYS-011`) |
