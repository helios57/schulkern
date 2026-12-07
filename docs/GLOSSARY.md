# Glossary — Swiss School, Legal & Technical Terms

English is the working language; Swiss terms stay where a translation would lose meaning. Code uses the English column, the UI the localised term.

## School Domain

| Term (de-CH) | English / Code Name | Meaning |
| :--- | :--- | :--- |
| *Abholberechtigte* | `authorized_pickup_persons` | People allowed to pick up a child (e.g. grandparents), maintained by custodial guardians. |
| *Abmeldung* | `absence` | A parent's notice that a child will not attend (half-day, day or range). |
| *Dispensationsgesuch* / *Urlaubsgesuch* | `leave_request` | Advance request for planned leave. Leadership decides each one individually; there is no quota ([ADR-22](DECISIONS.md)). |
| *Eigenmodul* / *Lernatelier* | `self_directed_module` | Student-proposed project module, approved and mentored by a teacher. |
| *Elternmitarbeit* | `volunteer_shift` | Parent volunteer work, often with yearly hour obligations. |
| *Elternrat* | parent council | Elected parent representatives. |
| *Epoche* | `epoch` | A teaching block of the school year (6 by default, typically 3–4 weeks) with elective modules. |
| *Modul* | `module` | Elective course in the catalog (code, title, grades, prerequisites). Not a software **feature** ([ADR-24](DECISIONS.md)); the `epochs` feature contains the modules. |
| *Angebot* | `module_offering` | A module offered in one epoch: half-day slots, room, teacher(s), minimum and maximum places. |
| *Förderplan* | `support_plan` | Individual special-needs support plan (sensitive data). |
| *Halbtag* | half-day | The scheduling unit: 10 per week (Mon–Fri, morning and afternoon); minimum 5 per student. |
| *Hort* | after-school care | Supervised care before/after lessons and in holidays, booked and billed separately. |
| *Kindergarten* (KG) | `school_level = 'KG'` | Pre-primary stage, 2 years (HarmoS 1–2, ages 4–6). |
| *Klassenlager* | camp | Multi-day class trip. |
| *KESB* | child protection authority | *Kindes- und Erwachsenenschutzbehörde*; may issue contact or pickup restrictions. |
| *Lernbegleitung* / Mentor | `mentor` | Teacher responsible for a student's learning path. |
| *Lernbericht* | learning report | Qualitative semester report (often instead of grades). |
| *Mittagstisch* | lunch service | School lunch with recurring subscriptions and cutoffs. |
| *Orientierungsschule* (OS) | `school_level = 'OS'` | Lower secondary, grades 7–9 (HarmoS 9–11). M365 integration starts here; so do student logins by default (role `STUDENT_OS`, the grade is a setting). |
| *Primarschule* | `school_level = 'PRIMARY'` | Primary school, grades 1–6 (HarmoS 3–8). |
| *Schnupperlehre* | trial apprenticeship | An OS student's trial days at a company. |
| *Schulbestätigung* | school confirmation | Official enrollment/attendance confirmation PDF. |
| *Schulleitung* | leadership | The people who decide (leave, overrides, admissions). In Schulkern this is the `SCHOOL_ADMIN` role, not a separate one. |
| *Schuljahreswechsel* | rollover | Transition to the next school year (promotion, graduation, roll-forward). |
| *Stellvertretung* | `staff_substitution` | Temporary replacement of an absent staff member, with time-bound access. |
| *Übertritt* | transition | Move from OS to upper secondary school or apprenticeship. |
| *Unfallmeldung* | `incident_report` | Accident report for insurance. |
| *Wiedereinschreibung* | re-enrollment | Families confirm continuation for the next school year. |

## Finance

| Term | Meaning |
| :--- | :--- |
| *QR-Rechnung* (QR-bill) | Swiss payment slip with a QR code, standardised by SIX (IG v2.4, ADR-14). |
| `QR-IBAN` / `QRR` | Special IBAN for QR references; 27-digit QR reference with mod-10 recursive check digit. CHF only in Schulkern. |
| `SCOR` | ISO 11649 creditor reference (`RF…`), used for EUR invoices. |
| Type S address | Structured address (street, building number, postal code, town, country) as required in the QR-bill. |
| `camt.053` / `camt.054` | ISO 20022 statement / notification XML for reconciliation (`.001.08`). |
| `pain.001` | ISO 20022 credit transfer file used for refunds (`.001.09`). |
| `AcctSvcrRef` | Bank-assigned unique reference per booking; used for idempotent imports. |
| *Rappen* | 1/100 CHF. All money is stored as integer Rappen; cash amounts round to 5 Rappen. |
| *Gutschrift* / *Storno* | Credit note / reversal; finalized invoices are never edited. |
| *Kulanz* | Goodwill waiver of a charge (e.g. a late-cancelled meal). |
| GeBüV | *Geschäftsbücherverordnung*: 10-year unalterable retention of business records (with Art. 958f OR). |
| Bexio / Abacus / Banana | Common Swiss accounting systems (ADR-16). |

## Privacy & Law

| Term | Meaning |
| :--- | :--- |
| nDSG / revDSG | Revised Swiss Federal Act on Data Protection (in force since 1 Sep 2023). Applies directly to private schools. |
| DSV | Data Protection Ordinance; Art. 4 (access logging) and Art. 15 (incident records), see ADR-08 and ADR-20. |
| Art. 5 lit. c nDSG | Defines sensitive personal data (health, among others). |
| Art. 12 nDSG | Register of processing activities. |
| Art. 24 nDSG | Data breach notification to the FDPIC (*EDÖB*). |
| Art. 25 / 28 nDSG | Right of access (30 days) / right to data portability. |
| Art. 32 nDSG | Claims for rectification, deletion, restriction. |
| Art. 16 ZGB | Capacity of judgement (*Urteilsfähigkeit*), which lets adolescents consent themselves. |
| Art. 275a ZGB | Information right of a parent without parental custody, granted on request. |
| EDÖB / FDPIC | Federal Data Protection and Information Commissioner. |
| LIV | Swiss food information ordinance (allergen declaration). |

## Technical

| Term | Meaning |
| :--- | :--- |
| Feature | A switchable part of Schulkern on top of the core (e.g. `epochs`, `meals`, `finance`), usable alone ([ADR-24](DECISIONS.md)). |
| Adapter | A small Go package connecting the core to an existing system (roster in, exports out, billing out). |
| Roster | People, classes and enrollments from the school's existing system (`students.csv`, `staff.csv`). Day-1 import and later syncs are the same code path. |
| Soft rule / override | A business rule that only warns; the owning staff role overrides it with a reason ([ADR-23](DECISIONS.md)). |
| School theme | Logo, brand hue, intensity, accent, corners and font, set by the admin for everyone ([ADR-26](DECISIONS.md)). |
| Personal appearance | Scheme, high contrast, text size and language, set by each user for themselves. |
| Test build | A green `main` build; the same binary that later runs in production ([ADR-25](DECISIONS.md)). |
| Test instance | The installation where test builds run with the synthetic demo school, a *Feedback* button and the screenshot gallery. |
| Owner | The person who commissions Schulkern, sets priorities and answers open questions (PLAN Status). |
| Tester | A school user bound to a demo persona on the test instance (`SCHULKERN_TESTERS`); accepts a phase by triggering the production deploy. |
| NgGoRPC v2 | First-party gRPC-over-WebSocket library (`wsgrpc/v2` + `nggorpc`). |
| `published_seq` | Commit-ordered event sequence stamped by the single-leader outbox relay. |
| `resilientStream` | Client stream that resumes from `lastSeenPubSeq` after reconnect. |
| `testdb` | PostgreSQL template-clone helper ported from `lernja`. |
| `clock.Clock` | Injected time source; all time-dependent logic uses it. |
| Step-up | Fresh second-factor check required before sensitive actions. |
| Paired device | A shared tablet (kitchen, care, bus) with a long-lived, view-limited session created by an admin (ADR-18). |
| DFAC / SEJ (FR) | Fribourg education directorate and its compulsory-schooling office; they authorize and supervise private schools (ADR-22). |
