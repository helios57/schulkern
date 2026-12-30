# Implementation Plan

What the step gate reads (Status, §4 *Needs*, §7), the order of the work and what is open. The scope, acceptance criteria, tests and definition of done of a slice are its story issue, and the [board](https://github.com/users/helios57/projects/2) is the order ([AGENTS §10](../AGENTS.md) *Board*). How agents work is in [AGENTS §6 and §10](../AGENTS.md).

## Status

Updated in every push ([AGENTS §9](../AGENTS.md) *Docs first*).

| | |
| :--- | :--- |
| **Phase** | Phase 0 is accepted and released as `v0.1.9`. Phases 1, 2 and 5 are built, except the open slices of 1D; the rest is under way in the milestones below. The open slices of 1D wait until the owner releases them (owner, 2026-12-09). Of Phase 3, 3A is built. A school year in preparation cannot be released before 11A.2d, and a family without an account is not told of a survey before 1D.4 |
| **Milestone** | 1D, 6B, 6C, 7A, 7B, 8A, 9B, 11A |
| **Accepted build** | `v0.1.9` (`914af62`, milestone 0) |
| **Finished slices** | K1–K10, 1A.1–1A.10, 1B.1–1B.3, 1C.1–1C.6, 1D.1, 1D.8, 1D.15–1D.25, 2A.1–2A.12, 2B.1–2B.9, 2C.1–2C.5, 2C.9, 2C.10, 2D.1–2D.13, 2D.15–2D.27, 2E.1–2E.5, 2E.5a, 2E.6–2E.11, 2F.1–2F.9, 2F.9a, 2F.9b, 2F.9c, 2F.9d, 2F.9e, 2F.9f, 2F.9g, 2F.9h, 2F.9i, 2F.10–2F.37, 2G.1–2G.7, 2H.1–2H.3, 3A.1–3A.7, 5A.1–5A.4, 5B.1–5B.3, 5C.1–5C.4, 6A.1–6A.4, 6B.2–6B.9, 6C.0–6C.2, 7A.1–7A.3, 7A.15, 7B.1–7B.10, 8A.1–8A.8, 8A.10, 9B.2, 9B.5–9B.9, 9B.12–9B.22, 9B.24, 9B.25, 9B.30, 9B.40–9B.52, 11A.2a, 11A.2b, 11A.2c |
| **Steps green** | 664 of 704 in phases 0–2, 18 of phase 3, 52 of phase 5, 72 of phase 6, 50 of phase 7, 36 of phase 8, 237 of phase 9 and 18 of phase 11: the steps of the slices under *Finished slices*, as `ci/steps.mjs check` counts them |
| **Last green commit** | `ce57ae9d4` (`main`), full gates green in CI |
| **Build on the test instance** | the newest green `main` image: the hosting project rolls the demo and test instance forward by itself ([CLAUDE.md](../CLAUDE.md) rule 13) |
| **Open feedback** | none |

**Open questions** are the [`frage` issues](https://github.com/helios57/schulkern/issues?q=is%3Aissue+is%3Aopen+label%3Afrage) ([AGENTS §9](../AGENTS.md) *Open questions*). Decisions are dated facts in the [ADRs](DECISIONS.md) and the requirement rows; the questions and answers as they came in are in [CHANGELOG.md](../CHANGELOG.md).

Phases 0–2 hold 704 steps (34 · 164 · 506) in 168 slices, Phase 3 holds 70 in 25 slices and phases 4–11 hold 623 in 128 slices; 4 steps are in no phase. `node ci/steps.mjs write` counts them from the table of §7, and the step gate compares them.

## 1. How a Slice Is Cut

- **Vertical and just in time:** migration → Go → proto → Angular (four locales) → tagged tests, in one commit; a piece is built or ported in the slice that first needs it. Happy path first, then edge cases.
- **Step placement:** the slices that make a use case work come first in their milestone; special rules and rare edge steps sit in its last slices. A step sits in a slice whose *Needs* (with itself) reach every slice that builds a screen, table, RPC or PDF it asserts: preferably the builder of the last of them; otherwise an existing slice of the milestone that already reaches them all; only if none has room, a tests-only slice that needs them all. Slice IDs are never reused, and a moved slice keeps its ID: 1D.9, 1D.10, 2A.13, 2B.10 and 2C.6–2C.8 are retired.
- **Tests first:** the tagged tests are written from the *Expected* text of the step and fail before the slice is built. No test is skipped, retried or loosened to get green.
- **Too large for one run:** the agent stops after the happy-path steps and reports, and the orchestrator splits the slice.
- **Milestone end:** full suite green, security review done, a GitHub release with the journey videos and the making-of, Status and [STAND.md](STAND.md) updated, the owner told what to try.

## 1a. Shared Lists and New Areas

- **Shared lists:** the authorization rules and matrix rows, the audit actions, the service wiring (`app.go`), the server texts (`i18n/catalog.go`, and the list `sources` in `i18n/i18n.go` for a new file), `app.css`, the shell navigation, `keys.ts` and the seed are lists every slice appends to; a conflict there is resolved by keeping both lines. Generated code, `e2e/fixtures/seed.json`, `e2e/steps.tsv` and the counts are regenerated, never merged by hand.
- **New areas get their own files:** a new RPC group gets its own service in its own proto file, its own package, frontend folder, dictionary, stylesheet and seed file; existing services are not moved (`buf breaking`).

## 1b. Bundles

Related issues are built together ([WORKFLOW §1](WORKFLOW.md)). The rows stand in the planned order of each lane (a lane groups by area; one agent works at a time), the wishes of the head of the partner school before the other slices; the [board](https://github.com/users/helios57/projects/2) decides where it differs. A bundle leaves the table when it is on `main`.

**First, one after the other** (owner, 2026-12-28, [AGENTS §9](../AGENTS.md) *Not released yet*), before every bundle below:

1. **Clear away** (#582): functions, settings, special cases, tables, calls, pages, texts and tests nobody needs; last the documents, which become one compact specification.
2. **Plan anew:** the bundles below, the blueprints and the order, on what is left; the target of the refactoring with measured numbers. One of them is what a usual change costs: the files, layers and texts a new field, a new setting, a new list and a new notice have to touch, and how few it is afterwards ([AGENTS §9](../AGENTS.md)). The data model is reviewed as a whole, table by table, before it is changed. The target (owner, 2026-12-29: «Maximal optimiert und aufgeräumt nicht am wenigsten Tabellen. Und es muss erweiterbar sein da noch Änderungen kommen») is a clear model, not the fewest tables: each fact in one place, one pattern for the same kind of thing (settings, periods, decisions, who and when), rules as constraints of the database, indexes and statements judged by measured calls, and the next bundles below tried on paper: each must fit with a new row, column or table, without rebuilding what is there. Nothing is built ahead for it (AGENTS §7.7).
3. **Refactor and optimize:** it begins with merging all migrations into one schema (owner, 2026-12-30). Then a limit for the length and the branches of a function with a list that only gets shorter, the oldest parts (#576), the data model and the example data, the calls and the tests. It may break on purpose; the behaviour the journeys assert stays.

| Lane | Bundle | Issues | What they share |
| :---: | :--- | :--- | :--- |
| A | Offerings of the care team, any number of people, the graphic staff plan | #567, #569, #570 | rights that follow the offering, and the staff plan |
| A | Leading a level | #568 | an assignment like the coach's, in three steps, the sensitive data as a step of their own after the family can be shown as informed ([ADR-30](DECISIONS.md)), with the own roles #438 and #439 |
| A | Pickup and missing | #306, #309, #370, #372, #313, #289 | who may fetch a child, and what follows when one is missing |
| A | The afternoon care in daily use | #279, #282, #286, #293, #367, #369 | who fetches a child, and urgent alarms |
| A | Accidents, medication, outings, closure | #312, #315, #317, #318, #373 | an incident, who is told and what is logged |
| B | Support plans | #255 | the document store |
| B | Family changes | #249, #259, #263, #266, #270, #276, #280, #573 | who belongs to a child, what ends, what is handed out and deleted |
| B | Checks and pass kinds, lists of the office | #203, #204, #206, #196, #202 | rounds over a class and lists after the list builder |
| B | Data of the team for a payroll program | #575 | a personnel number that never changes, and the file *Adressen des Teams* ([ADR-28](DECISIONS.md)); its requirement is written with the slice |
| B | Admission | #301, #305, #308, #311, #314, #316, #292 | the application of a child, and who stays |
| B | Release, volunteer shifts | #200, #201, #284, #300, #303, #291 | accounts, full import and operations |
| C | Special days, step 2 | #562, #577 | the line in the year report, the copy into the next year, coaching appointments in the calendars |
| C | Letters | #197, #198, #199 with #296, on the letters of 9B.49 and the communes of 9B.50 | one way for every letter, to families and communes |
| C | The next school year | #416 to #421, #525 (epochs) with #420 | a school year in preparation |
| C | Own roles | #438, #439 | `authz` and the settings of the roles; never beside another bundle that touches every package |
| C | Tuition | #522 with #327 and #328, then #591, then #343 | one calculation of the amounts, on which the payments entered by hand, the open amounts and the end of the booking year build |
| C | School bus | #595 | the trips a family registers for, and who drives whom on a day |
| C | Confirmations for the tax return | #593, after #591 and #595 | the payments of a year per child and payer |
| C | Invoices and payments | #326, #329 to #338 | the invoice run and the bank files |
| C | Financial reports and year end | #339 to #342, #344 | closed periods |

The QR-bill, the bank files and automatic dunning levels are put off (head of the partner school, 2026-12-30, #591). The requirements of #591, #593 and #595 are written with their bundles.

## 2. Phases

The order is the owner's ([ADR-24](DECISIONS.md)): `epochs` first, then finance and meals (owner, 2026-12-08: the partner school wants to drop its old databases and licences soon), then the others. There is no Phase 4: payroll is not part of Schulkern ([ADR-28](DECISIONS.md)). Phases 3–11 depend only on the core. Their requirements follow from the steps of §7 and the [matrix](user-journeys/00-TRACEABILITY-MATRIX.md).

| Phase | Delivers | Exit, beside all its steps green |
| :---: | :--- | :--- |
| 0 | Walking skeleton, sessions, staff second factor, feature registry, design tokens, image and manifests, backup, CI, test instance, feedback, journey videos | accepted (`v0.1.9`) |
| 1 | Minimal core: people, classes and coaches, roster upload, invitations, notifications, settings, audit trail, sign-in methods, account, appearance; 1D: chores, passes, checks, letters, levels, API | the authorization matrix covers every core RPC; security review of the letters (merge fields, recipients, the info-only choice), of the check entries and of the further sign-in addresses and linked accounts; phase review |
| **2** | **`epochs` → first test version** | the steps of Phase 1 still green in `core-only`; security review of authoring, decisions and on-behalf actions, completions, statistics and PDFs, and the anonymity of the surveys; code and security review of the phase diff; the owner walks a full epoch cycle on the test instance and approves the build for the school ([ADR-25](DECISIONS.md)), which imports its real roster and its module catalog |
| 3 | `finance`: split contracts, deposits, variable charges from `billable_lines`, credit notes, QR-bill, camt reconciliation, Banana CSV, dunning, archive, the childcare certificate. `meals`: subscriptions, single-day changes, cutoff, credits only as *Kulanz*, staff and guest meals, kitchen view | `meals` passes alone, also without `finance`, and `finance` alone. 3A: security review of the paired tablet and of the frames the kitchen gets (no health details, address, reason or amount). 3B: the QR-bills validate against the SIX samples, a camt file reconciles idempotently, the `pain.001` file passes the Swiss schema; security review of the invoice PDFs and their URLs, the immutable documents, the refund with step-up and the emails without amounts. 3C: security review of the income declaration, the tax assessment, the certificate and the import that tells nobody; review of the phase diff |
| 5 | School theme, `schedules`, passkeys, account self-service, exit of staff | a schedule change runs end to end, alone and together with `epochs` |
| 6 | `health`, `learning`, `absences`, pickup, substitutions, printouts | one absence updates every enabled feature in one transaction, and `absences` passes alone |
| 7 | `safety`: check-in, missing children, escalation, pickups, emergency broadcasts with acknowledgements; who is there: staff plan, attendance list, visits, assembly point, lunch lists (`core/onsite` holds the one answer) | an unreported absence raises the alert live and escalates |
| 8 | `comm`: announcements, messages with a quiet time, conferences, the child calendar, consents, volunteer shifts | messages are held and released on time; two parents racing for one conference slot get one booking |
| 9 | `admissions`, family changes, withdrawal, lists of the children, `logins`, `weekplans`, dates, letters | an inquiry becomes an enrolled student without re-typing |
| 10 | Privacy rights, retention, `m365` ([ADR-17](DECISIONS.md)) from the grade the school sets (`REQ-CUST-GOV-024`; its journey step in `UJ-06` is written with this phase) | a data export contains every enabled feature's data; expired data is deleted on the simulated date |
| 11 | Full import, the next school year in preparation and its release, pupil lists, incident response, maintenance notice, remaining operator commands and alerts → **v1.0** | the benchmark on `1 vCPU / 1 GB` meets the budgets of [OVERVIEW](architecture/OVERVIEW.md) |

`COULD` items (`COMM-016` / `UJ-04.E7`, `FIN-017` / `UJ-05.S10`, `FIN-018` / `UJ-05.E9`, `GOV-019` / `UJ-10.E6`) are in no phase and built only when the school asks. Every other step is in exactly one phase.

**Meals without absences:** `meals` never calls `absences`. A family cancels a meal in `meals` itself (`UJ-03.S11`); `absences` emits the core fact `StudentAbsenceChanged`, and `meals` registers a handler that cancels the meals of those days in the same transaction ([ADR-24](DECISIONS.md)).

**Open from phase 0, not yet in a slice:** pruning published events older than 7 days ([REALTIME §2](architecture/REALTIME-AND-TRANSPORT.md)); it is planned with the retention jobs.

## 3. Waits for the Owner

OAuth registrations with real providers: the owner registers Schulkern with Microsoft and Google for the demo instance (2026-12-12); the tests use local `httptest` providers. Mail of the demo goes through the hosting side's SMTP relay.

## 4. Slices and Their Needs

A slice without an issue is built. The *Needs* have no cycle, and a step names a drawn board only when its own slice or one it needs builds the page ([design/README §6](../design/README.md)); its new pages are drawn before a slice starts (done for phases 3–11; open are the new pages of `UJ-19` in 1D, whose steps are Go tests until then). `ci/steps.mjs` checks the graph and the boards.

**Phase 0: walking skeleton**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **K1** Scaffold, harness, gates, CI | — | — |
| **K2** Login chain | — | K1 |
| **K3** Transport and identity | — | K2 |
| **K4** Live chain with feedback | — | K3 |
| **K5** Staff MFA | — | K3 |
| **K6** Init and boot checks | — | K5 |
| **K7** Feature registry | — | K3 |
| **K8** Image, manifests, backup | — | K6, K7 |
| **K9** Upgrade and rollback | — | K8 |
| **K10** Test instance and demo | — | K8 |

**Milestone 1A: People, roster, invitations, coaches, notifications**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **1A.1** People and dashboard | — | K10 |
| **1A.2** Data, guardians, locks | — | 1A.1 |
| **1A.3** Rights take effect live | — | 1A.2 |
| **1A.4** Roster import | — | 1A.1 |
| **1A.5** Import is repeatable and core runs alone | — | 1A.4 |
| **1A.6** Invitation accepted | — | 1A.1 |
| **1A.7** Invitations | — | 1A.6 |
| **1A.8** Classes and coaches | — | 1A.1 |
| **1A.9** Notification list | — | 1A.8 |
| **1A.10** Contact and statistics data | — | 1A.2, 1A.4 |

**Milestone 1B: Settings and Audit Trail**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **1B.1** School settings | — | 1A.1 |
| **1B.2** Time windows, sites, rooms, subjects | — | 1B.1 |
| **1B.3** Audit trail | — | 1A.2 |

**Milestone 1C: Sign-In Methods, Account, Appearance**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **1C.1** Password | — | K5, 1A.6 |
| **1C.2** Languages and appearance | — | K3 |
| **1C.3** Account security | — | K5, 1A.3 |
| **1C.4** Google and Microsoft | — | 1C.1 |
| **1C.5** The width of the menu | [#504](https://github.com/helios57/schulkern/issues/504) | 1C.2 |
| **1C.6** A calendar at every date field | [#521](https://github.com/helios57/schulkern/issues/521) | 1C.2, 9B.14 |

**Milestone 1D: Chores, passes, checks, letters, levels, classes, API** ([#211](https://github.com/helios57/schulkern/issues/211))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **1D.6** Class list printout | [#196](https://github.com/helios57/schulkern/issues/196) | 1A.10, 1D.16 |
| **1D.1** Chore lists | — | 1A.8, 1A.9, 1B.1 |
| **1D.2** Transport pass lists | [#202](https://github.com/helios57/schulkern/issues/202) | 1B.2, 1A.9, 1D.1 |
| **1D.3** School doctor and dentist checks | [#203](https://github.com/helios57/schulkern/issues/203) | 1A.1, 1A.2, 1A.4, 1A.7, 1A.8, 1A.9, 1D.1, 1B.3 |
| **1D.4** Serial letters: write, preview, send | [#197](https://github.com/helios57/schulkern/issues/197) | 1A.7, 1A.9, 1A.10, 1B.2 |
| **1D.5** Serial letters: print and other audiences | [#198](https://github.com/helios57/schulkern/issues/198) | 1D.4, 1D.1 |
| **1D.7** Rounds: kinds, moving, class changes | [#204](https://github.com/helios57/schulkern/issues/204) | 1D.3 |
| **1D.8** Chore weeks, overlaps, removal and limits | [#205](https://github.com/helios57/schulkern/issues/205), [#520](https://github.com/helios57/schulkern/issues/520) | 1D.1 |
| **1D.11** Letter filters, bounces, households without an address | [#199](https://github.com/helios57/schulkern/issues/199) | 1D.4, 1D.5 |
| **1D.12** Pass kinds: archive and one per kind | [#206](https://github.com/helios57/schulkern/issues/206) | 1D.2 |
| **1D.13** Further sign-in addresses | [#200](https://github.com/helios57/schulkern/issues/200) | 1C.1, 1C.3 |
| **1D.14** Linked provider accounts | [#201](https://github.com/helios57/schulkern/issues/201) | 1C.4, 1D.13 |
| **1D.15** Every teacher reads the chore lists | [#6](https://github.com/helios57/schulkern/issues/6) | 1D.1 |
| **1D.16** The school's levels and grade labels | [#7](https://github.com/helios57/schulkern/issues/7) | 1B.2, 1A.4, 1A.8, 1C.2 |
| **1D.17** Classes in the settings | [#8](https://github.com/helios57/schulkern/issues/8) | 1D.16, 1A.5, 1A.9 |
| **1D.18** Archived class in the roster import | [#43](https://github.com/helios57/schulkern/issues/43) | 1D.17 |
| **1D.19** Next school year while the current one runs | [#62](https://github.com/helios57/schulkern/issues/62) | 1B.1 |
| **1D.20** API keys and JSON API | [#98](https://github.com/helios57/schulkern/issues/98) | 1C.3, 1B.1, 1B.3, 1A.1, 1A.9 |
| **1D.21** API documentation | [#99](https://github.com/helios57/schulkern/issues/99) | 1D.20 |
| **1D.22** MCP server | [#100](https://github.com/helios57/schulkern/issues/100) | 1D.21 |
| **1D.23** Imports and dry run through the API and MCP | [#101](https://github.com/helios57/schulkern/issues/101) | 1D.22, 1A.4 |
| **1D.24** The settings answer at their button, a new *Art* at the bottom, date dots | [#359](https://github.com/helios57/schulkern/issues/359) | 1B.1, 1B.2, 1D.16 |
| **1D.25** Two admins on one settings card: classes, sites | [#364](https://github.com/helios57/schulkern/issues/364) | 1D.24 |

**Milestone 2A: Epochs, Modules, Offerings**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2A.1** Epochs and bands | — | 1B.2 |
| **2A.2** Create and list modules | — | 1B.2 |
| **2A.4** Offer and release | — | 2A.1, 2A.2 |
| **2A.5** Offering variants | — | 2A.4 |
| **2A.6** Copy, cancel, texts, ownership | — | 2A.4, 2A.5 |
| **2A.7** Office catalog | — | 2A.6 |
| **2A.3** Module rules | — | 2A.2 |
| **2A.8** Things in use, booked rooms | — | 2A.6, 2A.7 |
| **2A.11** Subject colours | — | 2A.8, 1B.2 |
| **2A.12** Own start and end time | — | 2A.5, 2A.6, 2A.8 |
| **2A.9** Delete and archive modules | — | 2A.6 |
| **2A.10** Week programme | — | 2A.6 |

**Milestone 2B: Plan and Enrol**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2B.1** Week planner | — | 2A.5, 2A.11 |
| **2B.2** Search list | — | 2B.1, 2A.8 |
| **2B.3** Offering page, remove | — | 2B.1, 2B.2, 2A.10 |
| **2B.4** Warnings wait for a decision | — | 2B.3, 2A.3, 2A.8 |
| **2B.5** Places and the draw | — | 2B.4, 1A.9 |
| **2B.6** Overview, waitlist, over the maximum | — | 2B.5 |
| **2B.7** Submit; guardians; privacy | — | 2B.4, 2B.6 |
| **2B.8** Trial participation | — | 2B.5 |
| **2B.9** Own-time offerings in the plan | — | 2B.4, 2A.12 |

**Milestone 2C: Coach and Teacher Decide**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2C.1** Coachees' plans | — | 2B.7, 2A.3 |
| **2C.2** Decide pending enrolments | — | 2B.4, 2B.5, 2C.1 |
| **2C.4** My week | — | 2C.1, 2C.2, 2A.8 |
| **2C.3** On behalf | — | 2C.2, 1B.3 |
| **2C.5** Who is missing | — | 2C.1 |
| **2C.9** Decisions seen by the teacher | — | 2C.2, 2B.8 |
| **2C.10** Decisions and coach actions seen in the week | — | 2C.3, 2C.4 |

**Milestone 2D: Self modules, changes, week plans, time grids, levels, deputies, year planning**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2D.1** Self modules | — | 2C.1, 2C.2, 2C.4 |
| **2D.2** Change a released offering | — | 2C.2, 1B.3 |
| **2D.3** Cancel | — | 2B.6, 2C.2, 2C.4 |
| **2D.4** Removal after the window, a place over the maximum | [#11](https://github.com/helios57/schulkern/issues/11) | 2C.2, 2C.4, 2D.3 |
| **2D.5** Several students at once | [#12](https://github.com/helios57/schulkern/issues/12) | 2C.3, 2D.4, 2D.10, 2D.13 |
| **2D.6** Confirmed plan is binding | — | 2C.1, 2D.1 |
| **2D.7** Follow-ups of 2C and 2D | — | 2D.6 |
| **2D.8** Follow-ups of 2D.1, 2D.2 and 2D.7 | — | 2D.7 |
| **2D.9** Week plans for coaches and teachers | [#4](https://github.com/helios57/schulkern/issues/4) | 2D.8, 2C.1, 2C.2 |
| **2D.12** Every teacher reads every student's school data | [#5](https://github.com/helios57/schulkern/issues/5) | 2D.9, 2B.6, 2C.2, 2D.3 |
| **2D.10** Time grids per site and level | [#9](https://github.com/helios57/schulkern/issues/9) | 2D.9, 1B.2, 2A.12, 1D.16 |
| **2D.15** A child's level by hand | [#25](https://github.com/helios57/schulkern/issues/25) | 2D.10, 1D.16 |
| **2D.13** Another level for one student | [#24](https://github.com/helios57/schulkern/issues/24) | 2D.10, 2D.9 |
| **2D.11** Kinds per grid and their colours | [#10](https://github.com/helios57/schulkern/issues/10) | 2D.10, 2A.11 |
| **2D.16** Every teacher reads a student's person page | [#28](https://github.com/helios57/schulkern/issues/28) | 2D.9, 2D.12, 1A.10 |
| **2D.17** Another level's offerings by grade | [#89](https://github.com/helios57/schulkern/issues/89) | 2D.13 |
| **2D.18** Another level for several students at once | [#90](https://github.com/helios57/schulkern/issues/90) | 2D.17, 1A.8 |
| **2D.19** A deputy for a coach | [#91](https://github.com/helios57/schulkern/issues/91) | 2D.9, 1A.8, 2D.13, 2D.15 |
| **2D.20** Class teacher and offering's teacher enrol several | [#92](https://github.com/helios57/schulkern/issues/92) | 2D.5, 2D.12 |
| **2D.21** Enrol in every epoch of the year | [#93](https://github.com/helios57/schulkern/issues/93) | 2D.6, 2B.5 |
| **2D.22** Offering series: dropped ([#581](https://github.com/helios57/schulkern/issues/581)) | — | 2D.21 |
| **2D.23** Whole-year series: dropped ([#581](https://github.com/helios57/schulkern/issues/581)) | — | 2D.22, 2D.6 |
| **2D.24** Whole-year series: one draw and a later epoch: dropped ([#581](https://github.com/helios57/schulkern/issues/581)) | — | 2D.23, 2B.5 |
| **2D.25** Workload targets per level and per student | [#97](https://github.com/helios57/schulkern/issues/97) | 2C.1, 1D.16, 2D.15 |
| **2D.26** Epochs of the next school year | [#74](https://github.com/helios57/schulkern/issues/74) | 2A.1, 1D.19 |
| **2D.27** A coach enters her own deputy, for all or single coachees | [#519](https://github.com/helios57/schulkern/issues/519) | 2D.19 |

**Milestone 2E: Lists, calendar, import, printouts, day sheet**

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2E.1** Participant lists | [#75](https://github.com/helios57/schulkern/issues/75) | 2C.2, 2B.8, 1D.1 |
| **2E.2** Calendar | [#76](https://github.com/helios57/schulkern/issues/76) | 2C.4, 2D.1, 1C.3 |
| **2E.3** Notification choice; feature off | [#77](https://github.com/helios57/schulkern/issues/77) | 1A.9, K4, 1C.3, 2B.4, 2B.6, 2C.2 |
| **2E.4** Catalog import | [#78](https://github.com/helios57/schulkern/issues/78) | 2A.7, 2A.12, 1A.4, 2D.10 |
| **2E.5** Printouts | [#79](https://github.com/helios57/schulkern/issues/79) | 2E.1, 2C.4, 2D.1, 2A.12 |
| **2E.5a** Phone: weekday, weekday filter and plan bar of the planner | [#125](https://github.com/helios57/schulkern/issues/125) | 2B.1, 2B.2 |
| **2E.6** Day sheet and *nicht da* marks | [#80](https://github.com/helios57/schulkern/issues/80) | 2E.1, 2A.11, 2A.12, 2B.8, 2C.2, 2D.1, 2D.11 |
| **2E.7** Denials across the epoch screens | [#81](https://github.com/helios57/schulkern/issues/81) | 2E.1, 2C.5, 2D.3 |
| **2E.8** Modules and offerings of one level at one site | [#128](https://github.com/helios57/schulkern/issues/128) | 2A.7, 2D.10, 2D.12, 2D.20 |
| **2E.9** Travel time between sites: dropped ([#586](https://github.com/helios57/schulkern/issues/586)) | — | 2E.8, 2D.10 |
| **2E.10** A coach enrols several coachees at once; a school without class teachers | [#147](https://github.com/helios57/schulkern/issues/147), [#134](https://github.com/helios57/schulkern/issues/134) | 2E.9, 2D.20 |
| **2E.11** The page of a notice, with a button that says where it leads | [#509](https://github.com/helios57/schulkern/issues/509) | 1A.9, 2C.4 |

**Milestone 2F: Completions, reflections, feedback, coaching appointments, *Modulform*, extra windows** ([#146](https://github.com/helios57/schulkern/issues/146))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2F.1** Record completions | [#139](https://github.com/helios57/schulkern/issues/139) | 2C.2, 2D.1, 2E.5 |
| **2F.2** Completion sheet | [#140](https://github.com/helios57/schulkern/issues/140) | 2F.1, 2D.1 |
| **2F.3** Completions and self-reflection for the student | [#141](https://github.com/helios57/schulkern/issues/141) | 2F.1, 2F.2, 2D.1 |
| **2F.4** Weekly and epoch reflection; time log | [#142](https://github.com/helios57/schulkern/issues/142) | 2F.3, 2D.1, 2E.5 |
| **2F.5** Individual learning goals | [#143](https://github.com/helios57/schulkern/issues/143) | 2F.2, 2F.3 |
| **2F.6** Goal of a child without a plan | [#144](https://github.com/helios57/schulkern/issues/144) | 2F.4 |
| **2F.7** Completions seen by the student | [#145](https://github.com/helios57/schulkern/issues/145) | 2F.3 |
| **2F.8** Trial and removal by the coach | [#159](https://github.com/helios57/schulkern/issues/159), [#158](https://github.com/helios57/schulkern/issues/158) | 2C.9, 2D.6, 2D.19, 2D.25, 1A.9 |
| **2F.9** Completion states, upgrade, *Bitte abmelden* | [#167](https://github.com/helios57/schulkern/issues/167), [#163](https://github.com/helios57/schulkern/issues/163) | 2F.2, 2F.7, 2F.8 |
| **2F.9a** The block *Ohne feste Zeit* above the week grid | [#179](https://github.com/helios57/schulkern/issues/179) | 2F.9 |
| **2F.9b** Demo levels and time grids for both sites | [#166](https://github.com/helios57/schulkern/issues/166) | 2F.9a |
| **2F.9c** Coaching settings of a time grid | [#348](https://github.com/helios57/schulkern/issues/348), [#176](https://github.com/helios57/schulkern/issues/176) | 2F.9b |
| **2F.9d** The coach enters a coaching appointment, the family sees it | [#349](https://github.com/helios57/schulkern/issues/349) | 2F.9c |
| **2F.9e** Group appointments, repetition, changes from a day on, limits, coachees without coaching | [#350](https://github.com/helios57/schulkern/issues/350) | 2F.9d |
| **2F.9f** Demo data ready to test: grid of the *Oberstufe*, colours, coaching | [#217](https://github.com/helios57/schulkern/issues/217) | 2F.9e, 2F.9b |
| **2F.9g** Why nobody can be enrolled | [#360](https://github.com/helios57/schulkern/issues/360) | 2D.5, 2D.13 |
| **2F.9h** A level by hand from a day on | [#361](https://github.com/helios57/schulkern/issues/361) | 2D.15, 2D.25, 2F.9e |
| **2F.9i** Two admins on one settings card: *Arten*, who also sees a grid, coaching settings, weekly hours | [#364](https://github.com/helios57/schulkern/issues/364) | 1D.25, 2F.9h |
| **2F.10** Late entries, notices per epoch, *Eltern benachrichtigen* | [#168](https://github.com/helios57/schulkern/issues/168), [#163](https://github.com/helios57/schulkern/issues/163) | 2F.9, 1A.9 |
| **2F.11** Weekly and epoch reflection with the school's questions | [#169](https://github.com/helios57/schulkern/issues/169), [#164](https://github.com/helios57/schulkern/issues/164) | 2F.4, 2F.6 |
| **2F.12** Evaluation per level and offering feedback | [#170](https://github.com/helios57/schulkern/issues/170), [#165](https://github.com/helios57/schulkern/issues/165) | 2F.10, 2D.25, 1D.16 |
| **2F.13** Year summary of an offering | [#171](https://github.com/helios57/schulkern/issues/171), [#165](https://github.com/helios57/schulkern/issues/165) | 2F.12 |
| **2F.14** *Modulform*, the *Modulform Angebot*, the *Art* at the module | [#184](https://github.com/helios57/schulkern/issues/184) | 2D.11, 2F.9e |
| **2F.15** Find and edit an offering | [#354](https://github.com/helios57/schulkern/issues/354) | 2F.14 |
| **2F.16** Module catalog by epoch | [#357](https://github.com/helios57/schulkern/issues/357) | 2F.15 |
| **2F.17** Timetable of all offerings of an epoch | [#356](https://github.com/helios57/schulkern/issues/356) | 2F.15 |
| **2F.18** An extra window for what overlaps no window of the grid | [#215](https://github.com/helios57/schulkern/issues/215) | 2F.9e |
| **2F.19** Offerings of another time grid are marked | [#214](https://github.com/helios57/schulkern/issues/214) | 2F.18 |
| **2F.20** The teacher's timetable opens its offerings and coaching appointments | [#355](https://github.com/helios57/schulkern/issues/355) | 2F.18 |
| **2F.21** A new offering starts on a grid the teacher's students use | [#354](https://github.com/helios57/schulkern/issues/354) | 2F.14 |
| **2F.22** A module that begins over noon has its window; a changed demo person keeps nothing | [#215](https://github.com/helios57/schulkern/issues/215), [#425](https://github.com/helios57/schulkern/issues/425) | 2F.17, 2F.18 |
| **2F.23** Who of the family enrols is a setting of each level | [#423](https://github.com/helios57/schulkern/issues/423) | 2F.13, 8A.3 |
| **2F.24** A text of her own in the study time | [#426](https://github.com/helios57/schulkern/issues/426) | 2F.17 |
| **2F.25** The list of an epoch, the replacement chosen and her own marks in the timetable | [#428](https://github.com/helios57/schulkern/issues/428), [#429](https://github.com/helios57/schulkern/issues/429), [#430](https://github.com/helios57/schulkern/issues/430) | 2F.17 |
| **2F.26** The *Modulform* is chosen at the offering | [#427](https://github.com/helios57/schulkern/issues/427) | 2F.14 |
| **2F.27** The menu marks one entry; the arrow back leads to the page she came from | [#431](https://github.com/helios57/schulkern/issues/431), [#432](https://github.com/helios57/schulkern/issues/432) | 2F.17 |
| **2F.28** Who is free in each time window | [#443](https://github.com/helios57/schulkern/issues/443) | 2F.17, 2F.18 |
| **2F.29** Priority of grades for limited places: dropped ([#581](https://github.com/helios57/schulkern/issues/581)) | — | 2B.5, 2F.23 |
| **2F.30** Coaching windows and a colour of a grid, an exception only at the child it is about | [#484](https://github.com/helios57/schulkern/issues/484) | 2F.9e, 2F.20 |
| **2F.31** A target from an epoch on | [#485](https://github.com/helios57/schulkern/issues/485) | 2D.25 |
| **2F.32** Whose module it is, and where a click leads | [#488](https://github.com/helios57/schulkern/issues/488) | 2F.17, 2F.25 |
| **2F.33** Who is not at the school is not free | [#514](https://github.com/helios57/schulkern/issues/514) | 2F.28, 5B.3 |
| **2F.34** The offerings of a module by epoch, and an epoch copied with its enrolments | [#559](https://github.com/helios57/schulkern/issues/559) | 2F.32, 2D.26 |
| **2F.35** Special days with their own offerings (step 1 of 2) | [#562](https://github.com/helios57/schulkern/issues/562) | 2F.34 |
| **2F.36** A teacher marks *nicht da* for the own site and level | [#561](https://github.com/helios57/schulkern/issues/561) | 2E.6, 9B.5 |
| **2F.37** The view *Team* of the day sheet | [#565](https://github.com/helios57/schulkern/issues/565) | 2F.35, 2F.36 |

**Milestone 2G: Reports, School Statistics and Real-Size Seed** ([#210](https://github.com/helios57/schulkern/issues/210))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2G.1** Epoch report on screen | [#188](https://github.com/helios57/schulkern/issues/188) | 2F.2, 2D.1, 2B.8, 2D.3, 2F.3, 2F.9, 2F.12, 2F.14 (*Angebot*, 0 WS) |
| **2G.2** Year report and PDFs | [#189](https://github.com/helios57/schulkern/issues/189) | 2G.1, 2E.1 |
| **2G.3** Coach statistics | [#190](https://github.com/helios57/schulkern/issues/190) | 2G.1, 2G.2 |
| **2G.4** Coach PDFs | [#191](https://github.com/helios57/schulkern/issues/191) | 2G.2, 2G.3 |
| **2G.5** Real-size seed | [#192](https://github.com/helios57/schulkern/issues/192) | 2B.2, 2B.6, 2F.2, 2F.9f, 2G.1, 2G.3 |
| **2G.6** School statistics, a teacher's year list, modules that do not count | [#193](https://github.com/helios57/schulkern/issues/193) | 2G.3, 2G.4, 2F.12 |
| **2G.7** Evaluations: filter, details at the child, *Ziel* on paper, the year evaluation | [#486](https://github.com/helios57/schulkern/issues/486) | 2G.2, 2G.3, 2G.4, 2G.6 |

**Milestone 2H: Surveys** ([#212](https://github.com/helios57/schulkern/issues/212))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **2H.1** Offering survey | [#207](https://github.com/helios57/schulkern/issues/207) | 2B.8, 2D.1, 1D.1 |
| **2H.2** Coach survey | [#208](https://github.com/helios57/schulkern/issues/208) | 2H.1 |
| **2H.3** Survey form limits | [#209](https://github.com/helios57/schulkern/issues/209) | 2H.1 |

**Milestone 3A: Lunch** ([#220](https://github.com/helios57/schulkern/issues/220))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **3A.1** Lunch subscription, a day cancelled, *Kulanz* | [#319](https://github.com/helios57/schulkern/issues/319) | 1A.1, 1A.9, 1B.1 |
| **3A.2** Meal weekdays per site, billing per month, a single extra meal | [#320](https://github.com/helios57/schulkern/issues/320) | 3A.1 |
| **3A.3** The end of a subscription, planned ones | [#321](https://github.com/helios57/schulkern/issues/321) | 3A.2, 5B.1 |
| **3A.4** Staff and guest meals | [#322](https://github.com/helios57/schulkern/issues/322) | 3A.2 |
| **3A.5** Paired kitchen tablet | [#323](https://github.com/helios57/schulkern/issues/323) | 3A.2 |
| **3A.6** Billable meals as CSV without `finance` | [#324](https://github.com/helios57/schulkern/issues/324) | 3A.3, 2E.1 |

**Milestone 3B: Invoices, QR-Bill, Payments and Dunning** ([#221](https://github.com/helios57/schulkern/issues/221))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **3B.1** Billing run with QR-bill, billing details of the school | [#326](https://github.com/helios57/schulkern/issues/326) | 3A.6, K5 |
| **3B.2** Split contracts, 5-Rappen remainder in two languages | [#327](https://github.com/helios57/schulkern/issues/327) | 3B.1 |
| **3B.3** Billable months, first and last month, amount by hand | [#328](https://github.com/helios57/schulkern/issues/328) | 3B.2 |
| **3B.4** Type S addresses, SIX character set, `EUR` | [#329](https://github.com/helios57/schulkern/issues/329) | 3B.1 |
| **3B.5** Staff meals are invoiced | [#330](https://github.com/helios57/schulkern/issues/330) | 3B.1, 3A.4 |
| **3B.6** Credit note on an issued invoice | [#331](https://github.com/helios57/schulkern/issues/331) | 3B.1 |
| **3B.7** `camt.054`: matching, partial payment, clearing queue | [#332](https://github.com/helios57/schulkern/issues/332) | 3B.1 |
| **3B.8** Cash payment at the counter | [#333](https://github.com/helios57/schulkern/issues/333) | 3B.7 |
| **3B.9** Overpayment, credit and refund with `pain.001` | [#334](https://github.com/helios57/schulkern/issues/334) | 3B.6, 3B.7 |
| **3B.10** Dunning stages and hold per debtor | [#335](https://github.com/helios57/schulkern/issues/335) | 3B.7 |
| **3B.11** Payment plan pauses dunning | [#336](https://github.com/helios57/schulkern/issues/336) | 3B.10 |
| **3B.12** Statement, salutation, batch print and email | [#337](https://github.com/helios57/schulkern/issues/337) | 3B.6, 3B.10 |
| **3B.13** Accounting export (Banana CSV) | [#338](https://github.com/helios57/schulkern/issues/338) | 3B.6, 3B.7 |

**Milestone 3C: Reports, Year End, Opening Items and Certificates** ([#222](https://github.com/helios57/schulkern/issues/222))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **3C.1** Overviews by payment and service month, site and level | [#339](https://github.com/helios57/schulkern/issues/339) | 3B.7, 2E.1, 2F.9h, 3A.6 |
| **3C.2** Year-end report with the deferral view, finance settings | [#340](https://github.com/helios57/schulkern/issues/340) | 3C.1, 3A.6 |
| **3C.3** One-time import of the open items | [#341](https://github.com/helios57/schulkern/issues/341) | 3B.6, 3B.10, 3B.13, 3A.4 |
| **3C.4** Carry-over of open items at the school-year change | [#342](https://github.com/helios57/schulkern/issues/342) | 3C.3, 3B.13, 3C.2 |
| **3C.5** Income-based tuition | [#343](https://github.com/helios57/schulkern/issues/343) | 3B.2, 3C.2 |
| **3C.6** Childcare cost certificate | [#344](https://github.com/helios57/schulkern/issues/344) | 3B.7, 3A.1, 3C.2 |

**Milestone 5A: School Theme, Languages, Sign-In Methods, Calendars from the Office** ([#225](https://github.com/helios57/schulkern/issues/225))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **5A.1** School theme by the school admin | [#238](https://github.com/helios57/schulkern/issues/238) | K2, 1C.2 |
| **5A.2** Theme in detail: colour, corners, font, default scheme | [#239](https://github.com/helios57/schulkern/issues/239) | 5A.1, K5 |
| **5A.3** Languages and sign-in methods switched off | [#240](https://github.com/helios57/schulkern/issues/240) | K2, K5, 1A.9, 1B.1, 1C.2 |
| **5A.4** The calendar link of a student who has left | [#241](https://github.com/helios57/schulkern/issues/241) | 1A.3, 1A.9, 2E.1 |

**Milestone 5B: Half-Day Schedules (`schedules`)** ([#226](https://github.com/helios57/schulkern/issues/226))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **5B.1** Half-days changed with a preview, the rules as settings | [#242](https://github.com/helios57/schulkern/issues/242) | K10, 1A.1, 1A.9, 1B.1, 1B.3 |
| **5B.2** Request declined, withdrawn, two decisions at once | [#243](https://github.com/helios57/schulkern/issues/243) | 5B.1, 2D.4 |
| **5B.3** Both households see the schedule; the planner warns outside the half-days | [#244](https://github.com/helios57/schulkern/issues/244) | 5B.2, 2C.1 |

**Milestone 5C: Passkeys, Recovery, Exit of Staff, Several Roles** ([#227](https://github.com/helios57/schulkern/issues/227))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **5C.1** Passkey in the account | [#245](https://github.com/helios57/schulkern/issues/245) | K2, K5, 1A.3 |
| **5C.2** Lost phone: four-eyes recovery | [#246](https://github.com/helios57/schulkern/issues/246) | 5C.1, 1A.1, 1A.9, 1B.3 |
| **5C.3** Exit of a staff member with handover | [#247](https://github.com/helios57/schulkern/issues/247) | K2, 1A.1, 1A.9, 2C.4 |
| **5C.4** Several roles: switching the view | [#248](https://github.com/helios57/schulkern/issues/248) | K10, 2C.1, 2C.4 |

**Milestone 6A: Health: Profile, Audit Schema, Key Rotation** ([#228](https://github.com/helios57/schulkern/issues/228))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **6A.1** Health profile with consent, encryption and access log | [#250](https://github.com/helios57/schulkern/issues/250) | 3A.5, K10, 1A.1, 1A.9, 2C.4 |
| **6A.2** Audit schema with a hash chain | [#251](https://github.com/helios57/schulkern/issues/251) | 6A.1 |
| **6A.3** Key rotation without an interruption | [#254](https://github.com/helios57/schulkern/issues/254) | 6A.1 |
| **6A.4** Pages without a network, the sign-out that waits | [#399](https://github.com/helios57/schulkern/issues/399) | 6A.1, 3A.5 |

**Milestone 6B: Learning Reports, Support Plans, Year Report (`learning`)** ([#229](https://github.com/helios57/schulkern/issues/229))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **6B.2** The school's template and a report by hand | [#256](https://github.com/helios57/schulkern/issues/256) | 1A.1, 1B.1 |
| **6B.3** Finish, PDF, family, print | [#260](https://github.com/helios57/schulkern/issues/260) | 6B.2, 1A.1, 1A.9 |
| **6B.4** Feedbacks of modules and offerings with an opening sentence | [#377](https://github.com/helios57/schulkern/issues/377) | 6B.3, 2F.12, 2F.13 |
| **6B.5** Running text with suggestions, feedbacks beside it | [#378](https://github.com/helios57/schulkern/issues/378) | 6B.4 |
| **6B.6** By subject, self modules, own field, module overview | [#379](https://github.com/helios57/schulkern/issues/379) | 6B.4, 2G.2 |
| **6B.7** What is still open, rights, change of level | [#380](https://github.com/helios57/schulkern/issues/380) | 6B.5, 6B.6 |
| **6B.8** Timeline, second reading, overview by stage | [#381](https://github.com/helios57/schulkern/issues/381) | 6B.7 |
| **6B.9** Next school year, template in use, exit, summer, languages | [#382](https://github.com/helios57/schulkern/issues/382) | 6B.8 |
| **6B.1** Learning report released, support plan | [#255](https://github.com/helios57/schulkern/issues/255) | 6A.1, 6B.3, 1B.1, 2E.1 |

**Milestone 6C: Absences, Pickup, Substitutes** ([#230](https://github.com/helios57/schulkern/issues/230))

Order: 6C.11 → 6C.5 → 6C.6 → 6C.13 → 6C.7 → 6C.8 → 6C.9.

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **6C.1** Absence reported, lunch follows | [#265](https://github.com/helios57/schulkern/issues/265) | 3A.5, 2D.4 |
| **6C.2** Absences read: teacher, day sheet, kitchen offline | [#268](https://github.com/helios57/schulkern/issues/268) | 6C.1, 2E.6 |
| **6C.5** Settings of daily operation, an urgent message to the *Hort* | [#279](https://github.com/helios57/schulkern/issues/279) | 6C.1, 7B.8, 8A.3 |
| **6C.6** Care: check-out with the pickup list | [#282](https://github.com/helios57/schulkern/issues/282) | 6C.5, 6C.11 |
| **6C.7** An absence, live for everybody | [#286](https://github.com/helios57/schulkern/issues/286) | 6C.2, 8A.7 |
| **6C.8** Printouts for an emergency | [#289](https://github.com/helios57/schulkern/issues/289) | 6C.7, 6A.1, 6C.13 |
| **6C.9** Substitute during illness, ends by itself | [#293](https://github.com/helios57/schulkern/issues/293) | 6A.1, 3B.1 |
| **6C.11** Web Push for urgent alerts | [#367](https://github.com/helios57/schulkern/issues/367) | 7A.1, 1A.3, 1A.9, 8A.5 |
| **6C.13** Allergy and *Notfall* in care, at school and at lunch | [#369](https://github.com/helios57/schulkern/issues/369) | 6A.1, 6C.6 |

**Milestone 7A: Safety: Check-in, Missing Children, Pickup, Emergencies** ([#231](https://github.com/helios57/schulkern/issues/231))

Order: 7A.11 → 7A.4 → 7A.5 → 7A.6 → 7A.7 → 7A.8 → 7A.9 → 7A.10 → 7A.14 → 7A.13.

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **7A.1** Check-in and missing child with escalation | [#297](https://github.com/helios57/schulkern/issues/297) | 6C.1, 7B.5 |
| **7A.2** A late arrival closes the case; marks at the same time | [#299](https://github.com/helios57/schulkern/issues/299) | 7A.1 |
| **7A.3** Settings of the roll call | [#304](https://github.com/helios57/schulkern/issues/304) | 7A.1 |
| **7A.15** A team ticks together, the window on a name, the check-in of a module, the week of the absences | [#521](https://github.com/helios57/schulkern/issues/521) | 7A.1, 7B.3, 7B.8, 2E.6, 6C.2, 9B.16 |
| **7A.4** Absence by phone, leave requests | [#306](https://github.com/helios57/schulkern/issues/306) | 7A.1, 6C.2 |
| **7A.5** Announced early pickup | [#309](https://github.com/helios57/schulkern/issues/309) | 7A.1, 6C.6 |
| **7A.6** School closure with broadcast and acknowledgement | [#312](https://github.com/helios57/schulkern/issues/312) | 7A.1 |
| **7A.7** Evacuation drill, counting offline | [#313](https://github.com/helios57/schulkern/issues/313) | 7A.1, 6C.5, 6C.6, 7A.11 |
| **7A.8** Accident report | [#315](https://github.com/helios57/schulkern/issues/315) | 7A.1, 6C.9 |
| **7A.9** Excursion mode with an offline list | [#317](https://github.com/helios57/schulkern/issues/317) | 7A.7, 6A.1, 6C.13, 8A.3 |
| **7A.10** Medication | [#318](https://github.com/helios57/schulkern/issues/318) | 7A.1, 3A.5, 6A.1, 6C.13 |
| **7A.11** Nobody reached, nobody takes the case | [#370](https://github.com/helios57/schulkern/issues/370) | 7A.1 |
| **7A.13** The parents call, a child not collected at noon, a stranger | [#372](https://github.com/helios57/schulkern/issues/372) | 6C.6, 6C.13, 7A.1, 7A.2, 7A.7 |
| **7A.14** The overdue dose | [#373](https://github.com/helios57/schulkern/issues/373) | 7A.10 |

**Milestone 7B: Who Is There: Staff Plan, Attendance List, Visits, Assembly Point, Lunch Lists** ([#402](https://github.com/helios57/schulkern/issues/402))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **7B.1** The week of a child has a midday | [#403](https://github.com/helios57/schulkern/issues/403) | 1B.2, 5B.1 |
| **7B.2** The staff plan | [#404](https://github.com/helios57/schulkern/issues/404) | 7B.1 |
| **7B.3** Who is there, and the week for the emergency folder | [#405](https://github.com/helios57/schulkern/issues/405) | 7B.2, 6C.1, 9B.2, 9B.5 |
| **7B.8** Announced visits | [#406](https://github.com/helios57/schulkern/issues/406) | 7B.2, 7B.3 |
| **7B.4** The assembly point | [#407](https://github.com/helios57/schulkern/issues/407) | 7B.3, 7B.8 |
| **7B.5** A child is missing after an alarm | [#408](https://github.com/helios57/schulkern/issues/408) | 7B.4 |
| **7B.10** Several children missing after one alarm | [#512](https://github.com/helios57/schulkern/issues/512) | 7B.5 |
| **7B.9** The assembly point opens again without a network | [#409](https://github.com/helios57/schulkern/issues/409) | 7B.4, 8A.5 |
| **7B.6** Lunch: the office enters the weekdays, the staff, the flat rate | [#410](https://github.com/helios57/schulkern/issues/410) | 3A.4, 7B.2 |
| **7B.7** The lunch list | [#411](https://github.com/helios57/schulkern/issues/411) | 7B.3, 7B.6, 7B.8 |

**Milestone 8A: Communication: Announcements, Messages, Conferences, Calendar, Consents** ([#232](https://github.com/helios57/schulkern/issues/232))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **8A.1** Announcement to an audience, with registration | [#258](https://github.com/helios57/schulkern/issues/258) | 1A.9, 2D.4 |
| **8A.2** Read receipts, reminder, an event changed or cancelled | [#261](https://github.com/helios57/schulkern/issues/261) | 8A.1 |
| **8A.3** Messages with quiet hours, duty exception, digest, attachments | [#267](https://github.com/helios57/schulkern/issues/267) | 8A.1, 1A.3, 1B.1 |
| **8A.4** Delegate during an absence: dropped ([#586](https://github.com/helios57/schulkern/issues/586)) | — | 8A.3 |
| **8A.5** Web Push on a device | [#274](https://github.com/helios57/schulkern/issues/274) | 8A.3 |
| **8A.6** Conferences for siblings and separated parents | [#278](https://github.com/helios57/schulkern/issues/278) | 8A.1 |
| **8A.7** The child's calendar and an iCal feed without details | [#283](https://github.com/helios57/schulkern/issues/283) | 8A.6, 8A.1, 1A.3, 3A.1, 5B.1 |
| **8A.8** Photos on announcements and consent forms | [#287](https://github.com/helios57/schulkern/issues/287) | 8A.1, 1A.3 |
| **8A.9** Volunteer shifts and required hours | [#291](https://github.com/helios57/schulkern/issues/291) | 8A.1, 2D.4, 3B.1 |
| **8A.10** Phone list of a class with consent | [#295](https://github.com/helios57/schulkern/issues/295) | 1A.3, 1B.1 |

**Milestone 9A: Admission: Inquiry, Trial Day, Offer, Contract** ([#233](https://github.com/helios57/schulkern/issues/233))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **9A.1** Public inquiry without an account | [#301](https://github.com/helios57/schulkern/issues/301) | 1B.1 |
| **9A.2** Information evening and trial day through the applicant link | [#305](https://github.com/helios57/schulkern/issues/305) | 9A.1, 2D.4 |
| **9A.3** Trial-day feedback for the admission only | [#308](https://github.com/helios57/schulkern/issues/308) | 9A.2 |
| **9A.4** Waitlist, offer, contract and conversion, admission settings | [#311](https://github.com/helios57/schulkern/issues/311) | 9A.2, 3B.2, 5B.1 |
| **9A.5** Application for a sibling | [#314](https://github.com/helios57/schulkern/issues/314) | 9A.4, 3B.1 |
| **9A.6** Declined or withdrawn application, deleted after its period | [#316](https://github.com/helios57/schulkern/issues/316) | 9A.4 |

**Milestone 9B: Family Changes and Withdrawal** ([#234](https://github.com/helios57/schulkern/issues/234))

9B.3 waits for milestone 1D (its step `UJ-19.E22` needs the check rounds).

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **9B.1** Address change from a date on, new sign-in email | [#249](https://github.com/helios57/schulkern/issues/249) | K2, 1A.1, 1A.3, 3B.1 |
| **9B.2** New guardian, change of custody | [#253](https://github.com/helios57/schulkern/issues/253) | 1A.9, 5B.1, 8A.1, 8A.10 |
| **9B.3** Withdrawal during the year with checklist and final invoice | [#259](https://github.com/helios57/schulkern/issues/259) | 9B.2, 3B.10, 1D.7, 1A.3 |
| **9B.4** Start in the middle of a month, billed pro rata | [#263](https://github.com/helios57/schulkern/issues/263) | 9A.4, 9B.3 |
| **9B.5** Telephone list of the children and their contact persons | [#392](https://github.com/helios57/schulkern/issues/392) | 1A.1, 1B.1, 1B.3, 6A.1 |
| **9B.6** Class list with the coaches | [#393](https://github.com/helios57/schulkern/issues/393) | 1B.3, 9B.5 |
| **9B.7** Coach list *Mein Coach ist:* with the change in the row | [#412](https://github.com/helios57/schulkern/issues/412) | 9B.5, 9B.6 |
| **9B.8** Phone numbers of the parents, so the children can arrange to meet | [#394](https://github.com/helios57/schulkern/issues/394) | 8A.10, 9B.5 |
| **9B.9** The fixed roles: own names, several of them, from and until a day | [#437](https://github.com/helios57/schulkern/issues/437) | 1A.3, 5C.3 |
| **9B.10** Own roles, area by area, enforced everywhere | [#438](https://github.com/helios57/schulkern/issues/438) | 9B.7, 9B.9 |
| **9B.11** Own roles in use: change, archive, who has which, a class teacher with a narrowed role | [#439](https://github.com/helios57/schulkern/issues/439) | 9B.7, 9B.10 |
| **9B.12** Logins of the children for external services (`logins`) | [#453](https://github.com/helios57/schulkern/issues/453) | 6A.1, 6A.3, 9B.5 |
| **9B.13** The official class of the canton beside the school's own | [#455](https://github.com/helios57/schulkern/issues/455) | 1A.1, 1B.1 |
| **9B.14** The dates of the school year by site and level | [#456](https://github.com/helios57/schulkern/issues/456) | 1B.1, 1D.16, 2E.2, 8A.7, 9B.5 |
| **9B.15** The week plans of all coachees below each other, and all of them in one PDF | [#459](https://github.com/helios57/schulkern/issues/459) | 2C.1, 2E.5, 9B.7 |
| **9B.16** The emergency list to hang up, and the important information of a child | [#463](https://github.com/helios57/schulkern/issues/463) | 6A.1, 6A.3, 9B.5 |
| **9B.17** The diagnoses of the children with a sealed store for their documents | [#489](https://github.com/helios57/schulkern/issues/489) | 9B.16, 9B.2 |
| **9B.18** The form of the families: put together, filled in, checked | [#490](https://github.com/helios57/schulkern/issues/490) | 9B.16, 9B.17 |
| **9B.42** The form of the families once a year: deadline, reminders, new families, paper, brothers and sisters | [#491](https://github.com/helios57/schulkern/issues/491) | 9B.18 |
| **9B.20** What the families allow: questions of the school, the child's own answer, the withdrawal, the list *Was ist erlaubt* | [#492](https://github.com/helios57/schulkern/issues/492) | 9B.18, 8A.8 |
| **9B.30** The slip of a login for guardians, and a log of changes only | [#398](https://github.com/helios57/schulkern/issues/398) | 9B.12 |
| **9B.41** One search on every list with people | [#505](https://github.com/helios57/schulkern/issues/505) | 9B.7, 9B.16, 7B.7, 7B.4, 2G.3, 2G.4 |
| **9B.19** Holidays from a calendar file, the letter with the dates, new and moved dates | [#510](https://github.com/helios57/schulkern/issues/510), [#513](https://github.com/helios57/schulkern/issues/513), [#511](https://github.com/helios57/schulkern/issues/511), [#447](https://github.com/helios57/schulkern/issues/447) | 9B.14, 11A.2a |
| **9B.24** The week plan of a child: template, tasks, release, ticks, look back, overview (`weekplans`) | [#518](https://github.com/helios57/schulkern/issues/518) | 2F.4, 2D.19, 9B.14 |
| **9B.40** Rounds of conferences: templates, teams, invitation, assignment, list | [#516](https://github.com/helios57/schulkern/issues/516) | 8A.6, 9B.14 |
| **9B.45** Notes of the conferences, short talks | [#516](https://github.com/helios57/schulkern/issues/516) | 9B.40 |
| **9B.25** Week plans on paper, pictures and tables, the file for the family, the deletion (`weekplans`) | [#518](https://github.com/helios57/schulkern/issues/518) | 9B.24 |
| **9B.43** Who of the team is there on a date | [#526](https://github.com/helios57/schulkern/issues/526) | 9B.14, 9B.19 |
| **9B.44** The dates of the next school year, early for the team | [#525](https://github.com/helios57/schulkern/issues/525) | 9B.43, 11A.2b |
| **9B.46** The coaches and the classes of the next school year, early for the team | [#525](https://github.com/helios57/schulkern/issues/525) | 9B.44, 11A.2c |
| **9B.47** Documents of the children with kinds of the school | [#523](https://github.com/helios57/schulkern/issues/523) | 9B.17 |
| **9B.48** Documents of the team | [#523](https://github.com/helios57/schulkern/issues/523) | 9B.47 |
| **9B.21** Lists of children that the team puts together itself, with templates and numbers | [#493](https://github.com/helios57/schulkern/issues/493) | 9B.18, 9B.20 |
| **9B.22** Own fields of a list, questions to the parents, sharing in the team | [#494](https://github.com/helios57/schulkern/issues/494) | 9B.21 |
| **9B.49** Letters and confirmations, trial children | [#537](https://github.com/helios57/schulkern/issues/537) | 9B.17, 9B.19, 11A.2a |
| **9B.50** Confirmations for the communes | [#539](https://github.com/helios57/schulkern/issues/539) | 9B.49, 9B.18 |
| **9B.51** End of the year reports with a signature, the second reading, improvements | [#555](https://github.com/helios57/schulkern/issues/555) | 9B.49, 6B.9 |
| **9B.52** The module overview of the year explained, enclosed and withdrawn | [#557](https://github.com/helios57/schulkern/issues/557) | 2G.3, 9B.51 |

**Milestone 10A: Privacy Rights, Retention, Microsoft 365** ([#235](https://github.com/helios57/schulkern/issues/235))

Two legal questions are asked as `frage` issues before 10A.1 starts: the cantonal retention rule for a private school and a public mandate. Until then the defaults hold: the periods are settings, the federal act applies, and the export says in general that data protecting other persons is missing.

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **10A.1** The student co-decides; Microsoft 365 | [#266](https://github.com/helios57/schulkern/issues/266) | 6A.1, 9B.3, 8A.8, 2F.1 |
| **10A.2** Data access and the download log | [#270](https://github.com/helios57/schulkern/issues/270) | 6B.1, 9B.3, 1A.9, 1A.3 |
| **10A.3** Correction, deletion and retention after the exit | [#276](https://github.com/helios57/schulkern/issues/276) | 10A.2, 9B.3 |
| **10A.4** Processing register and privacy notice | [#280](https://github.com/helios57/schulkern/issues/280) | 10A.2, 1B.1 |

**Milestone 11A: Release v1.0: Full Import, the Next School Year, Operations** ([#236](https://github.com/helios57/schulkern/issues/236))

| Slice | Issue | Needs |
| :--- | :--- | :--- |
| **11A.1** Full import with dry run and invitations | [#284](https://github.com/helios57/schulkern/issues/284) | 1A.4, 1A.7 |
| **11A.2a** The next school year in preparation, with a proposal | [#413](https://github.com/helios57/schulkern/issues/413) | 1D.19, 2D.26, 5C.3 |
| **11A.2b** Change the children and the classes of the next year | [#414](https://github.com/helios57/schulkern/issues/414) | 11A.2a |
| **11A.2c** Lists of the next year, *Noch offen*, settings | [#415](https://github.com/helios57/schulkern/issues/415) | 11A.2b, 9B.2, 9B.6, 9B.7 |
| **11A.2f** Half-days of the next year, class by class | [#416](https://github.com/helios57/schulkern/issues/416) | 11A.2c, 5B.3, 7B.1 |
| **11A.2g** Lunch in the next year | [#417](https://github.com/helios57/schulkern/issues/417) | 11A.2f, 3A.3 |
| **11A.2d** Release with one notice per person | [#418](https://github.com/helios57/schulkern/issues/418) | 11A.2c, 11A.2f, 11A.2g, 9B.2 |
| **11A.2e** After the release: changes, the first day, a late release | [#419](https://github.com/helios57/schulkern/issues/419) | 11A.2d |
| **11A.2h** Epochs and enrolment of the next year | [#420](https://github.com/helios57/schulkern/issues/420) | 11A.2d |
| **11A.2i** Import for the next year | [#421](https://github.com/helios57/schulkern/issues/421) | 11A.2e, 1A.4 |
| **11A.3** Re-enrollment | [#292](https://github.com/helios57/schulkern/issues/292) | 11A.2f, 1A.9 |
| **11A.4** Pupil lists on request, yearly statistics export | [#296](https://github.com/helios57/schulkern/issues/296) | 11A.1, 2D.4, 2E.1, 3A.6 |
| **11A.5** Suspected breach: revoke everything | [#300](https://github.com/helios57/schulkern/issues/300) | 6A.1 |
| **11A.6** Maintenance notice, reload prompt, full disk | [#303](https://github.com/helios57/schulkern/issues/303) | 1A.1, 1B.1, 10A.3 |

## 7. Step → Slice Table (Source of `e2e/steps.tsv`)

Kind is `playwright` unless listed here as `go`: `UJ-17.E230`–`E238`, `UJ-17.E245`–`E247`, `UJ-17.E249`–`E252`; `UJ-01.E2`–`E5`; `UJ-02.E2`, `E5`, `E10`, `E11`, `E109`–`E114`; `UJ-03.E40`, `E86`, `E87`; `UJ-04.E2`, `E4`, `E5`, `E6`, `UJ-04.E90`, `UJ-04.E91`; `UJ-05.E4`, `E8`, `E13`, `E21`–`E24`, `E42`–`E44`; `UJ-06.E1`, `E9`, `E82`, `E84`, `E85`; `UJ-07.S26`, `E1`, `E5`, `E21`–`E23`, `E28`–`E31`, `E35`–`E37`, `E38`, `E40`; `UJ-08.E1`, `E3`, `E4`; `UJ-09.E4`, `E7`, `E80`, `E84`–`E86`, `E92`; `UJ-10.E3`, `E4`, `E8`, `S5`; `UJ-11.S16`, `E1`, `E3`, `E6`, `E15`, `E24`, `E25`, `E47`, `E61`, `E63`, `E64`, `E66`; `UJ-12.S1`–`S5`, `E1`–`E7`; `UJ-13.S5`, `S6`, `S7`, `E2`, `E3`, `E5`, `E7`, `E8`, `E10`, `E11`, `E12`; `UJ-14.E7`, `E22`, `E39`; `UJ-15.E7`, `E9`, `E16`, `E17`, `S43`, `E34`; `UJ-16.E1`, `E8`, `E13`, `E14`, `E15`, `E26`, `S49`, `E82`, `E85`, `E100`, `E101`, `E103`, `E104`, `E105`; `UJ-17.S48`, `E23`, `E62`, `E68`, `E69`, `E70`, `E106`, `E120`, `E125`, `E131`, `E135`–`E137`, `E141`–`E143`, `E160`–`E162`, `E190`–`E193`, `E146`, `E148`, `E166`, `E200`–`E206`, `E211`–`E216`, `E217`–`E222`; `UJ-19.S1`–`S13`, `S19`, `S20`, `E1`–`E4`, `E6`–`E8`, `E11`, `E12`, `E19`, `E20`, `E22`, `E24`, `E27`–`E30`, `E32`–`E34`, `E36`, `E50`–`E55`, `E60`–`E66`, `E13`–`E15`, `E17`, `E18`, `E35`, `E41` (until its boards exist, then the steps with a screen become `playwright`; the five UJ-19 steps named in the header of that journey (four raw-RPC steps and the bounce step) are `playwright` from the start, the other raw-RPC denials stay `go`).

| Slice | Steps |
| :--- | :--- |
| K1 | — |
| K2 | UJ-01.S6, UJ-01.E6, UJ-01.E7 |
| K3 | UJ-01.E2, UJ-01.E3, UJ-01.E4 |
| K4 | UJ-13.S9, UJ-13.E6, UJ-13.S5, UJ-13.E5 |
| K5 | UJ-01.S3, UJ-01.S8, UJ-01.S9, UJ-01.S10, UJ-01.E5, UJ-01.E9 |
| K6 | UJ-12.E1, UJ-12.E7 |
| K7 | UJ-13.E3 |
| K8 | UJ-12.S1, UJ-12.S4, UJ-12.E2, UJ-12.E5, UJ-12.E6 |
| K9 | UJ-12.S2, UJ-12.S3 |
| K10 | UJ-13.S4, UJ-13.S6, UJ-13.S7, UJ-13.E4, UJ-13.S11, UJ-13.S12, UJ-13.E7, UJ-13.E8 |
| 1A.1 | UJ-17.S1, UJ-17.S2, UJ-17.S3, UJ-17.S4, UJ-17.S7, UJ-17.S9 |
| 1A.2 | UJ-17.S5, UJ-17.S8, UJ-17.S49, UJ-17.S10, UJ-17.E1 |
| 1A.3 | UJ-01.S4, UJ-01.S11, UJ-17.E6, UJ-17.E7 |
| 1A.4 | UJ-17.S11, UJ-17.S12, UJ-17.S13, UJ-17.E2, UJ-17.E4 |
| 1A.5 | UJ-17.E5, UJ-13.S1, UJ-13.E1 |
| 1A.6 | UJ-01.S1, UJ-01.S5, UJ-01.E8 |
| 1A.7 | UJ-17.S14, UJ-17.S15, UJ-17.S16, UJ-17.E11 |
| 1A.8 | UJ-17.S17, UJ-17.S18, UJ-17.E8 |
| 1A.9 | UJ-11.S17, UJ-11.E13, UJ-11.E14, UJ-11.E15, UJ-11.E18 |
| 1A.10 | UJ-17.S58, UJ-17.S59, UJ-17.S60, UJ-17.E30, UJ-17.S61 |
| 1B.1 | UJ-17.S19, UJ-17.S20, UJ-17.S22 |
| 1B.2 | UJ-17.S24, UJ-17.S50, UJ-17.S51, UJ-17.S62, UJ-17.E10 |
| 1B.3 | UJ-17.S25, UJ-17.E12 |
| 1C.1 | UJ-11.S14, UJ-11.E3, UJ-11.E11 |
| 1C.2 | UJ-01.S12, UJ-11.S8, UJ-11.S13, UJ-11.E9 |
| 1C.3 | UJ-11.S1, UJ-11.S9, UJ-11.S12, UJ-11.S2, UJ-11.E12, UJ-11.S16 |
| 1C.4 | UJ-01.S2, UJ-01.S7, UJ-01.E1, UJ-01.E10 |
| 1C.5 | UJ-13.S21 |
| 1C.6 | UJ-17.S181 |
| 1D.6 | UJ-17.S67, UJ-17.E36 |
| 1D.1 | UJ-19.S1, UJ-19.S2, UJ-19.S3, UJ-19.S20, UJ-19.E1 |
| 1D.2 | UJ-19.S4, UJ-19.S5, UJ-19.S6, UJ-19.E3, UJ-19.E4 |
| 1D.3 | UJ-19.S7, UJ-19.S8, UJ-19.S9, UJ-19.E5, UJ-19.E6, UJ-19.E36 |
| 1D.4 | UJ-19.S10, UJ-19.S11, UJ-19.E8, UJ-19.E9, UJ-19.E10, UJ-19.E24 |
| 1D.5 | UJ-19.S12, UJ-19.S13, UJ-19.S19, UJ-19.E11, UJ-19.E12 |
| 1D.7 | UJ-19.E20, UJ-19.E30, UJ-19.E34, UJ-19.E7 |
| 1D.8 | UJ-19.E2, UJ-19.E23, UJ-19.E28, UJ-19.E29, UJ-19.S60, UJ-19.S61, UJ-19.S62, UJ-19.S63, UJ-19.S64, UJ-19.S65, UJ-19.E60, UJ-19.E61, UJ-19.E62, UJ-19.E63, UJ-19.E64, UJ-19.E65, UJ-19.E66 |
| 1D.11 | UJ-19.E26, UJ-19.E27, UJ-19.E19 |
| 1D.12 | UJ-19.E32, UJ-19.E33 |
| 1D.13 | UJ-11.S19, UJ-11.E19, UJ-11.E20, UJ-11.E21 |
| 1D.14 | UJ-11.S20, UJ-11.S21, UJ-11.E22 |
| 1D.15 | UJ-19.S21 |
| 1D.16 | UJ-17.S71, UJ-17.E46, UJ-17.S74, UJ-17.E52, UJ-17.S77 |
| 1D.17 | UJ-17.S72, UJ-17.S73, UJ-17.E47, UJ-17.E48, UJ-17.E49, UJ-17.E53 |
| 1D.18 | UJ-17.E51 |
| 1D.19 | UJ-17.S84, UJ-17.E65 |
| 1D.20 | UJ-11.S22, UJ-11.E23, UJ-11.E24, UJ-11.E25, UJ-17.S86, UJ-13.S13 |
| 1D.21 | UJ-13.S14, UJ-13.E10 |
| 1D.22 | UJ-13.S15, UJ-13.E11 |
| 1D.23 | UJ-13.S16, UJ-13.E12 |
| 1D.24 | UJ-17.S100, UJ-17.E100 |
| 1D.25 | UJ-17.E116 |
| 2A.1 | UJ-17.S29, UJ-17.E14, UJ-17.E15, UJ-17.E26 |
| 2A.2 | UJ-14.S1, UJ-14.S14, UJ-14.E1, UJ-14.E6, UJ-14.E21 |
| 2A.4 | UJ-14.S15, UJ-14.E5, UJ-14.E7 |
| 2A.5 | UJ-14.S8, UJ-14.E9 |
| 2A.6 | UJ-14.S10, UJ-14.E2, UJ-14.E3, UJ-14.E10 |
| 2A.7 | UJ-17.S30, UJ-17.S31, UJ-17.E16, UJ-14.S17, UJ-17.S28, UJ-14.S6 |
| 2A.3 | UJ-14.S3, UJ-14.S4, UJ-14.E8, UJ-02.E3 |
| 2A.8 | UJ-17.E13, UJ-17.E28, UJ-02.E7, UJ-14.S16 |
| 2A.11 | UJ-17.S63, UJ-17.E31 |
| 2A.12 | UJ-14.S25, UJ-14.E17, UJ-14.E18 |
| 2A.9 | UJ-14.S23, UJ-14.E14 |
| 2A.10 | UJ-14.E16, UJ-14.E19, UJ-14.E20 |
| 2B.1 | UJ-15.S1, UJ-15.S3, UJ-15.S4, UJ-15.S24, UJ-14.S11, UJ-14.E22 |
| 2B.2 | UJ-15.S5, UJ-15.S6, UJ-15.S7, UJ-15.S8, UJ-15.E8, UJ-14.S7, UJ-14.E23 |
| 2B.3 | UJ-15.S11, UJ-15.S25, UJ-14.S2, UJ-14.S21, UJ-14.S20, UJ-14.S24 |
| 2B.4 | UJ-15.E14, UJ-14.S5, UJ-14.S9, UJ-14.E11, UJ-14.S13, UJ-14.S18, UJ-14.E24, UJ-14.E25 |
| 2B.5 | UJ-15.S10, UJ-02.S16, UJ-02.E11, UJ-15.S13, UJ-15.S9 |
| 2B.6 | UJ-02.S9, UJ-17.S68, UJ-17.E253 |
| 2B.7 | UJ-15.E5, UJ-15.E7, UJ-13.S2, UJ-17.S32 |
| 2B.8 | UJ-15.S29, UJ-15.S26, UJ-15.S22 |
| 2B.9 | UJ-15.E20, UJ-15.E22 |
| 2C.1 | UJ-16.S2, UJ-16.S3, UJ-16.S4, UJ-16.E4, UJ-17.S23, UJ-15.S12 |
| 2C.2 | UJ-16.S1, UJ-16.S7, UJ-16.S8, UJ-16.E1, UJ-16.E2, UJ-16.E3 |
| 2C.4 | UJ-17.S54, UJ-17.S27, UJ-01.S13, UJ-15.S15, UJ-17.E38 |
| 2C.3 | UJ-16.S6, UJ-16.S25, UJ-17.S35, UJ-17.S36, UJ-17.E27, UJ-02.S2 |
| 2C.5 | UJ-02.S5, UJ-17.S26, UJ-17.S52, UJ-17.S53, UJ-15.S30, UJ-15.S14 |
| 2C.9 | UJ-15.S28, UJ-02.S15, UJ-02.E4, UJ-15.E1, UJ-15.S2, UJ-14.S12 |
| 2C.10 | UJ-14.S19, UJ-17.E17, UJ-15.E3, UJ-16.S5, UJ-02.S10, UJ-16.E10 |
| 2D.1 | UJ-02.S3, UJ-02.E6, UJ-15.S21, UJ-15.S23, UJ-15.E10, UJ-16.E5, UJ-15.S16 |
| 2D.2 | UJ-14.E12, UJ-14.E13, UJ-17.S47, UJ-17.S55 |
| 2D.3 | UJ-17.S40, UJ-17.E18, UJ-17.E43 |
| 2D.4 | UJ-15.E2, UJ-15.E27, UJ-16.S24, UJ-17.S45 |
| 2D.5 | UJ-17.S57, UJ-17.E29, UJ-17.S66, UJ-17.E37, UJ-17.S41, UJ-14.E4 |
| 2D.6 | UJ-15.S37, UJ-15.E26 |
| 2D.7 | UJ-15.S36 |
| 2D.8 | UJ-16.E20, UJ-17.E41, UJ-17.E42 |
| 2D.9 | UJ-16.S30, UJ-16.E21, UJ-16.S31, UJ-16.E22 |
| 2D.12 | UJ-16.S32, UJ-16.E23 |
| 2D.10 | UJ-17.S69, UJ-17.E44, UJ-17.E50, UJ-14.S26, UJ-15.S38, UJ-15.E28 |
| 2D.15 | UJ-17.S76, UJ-17.E54 |
| 2D.13 | UJ-16.S33, UJ-17.S75, UJ-16.E24, UJ-16.E25, UJ-16.E26 |
| 2D.11 | UJ-17.S70, UJ-17.E45, UJ-14.S27, UJ-15.S39 |
| 2D.16 | UJ-17.S78, UJ-17.E55, UJ-17.E56 |
| 2D.17 | UJ-17.S79, UJ-16.E27, UJ-17.E57, UJ-17.E58, UJ-17.E62 |
| 2D.18 | UJ-16.S34, UJ-17.S80, UJ-16.E28 |
| 2D.19 | UJ-17.S81, UJ-16.S35, UJ-16.E29, UJ-17.E59, UJ-17.E60, UJ-17.E61, UJ-17.E106 |
| 2D.20 | UJ-16.S36, UJ-16.S37, UJ-16.E30, UJ-16.S42, UJ-16.E34 |
| 2D.21 | UJ-17.S82, UJ-15.S40, UJ-15.E29, UJ-17.E63 |
| 2D.22 | — |
| 2D.23 | — |
| 2D.24 | — |
| 2D.25 | UJ-17.S83, UJ-17.E64, UJ-16.S40, UJ-16.S41, UJ-16.E32, UJ-16.E33 |
| 2D.26 | UJ-17.S85, UJ-17.E66 |
| 2D.27 | UJ-16.S95, UJ-16.S96, UJ-16.E85 |
| 2E.1 | UJ-16.S9, UJ-17.S34 |
| 2E.2 | UJ-15.S18, UJ-15.S19, UJ-15.E9, UJ-15.E67, UJ-16.S14, UJ-11.S11, UJ-17.E39 |
| 2E.3 | UJ-11.S10, UJ-11.E10, UJ-13.S10, UJ-13.E2 |
| 2E.4 | UJ-17.S48, UJ-17.E23, UJ-17.E68, UJ-17.E69, UJ-17.E70 |
| 2E.5 | UJ-16.S26, UJ-16.S29, UJ-15.S34, UJ-16.E13, UJ-15.E23 |
| 2E.5a | UJ-15.S44 |
| 2E.6 | UJ-17.S64, UJ-17.S65, UJ-17.E32, UJ-17.E33, UJ-17.E34 |
| 2E.7 | UJ-16.E8, UJ-17.E25 |
| 2E.8 | UJ-16.S43, UJ-16.S44, UJ-16.E35, UJ-16.E36 |
| 2E.9 | — |
| 2E.10 | UJ-16.S45, UJ-16.E37, UJ-17.S88, UJ-17.E72, UJ-17.E107 |
| 2E.11 | UJ-11.S70 |
| 2F.1 | UJ-02.E9, UJ-16.E6, UJ-16.E7, UJ-15.S31 |
| 2F.2 | UJ-16.E11, UJ-16.S11, UJ-16.S12 |
| 2F.3 | UJ-15.S20, UJ-15.S27, UJ-15.E12, UJ-15.E15, UJ-15.E16, UJ-02.S7 |
| 2F.4 | UJ-15.S32, UJ-15.E17, UJ-15.S33, UJ-15.E18, UJ-15.S35, UJ-15.E19 |
| 2F.5 | UJ-16.S28, UJ-16.E15, UJ-16.E16, UJ-16.E17, UJ-16.E18, UJ-16.E19 |
| 2F.6 | UJ-15.E21, UJ-15.E24, UJ-15.E25, UJ-16.E12 |
| 2F.7 | UJ-16.S13, UJ-16.S23, UJ-16.S21 |
| 2F.8 | UJ-16.S46, UJ-16.S47, UJ-16.S48, UJ-16.S49, UJ-16.E38, UJ-16.E39 |
| 2F.9 | UJ-16.S50, UJ-16.S51, UJ-16.E40 |
| 2F.9a | UJ-15.S48, UJ-15.E35 |
| 2F.9b | UJ-13.S17 |
| 2F.9c | UJ-17.S90, UJ-17.E74 |
| 2F.9d | UJ-16.S56, UJ-16.E46, UJ-16.E47, UJ-15.S49, UJ-15.E36 |
| 2F.9e | UJ-16.S57, UJ-16.S58, UJ-16.S59, UJ-16.E48 |
| 2F.9f | UJ-13.S18, UJ-13.S19, UJ-13.S20 |
| 2F.9g | UJ-17.E101 |
| 2F.9h | UJ-17.S101, UJ-17.E102 |
| 2F.9i | UJ-17.E117, UJ-17.E118 |
| 2F.10 | UJ-16.S52, UJ-15.S46, UJ-15.E32, UJ-16.S55, UJ-16.E45, UJ-16.E61, UJ-16.E62 |
| 2F.11 | UJ-15.S47, UJ-15.E33, UJ-15.E34, UJ-17.S94, UJ-17.E94, UJ-17.E95 |
| 2F.12 | UJ-17.S89, UJ-17.E73, UJ-16.S53, UJ-16.E42, UJ-16.E43, UJ-16.E60 |
| 2F.13 | UJ-16.S54, UJ-16.E44 |
| 2F.14 | UJ-14.S33, UJ-14.S34, UJ-14.E33, UJ-14.E36, UJ-14.E37, UJ-14.E38, UJ-15.S57, UJ-16.S66, UJ-17.S96, UJ-17.E97 |
| 2F.15 | UJ-14.S35, UJ-14.E34 |
| 2F.16 | UJ-14.S36, UJ-14.E35 |
| 2F.17 | UJ-16.S67, UJ-15.S58, UJ-15.E57, UJ-17.S182, UJ-17.E96 |
| 2F.18 | UJ-15.S61, UJ-15.S63, UJ-15.E61, UJ-15.E64, UJ-16.S70 |
| 2F.19 | UJ-15.S62, UJ-15.E62, UJ-16.S71 |
| 2F.20 | UJ-16.S72, UJ-16.E72 |
| 2F.21 | UJ-14.S40 |
| 2F.22 | UJ-02.S100, UJ-02.E100 |
| 2F.23 | UJ-02.S101, UJ-02.S102, UJ-02.S103, UJ-02.E101 |
| 2F.24 | UJ-02.S104, UJ-02.S105, UJ-02.S106, UJ-02.E104 |
| 2F.25 | UJ-02.S107, UJ-02.S108, UJ-02.S111 |
| 2F.26 | UJ-02.S112, UJ-02.S113, UJ-02.E106 |
| 2F.27 | UJ-02.S109, UJ-02.S110, UJ-02.E105 |
| 2F.28 | UJ-02.S114, UJ-02.S115, UJ-02.E107 |
| 2F.29 | — |
| 2F.30 | UJ-17.S150, UJ-16.S85, UJ-16.S86, UJ-16.S87, UJ-16.S92 |
| 2F.31 | UJ-16.S89, UJ-16.S90, UJ-16.E83 |
| 2F.32 | UJ-14.S41, UJ-14.S42, UJ-14.S43, UJ-15.S70, UJ-15.S71 |
| 2F.33 | UJ-02.S119 |
| 2F.34 | UJ-14.S45, UJ-14.S46, UJ-17.S216, UJ-17.S217, UJ-17.S218, UJ-17.S219, UJ-14.E39, UJ-17.E218, UJ-17.E219, UJ-17.E220, UJ-17.E221, UJ-17.E222 |
| 2F.35 | UJ-17.S230, UJ-17.S231, UJ-17.S232, UJ-17.S233, UJ-17.S234, UJ-17.S235, UJ-17.E230, UJ-17.E231, UJ-17.E232, UJ-17.E233, UJ-17.E234, UJ-17.E235, UJ-17.E236, UJ-17.E237, UJ-17.E238 |
| 2F.36 | UJ-17.S220, UJ-17.E224 |
| 2F.37 | UJ-17.S245, UJ-17.S246, UJ-17.S247, UJ-17.S248, UJ-17.S249, UJ-17.S250, UJ-17.S251, UJ-17.S252, UJ-17.S253, UJ-17.E245, UJ-17.E246, UJ-17.E247, UJ-17.E248, UJ-17.E249, UJ-17.E250, UJ-17.E251, UJ-17.E252 |
| 2G.1 | UJ-02.S8, UJ-15.E11, UJ-15.E13, UJ-15.S17, UJ-15.E6, UJ-16.S22, UJ-15.S68 |
| 2G.2 | UJ-02.S11, UJ-02.S12, UJ-02.E10, UJ-02.E12, UJ-02.E13, UJ-02.E15, UJ-15.S69 |
| 2G.3 | UJ-16.S15, UJ-16.S16, UJ-16.S19, UJ-16.S20, UJ-16.E9, UJ-16.S76 |
| 2G.4 | UJ-16.S17, UJ-16.S18, UJ-16.S77 |
| 2G.5 | UJ-13.S8 |
| 2G.6 | UJ-17.S56, UJ-16.S27, UJ-16.E14, UJ-14.S22, UJ-14.E15, UJ-17.S108, UJ-17.S109 |
| 2G.7 | UJ-17.S151, UJ-16.S88, UJ-16.S91, UJ-02.S118 |
| 2H.1 | UJ-19.S14, UJ-19.S15, UJ-19.S16, UJ-19.E13, UJ-19.E14, UJ-19.E15, UJ-19.S41, UJ-19.E40, UJ-19.E41, UJ-19.E42 |
| 2H.2 | UJ-19.S17, UJ-19.S18, UJ-19.E17, UJ-19.E35, UJ-19.E43 |
| 2H.3 | UJ-19.E31 |
| 3A.1 | UJ-03.S11, UJ-03.E16 |
| 3A.2 | UJ-03.S12, UJ-03.E12, UJ-03.S16 |
| 3A.3 | UJ-03.S15, UJ-03.S17, UJ-03.E19 |
| 3A.4 | UJ-03.S9, UJ-03.E17, UJ-03.S40, UJ-03.E40 |
| 3A.5 | UJ-11.S6, UJ-11.E6, UJ-11.E26, UJ-11.E27, UJ-11.E28 |
| 3A.6 | UJ-03.E11 |
| 3A.7 | — |
| 3B.1 | UJ-05.S1, UJ-05.E4, UJ-05.E8, UJ-05.S31, UJ-05.E32 |
| 3B.2 | UJ-05.S4, UJ-05.E6 |
| 3B.3 | UJ-05.S15, UJ-05.E19, UJ-05.E12 |
| 3B.4 | UJ-05.E11, UJ-05.E2 |
| 3B.5 | UJ-05.S19, UJ-05.E20 |
| 3B.6 | UJ-05.S9, UJ-05.E3 |
| 3B.7 | UJ-05.S2, UJ-05.E1, UJ-05.E5 |
| 3B.8 | UJ-05.S17, UJ-05.E15 |
| 3B.9 | UJ-05.S8, UJ-05.E7, UJ-05.E43 |
| 3B.10 | UJ-05.S11 |
| 3B.11 | UJ-05.S6 |
| 3B.12 | UJ-05.S14, UJ-05.S20, UJ-05.E21 |
| 3B.13 | UJ-05.S3, UJ-05.E10, UJ-05.E31 |
| 3C.1 | UJ-05.S13, UJ-05.E17 |
| 3C.2 | UJ-05.S12, UJ-05.E14 |
| 3C.3 | UJ-05.S18, UJ-05.E16, UJ-05.E24, UJ-05.E25, UJ-05.S41 |
| 3C.4 | UJ-05.S16, UJ-05.E18, UJ-05.S40 |
| 3C.5 | UJ-05.S5, UJ-05.E22 |
| 3C.6 | UJ-05.S7, UJ-05.E23, UJ-05.S39, UJ-05.E41, UJ-05.E42, UJ-05.E44 |
| 5A.1 | UJ-11.S7, UJ-11.E7, UJ-11.E17 |
| 5A.2 | UJ-11.S15, UJ-11.E8, UJ-11.E16 |
| 5A.3 | UJ-17.S21, UJ-17.E9, UJ-17.E22, UJ-01.E11 |
| 5A.4 | UJ-17.S44 |
| 5B.1 | UJ-02.S1, UJ-02.E1, UJ-02.E2, UJ-02.S30, UJ-02.E30, UJ-02.E31, UJ-02.S36, UJ-02.S37, UJ-02.E36 |
| 5B.2 | UJ-02.S4, UJ-02.S14, UJ-02.E5, UJ-02.E14, UJ-02.E32, UJ-02.E38, UJ-02.E39 |
| 5B.3 | UJ-02.S13, UJ-02.E19, UJ-02.S38, UJ-02.E37 |
| 5C.1 | UJ-11.S18, UJ-11.E5, UJ-11.S46, UJ-11.S47, UJ-11.S48, UJ-11.E46 |
| 5C.2 | UJ-11.S3, UJ-11.E2, UJ-11.S40, UJ-11.E41, UJ-11.E47, UJ-11.E48 |
| 5C.3 | UJ-11.S4, UJ-11.E4, UJ-11.E1, UJ-11.S41, UJ-11.E40, UJ-11.S49, UJ-11.E49 |
| 5C.4 | UJ-11.S5, UJ-11.E50 |
| 6A.1 | UJ-06.S1, UJ-06.E1, UJ-06.E5, UJ-06.S20, UJ-06.S21, UJ-06.E20, UJ-06.E21, UJ-06.S27, UJ-06.S60, UJ-06.E60, UJ-06.S61, UJ-06.E61, UJ-06.E63, UJ-06.E64 |
| 6A.2 | UJ-06.E2, UJ-12.E4 |
| 6A.3 | UJ-12.S5, UJ-06.E7, UJ-06.E62 |
| 6A.4 | UJ-06.E65, UJ-01.E12, UJ-11.E51, UJ-11.E52 |
| 6B.2 | UJ-02.S80, UJ-02.S81, UJ-02.S82, UJ-02.S83, UJ-02.E80, UJ-02.E95 |
| 6B.3 | UJ-02.S93, UJ-02.S94, UJ-02.S95, UJ-02.E87, UJ-02.E88, UJ-02.E97 |
| 6B.4 | UJ-02.S84, UJ-02.S85, UJ-02.S86, UJ-02.E81, UJ-02.E16, UJ-02.E18 |
| 6B.5 | UJ-02.S96, UJ-02.S18, UJ-02.E94 |
| 6B.6 | UJ-02.S17, UJ-02.S97, UJ-02.S98, UJ-02.E96 |
| 6B.7 | UJ-02.S87, UJ-02.S88, UJ-02.S89, UJ-02.E82 |
| 6B.8 | UJ-02.S90, UJ-02.S91, UJ-02.S92, UJ-02.E84, UJ-02.E85, UJ-02.E86 |
| 6B.9 | UJ-02.E17, UJ-02.E89, UJ-02.E90, UJ-02.E91, UJ-02.E92, UJ-02.E93 |
| 6B.1 | UJ-02.S6, UJ-02.E8, UJ-02.S31, UJ-02.S32, UJ-02.E33, UJ-02.E34 |
| 6C.0 | — |
| 6C.1 | UJ-03.S2, UJ-03.S73, UJ-03.E6, UJ-03.E8, UJ-03.E73 |
| 6C.2 | UJ-03.E15, UJ-17.E35, UJ-03.E4 |
| 6C.5 | UJ-03.S32, UJ-04.S60 |
| 6C.6 | UJ-03.S4, UJ-03.E3, UJ-03.S30, UJ-03.E38, UJ-03.E39, UJ-03.S47 |
| 6C.7 | UJ-03.S1, UJ-03.E2, UJ-03.E1, UJ-04.S63 |
| 6C.8 | UJ-03.S7, UJ-03.E10, UJ-03.S48 |
| 6C.9 | UJ-07.S2, UJ-07.E2 |
| 6C.11 | UJ-03.S46 |
| 6C.13 | UJ-06.S26, UJ-06.S30, UJ-06.E26, UJ-06.E28, UJ-06.E30 |
| 7A.1 | UJ-09.S1, UJ-09.E1, UJ-09.E3, UJ-09.E7, UJ-09.E30 |
| 7A.2 | UJ-09.S11, UJ-09.E5, UJ-09.S50 |
| 7A.3 | UJ-09.S31, UJ-09.E42 |
| 7A.15 | UJ-09.S98, UJ-09.S99, UJ-09.S100, UJ-09.S101 |
| 7A.4 | UJ-09.S3, UJ-09.S4, UJ-09.E2, UJ-09.E10, UJ-09.E8, UJ-09.S30 |
| 7A.5 | UJ-09.S2, UJ-09.E9 |
| 7A.6 | UJ-09.S5, UJ-09.E4 |
| 7A.7 | UJ-09.S6, UJ-09.S42, UJ-09.S51, UJ-09.E43, UJ-09.E49, UJ-09.E53 |
| 7A.8 | UJ-09.S7, UJ-09.E6 |
| 7A.9 | UJ-09.S9, UJ-09.E46, UJ-09.S55, UJ-04.S61 |
| 7A.10 | UJ-09.S12, UJ-09.S33, UJ-09.S44, UJ-06.S28, UJ-06.S29, UJ-06.E31 |
| 7A.11 | UJ-09.S41, UJ-09.S47, UJ-09.S52, UJ-09.S54, UJ-09.E41, UJ-09.E45 |
| 7A.13 | UJ-09.S45, UJ-09.S46, UJ-09.S49, UJ-09.E48, UJ-09.E52, UJ-09.E54, UJ-09.E55 |
| 7A.14 | UJ-09.S43, UJ-09.S48, UJ-09.S53, UJ-09.E44, UJ-09.E50 |
| 7B.1 | UJ-03.S86, UJ-03.E86 |
| 7B.2 | UJ-09.S80, UJ-09.S81, UJ-09.S94, UJ-09.E89, UJ-09.E80 |
| 7B.3 | UJ-09.S82, UJ-09.S93, UJ-09.S83 |
| 7B.8 | UJ-09.S87, UJ-09.S95, UJ-09.S88, UJ-09.E85 |
| 7B.4 | UJ-09.S84, UJ-09.S92, UJ-09.S85, UJ-09.S86, UJ-09.E82, UJ-09.E83, UJ-09.E87, UJ-09.E88, UJ-09.E84, UJ-09.E92 |
| 7B.5 | UJ-09.S89, UJ-09.S91, UJ-09.E91, UJ-09.E86 |
| 7B.10 | UJ-09.S96 |
| 7B.9 | UJ-09.S90 |
| 7B.6 | UJ-03.S87, UJ-03.S90, UJ-03.E88, UJ-03.E87 |
| 7B.7 | UJ-03.S88, UJ-03.S89 |
| 8A.1 | UJ-04.S1, UJ-04.E8, UJ-04.S52, UJ-04.S53, UJ-04.S54, UJ-04.E50, UJ-04.E52 |
| 8A.2 | UJ-04.S9, UJ-04.S41, UJ-04.E51 |
| 8A.3 | UJ-04.S2, UJ-04.S7, UJ-04.E5, UJ-04.E4, UJ-04.S40, UJ-04.S62, UJ-04.E60 |
| 8A.4 | — |
| 8A.5 | UJ-04.S11, UJ-04.E6 |
| 8A.6 | UJ-04.S3, UJ-04.S10, UJ-04.E1, UJ-04.E9, UJ-04.S42, UJ-04.S50, UJ-04.S51 |
| 8A.7 | UJ-04.S4, UJ-04.E2 |
| 8A.8 | UJ-04.S5, UJ-04.E10, UJ-04.E3, UJ-04.S55, UJ-04.E55 |
| 8A.9 | UJ-04.S6, UJ-04.E40 |
| 8A.10 | UJ-04.S12, UJ-04.E11, UJ-04.E53 |
| 9A.1 | UJ-08.S1, UJ-08.E1 |
| 9A.2 | UJ-08.S2, UJ-08.E2, UJ-08.S30, UJ-08.E30, UJ-08.E31 |
| 9A.3 | UJ-08.S6, UJ-08.E6 |
| 9A.4 | UJ-08.S3, UJ-08.S4, UJ-08.E4, UJ-08.E5, UJ-08.S32 |
| 9A.5 | UJ-08.S5 |
| 9A.6 | UJ-08.S7, UJ-08.E3, UJ-08.S31 |
| 9B.1 | UJ-10.S1, UJ-10.E5, UJ-10.E2 |
| 9B.2 | UJ-10.S2, UJ-10.S3, UJ-10.S50, UJ-10.S52, UJ-10.E3 |
| 9B.3 | UJ-10.S4, UJ-10.E1, UJ-10.E8, UJ-05.E13, UJ-19.E22, UJ-10.S30, UJ-07.E37 |
| 9B.4 | UJ-10.E7 |
| 9B.5 | UJ-17.S120, UJ-17.S121, UJ-17.S122, UJ-17.S123, UJ-17.S124, UJ-17.E120, UJ-17.E121, UJ-17.E122, UJ-17.E123, UJ-17.E124, UJ-17.E125, UJ-17.E126 |
| 9B.6 | UJ-17.S125, UJ-17.S126, UJ-17.S127, UJ-17.E127 |
| 9B.7 | UJ-17.S128, UJ-17.S129, UJ-17.E128, UJ-17.E129 |
| 9B.8 | UJ-04.S64, UJ-04.E61 |
| 9B.9 | UJ-11.S60, UJ-11.S61, UJ-11.E60, UJ-11.E61, UJ-11.E62 |
| 9B.10 | UJ-11.S62, UJ-11.S63, UJ-11.E63, UJ-11.E64 |
| 9B.11 | UJ-11.S64, UJ-11.S65, UJ-11.E65 |
| 9B.12 | UJ-17.S130, UJ-17.S131, UJ-17.S132, UJ-17.S133, UJ-17.S134, UJ-17.S135, UJ-17.S136, UJ-17.S137, UJ-17.S138, UJ-17.S139, UJ-17.E130, UJ-17.E131, UJ-17.E132, UJ-17.E133, UJ-17.E134, UJ-17.E135, UJ-17.E136, UJ-17.E137, UJ-17.E138, UJ-17.E139 |
| 9B.13 | UJ-17.S140, UJ-17.S141, UJ-17.S149, UJ-17.E140, UJ-17.E141, UJ-17.E145 |
| 9B.14 | UJ-17.S142, UJ-17.S143, UJ-17.S144, UJ-17.S145, UJ-17.S146, UJ-17.S147, UJ-17.S148, UJ-17.E142, UJ-17.E143, UJ-17.E144 |
| 9B.15 | UJ-16.S81, UJ-16.S82, UJ-16.S83, UJ-16.S84, UJ-16.E81, UJ-16.E82 |
| 9B.16 | UJ-06.S80, UJ-06.S81, UJ-06.S82, UJ-06.S83, UJ-06.S84, UJ-06.E80, UJ-06.E81, UJ-06.E82 |
| 9B.17 | UJ-06.S85, UJ-06.S86, UJ-06.S87, UJ-06.S88, UJ-06.E83, UJ-06.E84, UJ-06.E85 |
| 9B.18 | UJ-17.S160, UJ-17.S161, UJ-17.S162, UJ-17.S163, UJ-17.S164, UJ-17.E160, UJ-17.E161, UJ-17.E162, UJ-17.E163, UJ-17.E164 |
| 9B.20 | UJ-17.S194, UJ-17.S195, UJ-17.S196, UJ-17.S197, UJ-17.E192, UJ-17.E193 |
| 9B.42 | UJ-17.S190, UJ-17.S191, UJ-17.S192, UJ-17.S193, UJ-17.E190, UJ-17.E191 |
| 9B.30 | UJ-17.S180 |
| 9B.41 | UJ-17.S170, UJ-17.S171, UJ-17.S172, UJ-17.E150, UJ-09.S97 |
| 9B.19 | UJ-17.S152, UJ-17.S153, UJ-17.S154, UJ-17.S155, UJ-17.S156, UJ-17.E146, UJ-17.E147, UJ-17.E148 |
| 9B.24 | UJ-16.S100, UJ-16.S101, UJ-16.S102, UJ-16.S103, UJ-16.S104, UJ-16.S105, UJ-16.S106, UJ-16.E100, UJ-16.E101, UJ-16.E102, UJ-16.E103, UJ-15.S90, UJ-15.S91 |
| 9B.40 | UJ-04.S90, UJ-04.S91, UJ-04.S92, UJ-04.S93, UJ-04.S94, UJ-04.E90, UJ-04.E91, UJ-04.E92, UJ-04.E93 |
| 9B.45 | UJ-04.S95, UJ-04.S96, UJ-04.S97, UJ-04.E94, UJ-04.E95, UJ-04.E96, UJ-04.E97 |
| 9B.25 | UJ-16.S107, UJ-16.S108, UJ-16.S109, UJ-16.E104, UJ-16.E105, UJ-15.S92 |
| 9B.43 | UJ-17.S183, UJ-17.S184, UJ-17.E165, UJ-17.E166 |
| 9B.44 | UJ-07.S37, UJ-07.S38, UJ-07.S39, UJ-07.S40, UJ-07.E38, UJ-07.E39 |
| 9B.46 | UJ-07.S41, UJ-07.S42, UJ-07.S43, UJ-07.S44, UJ-07.E40 |
| 9B.47 | UJ-17.S200, UJ-17.S201, UJ-17.S202, UJ-17.S203, UJ-17.E200, UJ-17.E201, UJ-17.E202, UJ-17.E203, UJ-17.E204 |
| 9B.48 | UJ-17.S204, UJ-17.S205, UJ-17.S206, UJ-17.S207, UJ-17.E205, UJ-17.E206 |
| 9B.21 | UJ-17.S210, UJ-17.S211, UJ-17.E210, UJ-17.E211, UJ-17.E212 |
| 9B.22 | UJ-17.S212, UJ-17.S213, UJ-17.S214, UJ-17.E213, UJ-17.E214, UJ-17.E215, UJ-17.E216 |
| 9B.49 | UJ-19.S50, UJ-19.S51, UJ-19.S52, UJ-19.S53, UJ-19.E50, UJ-19.E51, UJ-19.E52 |
| 9B.50 | UJ-19.S54, UJ-19.S55, UJ-19.S56, UJ-19.S57, UJ-19.E53, UJ-19.E54, UJ-19.E55 |
| 9B.51 | UJ-02.S120, UJ-02.S121, UJ-02.S122, UJ-02.S123, UJ-02.S124, UJ-02.S125, UJ-02.S126, UJ-02.E109, UJ-02.E110, UJ-02.E111, UJ-02.E112, UJ-11.S71, UJ-11.E66 |
| 9B.52 | UJ-02.S127, UJ-02.S128, UJ-02.S129, UJ-02.E113, UJ-02.E114, UJ-14.S44, UJ-17.S215, UJ-17.E217 |
| 10A.1 | UJ-06.S2, UJ-06.E9, UJ-06.E4, UJ-10.E4, UJ-06.S42 |
| 10A.2 | UJ-06.S3, UJ-06.E6, UJ-06.E8 |
| 10A.3 | UJ-06.S4, UJ-10.S5, UJ-06.S40, UJ-06.S41 |
| 10A.4 | UJ-06.S5 |
| 11A.1 | UJ-07.S1, UJ-07.E1 |
| 11A.2a | UJ-07.S3, UJ-07.E20, UJ-07.E21, UJ-07.E22, UJ-07.E23, UJ-07.E29 |
| 11A.2b | UJ-07.S6, UJ-07.S20, UJ-07.S21, UJ-07.S22, UJ-07.S28, UJ-07.E27 |
| 11A.2c | UJ-07.S23, UJ-07.S24, UJ-07.S33, UJ-07.S34, UJ-07.E33, UJ-07.E36 |
| 11A.2f | UJ-07.S29, UJ-07.E30 |
| 11A.2g | UJ-07.S30, UJ-07.E31 |
| 11A.2d | UJ-07.S25, UJ-07.S36, UJ-07.E5, UJ-07.E7, UJ-07.E24, UJ-07.E25 |
| 11A.2e | UJ-07.S26, UJ-07.S27, UJ-07.S35, UJ-07.E3, UJ-07.E26, UJ-07.E28 |
| 11A.2h | UJ-07.S31, UJ-07.S32, UJ-07.E34, UJ-07.E35 |
| 11A.2i | UJ-07.E32 |
| 11A.3 | UJ-07.S4 |
| 11A.4 | UJ-07.S5, UJ-07.S7, UJ-07.E6, UJ-07.E8 |
| 11A.5 | UJ-12.S6 |
| 11A.6 | UJ-12.S7, UJ-12.E3, UJ-12.E30 |

## 8. Risks

| Risk | Mitigation |
| :--- | :--- |
| Agents weaken gates to get green | Gate configuration, thresholds and `steps.tsv` are the orchestrator's; the diff of a slice may not touch them |
| "Live" tests with zero retries | Clock and `quiesce` instead of waits; every new test runs five times before a slice is accepted |
| Fixture drift | One seed package with exported constants; tests never hold literals of names, dates or WS |
| The bundle budget | The empty shell stays under 102 400 bytes gzip and 92 160 bytes with Brotli (`REQ-TECH-SYS-004`); every slice profile shows the number |
| The old databases of the partner school do not match the import files | The imports take fixed CSV files (roster, catalog); the old databases are turned into them by hand, once or several times, on a copy at the school outside the repository, with an agent writing the transformation scripts if needed (owner, 2026-12-12); no real field name, record or script of that conversion enters the repository |
| On a Linux host the toolchain container runs as uid 0, so files it writes into the checkout (`ci/.out`, `e2e/.bin`, `backend/web/dist`, `frontend/dist`) belong to root | Fixed when a Linux developer machine or a self-hosted runner is used |
