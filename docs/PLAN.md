# Implementation Plan

## Status

Update this section in every push ([AGENTS §9](../AGENTS.md) *Docs first*, [CLAUDE.md](../CLAUDE.md) rule 11). The order of the slices is the [board](https://github.com/users/helios57/projects/2) (the topmost *Bereit* card is next), and the scope, acceptance criteria, tests and definition of done of a slice are its story issue ([AGENTS §10](../AGENTS.md) *Board*); this plan keeps what the step gate reads and the rows of the slices not yet released for building, which have no issue yet.

| | |
| :--- | :--- |
| **Phase** | 1 and 2, in progress: milestones 1A, 1B and 1C are built and on `main`; in milestone 1D the slices under *Finished slices* are built, and the other slices of 1D wait until the owner releases them (owner, 2026-12-09: «lass 1D bis auf weiteres bleiben (niedere prio)»; 2026-12-12, question 5: neither is a priority, so Phase 3 follows 2G); milestones 2A to 2F, 5A, 5B, 5C and 6A are built, of 8A all but the volunteer shifts (8A.9), of 6B the slices 6B.2 to 6B.9 (only the learning reports of 6B.1 are left), of 6C the master data of bus, care and urgent messages and the absences (6C.0 to 6C.2), 7B is complete, of 7A the check-in and the missing child (7A.1 to 7A.3, 7A.15), and of 9B a new guardian with the pickup restriction (9B.2), the lists of the children, the roles of the staff, the logins of the children, the official class, the dates of the school year, the overview of the week plans, the emergency list, the diagnoses, the form of the families, the holidays from a calendar file with the letter of the dates, the search on every list with people, the week plan of a child, the rounds of conferences, who of the team is there on a date, the dates, the coaches and the classes of the next school year released early for the team, the notes of the conferences with the short talks, the documents of the children and the team, the own lists with questions to the parents, the letters with the trial children, the confirmations for the communes and the signed end of the year reports (9B.5 to 9B.9, 9B.12 to 9B.22, 9B.24, 9B.25, 9B.40 to 9B.52), and of 11A the next school year in preparation with its children, classes, lists, open points and settings (11A.2a to 11A.2c; until 11A.2d a prepared year cannot be released) (2D: [#3](https://github.com/helios57/schulkern/issues/3), 2E: [#82](https://github.com/helios57/schulkern/issues/82), 2F: [#146](https://github.com/helios57/schulkern/issues/146)) (lanes: [§1a](#1a-lanes-and-merges)); 2H is built too ([#212](https://github.com/helios57/schulkern/issues/212)), without the letters of slice 1D.4: a family without an account is not told of a survey; 2G is complete ([#210](https://github.com/helios57/schulkern/issues/210)). Of Phase 3, milestone 3A is built except 3A.4. Phase 0 is accepted and released as `v0.1.9`. |
| **Milestone** | 1D, 3A, 6B, 6C, 7A, 7B, 8A, 9B, 11A |
| **Accepted build** | `v0.1.9` (`914af62`, milestone 0) |
| **Finished slices** | K1–K10, 1A.1–1A.10, 1B.1–1B.3, 1C.1–1C.4, 1C.5, 1C.6, 1D.1, 1D.15, 1D.16, 1D.17, 1D.18, 1D.19, 1D.20, 1D.21, 1D.22, 1D.23, 1D.24, 1D.25, 2A.1, 2A.2, 2A.3, 2A.4, 2A.5, 2A.6, 2A.7, 2A.8, 2A.9, 2A.10, 2A.11, 2A.12, 2B.1, 2B.2, 2B.3, 2B.4, 2B.5, 2B.6, 2B.7, 2B.8, 2B.9, 2C.1, 2C.2, 2C.3, 2C.4, 2C.5, 2C.9, 2C.10, 2D.1, 2D.2, 2D.3, 2D.4, 2D.5, 2D.6, 2D.7, 2D.8, 2D.9, 2D.10, 2D.11, 2D.12, 2D.13, 2D.15, 2D.16, 2D.17, 2D.18, 2D.19, 2D.20, 2D.21, 2D.22, 2D.23, 2D.24, 2D.25, 2D.26, 2D.27, 2E.1, 2E.2, 2E.3, 2E.4, 2E.5, 2E.5a, 2E.6, 2E.7, 2E.8, 2E.9, 2E.10, 2E.11, 2F.1, 2F.2, 2F.3, 2F.4, 2F.5, 2F.6, 2F.7, 2F.8, 2F.9, 2F.9a, 2F.9b, 2F.9c, 2F.9d, 2F.9e, 2F.9f, 2F.9g, 2F.9h, 2F.9i, 2F.10, 2F.11, 2F.12, 2F.13, 2F.14, 2F.15, 2F.16, 2F.17, 2F.18, 2F.19, 2F.20, 2F.21, 2F.22, 2F.23, 2F.24, 2F.25, 2F.26, 2F.27, 2F.28, 2F.29, 2F.30, 2F.31, 2F.32, 2F.33, 2F.34, 2F.35, 2F.36, 2G.1, 2G.2, 2G.3, 2G.4, 2G.5, 2G.6, 2G.7, 2H.1, 2H.2, 2H.3, 3A.1, 3A.2, 3A.3, 3A.5, 3A.6, 3A.7, 5A.1, 5A.2, 5A.3, 5A.4, 5B.1, 5B.2, 5B.3, 5C.1, 5C.2, 5C.3, 5C.4, 6A.1, 6A.2, 6A.3, 6A.4, 6B.2, 6B.3, 6B.4, 6B.5, 6B.6, 6B.7, 6B.8, 6B.9, 6C.0, 6C.1, 6C.2, 7A.1, 7A.2, 7A.3, 7A.15, 7B.1, 7B.2, 7B.3, 7B.4, 7B.5, 7B.10, 7B.6, 7B.7, 7B.8, 7B.9, 8A.1, 8A.2, 8A.3, 8A.4, 8A.5, 8A.6, 8A.7, 8A.8, 8A.10, 9B.2, 9B.5, 9B.6, 9B.7, 9B.8, 9B.9, 9B.12, 9B.13, 9B.14, 9B.15, 9B.16, 9B.17, 9B.18, 9B.30, 9B.19, 9B.20, 9B.24, 9B.40, 11A.2a, 11A.2b, 9B.41, 9B.25, 9B.43, 9B.44, 9B.45, 9B.46, 11A.2c, 9B.42, 9B.47, 9B.48, 9B.21, 9B.22, 9B.49, 9B.50, 9B.51, 9B.52 |
| **Steps green** | 674 of 718 in phases 0–2, 19 of phase 3, 52 of phase 5, 82 of phase 6, 53 of phase 7, 39 of phase 8, 243 of phase 9 and 18 of phase 11: the steps of the slices under *Finished slices*, as `ci/steps.mjs check` counts them |
| **Last green commit** | `fa5ff6fd8` (`main`), full gates green in CI |
| **Build on the test instance** | the newest green `main` image: the hosting project rolls the demo and test instance forward by itself ([CLAUDE.md](../CLAUDE.md) rule 13) |
| **Order of phases 3–10** | owner, 2026-12-08: Phase 3 is `finance` and `meals`, directly after milestone 2G, because the partner school wants to drop its old databases and licences soon; Phase 4 is the small `payroll` feature, so the school can also drop its old staff database ([ADR-28](DECISIONS.md)); Phases 5–10 follow in the order listed below ([ADR-24](DECISIONS.md)) |
| **Open feedback** | none |

**Open owner questions:** the open [`frage` issues](https://github.com/helios57/schulkern/issues?q=is%3Aissue+is%3Aopen+label%3Afrage), the one place for them ([AGENTS §9](../AGENTS.md) *Open questions*); an answer becomes a dated fact in its ADR or requirement, and the pull request that records it closes the issue.

**Answered:** owner decisions are dated facts in the ADRs ([DECISIONS.md](DECISIONS.md)) and in the requirement rows; the questions and answers as they came in are in [CHANGELOG.md](../CHANGELOG.md).

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** migration → Go → proto → Angular (four locales) → tagged tests, in one commit. Happy path, then edge cases.
3. **Just in time:** build or port a piece in the slice that first needs it, never earlier.
4. **Gates from the first commit:** `ci/gates.sh` is the same locally and in CI ([AGENTS §10](../AGENTS.md)); `main` stays green.
5. **Built by Claude Code, accepted by users** ([ADR-25](DECISIONS.md)): every milestone ends with a roll-out to the test instance and a check by the owner.
6. **Order by value** ([ADR-24](DECISIONS.md)): epoch modules first (Phase 2 right after milestone 1C and slice 1D.1; the rest of 1D waits until the owner releases it, owner 2026-12-09; Phase 3 follows 2G, owner 2026-12-12), then finance and meals (Phase 3, owner 2026-12-08), then payroll (Phase 4, owner 2026-12-08); phases 3–10 depend only on the core and follow the owner's order (Status).

## Phases

| Phase | Delivers | Journey steps | Requirement focus (`REQ-CUST-…` unless marked `SYS`, `RPC`, `DB`, `SEC`, `QA`, `TECH-OPS`) |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton, sessions, staff MFA, feature registry, design tokens, container image and manifests, backup, CI, test instance, feedback | UJ-01.S3, S6, S8–S10, E2–E7, E9; UJ-12.S1–S4, E1, E2, E5–E7; UJ-13.S4–S7, S9, S11, S12, E3–E8 | `SYS-001`–`008`, `SYS-010`; `RPC-001`–`007`; `DB-003`, `-004`, `-006`, `-009`; `QA-001`–`005`, `-011`, `-012` (demo mode); `TECH-OPS-001`–`004`, `-005` (backup-age alert), `-010`; `SEC-003` (TOTP) |
| 1 | Minimal core: people, classes and coaches, roster upload, invitations, notifications, settings (time windows, rooms, subjects), audit trail, password sign-in, then Microsoft and Google, account, personal appearance, further sign-in addresses and linked accounts | UJ-01.S1, S2, S4, S5, S7, S11, S12, E1, E8, E10; UJ-11.S1, S2, S8, S9, S12, S13, S14, S16, S17, S19–S22, E3, E9, E11, E12–E15, E18–E25; UJ-13.S1, S13–S16, S21, E1, E10–E12; UJ-17.S1–S20, S181, S22, S24, S25, S49–S51, S58–S62, S67, S71–S74, S77, S84, S86, S100, E1–E8, E10–E12, E30, E36, E46–E49, E51–E53, E65, E100, E116; UJ-19.S1–S13, S19–S21, E1–E12, E19, E20, E23, E24, E26–E30, E32–E34, E36 | `ACAD-001`; `GOV-001`, `-009`, `-012` (sessions, second factor), `-015`, `-021`, `-023`–`-025`; `COMM-005`, `-010`; `SEC-001`–`005` (`-005`: a student's AHV number), `-008`–`010`; `DB-010`; `QA-008`; `SYS-011`; `RPC-008`, `-012`, `-013` (print view); `OPS-019`, `-020`; `GOV-026`–`-029`; `COMM-018` (milestone 1D) |
| **2** | **`epochs` feature → first test version** | UJ-01.S13; UJ-02.S2, S3, S5, S7–S12, S15, S16, S100–S119, E3, E4, E6, E7, E9–E13, E15, E100, E101, E104–E108; UJ-11.S10, S11, S70, E10; UJ-13.S2, S3, S8, S10, S17–S20, E2; UJ-14 (all); UJ-15 (all); UJ-16 (all); UJ-17.S23, S26–S32, S34–S42, S45–S48, S52–S57, S63–S66, S68–S70, S75, S76, S78–S83, S85, S87–S91, S94, S96, S98, S182, S101, S108, S109, S150, S151, E13–E19, E21, E23–E29, E31–E34, E37–E45, E50, E54–E64, E66–E74, E91, E94–E97, E101, E102, E106, E107, E117, E118; UJ-19.S14–S18, S40, S41, E13–E15, E17, E18, E31, E35, E40–E43 | `ACAD-006`–`010`, `-012`, `-017`–`-054`, `-057`, `-059`, `-064`, `-065`, `-068`, `-085`–`-090`; `COMM-009`, `-011` (core part); `GOV-028` (a level by hand), `-030` (a coach's deputy); `SYS-009` |
| 3 | `finance` and `meals`: tuition with split debtors, QR-bills, camt reconciliation, Banana CSV, dunning, credit notes, the childcare cost certificate; meal subscriptions billed in advance per weekday and period, single-day changes, cutoff, credits only as *Kulanz*, menu, staff and guest meals at their own price, kitchen view on a paired tablet; billable meals through core `billable_lines` to `finance` or the `BillingSink` CSV | UJ-05 (all except S10, E9, E13); UJ-03.S5, S9, S11–S17, S40, E11–E14, E16–E19, E40; UJ-11.S6, E6, E26–E28 | `FIN-*`; `OPS-003`–`005`, `-013`, `-014`, `-018`; `GOV-020`; `SYS-005`, `-006` |
| 4 | `payroll` ([ADR-28](DECISIONS.md)): rates per year, pay profiles, monthly run with approval, payslip PDFs, salary payments as `pain.001`, correction runs, withholding tax list, salary certificates, AHV annual list | UJ-18 (all) | `PAY-*`; `SEC-005` (IBAN, AHV number); `SYS-009` |
| 5 | School theme studio; `schedules`; passkeys, account self-service; scheduled roster fetch | UJ-01.E11; UJ-02.S1, S4, S13, S14, S30, S36–S38, E1, E2, E5, E14, E19, E30–E32, E36–E39; UJ-11.S3–S5, S7, S15, S18, S40, S41, S46–S49, E1, E2, E4, E5, E7, E8, E16, E17, E40, E41, E46–E50; UJ-17.S21, S44, E9, E22 | `ACAD-002`–`005`, `-013`; `GOV-012` (recovery), `-013`, `-022`, `-040` |
| 6 | `health`, `learning`, `absences`, `bus`, `care` (the absence cascade reaches `meals` from Phase 3) | UJ-06.S1, S20, S21, S26, S27, S30, S60, S61, E1, E2, E5, E7, E20, E21, E26, E28, E30, E60–E65; UJ-01.E12; UJ-11.E51, E52; UJ-04.S60, S63; UJ-02.S6, S17, S18, S31, S32, S80–S98, E8, E16–E18, E33, E34, E80–E97; UJ-17.E35; UJ-03 (all except S5, S9, S11–S17, S40, E11–E14, E16–E19, E40, E45, E46, S86–S90, E86–E88); UJ-09.S70, E70; UJ-07.S2, E2, E4; UJ-12.S5, E4 | `GOV-003`, `-004`; `ACAD-014`–`016`; `CUST-OPS-*` (the meal rows from Phase 3; paid care joins the childcare certificate `FIN-016`); `RPC-018`; `SEC-005`–`007`, `-013`; `TECH-OPS-007` |
| 7 | `safety`; who is there: the staff plan, the attendance list, visits, the assembly point and the lunch lists | UJ-09 (all except S70, S97, E70); UJ-19.E21; UJ-03.E45, E46, S86–S90, E86–E88; UJ-06.S28, S29, E31, E32; UJ-04.S61 | `SAFE-*`, `RPC-010`; `GOV-054`–`-056`; `OPS-021` |
| 8 | `comm` | UJ-04 (all except S60, S61, S63, S64, S90–S94, E7, E61, E90–E93) | `COMM-*`, `RPC-009` |
| 9 | `admissions`, family changes, withdrawal, lists of the children, `logins`, `weekplans` | UJ-08 (all); UJ-10.S1–S4, S30, S50–S52, E1–E3, E5, E7, E8, E50–E54; UJ-05.E13; UJ-19.E22; UJ-17.S120–S149, S180, S170–S172, S152–S156, E120–E148, E150; UJ-09.S97; UJ-16.S81–S84, E81, E82, S100–S109, E100–E105; UJ-15.S90–S92; UJ-06.S80–S84, E80–E82; UJ-04.S64, S90–S94, E61, E90–E93; UJ-19.S50–S57, E50–E55; UJ-07.E37; UJ-11.S60–S65, E60–E65 | `ADM-001`–`010`; `GOV-010`, `-011`, `-049`–`-052`, `-059`–`-061`, `-065`–`-071`; `COMM-019`–`-027`, `-031`–`-039`; `ACAD-091`, `-095`–`-100` |
| 10 | Privacy rights, retention, `m365` | UJ-06.S2–S5, S40–S42, E4, E6, E8, E9, E27; UJ-10.S5, E4 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 11 | Full import, the next school year in preparation and its release, pupil lists, incident response, benchmark → **v1.0** | UJ-07.S1, S3–S7, S20–S36, E1, E3, E5–E8, E20–E36; UJ-12.S6, S7, E3, E30 | `ACAD-011`, `-080`–`-084`; `GOV-062`–`-064`; `ADM-008`, `-011`; `TECH-OPS-005` (remaining alerts), `-006`, `-008`, `-009`; `QA-009` |

`COULD` items (`COMM-016` / `UJ-04.E7`, `FIN-017` / `UJ-05.S10`, `FIN-018` / `UJ-05.E9`, `GOV-019` / `UJ-10.E6`) are in no phase and built only when the school asks (the room warning `ACAD-017` / `UJ-02.E7`, also `COULD`, is in Phase 2 because the owner asked for it on 2026-12-08); the HTTPS export target (`UJ-17.S43`, `UJ-17.E20`) is in no phase either and is built when the school's administration system is known. Every other step is in exactly one phase. Steps listed under *Phone* in a journey header run a second time at 390 px in the same slice.

```mermaid
flowchart LR
    P0["0 skeleton<br/>K1–K10"] --> P1["1 core<br/>1A · 1B · 1C · 1D"] --> P2["2 epochs<br/>2A–2H<br/>first test version"] --> P3["3 finance<br/>and meals"] --> P4["4 payroll"] --> P510["5–10 features<br/>in the owner's order"] --> P11["11 v1.0"]
```

Phases 0–2 hold 718 steps (34 · 153 · 531) in 172 slices, Phase 3 holds 76 in 26 slices (§6a) and phases 4–11 hold 724 in 149 slices (§6b); 6 steps are in no phase. These numbers stand only here; `node ci/steps.mjs write` counts them from the table of §7, and the step gate compares them. Phase 2 is accepted at the exit of milestone 2G (owner, 2026-12-12); the first slice of Phase 3 (finance and meals) follows that roll-out.

## 1. How We Build

Rules live in [AGENTS §6 and §10](../AGENTS.md); this is the short form for a slice.

| | |
| :--- | :--- |
| **Slice** | One to six journey steps, built end to end by one agent in one commit whose message names the step IDs. Once released for building, each slice is a story issue (form *Slice*) that holds its scope, acceptance criteria, tests and definition of done; its row here shrinks to the ID, a title, the steps, the issue link and the *Needs* ([AGENTS §10](../AGENTS.md) *Board*). |
| **Step placement** | Use cases first: the slices that make a use case work come first in their milestone; special rules and rare edge steps sit in the last slices of the milestone. A step sits in a slice whose *Needs* (with itself) reach every slice that builds a screen, table, RPC or PDF it asserts: preferably the builder of the last of them; otherwise an existing slice of the milestone that already reaches them all; only if none has room, a tests-only slice that needs them all, which carries no code of its own. A step names only boards built by its own slice or by a slice it needs ([§1a](#boards-and-their-building-slices)). Slice IDs are never reused, and a moved slice keeps its ID: 1D.9, 1D.10, 2A.13, 2B.10 and 2C.6–2C.8 are retired. |
| **Tests first** | The agent writes the tagged tests of its steps from the step's *Expected* text, sees them fail, then builds. No test is skipped, retried or loosened to get green. |
| **Done** | Tagged tests green on desktop (and phone for the steps in the journey's Phone line), and the rest of the *Definition of Done* of the slice's story ([AGENTS §10](../AGENTS.md) *Done per slice*); Vitest for new stores and services. |
| **The orchestrator checks** | Reruns `ci/gates.sh` on the merged tree; compares every assertion with the step text; runs each new tagged test five times; compares the gallery screenshot with the design board; rejects waits, skips, weakened thresholds, edited migrations and new dependencies. |
| **Race detector** | Every Go test run uses `-race`, and the journey suite runs against a `-race` build of `schulkern-e2e`; a race report fails the gate. Shared state gets a concurrent test (AGENTS §10). |
| **Profiling** | `ci/profile.sh` after every slice: Go CPU, heap and allocation profiles, the slowest SQL with plans, transfer size and a browser trace per new screen. The slice report names the hot spots and fixes; numbers are compared with `ci/profile-baseline.tsv` (K1: binary 11.5 MB, idle RSS 12.6 MB, initial bundle 67.7 KB gzip, start screen 71.0 KB in 4 requests), and a regression needs a fix or a stated reason. |
| **Review** | A fresh agent reviews every slice; before every push to `main`, a fresh Opus agent reviews the exact diff until it finds no defect, then another until no blocking finding remains, one after the other, the last one fresh and after the last fix, and every pull request also gets the owner's own Opus review before the merge ([AGENTS §10](../AGENTS.md)); a security review closes every milestone; both run once more on the phase diff. |
| **Ownership** | A subagent owns the backend package, proto package, frontend area and spec files named in its slice ([§1a](#1a-lanes-and-merges)). Only the orchestrator edits migration numbers, `e2e/steps.tsv`, this plan, the counts and the gate configuration. |
| **Gate per milestone** | `e2e/steps.tsv` (step, phase, milestone, slice, kind `playwright` or `go`) is generated in K1 from §7. Steps of the slices under *Finished slices* (Status) need exactly one tagged test that `passed` in the Playwright report (in the project of its suite: `core-only`, `alone-<feature>` or `all`, after the *Features* line of its journey, `ci/suites.mjs`) or `go test -json`; every other step may be missing or a tagged `test.fixme`, and those of the milestones under *Milestone* are listed in the CI output; the orchestrator adds a slice to *Finished slices* on its branch before the gates and the reviews (AGENTS §10); a tag without a row fails. |
| **Milestone end** | Full suite green, security review done, image built by CI (the test and demo instance follow `main` by themselves), a GitHub release with the journey videos and the making-of (V1), Status and [STAND.md](STAND.md) updated, the owner told what to try (the *Owner can test* line). |

**Test architecture** ([ADR-11](DECISIONS.md), AGENTS §6.8), built in K1 and used by every slice:

1. `backend/cmd/schulkern-e2e`: the release wiring plus a settable clock and a loopback control listener (set or advance the clock, `quiesce` = run due jobs and drain the outbox, stats, shutdown). Never in the image.
2. Per test: a database cloned from a template (keyed by a hash of migrations and seed), its own server process on a free port on `127.0.0.1`, `SCHULKERN_ENV=development`, one Mailpit per working copy; the test build tags every recipient with the database name.
3. Time moves only through the control listener followed by `quiesce`; no waits. TOTP codes are computed from the test clock.
4. "Live" = a second browser context shows the change within 2 s without reload.
5. Sessions come from a real UI login in a setup project and are reused through the template and `storageState`; only the auth slices log in inside the test.
6. Teardown asserts zero connections, streams and subscribers and the goroutine baseline.
7. Playwright projects: `core-only`, `alone-<feature>` for every line of `e2e/features.txt` and, from two features on, `all`; `phone`, `phone-<feature>` and `phone-all` rerun the listed steps at 390 × 844.
8. Every Playwright step calls `shot(step, board)`: gallery image, 320 px overflow check and `axe-core`.

## 1a. Lanes and Merges

Owner, 2026-12-26: **one agent works at a time** («Reduzieren danach wieder auf 1 paralleler agent (sequentiell)»), reviews and fixes count, one bundle after the other ([AGENTS §10](../AGENTS.md) *Ownership*), in its own worktree `.worktrees/<slice>` on a short branch; finished bundles reach `main` together on one train ([AGENTS §10](../AGENTS.md) *Trains*, *Merge recipe*). The lanes below only group the slices by area.

- **Order:** the [board](https://github.com/users/helios57/projects/2): a slice already started is finished first; otherwise the next slice is the topmost *Bereit* card, whose *Needs* are all on `main`. The orchestrator orders the cards by the lanes below (lane A, then lane B, per milestone) and the owner's priorities (AGENTS §9).
- **Milestones:** when every slice of a milestone is built, the next milestone starts (1D is the exception, see its row); *Milestone* in Status lists the milestones with slices still open (`1D, 2D`). The milestone exit (security review, *Owner can test*) still closes each milestone.
- **Shared lists:** the authorization rules and matrix rows, the audit actions, the service wiring (`app.go`), the server texts (`i18n/catalog.go`, and the list `sources` in `i18n/i18n.go` for a new file), `app.css`, the shell navigation, `keys.ts` and the seed are lists every slice appends to; such a conflict is resolved by keeping both lines. Generated code, `e2e/fixtures/seed.json`, `e2e/steps.tsv` and the counts are regenerated, never merged by hand.
- **New areas get their own files:** a new RPC group gets its own service in its own proto file (1D: `proto/schulkern/core/v1/{chores,passes,checks,letters}.proto`), its own package, frontend folder, dictionary, stylesheet and seed file; existing services are not moved (`buf breaking`).

| Milestone | Lane A | Lane B |
| :--- | :--- | :--- |
| 1D | 1D.6 → 1D.4 → 1D.5 → 1D.11 (class list, serial letters) → 1D.13 → 1D.14 (sign-in addresses and linked accounts) | 1D.1 → 1D.2 → 1D.3 → 1D.7 → 1D.8 → 1D.12 (chores, passes, checks); 1D.15 → 1D.16 → 1D.17 → 1D.18 → 1D.19 (read rights on the chore lists, the school's levels and classes, an archived class in the roster sync, the next school year) are built among the 2D slices, in the order of the board ([#3](https://github.com/helios57/schulkern/issues/3)); 1D.20 → 1D.21 → 1D.22 → 1D.23 (API and MCP, [#85](https://github.com/helios57/schulkern/issues/85)) are built after 2E.1; 1D.1 is built before 2A, the other 1D slices of both lanes, and with them 2H (it needs 1D.4), wait until the owner releases them (owner, 2026-12-09) |
| 2A | 2A.1 → 2A.2 → 2A.7 → 2A.3 → 2A.9 → 2A.11 (epochs, modules, catalog) | 2A.4 → 2A.5 → 2A.6 → 2A.8 → 2A.12 → 2A.10 (offerings) |
| 2B | 2B.1 → 2B.2 → 2B.3 → 2B.4 → 2B.5 → 2B.8 → 2B.9 (planner, search, enrol) | 2B.6 → 2B.7 (office overview, submit, guardians) |
| 2C | 2C.1 → 2C.4 → 2C.5 → 2C.10 (coach, family week) | 2C.2 → 2C.3 → 2C.9 (decisions, on behalf) |
| 2D | 2D.1 → 2D.6 → 2D.7 → 2D.8 (self modules, binding plan, follow-ups), then the open slices in the order of the board ([#3](https://github.com/helios57/schulkern/issues/3)) | 2D.2 → 2D.3 (change, cancel, move) |
| 2E | 2E.1 → 2E.5 → 2E.6 → 2E.7 (lists, printouts, day sheet) | 2E.4 → 2E.2 → 2E.3 (import, calendar, notification choice) |
| 2F | 2F.1 → 2F.2 → 2F.5 (completions); 2F.8 (trial and removal by the coach); 2F.9c → 2F.9d → 2F.9e (coaching appointments) → 2F.9f (demo data) → 2F.9g → 2F.9h → 2F.9i (enrolment panel, level from a day on, two admins on one card); 2F.9 → 2F.10 (completion states, reminders, one notice per epoch) → 2F.12 → 2F.13 (feedback per level, year summary) | 2F.3 → 2F.4 → 2F.6 → 2F.7 (student side); 2F.11 (weekly and epoch reflection); 2F.14 → 2F.15 → 2F.16 → 2F.17 (*Modulform*, offerings, catalog and timetable of an epoch); 2F.18 → 2F.19 → 2F.20 → 2F.21 (extra windows, other grids, the teacher's week, the start grid); 2F.22 to 2F.32 (feedback of the head of the partner school: who enrols, own text, *Modulform* of an offering, menu and way back, who is free, priority of grades, coaching windows of a grid, a target from an epoch on, whose module it is) |
| 2G | 2G.1 → 2G.2 → 2G.5 (reports, real-size seed) | 2G.3 → 2G.4 → 2G.6 → 2G.7 (coach and school statistics, the year evaluation) |
| 2H | 2H.1 → 2H.2 → 2H.3 (surveys) | — |
| 3A | 3A.1 → 3A.2 → 3A.3 → 3A.6 → 3A.7 (subscriptions, billing lines, import) | 3A.5 (kitchen tablet, after 3A.2); 3A.4 (menu, staff and guest meals) |
| 3B | 3B.1 → 3B.2 → 3B.3 → 3B.4 → 3B.5 → 3B.6 (billing run, contracts, credit notes) | 3B.7 → 3B.8 → 3B.9 → 3B.10 → 3B.11 → 3B.12 → 3B.13 (payments, dunning, accounting export) |
| 3C | 3C.1 → 3C.2 (reports) → 3C.5 → 3C.6 (income, childcare certificate) | 3C.3 → 3C.4 (opening items, carry-over) |

### Boards and their building slices

Each design board is built by exactly one slice, the one that first creates the screen; later slices only extend it. From milestone 1D on, a step may name a board (`(screens: …)` or `(new boards: …)`) only when its own slice or a slice it needs (transitively, through the *Needs* column of §5 and §6) builds that board, and the *Needs* graph has no cycle; `ci/steps.mjs` checks both.

| Built in | Boards |
| :--- | :--- |
| K2 | `Login`, `LoginSent` |
| K4 | `Feedback` |
| K5 | `Invite`, `Totp` |
| K10 | `Demo`, `Home` |
| 1A.1 | `Dashboard`, `People`, `PersonDetail`, `PersonEdit` |
| 1A.3 | `Account` |
| 1A.4 | `RosterImport` |
| 1A.7 | `Invitations` |
| 1A.8 | `Classes` |
| 1A.9 | `Notifications` |
| 1B.1 | `SettingsSchool` |
| 1B.2 | `TimeWindows` |
| 1B.3 | `AuditTrail` |
| 1C.2 | `Appearance` |
| 1D.1 | `ChoreList` |
| 1D.2 | `PassList` |
| 1D.3 | `CheckRounds` |
| 1D.4 | `LetterComposer` |
| 1D.5 | `LetterPdf` |
| 1D.20 | `ApiAccess` |
| 1D.21 | `ApiDocs` |
| 2A.1 | `Epochs` |
| 2A.2 | `ModuleEdit`, `Modules` |
| 2A.4 | `OfferingEdit` |
| 2A.7 | `Catalog`, `OfferingDetail` |
| 2B.1 | `Planner` |
| 2B.2 | `Browse` |
| 2B.3 | `OfferingInfo` |
| 2B.6 | `Enrolments` |
| 2C.1 | `CoachPlans` |
| 2C.2 | `TeacherModule`, `TeacherWeek` |
| 2C.4 | `MyWeek` |
| 2D.1 | `SelfModule`, `SelfModuleReview` |
| 2D.4 | `Requests` |
| 2E.1 | `Exports` |
| 2E.4 | `ModuleImport` |
| 2E.5 | `ControlSheetPdf`, `WeekPlanPdf`, `WeekOverviewPdf`, `CataloguePdf` |
| 2E.6 | `DaySheet`, `DaySheetPdf` |
| 2F.3 | `Completions`, `SelfReflection` |
| 2F.17 | `TimetablePdf` |
| 2F.34 | `TakenAlong` |
| 2F.35 | `SpecialDays`, `SpecialWeek` |
| 2G.1 | `Reports` |
| 2G.2 | `ReportPdf`, `ReportYearPdf` |
| 2G.3 | `CoachReports` |
| 2G.4 | `StatisticsPdf` |
| 2H.1 | `SurveyAdmin`, `SurveyAnswer`, `SurveyResults` |
| 3A.1 | `MealSubscription`, `Kitchen` |
| 3A.4 | `MenuPlan`, `StaffMeals` |
| 3A.5 | `Devices`, `DevicePairing` |
| 3A.7 | `MealImport` |
| 3B.1 | `BillingRun`, `Tariffs`, `FamilyFinance`, `QrBillPdf` |
| 3B.6 | `Debtor`, `CreditNotePdf` |
| 3B.7 | `Payments` |
| 3B.10 | `Dunning`, `StatementPdf` |
| 3B.13 | `FinanceExport` |
| 3C.1 | `FinanceOverviews`, `FinanceOverviewPdf` |
| 3C.2 | `YearEnd`, `YearEndPdf`, `FinanceSettings` |
| 3C.3 | `OpeningImport` |
| 3C.5 | `IncomeDeclaration` |
| 3C.6 | `ChildcareCertificatePdf` |
| 4A.1 | `PayrollSettings`, `StaffPay`, `MyPayslips` |
| 4A.3 | `PayrollRuns`, `PayrollRun` |
| 4A.4 | `PayslipPdf` |
| 4A.5 | `PayrollListPdf` |
| 4B.8 | `PayrollYearEnd`, `SalaryCertificatePdf` |
| 5A.1 | `ThemeStudio` |
| 5B.1 | `Schedule`, `ScheduleDecision` |
| 6A.1 | `HealthProfile`, `EmergencyCard`, `HealthAccessLog` |
| 6B.1 | `LearningReport`, `LearningReportPdf`, `SupportPlan` |
| 6B.2 | `YearReportTemplate`, `YearReport`, `YearReports` |
| 6B.3 | `YearReportPdf`, `YearReportFamily`, `Documents` |
| 6B.4 | `YearReportTodo` |
| 6C.0 | `BusRoutes`, `BusRiders`, `CareOffers`, `BroadcastTemplates`, `SettingsDaily` |
| 6C.1 | `AbsenceReport` |
| 6C.2 | `Absences` |
| 6C.3 | `BusTrip`, `BusRides` |
| 6C.5 | `CareBooking`, `CareRoster` |
| 6C.6 | `PickupList`, `PickupRelease` |
| 6C.8 | `Printouts`, `RosterPdf`, `KitchenListPdf`, `BusManifestPdf`, `EmergencyCardsPdf` |
| 6C.9 | `Substitutions` |
| 7A.1 | `RollCall` |
| 7A.3 | `AttendanceOverview` |
| 7A.15 | `AbsencesWeek` |
| 7A.4 | `LeaveRequest`, `LeaveQueue`, `TransitionPdf` |
| 7A.5 | `PickupAnnounce` |
| 7A.6 | `Broadcast`, `BroadcastStatus`, `CallListPdf` |
| 7A.7 | `Evacuation` |
| 7A.8 | `IncidentReport`, `IncidentPdf` |
| 7A.9 | `Excursion` |
| 7A.10 | `Medication` |
| 7B.2 | `StaffPlan` |
| 7B.3 | `AttendanceList`, `AttendanceWeekPdf` |
| 7B.4 | `AssemblyPoint` |
| 7B.5 | `MissingCase` |
| 7B.7 | `LunchList`, `LunchWeekPdf` |
| 7B.8 | `Visits` |
| 8A.1 | `Announcements`, `AnnouncementEdit`, `AnnouncementDetail` |
| 8A.3 | `Messages` |
| 8A.6 | `Conferences` |
| 8A.7 | `ChildCalendar` |
| 8A.8 | `Consents` |
| 8A.9 | `Volunteers` |
| 8A.10 | `PhoneList` |
| 9A.1 | `Inquiry`, `Admissions` |
| 9A.2 | `Applicant` |
| 9A.3 | `TrialFeedback` |
| 9A.4 | `ContractPdf` |
| 9B.1 | `AddressChange` |
| 9B.2 | `Guardians`, `PickupRestrictions` |
| 9B.3 | `Withdrawal`, `StudentDocuments`, `SchoolConfirmationPdf`, `ProRataInvoicePdf` |
| 9B.5 | `ContactList`, `ContactListPdf`, `ContactRoles` |
| 9B.6 | `ClassList`, `ClassListPdf` |
| 9B.7 | `CoachList`, `CoachListPdf` |
| 9B.8 | `SchoolPhoneList`, `PhoneListPdf` |
| 9B.12 | `Logins`, `LoginEntry`, `LoginServices`, `LoginLog`, `LoginSlipPdf` |
| 9B.14 | `Dates`, `DateForm`, `DateKinds`, `DateLetters` |
| 9B.15 | `PlanOverview` |
| 9B.16 | `EmergencyList`, `EmergencyListPdf` |
| 9B.17 | `Diagnoses`, `DiagnosesPdf`, `Diagnosis` |
| 9B.18 | `FamilyForms`, `FamilyForm`, `FormChanges`, `FormReview`, `FormSettings` |
| 9B.42 | `FormCheck` |
| 9B.20 | `Permissions`, `Allowed`, `PermissionSettings` |
| 9B.19 | `DateLetter`, `DateImport` |
| 9B.24 | `WeekTasks`, `WeekTaskPlan`, `WeekTaskForm`, `WeekTaskLevels` |
| 9B.40 | `ConferenceRounds` |
| 9B.45 | `ConferenceNotes` |
| 9B.47 | `SchoolDocuments`, `ChildDocuments`, `DocumentList`, `DocumentListPdf`, `DocumentSettings` |
| 9B.21 | `ChildLists`, `ChildListsPdf` |
| 9B.22 | `ChildListRequest`, `ListQuestions` |
| 9B.49 | `LetterSettings`, `LetterWrite`, `LetterList`, `SchoolLetterPdf`, `TrialChildren`, `MyLetters` |
| 9B.50 | `Communes`, `Confirmations` |
| 9B.25 | the boards of 9B.24 |
| 9B.44 | `DatesPreview` |
| 10A.2 | `DataExport`, `Privacy`, `DataExportPdf` |
| 10A.3 | `PrivacyRequest` |
| 10A.4 | `ProcessingRegisterPdf`, `PrivacyNotice` |
| 11A.2a | `Rollover` |
| 11A.2b | `YearStudents` |
| 11A.2f | `YearWeeks` |
| 11A.2d | `YearFamily` |
| 11A.3 | `ReEnrollment` |
| 11A.4 | `PupilListPdf` |
| 11A.5 | `Incident` |
| 11A.6 | `Maintenance` |

## 1b. Bundles

Related issues are built together ([WORKFLOW §1](WORKFLOW.md)). The rows stand in the planned order of each lane, the wishes of the head of the partner school before the other slices; the [board](https://github.com/users/helios57/projects/2) decides where it differs. A bundle leaves the table when it is on `main`.

| Lane | Bundle | Issues | What they share |
| :---: | :--- | :--- | :--- |
| A | Team view and marks | #565, #561 | the day sheet and the staff plan |
| A | The walk over every command | #566 | the leak tests |
| A | Simpler parts, behaviour unchanged | #576 | changing offerings before the next row, enrolling before the row after it |
| A | Offerings of the care team, any number of people, the graphic staff plan | #567, #569, #570 | rights that follow the offering, and the staff plan |
| A | Leading a level | #568 (sensitive data after #571) | an assignment like the coach's, in three steps, with the own roles #438 and #439 |
| A | Chores | #520 with #205 | the chore lists with settings per level, after the check-in |
| A | Pickup and missing | #306, #309, #370, #371, #372, #313, #289 | who may fetch a child, and what follows when one is missing |
| A | Bus and care in daily use | #272, #275, #279, #282, #286, #293, #367, #368, #369, #322 | trips, care groups and urgent alarms |
| A | Accidents, medication, outings, closure | #312, #315, #317, #318, #373 | an incident, who is told and what is logged |
| B | Support plans | #255 | the document store |
| B | Family changes | #249, #259, #263, #266, #270, #276, #280, #573 | who belongs to a child, what ends, what is handed out and deleted |
| B | Checks and pass kinds, lists of the office | #203, #204, #206, #196, #202 | rounds over a class and lists after the list builder |
| B | Admission | #301, #305, #308, #311, #314, #316, #292 | the application of a child, and who stays |
| B | Release, volunteer shifts | #200, #201, #284, #300, #303, #291 | accounts, full import and operations |
| C | Special days and weeks | #542 | days of an epoch with their own time grid, offerings and enrolment |
| C | Letters | #197, #198, #199 with #296, on the letters of 9B.49 and the communes of 9B.50 | one way for every letter, to families and communes |
| C | The next school year | #416 to #421, #525 (epochs) with #420 | a school year in preparation |
| C | Own roles | #438, #439 | `authz` and the settings of the roles; never beside another bundle that touches every package |
| C | Tuition | #522 with #327 and #328, then #343 | one calculation of the amounts, on which the invoices build |
| C | Invoices and payments | #326, #329 to #338 | the invoice run and the bank files |
| C | Financial reports and year end | #339 to #342, #344 | closed periods |
| C | Payroll | #252, #257, #262, #264, #269, #273, then #277, #281, #285, #290, #294, #298, #302, #307, #310 | the monthly run |

## 2. Prerequisites

| Where | What | State |
| :--- | :--- | :--- |
| This machine | Go: `go 1.27.0` + `toolchain go1.27.5` in `backend/go.mod`; the installed 1.26.0 downloads it | automatic |
| This machine | Docker Desktop running; `deploy/compose.yaml` starts PostgreSQL 18.7 and Mailpit 1.34.1 (pinned digests, volume at `/var/lib/postgresql`, raised `max_connections`) and the `dev` toolchain service. Each working copy is its own compose project (own PostgreSQL, Mailpit and `node_modules` volumes, owner 2026-12-08); the Go module and build caches are external volumes shared by all | done in K1 |
| This machine | Only Docker and a POSIX shell (owner rule): Go, Node, buf and Playwright run in pinned toolchain images through `ci/gates.sh`, with `-race` on every Go test run and the journey suite against a `-race` e2e binary; `ci/profile.sh` profiles every slice; `ci/dev.sh <command>` runs one command in the container; `kubectl kustomize`; no `kind` (rehearsal only in CI). Gate run: 3 min 45 s cold, 35 s warm | done in K1 |
| Pins | Angular 22.3.x, `typescript@~6.0`, Vitest 5.1.x, Playwright 1.65.x, `ts-proto` 2.24.x + `@bufbuild/protobuf`, `nggorpc` 2.0.0; `wsgrpc/v2` v2.0.0, pgx v5.13.x, `google.golang.org/grpc`, `google.golang.org/protobuf`; `@bufbuild/buf` with pinned plugins (no `protoc`); Go tools in `tools/go.mod`; Go 1.27.5 and Node 24.22.3 in `ci/toolchain/Dockerfile` (no `.nvmrc`) | done in K1 |
| CI (GitHub Actions) | checks out and runs the same `ci/gates.sh`, split into parallel jobs (the journey suite and the Go tests in parts balanced by recorded duration, the self-test with the image, the other gates) whose last job `gates` merges the parts and judges them with the step gate (no `setup-go`/`setup-node`, no service containers: toolchain image, PostgreSQL and Mailpit come from `deploy/compose.yaml`); tests with `-race`, release build with `CGO_ENABLED=0`; a `kind` job on changes under `deploy/` and nightly | K1 (gates), K8 (image, rehearsal) |
| Needs no owner input | K1–K9 and all of phases 1–2 locally | — |
| Waits for the owner | OAuth registrations for real providers: the owner registers Schulkern with Microsoft and Google for the demo instance (2026-12-12; slice 1C.4 tests against local `httptest` providers). Mail on the demo goes through the hosting side's Google SMTP relay (2026-12-08). Pushing, registry and build location are decided (2026-12-08) | OAuth: owner |

## 3. Repository Layout

| Path | Purpose |
| :--- | :--- |
| `proto/schulkern/{common,events,core,account}/v1/`, `…/epochs/v1/` | Protobuf sources; `buf.yaml`, `buf.gen.yaml` at `proto/` |
| `backend/go.mod`, `backend/cmd/schulkern/` | Release binary: `serve`, `init`, `bootstrap`, `migrate`, `backup`, `restore`, `copy-self`, `demo-seed`, `recover-admin` |
| `backend/cmd/schulkern-e2e/` | Test build with the settable clock and the control listener (build tag `e2e`) |
| `backend/internal/core/{auth,authz,account,people,adapters,settings,notify,audit,override,events,jobs,blob,feature,feedback}/` | Core packages (always on) |
| `backend/internal/domain/epochs/` | The `epochs` feature; imports only core |
| `backend/internal/app/` | Wiring and config loading shared by both binaries (`Quiesce`, `Stats` hooks) |
| `backend/internal/{httpapi,clock,crypto,qr,pdf,testfx,seed,migrate,i18n}/` | Shared libraries; `pdf` arrives in 1D.1 |
| `backend/tools/{skipguard,sqlprofile}/` | Stdlib-only line check for silent skips; SQL statistics for `ci/profile.sh` |
| `backend/internal/gen/` | Generated Go code (committed) |
| `backend/migrations/NNNN_<area>_<name>.sql` | Forward-only migrations; ranges in §4–§6 |
| `backend/web/` | Embedded frontend build (placeholder directory so `go vet` works without a build) |
| `frontend/` | Angular 22 app: `src/app/core/` (shell, auth, rpc, i18n, theme, notifications), `src/app/ui/` (components of [design/README §5](../design/README.md)), `src/app/features/{people,settings,account,epochs}/`, `src/styles/tokens.css`, `src/gen/`, `src/i18n/{de-CH,fr-CH,it-CH,en}/` |
| `e2e/` | Playwright: `fixtures/` (harness client, login, clock, mail, shot, raw RPC client), `journeys/UJ-xx/`, `steps.tsv`, `playwright.config.ts` |
| `ci/` | `gates.sh` (host entry) and `gates-inner.sh`, `dev.sh`, `profile.sh` + `profile-baseline.tsv`, `speed.sh` + `speed-compare.sh` + `speed-baseline.tsv`, `selftest.sh`, `steps.mjs` (step list and gate), `budgets.json`, `toolchain/Dockerfile`, the single checks (dependency list, import graph, no-`now()`, colour literals, locale parity, log scanner) |
| `deploy/compose.yaml`, `deploy/compose.production.yaml`, `deploy/Dockerfile`, `deploy/k8s/{base,components,overlays/test,overlays/production}/` | Local services; a school's own server (Docker Compose, the partner school's production); image; kustomize manifests for the test and demo instance on the owner's cluster |
| `tools/go.mod` | Go tools (`govulncheck`, `buf` plugins) |
| `.github/workflows/` | `gates.yml`, `image.yml`, `rehearsal.yml`, `nightly.yml` |
| Root | `.gitattributes` (`* text=auto eol=lf`), `.gitignore`, `.gitleaks.toml`, `.npmrc` (`engine-strict`), `package.json` (workspaces), Prettier config |

## 4. Phase 0: Walking Skeleton (Slices K1–K10)

Common exit of every slice: §1 *Done*. Migration range `0001`–`0019`.

| Slice | Goal | Steps | Backend | Frontend | Seed · extra tests | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **K1** Scaffold, harness, gates, CI | An empty app is built, served, tested and gated end to end | none (smoke: shell at 320 px with `axe-core`; Go clone test; **compile test naming every `wsgrpc/v2` option of AGENTS §5**) | Layout of §3; ports `testfx` (builds the template itself) and `clock` (mutex, `Europe/Zurich`); migration runner with checksums and the no-transaction marker (`0001_infra_base`: `schema_migrations`, `domain_events`, `outbox_cursor`, `background_jobs`, `processed_commands`); `/healthz`, `/readyz`; `schulkern-e2e` with the control listener; config loading with `SCHULKERN_ENV` | Angular shell from the NgGoRPC `demo-app` template, zoneless, `tokens.css` ported from `sk.css`, strict CSP (linked stylesheets only), i18n service with four dictionaries, `ui/` button, field, chip, card; **bundle size measured and written into `REQ-TECH-SYS-004`** | `e2e/` harness, `shot()`, CSP watcher, `steps.tsv` generated from §7, `ci/gates.sh`, `gates.yml`; `.gitattributes`, `.gitignore` | — |
| **K2** Login chain | A person signs in with an emailed link | `UJ-01.S6`, `E6`, `E7` | `core/auth`: magic link (hashed single-use token, 10 min, 3 per hour), cookies `__Host-session`/`__Host-refresh`, sessions, sharded refresh mutex, in-memory rate limiter; `core/jobs` runner with SMTP mail and the Go mail catalogs; `GET /theme.css` (default theme) and `GET /school.json` (school name for the login page); `0002_auth_sessions` (`school_settings`, `users`, `auth_sessions`, `auth_email_tokens`) | Routes `/login`, `/login/sent`, `/login/confirm`; boards `Login`, `LoginSent` | Seed v1: school *Spiel-Schule*, personas `UP-01`, `UP-03`, `UP-04`, `UP-09` (added in `testfx.fill`, its hash part of `TemplateName`); the mail fixture exists (`e2e/fixtures/mail.ts`, shared Mailpit at `mailpit:1025` / `http://mailpit:8025`): seeded persona addresses must be unique per clone (`mail.address()`); Go tests for token reuse, expiry, anti-enumeration. **From K1:** `0002` creates `btree_gist` and `citext`; the job runner hooks into `App.Quiesce` (which runs due work directly and does not wait), polls with `clock.Wait(ctx, d)` and takes "is it due" from `clock.Clock`; the SMTP sender limits I/O with a context (AGENTS §5, three sources of time); self-hosted Inter subset (≤ 60 KB, no Google Fonts); the login replaces the K1 start card; app classes go into `frontend/src/styles/app.css` (tokens only, no inline styles); specs import `e2e/fixtures`, call `shot(step, board)` and tag `@UJ-xx.Sy` (`@phone` where listed), Go steps carry `// @UJ-xx.Ey` above the test; everything runs through `ci/dev.sh` / `ci/gates.sh` | K1 |
| **K3** Transport and identity | The browser talks NgGoRPC with a ticket; forged upgrades are refused | `UJ-01.E2`, `E3`, `E4` (all `go`) | `httpapi` with `wsgrpc/v2` (full option list, `Subprotocols`, `TicketAuthenticator`), PostgreSQL `TicketStore` (`DELETE … RETURNING`), `POST /auth/ws-ticket` with `CrossOriginProtection`, `SessionService.WhoAmI` (roles, features, today, appearance), deny-by-default `core/authz` with roles + the matrix test harness (a new RPC without a row fails); `0003_auth_tickets` | `core/rpc`: `provideNgGoRpcMultiTab`, ticket fetch, `WhoAmI` store; signed-in shell with role menu and account menu | Raw RPC client fixture (**proof that `NgGoRpcClient` runs framework-free in Node; else a small frame client**); leak check in teardown | K2 |
| **K4** Live chain with feedback | A change reaches a second browser live | `UJ-13.S9`, `E6`, `S5` (`go`), `E5` (`go`) | `core/events`: outbox relay (single leader, `published_seq` in commit order), `EventService.Subscribe` with 60 s heartbeat and `SnapshotRequired`; `core/blob` (`os.Root`); `core/feedback`: `FeedbackService` (send with one image, own list stream), `GET /feedback/export`, `POST /feedback/{id}/close?ref=`; `0004_infra_feedback` | Lazy feature store decoding the event envelope; *Feedback* button and sheet, *Mein Feedback* list; board `Feedback` | Go tests: 50 concurrent writers skip no `published_seq`; relay backoff while the database is down; short `IdleTimeout` | K3 |
| **K5** Staff MFA | Staff must set up and use a second factor | `UJ-01.S3`, `S8`, `S9`, `S10`, `E5` (`go`), `E9` | `internal/crypto` (AES-GCM, AAD, `key_version`, `SCHULKERN_FIELD_KEYS`), `internal/qr` (ported encoder, SVG output), stdlib TOTP with `last_used_totp_step`, recovery codes, `MFA_SETUP_REQUIRED` state, Argon2id for recovery-code hashes with the semaphore; `0005_auth_totp` | Routes `/login/totp`, `/account/second-factor`; board `Totp` (set-up, prompt, recovery code, error) | TOTP code fixture from the test clock | K3 |
| **K6** Init and boot checks | A new installation is initialised once and refuses unsafe boots | `UJ-12.E1`, `E7` (both `go`) | `schulkern init` (school name, first admin with an invitation link), `schulkern bootstrap` (roles only, idempotent, versioned), boot checks (field keys, `https` base URL in `production`) | — | Go integration tests on the real binary | K5 |
| **K7** Feature registry | Features switch on and off without touching each other | `UJ-13.E3` (`go`, CI fixture) | `core/feature`: `SCHULKERN_FEATURES`, registration of services, routes, jobs, in-transaction fact handlers, notice renderers and import kinds; `UNIMPLEMENTED` for disabled packages; `ci/import-graph` check with a fixture package | `WhoAmI.features` drives lazy routes | — | K3 |
| **K8** Image, manifests, backup | The release image installs, backs up and restores in a cluster | `UJ-12.S1`, `S4`, `E2`, `E5`, `E6` (all `go`; S1, S4 in the rehearsal) | the build ID set at build time with `-ldflags -X` (WhoAmI `build` shows "dev" without it, since K4); `deploy/Dockerfile` (`FROM scratch`, `time/tzdata`, CA bundle, non-root, no `schulkern-e2e`), `deploy/k8s/base` (app, PostgreSQL, ingress, network policy with egress DNS/SMTP/443, bootstrap Job, backup and restore-test CronJobs with the `copy-self` init container), `backup`/`restore`, migration lock and relay leader for two instances, backup-age alert job, log scanner gate | — | `image.yml` (tag + digest in the job summary), `rehearsal.yml` (`kind`: bootstrap, K2 and K4 smoke against the real image, backup, restore) | K6, K7 |
| **K9** Upgrade and rollback | Image `N+1` replaces `N` with connected clients, and back | `UJ-12.S2`, `S3` (both `go`, rehearsal) | Migration compatibility check with the previous binary; `UNAVAILABLE` on shutdown; both `Shutdown` calls | Client resumes with `last_seen_pub_seq` after a restart | `N` = this slice's own previous commit until a rolled-out tag exists | K8 |
| **K10** Test instance and demo | Testers use a build and their feedback comes back; visitors try the demo without a login | `UJ-13.S4`, `S6` (`go`), `S7` (`go`), `E4`, `S11`, `S12`, `E7` (`go`), `E8` (`go`) | `SCHULKERN_ENV=test`: `SCHULKERN_TESTERS` bound to personas (plus-addressed), reserved-domain mail suppressed, nightly reset keeping feedback and testers, `schulkern demo-seed`, `/gallery/<sha>/` | *Testversion* chip and *Feedback* button only in `test`; route kept with a feedback item | `deploy/k8s/overlays/test`; `nightly.yml` | K8 |

**Exit of Phase 0 (milestone 0):** all steps green; rehearsal green; 50-writer and leak checks pass; first roll-out done.
**Owner can test:** sign in on the test instance with the own mailbox, set up the second factor, send feedback with a screenshot and see it listed live in a second window.

**After milestone 0, in parallel to 1A: V1 Journey videos.** A Playwright project `video` records the journey tests at a readable pace, with WebVTT subtitles from the step titles; one video per journey and locale, built by CI; every accepted milestone gets a GitHub release (`v0.1.9` for milestone 0) with the videos and the making-of attached, and the README links them (owner, 2026-12-08). No journey step of its own; it reuses the tagged tests.

## 5. Phase 1: Minimal Core

Order: what `epochs` needs comes first (1A people, 1B settings), then the remaining sign-in and account work (1C: password first, Microsoft and Google last, owner 2026-12-08). Migration range `0020`–`0049`. Proto: `core.v1`, `account.v1`. Frontend areas: `features/people`, `features/settings`, `features/account`. Every RPC gets its row in the authorization matrix in the slice that adds it.

### Milestone 1A: People, Roster, Invitations, Coaches, Notifications

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1A.1** People and dashboard | The office sees and adds people | `UJ-17.S1`, `S2`, `S3`, `S4`, `S7`, `S9` | `core/people`: `households`, `guardians`, `students`, `student_guardians`, `academic_years`, `classes`, `student_enrollments` (grade 0–12: playgroup, HarmoS 1–11, voluntary 10th year; `coach_user_id`), staff as `users` with roles; `MasterDataService` list, search, get, create; `authz` relationship facts (guardian of, coach of, class teacher of); `core/audit` `admin_audit_log` append; `0020_core_people` | `/overview` (`Dashboard`), `/people` (`People`), `/people/:id` (`PersonDetail`), `/people/new` (`PersonEdit`); `ui/` data table with card and compact variants, key/value list, section tabs, empty state | Seed v2: the roster of AUTHORING §6 (classes, coaches, guardians incl. info-only `UP-14`) | K10 |
| **1A.2** Corrections, guardians, locks | The office corrects data and manages guardian links | `UJ-17.S5`, `S6`, `S8`, `S49`, `S10`, `E1` | `field_overrides` with reason; guardian flags and unlink with `guardian_link_history`; account lock/unlock with the neutral email; `0021_field_overrides` | `PersonDetail`, `PersonEdit` states; effect line component | Go tests: override survives a write from the source | 1A.1 |
| **1A.3** Rights take effect live | A role change or lock ends open sessions; other roles are denied | `UJ-01.S4`, `S11`, `UJ-17.E6`, `E7` | `CloseConnectionsWhere(…, 1008)`, ticket deletion, `AuthzFactsChanged`; secretary scope | Multi-tab sign-out; denied routes show the no-permission state | Matrix rows for every `MasterDataService` RPC × persona | 1A.2 |
| **1A.4** Roster sync | The roster comes from two CSV files with a dry run | `UJ-17.S11`, `S12`, `S13`, `E2`, `E3`, `E4` | `core/adapters`: import-kind runner (upload, dry run, apply, `sync_runs`, `sync_issues`), `RosterSource` CSV, match on `external_id`, missing flagged never deleted; `0022_adapters_sync` | `/people/import` (`RosterImport`, three steps); `ui/` steps, file drop | CSV fixtures (valid, header error, missing rows) | 1A.1 |
| **1A.5** Sync is repeatable and core runs alone | A second sync changes nothing; local corrections survive | `UJ-17.E5`, `UJ-13.S1`, `UJ-13.E1` | Idempotent apply; sync report lists overridden fields | `core-only` navigation (*Übersicht*, *Personen*, *Einstellungen*), the office starts on *Übersicht*; board `Dashboard` | Project `core-only` run of all Phase 1 steps starts here | 1A.4 |
| **1A.6** Invitation accepted | An invited person chooses language and sign-in method | `UJ-01.S1`, `S5`, `E8` | Invitations (hashed token, 7 days, scanner-safe confirm), `preferred_locale` | `/invite/:token` (`Invite`, two steps, expired state) | — | 1A.1 |
| **1A.7** Invitation waves | The office invites in waves and sees failures | `UJ-17.S14`, `S15`, `S16`, `E11` | Wave preview and send as jobs, `email_delivery_status` (rejected address), resend | `/people/invitations` (`Invitations`) | Mailpit reject rule fixture (**verify Mailpit can reject one recipient; else a local SMTP stub in `e2e/fixtures`**) | 1A.6 |
| **1A.8** Classes and coaches | The office moves coachees; everyone concerned is told | `UJ-17.S17`, `S18`, `E8` | Coach change command with optional message; `core/notify` (one row per person concerned in the change's transaction, neutral email job); `0023_notifications`; the class list filters by site (`ListClasses` carries each class's site since 1B.2) | `/people/classes` (`Classes`) with the effect line and message field, and the filter *Standort* from two sites on (`REQ-CUST-GOV-024`) | Go tests: actor gets no notice; info-only guardian gets none | 1A.1 |
| **1A.9** Notification list | Everyone sees what changed and who did it | `UJ-11.S17`, `E13`, `E14`, `E15` (`go`), `E18` | `ListNotifications` (server-rendered text through the renderer registry, filtered by `authz` on the subject), `MarkNotificationsRead`, scope `user:<id>` | Bell with count in the shell, `/notifications` (`Notifications`) | Vitest for the notification store | 1A.8 |
| **1A.10** Contact and statistics data | The office keeps addresses, phone numbers and the statistics data, and exports a class list (the partner school's current practice, database design, 2026-12-08) | `UJ-17.S58`, `S59`, `S60`, `E30`, `S61` | `guardian_phones` (E.164), household address editing (Type S), student statistics fields with `ahv_number_sealed` (EAN-13 check digit, `internal/crypto`), the optional roster columns ([DATA-MODEL](architecture/DATA-MODEL.md), *Roster files*), class list CSV with an audit row; the print block `@media print` in `app.css` (`REQ-TECH-RPC-013`); `0024_people_contact_statistics` | `PersonEdit` sections *Adresse und Telefon*, *Angaben für die Statistik*; `PersonDetail`; *Liste exportieren* on `People` (boards extended in the slice) | Go tests: AHV check digit, a transplanted ciphertext fails, the audit row holds no AHV value | 1A.2, 1A.4 |

**Exit of 1A:** its steps green in `core-only`; security review of people and adapters. **Owner can test:** upload the demo roster, correct a name with a reason, invite people in a wave, move a child to another coach and see the notice arrive for the coach and the guardian.

### Milestone 1B: Settings and Audit Trail

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1B.1** School settings | The admin sets name, year, holidays, sign-in methods | `UJ-17.S19`, `S20`, `S22` | `core/settings`: `SettingsService` (school name, short name, privacy notice address, school year and holidays, sign-in methods, login grade; one section per save with `expected_version`, a year that has ended is never edited); `0031_core_settings` (`0030` is taken by 1C.2): `school_settings` columns, `school_holidays` per school year | `/settings` (`SettingsSchool`); text date field `dd.MM.yyyy` | Seed v3: the holidays of the school year (`seed/holidays.go`) | 1A.1 |
| **1B.2** Time windows, sites, rooms, subjects | The admin defines the week grid and the lists modules use | `UJ-17.S24`, `S50`, `S51`, `S62`, `E10` | `time_windows` (weekday, position, start, end, kind `MODULE`/`FIXED`, label), `sites` (`classes.site_id`, `rooms.site_id`, the *Standort* filter of the people list), `rooms`, `subjects` (name, three-letter prefix); `SaveTimeWindows`; `0032_time_windows_rooms_subjects` | `/settings/time-windows` (`TimeWindows`), lists in `SettingsSchool`; `ui/` week grid (preview variant) | Seed v3: the windows of AUTHORING §6 with the fixed *Coaching* block, rooms, subjects | 1B.1 |
| **1B.3** Audit trail | The admin and the DPO read what was changed | `UJ-17.S25`, `E12` | Audit trail query (filters, paging); DPO read-only role; app role has `INSERT` only on `admin_audit_log` (Go test) | `/audit` (`AuditTrail`) | — | 1A.2 |

**Exit of 1B:** its steps green. **Owner can test:** set the school year and holidays, build the week grid with a fixed coaching block, add rooms and subjects, read the audit trail.

### Milestone 1C: Sign-In Methods, Account, Appearance

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1C.1** Password | People sign in with a password next to the sign-in link | `UJ-11.S14`, `E3` (`go`), `E11` | `core/auth/passwords` ported (Argon2id `m=19456 KiB, t=2, p=1`, `MigrateOnLogin`, process-wide semaphore `cap 4`), `SetPassword` (minimum 12), password sign-in with progressive lockout per account (never per IP), email on a new method; *Passwort* on the invitation's method step; `0040_auth_password` | *Mit Passwort anmelden* on `Login`, *Passwort* in `Account` and `Invite` | Go tests: lockout through the clock, the semaphore under 20 concurrent logins | K5, 1A.6 |
| **1C.2** Languages and appearance | The app follows the person's language and appearance on every device | `UJ-01.S12`, `UJ-11.S8`, `S13`, `E9` | `SetAppearance` (`users.appearance`: scheme, contrast, text size), `preferred_locale`; `0030_auth_appearance` | `/account/appearance` (`Appearance`); `data-scheme`, `data-contrast`, `data-text` on the root; language switch; locale parity gate | Vitest for the appearance service | K3 |
| **1C.3** Account security | People manage devices and the second factor; a locked-out admin recovers | `UJ-11.S1`, `S9`, `S12`, `S2`, `E12`, `S16` (`go`) | Session list and remote sign-out, sign out everywhere, optional TOTP for guardians, step-up (second factor ≤ 10 min) with retry on the same `idempotency_key`, `schulkern recover-admin` | `/account` (`Account`), step-up prompt (`Totp`) | Go tests for step-up expiry through the clock; extends the `UJ-11.S13` test: dates `dd.MM.yyyy` on the session list in Italian | K5, 1A.3 |
| **1C.4** Google and Microsoft | Invited people sign in with a school or Google account | `UJ-01.S2`, `S7`, `E1`, `E10` | OAuth with server-side PKCE and state in PostgreSQL, stdlib ID-token verification (JWKS), tenant check, `auth_oauth_links`; `0041_auth_oauth` | Provider buttons on `Login` and `Invite` | Local `httptest` OIDC providers in the harness (two tenants) | 1C.1 |
| **1C.5** The width of the menu | Wish [#504](https://github.com/helios57/schulkern/issues/504) | `UJ-13.S21` | — | — | — | 1C.2 |
| **1C.6** A calendar at every date field | Wish [#521](https://github.com/helios57/schulkern/issues/521) | `UJ-17.S181` | — | — | — | 1C.2, 9B.14 |

**Exit of 1C:** its steps green in `core-only`. **Owner can test:** sign in with a password, then with Google or the school account (once registered), switch language and dark mode, sign out another device.

### Milestone 1D: School Life — Chore Lists, Pass Lists, School Checks, Serial Letters, Class List, Levels and Classes

Milestone issue: [#211](https://github.com/helios57/schulkern/issues/211) (its slices as sub-issues in the order of the board).

Owner, 2026-12-08: these functions of the partner school's current system are `MUST` ([AGENTS §9](../AGENTS.md)). All core, no board exists yet (the boards listed in [design/README §6](../design/README.md), *Boards to draw*, are drawn before the slice starts, so until then each step is a Go test), except `UJ-17.S67` and `E36`, Playwright steps on the existing *People* and *PersonEdit* boards, the steps of the school's levels and classes in 1D.16 and 1D.17 (head of the partner school, 2026-12-11), Playwright steps on the existing `SettingsSchool`, `Classes`, `RosterImport`, `People`, `PersonEdit`, `PersonDetail` and `Notifications` boards, the sign-in steps of 1D.13 and 1D.14 (owner, 2026-12-09: several sign-in addresses and linked accounts per account; in milestone 1D because their base, the password, the account page, step-up and OAuth of milestone 1C, is built and 1C is closed), Playwright steps on the existing `Account`, `Login`, `LoginSent` and `Totp` boards, the raw-RPC denials `UJ-19.E5`, `E9` and `E10` (raw RPC client) and the bounce step `UJ-19.E26` (SMTP stub), which are Playwright. Proto: `core.v1` (`ChoreService`, `PassService`, `CheckService`, `LetterService`); migration numbers are reserved by the orchestrator from the Phase 1 range as they free up; every RPC gets its authorization matrix row. Tables: [DATA-MODEL, School Life](architecture/DATA-MODEL.md).

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1D.6** Class list printout | Story, acceptance criteria, tests and definition of done: [#196](https://github.com/helios57/schulkern/issues/196) | `UJ-17.S67`, `E36` | — | — | — | 1A.10, 1D.16 |
| **1D.1** Chore lists | A class teacher keeps chores, assigns and checks them; families see their own | `UJ-19.S1`, `S2`, `S3`, `S20`, `E1` | `chores`, `chore_assignments`, `chore_checks`; `internal/pdf` (first use: A4 table, Helvetica) for the weekly grid PDF; notices to the family | `ChoreList` (new) | Seed: *3./4. Klasse* with Lukas as class teacher; deny rows for other teachers; PDF golden-file test | 1A.8, 1A.9, 1B.1 |
| **1D.2** Transport pass lists | Story, acceptance criteria, tests and definition of done: [#202](https://github.com/helios57/schulkern/issues/202) | `UJ-19.S4`, `S5`, `S6`, `E3`, `E4` | — | — | — | 1B.2, 1A.9, 1D.1 |
| **1D.3** School doctor and dentist checks | Story, acceptance criteria, tests and definition of done: [#203](https://github.com/helios57/schulkern/issues/203) | `UJ-19.S7`, `S8`, `S9`, `E5`, `E6`, `E36` | — | — | — | 1A.1, 1A.2, 1A.4, 1A.7, 1A.8, 1A.9, 1D.1, 1B.3 |
| **1D.4** Serial letters: write, preview, send | Story, acceptance criteria, tests and definition of done: [#197](https://github.com/helios57/schulkern/issues/197) | `UJ-19.S10`, `S11`, `E8`, `E9`, `E10`, `E24` | — | — | — | 1A.7, 1A.9, 1A.10, 1B.2 |
| **1D.5** Serial letters: print and other audiences | Story, acceptance criteria, tests and definition of done: [#198](https://github.com/helios57/schulkern/issues/198) | `UJ-19.S12`, `S13`, `S19`, `E11`, `E12` | — | — | — | 1D.4, 1D.1 |
| **1D.7** Rounds: kinds, moving, class changes | Story, acceptance criteria, tests and definition of done: [#204](https://github.com/helios57/schulkern/issues/204) | `UJ-19.E20`, `E30`, `E34`, `E7` | — | — | — | 1D.3 |
| **1D.8** Chore weeks, overlaps, removal and limits | Story, acceptance criteria, tests and definition of done: [#205](https://github.com/helios57/schulkern/issues/205) | `UJ-19.E2`, `E23`, `E28`, `E29` | — | — | — | 1D.1 |
| **1D.11** Letter filters, bounces, households without an address | Story, acceptance criteria, tests and definition of done: [#199](https://github.com/helios57/schulkern/issues/199) | `UJ-19.E26`, `E27`, `E19` | — | — | — | 1D.4, 1D.5 |
| **1D.12** Pass kinds: archive and one per kind | Story, acceptance criteria, tests and definition of done: [#206](https://github.com/helios57/schulkern/issues/206) | `UJ-19.E32`, `E33` | — | — | — | 1D.2 |
| **1D.13** Further sign-in addresses | Story, acceptance criteria, tests and definition of done: [#200](https://github.com/helios57/schulkern/issues/200) | `UJ-11.S19`, `E19`, `E20`, `E21` | — | — | — | 1C.1, 1C.3 |
| **1D.14** Linked provider accounts | Story, acceptance criteria, tests and definition of done: [#201](https://github.com/helios57/schulkern/issues/201) | `UJ-11.S20`, `S21`, `E22` | — | — | — | 1C.4, 1D.13 |
| **1D.15** Every teacher reads the chore lists | Story, acceptance criteria, tests and definition of done: [#6](https://github.com/helios57/schulkern/issues/6) | `UJ-19.S21` | — | — | — | 1D.1 |
| **1D.16** The school's levels and grade labels | Story, acceptance criteria, tests and definition of done: [#7](https://github.com/helios57/schulkern/issues/7) | `UJ-17.S71`, `E46`, `S74`, `E52`, `S77` | — | — | — | 1B.2, 1A.4, 1A.8, 1C.2 |
| **1D.17** Classes in the settings | Story, acceptance criteria, tests and definition of done: [#8](https://github.com/helios57/schulkern/issues/8) | `UJ-17.S72`, `S73`, `E47`, `E48`, `E49`, `E53` | — | — | — | 1D.16, 1A.5, 1A.9 |
| **1D.18** Archived class in the roster sync | Story, acceptance criteria, tests and definition of done: [#43](https://github.com/helios57/schulkern/issues/43) | `UJ-17.E51` | — | — | — | 1D.17 |
| **1D.19** Next school year while the current one runs | Story, acceptance criteria, tests and definition of done: [#62](https://github.com/helios57/schulkern/issues/62) | `UJ-17.S84`, `E65` | — | — | — | 1B.1 |
| **1D.20** API keys and JSON API | Story, acceptance criteria, tests and definition of done: [#98](https://github.com/helios57/schulkern/issues/98) | `UJ-11.S22`, `E23`, `E24`, `E25`, `UJ-17.S86`, `UJ-13.S13` | — | — | — | 1C.3, 1B.1, 1B.3, 1A.1, 1A.9 |
| **1D.21** API documentation | Story, acceptance criteria, tests and definition of done: [#99](https://github.com/helios57/schulkern/issues/99) | `UJ-13.S14`, `E10` | — | — | — | 1D.20 |
| **1D.22** MCP server | Story, acceptance criteria, tests and definition of done: [#100](https://github.com/helios57/schulkern/issues/100) | `UJ-13.S15`, `E11` | — | — | — | 1D.21 |
| **1D.23** Imports and dry run through the API and MCP | Story, acceptance criteria, tests and definition of done: [#101](https://github.com/helios57/schulkern/issues/101) | `UJ-13.S16`, `E12` | — | — | — | 1D.22, 1A.4 |
| **1D.24** The settings answer at their button, a new *Art* at the bottom, date dots | Story, acceptance criteria, tests and definition of done: [#359](https://github.com/helios57/schulkern/issues/359) | `UJ-17.S100`, `E100` | — | — | — | 1B.1, 1B.2, 1D.16 |
| **1D.25** Two admins on one settings card: classes, sites | Story, acceptance criteria, tests and definition of done: [#364](https://github.com/helios57/schulkern/issues/364) (the core part) | `UJ-17.E116` | — | — | — | 1D.24 |

**Exit of Phase 1 (milestone 1D):** all steps green in `core-only`; authorization matrix covers every core RPC; security review of the letters (merge fields, recipients, the info-only choice), of the check entries and of the further sign-in addresses and linked accounts; phase review done. **Owner can test:** assign a chore and check it, enter a pass and print the list for an excursion day, plan a dentist round and mark the class, send a letter to the two Primary classes and print it two-sided, add a second sign-in address and a Google account with another address and sign in with each.

## 6. Phase 2: Epoch Modules

Runs with core + `epochs` only (project `alone-epochs`). Migration range `0100`–`0199`. Proto: `epochs.v1`. Backend: `internal/domain/epochs/{catalog,plan,enrol,draw,decide,selfmodule,completion,report,ical,export,importer}`; frontend: `features/epochs/{teacher,student,coach,office}`. Seed v4 (added in 2A.1 and extended per slice): epochs 1–5 of 2026/27, the fixture table of `UJ-02` (Nora's plan with WS per offering), modules `WER-001`…, the offerings of the boards.

### Milestone 2A: Epochs, Modules, Offerings

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2A.1** Epochs and bands | The admin creates the epochs of the year and the workload bands | `UJ-17.S29`, `E14`, `E15`, `E26` | `epochs` (dates, enrolment window, closing week, `draw_seed`), state from the dates, `SaveEpoch` with `EPOCHS_OVERLAP`; workload bands setting; `0100_epochs` | `/modules/epochs` (`Epochs`), bands in `SettingsSchool` | — | 1B.2 |
| **2A.2** Create and list modules | A teacher creates a module in one short form | `UJ-14.S1`, `S14`, `E1`, `E6`, `E21` | `modules` (generated code: subject prefix + number; title, subject, kind, weekly hours, overview), `ListMyModules`, `CreateModule`, `UpdateModule`, all-modules list; `0101_modules` | `/modules` (`Modules`: mine, all), `/modules/new`, `/modules/:id` (`ModuleEdit` create and edit states) | Matrix rows: teacher own, admin all | 1B.2 |
| **2A.4** Offer and release | A module is offered for an epoch and released live | `UJ-14.S15`, `E5`, `E7` (`go`) | `module_offerings` (`DRAFT → RELEASED`), `CreateOffering`, `UpdateOffering`, `ReleaseOffering`; drafts are `NOT_FOUND` for families; events for released offerings; `0102_offerings` | `/modules/:id/offer` (`OfferingEdit`: week grid pick variant, draft, released card) | — | 2A.1, 2A.2 |
| **2A.5** Offering variants | Two windows and the minimum of places | `UJ-14.S8`, `E9` | Two consecutive windows, `min_participants` (min ≤ max) | `OfferingEdit`: duration of one or two windows, *Mindestens* | — | 2A.4 |
| **2A.6** Copy, cancel, texts, ownership | Offerings are copied and cancelled; groups, second teacher, workload, topic and pass mark; the text blocks; others cannot edit | `UJ-14.S10`, `E2`, `E3`, `E10` | Group label, teachers list (a second teacher is notified), `workload_ws` edit, `topic`, `pass_percent`; `CopyOffering` (no topic), `CancelOffering` without enrolments, `TEACHER_BUSY` warning with reason, completion criteria, learning goals (≤ 15), additional information | *Weitere Angaben* in `OfferingEdit`; one block per offering with its summary in `Modules`; *Mehr zum Modul* in `ModuleEdit`; cancel in `OfferingEdit` | — | 2A.4, 2A.5 |
| **2A.7** Office catalog | The office sees all offerings and authors for teachers | `UJ-17.S30`, `S31`, `E16`, `UJ-14.S17`, `UJ-17.S28`, `UJ-14.S6` | `CopyEpochOfferings`, catalog list, offering detail, admin authoring for a chosen teacher; secretary read-only | `/modules/catalog` (`Catalog`), `/modules/offerings/:id` (`OfferingDetail`), office state of the two forms | — | 2A.6 |
| **2A.3** Module rules | Rules are saved and explained, never blocking | `UJ-14.S3`, `S4`, `E8`, `UJ-02.E3` | `module_rules` (`GRADE_RANGE`, `PREREQUISITE`, `AGREEMENT`), `SetModuleRules`, cycle check (hard stop), code stays on subject change | Rule editor in `ModuleEdit` with the school's grade labels | Go test for prerequisite cycles | 2A.2 |
| **2A.8** Things in use, booked rooms | Lists in use cannot vanish; a booked room warns | `UJ-17.E13`, `E28`, `UJ-02.E7`, `UJ-14.S16` | a time window in use is kept (`INVALID_ARGUMENT time_window_in_use`; its start and end stay editable); rooms and subjects in use are kept; room double-booking warning on release (reason, badge, audit row; a draft always saves; never a block) | `TimeWindows` in-use state; room warning in `OfferingEdit` | — | 2A.6, 2A.7 |
| **2A.11** Subject colours | The school admin gives each subject a colour; the school settings and the module list show it | `UJ-17.S63`, `E31` | `subjects.colour` (1–12 of the palette, `NULL` neutral), `SetSubjectColour`; tokens `--sk-subject-1`…`-12` in `design/project/sk.css` and `tokens.css`; migration number from the orchestrator | Colour pick in *Fächer* of `SettingsSchool`; colour on the subject in `Modules` (both drawn); the colour on the offering cards of `Planner`, `Browse`, `MyWeek` and `OfferingInfo` is built where each screen arrives (2B.1, 2B.2, 2B.3, 2C.4); the later slices that draw offering cards (`Planner` in 2B.1, `Browse` in 2B.2, `MyWeek` in 2C.4, the week plan PDF in 2E.5) use the same tokens | Matrix rows: school admin only; axe-core contrast on the colours the tests render; the `UJ-15` steps set the colours through `SetSubjectColour` in their setup, `UJ-17.S63` starts from none | 2A.8, 1B.2 |
| **2A.12** Own start and end time | An offering may have its own start and end time instead of windows; the screens that show it later (offering page, week views) take the time from the same data | `UJ-14.S25`, `E17`, `E18` | `starts_at`, `ends_at` (windows or own time, never both; the end after the start; orchestrator, 2026-12-08), real times in the clash, busy-teacher and room checks and in the placement rule | `OfferingEdit`: own time fields (to be drawn first); real times in `Modules` and the mini week grid (drawn in this slice); the own-time marks on the offering cards of `Planner`, `Browse`, `MyWeek` and `OfferingInfo` are drawn in this slice and built where each screen arrives | Go test: windows and own time together are `INVALID_ARGUMENT` | 2A.5, 2A.6, 2A.8 |
| **2A.9** Delete and archive modules | A never-offered module is deleted; an offered one is archived | `UJ-14.S23`, `E14` | `DeleteModule` (only while no offering was ever released; its drafts and the prerequisite rules naming it go with it; the code is not reused; else `FAILED_PRECONDITION`), `ArchiveModule`, `RestoreModule` (`modules.archived_at`; new and copied offerings refused); migration number from the orchestrator | *Modul löschen*, *Archivieren*, *Wiederherstellen* in `ModuleEdit`; filter *Archiviert* in `Modules` | Matrix rows: teacher own, admin all, other teacher denied | 2A.6 |
| **2A.10** Week programme | A teacher describes an offering week by week; students read it | `UJ-14.E16`, `E19`, `E20` | `offering_weeks` (one row per school week, five texts ≤ 200), `SaveWeekProgramme` in every state without a notice, copied by position in `CopyOffering` (dropped weeks named); migration number from the orchestrator | *Wochenprogramm* in `OfferingEdit` and on `OfferingInfo` (*Diese Woche*); both boards get the section first | Matrix rows: offering's teachers, admin; other teacher denied | 2A.6 |

**Exit of 2A:** security review of authoring. **Owner can test:** as admin create the epochs; as a teacher create a module, add a rule, offer it for an epoch, release it, copy it into the next epoch; as admin see the catalog.

### Milestone 2B: Plan and Enrol

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2B.1** Week planner | A student picks one offering per time window | `UJ-15.S1`, `S3`, `S4`, `S24`, `UJ-14.S11`, `E22` | `epoch_plans` (`DRAFT`, band copied), `enrolments`, `GetPlan`, `Enrol` with `replace_enrolment_id`, `Withdraw` inside the window, WS meter rule (waiting enrolments not counted); `0110_plans_enrolments` | `/plan` (`Planner`: radio group per window with *Frei lassen*, day tabs under 900 px, pre-window state, workload band) | Vitest for the plan store | 2A.5, 2A.11 |
| **2B.2** Search list | A student finds modules by search and filters | `UJ-15.S5`, `S6`, `S7`, `S8`, `E8`, `UJ-14.S7`, `UJ-14.E23` | `SearchOfferings` (plain filtered query, all matches) | `/plan/search` (`Browse`: filter chips, count line, state kept in the address and on return) | — | 2B.1, 2A.8 |
| **2B.3** Offering page, remove, undo | A student reads a module and enrols or removes with undo | `UJ-15.S11`, `S25`, `UJ-14.S2`, `S21`, `S20`, `S24` | Offering page data (four blocks, topic, rules evaluated for the caller), undo of a removal, start pages with `epochs` | `/plan/offerings/:id` (`OfferingInfo`), undo toast | — | 2B.1, 2B.2, 2A.10 |
| **2B.4** Warnings wait for a decision | An enrolment with a warning is saved and waits | `UJ-15.E14`, `UJ-14.S5`, `S9`, `E11`, `S13`, `S18`, `E24`, `E25` | `personal_for_student_id` visibility in `authz` (`NOT_FOUND` for everyone outside the student's circle; every teacher reads it in plans and week grids; the other teacher reads come with 2D.12); warnings `RULE_GRADE`, `RULE_PREREQUISITE`, `RULE_AGREEMENT`, `CLASH` (real times, touching ends are no clash), `WINDOW_CLOSED` → `PENDING` with `student_note`; a window with two enrolments; withdraw a pending one | Person picker in `OfferingEdit`; *Trotzdem einschreiben* sheet with warning and note; *Wartet auf Entscheid* chips | Go table test over all warning combinations | 2B.3, 2A.3, 2A.8 |
| **2B.5** Places and the draw | Limited offerings are requested and drawn at window close | `UJ-15.S10`, `E4`, `UJ-02.S16`, `E11` (`go`), `UJ-15.S13`, `S9` | `REQUESTED` with `alternative_offering_id`, draw job at window close per limited offering (`sha256(seed ‖ offering_id ‖ student_id)`), `draw_runs`, `WAITLISTED`, moves to alternatives, notices; `0112_epochs_draw` | *Platz anfragen* with alternative in `OfferingInfo`; result chips | Determinism test on three clones; clock-driven window close | 2B.4, 1A.9 |
| **2B.6** Overview, waitlist, over the maximum | The office sees the enrolment state and helps where places are short | `UJ-17.S38`, `S39`, `UJ-02.S9`, `UJ-17.S68` | `EnrolmentAdminService`: overview, `AddToWaitlist`, enrol over the maximum (`CAPACITY`), promotion when a place frees (`cancel_reason PROMOTED`); `0114_epochs_staff_enrolments` | `/modules/enrolments` (`Enrolments`), actions in `OfferingDetail` | — | 2B.5 |
| **2B.7** Submit; guardians; privacy | A plan is submitted and changed; guardians act for children without a login | `UJ-15.E5`, `E7` (`go`), `UJ-13.S2`, `UJ-17.S32` | `SubmitPlan`; a change returns a submitted plan to `DRAFT` and tells the coach (a confirmed plan is binding, 2D.6); guardian acting for a child without a login; read-only for others | `Planner` submitted state, child switcher, read-only state | Matrix rows: student, guardian (custody, info-only), stranger | 2B.4, 2B.6 |
| **2B.8** Trial participation | A student takes part on trial and can turn it into an enrolment | `UJ-15.S29`, `S26`, `S22` | `enrolments.trial`, warning `TRIAL`, no WS, no draw, convert | *Schnuppern* action and marks in `OfferingInfo`, `Planner`, `Browse` | — | 2B.5 |
| **2B.9** Own-time offerings in the plan | A clash with an own-time offering warns by real times | `UJ-15.E20`, `E22` | Clash check by real times in `Enrol` (touching ends are no clash); the planner places an own time in the windows it overlaps | the warning *Zeitfenster schon belegt* with real times in `Planner` and `OfferingInfo` | Go test on touching ends | 2B.4, 2A.12 |

**Exit of 2B:** **Owner can test (with the student tester):** plan a week on the phone, search and enrol, enrol in spite of a rule, request a limited place with an alternative, see the draw result after the window closes on the demo clock.

### Milestone 2C: Coach and Teacher Decide

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2C.1** Coachees' plans | The coach confirms, returns and tunes plans | `UJ-16.S2`, `S3`, `S4`, `E4`, `UJ-17.S23`, `UJ-15.S12` | `CoachService`: list, `ConfirmPlan` (`WORKLOAD_LOW` with reason), `ReturnPlan` (`coach_note`), target band | `/coachees` (`CoachPlans`: list, detail view with pinned *Plan bestätigen*) | — | 2B.7, 2A.3 |
| **2C.2** Decide pending enrolments | The teacher or coach accepts or rejects, live | `UJ-16.S1`, `S7`, `S8`, `E1` (`go`), `E2`, `E3` | `DecideEnrolment` (comment required on reject; full offering → `WAITLISTED`), `TeacherService` (week, to-do counts, participants); `0117_epochs_decisions` | `/start` for teachers (`TeacherWeek`), decision card in `CoachPlans`, `TeacherModule` | Matrix: only the offering's teacher, the coach, the office | 2B.4, 2B.5, 2C.1 |
| **2C.4** My week | Families see the confirmed timetable | `UJ-17.S54`, `S27`, `UJ-01.S13`, `UJ-02.E6`, `UJ-15.S15`, `UJ-17.E38` | Week projection (states, fixed blocks), live rights change for info-only; `TIME_WINDOW_IN_USE` warning on `SaveTimeWindows` when an in-use window's time changes (reason, audit row, notices per PROFILES §3) | `/start` for students and guardians (`MyWeek`: *Als Nächstes*, day list on phones, tabs *Woche · Abschlüsse · Auswertung*) | — | 2C.1, 2C.2, 2A.8 |
| **2C.3** On behalf | Staff enrol for a student, marked and audited | `UJ-16.S6`, `S25`, `UJ-17.S35`, `S36`, `E27`, `UJ-02.S2` | `Enrol` on behalf (`entered_by`), decider's own entry accepted in the same call, secretary's stays `PENDING` | Acting-for state of `Planner`; office decision in `OfferingDetail` | — | 2C.2, 1B.3 |
| **2C.5** Who is missing | The office and coaches see who has no confirmed plan; reminders go out | `UJ-02.S5`, `UJ-17.S26`, `S52`, `S53`, `UJ-15.S30`, `S14` | `SendPlanReminder` (school admin; draft or no plan → family, submitted → coach; once per key; `plan_reminders`, `0118_epochs_plan_reminders`), `PlanFacts` (core interface, implemented by `epochs`: the dashboard's enrolment card and figures, a student's band and plan on her person page, the follow-up of a coach move), the default epoch of a plan stays the one being enrolled in until it starts | `Enrolments` reminder button and its note, `Dashboard` row *ohne bestätigten Epochenplan* and epoch card, `PersonDetail` with band and plan link | Matrix row `SendPlanReminder`: school admin only | 2C.1 |
| **2C.9** Decisions seen by the teacher | Steps of 2A.6, 2B.1, 2B.4, 2B.5 and 2B.8 that also assert a decision of 2C.2 or the teacher's `TeacherModule` | `UJ-15.S28`, `UJ-02.S15`, `E4`, `UJ-15.E1`, `S2`, `UJ-14.S12` | Mostly tests; plus an audit row per decision (`ENROLMENT_ACCEPTED`/`REJECTED`), a second teacher's modules in *Meine Module* (not editable; offerings that are cancelled do not count), requests, waiting count and *Teilnehmende* on its released offerings; the draw confirms requests that fit the places without a lottery (no `draw_runs` row, the notice of an accepted enrolment), places are *settled* by a draw run or by a closed window with no request left (one rule for late acceptance, promotion and `AddToWaitlist`, `Offering.lottery`, `Offering.drawn`), `AddToWaitlist` refuses `not_full` while a place is free | — | — | 2C.2, 2B.8 |
| **2C.10** Decisions and coach actions seen in the week | Steps of 2A.2, 2B.4, 2B.6, 2C.1 and 2C.3 that also assert a decision of 2C.2 or the family's `MyWeek` | `UJ-14.S19`, `UJ-17.E17`, `UJ-15.E3`, `UJ-16.S5`, `UJ-02.S10`, `UJ-16.E10` | Mostly tests; plus *Einschreibung zurückziehen* for a pending enrolment on the offering page and the `TeacherModule` participant rows at 320 px; the optional note of the coach on `ConfirmPlan` (`coach_note`, shown in the planner and carried in the notice), the *Ersatz: …* / *Warteliste · an Coach* marks and the draw status line on the waitlist of the offering page (`Participant.moved_to`, `Participant.drawn`) | — | — | 2C.3, 2C.4 |

**Exit of 2C:** security review of decisions and on-behalf actions. **Owner can test:** as coach accept and reject pending enrolments with the child, send a plan back with a note, confirm it; as guardian see *Meine Woche* of the child.

### Milestone 2D: Self Modules, Changes, Cancellations, Week Plans for Coaches and Teachers, Time Grids and Kinds, Levels by Hand and Unlocked Grids, Requests, Coach Deputies, Year Planning, Series and Workload Targets

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2D.1** Self modules | A student proposes a self module; the coach decides | `UJ-02.S3`, `UJ-15.S21`, `S23`, `E10`, `UJ-16.E5`, `UJ-15.S16` | `self_modules` (`PROPOSED → REVISION_REQUESTED → APPROVED`, `decision_comment`), counts WS, occupies its window (a pick into it is a `CLASH`); `SelfModuleService`; the proposals waiting for the coach in `GetTeacherWeek`; `GetWeekGrid.now` so that *Als Nächstes* lists only what has not started; `0119_epochs_self_modules` | `/plan/self-module` (`SelfModule`), `/coachees/self-modules/:id` (`SelfModuleReview`); self modules in `Planner`, `MyWeek`, `CoachPlans` and the *Zu erledigen* of `TeacherWeek` | Go tests: notices, window clash, deny rows | 2C.1, 2C.2, 2C.4 |
| **2D.2** Change a released offering | A teacher or the admin changes an offering with enrolments; all are told | `UJ-14.E12`, `E13`, `UJ-17.S47`, `S55` | `UpdateOffering` in any state with notices (old → new, message), clash warnings in plans, maximum below confirmed (`CAPACITY` with reason), window change of an epoch | Effect line in `OfferingEdit`, `Epochs`; clash state in `Planner`, `CoachPlans` | Go test: three groups notified once each | 2C.2, 1B.3 |
| **2D.3** Cancel and move | Offerings are cancelled and students moved, with notices; a raised maximum fills from the waitlist | `UJ-17.S40`, `E18`, `S37`, `E43` | `CancelOffering` with enrolments for the school admin (`OFFERING_CANCELLED`, `EPOCH_STARTED` warning with reason, `preview`; a teacher's cancel with enrolments is a request to the school admin (2D.5), and `only_if_empty` holds any cancel of an offering with enrolments back with the count), `MoveEnrolment` (`MOVED`, the targets in `GetOfferingEnrolmentsResponse.move_targets`), `UpdateOffering` that raises or removes the maximum promotes the waitlist (`offerings.Places`, implemented by `plans`); offerings with only a minimum in the enrolment overview | Cancel and move panels in `OfferingDetail`, cancel in `Enrolments`; the school admin's *Lehrperson wechseln* drawn on `OfferingEdit` | Go tests: notices once each, promotion, deny rows | 2B.6, 2C.2, 2C.4 |
| **2D.4** Requests to the rule owner | Story, acceptance criteria, tests and definition of done: [#11](https://github.com/helios57/schulkern/issues/11) | `UJ-15.E2`, `E27`, `UJ-16.S24`, `UJ-17.S45`, `S46`, `E21` | — | — | — | 2C.2, 2C.4, 2D.3 |
| **2D.5** Several students at once | Story, acceptance criteria, tests and definition of done: [#12](https://github.com/helios57/schulkern/issues/12) | `UJ-17.S57`, `E29`, `S66`, `E37`, `S41` (the promotion after an approved removal), `UJ-14.E4` | — | — | — | 2C.3, 2D.4, 2D.10, 2D.13 |
| **2D.6** Confirmed plan is binding | A plan the coach confirmed cannot be changed by the student or a guardian (owner, 2026-12-10) | `UJ-15.S37`, `E26` | Every command of the student or a guardian that changes the enrolments or self modules of a confirmed plan (`Enrol`, `Withdraw`, `SetAlternative`, `ConvertTrial`, `ProposeSelfModule`, `ResubmitSelfModule`) answers `FAILED_PRECONDITION` `plan_confirmed` under the plan lock; on behalf and `ReturnPlan` unchanged | Read-only `Planner`, `Browse`, `OfferingInfo` and `SelfModule` with the hint to ask the coach | Go tests: each refused command for the student and the guardian, nothing changed and nobody told; on behalf stays confirmed; after `ReturnPlan` a change works | 2C.1, 2D.1 |
| **2D.7** Follow-ups of 2C and 2D | A choice without a fixed time is removed in the planner like any other; the follow-ups of milestone 2C and slice 2D.6 | `UJ-15.S36`, `UJ-17.E40` | `GetOfferingEnrolments.draw_result`: the counts of the draw run (confirmed and waitlisted from `draw_runs`, the moved count and the alternatives' titles as the run stored them, `0120_epochs_draw_moved`), unchanged by later promotions, removals and new picks; `ProposeSelfModule` and `ResubmitSelfModule` answer `plan_confirmed` before `epoch_over` and the window | *Entfernen* with *Rückgängig* under *Ohne feste Zeit* in `Planner`; the toast goes once a plan is bound; no hint to ask the coach once the epoch is over (`Planner`, `Browse`, `OfferingInfo`, `SelfModule`); a pick on behalf that replaces a choice shows no clash with it; the status line of the draw in `OfferingDetail` from `draw_result` | Go tests: the draw result stays after a removal; the guardian's refused `SetAlternative`, `ConvertTrial` and `ResubmitSelfModule`; the self-module refusal order | 2D.6 |
| **2D.8** Follow-ups of 2D.1, 2D.2 and 2D.7 | The school admin decides a self module like the coach; a self module in a window another choice holds is a warning; a staff proposal names the staff member; the follow-ups of slices 2D.1, 2D.2 and 2D.7 | `UJ-16.E20`, `UJ-17.E41`, `E42` | `GetSelfModule`, `GetPlan` and `GetWeekGrid` find an epoch of any school year by its ID (a self module of an earlier year reads, a decision on it answers `epoch_over`); the capacity override in its own columns (`0122_epochs_capacity_override`), the *Ausnahme* mark while a release override exists or the confirmed students are more than the maximum; a hand-over that swaps the two teachers tells both, a sole new teacher teaches it without "auch", a locked account cannot take an offering (`FAILED_PRECONDITION` `teacher_locked`); a teacher added or removed who coaches or is a guardian of an enrolled student also gets the change | *Vorschlag entscheiden* in `SelfModule`, the school admin's `SelfModuleReview` with the way back to the plan and the clash warning; no *Rückgängig* on behalf for a pending enrolment, and none after the plan was bound or the window closed (`Planner`, `Browse`, `OfferingInfo`); one idempotency key per attempt on `SelfModule` and `SelfModuleReview`; the reason of a refused hand-over in `OfferingEdit` | Go tests: a self module of an earlier year, the capacity mark after a cancellation, the release override kept, the swap, the locked teacher, the coach-teacher told twice | 2D.7 |
| **2D.9** Week plans for coaches and teachers | Story, acceptance criteria, tests and definition of done: [#4](https://github.com/helios57/schulkern/issues/4) | `UJ-16.S30`, `E21`, `S31`, `E22` | — | — | — | 2D.8, 2C.1, 2C.2 |
| **2D.12** Every teacher reads every student's school data | Story, acceptance criteria, tests and definition of done: [#5](https://github.com/helios57/schulkern/issues/5) | `UJ-16.S32`, `E23` | — | — | — | 2D.9, 2B.6, 2C.2, 2D.3 |
| **2D.10** Time grids per site and level | Story, acceptance criteria, tests and definition of done: [#9](https://github.com/helios57/schulkern/issues/9) | `UJ-17.S69`, `E44`, `E50`, `UJ-14.S26`, `UJ-15.S38`, `E28` | — | — | — | 2D.9, 1B.2, 2A.12, 1D.16 |
| **2D.15** A child's level by hand | Story, acceptance criteria, tests and definition of done: [#25](https://github.com/helios57/schulkern/issues/25) | `UJ-17.S76`, `E54` | — | — | — | 2D.10, 1D.16 |
| **2D.13** Another level for one student | Story, acceptance criteria, tests and definition of done: [#24](https://github.com/helios57/schulkern/issues/24) | `UJ-16.S33`, `UJ-17.S75`, `UJ-16.E24`, `UJ-16.E25`, `E26` (`go`) | — | — | — | 2D.10, 2D.9 |
| **2D.11** Kinds per grid and their colours | Story, acceptance criteria, tests and definition of done: [#10](https://github.com/helios57/schulkern/issues/10) | `UJ-17.S70`, `E45`, `UJ-14.S27`, `UJ-15.S39` | — | — | — | 2D.10, 2A.11 |
| **2D.16** Every teacher reads a student's person page | Story, acceptance criteria, tests and definition of done: [#28](https://github.com/helios57/schulkern/issues/28) | `UJ-17.S78`, `E55`, `E56` | — | — | — | 2D.9, 2D.12, 1A.10 |
| **2D.17** Another level's offerings by grade | Story, acceptance criteria, tests and definition of done: [#89](https://github.com/helios57/schulkern/issues/89) | `UJ-17.S79`, `UJ-16.E27`, `UJ-17.E57`, `UJ-17.E58`, `E62` (`go`) | — | — | — | 2D.13 |
| **2D.18** Another level for several students at once | Story, acceptance criteria, tests and definition of done: [#90](https://github.com/helios57/schulkern/issues/90) | `UJ-16.S34`, `UJ-17.S80`, `UJ-16.E28` | — | — | — | 2D.17, 1A.8 |
| **2D.19** A deputy for a coach | Story, acceptance criteria, tests and definition of done: [#91](https://github.com/helios57/schulkern/issues/91) | `UJ-17.S81`, `UJ-16.S35`, `UJ-16.E29`, `UJ-17.E59`, `UJ-17.E60`, `UJ-17.E61`, `UJ-17.E106` (`go`) | — | — | — | 2D.9, 1A.8, 2D.13, 2D.15 |
| **2D.20** Class teacher and offering's teacher enrol several | Story, acceptance criteria, tests and definition of done: [#92](https://github.com/helios57/schulkern/issues/92) | `UJ-16.S36`, `UJ-16.S37`, `UJ-16.E30`, `UJ-16.S42`, `UJ-16.E34` | — | — | — | 2D.5, 2D.12 |
| **2D.21** Enrol in every epoch of the year | Story, acceptance criteria, tests and definition of done: [#93](https://github.com/helios57/schulkern/issues/93) | `UJ-17.S82`, `UJ-15.S40`, `UJ-15.E29`, `UJ-17.E63` | — | — | — | 2D.6, 2B.5 |
| **2D.22** Offering series | Story, acceptance criteria, tests and definition of done: [#94](https://github.com/helios57/schulkern/issues/94) | `UJ-14.S28`, `UJ-14.E26`, `UJ-15.S41` | — | — | — | 2D.21 |
| **2D.23** Whole-year series | Story, acceptance criteria, tests and definition of done: [#95](https://github.com/helios57/schulkern/issues/95) | `UJ-14.S29`, `UJ-14.E29`, `UJ-15.S42`, `UJ-15.E30`, `UJ-16.S38`, `UJ-16.E31` | — | — | — | 2D.22, 2D.6 |
| **2D.24** Whole-year series: one draw and a later epoch | Story, acceptance criteria, tests and definition of done: [#96](https://github.com/helios57/schulkern/issues/96) | `UJ-15.S43` (`go`), `UJ-14.S30`, `UJ-14.E28`, `UJ-16.S39`, `UJ-14.E27` | — | — | — | 2D.23, 2B.5 |
| **2D.25** Workload targets per level and per student | Story, acceptance criteria, tests and definition of done: [#97](https://github.com/helios57/schulkern/issues/97) | `UJ-17.S83`, `UJ-17.E64`, `UJ-16.S40`, `UJ-16.S41`, `UJ-16.E32`, `UJ-16.E33` | — | — | — | 2C.1, 1D.16, 2D.15 |
| **2D.26** Epochs of the next school year | Story, acceptance criteria, tests and definition of done: [#74](https://github.com/helios57/schulkern/issues/74) | `UJ-17.S85`, `E66` | — | — | — | 2A.1, 1D.19 |
| **2D.27** A coach enters her own deputy, for all or single coachees | Wish [#519](https://github.com/helios57/schulkern/issues/519) | `UJ-16.S95`, `UJ-16.S96`, `UJ-16.E85` (`go`) | — | — | — | 2D.19 |

**Exit of 2D:** **Owner can test:** move a released module to another time and see who is told; cancel an under-filled offering; ask for a removal after the window as a student whose plan is not confirmed yet and decide it as coach; see that a confirmed plan cannot be changed by the student; as coach look at a coachee's plan of an earlier epoch; as a teacher open the week plan of a student she does not coach; as admin set up a time grid for the middle level of one site and give the kinds of a grid their own labels and colours, then see them in a student's planner; as admin show the upper level's offerings to one grade of a site, and as secretary unlock them for a whole class; appoint a deputy for a coach and act as that deputy on a coachee's confirmed plan; as class teacher enrol the own class in another teacher's offering; as admin open the enrolment for the whole school year, plan a later epoch as a student, enrol in a series from a chosen epoch, as coach remove a student from a whole-year series with a reason, see one draw for a whole-year series with a maximum, and set the workload bands of a level and an individual target for one student.

### Milestone 2E: Lists, Calendar, Notification Choice, Import, Printouts, Day Sheet, Catalog by Level and Site, Travel Time

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2E.1** Participant lists and exports | Story, acceptance criteria, tests and definition of done: [#75](https://github.com/helios57/schulkern/issues/75) | `UJ-16.S9`, `S10`, `UJ-17.S42`, `E19`, `UJ-13.S3`, `UJ-17.S34` | — | — | — | 2C.2, 2B.8, 1D.1 |
| **2E.2** Calendar | Story, acceptance criteria, tests and definition of done: [#76](https://github.com/helios57/schulkern/issues/76) | `UJ-15.S18`, `S19`, `E9` (`go`), `E67`, `UJ-16.S14`, `UJ-11.S11`, `UJ-17.E39` | — | — | — | 2C.4, 2D.1, 1C.3 |
| **2E.3** Notification choice; feature off | Story, acceptance criteria, tests and definition of done: [#77](https://github.com/helios57/schulkern/issues/77) | `UJ-11.S10`, `E10`, `UJ-13.S10`, `E2` (`go`) | — | — | — | 1A.9, K4, 1C.3, 2B.4, 2B.6, 2C.2 |
| **2E.4** Catalog import | Story, acceptance criteria, tests and definition of done: [#78](https://github.com/helios57/schulkern/issues/78) | `UJ-17.S48`, `E23`, `E24`, `E67`, `E68`, `E69`, `E70` | — | — | — | 2A.7, 2A.12, 1A.4, 2D.10 |
| **2E.5** Printouts | Story, acceptance criteria, tests and definition of done: [#79](https://github.com/helios57/schulkern/issues/79) | `UJ-16.S26`, `S29`, `UJ-15.S34`, `UJ-16.E13` (`go`), `UJ-15.E23` | — | — | — | 2E.1, 2C.4, 2D.1, 2A.12 |
| **2E.5a** Phone: weekday, weekday filter and plan bar of the planner | Story, acceptance criteria, tests and definition of done: [#125](https://github.com/helios57/schulkern/issues/125) | `UJ-15.S44` | — | — | — | 2B.1, 2B.2 |
| **2E.6** Day sheet and *nicht da* marks | Story, acceptance criteria, tests and definition of done: [#80](https://github.com/helios57/schulkern/issues/80) | `UJ-17.S64`, `S65`, `E32`, `E33`, `E34` | — | — | — | 2E.1, 2A.11, 2A.12, 2B.8, 2C.2, 2D.1, 2D.11 |
| **2E.7** Denials across the epoch screens | Story, acceptance criteria, tests and definition of done: [#81](https://github.com/helios57/schulkern/issues/81) | `UJ-16.E8` (`go`), `UJ-17.E25` | — | — | — | 2E.1, 2C.5, 2D.3 |
| **2E.8** Modules and offerings of one level at one site | Story, acceptance criteria, tests and definition of done: [#128](https://github.com/helios57/schulkern/issues/128) (head of the partner school, 2026-12-17: top priority, [AGENTS §9](../AGENTS.md)) | `UJ-16.S43`, `S44`, `E35`, `E36` | — | `Modules`, `Catalog` (the choice; the catalog is open to teachers) | — | 2A.7, 2D.10, 2D.12, 2D.20 |
| **2E.9** Travel time between sites | Story, acceptance criteria, tests and definition of done: [#135](https://github.com/helios57/schulkern/issues/135) (owner, 2026-12-17) | `UJ-17.S87`, `E71`, `UJ-15.S45`, `E31`, `UJ-14.E30` | — | `SettingsSchool` (the travel time in *Standorte*) | — | 2E.8, 2D.10 |
| **2E.10** A coach enrols several coachees at once; a school without class teachers | Story, acceptance criteria, tests and definition of done: [#147](https://github.com/helios57/schulkern/issues/147) (head of the partner school, 2026-12-17, question [#134](https://github.com/helios57/schulkern/issues/134); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-16.S45`, `E37`, `UJ-17.S88`, `E72`, `E107` | — | `TeacherModule` (the coach's panel), `Classes`, `PersonDetail`, `PersonEdit` (no class teacher named where a class has none) | — | 2E.9, 2D.20 |
| **2E.11** The page of a notice, with a button that says where it leads | Wish [#509](https://github.com/helios57/schulkern/issues/509) | `UJ-11.S70` | — | — | — | 1A.9, 2C.4 |

**Exit of 2E:** **Owner can test:** print a participant list, subscribe to the family calendar on the phone, choose a daily summary, import a sample catalog.

### Milestone 2F: Completions, Self-Reflection, Weekly Reflection, Time Log, Individual Goals, Trial and Removal by the Coach, Completion States and Reminders, Feedback per Level, Coaching Appointments, *Modulform* and Catalog, Extra Windows

Milestone issue: [#146](https://github.com/helios57/schulkern/issues/146) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2F.1** Record completions | Story, acceptance criteria, tests and definition of done: [#139](https://github.com/helios57/schulkern/issues/139) | `UJ-02.E9`, `UJ-16.E6`, `E7`, `UJ-15.S31` | — | — | — | 2C.2, 2D.1, 2E.5 |
| **2F.2** Completion sheet | Story, acceptance criteria, tests and definition of done: [#140](https://github.com/helios57/schulkern/issues/140) | `UJ-16.E11`, `S11`, `S12` | — | — | — | 2F.1, 2D.1 |
| **2F.3** Completions and self-reflection for the student | Story, acceptance criteria, tests and definition of done: [#141](https://github.com/helios57/schulkern/issues/141) | `UJ-15.S20`, `S27`, `E12`, `E15`, `E16` (`go`), `UJ-02.S7` | — | — | — | 2F.1, 2F.2, 2D.1 |
| **2F.4** Weekly and epoch reflection; time log | Story, acceptance criteria, tests and definition of done: [#142](https://github.com/helios57/schulkern/issues/142) | `UJ-15.S32`, `E17` (`go`), `S33`, `E18`, `S35`, `E19` | — | — | — | 2F.3, 2D.1, 2E.5 |
| **2F.5** Individual learning goals | Story, acceptance criteria, tests and definition of done: [#143](https://github.com/helios57/schulkern/issues/143) | `UJ-16.S28`, `E15` (`go`), `E16`, `E17`, `E18`, `E19` | — | — | — | 2F.2, 2F.3 |
| **2F.6** Goal of a child without a plan | Story, acceptance criteria, tests and definition of done: [#144](https://github.com/helios57/schulkern/issues/144) | `UJ-15.E21`, `E24`, `E25`, `UJ-16.E12` | — | — | — | 2F.4 |
| **2F.7** Completions seen by the student | Story, acceptance criteria, tests and definition of done: [#145](https://github.com/helios57/schulkern/issues/145) | `UJ-16.S13`, `S23`, `S21` | — | — | — | 2F.3 |
| **2F.8** Trial and removal by the coach | Story, acceptance criteria, tests and definition of done: [#159](https://github.com/helios57/schulkern/issues/159) (head of the partner school, 2026-12-18, wish [#158](https://github.com/helios57/schulkern/issues/158); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-16.S46`, `S47`, `S48`, `S49` (`go`), `E38`, `E39` | — | — | — | 2C.9, 2D.6, 2D.19, 2D.23, 2D.25, 1A.9 |
| **2F.9** Completion states, upgrade, *Bitte abmelden* | Story, acceptance criteria, tests and definition of done: [#167](https://github.com/helios57/schulkern/issues/167) (head of the partner school, 2026-12-18, wish [#163](https://github.com/helios57/schulkern/issues/163); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-16.S50`, `S51`, `E40`, `E41` (`go`) | — | — | — | 2F.2, 2F.7, 2F.8 |
| **2F.9a** The block *Ohne feste Zeit* above the week grid | Wish [#179](https://github.com/helios57/schulkern/issues/179), `REQ-CUST-ACAD-053` | `UJ-15.S48`, `E35` | — | — | — | 2F.9 |
| **2F.9b** Demo levels and time grids for both sites | Wish [#166](https://github.com/helios57/schulkern/issues/166), `REQ-TECH-QA-012` | `UJ-13.S17` | — | — | — | 2F.9a |
| **2F.9c** Coaching settings of a time grid | Story, acceptance criteria, tests and definition of done: [#348](https://github.com/helios57/schulkern/issues/348) (head of the partner school, 2026-12-21, wish [#176](https://github.com/helios57/schulkern/issues/176)) | `UJ-17.S90`, `E74` | — | — | — | 2F.9b |
| **2F.9d** The coach enters a coaching appointment, the family sees it | Story, acceptance criteria, tests and definition of done: [#349](https://github.com/helios57/schulkern/issues/349) | `UJ-16.S56`, `E46`, `E47`, `UJ-15.S49`, `E36` | — | — | — | 2F.9c |
| **2F.9e** Group appointments, repetition, changes from a day on, limits, coachees without coaching | Story, acceptance criteria, tests and definition of done: [#350](https://github.com/helios57/schulkern/issues/350) | `UJ-16.S57`, `S58`, `S59`, `E48` | — | — | — | 2F.9d |
| **2F.9f** Demo data ready to test: grid of the *Oberstufe*, colours, coaching | Wish [#217](https://github.com/helios57/schulkern/issues/217), `REQ-TECH-QA-011`, `-012` | `UJ-13.S18`, `S19`, `S20` | — | — | — | 2F.9e, 2F.9b |
| **2F.9g** Why nobody can be enrolled | Story, acceptance criteria, tests and definition of done: [#360](https://github.com/helios57/schulkern/issues/360) | `UJ-17.E101` | — | — | — | 2D.5, 2D.13 |
| **2F.9h** A level by hand from a day on | Story, acceptance criteria, tests and definition of done: [#361](https://github.com/helios57/schulkern/issues/361) | `UJ-17.S101`, `E102` | — | — | — | 2D.15, 2D.25, 2F.9e |
| **2F.9i** Two admins on one settings card: *Arten*, who also sees a grid, coaching settings, weekly hours | Story, acceptance criteria, tests and definition of done: [#364](https://github.com/helios57/schulkern/issues/364) (the part of `epochs`) | `UJ-17.E117`, `E118` | — | — | — | 1D.25, 2F.9h |
| **2F.10** Late entries with reminders, notices per epoch, *Eltern benachrichtigen* | Story, acceptance criteria, tests and definition of done: [#168](https://github.com/helios57/schulkern/issues/168) (head of the partner school, 2026-12-18, wish [#163](https://github.com/helios57/schulkern/issues/163); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-16.S52`, `UJ-15.S46`, `E32`, `UJ-16.S55`, `E45`, `E61`, `E62`, `UJ-17.S91`, `E91` | — | — | — | 2F.9, 1A.9 |
| **2F.11** Weekly and epoch reflection with the school's questions | Story, acceptance criteria, tests and definition of done: [#169](https://github.com/helios57/schulkern/issues/169) (head of the partner school, 2026-12-18, wish [#164](https://github.com/helios57/schulkern/issues/164); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-15.S47`, `E33`, `E34` (`go`), `UJ-17.S94`, `E94`, `E95` | — | — | — | 2F.4, 2F.6 |
| **2F.12** Evaluation per level and offering feedback | Story, acceptance criteria, tests and definition of done: [#170](https://github.com/helios57/schulkern/issues/170) (head of the partner school, 2026-12-18, wish [#165](https://github.com/helios57/schulkern/issues/165); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-17.S89`, `E73`, `UJ-16.S53`, `E42`, `E43`, `E60` | — | — | — | 2F.10, 2D.25, 1D.16 |
| **2F.13** Year summary of an offering | Story, acceptance criteria, tests and definition of done: [#171](https://github.com/helios57/schulkern/issues/171) (head of the partner school, 2026-12-18, wish [#165](https://github.com/helios57/schulkern/issues/165); top priority, [AGENTS §9](../AGENTS.md)) | `UJ-16.S54`, `E44` | — | — | — | 2F.12 |
| **2F.14** *Modulform*, the *Modulform Angebot*, the *Art* at the module | Wish [#184](https://github.com/helios57/schulkern/issues/184), `REQ-CUST-ACAD-007`, `-039` | `UJ-14.S33`, `S34`, `E33`, `E36`, `E37`, `E38`, `UJ-15.S57`, `UJ-16.S66`, `UJ-17.S96`, `E97` | — | — | — | 2D.11, 2F.9e |
| **2F.15** Find and edit an offering | Wish [#354](https://github.com/helios57/schulkern/issues/354), `REQ-CUST-ACAD-007` | `UJ-14.S35`, `E34` | — | — | — | 2F.14 |
| **2F.16** Module catalog by epoch | Wish [#357](https://github.com/helios57/schulkern/issues/357), `REQ-CUST-ACAD-007` | `UJ-14.S36`, `E35` | — | — | — | 2F.15 |
| **2F.17** Timetable of all offerings of an epoch | Wish [#356](https://github.com/helios57/schulkern/issues/356), `REQ-CUST-ACAD-059` | `UJ-16.S67`, `UJ-15.S58`, `E57`, `UJ-17.S98`, `S182`, `E96` | — | — | — | 2F.15 |
| **2F.18** An extra window for what overlaps no window of the grid | Wish [#215](https://github.com/helios57/schulkern/issues/215), `REQ-CUST-ACAD-064` | `UJ-15.S61`, `S63`, `E61`, `E63`, `E64`, `UJ-16.S70` | — | — | — | 2F.9e |
| **2F.19** Offerings of another time grid are marked | Wish [#214](https://github.com/helios57/schulkern/issues/214), `REQ-CUST-ACAD-065` | `UJ-15.S62`, `E62`, `UJ-16.S71` | — | — | — | 2F.18 |
| **2F.20** The teacher's timetable opens its offerings and coaching appointments | Issue [#355](https://github.com/helios57/schulkern/issues/355), `REQ-CUST-ACAD-053` | `UJ-16.S72`, `E72` | — | — | — | 2F.18 |
| **2F.21** A new offering starts on a grid the teacher's students use | Wish [#354](https://github.com/helios57/schulkern/issues/354), `REQ-CUST-ACAD-038` | `UJ-14.S40` | — | — | — | 2F.14 |
| **2F.22** A module that begins over noon has its window; a changed demo person keeps nothing | Issues [#215](https://github.com/helios57/schulkern/issues/215), [#425](https://github.com/helios57/schulkern/issues/425), `REQ-CUST-ACAD-064`, `REQ-TECH-QA-012` | `UJ-02.S100`, `E100` | — | — | — | 2F.17, 2F.18 |
| **2F.23** Who of the family enrols is a setting of each level | Issue [#423](https://github.com/helios57/schulkern/issues/423), `REQ-CUST-ACAD-085` | `UJ-02.S101`, `S102`, `S103`, `E101` | — | — | — | 2F.13, 8A.3 |
| **2F.24** A text of her own in the study time | Issue [#426](https://github.com/helios57/schulkern/issues/426), `REQ-CUST-ACAD-086` | `UJ-02.S104`, `S105`, `S106`, `E104` | — | — | — | 2F.17 |
| **2F.25** The list of an epoch, the replacement chosen and her own marks in the timetable | Issues [#428](https://github.com/helios57/schulkern/issues/428), [#429](https://github.com/helios57/schulkern/issues/429), [#430](https://github.com/helios57/schulkern/issues/430), `REQ-CUST-ACAD-087` | `UJ-02.S107`, `S108`, `S111` | — | — | — | 2F.17 |
| **2F.26** The *Modulform* is chosen at the offering | Issue [#427](https://github.com/helios57/schulkern/issues/427), `REQ-CUST-ACAD-088` | `UJ-02.S112`, `S113`, `E106` | — | — | — | 2F.14 |
| **2F.27** The menu marks one entry; the arrow back leads to the page she came from | Issues [#431](https://github.com/helios57/schulkern/issues/431), [#432](https://github.com/helios57/schulkern/issues/432), `REQ-TECH-RPC-008` | `UJ-02.S109`, `S110`, `E105` | — | — | — | 2F.17 |
| **2F.28** Who is free in each time window | Story, acceptance criteria, tests and definition of done: [#443](https://github.com/helios57/schulkern/issues/443) | `UJ-02.S114`, `S115`, `E107` | — | — | — | 2F.17, 2F.18 |
| **2F.29** Priority of grades for limited places | Story, acceptance criteria, tests and definition of done: [#444](https://github.com/helios57/schulkern/issues/444) | `UJ-02.S116`, `S117`, `E108` | — | — | — | 2B.5, 2F.23 |
| **2F.30** Coaching windows and a colour of a grid, an exception only at the child it is about | Story, acceptance criteria, tests and definition of done: [#484](https://github.com/helios57/schulkern/issues/484) | `UJ-17.S150`, `UJ-16.S85`, `S86`, `S87`, `S92` | — | — | — | 2F.9e, 2F.20 |
| **2F.31** A target from an epoch on | Story, acceptance criteria, tests and definition of done: [#485](https://github.com/helios57/schulkern/issues/485) | `UJ-16.S89`, `S90`, `E83` | — | — | — | 2D.25 |
| **2F.32** Whose module it is, and where a click leads | Story, acceptance criteria, tests and definition of done: [#488](https://github.com/helios57/schulkern/issues/488) | `UJ-14.S41`, `S42`, `S43`, `UJ-15.S70`, `S71` | — | — | — | 2F.17, 2F.25 |
| **2F.33** Who is not at the school is not free | Wish [#514](https://github.com/helios57/schulkern/issues/514) | `UJ-02.S119` | — | — | — | 2F.28, 5B.3 |
| **2F.34** The offerings of a module by epoch, and an epoch copied with its enrolments | Story, acceptance criteria, tests and definition of done: [#559](https://github.com/helios57/schulkern/issues/559) | `UJ-14.S45`, `S46`, `E39` (`go`), `UJ-17.S216`, `S217`, `S218`, `S219`, `E218` (`go`), `E219` (`go`), `E220` (`go`), `E221` (`go`), `E222` (`go`), `E223` (`go`) | — | — | — | 2F.32, 2D.26 |
| **2F.35** Special days with their own offerings (step 1 of 2) | Story, acceptance criteria, tests and definition of done: [#562](https://github.com/helios57/schulkern/issues/562) | `UJ-17.S230`, `S231`, `S232`, `S233`, `S234`, `S235`, `E230` (`go`), `E231` (`go`), `E232` (`go`), `E233` (`go`), `E234` (`go`), `E235` (`go`), `E236` (`go`), `E237` (`go`), `E238` (`go`) | — | — | — | 2F.34 |
| **2F.36** A teacher marks *nicht da* for the own site and level | Wish [#561](https://github.com/helios57/schulkern/issues/561), `REQ-CUST-ACAD-035` | `UJ-17.S220`, `E224` | — | — | — | 2E.6, 9B.5 |

**Exit of 2F** ([#186](https://github.com/helios57/schulkern/issues/186), [#187](https://github.com/helios57/schulkern/issues/187)): security review of completions. **Owner can test:** as teacher fill a completion sheet with *LK oder Produkt fehlt* and then an upgrade, and report a wrong enrolment with *Bitte abmelden*; as student rate the learning goals, fill in a weekly reflection and the epoch reflection, and get the one notice when the epoch's completions are recorded; as the school admin set the evaluation per level and, as teacher, write a feedback and a year summary for a child on a feedback level (the *Mittelstufe* at the partner school).

### Milestone 2G: Reports, School Statistics and Real-Size Seed

Milestone issue: [#210](https://github.com/helios57/schulkern/issues/210) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2G.1** Epoch report on screen | Story, acceptance criteria, tests and definition of done: [#188](https://github.com/helios57/schulkern/issues/188) | `UJ-02.S8`, `UJ-15.E11`, `E13`, `S17`, `E6`, `UJ-16.S22`, `UJ-15.S68` | — | — | — | 2F.2, 2D.1, 2B.8, 2D.3, 2F.3, 2F.9, 2F.12, 2F.14 (*Angebot*, 0 WS) |
| **2G.2** Year report and PDFs | Story, acceptance criteria, tests and definition of done: [#189](https://github.com/helios57/schulkern/issues/189) | `UJ-02.S11`, `S12`, `E10` (`go`), `E12`, `E13`, `E15`, `UJ-15.S69` | — | — | — | 2G.1, 2E.1 |
| **2G.3** Coach statistics | Story, acceptance criteria, tests and definition of done: [#190](https://github.com/helios57/schulkern/issues/190) | `UJ-16.S15`, `S16`, `S19`, `S20`, `E9`, `UJ-16.S76` | — | — | — | 2G.1, 2G.2 |
| **2G.4** Coach PDFs | Story, acceptance criteria, tests and definition of done: [#191](https://github.com/helios57/schulkern/issues/191) | `UJ-16.S17`, `S18`, `UJ-16.S77` | — | — | — | 2G.2, 2G.3 |
| **2G.5** Real-size seed | Story, acceptance criteria, tests and definition of done: [#192](https://github.com/helios57/schulkern/issues/192) | `UJ-13.S8` | — | — | — | 2B.2, 2B.6, 2F.2, 2F.9f, 2G.1, 2G.3 |
| **2G.6** School statistics, a teacher's year list, modules that do not count | Story, acceptance criteria, tests and definition of done: [#193](https://github.com/helios57/schulkern/issues/193) | `UJ-17.S56`, `UJ-16.S27`, `E14` (`go`), `UJ-14.S22`, `E15`, `UJ-17.S108`, `S109` | — | — | — | 2G.3, 2G.4, 2F.12 |
| **2G.7** Evaluations: filter, details at the child, *Ziel* on paper, the year evaluation | Story, acceptance criteria, tests and definition of done: [#486](https://github.com/helios57/schulkern/issues/486) | `UJ-17.S151`, `UJ-16.S88`, `S91`, `UJ-02.S118` | — | — | — | 2G.2, 2G.3, 2G.4, 2G.6 |

**Exit of 2G, which is the exit of Phase 2 (owner, 2026-12-12; [#194](https://github.com/helios57/schulkern/issues/194)):** the steps of Phase 2 green in `alone-epochs`, the steps of the finished Phase 1 slices still green in `core-only`; security review of the statistics and PDFs (coach, teacher's year list and admin scope); the code review and the security review on the phase diff, recorded in Status; roll-out; Phase 2 is offered to the users as the first test version. **Owner can test:** read the epoch report on screen, open the year report and the coach statistics, print the group overview, and a full epoch cycle on the test instance (teacher creates and releases, student plans and enrols, coach decides and confirms, draw, timetable, completion, self-reflection, epoch report as PDF). The owner accepts the build and approves it for the school's installation, which then sets the new image reference ([ADR-25](DECISIONS.md)); the school imports its real roster and its module catalog.

### Milestone 2H: Surveys

Milestone issue: [#212](https://github.com/helios57/schulkern/issues/212) (its slices as sub-issues in the order of the board).

Owner, 2026-12-08 (`MUST`, [AGENTS §9](../AGENTS.md)). Proto `epochs.v1` (`SurveyService`); no minimum number of answers (owner, 2026-12-08: results are visible whatever the count); boards `SurveyAdmin`, `SurveyAnswer`, `SurveyResults`. Anonymity rules: `REQ-CUST-ACAD-032`; tables: [DATA-MODEL §4](architecture/DATA-MODEL.md).

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2H.1** Offering survey | Story, acceptance criteria, tests and definition of done: [#207](https://github.com/helios57/schulkern/issues/207) | `UJ-19.S14`, `S15`, `S16`, `E13`, `E14`, `E15`, `S40`, `S41`, `E40`, `E41` (`go`), `E42` | — | — | — | 2B.8, 2D.1, 1D.1 |
| **2H.2** Coach survey | Story, acceptance criteria, tests and definition of done: [#208](https://github.com/helios57/schulkern/issues/208) | `UJ-19.S17`, `S18`, `E17`, `E18`, `E35`, `E43` | — | — | — | 2H.1 |
| **2H.3** Survey form limits | Story, acceptance criteria, tests and definition of done: [#209](https://github.com/helios57/schulkern/issues/209) | `UJ-19.E31` | — | — | — | 2H.1 |

**Exit of 2H:** its steps green in `alone-epochs`; security review of the survey anonymity. **Owner can test:** open the survey, answer as a student, read the results as a teacher after closing.

## 6a. Phase 3: Finance and Meals

What the phase delivers and its exit are in [§9](#9-later-phases). Two features, `meals` and `finance`, each alone and both together: Playwright projects `alone-meals`, `alone-finance` and `all` (`UJ-05.S1`, `S19`, `S41` and `E41` need both), each with its phone project. Protos `meals.v1` and `finance.v1`; the core gets `billable_lines` (3A.1) and the pairing of shared devices (3A.5). The boards are drawn ([design/README §6](../design/README.md)). A step without `(screens: …)` is a Go test.

### Milestone 3A: Lunch

Milestone issue: [#220](https://github.com/helios57/schulkern/issues/220) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **3A.1** Lunch subscription, a day cancelled, *Kulanz* | Story, acceptance criteria, tests and definition of done: [#319](https://github.com/helios57/schulkern/issues/319) | `UJ-03.S11`, `E16` | — | — | — | 1A.1, 1A.9, 1B.1 |
| **3A.2** Meal weekdays per site, billing per month, a single extra meal | Story, acceptance criteria, tests and definition of done: [#320](https://github.com/helios57/schulkern/issues/320) | `UJ-03.S12`, `E12`, `S16` | — | — | — | 3A.1 |
| **3A.3** Reduction in percent, a start and an end inside a period | Story, acceptance criteria, tests and definition of done: [#321](https://github.com/helios57/schulkern/issues/321) | `UJ-03.S13`, `E14`, `S15`, `S17`, `E18`, `E19` | — | — | — | 3A.2, 5B.1 |
| **3A.4** Weekly menu with allergens, staff and guest meals | Story, acceptance criteria, tests and definition of done: [#322](https://github.com/helios57/schulkern/issues/322). Before the first use of `meals` by a real school (not the demo): one label is still missing | `UJ-03.S5`, `S9`, `E17`, `S40`, `E40` (`go`) | — | — | — | 3A.2 |
| **3A.5** Paired kitchen tablet | Story, acceptance criteria, tests and definition of done: [#323](https://github.com/helios57/schulkern/issues/323) | `UJ-11.S6`, `E6` (`go`), `E26`, `E27`, `E28` | — | — | — | 3A.2 |
| **3A.6** Billable meals as CSV without `finance` | Story, acceptance criteria, tests and definition of done: [#324](https://github.com/helios57/schulkern/issues/324) | `UJ-03.E11` | — | — | — | 3A.3, 2E.1 |
| **3A.7** One-time import of the subscriptions | Story, acceptance criteria, tests and definition of done: [#325](https://github.com/helios57/schulkern/issues/325) | `UJ-03.S14`, `E13` | — | — | — | 3A.3 |

**Exit of 3A:** all steps green, `meals` alone and without `finance`; security review of the paired tablet and of the frames the kitchen gets (no health details, address, reason or amount). **Owner can test:** subscribe a child for two weekdays, cancel a day and watch the kitchen's count fall, pair a tablet and revoke it.

### Milestone 3B: Invoices, QR-Bill, Payments and Dunning

Milestone issue: [#221](https://github.com/helios57/schulkern/issues/221) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **3B.1** Billing run with QR-bill, billing details of the school | Story, acceptance criteria, tests and definition of done: [#326](https://github.com/helios57/schulkern/issues/326) | `UJ-05.S1`, `E4` (`go`), `E8` (`go`), `S31`, `E32` | — | — | — | 3A.6, K5 |
| **3B.2** Split contracts, 5-Rappen remainder in two languages | Story, acceptance criteria, tests and definition of done: [#327](https://github.com/helios57/schulkern/issues/327) | `UJ-05.S4`, `E6` | — | — | — | 3B.1 |
| **3B.3** Billable months, first and last month, amount by hand | Story, acceptance criteria, tests and definition of done: [#328](https://github.com/helios57/schulkern/issues/328) | `UJ-05.S15`, `E19`, `E12` | — | — | — | 3B.2 |
| **3B.4** Type S addresses, SIX character set, `EUR` | Story, acceptance criteria, tests and definition of done: [#329](https://github.com/helios57/schulkern/issues/329) | `UJ-05.E11`, `E2` | — | — | — | 3B.1 |
| **3B.5** Staff meals are invoiced | Story, acceptance criteria, tests and definition of done: [#330](https://github.com/helios57/schulkern/issues/330) | `UJ-05.S19`, `E20` | — | — | — | 3B.1, 3A.4 |
| **3B.6** Credit note on an issued invoice | Story, acceptance criteria, tests and definition of done: [#331](https://github.com/helios57/schulkern/issues/331) | `UJ-05.S9`, `E3` | — | — | — | 3B.1 |
| **3B.7** `camt.054`: matching, partial payment, clearing queue | Story, acceptance criteria, tests and definition of done: [#332](https://github.com/helios57/schulkern/issues/332) | `UJ-05.S2`, `E1`, `E5` | — | — | — | 3B.1 |
| **3B.8** Cash payment at the counter | Story, acceptance criteria, tests and definition of done: [#333](https://github.com/helios57/schulkern/issues/333) | `UJ-05.S17`, `E15` | — | — | — | 3B.7 |
| **3B.9** Overpayment, credit and refund with `pain.001` | Story, acceptance criteria, tests and definition of done: [#334](https://github.com/helios57/schulkern/issues/334) | `UJ-05.S8`, `E7`, `E43` (`go`) | — | — | — | 3B.6, 3B.7 |
| **3B.10** Dunning stages and hold per debtor | Story, acceptance criteria, tests and definition of done: [#335](https://github.com/helios57/schulkern/issues/335) | `UJ-05.S11` | — | — | — | 3B.7 |
| **3B.11** Payment plan pauses dunning | Story, acceptance criteria, tests and definition of done: [#336](https://github.com/helios57/schulkern/issues/336) | `UJ-05.S6` | — | — | — | 3B.10 |
| **3B.12** Statement, salutation, batch print and email | Story, acceptance criteria, tests and definition of done: [#337](https://github.com/helios57/schulkern/issues/337) | `UJ-05.S14`, `S20`, `E21` (`go`) | — | — | — | 3B.6, 3B.10 |
| **3B.13** Accounting export (Banana CSV) | Story, acceptance criteria, tests and definition of done: [#338](https://github.com/helios57/schulkern/issues/338) | `UJ-05.S3`, `E10`, `E31` | — | — | — | 3B.6, 3B.7 |

**Exit of 3B:** all steps green, `finance` alone; the QR-bills validate against the SIX samples, a camt file reconciles idempotently and the `pain.001` file passes the schema of the Swiss Payment Standards; security review of the invoice PDFs and their URLs, the immutable documents, the refund with step-up and the emails without amounts. **Owner can test:** bill a month, open a split invoice as PDF, upload a camt file and assign a payment, print a dunning letter and a statement.

### Milestone 3C: Reports, Year End, Opening Items and Certificates

Milestone issue: [#222](https://github.com/helios57/schulkern/issues/222) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **3C.1** Overviews by payment and service month, site and level | Story, acceptance criteria, tests and definition of done: [#339](https://github.com/helios57/schulkern/issues/339) | `UJ-05.S13`, `E17` | — | — | — | 3B.7, 2E.1, 2F.9h |
| **3C.2** Year-end report with the deferral view, finance settings | Story, acceptance criteria, tests and definition of done: [#340](https://github.com/helios57/schulkern/issues/340) | `UJ-05.S12`, `E14` | — | — | — | 3C.1 |
| **3C.3** One-time import of the open items | Story, acceptance criteria, tests and definition of done: [#341](https://github.com/helios57/schulkern/issues/341) | `UJ-05.S18`, `E16`, `E24` (`go`), `E25`, `S41` | — | — | — | 3B.6, 3B.10, 3B.13, 3A.4 |
| **3C.4** Carry-over of open items at the school-year change | Story, acceptance criteria, tests and definition of done: [#342](https://github.com/helios57/schulkern/issues/342) | `UJ-05.S16`, `E18`, `S40` | — | — | — | 3C.3, 3B.13, 3C.2 |
| **3C.5** Income-based tuition | Story, acceptance criteria, tests and definition of done: [#343](https://github.com/helios57/schulkern/issues/343) | `UJ-05.S5`, `E22` (`go`) | — | — | — | 3B.2, 3C.2 |
| **3C.6** Childcare cost certificate | Story, acceptance criteria, tests and definition of done: [#344](https://github.com/helios57/schulkern/issues/344) | `UJ-05.S7`, `E23` (`go`), `S39`, `E41`, `E42`, `E44` (the last two `go`) | — | — | — | 3B.7, 3A.1, 3C.2 |

**Exit of 3C, which is the exit of Phase 3:** all steps green and every step of Phase 3 green in its projects; security review of the income declaration, the tax assessment, the certificate and the import that tells nobody; the code review and the security review on the phase diff. **Owner can test:** import the open items as CSV, open the overview of December and the year-end report, download a childcare certificate.

## 6b. Phases 4–11

The slices of the later phases, in the owner's order. What a phase delivers and its exit are in [§9](#9-later-phases); its features run alone (`alone-<feature>`) and together (`all`). The boards are drawn ([design/README §6](../design/README.md)). 5A, 5B, 5C, 6A, the slices 6B.2 to 6B.9, all of 8A but 8A.9, and 9B.5 to 9B.9, 9B.12 to 9B.22, 9B.24, 9B.25, 9B.30, 9B.40, 9B.41, 9B.42, 9B.43, 9B.44, 9B.45, 9B.46, 9B.47, 9B.48, 9B.49, 9B.50, 9B.51 and 9B.52 are built; none of the others is being built: the step gate reads their rows and asks for no test until a milestone stands under *Milestone* in Status or a slice under *Finished slices*.

### Milestone 4A: Payroll: Rates, Profiles, Monthly Run, Payslips, Payment

Milestone issue: [#223](https://github.com/helios57/schulkern/issues/223) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **4A.1** Rates of a year, employer data and the monthly pay profile | Story, acceptance criteria, tests and definition of done: [#252](https://github.com/helios57/schulkern/issues/252) | `UJ-18.S1`, `S2`, `E7`, `E2`, `E11`, `S40`, `E40` | — | — | — | 1A.1, 1B.3 |
| **4A.2** Hourly pay and withholding tax by hand | Story, acceptance criteria, tests and definition of done: [#257](https://github.com/helios57/schulkern/issues/257) | `UJ-18.S3` | — | — | — | 4A.1 |
| **4A.3** Monthly run as a draft | Story, acceptance criteria, tests and definition of done: [#262](https://github.com/helios57/schulkern/issues/262) | `UJ-18.S4`, `E3`, `E6` | — | — | — | 4A.2 |
| **4A.4** Approval, payslips and notices | Story, acceptance criteria, tests and definition of done: [#264](https://github.com/helios57/schulkern/issues/264) | `UJ-18.S5`, `S6`, `E1`, `E4`, `E9` (`go`), `E8` | — | — | — | 4A.3, K5, 1A.9, 2E.1 |
| **4A.5** Payment file, immutable runs, withholding tax list | Story, acceptance criteria, tests and definition of done: [#269](https://github.com/helios57/schulkern/issues/269) | `UJ-18.S7`, `E5`, `S8` | — | — | — | 4A.4, 3B.9 |
| **4A.6** One-time import of the pay profiles | Story, acceptance criteria, tests and definition of done: [#273](https://github.com/helios57/schulkern/issues/273) | `UJ-18.S16`, `E13`, `E14` | — | — | — | 4A.1 |

### Milestone 4B: Payroll: Corrections, Special Cases, Booking Export, Year End

Milestone issue: [#224](https://github.com/helios57/schulkern/issues/224) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **4B.1** Reference age, family allowances, manual payment | Story, acceptance criteria, tests and definition of done: [#277](https://github.com/helios57/schulkern/issues/277) | `UJ-18.S9`, `S10` | — | — | — | 4A.4, 4A.5 |
| **4B.2** Correction run | Story, acceptance criteria, tests and definition of done: [#281](https://github.com/helios57/schulkern/issues/281) | `UJ-18.S11`, `E12` | — | — | — | 4A.5 |
| **4B.3** December: 13th salary and the ALV ceiling | Story, acceptance criteria, tests and definition of done: [#285](https://github.com/helios57/schulkern/issues/285) | `UJ-18.S12`, `E21` | — | — | — | 4A.4 |
| **4B.4** Holiday pay, 13th salary in two payments, pay grade, cost centre | Story, acceptance criteria, tests and definition of done: [#290](https://github.com/helios57/schulkern/issues/290) | `UJ-18.S17`, `S23`, `E15` | — | — | — | 4B.3 |
| **4B.5** Booking export with cost centres | Story, acceptance criteria, tests and definition of done: [#294](https://github.com/helios57/schulkern/issues/294) | `UJ-18.S15`, `S24`, `E20` | — | — | — | 4B.4 |
| **4B.6** Run overview and *Taggeld* with net compensation | Story, acceptance criteria, tests and definition of done: [#298](https://github.com/helios57/schulkern/issues/298) | `UJ-18.S18`, `S20`, `E17`, `E22` | — | — | — | 4A.4, 4B.4, 4A.5 |
| **4B.7** Warnings: BVG entry threshold, AHV status | Story, acceptance criteria, tests and definition of done: [#302](https://github.com/helios57/schulkern/issues/302) | `UJ-18.S21`, `S22`, `E18`, `E19` | — | — | — | 4A.4 |
| **4B.8** Salary certificates with barcode | Story, acceptance criteria, tests and definition of done: [#307](https://github.com/helios57/schulkern/issues/307) | `UJ-18.S13`, `E10`, `S41` | — | — | — | 4B.3, 4B.2 |
| **4B.9** AHV annual list and the insurers' list | Story, acceptance criteria, tests and definition of done: [#310](https://github.com/helios57/schulkern/issues/310) | `UJ-18.S14`, `S19`, `E16` | — | — | — | 4B.8, 4B.2, 4B.6 |

### Milestone 5A: School Theme, Languages, Sign-In Methods, Calendars from the Office

Milestone issue: [#225](https://github.com/helios57/schulkern/issues/225) (its slices as sub-issues in the order of the board). Follows Phase 4 in the owner's order; it needs only the core.

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **5A.1** School theme by the school admin | Story, acceptance criteria, tests and definition of done: [#238](https://github.com/helios57/schulkern/issues/238) | `UJ-11.S7`, `E7`, `E17` | — | — | — | K2, 1C.2 |
| **5A.2** Theme in detail: colour, corners, font, default scheme | Story, acceptance criteria, tests and definition of done: [#239](https://github.com/helios57/schulkern/issues/239) | `UJ-11.S15`, `E8`, `E16` | — | — | — | 5A.1, K5 |
| **5A.3** Languages and sign-in methods switched off | Story, acceptance criteria, tests and definition of done: [#240](https://github.com/helios57/schulkern/issues/240) | `UJ-17.S21`, `E9`, `E22`, `UJ-01.E11` | — | — | — | K2, K5, 1A.9, 1B.1, 1C.2 |
| **5A.4** A person's calendar links from the office | Story, acceptance criteria, tests and definition of done: [#241](https://github.com/helios57/schulkern/issues/241) | `UJ-17.S44` | — | — | — | 1A.3, 1A.9, 2E.1 |

### Milestone 5B: Half-Day Schedules (`schedules`)

Milestone issue: [#226](https://github.com/helios57/schulkern/issues/226) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **5B.1** Half-days changed with a preview, the rules as settings | Story, acceptance criteria, tests and definition of done: [#242](https://github.com/helios57/schulkern/issues/242) | `UJ-02.S1`, `E1`, `E2` (`go`), `S30`, `E30`, `E31`, `S36`, `S37`, `E36` | — | — | — | K10, 1A.1, 1A.9, 1B.1, 1B.3 |
| **5B.2** Request declined, withdrawn, two decisions at once | Story, acceptance criteria, tests and definition of done: [#243](https://github.com/helios57/schulkern/issues/243) | `UJ-02.S4`, `S14`, `E5` (`go`), `E14`, `E32`, `E38`, `E39` | — | — | — | 5B.1, 2D.4 |
| **5B.3** Both households see the schedule; the planner warns outside the half-days | Story, acceptance criteria, tests and definition of done: [#244](https://github.com/helios57/schulkern/issues/244) | `UJ-02.S13`, `E19`, `S38`, `E37` | — | — | — | 5B.2, 2C.1 |

### Milestone 5C: Passkeys, Recovery, Exit of Staff, Several Roles

Milestone issue: [#227](https://github.com/helios57/schulkern/issues/227) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **5C.1** Passkey in the account | Story, acceptance criteria, tests and definition of done: [#245](https://github.com/helios57/schulkern/issues/245) | `UJ-11.S18`, `E5`, `S46`–`S48`, `E46` | — | — | — | K2, K5, 1A.3 |
| **5C.2** Lost phone: four-eyes recovery | Story, acceptance criteria, tests and definition of done: [#246](https://github.com/helios57/schulkern/issues/246) | `UJ-11.S3`, `E2`, `S40`, `E41`, `E47` (`go`), `E48` | — | — | — | 5C.1, 1A.1, 1A.9, 1B.3 |
| **5C.3** Exit of a staff member with handover | Story, acceptance criteria, tests and definition of done: [#247](https://github.com/helios57/schulkern/issues/247) | `UJ-11.S4`, `E4`, `E1` (`go`), `S41`, `E40`, `S49`, `E49` | — | — | — | K2, 1A.1, 1A.9, 2C.4 |
| **5C.4** Several roles: switching the view | Story, acceptance criteria, tests and definition of done: [#248](https://github.com/helios57/schulkern/issues/248) | `UJ-11.S5`, `E50` | — | — | — | K10, 2C.1, 2C.4 |

### Milestone 6A: Health: Profile, Audit Schema, Key Rotation

Milestone issue: [#228](https://github.com/helios57/schulkern/issues/228) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **6A.1** Health profile with consent, encryption and access log | Story, acceptance criteria, tests and definition of done: [#250](https://github.com/helios57/schulkern/issues/250) | `UJ-06.S1`, `E1` (`go`), `E5`, `S20`, `S21`, `E20`, `E21`, `S27`, `S60`, `E60`, `S61`, `E61`, `E63`, `E64` | — | — | — | 3A.5, K10, 1A.1, 1A.9, 2C.4 |
| **6A.2** Audit schema with a hash chain | Story, acceptance criteria, tests and definition of done: [#251](https://github.com/helios57/schulkern/issues/251) | `UJ-06.E2`, `UJ-12.E4` (`go`) | — | — | — | 6A.1 |
| **6A.3** Key rotation without an interruption | Story, acceptance criteria, tests and definition of done: [#254](https://github.com/helios57/schulkern/issues/254) | `UJ-12.S5` (`go`), `UJ-06.E7`, `E62` | — | — | — | 6A.1 |
| **6A.4** Pages without a network, the sign-out that waits | Story, acceptance criteria, tests and definition of done: [#399](https://github.com/helios57/schulkern/issues/399) | `UJ-06.E65`, `UJ-01.E12`, `UJ-11.E51`, `E52` | — | — | — | 6A.1, 3A.5 |

### Milestone 6B: Learning Reports, Support Plans, Year Report (`learning`)

Milestone issue: [#229](https://github.com/helios57/schulkern/issues/229) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **6B.2** The school's template and a report by hand | Story, acceptance criteria, tests and definition of done: [#256](https://github.com/helios57/schulkern/issues/256) | `UJ-02.S80`, `S81`, `S82`, `S83`, `E80`, `E95` | — | — | — | 1A.1, 1B.1 |
| **6B.3** Finish, PDF, family, print | Story, acceptance criteria, tests and definition of done: [#260](https://github.com/helios57/schulkern/issues/260) | `UJ-02.S93`, `S94`, `S95`, `E87`, `E88`, `E97` | — | — | — | 6B.2, 1A.1, 1A.9 |
| **6B.4** Feedbacks of modules and offerings with an opening sentence | Story, acceptance criteria, tests and definition of done: [#377](https://github.com/helios57/schulkern/issues/377) | `UJ-02.S84`, `S85`, `S86`, `E81`, `E16`, `E18` | — | — | — | 6B.3, 2F.12, 2F.13 |
| **6B.5** Running text with suggestions, feedbacks beside it | Story, acceptance criteria, tests and definition of done: [#378](https://github.com/helios57/schulkern/issues/378) | `UJ-02.S96`, `S18`, `E94` | — | — | — | 6B.4 |
| **6B.6** By subject, self modules, own field, module overview | Story, acceptance criteria, tests and definition of done: [#379](https://github.com/helios57/schulkern/issues/379) | `UJ-02.S17`, `S97`, `S98`, `E96` | — | — | — | 6B.4, 2G.2 |
| **6B.7** What is still open, rights, change of level | Story, acceptance criteria, tests and definition of done: [#380](https://github.com/helios57/schulkern/issues/380) | `UJ-02.S87`, `S88`, `S89`, `E82`, `E83` | — | — | — | 6B.5, 6B.6 |
| **6B.8** Timeline, second reading, overview by stage | Story, acceptance criteria, tests and definition of done: [#381](https://github.com/helios57/schulkern/issues/381) | `UJ-02.S90`, `S91`, `S92`, `E84`, `E85`, `E86` | — | — | — | 6B.7 |
| **6B.9** Next school year, template in use, exit, summer, languages | Story, acceptance criteria, tests and definition of done: [#382](https://github.com/helios57/schulkern/issues/382) | `UJ-02.E17`, `E89`, `E90`, `E91`, `E92`, `E93` | — | — | — | 6B.8 |
| **6B.1** Learning report released, support plan | Story, acceptance criteria, tests and definition of done: [#255](https://github.com/helios57/schulkern/issues/255) | `UJ-02.S6`, `E8`, `S31`, `S32`, `E33`, `E34` | — | — | — | 6A.1, 6B.3, 1B.1, 2E.1 |

### Milestone 6C: Absences, Bus, Care, Substitutes

Milestone issue: [#230](https://github.com/helios57/schulkern/issues/230) (its slices as sub-issues in the order of the board). They are built in the order 6C.0 → 6C.1 → 6C.2 → 6C.3 → 6C.4 → 6C.12 → 6C.11 → 6C.5 → 6C.6 → 6C.13 → 6C.7 → 6C.8 → 6C.9.

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **6C.0** Master data for bus, care and broadcasts: routes and stops, bus subscriptions, care groups with prices, broadcast templates | Story, acceptance criteria, tests and definition of done: [#363](https://github.com/helios57/schulkern/issues/363) | `UJ-03.S70`, `S71`, `S72`, `S74`, `E70`, `E71`, `E72`, `UJ-09.S70`, `E70` | — | — | — | 1B.1, 1A.9 |
| **6C.1** Absence reported, lunch follows | Story, acceptance criteria, tests and definition of done: [#265](https://github.com/helios57/schulkern/issues/265) | `UJ-03.S2`, `S73`, `E6`, `E8`, `E73` | — | — | — | 3A.5, 2D.4 |
| **6C.2** Absences read: teacher, day sheet, kitchen offline | Story, acceptance criteria, tests and definition of done: [#268](https://github.com/helios57/schulkern/issues/268) | `UJ-03.E15`, `UJ-17.E35`, `UJ-03.E4` | — | — | — | 6C.1, 2E.6 |
| **6C.3** Bus trip: stops by custody, offline sync, trip PIN | Story, acceptance criteria, tests and definition of done: [#272](https://github.com/helios57/schulkern/issues/272) | `UJ-03.S3`, `E7`, `S31`, `S36` | — | — | — | 6C.0, 6C.1, 1A.3 |
| **6C.4** Bus delay, cancelled trip, another stop | Story, acceptance criteria, tests and definition of done: [#275](https://github.com/helios57/schulkern/issues/275) | `UJ-03.S6`, `E5`, `S33`, `E31` | — | — | — | 6C.3, 2D.4 |
| **6C.5** Care: booking, waitlist, moving up, holiday care, settings | Story, acceptance criteria, tests and definition of done: [#279](https://github.com/helios57/schulkern/issues/279) | `UJ-03.S8`, `S10`, `E9`, `S32`, `E30`, `UJ-04.S60` | — | — | — | 6C.0, 6C.1, 8A.3 |
| **6C.6** Care: check-out with the pickup list | Story, acceptance criteria, tests and definition of done: [#282](https://github.com/helios57/schulkern/issues/282) | `UJ-03.S4`, `E3`, `S30`, `E38`, `E39`, `S47` | — | — | — | 6C.5, 6C.11 |
| **6C.7** Absence with its cascade to every feature | Story, acceptance criteria, tests and definition of done: [#286](https://github.com/helios57/schulkern/issues/286) | `UJ-03.S1`, `E2`, `E1`, `UJ-04.S63` | — | — | — | 6C.4, 6C.6, 6C.2, 8A.7 |
| **6C.8** Printouts for an emergency | Story, acceptance criteria, tests and definition of done: [#289](https://github.com/helios57/schulkern/issues/289) | `UJ-03.S7`, `E10`, `S45`, `S48` | — | — | — | 6C.7, 6A.1, 6C.12, 6C.13 |
| **6C.9** Substitute during illness, ends by itself | Story, acceptance criteria, tests and definition of done: [#293](https://github.com/helios57/schulkern/issues/293) | `UJ-07.S2`, `E2`, `E4` | — | — | — | 6C.3, 6A.1, 3B.1 |
| **6C.11** Web Push for urgent alerts | Story, acceptance criteria, tests and definition of done: [#367](https://github.com/helios57/schulkern/issues/367) | `UJ-03.S46` | — | — | — | 6C.12, 1A.3, 1A.9, 8A.5 |
| **6C.12** The trip home goes wrong | Story, acceptance criteria, tests and definition of done: [#368](https://github.com/helios57/schulkern/issues/368) | `UJ-03.S37`, `S38`, `E36`, `E37`, `E47`, `E48` | — | — | — | 6C.4 |
| **6C.13** Allergy and *Notfall* in care, at school and at lunch | Story, acceptance criteria, tests and definition of done: [#369](https://github.com/helios57/schulkern/issues/369) | `UJ-06.S26`, `S30`, `E26`, `E28`, `E30` | — | — | — | 6A.1, 6C.6 |

### Milestone 7A: Safety: Check-in, Missing Children, Pickup, Emergencies

Milestone issue: [#231](https://github.com/helios57/schulkern/issues/231) (its slices as sub-issues in the order of the board). They are built in the order 7A.1 → 7A.2 → 7A.3 → 7A.15 → 7A.11 → 7A.4 → 7A.5 → 7A.6 → 7A.7 → 7A.8 → 7A.9 → 7A.10 → 7A.14 → 7A.13 → 7A.12. 7A.5 waits for milestone 1D (its step `UJ-19.E21` needs the serial letters).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **7A.1** Check-in and missing child with escalation | Story, acceptance criteria, tests and definition of done: [#297](https://github.com/helios57/schulkern/issues/297) | `UJ-09.S1`, `E1`, `E3`, `E7` (`go`), `E30` | — | — | — | 6C.1, 7B.5 |
| **7A.2** A late arrival closes the case; marks at the same time | Story, acceptance criteria, tests and definition of done: [#299](https://github.com/helios57/schulkern/issues/299) | `UJ-09.S11`, `E5`, `S50` | — | — | — | 7A.1 |
| **7A.3** Attendance overview, frequent absences, settings of the roll call | Story, acceptance criteria, tests and definition of done: [#304](https://github.com/helios57/schulkern/issues/304) | `UJ-09.S10`, `S31`, `E42` | — | — | — | 7A.1 |
| **7A.15** A team ticks together, the window on a name, the check-in of a module, the week of the absences | Issue [#521](https://github.com/helios57/schulkern/issues/521), `REQ-CUST-SAFE-001`, `-002`, `-016`, `-017` | `UJ-09.S98`, `S99`, `S100`, `S101` | — | — | — | 7A.1, 7B.3, 7B.8, 2E.6, 6C.2, 9B.16 |
| **7A.4** Absence by phone, leave requests | Story, acceptance criteria, tests and definition of done: [#306](https://github.com/helios57/schulkern/issues/306) | `UJ-09.S3`, `S4`, `E2`, `E10`, `E8`, `S30` | — | — | — | 7A.1, 6C.2 |
| **7A.5** Announced early pickup, pickup restriction | Story, acceptance criteria, tests and definition of done: [#309](https://github.com/helios57/schulkern/issues/309) | `UJ-09.S2`, `S8`, `E9`, `UJ-19.E21`, `UJ-09.S32` | — | — | — | 7A.1, 6C.6, 1D.5, 9B.2 |
| **7A.6** School closure with broadcast and acknowledgement | Story, acceptance criteria, tests and definition of done: [#312](https://github.com/helios57/schulkern/issues/312) | `UJ-09.S5`, `E4` (`go`) | — | — | — | 7A.1, 6C.0 |
| **7A.7** Evacuation drill, counting offline | Story, acceptance criteria, tests and definition of done: [#313](https://github.com/helios57/schulkern/issues/313) | `UJ-09.S6`, `S42`, `S51`, `E43`, `E49`, `E53` | — | — | — | 7A.1, 6C.3, 6C.5, 7A.11 |
| **7A.8** Accident report | Story, acceptance criteria, tests and definition of done: [#315](https://github.com/helios57/schulkern/issues/315) | `UJ-09.S7`, `E6` | — | — | — | 7A.1, 6C.9 |
| **7A.9** Excursion mode with an offline list | Story, acceptance criteria, tests and definition of done: [#317](https://github.com/helios57/schulkern/issues/317) | `UJ-09.S9`, `E46`, `S55`, `UJ-04.S61` | — | — | — | 7A.7, 6A.1, 6C.13, 8A.3 |
| **7A.10** Medication | Story, acceptance criteria, tests and definition of done: [#318](https://github.com/helios57/schulkern/issues/318) | `UJ-09.S12`, `S33`, `S44`, `UJ-06.S28`, `S29`, `E31` | — | — | — | 7A.1, 3A.5, 6A.1, 6C.13 |
| **7A.11** Nobody reached, nobody takes the case | Story, acceptance criteria, tests and definition of done: [#370](https://github.com/helios57/schulkern/issues/370) | `UJ-09.S41`, `S47`, `S52`, `S54`, `E41`, `E45` | — | — | — | 7A.1 |
| **7A.12** The pickup restriction everywhere | Story, acceptance criteria, tests and definition of done: [#371](https://github.com/helios57/schulkern/issues/371) | `UJ-03.E45`, `E46`, `UJ-09.E47`, `E51`, `E56`, `UJ-06.E32` | — | — | — | 7A.4, 7A.5, 6C.2, 6C.8, 6C.12, 6A.1 |
| **7A.13** The parents call, a child not collected at noon, a stranger | Story, acceptance criteria, tests and definition of done: [#372](https://github.com/helios57/schulkern/issues/372) | `UJ-09.S45`, `S46`, `S49`, `E48`, `E52`, `E54`, `E55` | — | — | — | 6C.6, 6C.12, 6C.13, 7A.1, 7A.2, 7A.7 |
| **7A.14** The overdue dose | Story, acceptance criteria, tests and definition of done: [#373](https://github.com/helios57/schulkern/issues/373) | `UJ-09.S43`, `S48`, `S53`, `E44`, `E50` | — | — | — | 7A.10 |

### Milestone 7B: Who Is There: Staff Plan, Attendance List, Visits, Assembly Point, Lunch Lists

Milestone issue: [#402](https://github.com/helios57/schulkern/issues/402) (its slices as sub-issues in the order of the board). `core/onsite` holds the one answer to who is where in which part of a day; the assembly point and the lunch lists read it.

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **7B.1** The week of a child has a midday | Story, acceptance criteria, tests and definition of done: [#403](https://github.com/helios57/schulkern/issues/403) | `UJ-03.S86`, `E86` | — | — | — | 1B.2, 5B.1 |
| **7B.2** The staff plan | Story, acceptance criteria, tests and definition of done: [#404](https://github.com/helios57/schulkern/issues/404) | `UJ-09.S80`, `S81`, `S94`, `E89`, `E80` | — | — | — | 7B.1 |
| **7B.3** Who is there, and the week for the emergency folder | Story, acceptance criteria, tests and definition of done: [#405](https://github.com/helios57/schulkern/issues/405) | `UJ-09.S82`, `S93`, `S83`, `E81` | — | — | — | 7B.2, 6C.1, 9B.2, 9B.5 |
| **7B.8** Announced visits | Story, acceptance criteria, tests and definition of done: [#406](https://github.com/helios57/schulkern/issues/406) | `UJ-09.S87`, `S95`, `S88`, `E85` | — | — | — | 7B.2, 7B.3, 6C.0 |
| **7B.4** The assembly point | Story, acceptance criteria, tests and definition of done: [#407](https://github.com/helios57/schulkern/issues/407) | `UJ-09.S84`, `S92`, `S85`, `S86`, `E82`, `E83`, `E87`, `E88`, `E90`, `E84`, `E92` | — | — | — | 7B.3, 7B.8, 6C.3 |
| **7B.5** A child is missing after an alarm | Story, acceptance criteria, tests and definition of done: [#408](https://github.com/helios57/schulkern/issues/408) | `UJ-09.S89`, `S91`, `E91`, `E86` | — | — | — | 7B.4 |
| **7B.10** Several children missing after one alarm | Issue [#512](https://github.com/helios57/schulkern/issues/512), `REQ-CUST-SAFE-015` | `UJ-09.S96` | — | — | — | 7B.5 |
| **7B.9** The assembly point opens again without a network | Story, acceptance criteria, tests and definition of done: [#409](https://github.com/helios57/schulkern/issues/409) | `UJ-09.S90` | — | — | — | 7B.4, 8A.5 |
| **7B.6** Lunch: the office enters the weekdays, the staff, the flat rate | Story, acceptance criteria, tests and definition of done: [#410](https://github.com/helios57/schulkern/issues/410) | `UJ-03.S87`, `S90`, `E88`, `E87` | — | — | — | 3A.4, 3A.7, 7B.2 |
| **7B.7** The lunch list | Story, acceptance criteria, tests and definition of done: [#411](https://github.com/helios57/schulkern/issues/411) | `UJ-03.S88`, `S89` | — | — | — | 7B.3, 7B.6, 7B.8 |

### Milestone 8A: Communication: Announcements, Messages, Conferences, Calendar, Consents

Milestone issue: [#232](https://github.com/helios57/schulkern/issues/232) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **8A.1** Announcement to an audience, with registration | Story, acceptance criteria, tests and definition of done: [#258](https://github.com/helios57/schulkern/issues/258) | `UJ-04.S1`, `E8`, `S52`, `S53`, `S54`, `E50`, `E52` | — | — | — | 1A.9, 2D.4 |
| **8A.2** Read receipts, reminder, an event changed or cancelled | Story, acceptance criteria, tests and definition of done: [#261](https://github.com/helios57/schulkern/issues/261) | `UJ-04.S9`, `S41`, `E51` | — | — | — | 8A.1 |
| **8A.3** Messages with quiet hours, duty exception, digest, attachments | Story, acceptance criteria, tests and definition of done: [#267](https://github.com/helios57/schulkern/issues/267) | `UJ-04.S2`, `S7`, `E5` (`go`), `E4` (`go`), `S40`, `S62`, `E60` | — | — | — | 8A.1, 1A.3, 1B.1 |
| **8A.4** Delegate during an absence | Story, acceptance criteria, tests and definition of done: [#271](https://github.com/helios57/schulkern/issues/271) | `UJ-04.S8` | — | — | — | 8A.3 |
| **8A.5** Web Push on a device | Story, acceptance criteria, tests and definition of done: [#274](https://github.com/helios57/schulkern/issues/274) | `UJ-04.S11`, `E6` (`go`) | — | — | — | 8A.3 |
| **8A.6** Conferences for siblings and separated parents | Story, acceptance criteria, tests and definition of done: [#278](https://github.com/helios57/schulkern/issues/278) | `UJ-04.S3`, `S10`, `E1`, `E9`, `S42`, `S50`, `S51` | — | — | — | 8A.1 |
| **8A.7** The child's calendar and an iCal feed without details | Story, acceptance criteria, tests and definition of done: [#283](https://github.com/helios57/schulkern/issues/283) | `UJ-04.S4`, `E2` (`go`) | — | — | — | 8A.6, 8A.1, 1A.3, 3A.1, 5B.1 |
| **8A.8** Photo consent and consent forms | Story, acceptance criteria, tests and definition of done: [#287](https://github.com/helios57/schulkern/issues/287) | `UJ-04.S5`, `E10`, `E3`, `S55`, `S56`, `E54`, `E55` | — | — | — | 8A.1, 1A.3 |
| **8A.9** Volunteer shifts and required hours | Story, acceptance criteria, tests and definition of done: [#291](https://github.com/helios57/schulkern/issues/291) | `UJ-04.S6`, `E40` | — | — | — | 8A.1, 2D.4, 3B.1 |
| **8A.10** Phone list of a class with consent | Story, acceptance criteria, tests and definition of done: [#295](https://github.com/helios57/schulkern/issues/295) | `UJ-04.S12`, `E11`, `E53` | — | — | — | 1A.3, 1B.1 |

### Milestone 9A: Admission: Inquiry, Trial Day, Offer, Contract

Milestone issue: [#233](https://github.com/helios57/schulkern/issues/233) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **9A.1** Public inquiry without an account | Story, acceptance criteria, tests and definition of done: [#301](https://github.com/helios57/schulkern/issues/301) | `UJ-08.S1`, `E1` (`go`) | — | — | — | 1B.1 |
| **9A.2** Information evening and trial day through the applicant link | Story, acceptance criteria, tests and definition of done: [#305](https://github.com/helios57/schulkern/issues/305) | `UJ-08.S2`, `E2`, `S30`, `E30`, `E31` | — | — | — | 9A.1, 2D.4 |
| **9A.3** Trial-day feedback for the admission only | Story, acceptance criteria, tests and definition of done: [#308](https://github.com/helios57/schulkern/issues/308) | `UJ-08.S6`, `E6` | — | — | — | 9A.2 |
| **9A.4** Waitlist, offer, contract and conversion, admission settings | Story, acceptance criteria, tests and definition of done: [#311](https://github.com/helios57/schulkern/issues/311) | `UJ-08.S3`, `S4`, `E4` (`go`), `E5`, `S32` | — | — | — | 9A.2, 3B.2, 5B.1 |
| **9A.5** Application for a sibling | Story, acceptance criteria, tests and definition of done: [#314](https://github.com/helios57/schulkern/issues/314) | `UJ-08.S5` | — | — | — | 9A.4, 3B.1 |
| **9A.6** Declined or withdrawn application, deleted after its period | Story, acceptance criteria, tests and definition of done: [#316](https://github.com/helios57/schulkern/issues/316) | `UJ-08.S7`, `E3` (`go`), `S31` | — | — | — | 9A.4 |

### Milestone 9B: Family Changes and Withdrawal

Milestone issue: [#234](https://github.com/helios57/schulkern/issues/234) (its slices as sub-issues in the order of the board). 9B.3 waits for milestone 1D (its step `UJ-19.E22` needs the check rounds).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **9B.1** Address change from a date on, new sign-in email | Story, acceptance criteria, tests and definition of done: [#249](https://github.com/helios57/schulkern/issues/249) | `UJ-10.S1`, `E5`, `E2` | — | — | — | K2, 1A.1, 1A.3, 3B.1 |
| **9B.2** New guardian, change of custody | Story, acceptance criteria, tests and definition of done: [#253](https://github.com/helios57/schulkern/issues/253) | `UJ-10.S2`, `S3`, `S50`, `S51`, `S52`, `E3`, `E50`, `E52` (`go`), `E51`, `E53`, `E54` | — | — | — | 1A.9, 6C.0, 5B.1, 8A.1, 8A.10 |
| **9B.3** Withdrawal during the year with checklist and final invoice | Story, acceptance criteria, tests and definition of done: [#259](https://github.com/helios57/schulkern/issues/259) | `UJ-10.S4`, `E1`, `E8` (`go`), `UJ-05.E13` (`go`), `UJ-19.E22` (`go`), `UJ-10.S30`, `UJ-07.E37` (`go`) | — | — | — | 9B.2, 3B.10, 1D.7, 1A.3 |
| **9B.4** Start in the middle of a month, billed pro rata | Story, acceptance criteria, tests and definition of done: [#263](https://github.com/helios57/schulkern/issues/263) | `UJ-10.E7` | — | — | — | 9A.4, 9B.3 |
| **9B.5** Telephone list of the children and their contact persons | Story, acceptance criteria, tests and definition of done: [#392](https://github.com/helios57/schulkern/issues/392) | `UJ-17.S120`, `S121`, `S122`, `S123`, `S124`, `E120` (`go`), `E121`, `E122`, `E123`, `E124`, `E125` (`go`), `E126` | — | — | — | 1A.1, 1B.1, 1B.3, 6A.1 |
| **9B.6** Class list with the coaches | Story, acceptance criteria, tests and definition of done: [#393](https://github.com/helios57/schulkern/issues/393) | `UJ-17.S125`, `S126`, `S127`, `E127` | — | — | — | 1B.3, 9B.5 |
| **9B.7** Coach list *Mein Coach ist:* with the change in the row | Story, acceptance criteria, tests and definition of done: [#412](https://github.com/helios57/schulkern/issues/412) | `UJ-17.S128`, `S129`, `E128`, `E129` | — | — | — | 9B.5, 9B.6 |
| **9B.8** Phone numbers of the parents, so the children can arrange to meet | Wish [#394](https://github.com/helios57/schulkern/issues/394), `REQ-CUST-COMM-017`, `-019` | `UJ-04.S64`, `E61` (rebuilds `UJ-04.S12`, `E11`, `E53` of 8A.10) | — | — | — | 8A.10, 9B.5 |
| **9B.9** The fixed roles: own names, several of them, from and until a day | Story, acceptance criteria, tests and definition of done: [#437](https://github.com/helios57/schulkern/issues/437) | `UJ-11.S60`, `S61`, `E60`, `E61` (`go`), `E62` | — | — | — | 1A.3, 5C.3 |
| **9B.10** Own roles, area by area, enforced everywhere | Story, acceptance criteria, tests and definition of done: [#438](https://github.com/helios57/schulkern/issues/438); [ADR-30](DECISIONS.md) | `UJ-11.S62`, `S63`, `E63` (`go`), `E64` (`go`) | — | — | — | 9B.7, 9B.9 |
| **9B.11** Own roles in use: change, archive, who has which, a class teacher with a narrowed role | Story, acceptance criteria, tests and definition of done: [#439](https://github.com/helios57/schulkern/issues/439) | `UJ-11.S64`, `S65`, `E65` | — | — | — | 9B.7, 9B.10 |
| **9B.12** Logins of the children for external services (`logins`) | Story, acceptance criteria, tests and definition of done: [#453](https://github.com/helios57/schulkern/issues/453) | `UJ-17.S130`, `S131`, `S132`, `S133`, `S134`, `S135`, `S136`, `S137`, `S138`, `S139`, `E130`, `E131` (`go`), `E132`, `E133`, `E134`, `E135` (`go`), `E136` (`go`), `E137` (`go`), `E138`, `E139` | — | — | — | 6A.1, 6A.3, 9B.5 |
| **9B.13** The official class of the canton beside the school's own | Story, acceptance criteria, tests and definition of done: [#455](https://github.com/helios57/schulkern/issues/455) | `UJ-17.S140`, `S141`, `S149`, `E140`, `E141` (`go`), `E145` | — | — | — | 1A.1, 1B.1 |
| **9B.14** The dates of the school year by site and level | Story, acceptance criteria, tests and definition of done: [#456](https://github.com/helios57/schulkern/issues/456) | `UJ-17.S142`, `S143`, `S144`, `S145`, `S146`, `S147`, `S148`, `E142` (`go`), `E143` (`go`), `E144` | — | — | — | 1B.1, 1D.16, 2E.2, 8A.7, 9B.5 |
| **9B.15** The week plans of all coachees below each other, and all of them in one PDF | Story, acceptance criteria, tests and definition of done: [#459](https://github.com/helios57/schulkern/issues/459) | `UJ-16.S81`, `S82`, `S83`, `S84`, `E81`, `E82` (`go`) | — | — | — | 2C.1, 2E.5, 9B.7 |
| **9B.16** The emergency list to hang up, and the important information of a child | Story, acceptance criteria, tests and definition of done: [#463](https://github.com/helios57/schulkern/issues/463) | `UJ-06.S80`, `S81`, `S82`, `S83`, `S84`, `E80`, `E81`, `E82` (`go`) | — | — | — | 6A.1, 6A.3, 9B.5 |
| **9B.17** The diagnoses of the children with a sealed store for their documents | Story, acceptance criteria, tests and definition of done: [#489](https://github.com/helios57/schulkern/issues/489) | `UJ-06.S85`, `S86`, `S87`, `S88`, `E83`, `E84` (`go`), `E85` (`go`) | — | — | — | 9B.16, 9B.2 |
| **9B.18** The form of the families: put together, filled in, checked | Story, acceptance criteria, tests and definition of done: [#490](https://github.com/helios57/schulkern/issues/490) | `UJ-17.S160`, `S161`, `S162`, `S163`, `S164`, `E160` (`go`), `E161` (`go`), `E162` (`go`), `E163`, `E164` | — | — | — | 9B.16, 9B.17 |
| **9B.42** The form of the families once a year: deadline, reminders, new families, paper, brothers and sisters | Story, acceptance criteria, tests and definition of done: [#491](https://github.com/helios57/schulkern/issues/491) | `UJ-17.S190`, `S191`, `S192`, `S193`, `E190` (`go`), `E191` (`go`) | — | — | — | 9B.18 |
| **9B.20** What the families allow: questions of the school, the child's own answer, the withdrawal, the list *Was ist erlaubt* | Story, acceptance criteria, tests and definition of done: [#492](https://github.com/helios57/schulkern/issues/492) | `UJ-17.S194`, `S195`, `S196`, `S197`, `E192` (`go`), `E193` (`go`) | — | — | — | 9B.18, 8A.8 |
| **9B.30** The slip of a login for guardians, and a log of changes only | Wish [#398](https://github.com/helios57/schulkern/issues/398) | `UJ-17.S180` | — | — | — | 9B.12 |
| **9B.41** One search on every list with people | Issue [#505](https://github.com/helios57/schulkern/issues/505), `REQ-CUST-GOV-078` | `UJ-17.S170`, `S171`, `S172`, `E150`, `UJ-09.S97` | — | — | — | 9B.7, 9B.16, 7B.7, 7B.4, 2G.3, 2G.4 |
| **9B.19** Holidays from a calendar file, the letter with the dates, new and moved dates | Wishes [#510](https://github.com/helios57/schulkern/issues/510) and [#513](https://github.com/helios57/schulkern/issues/513), [#511](https://github.com/helios57/schulkern/issues/511), additions to [#447](https://github.com/helios57/schulkern/issues/447) | `UJ-17.S152`, `S153`, `S154`, `S155`, `S156`, `E146` (`go`), `E147`, `E148` (`go`) | — | — | — | 9B.14, 11A.2a |
| **9B.24** The week plan of a child: template, tasks, release, ticks, look back, overview (`weekplans`) | First part of the wish [#518](https://github.com/helios57/schulkern/issues/518); its second part is 9B.25 | `UJ-16.S100`, `S101`, `S102`, `S103`, `S104`, `S105`, `S106`, `E100` (`go`), `E101` (`go`), `E102`, `E103` (`go`), `UJ-15.S90`, `S91` | — | — | — | 2F.4, 2D.19, 9B.14 |
| **9B.40** Rounds of conferences: templates, teams, invitation, assignment, list | Story, acceptance criteria, tests and definition of done: [#516](https://github.com/helios57/schulkern/issues/516), first step | `UJ-04.S90`, `S91`, `S92`, `S93`, `S94`, `E90` (`go`), `E91` (`go`), `E92`, `E93` | — | — | — | 8A.6, 9B.14 |
| **9B.45** Notes of the conferences, short talks | Story, acceptance criteria, tests and definition of done: [#516](https://github.com/helios57/schulkern/issues/516), second step | `UJ-04.S95`, `S96`, `S97`, `E94`, `E95`, `E96`, `E97` | — | — | — | 9B.40 |
| **9B.25** Week plans on paper, pictures and tables, the file for the family, the deletion (`weekplans`) | Second part of the wish [#518](https://github.com/helios57/schulkern/issues/518) | `UJ-16.S107`, `S108`, `S109`, `E104` (`go`), `E105` (`go`), `UJ-15.S92` | — | — | — | 9B.24 |
| **9B.43** Who of the team is there on a date | Wish [#526](https://github.com/helios57/schulkern/issues/526), `REQ-CUST-COMM-030` | `UJ-17.S183`, `S184`, `E165`, `E166` (`go`) | — | — | — | 9B.14, 9B.19 |
| **9B.44** The dates of the next school year, early for the team | Wish [#525](https://github.com/helios57/schulkern/issues/525), first step, `REQ-CUST-GOV-079`, `-080` | `UJ-07.S37`, `S38`, `S39`, `S40`, `E38` (`go`), `E39` | — | — | — | 9B.43, 11A.2b |
| **9B.46** The coaches and the classes of the next school year, early for the team | Wish [#525](https://github.com/helios57/schulkern/issues/525), second step, `REQ-CUST-GOV-085` | `UJ-07.S41`, `S42`, `S43`, `S44`, `E40` (`go`) | — | — | — | 9B.44, 11A.2c |
| **9B.47** Documents of the children with kinds of the school | Wish [#523](https://github.com/helios57/schulkern/issues/523), first step, `REQ-CUST-GOV-086` to `-088` | `UJ-17.S200`, `S201`, `S202`, `S203`, `E200` (`go`), `E201` (`go`), `E202` (`go`), `E203` (`go`), `E204` (`go`) | — | — | — | 9B.17 |
| **9B.48** Documents of the team | Wish [#523](https://github.com/helios57/schulkern/issues/523), second step, `REQ-CUST-GOV-089` | `UJ-17.S204`, `S205`, `S206`, `S207`, `E205` (`go`), `E206` (`go`) | — | — | — | 9B.47 |
| **9B.21** Lists of children that the team puts together itself, with templates and numbers | Story, acceptance criteria, tests and definition of done: [#493](https://github.com/helios57/schulkern/issues/493) | `UJ-17.S210`, `S211`, `E210`, `E211` (`go`), `E212` (`go`) | — | — | — | 9B.18, 9B.20 |
| **9B.22** Own fields of a list, questions to the parents, sharing in the team | Story, acceptance criteria, tests and definition of done: [#494](https://github.com/helios57/schulkern/issues/494) | `UJ-17.S212`, `S213`, `S214`, `E213` (`go`), `E214` (`go`), `E215` (`go`), `E216` (`go`) | — | — | — | 9B.21 |
| **9B.49** Letters and confirmations, trial children | Story, acceptance criteria, tests and definition of done: [#537](https://github.com/helios57/schulkern/issues/537) | `UJ-19.S50`, `S51`, `S52`, `S53`, `E50` (`go`), `E51` (`go`), `E52` (`go`) | — | — | — | 9B.17, 9B.19, 11A.2a |
| **9B.50** Confirmations for the communes | Story, acceptance criteria, tests and definition of done: [#539](https://github.com/helios57/schulkern/issues/539) | `UJ-19.S54`, `S55`, `S56`, `S57`, `E53` (`go`), `E54` (`go`), `E55` (`go`) | — | — | — | 9B.49, 9B.18 |
| **9B.51** End of the year reports with a signature, the second reading, improvements | Story, acceptance criteria, tests and definition of done: [#555](https://github.com/helios57/schulkern/issues/555) | `UJ-02.S120`, `S121`, `S122`, `S123`, `S124`, `S125`, `S126`, `E109` (`go`), `E110` (`go`), `E111` (`go`), `E112` (`go`), `UJ-11.S71`, `E66` (`go`) | — | — | — | 9B.49, 6B.9 |
| **9B.52** The module overview of the year explained, enclosed and withdrawn | Story, acceptance criteria, tests and definition of done: [#557](https://github.com/helios57/schulkern/issues/557) | `UJ-02.S127`, `S128`, `S129`, `E113` (`go`), `E114` (`go`), `UJ-14.S44`, `UJ-17.S215`, `E217` (`go`) | — | — | — | 2G.3, 9B.51 |

### Milestone 10A: Privacy Rights, Retention, Microsoft 365

Milestone issue: [#235](https://github.com/helios57/schulkern/issues/235) (its slices as sub-issues in the order of the board). Three legal questions are asked as `frage` issues before 10A.1 starts: the cantonal retention rule for a private school, a public mandate, and how an export leaves out a pickup restriction. Until then the defaults hold: the periods are settings, the federal act applies, and the export says in general that data protecting other persons is missing.

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **10A.1** The student co-decides; Microsoft 365 | Story, acceptance criteria, tests and definition of done: [#266](https://github.com/helios57/schulkern/issues/266) | `UJ-06.S2`, `E9` (`go`), `E4`, `UJ-10.E4` (`go`), `UJ-06.S42` | — | — | — | 6A.1, 9B.3, 8A.8, 2F.1 |
| **10A.2** Data access and the download log | Story, acceptance criteria, tests and definition of done: [#270](https://github.com/helios57/schulkern/issues/270) | `UJ-06.S3`, `E6`, `E8`, `E27` | — | — | — | 6B.1, 9B.3, 1A.9, 1A.3 |
| **10A.3** Correction, deletion and retention after the exit | Story, acceptance criteria, tests and definition of done: [#276](https://github.com/helios57/schulkern/issues/276) | `UJ-06.S4`, `UJ-10.S5` (`go`), `UJ-06.S40`, `S41` | — | — | — | 10A.2, 9B.3 |
| **10A.4** Processing register and privacy notice | Story, acceptance criteria, tests and definition of done: [#280](https://github.com/helios57/schulkern/issues/280) | `UJ-06.S5` | — | — | — | 10A.2, 1B.1 |

### Milestone 11A: Release v1.0: Full Import, the Next School Year, Operations

Milestone issue: [#236](https://github.com/helios57/schulkern/issues/236) (its slices as sub-issues in the order of the board).

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **11A.1** Full import with dry run and invitation wave | Story, acceptance criteria, tests and definition of done: [#284](https://github.com/helios57/schulkern/issues/284) | `UJ-07.S1`, `E1` (`go`) | — | — | — | 1A.4, 1A.7 |
| **11A.2a** The next school year in preparation, with a proposal | Story, acceptance criteria, tests and definition of done: [#413](https://github.com/helios57/schulkern/issues/413) | `UJ-07.S3`, `E20`, `E21` (`go`), `E22` (`go`), `E23` (`go`), `E29` (`go`) | — | — | — | 1D.19, 2D.26, 5C.3 |
| **11A.2b** Change the children and the classes of the next year | Story, acceptance criteria, tests and definition of done: [#414](https://github.com/helios57/schulkern/issues/414) | `UJ-07.S6`, `S20`, `S21`, `S22`, `S28`, `E27` | — | — | — | 11A.2a |
| **11A.2c** Lists of the next year, *Noch offen*, settings | Story, acceptance criteria, tests and definition of done: [#415](https://github.com/helios57/schulkern/issues/415) | `UJ-07.S23`, `S24`, `S33`, `S34`, `E33`, `E36` (`go`) | — | — | — | 11A.2b, 9B.2, 9B.6, 9B.7 |
| **11A.2f** Half-days of the next year, class by class | Story, acceptance criteria, tests and definition of done: [#416](https://github.com/helios57/schulkern/issues/416) | `UJ-07.S29`, `E30` (`go`) | — | — | — | 11A.2c, 5B.3, 7B.1 |
| **11A.2g** Lunch in the next year | Story, acceptance criteria, tests and definition of done: [#417](https://github.com/helios57/schulkern/issues/417) | `UJ-07.S30`, `E31` (`go`) | — | — | — | 11A.2f, 3A.7 |
| **11A.2d** Release with one notice per person | Story, acceptance criteria, tests and definition of done: [#418](https://github.com/helios57/schulkern/issues/418) | `UJ-07.S25`, `S36`, `E5` (`go`), `E7`, `E24`, `E25` | — | — | — | 11A.2c, 11A.2f, 11A.2g, 9B.2 |
| **11A.2e** After the release: changes, the first day, a late release | Story, acceptance criteria, tests and definition of done: [#419](https://github.com/helios57/schulkern/issues/419) | `UJ-07.S26` (`go`), `S27`, `S35`, `E3`, `E26`, `E28` (`go`) | — | — | — | 11A.2d |
| **11A.2h** Epochs and enrolment of the next year | Story, acceptance criteria, tests and definition of done: [#420](https://github.com/helios57/schulkern/issues/420) | `UJ-07.S31`, `S32`, `E34`, `E35` (`go`) | — | — | — | 11A.2d |
| **11A.2i** Import for the next year | Story, acceptance criteria, tests and definition of done: [#421](https://github.com/helios57/schulkern/issues/421) | `UJ-07.E32` | — | — | — | 11A.2e, 1A.4 |
| **11A.3** Re-enrollment | Story, acceptance criteria, tests and definition of done: [#292](https://github.com/helios57/schulkern/issues/292) | `UJ-07.S4` | — | — | — | 11A.2f, 1A.9 |
| **11A.4** Pupil lists on request, yearly statistics export | Story, acceptance criteria, tests and definition of done: [#296](https://github.com/helios57/schulkern/issues/296) | `UJ-07.S5`, `S7`, `E6`, `E8` | — | — | — | 11A.1, 2D.4, 2E.1 |
| **11A.5** Suspected breach: revoke everything | Story, acceptance criteria, tests and definition of done: [#300](https://github.com/helios57/schulkern/issues/300) | `UJ-12.S6` | — | — | — | 6A.1 |
| **11A.6** Maintenance notice, reload prompt, full disk | Story, acceptance criteria, tests and definition of done: [#303](https://github.com/helios57/schulkern/issues/303) | `UJ-12.S7`, `E3` (`go`), `E30` | — | — | — | 1A.1, 1B.1, 10A.3 |

## 7. Step → Slice Table (Source of `e2e/steps.tsv`)

Kind is `playwright` unless listed here as `go`: `UJ-17.E230`–`E238`; `UJ-01.E2`–`E5`; `UJ-02.E2`, `E5`, `E10`, `E11`, `E109`–`E114`; `UJ-03.E40`, `E86`, `E87`; `UJ-04.E2`, `E4`, `E5`, `E6`, `UJ-04.E90`, `UJ-04.E91`; `UJ-05.E4`, `E8`, `E13`, `E21`–`E24`, `E42`–`E44`; `UJ-06.E1`, `E9`, `E82`, `E84`, `E85`; `UJ-07.S26`, `E1`, `E5`, `E21`–`E23`, `E28`–`E31`, `E35`–`E37`, `E38`, `E40`; `UJ-08.E1`, `E3`, `E4`; `UJ-09.E4`, `E7`, `E80`, `E81`, `E84`–`E86`, `E92`; `UJ-10.E3`, `E4`, `E8`, `E50`, `E52`, `S5`; `UJ-11.S16`, `E1`, `E3`, `E6`, `E15`, `E24`, `E25`, `E47`, `E61`, `E63`, `E64`, `E66`; `UJ-12.S1`–`S5`, `E1`–`E7`; `UJ-13.S5`, `S6`, `S7`, `E2`, `E3`, `E5`, `E7`, `E8`, `E10`, `E11`, `E12`; `UJ-14.E7`, `E22`, `E39`; `UJ-15.E7`, `E9`, `E16`, `E17`, `S43`, `E34`; `UJ-16.E1`, `E8`, `E13`, `E14`, `E15`, `E26`, `S49`, `E41`, `E82`, `E85`, `E100`, `E101`, `E103`, `E104`, `E105`; `UJ-17.E62`, `E67`, `E68`, `E69`, `E70`, `E106`, `E120`, `E125`, `E131`, `E135`–`E137`, `E141`–`E143`, `E160`–`E162`, `E190`–`E193`, `E146`, `E148`, `E166`, `E200`–`E206`, `E211`–`E216`, `E217`–`E223`; `UJ-18.E9`; `UJ-19.S1`–`S13`, `S19`, `S20`, `E1`–`E4`, `E6`–`E8`, `E11`, `E12`, `E19`, `E20`, `E22`–`E24`, `E27`–`E30`, `E32`–`E34`, `E36`, `E50`–`E55`, `E13`–`E15`, `E17`, `E18`, `E35`, `E41` (until its boards exist, then the steps with a screen become `playwright`; the five UJ-19 steps named in the header of that journey (four raw-RPC steps and the bounce step) are `playwright` from the start, the other raw-RPC denials stay `go`).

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
| 1A.2 | UJ-17.S5, UJ-17.S6, UJ-17.S8, UJ-17.S49, UJ-17.S10, UJ-17.E1 |
| 1A.3 | UJ-01.S4, UJ-01.S11, UJ-17.E6, UJ-17.E7 |
| 1A.4 | UJ-17.S11, UJ-17.S12, UJ-17.S13, UJ-17.E2, UJ-17.E3, UJ-17.E4 |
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
| 1D.8 | UJ-19.E2, UJ-19.E23, UJ-19.E28, UJ-19.E29 |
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
| 2B.5 | UJ-15.S10, UJ-15.E4, UJ-02.S16, UJ-02.E11, UJ-15.S13, UJ-15.S9 |
| 2B.6 | UJ-17.S38, UJ-17.S39, UJ-02.S9, UJ-17.S68 |
| 2B.7 | UJ-15.E5, UJ-15.E7, UJ-13.S2, UJ-17.S32 |
| 2B.8 | UJ-15.S29, UJ-15.S26, UJ-15.S22 |
| 2B.9 | UJ-15.E20, UJ-15.E22 |
| 2C.1 | UJ-16.S2, UJ-16.S3, UJ-16.S4, UJ-16.E4, UJ-17.S23, UJ-15.S12 |
| 2C.2 | UJ-16.S1, UJ-16.S7, UJ-16.S8, UJ-16.E1, UJ-16.E2, UJ-16.E3 |
| 2C.4 | UJ-17.S54, UJ-17.S27, UJ-01.S13, UJ-02.E6, UJ-15.S15, UJ-17.E38 |
| 2C.3 | UJ-16.S6, UJ-16.S25, UJ-17.S35, UJ-17.S36, UJ-17.E27, UJ-02.S2 |
| 2C.5 | UJ-02.S5, UJ-17.S26, UJ-17.S52, UJ-17.S53, UJ-15.S30, UJ-15.S14 |
| 2C.9 | UJ-15.S28, UJ-02.S15, UJ-02.E4, UJ-15.E1, UJ-15.S2, UJ-14.S12 |
| 2C.10 | UJ-14.S19, UJ-17.E17, UJ-15.E3, UJ-16.S5, UJ-02.S10, UJ-16.E10 |
| 2D.1 | UJ-02.S3, UJ-15.S21, UJ-15.S23, UJ-15.E10, UJ-16.E5, UJ-15.S16 |
| 2D.2 | UJ-14.E12, UJ-14.E13, UJ-17.S47, UJ-17.S55 |
| 2D.3 | UJ-17.S40, UJ-17.E18, UJ-17.S37, UJ-17.E43 |
| 2D.4 | UJ-15.E2, UJ-15.E27, UJ-16.S24, UJ-17.S45, UJ-17.S46, UJ-17.E21 |
| 2D.5 | UJ-17.S57, UJ-17.E29, UJ-17.S66, UJ-17.E37, UJ-17.S41, UJ-14.E4 |
| 2D.6 | UJ-15.S37, UJ-15.E26 |
| 2D.7 | UJ-15.S36, UJ-17.E40 |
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
| 2D.22 | UJ-14.S28, UJ-14.E26, UJ-15.S41 |
| 2D.23 | UJ-14.S29, UJ-14.E29, UJ-15.S42, UJ-15.E30, UJ-16.S38, UJ-16.E31 |
| 2D.24 | UJ-15.S43, UJ-14.S30, UJ-14.E28, UJ-16.S39, UJ-14.E27 |
| 2D.25 | UJ-17.S83, UJ-17.E64, UJ-16.S40, UJ-16.S41, UJ-16.E32, UJ-16.E33 |
| 2D.26 | UJ-17.S85, UJ-17.E66 |
| 2D.27 | UJ-16.S95, UJ-16.S96, UJ-16.E85 |
| 2E.1 | UJ-16.S9, UJ-16.S10, UJ-17.S42, UJ-17.E19, UJ-13.S3, UJ-17.S34 |
| 2E.2 | UJ-15.S18, UJ-15.S19, UJ-15.E9, UJ-15.E67, UJ-16.S14, UJ-11.S11, UJ-17.E39 |
| 2E.3 | UJ-11.S10, UJ-11.E10, UJ-13.S10, UJ-13.E2 |
| 2E.4 | UJ-17.S48, UJ-17.E23, UJ-17.E24, UJ-17.E67, UJ-17.E68, UJ-17.E69, UJ-17.E70 |
| 2E.5 | UJ-16.S26, UJ-16.S29, UJ-15.S34, UJ-16.E13, UJ-15.E23 |
| 2E.5a | UJ-15.S44 |
| 2E.6 | UJ-17.S64, UJ-17.S65, UJ-17.E32, UJ-17.E33, UJ-17.E34 |
| 2E.7 | UJ-16.E8, UJ-17.E25 |
| 2E.8 | UJ-16.S43, UJ-16.S44, UJ-16.E35, UJ-16.E36 |
| 2E.9 | UJ-17.S87, UJ-17.E71, UJ-15.S45, UJ-15.E31, UJ-14.E30 |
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
| 2F.9 | UJ-16.S50, UJ-16.S51, UJ-16.E40, UJ-16.E41 |
| 2F.9a | UJ-15.S48, UJ-15.E35 |
| 2F.9b | UJ-13.S17 |
| 2F.9c | UJ-17.S90, UJ-17.E74 |
| 2F.9d | UJ-16.S56, UJ-16.E46, UJ-16.E47, UJ-15.S49, UJ-15.E36 |
| 2F.9e | UJ-16.S57, UJ-16.S58, UJ-16.S59, UJ-16.E48 |
| 2F.9f | UJ-13.S18, UJ-13.S19, UJ-13.S20 |
| 2F.9g | UJ-17.E101 |
| 2F.9h | UJ-17.S101, UJ-17.E102 |
| 2F.9i | UJ-17.E117, UJ-17.E118 |
| 2F.10 | UJ-16.S52, UJ-15.S46, UJ-15.E32, UJ-16.S55, UJ-16.E45, UJ-17.S91, UJ-17.E91, UJ-16.E61, UJ-16.E62 |
| 2F.11 | UJ-15.S47, UJ-15.E33, UJ-15.E34, UJ-17.S94, UJ-17.E94, UJ-17.E95 |
| 2F.12 | UJ-17.S89, UJ-17.E73, UJ-16.S53, UJ-16.E42, UJ-16.E43, UJ-16.E60 |
| 2F.13 | UJ-16.S54, UJ-16.E44 |
| 2F.14 | UJ-14.S33, UJ-14.S34, UJ-14.E33, UJ-14.E36, UJ-14.E37, UJ-14.E38, UJ-15.S57, UJ-16.S66, UJ-17.S96, UJ-17.E97 |
| 2F.15 | UJ-14.S35, UJ-14.E34 |
| 2F.16 | UJ-14.S36, UJ-14.E35 |
| 2F.17 | UJ-16.S67, UJ-15.S58, UJ-15.E57, UJ-17.S98, UJ-17.S182, UJ-17.E96 |
| 2F.18 | UJ-15.S61, UJ-15.S63, UJ-15.E61, UJ-15.E63, UJ-15.E64, UJ-16.S70 |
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
| 2F.29 | UJ-02.S116, UJ-02.S117, UJ-02.E108 |
| 2F.30 | UJ-17.S150, UJ-16.S85, UJ-16.S86, UJ-16.S87, UJ-16.S92 |
| 2F.31 | UJ-16.S89, UJ-16.S90, UJ-16.E83 |
| 2F.32 | UJ-14.S41, UJ-14.S42, UJ-14.S43, UJ-15.S70, UJ-15.S71 |
| 2F.33 | UJ-02.S119 |
| 2F.34 | UJ-14.S45, UJ-14.S46, UJ-17.S216, UJ-17.S217, UJ-17.S218, UJ-17.S219, UJ-14.E39, UJ-17.E218, UJ-17.E219, UJ-17.E220, UJ-17.E221, UJ-17.E222, UJ-17.E223 |
| 2F.35 | UJ-17.S230, UJ-17.S231, UJ-17.S232, UJ-17.S233, UJ-17.S234, UJ-17.S235, UJ-17.E230, UJ-17.E231, UJ-17.E232, UJ-17.E233, UJ-17.E234, UJ-17.E235, UJ-17.E236, UJ-17.E237, UJ-17.E238 |
| 2F.36 | UJ-17.S220, UJ-17.E224 |
| 2G.1 | UJ-02.S8, UJ-15.E11, UJ-15.E13, UJ-15.S17, UJ-15.E6, UJ-16.S22, UJ-15.S68 |
| 2G.2 | UJ-02.S11, UJ-02.S12, UJ-02.E10, UJ-02.E12, UJ-02.E13, UJ-02.E15, UJ-15.S69 |
| 2G.3 | UJ-16.S15, UJ-16.S16, UJ-16.S19, UJ-16.S20, UJ-16.E9, UJ-16.S76 |
| 2G.4 | UJ-16.S17, UJ-16.S18, UJ-16.S77 |
| 2G.5 | UJ-13.S8 |
| 2G.6 | UJ-17.S56, UJ-16.S27, UJ-16.E14, UJ-14.S22, UJ-14.E15, UJ-17.S108, UJ-17.S109 |
| 2G.7 | UJ-17.S151, UJ-16.S88, UJ-16.S91, UJ-02.S118 |
| 2H.1 | UJ-19.S14, UJ-19.S15, UJ-19.S16, UJ-19.E13, UJ-19.E14, UJ-19.E15, UJ-19.S40, UJ-19.S41, UJ-19.E40, UJ-19.E41, UJ-19.E42 |
| 2H.2 | UJ-19.S17, UJ-19.S18, UJ-19.E17, UJ-19.E18, UJ-19.E35, UJ-19.E43 |
| 2H.3 | UJ-19.E31 |
| 3A.1 | UJ-03.S11, UJ-03.E16 |
| 3A.2 | UJ-03.S12, UJ-03.E12, UJ-03.S16 |
| 3A.3 | UJ-03.S13, UJ-03.E14, UJ-03.S15, UJ-03.S17, UJ-03.E18, UJ-03.E19 |
| 3A.4 | UJ-03.S5, UJ-03.S9, UJ-03.E17, UJ-03.S40, UJ-03.E40 |
| 3A.5 | UJ-11.S6, UJ-11.E6, UJ-11.E26, UJ-11.E27, UJ-11.E28 |
| 3A.6 | UJ-03.E11 |
| 3A.7 | UJ-03.S14, UJ-03.E13 |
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
| 4A.1 | UJ-18.S1, UJ-18.S2, UJ-18.E7, UJ-18.E2, UJ-18.E11, UJ-18.S40, UJ-18.E40 |
| 4A.2 | UJ-18.S3 |
| 4A.3 | UJ-18.S4, UJ-18.E3, UJ-18.E6 |
| 4A.4 | UJ-18.S5, UJ-18.S6, UJ-18.E1, UJ-18.E4, UJ-18.E9, UJ-18.E8 |
| 4A.5 | UJ-18.S7, UJ-18.E5, UJ-18.S8 |
| 4A.6 | UJ-18.S16, UJ-18.E13, UJ-18.E14 |
| 4B.1 | UJ-18.S9, UJ-18.S10 |
| 4B.2 | UJ-18.S11, UJ-18.E12 |
| 4B.3 | UJ-18.S12, UJ-18.E21 |
| 4B.4 | UJ-18.S17, UJ-18.S23, UJ-18.E15 |
| 4B.5 | UJ-18.S15, UJ-18.S24, UJ-18.E20 |
| 4B.6 | UJ-18.S18, UJ-18.S20, UJ-18.E17, UJ-18.E22 |
| 4B.7 | UJ-18.S21, UJ-18.S22, UJ-18.E18, UJ-18.E19 |
| 4B.8 | UJ-18.S13, UJ-18.E10, UJ-18.S41 |
| 4B.9 | UJ-18.S14, UJ-18.S19, UJ-18.E16 |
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
| 6B.7 | UJ-02.S87, UJ-02.S88, UJ-02.S89, UJ-02.E82, UJ-02.E83 |
| 6B.8 | UJ-02.S90, UJ-02.S91, UJ-02.S92, UJ-02.E84, UJ-02.E85, UJ-02.E86 |
| 6B.9 | UJ-02.E17, UJ-02.E89, UJ-02.E90, UJ-02.E91, UJ-02.E92, UJ-02.E93 |
| 6B.1 | UJ-02.S6, UJ-02.E8, UJ-02.S31, UJ-02.S32, UJ-02.E33, UJ-02.E34 |
| 6C.0 | UJ-03.S70, UJ-03.S71, UJ-03.S72, UJ-03.S74, UJ-03.E70, UJ-03.E71, UJ-03.E72, UJ-09.S70, UJ-09.E70 |
| 6C.1 | UJ-03.S2, UJ-03.S73, UJ-03.E6, UJ-03.E8, UJ-03.E73 |
| 6C.2 | UJ-03.E15, UJ-17.E35, UJ-03.E4 |
| 6C.3 | UJ-03.S3, UJ-03.E7, UJ-03.S31, UJ-03.S36 |
| 6C.4 | UJ-03.S6, UJ-03.E5, UJ-03.S33, UJ-03.E31 |
| 6C.5 | UJ-03.S8, UJ-03.S10, UJ-03.E9, UJ-03.S32, UJ-03.E30, UJ-04.S60 |
| 6C.6 | UJ-03.S4, UJ-03.E3, UJ-03.S30, UJ-03.E38, UJ-03.E39, UJ-03.S47 |
| 6C.7 | UJ-03.S1, UJ-03.E2, UJ-03.E1, UJ-04.S63 |
| 6C.8 | UJ-03.S7, UJ-03.E10, UJ-03.S45, UJ-03.S48 |
| 6C.9 | UJ-07.S2, UJ-07.E2, UJ-07.E4 |
| 6C.11 | UJ-03.S46 |
| 6C.12 | UJ-03.S37, UJ-03.S38, UJ-03.E36, UJ-03.E37, UJ-03.E47, UJ-03.E48 |
| 6C.13 | UJ-06.S26, UJ-06.S30, UJ-06.E26, UJ-06.E28, UJ-06.E30 |
| 7A.1 | UJ-09.S1, UJ-09.E1, UJ-09.E3, UJ-09.E7, UJ-09.E30 |
| 7A.2 | UJ-09.S11, UJ-09.E5, UJ-09.S50 |
| 7A.3 | UJ-09.S10, UJ-09.S31, UJ-09.E42 |
| 7A.15 | UJ-09.S98, UJ-09.S99, UJ-09.S100, UJ-09.S101 |
| 7A.4 | UJ-09.S3, UJ-09.S4, UJ-09.E2, UJ-09.E10, UJ-09.E8, UJ-09.S30 |
| 7A.5 | UJ-09.S2, UJ-09.S8, UJ-09.E9, UJ-19.E21, UJ-09.S32 |
| 7A.6 | UJ-09.S5, UJ-09.E4 |
| 7A.7 | UJ-09.S6, UJ-09.S42, UJ-09.S51, UJ-09.E43, UJ-09.E49, UJ-09.E53 |
| 7A.8 | UJ-09.S7, UJ-09.E6 |
| 7A.9 | UJ-09.S9, UJ-09.E46, UJ-09.S55, UJ-04.S61 |
| 7A.10 | UJ-09.S12, UJ-09.S33, UJ-09.S44, UJ-06.S28, UJ-06.S29, UJ-06.E31 |
| 7A.11 | UJ-09.S41, UJ-09.S47, UJ-09.S52, UJ-09.S54, UJ-09.E41, UJ-09.E45 |
| 7A.12 | UJ-03.E45, UJ-03.E46, UJ-09.E47, UJ-09.E51, UJ-09.E56, UJ-06.E32 |
| 7A.13 | UJ-09.S45, UJ-09.S46, UJ-09.S49, UJ-09.E48, UJ-09.E52, UJ-09.E54, UJ-09.E55 |
| 7A.14 | UJ-09.S43, UJ-09.S48, UJ-09.S53, UJ-09.E44, UJ-09.E50 |
| 7B.1 | UJ-03.S86, UJ-03.E86 |
| 7B.2 | UJ-09.S80, UJ-09.S81, UJ-09.S94, UJ-09.E89, UJ-09.E80 |
| 7B.3 | UJ-09.S82, UJ-09.S93, UJ-09.S83, UJ-09.E81 |
| 7B.8 | UJ-09.S87, UJ-09.S95, UJ-09.S88, UJ-09.E85 |
| 7B.4 | UJ-09.S84, UJ-09.S92, UJ-09.S85, UJ-09.S86, UJ-09.E82, UJ-09.E83, UJ-09.E87, UJ-09.E88, UJ-09.E90, UJ-09.E84, UJ-09.E92 |
| 7B.5 | UJ-09.S89, UJ-09.S91, UJ-09.E91, UJ-09.E86 |
| 7B.10 | UJ-09.S96 |
| 7B.9 | UJ-09.S90 |
| 7B.6 | UJ-03.S87, UJ-03.S90, UJ-03.E88, UJ-03.E87 |
| 7B.7 | UJ-03.S88, UJ-03.S89 |
| 8A.1 | UJ-04.S1, UJ-04.E8, UJ-04.S52, UJ-04.S53, UJ-04.S54, UJ-04.E50, UJ-04.E52 |
| 8A.2 | UJ-04.S9, UJ-04.S41, UJ-04.E51 |
| 8A.3 | UJ-04.S2, UJ-04.S7, UJ-04.E5, UJ-04.E4, UJ-04.S40, UJ-04.S62, UJ-04.E60 |
| 8A.4 | UJ-04.S8 |
| 8A.5 | UJ-04.S11, UJ-04.E6 |
| 8A.6 | UJ-04.S3, UJ-04.S10, UJ-04.E1, UJ-04.E9, UJ-04.S42, UJ-04.S50, UJ-04.S51 |
| 8A.7 | UJ-04.S4, UJ-04.E2 |
| 8A.8 | UJ-04.S5, UJ-04.E10, UJ-04.E3, UJ-04.S55, UJ-04.S56, UJ-04.E54, UJ-04.E55 |
| 8A.9 | UJ-04.S6, UJ-04.E40 |
| 8A.10 | UJ-04.S12, UJ-04.E11, UJ-04.E53 |
| 9A.1 | UJ-08.S1, UJ-08.E1 |
| 9A.2 | UJ-08.S2, UJ-08.E2, UJ-08.S30, UJ-08.E30, UJ-08.E31 |
| 9A.3 | UJ-08.S6, UJ-08.E6 |
| 9A.4 | UJ-08.S3, UJ-08.S4, UJ-08.E4, UJ-08.E5, UJ-08.S32 |
| 9A.5 | UJ-08.S5 |
| 9A.6 | UJ-08.S7, UJ-08.E3, UJ-08.S31 |
| 9B.1 | UJ-10.S1, UJ-10.E5, UJ-10.E2 |
| 9B.2 | UJ-10.S2, UJ-10.S3, UJ-10.S50, UJ-10.S51, UJ-10.S52, UJ-10.E3, UJ-10.E50, UJ-10.E51, UJ-10.E52, UJ-10.E53, UJ-10.E54 |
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
| 10A.2 | UJ-06.S3, UJ-06.E6, UJ-06.E8, UJ-06.E27 |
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

Self-check (run after every change to this table or to the phase rows; must print nothing): the step IDs of this table equal the steps of all phases in the *Phases* table, each exactly once.

## 8. Risks and Their Slice-Level Mitigation

| Risk | Mitigation | Where |
| :--- | :--- | :--- |
| NgGoRPC v2 (released 2026-12-06) differs from the option names in AGENTS §5 | A compile test references every named option and method before anything is built on it | K1 |
| The raw RPC client for denial steps does not run outside Angular | `NgGoRpcClient` runs in the Node test process with a ticket fetched through the context's cookies (`e2e/fixtures/rpc.ts`) | K3 |
| The bundle budget is unrealistic | The empty shell stays under the enforced 102 400 bytes gzip and 92 160 bytes with Brotli (`REQ-TECH-SYS-004`); watch the number in every slice profile | K1, then every slice |
| Flaky "live" tests with zero retries | Clock + `quiesce` instead of waits; every new test runs five times before a slice is accepted; the full suite runs on every push with zero retries | every slice |
| Agents weaken gates to get green | Gate configuration, thresholds and `steps.tsv` are orchestrator-only; the diff of a slice may not touch them | every slice |
| Fixture drift over 250 tests | One seed package with exported constants; tests never hold literals of names, dates or WS | K2 onward |
| Mailpit cannot reject a single recipient | Check in 1A.7; else a local SMTP stub in the harness | 1A.7 |
| The OAuth registrations arrive late | Phases 1–2 run locally without them; 1C.4 tests against local providers | 1C.4 |
| The old databases of the partner school (delivered with their field lists, 2026-12-08) do not match the import files | The imports take fixed CSV files (roster, catalog, staff pay profiles); the old databases are turned into them by hand, once or several times, on a copy at the school outside the repository, with an agent writing the transformation scripts if needed (owner, 2026-12-12); no real field name, record or script of that conversion enters the repository | 1A.4, 2E.4, Phase 4 |
| On a Linux host the toolchain container runs as uid 0, so files it writes into the bind-mounted checkout (`ci/.out`, `e2e/.bin`, `backend/web/dist`, `frontend/dist`) belong to root | Fix when a Linux developer machine or self-hosted runner is used | K8 |
| A slice turns out larger than one run | The agent stops after the happy-path steps, reports, and the orchestrator splits the slice here in the plan | every slice |
| One PDF writer for lists and reports | Built once in 2E.1 with a golden-file test; 2G.2 and 2G.4 only add layouts | 2E.1 |

## 9. Later Phases

The slices of Phase 3 are in [§6a](#6a-phase-3-finance-and-meals) (planning issue [#195](https://github.com/helios57/schulkern/issues/195)), those of phases 4–11 in [§6b](#6b-phases-411).

**Before a slice starts:** its boards are drawn ([design/README §6](../design/README.md)), and its journeys have a *Phone* line and `(screens: …)` on every step that shows a screen. That is done for phases 3–11; open are the boards of `UJ-19` in milestone 1D (*Boards to draw*).

**Open from phase 0, not yet in a slice:** pruning published events older than 7 days ([REALTIME §2](architecture/REALTIME-AND-TRANSPORT.md)); it belongs with the retention jobs and is planned with them.

**3: Finance & meals** (owner, 2026-12-08: directly after Phase 2, that is after milestone 2G, owner 2026-12-12; so the partner school can drop its old databases and licences). `finance`: split contracts with Rappen splits, deposits, variable charges from `billable_lines`, credit notes; QR-bill v2.4; camt `.001.08` reconciliation; Banana CSV; dunning; GeBüV archive; the childcare cost certificate (`UJ-05.S7`, `S39`: the care share of the tuition, per debtor, without meals; paid care joins with `care` in Phase 6). `meals`: subscriptions per weekday, billed in advance per billing period (school year, until Christmas, until Easter), single-day changes by the guardian, cutoff, a cancelled meal credited only as *Kulanz*, weekly menu with allergens, staff and guest meals at their own price, kitchen view on a paired tablet (device pairing, `REQ-CUST-GOV-020`; the pairing slice extends the `UJ-11.S8` test: the paired tablet keeps its own appearance). Every billable meal is a core `billable_lines` row: `finance` invoices it, and without `finance` it leaves through the `BillingSink` CSV (`UJ-03.E11`). **Meals without absences:** `meals` never calls `absences`. A family cancels a meal in `meals` itself (`UJ-03.S11`); when `absences` arrives in Phase 6 it emits the core fact `StudentAbsenceChanged` and `meals` registers a handler that cancels the meals of those days in the same transaction ([ADR-24](DECISIONS.md)). With `absences` off the fact never occurs, so the handler is simply never called; no interface default is needed. Exit: generated QR-bills validate against the SIX samples; a camt file reconciles idempotently; `meals` passes its steps alone (`alone-meals`, also without `finance`) and `finance` alone (`alone-finance`).

**4: Payroll** (owner, 2026-12-08: directly after Phase 3, so the partner school can also drop its old staff database; [ADR-28](DECISIONS.md)). The journey is [UJ-18](user-journeys/UJ-18-payroll.md). `payroll`: rate sets per calendar year and pay profiles with history (IBAN and AHV number field-encrypted with `internal/crypto`); the monthly run (draft, recompute, warnings, approval by the school admin with step-up); payslip PDFs from the in-house writer; one `pain.001.001.09` file per run from the shared `internal/iso20022` package (it never imports `finance`); correction runs; the monthly withholding tax list; in January the salary certificates in the layout of form 11 and the AHV annual list as CSV and PDF. The certificate carries the PDF417 barcode of Swissdec *Anhang 5* (`internal/pdf417`), so its printed copy serves the tax office; the pay profiles come in once from the old staff database (`UJ-18.S16`). No Swissdec transmission, no cantonal tax tables, no values export. Exit: a September run of the seed staff gives the payslip figures of `UJ-18` to the Rappen; the payment file passes the Swiss Payment Standards schema; an approved run cannot change; `payroll` passes its steps alone (`alone-payroll`).

**5: Theme studio, schedules & accounts.** School theme by the admin ([ADR-26](DECISIONS.md): five values, PNG logo, live restyle), switching languages and sign-in providers off, the office's handling of other people's calendar links; half-day schedules (`bit(10)`, `WITHOUT OVERLAPS`, `PERIOD` FK) and change requests; passkeys, four-eyes recovery, offboarding (password sign-in is Phase 1, slice 1C.1); scheduled HTTPS roster fetch. Exit: a schedule change runs end to end, alone and together with `epochs` (the planner then warns about windows outside the attended half-days, through `Presence`).

**6: Health, learning & daily operations.** `health` (`audit` schema DDL, health profiles, key rotation); learning reports and support plans (`SHOULD`); absences cascading through in-transaction handlers to `meals` (built in Phase 3), `bus` and `care`; bus manifest with the offline vault; care with pickup verification and the *darf allein gehen* setting; paid care bookings join the childcare cost certificate of `finance` (Phase 3); substitutions; A4 fallback prints. Exit: one absence updates every enabled feature in one transaction, and `absences`, `bus` and `care` each pass their steps alone.

**7: Safety.** Roll call, missing-child cases and escalation, late/early pickups, proxy absences, pickup restrictions, emergency broadcasts with acknowledgements. Exit: an unreported absence raises the alert live and escalates.

**8: Communication.** Announcements with RSVP, read receipts and nudges; photo consent; Web Push (`SHOULD`); threads with quiet hours; conferences; the child calendar fed by every enabled feature through `CalendarSource`. Exit: quiet hours hold and release messages on time; two parents racing for one conference slot get one booking.

**9: Admissions & lifecycle.** Inquiry form, pipeline, trial days, offer, atomic acceptance through `Lifecycle`; address and guardian changes with live rights invalidation; withdrawal with exit checklist. Exit: an inquiry becomes an enrolled student without re-typing.

**10: Privacy & M365.** Co-consent, DPO viewer, DSAR export, retention job, deletion requests, privacy notices; M365 via Graph ([ADR-17](DECISIONS.md)) with the school setting of the grade it starts from (`REQ-CUST-GOV-024`; its journey step in `UJ-06` is written with this phase). Exit: a data export contains every enabled feature's data; expired data is deleted on the simulated date.

**11: Release.** Full day-1 import with all features, pupil lists on request, remaining operator commands and watchdog alerts, maintenance notice and reload prompt, incident response, benchmark on `1 vCPU / 1 GB`. The own-VM install path is built only if a school asks for it. Exit: the benchmark meets the budgets of [OVERVIEW](architecture/OVERVIEW.md).
