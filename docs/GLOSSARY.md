# Glossary — Swiss School, Legal & Technical Terms

The specifications use English as the working language but keep established Swiss terms where a translation would lose meaning. Code identifiers use the **English** column; UI strings use the localised term.

## School Domain

| Term (de-CH) | English / Code Name | Meaning |
| :--- | :--- | :--- |
| *Abholberechtigte* | `authorized_pickup_persons` | People allowed to pick up a child (e.g. grandparents), maintained by custodial guardians. |
| *Abmeldung* | `absence` | A parent's notice that a child will not attend (half-day, day or range). |
| *Dispensationsgesuch* / *Urlaubsgesuch* | `leave_request` | Advance request for planned leave. The school leadership decides each one individually ([ADR-22](DECISIONS.md)). |
| *Eigenmodul* / *Lernatelier* | `self_directed_module` | Student-proposed project module, approved and mentored by a teacher. |
| *Elternmitarbeit* | `volunteer_shift` / `volunteer_obligation` | Parent volunteer work common in Swiss *Freie Schulen*, often with yearly hour obligations. |
| *Elternrat* | parent council | Elected parent representatives. |
| *Epoche* | `epoch` | One of 6 teaching blocks per school year (typically 3–4 weeks) with elective modules. |
| *Modul* | `module` | An elective course within an epoch (catalog, wishes, allocation). Not to be confused with a software **feature** ([ADR-24](DECISIONS.md)), e.g. the `epochs` feature that contains modules. |
| *Ferienbetreuung* | holiday care | Childcare during school holidays. |
| *Förderplan* | `support_plan` | Individual special-needs support plan (sensitive data). |
| *Halbtag* | half-day | The scheduling unit: 10 per week (Mon–Fri, morning and afternoon); minimum 5 per student. |
| *Hort* / *Randzeiten* | after-school care | Supervised care before/after lessons, booked and billed separately. |
| *Jokertag* / *congé joker* | — | Cantonal free half-days in public schools (Fribourg: 4 per year). Not used by the partner school, so not modelled ([ADR-22](DECISIONS.md)). |
| *Kindergarten* (KG) | `school_level = 'KG'` | Pre-primary stage, 2 years (HarmoS 1–2, ages 4–6). |
| *Klassenlager* | camp | Multi-day class trip. |
| *KESB* | child protection authority | *Kindes- und Erwachsenenschutzbehörde*; may issue contact or pickup restrictions. |
| *Lernbegleitung* / Mentor | `mentor` | Teacher responsible for a student's learning path. |
| *Lernbericht* | learning report | Qualitative semester report (often instead of grades). |
| *Mittagstisch* | lunch service | School lunch with recurring subscriptions and cutoffs. |
| *Orientierungsschule* (OS) | `school_level = 'OS'` | Lower secondary, grades 7–9 (HarmoS 9–11). M365 integration starts here. |
| *Primarschule* | `school_level = 'PRIMARY'` | Primary school, grades 1–6 (HarmoS 3–8). |
| *Schnuppertag* | trial day | A prospective student's trial day at the school. |
| *Schnupperlehre* | trial apprenticeship | An OS student's trial days at a company before choosing an apprenticeship. |
| *Schulbestätigung* | school confirmation | Official enrollment/attendance confirmation PDF. |
| *Schuljahreswechsel* | rollover | Transition to the next school year (promotion, graduation, roll-forward). |
| *Sekretariat* | `SECRETARY` | Front office. |
| *Standortgespräch* | progress conference | Parent-teacher conference about the child's development. |
| *Stellvertretung* | `staff_substitution` | Temporary replacement of an absent staff member, with time-bound access. |
| *Übertritt* | transition | Move from OS to upper secondary school or apprenticeship. |
| *Unfallmeldung* | `incident_report` | Accident report for insurance. |
| *Wechselmodell* | shared custody | Child alternates between two households on fixed weekdays. |
| *Wiedereinschreibung* | re-enrollment | Families confirm continuation for the next school year. |

## Finance

| Term | Meaning |
| :--- | :--- |
| *QR-Rechnung* (QR-bill) | Swiss payment slip with a QR code, standardised by SIX (Implementation Guidelines v2.4, valid from 14 Nov 2026). |
| `QR-IBAN` / `QRR` | Special IBAN for QR references; 27-digit QR reference with mod-10 recursive check digit. CHF only in Schulkern. |
| `SCOR` | ISO 11649 creditor reference (`RF…`), used for EUR invoices. |
| Type S address | Structured address (street, building number, postal code, town, country) as required in the QR-bill. |
| `camt.053` / `camt.054` | ISO 20022 bank statement / notification XML used for reconciliation (Swiss Payment Standards version `.001.08`). |
| `pain.001` | ISO 20022 credit transfer file used for refunds (`.001.09`). |
| `AcctSvcrRef` | Bank-assigned unique reference per booking; used for idempotent imports. |
| *Rappen* | 1/100 CHF. All money is stored as integer Rappen; cash amounts round to 5 Rappen. |
| *Gutschrift* / *Storno* | Credit note / reversal; finalized invoices are never edited. |
| *Kulanz* | Goodwill waiver of a charge (e.g. a late-cancelled meal). |
| *Mahnwesen* / *Betreibung* | Dunning / Swiss debt collection procedure. |
| *Kaution* | Refundable deposit. |
| *Treuhand* | Fiduciary / external accountant. |
| GeBüV | *Geschäftsbücherverordnung*: 10-year unalterable retention of business records (with Art. 958f OR). |
| Bexio / Abacus / Banana | Common Swiss accounting systems targeted by exporters. |

## Privacy & Law

| Term | Meaning |
| :--- | :--- |
| nDSG / revDSG | Revised Swiss Federal Act on Data Protection (in force since 1 Sep 2023). Applies directly to private schools. |
| DSV | Data Protection Ordinance. **Art. 4 DSV**: private persons must log accesses only for large-scale sensitive processing; logs are kept ≥ 1 year, separately from the processing system. Schulkern logs health-data access as good practice (ADR-08). |
| Art. 5 lit. c nDSG | Defines sensitive personal data (health, among others). |
| Art. 12 nDSG | Register of processing activities. |
| Art. 19 nDSG | Duty to inform (privacy notice). |
| Art. 24 nDSG | Data breach notification to the FDPIC (*EDÖB*). |
| Art. 25 / 28 nDSG | Right of access (30 days) / right to data portability. |
| Art. 32 nDSG | Claims for rectification, deletion, restriction. |
| Art. 16 ZGB | Capacity of judgement (*Urteilsfähigkeit*), which lets adolescents consent themselves. |
| Art. 275a ZGB | Information right of a parent without parental custody, granted on request. |
| EDÖB / FDPIC | Federal Data Protection and Information Commissioner. |
| LIV | Swiss food information ordinance (allergen declaration). |
| eCH-0059 | Swiss accessibility standard (aligned with WCAG). |

## Technical

| Term | Meaning |
| :--- | :--- |
| Feature | A switchable part of Schulkern on top of the core (e.g. `epochs`, `meals`, `finance`), usable alone ([ADR-24](DECISIONS.md)). |
| Adapter | A small Go package connecting the core to an existing system (roster in, exports out, billing out). |
| Test build | A `main` build auto-deployed with synthetic data for users to review and give feedback ([ADR-25](DECISIONS.md)). |
| NgGoRPC v2 | First-party gRPC-over-WebSocket library (`wsgrpc/v2` + `nggorpc`). |
| `published_seq` | Commit-ordered event sequence stamped by the single-leader outbox relay. |
| `resilientStream` | Client stream that resumes from `lastSeenPubSeq` after reconnect. |
| `testdb` | `lernja`-ported PostgreSQL template-clone helper for zero-mock tests. |
| `clock.Clock` | Injected time source; all time-dependent logic uses it. |
| Step-up | Fresh second-factor check required before sensitive actions. |
| Paired device | A shared tablet (kitchen, care, bus) with a long-lived, view-limited session created by an admin (ADR-18). |
| DFAC / SEJ (FR) | Fribourg directorate for education and culture, and its compulsory-schooling office. They authorize and supervise private schools (authorization renewed every 4 years). |
