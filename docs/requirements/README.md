# Requirements

**Customer requirements** (`REQ-CUST-*`) say what the school needs. **Technical requirements** (`REQ-TECH-*`) say how the system must behave. Each one is traced to personas, journey steps and tests in the [traceability matrix](../user-journeys/00-TRACEABILITY-MATRIX.md). The reasons behind trade-offs are in [DECISIONS.md](../DECISIONS.md).

## Catalogue: 176 Requirements (141 MUST · 29 SHOULD · 6 COULD)

| Area | Prefix | File | # |
| :--- | :--- | :--- | ---: |
| Academics, half-days, epochs | `REQ-CUST-ACAD` | [customer/01](customer/01-core-academics-and-schedules.md) | 17 |
| Absences, meals, bus, care | `REQ-CUST-OPS` | [customer/02](customer/02-daily-operations-meals-bus-care.md) | 17 |
| Communication, conferences, calendar | `REQ-CUST-COMM` | [customer/03](customer/03-communication-and-calendar.md) | 16 |
| Tuition, QR-bills, accounting | `REQ-CUST-FIN` | [customer/04](customer/04-tuition-billing-and-accounting.md) | 18 |
| Governance, privacy, accounts, M365 | `REQ-CUST-GOV` | [customer/05](customer/05-governance-privacy-and-m365.md) | 21 |
| Admissions & lifecycle | `REQ-CUST-ADM` | [customer/06](customer/06-admissions-and-student-lifecycle.md) | 11 |
| Attendance, safety, emergencies | `REQ-CUST-SAFE` | [customer/07](customer/07-attendance-safety-and-emergencies.md) | 12 |
| Runtime, footprint, dependencies | `REQ-TECH-SYS` | [technical/01](technical/01-runtime-hardware-and-kiss.md) | 11 |
| Transport, realtime, frontend | `REQ-TECH-RPC` | [technical/02](technical/02-transport-realtime-and-frontend.md) | 10 |
| Database, jobs, storage | `REQ-TECH-DB` | [technical/03](technical/03-database-jobs-and-storage.md) | 9 |
| Auth, authorization, crypto, privacy | `REQ-TECH-SEC` | [technical/04](technical/04-auth-crypto-and-compliance.md) | 13 |
| Testing & quality | `REQ-TECH-QA` | [technical/05](technical/05-testing-quality-and-operations.md) | 11 |
| Operations | `REQ-TECH-OPS` | [technical/06](technical/06-operations-and-lifecycle.md) | 10 |

## Conventions

- **IDs are never reused.** A dropped requirement is deleted and its number stays unused, so gaps such as `REQ-TECH-RPC-003` are intentional.
- **Priority:** `MUST` = v1.0 blocker. `SHOULD` = v1.x; the design must leave room for it. `COULD` = only on a partner school's request.
- **The 50-student test:** a new `MUST` must be something a 50-student school would miss in its first year. Prefer a printout, a CLI command or a CSV export over a new subsystem.
- **Testable wording:** numbers, states and roles. No vague terms like "fast" or "secure".
- **Adding one:** append a row with the next number, add a journey step (happy path + one denial or edge case), add a matrix row, and update the counts here and in AGENTS.md §1.

## Definition of Done

1. Every journey step referencing the requirement has one tagged Playwright test.
2. Allow and deny paths per persona are in the authorization matrix test.
3. Go tests run against real PostgreSQL. No mocks.
4. The UI works at 320 px, passes `axe-core`, and has `de-CH`, `fr-CH`, `it-CH` and `en` strings.
5. Personal data has a retention category, and a decision on whether it belongs to the health tier.

## Out of Scope (v1)

| Not built | Instead |
| :--- | :--- |
| Multi-tenancy, school federations | One installation per school ([ADR-02](../DECISIONS.md)) |
| Payroll, HR, time tracking | Swiss payroll software. We export staff meals only. |
| Lesson-level timetable solver | Half-days, epochs and modules cover epoch-based schools |
| Learning platform (assignments, quizzes) | Microsoft Teams for OS students ([ADR-17](../DECISIONS.md)) |
| Numeric grade books with weighting | Optional OS grades inside learning reports |
| Group chats, feeds, likes | Deliberately excluded (`REQ-CUST-COMM-003`) |
| Card payments, TWINT, direct debit | QR-bill + bank reconciliation. eBill is a `COULD`. |
| Direct bank connection (EBICS) | camt/pain files uploaded by finance |
| Library, inventory, point of sale | Not core school–family workflow |
| Native mobile apps, SMS gateway | Installable PWA, email, Web Push, printed call lists |
| Built-in sync with every existing system | Adapter interfaces + CSV/iCal; one adapter package per named system on request (`REQ-TECH-SYS-011`) |
