# Implementation Plan

## Status

Update this section in the last commit of every session ([CLAUDE.md](../CLAUDE.md) rule 11).

| | |
| :--- | :--- |
| **Phase** | 0, in progress. Slice K1 is built (commit `9f22afe`) and accepted after six review rounds and a clean confirmation review (2026-12-08): scaffold, per-test harness, `ci/gates.sh` (21 gates plus the database sweep, all green locally), `ci/profile.sh` with the baseline. Review round 1 found 25 points (the gate runner judged only a gate's last command), fixed in `b79ae15`. Round 2 found 13 more (skipped tests passed, the release binary was never run, two runs at once destroyed each other's databases), fixed in `d9e82cc`. Round 3 found 7 more and no blocker (texts lost on a locale switch, unwatched second browser contexts, a test clock at the real time, fixed waits and the browser clock passing the gates), fixed in `cceacc3`. Round 4 found 3 more and no blocker (two control calls at once counted as a leak, `clean.sh --stale` could remove foreign projects, the text gate missed bound attributes and rejected ordinary code); repeated gate runs then showed two flaky tests (the leak check saw the goroutine of its own deadline context; the test build cut the control listener before `POST /shutdown` was answered); all fixed in `5149435`. Round 5 found nothing in the product code, the harness or the tests, and 2 points with 4 nits in the scripts and checkers (a plain run of the toolchain image counted as a gate run, the time gate rejected `time.Sleep` in a `testing/synctest` bubble), fixed in `3da90a8`. Round 6 was clean with nits: no blocker and nothing that had to be fixed (three gate runs, Go tests with `-race` ten times, 75 of 75 smoke runs, profile without a regression); the nits (the lock of a killed run stalled the next run for two minutes, a too wide exemption in the text gate, the profile build on the gate's binary path) are fixed in `19abe64`, and the profile baseline is rewritten for the 15 tests. A confirmation review of `19abe64` found no defect; its two one-line nits are fixed in `8655b10`. `ci/selftest.sh` now plants 255 violations the gates must catch; there are 109 Go tests and 15 Playwright smoke tests. The GitHub workflow first ran on 2026-12-08, after the owner allowed pushing `main`. K2 (login chain) is built in `946a32d` and accepted after one clean review. K3 (transport and identity) is built in `6babadb`: three steps green, gates green, release binary 17.7 MB (grpc linked by `wsgrpc`), initial bundle 76.8 KB; accepted after one clean review (two harmless nits: the authz matrix test sees only imported proto packages, handled in K4; no self-test plant for the release-binary gate yet). K4 (live chain with feedback) is built in `8ab9226`: four steps green, gates green, initial bundle 79.2 KB, release binary 18.0 MB; accepted after one clean review (nits: a subscriber matching more than 64 events of one relay batch is reset and resumes — revisit when a feature writes many school-wide events at once, e.g. the draw; up to 30 s without a relay leader during a rolling deploy — K8; a double slash in feedback image links with a trailing-slash base URL — fixed in K5). K5 (staff MFA) is built in `ef5b5fa`: six steps green, gates green, initial bundle 79.7 KB, release binary 18.25 MB, Argon2 the CPU hot spot as intended; accepted after one clean review (36 generated QR codes decoded by an independent decoder; three harmless nits left as is). K6 (init and boot checks) is built in `419b064`; it also fixed a K4 bug that stopped the release binary from starting in production (the disabled feedback routes clashed with `GET /`). K7 (feature registry) is built in `12bcd60`: 22 gates including `import-graph`, 259 self-test plants. Their review: K7 clean; K6 had one real defect (bootstrap kept its version inside the school database, so a backup as the app role failed and a restore skipped the role set-up), fixed in K8. K8 (image, manifests, backup) is built in `fb12499`; its review found one real defect (the bootstrap Job was an ArgoCD PreSync hook, so the first sync into an empty namespace found no database), fixed in `7142373` (Sync hook in wave 1, app in wave 2). K9 (upgrade and rollback) is built in `e809ccb`; its review found that the shutdown reset was asserted only on the old binary, fixed in `2b73f44`. K10 (test instance and demo mode) is built in `8f82460`: the owner's demo mode (`REQ-TECH-QA-012`, `SCHULKERN_DEMO=1`, role picker without login, nightly `schulkern demo-reset`, optional videos link) and migration `0007_auth_demo`; three new steps (`UJ-13.S11`, `E7`, `E8`). **Milestone 0 is built:** K1–K10 green, the step gate reports 33 of 33 steps; the K10 code review and the milestone-0 security review are running. The first GitHub gates run failed only because the hosted runner's disk was over 90 % full (`/readyz` refused), fixed in `a1dc948`. Making-of: `docs/making-of/PROMPTS.md`, regenerated with `ci/making-of.sh` at the end of each session. |
| **Milestone** | 0 (walking skeleton, slices K1–K10) |
| **Accepted build** | none |
| **Next slice** | 1A.1 (people and dashboard; built, in review); the journey videos (V1) may run in parallel |
| **Steps green** | 33 of 313 in phases 0–2 (K2: `UJ-01.S6`, `E6`, `E7`; K3: `UJ-01.E2`, `E3`, `E4`; K4: `UJ-13.S9`, `E6`, `S5`, `E5`; K5: `UJ-01.S3`, `S8`, `S9`, `S10`, `E5`, `E9`; K6: `UJ-12.E1`, `E7`; K7: `UJ-13.E3`; K8: `UJ-12.S1`, `S4`, `E2`, `E5`, `E6`; K9: `UJ-12.S2`, `S3`; K10: `UJ-13.S4`, `S6`, `S7`, `E4`, `S11`, `E7`, `E8`) |
| **Last green commit** | `8d63731` (local gates by the orchestrator; pushed). Milestone 0 accepted (2026-12-08): K10 review (2 findings, fixed in `7c3eec6`), milestone-0 security review (5 findings, fixed in `e3f80e0`), confirmation review (3 findings: demo feedback instance cap and image removal, atomic limits, per-package coverage gate; fixed in `8d63731`), second confirmation review clean (nit: the blob lock has no interleaving test). Repository public since 2026-12-08, history rewritten once (`0fbbbdd`). |
| **Build on the test instance** | none |
| **Order of phases 3–10** | owner, 2026-12-08: Phase 3 is `finance` and `meals`, directly after Phase 2, because the partner school wants to drop its old databases and licences soon; Phase 4 is the small `payroll` feature, so the school can also drop its old staff database ([ADR-28](DECISIONS.md)); Phases 5–10 follow in the order listed below ([ADR-24](DECISIONS.md)) |
| **Open feedback** | none |

**Open owner questions**
1. Which administration software does the school use, and what does its export look like? Unknown; the owner has asked the school (2026-12-07). Until answered, the roster comes in as the CSV files of [ADR-24](DECISIONS.md). The same holds for an export of the existing modules and offerings: its format is unknown (asked); until then the catalog import takes the two CSV files of `REQ-CUST-ACAD-022`.
2. The Microsoft/Google OAuth client registrations (the owner decides; needed when slice 1C.4 starts, for real providers on the test instance; 1C.4 itself tests against local `httptest` providers).

**Answered**
- Findings from the current administration database (owner, 2026-12-08; question 14, all yes): grades 0 (playgroup) and 12 (a voluntary 10th school year) besides HarmoS 1–11 (AGENTS §5, DATA-MODEL); sites in the school settings, each class and room belongs to one, the people, class, kitchen and bus views filter by site (`REQ-CUST-GOV-024`, `UJ-17.S62`, slice 1B.2); the childcare cost certificate ships in Phase 3, paid care joins with `care` (`REQ-CUST-FIN-016`, `UJ-05.S7`); lunch is billed in advance per weekday and period (year, until Christmas, until Easter), a cancelled meal is credited only as *Kulanz* (`REQ-CUST-OPS-004`, `UJ-03.S11`, `UJ-03.E11`); staff lunches with their own price in Phase 3 (`REQ-CUST-OPS-014`, now `SHOULD`, `UJ-03.S9`); the statistics export also covers staff (`REQ-CUST-ADM-011`, `UJ-07.S7`); each child has a *darf allein gehen* setting shown with the pickup persons (`REQ-CUST-OPS-011`, `UJ-03.S4`, Phase 6); a class phone list with consent only (`REQ-CUST-COMM-017`, `UJ-04.S12`, `UJ-04.E11`, Phase 8); the day-1 import skips stored passwords of external platforms (`REQ-CUST-GOV-009`, `UJ-07.S1`); no ID cards unless the school asks (requirements, out of scope).
- Owner answers of 2026-12-08 (questions 12 and 13, addresses, demo):
  - Payroll ([ADR-28](DECISIONS.md)): the payslip is a download after sign-in, finance prints it for staff without an account, never a mail attachment; a change of a pay profile notifies nobody; the AHV annual list goes through the fund's portal or on paper; the pay profiles are imported once from the field list of the old staff database. The salary certificate carries the 2D barcode of Swissdec *Anhang 5*, generated by Schulkern (`internal/pdf417`, ported from `boombuler/barcode/pdf417`, MIT); if the tax office ever rejects it, the office enters the certificates in the free SSK program; no values export.
  - Module details: no achieved level on the completion sheet; a missing test or hand-in goes into the comment while the completion stays *Offen* (for now); the signed paper module choice is dropped; the year report with a remark per subject belongs to the learning reports (`REQ-CUST-ACAD-014`) and teachers use the list of their students until then (for now); the enrolment window defaults to four weeks before to one week after the epoch start.
  - Printing: everything is printable. Every screen prints, or saves as PDF, through one print stylesheet (`REQ-TECH-RPC-013`, `UJ-17.S61`, slice 1A.10); the module catalogue and the coach's week overview become server PDFs (`REQ-CUST-ACAD-023`, `UJ-15.S34`, `UJ-16.S29`, slice 2E.5); no folder labels.
  - Addresses: a student's address may equal a guardian's, a staff member's or another student's; a student gets her own sign-in only with an address no other account uses.
  - Demo addresses: the demo personas use fictional role addresses on the demo domain (`SCHULKERN_DEMO_MAIL_DOMAIN`); the demo accepts and mails no other domain; `SCHULKERN_TESTERS` is not used on the public demo.
- Payroll (owner, 2026-12-08): the partner school runs its salaries through its old staff database and wants to drop it ("nothing complicated": monthly salaries of a few teachers and staff). A small `payroll` feature becomes Phase 4, directly after `finance` and `meals`; the later phases move down by one. Scope and facts: [ADR-28](DECISIONS.md), `REQ-CUST-PAY-001`–`011`, [UJ-18](user-journeys/UJ-18-payroll.md).
- Production hosting (school's head, 2026-12-08): the partner school hosts its production instance on its own server with docker compose (`deploy/compose.production.yaml`); the domain is set at installation ([ADR-25](DECISIONS.md)). It will send the field lists of its databases.
- Video subtitles, care certificate, Google linking (owner, 2026-12-08): the journey-video subtitles are translated into `fr-CH`, `it-CH` and `en` after Phase 2; the childcare cost certificate (`UJ-05.S7`) ships with `finance` in Phase 3 (revised the same day with question 14; paid care joins with `care` in Phase 6); linking a Google account from the account page stays with passkeys in Phase 5 (`UJ-11.S18`), sign-in with Google through an invitation comes in 1C.4.
- Owner answers of 2026-12-08 (questions 2, 5, 7–11):
  - The five items from the screenshots of the current module system (`REQ-CUST-ACAD-023`–`027`) are part of Phase 2 (slices 2D.5, 2E.5, 2F.4, 2G.6); the control sheet stays a printout filled in by hand; only the school admin enrols several students at once; removing all enrolments of a student at once is covered by the withdrawal (Phase 9); an offering occupies at most two consecutive time windows; teachers see guardians' addresses only with `comm` (Phase 8), until then the office has them.
  - A module can be marked *Zählt nicht in der Auswertung*: it stays in the plan and the reports and is left out of the WS and completion sums, like study time (`REQ-CUST-ACAD-028`, `UJ-14.S22`, `UJ-14.E15`, slice 2G.6). A teacher may delete her own module while it was never offered; once offered it can only be archived (`REQ-CUST-ACAD-029`, `UJ-14.S23`, `UJ-14.E14`, slice 2A.9).
  - The room double-booking warning (`REQ-CUST-ACAD-017`, `UJ-02.E7`) is built in Phase 2 (slice 2A.8); it stays a warning, never a block.
  - The school theme studio comes after the new Phase 3 (finance and meals), in Phase 4 (Phase 5 since payroll became Phase 4); personal appearance stays in Phase 1.
  - Second factor: 10 attempts per account per 15 minutes (TOTP or recovery code, right or wrong); the recovery-code list is its own view after activation, drawn on the `Totp` board.
  - Operations: the field keys are required on the test instance too; every run of `schulkern bootstrap` sets the app role's password from the Secret (rotation = Secret change + sync); the first admin's default name is "Schul Admin" until she changes it.
  - Features: a feature's HTTP routes sit under one prefix `/api/v1/<feature>/…`, checked from the first feature on; the registration point for maintenance hooks comes with `epochs`.
  - Sign-in order: sign-in link and password first, Microsoft and Google afterwards. Password sign-in moves into Phase 1 as slice 1C.1 (`UJ-11.S14`, `UJ-11.E3`, `UJ-11.E11`); Microsoft and Google follow as slice 1C.4 at the end of Phase 1; passkeys stay with the theme studio, now Phase 5 (`UJ-11.S18`, split from `UJ-11.S14`). SMTP for the demo: the hosting side uses Google's SMTP relay.
  - Phase order: Phase 3 is `finance` and `meals` (see the Status row); the old Phases 3–6 become 4–7 and the old Phase 7 (`finance`) becomes part of 3. Later the same day `payroll` became Phase 4, and these phases moved to 5–8.
  - GitHub releases: every accepted milestone gets a GitHub release (`v0.1.9` for milestone 0) with the journey videos and the making-of attached (V1).
- Review decisions (2026-12-07, recorded in [ADR-27](DECISIONS.md) and [DATA-MODEL §4](architecture/DATA-MODEL.md)): a change by the student or a guardian returns a submitted or confirmed plan to a draft and tells the coach (`UJ-15.S30`); a removal after the window is decided by the coach in the coachee's plan, a place over the maximum by the offering's teacher in the participant list, and the school admin sees all requests (`UJ-15.E2`, `UJ-16.S24`); the draw runs by itself at window close, without preview or manual run; the catalog import is one-time; the school theme studio, switching languages or sign-in providers off and the office's handling of other people's calendar links are Phase 4.
- Epoch modules (owner, 2026-12-07; recorded in [ADR-27](DECISIONS.md)): *in the target* is judged on WS completed; accepting a pending enrolment needs no comment, rejecting needs one; the offering's teacher and the school admin may always change the time, room or teachers of a released offering, also with enrolments, and everyone concerned is informed (`UJ-14.S15`, `UJ-14.E12`, `UJ-17.S47`); trial participation is wanted and confirmed as specified in `REQ-CUST-ACAD-021`; the self-reflection is part of the first `epochs` version (`REQ-CUST-ACAD-020`, `MUST`, Phase 2); a one-time import of the existing modules and offerings is wanted (`REQ-CUST-ACAD-022`, `UJ-17.S48`).
- Change notices (owner, 2026-12-07; table *Changes and who is informed* in [PROFILES §3](user-profiles/PROFILES.md)): a roster sync and the office's corrections of master data tell nobody personally (the office reads the sync report, `UJ-17.S13`); a change of the school year or the holidays tells nobody personally (calendar and feeds follow live); when a guardian's link or rights change, only that guardian is told (`UJ-17.S8`); locking or unlocking an account sends that person a neutral email without the reason (`UJ-01.S4`, `UJ-17.S10`); work for staff arrives as a notice besides the to-do list (`UJ-16.S1`); every recorded completion is a notice of its own for the family and the coach, bundled by the daily digest (`UJ-16.S11`).
- Hosting (2026-12-07): the owner's hosting project runs the test instance as containers on the owner's Kubernetes cluster in Switzerland and provides the namespace, DNS name, TLS, secret store and off-site backup mirror ([ADR-25](DECISIONS.md), [OPERATIONS §4](architecture/OPERATIONS-AND-DEPLOYMENT.md)). Internal host names, the registry and secrets stay out of this repository; the public demo domain may be linked (owner, 2026-12-08). When a first image exists, send its tag + digest and the `deploy/k8s/` path to the hosting project.
- Hosting and roll-out (owner, 2026-12-08; questions 3, 4 and 6): the demo and test instance runs on the owner's k3s cluster, rolled out by argocd from the image plus `deploy/k8s`; the school's production runs `deploy/compose.production.yaml` with docker compose on the school's own server ([ADR-20](DECISIONS.md), [ADR-25](DECISIONS.md)). GitHub Actions builds the image and pushes it to the registry named by repository secrets. Standing permission to push `main` after green local gates (AGENTS.md §9).
- Test instance, demo and publication (owner, 2026-12-08; questions 11 and 12): the test instance resets every night like the demo (feedback and tester accounts survive); demo visitors may choose all ten roles; the partner school approved open-sourcing the repository (MIT), which is published once the history holds no forbidden name.
- Testers (2026-12-07): the owner, bound to the school-admin and guardian personas, and one student tester, bound to the OS-student persona. Their email addresses live only in the cluster's secret store (`SCHULKERN_TESTERS`), never in the repository.

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** migration → Go → proto → Angular (four locales) → tagged tests, in one commit. Happy path, then edge cases.
3. **Just in time:** build or port a piece in the slice that first needs it, never earlier.
4. **Gates from the first commit:** `ci/gates.sh` is the same locally and in CI ([AGENTS §10](../AGENTS.md)); `main` stays green.
5. **Built by Claude Code, accepted by users** ([ADR-25](DECISIONS.md)): every milestone ends with a roll-out to the test instance and a check by the owner.
6. **Order by value** ([ADR-24](DECISIONS.md)): epoch modules first, then finance and meals (Phase 3, owner 2026-12-08), then payroll (Phase 4, owner 2026-12-08); phases 3–10 depend only on the core and follow the owner's order (Status).

## Phases

| Phase | Delivers | Journey steps | Requirement focus (`REQ-CUST-…` unless marked `SYS`, `RPC`, `DB`, `SEC`, `QA`, `TECH-OPS`) |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton, sessions, staff MFA, feature registry, design tokens, container image and manifests, backup, CI, test instance, feedback | UJ-01.S3, S6, S8–S10, E2–E7, E9; UJ-12.S1–S4, E1, E2, E5–E7; UJ-13.S4–S7, S9, E3–E6 | `SYS-001`–`008`, `SYS-010`; `RPC-001`–`007`; `DB-003`, `-004`, `-006`, `-009`; `QA-001`–`005`, `-011`; `TECH-OPS-001`–`004`, `-005` (backup-age alert), `-010`; `SEC-003` (TOTP) |
| 1 | Minimal core: people, classes and coaches, roster upload, invitations, notifications, settings (time windows, rooms, subjects), audit trail, password sign-in, then Microsoft and Google, account, personal appearance | UJ-01.S1, S2, S4, S5, S7, S11, S12, E1, E8, E10; UJ-11.S1, S2, S8, S9, S12, S13, S14, S16, S17, E3, E9, E11, E12–E15, E18; UJ-13.S1, E1; UJ-17.S1–S20, S22, S24, S25, S49–S51, S58–S62, E1–E8, E10–E12, E30 | `ACAD-001`; `GOV-001`, `-009`, `-012` (sessions, second factor), `-015`, `-021`, `-023`–`-025`; `COMM-005`, `-010`; `SEC-001`–`005` (`-005`: a student's AHV number), `-008`–`010`; `DB-010`; `QA-008`; `SYS-011`; `RPC-008`, `-012` |
| **2** | **`epochs` feature → first test version** | UJ-01.S13; UJ-02.S2, S3, S5, S7–S12, S15, S16, E3, E4, E6, E7, E9–E13, E15; UJ-11.S10, S11, E10; UJ-13.S2, S3, S8, S10, E2; UJ-14 (all); UJ-15 (all); UJ-16 (all); UJ-17.S23, S26–S32, S34–S42, S45–S48, S52–S57, E13–E19, E21, E23–E29 | `ACAD-006`–`010`, `-012`, `-017`–`-031`; `COMM-009`, `-011` (core part); `SYS-009` |
| 3 | `finance` and `meals`: tuition with split debtors, QR-bills, camt reconciliation, Banana CSV, dunning, credit notes; meal subscriptions, single-day changes, cutoff and *Kulanz*, menu, kitchen view on a paired tablet; billable meals through core `billable_lines` to `finance` or the `BillingSink` CSV | UJ-05 (all except S10, E9); UJ-03.S5, S9, S11, E11; UJ-11.S6, E6 | `FIN-*`; `OPS-003`–`005`, `-013`, `-014`; `GOV-020`; `SYS-005`, `-006` |
| 4 | `payroll` ([ADR-28](DECISIONS.md)): rates per year, pay profiles, monthly run with approval, payslip PDFs, salary payments as `pain.001`, correction runs, withholding tax list, salary certificates, AHV annual list | UJ-18 (all) | `PAY-*`; `SEC-005` (IBAN, AHV number); `SYS-009` |
| 5 | School theme studio; `schedules`; passkeys, account self-service; scheduled roster fetch | UJ-01.E11; UJ-02.S1, S4, S13, S14, E1, E2, E5, E14; UJ-11.S3–S5, S7, S15, S18, E1, E2, E4, E5, E7, E8, E16, E17; UJ-17.S21, S44, E9, E22 | `ACAD-002`–`005`, `-013`; `GOV-012` (recovery), `-013`, `-022` |
| 6 | `health`, `learning`, `absences`, `bus`, `care` (the absence cascade reaches `meals` from Phase 3) | UJ-06.S1, E1, E2, E4, E5, E7; UJ-02.S6, E8; UJ-03 (all except S5, S9, S11, E11); UJ-07.S2, E2, E4; UJ-12.S5, E4 | `GOV-003`, `-004`; `ACAD-014`–`016`; `CUST-OPS-*` (the meal rows from Phase 3; paid care joins the childcare certificate `FIN-016`); `SEC-005`–`007`, `-013`; `TECH-OPS-007` |
| 7 | `safety` | UJ-09 (all) | `SAFE-*`, `RPC-010` |
| 8 | `comm` | UJ-04 (all except E7) | `COMM-*`, `RPC-009` |
| 9 | `admissions`, family changes, withdrawal | UJ-08 (all); UJ-10.S1–S4, E1–E3, E5, E7, E8 | `ADM-001`–`010`; `GOV-010`, `-011` |
| 10 | Privacy rights, retention, `m365` | UJ-06.S2–S5, E6, E8, E9; UJ-10.S5, E4 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 11 | Full import, rollover, pupil lists, incident response, benchmark → **v1.0** | UJ-07.S1, S3–S7, E1, E3, E5–E8; UJ-12.S6, S7, E3 | `ACAD-011`; `ADM-011`; `TECH-OPS-005` (remaining alerts), `-006`, `-008`, `-009`; `QA-009` |

`COULD` items (`COMM-016` / `UJ-04.E7`, `FIN-017` / `UJ-05.S10`, `FIN-018` / `UJ-05.E9`, `GOV-019` / `UJ-10.E6`) are in no phase and built only when the school asks (the room warning `ACAD-017` / `UJ-02.E7`, also `COULD`, is in Phase 2 because the owner asked for it on 2026-12-08); the HTTPS export target (`UJ-17.S43`, `UJ-17.E20`) is in no phase either and is built when the school's administration system is known. Every other step is in exactly one phase. Steps listed under *Phone* in a journey header run a second time at 390 px in the same slice.

```mermaid
flowchart LR
    P0["0 skeleton<br/>K1–K10"] --> P1["1 core<br/>1A · 1B · 1C"] --> P2["2 epochs<br/>2A–2G<br/>first test version"] --> P3["3 finance<br/>and meals"] --> P4["4 payroll"] --> P510["5–10 features<br/>in the owner's order"] --> P11["11 v1.0"]
```

Phases 0–2 hold 313 steps (33 · 72 · 208) in 71 slices. They are planned in full below; phases 3–11 get their slice plan when Phase 2 is accepted (Phase 3, finance and meals, is planned in slices when Phase 2 ends, so its first slice can start right after the Phase 2 roll-out; Phase 4, payroll, is planned in slices when Phase 3 ends).

## 1. How We Build

Rules live in [AGENTS §6 and §10](../AGENTS.md); this is the short form for a slice.

| | |
| :--- | :--- |
| **Slice** | One to six journey steps, built end to end by one agent in one commit whose message names the step IDs. |
| **Tests first** | The agent writes the tagged tests of its steps from the step's *Expected* text, sees them fail, then builds. No test is skipped, retried or loosened to get green. |
| **Done** | Tagged tests green on desktop and, where the journey lists the step under *Phone*, at 390 px; Go tests on a database clone including the deny rows of the authorization matrix; Vitest for new stores and services; all four locales have the new keys; `ci/gates.sh` green; docs in lockstep when the build shows a spec is wrong (AGENTS §8). |
| **The orchestrator checks** | Reruns `ci/gates.sh` on the merged tree; compares every assertion with the step text; runs each new tagged test five times; compares the gallery screenshot with the design board; rejects waits, skips, weakened thresholds, edited migrations and new dependencies. |
| **Race detector** | Every Go test run uses `-race`, and the journey suite runs against a `-race` build of `schulkern-e2e`; a race report fails the gate. Shared state gets a concurrent test (AGENTS §10). |
| **Profiling** | `ci/profile.sh` after every slice: Go CPU, heap and allocation profiles, the slowest SQL with plans, transfer size and a browser trace per new screen. The slice report names the hot spots and fixes; numbers are compared with `ci/profile-baseline.tsv` (K1: binary 11.5 MB, idle RSS 12.6 MB, initial bundle 67.7 KB gzip, start screen 71.0 KB in 4 requests), and a regression needs a fix or a stated reason. |
| **Review** | A fresh agent reviews every slice; a security review closes every milestone; both run once more on the phase diff. |
| **Ownership** | A subagent owns the backend package, proto package, frontend area and spec files named in its slice. Only the orchestrator edits migration numbers, `backend/internal/seed/index`, the authz matrix index, `e2e/steps.tsv`, this plan and the gate configuration. |
| **Gate per milestone** | `e2e/steps.tsv` (step, phase, milestone, slice, kind `playwright` or `go`) is generated in K1 from §7. Steps of finished slices need exactly one tagged test that `passed` in the Playwright report (`core-only`) or `go test -json`; steps of later slices of the current milestone may be `test.fixme` and are listed in the CI output; a tag without a row fails. |
| **Milestone end** | Full suite green, security review done, image built by CI, tag + digest bumped in `deploy/k8s/overlays/test`, Status updated, the owner told what to try (the *Owner can test* line). |

**Test architecture** ([ADR-11](DECISIONS.md), AGENTS §6.8), built in K1 and used by every slice:

1. `backend/cmd/schulkern-e2e`: the release wiring plus a settable clock and a loopback control listener (set or advance the clock, `quiesce` = run due jobs and drain the outbox, stats, shutdown). Never in the image.
2. Per test: a database cloned from a template (keyed by a hash of migrations and seed), its own server process on a free port on `127.0.0.1`, `SCHULKERN_ENV=development`, one Mailpit per working copy; the test build tags every recipient with the database name.
3. Time moves only through the control listener followed by `quiesce`; no waits. TOTP codes are computed from the test clock.
4. "Live" = a second browser context shows the change within 2 s without reload.
5. Sessions come from a real UI login in a setup project and are reused through the template and `storageState`; only the auth slices log in inside the test.
6. Teardown asserts zero connections, streams and subscribers and the goroutine baseline.
7. Playwright projects: `core-only`, `alone-epochs`, later `all`; `phone` reruns the listed steps at 390 × 844.
8. Every Playwright step calls `shot(step, board)`: gallery image, 320 px overflow check and `axe-core`.

## 2. Prerequisites

| Where | What | State |
| :--- | :--- | :--- |
| This machine | Go: `go 1.27.0` + `toolchain go1.27.4` in `backend/go.mod`; the installed 1.26.0 downloads it | automatic |
| This machine | Docker Desktop running; `deploy/compose.yaml` starts PostgreSQL 18.7 and Mailpit 1.34.1 (pinned digests, volume at `/var/lib/postgresql`, raised `max_connections`) and the `dev` toolchain service. Each working copy is its own compose project (own PostgreSQL, Mailpit and `node_modules` volumes, owner 2026-12-08); the Go module and build caches are external volumes shared by all | done in K1 |
| This machine | Only Docker and a POSIX shell (owner rule): Go, Node, buf and Playwright run in pinned toolchain images through `ci/gates.sh`, with `-race` on every Go test run and the journey suite against a `-race` e2e binary; `ci/profile.sh` profiles every slice; `ci/dev.sh <command>` runs one command in the container; `kubectl kustomize`; no `kind` (rehearsal only in CI). Gate run: 3 min 45 s cold, 35 s warm | done in K1 |
| Pins | Angular 22.3.x, `typescript@~6.0`, Vitest 5.1.x, Playwright 1.65.x, `ts-proto` 2.24.x + `@bufbuild/protobuf`, `nggorpc` 2.0.0; `wsgrpc/v2` v2.0.0, pgx v5.13.x, `google.golang.org/grpc`, `google.golang.org/protobuf`; `@bufbuild/buf` with pinned plugins (no `protoc`); Go tools in `tools/go.mod`; Go 1.27.4 and Node 24.22.3 in `ci/toolchain/Dockerfile` (no `.nvmrc`) | done in K1 |
| CI (GitHub Actions) | checks out and runs the same `ci/gates.sh` (no `setup-go`/`setup-node`, no service containers: toolchain image, PostgreSQL and Mailpit come from `deploy/compose.yaml`); tests with `-race`, release build with `CGO_ENABLED=0`; a `kind` job on changes under `deploy/` and nightly | K1 (gates), K8 (image, rehearsal) |
| Needs no owner input | K1–K9 and all of phases 1–2 locally | — |
| Waits for the owner | OAuth registrations (question 2) only for real providers on the test instance (slice 1C.4 tests against local `httptest` providers). Mail on the demo goes through the hosting side's Google SMTP relay (2026-12-08). Pushing, registry and build location are decided (2026-12-08) | asked |

## 3. Repository Layout

| Path | Purpose |
| :--- | :--- |
| `proto/schulkern/{common,events,core,account}/v1/`, `…/epochs/v1/` | Protobuf sources; `buf.yaml`, `buf.gen.yaml` at `proto/` |
| `backend/go.mod`, `backend/cmd/schulkern/` | Release binary: `serve`, `init`, `bootstrap`, `migrate`, `backup`, `restore`, `copy-self`, `demo-seed`, `recover-admin` |
| `backend/cmd/schulkern-e2e/` | Test build with the settable clock and the control listener (build tag `e2e`) |
| `backend/internal/core/{auth,authz,account,people,adapters,settings,notify,audit,override,events,jobs,blob,feature,feedback}/` | Core packages (always on) |
| `backend/internal/domain/epochs/` | The `epochs` feature; imports only core |
| `backend/internal/app/` | Wiring and config loading shared by both binaries (`Quiesce`, `Stats` hooks) |
| `backend/internal/{httpapi,clock,crypto,qr,pdf,testfx,seed,migrate,i18n}/` | Shared libraries; `pdf` arrives in 2E.1 |
| `backend/tools/{skipguard,sqlprofile}/` | Stdlib-only line check for silent skips; SQL statistics for `ci/profile.sh` |
| `backend/internal/gen/` | Generated Go code (committed) |
| `backend/migrations/NNNN_<area>_<name>.sql` | Forward-only migrations; ranges in §4–§6 |
| `backend/web/` | Embedded frontend build (placeholder directory so `go vet` works without a build) |
| `frontend/` | Angular 22 app: `src/app/core/` (shell, auth, rpc, i18n, theme, notifications), `src/app/ui/` (components of [design/README §5](../design/README.md)), `src/app/features/{people,settings,account,epochs}/`, `src/styles/tokens.css`, `src/gen/`, `src/i18n/{de-CH,fr-CH,it-CH,en}/` |
| `e2e/` | Playwright: `fixtures/` (harness client, login, clock, mail, shot, raw RPC client), `journeys/UJ-xx/`, `steps.tsv`, `playwright.config.ts` |
| `ci/` | `gates.sh` (host entry) and `gates-inner.sh`, `dev.sh`, `profile.sh` + `profile-baseline.tsv`, `selftest.sh`, `steps.mjs` (step list and gate), `budgets.json`, `toolchain/Dockerfile`, the single checks (dependency list, import graph, no-`now()`, colour literals, locale parity, log scanner) |
| `deploy/compose.yaml`, `deploy/Dockerfile`, `deploy/k8s/{base,overlays/test,overlays/production}/` | Local services, image, kustomize manifests |
| `tools/go.mod` | Go tools (`govulncheck`, `buf` plugins) |
| `.github/workflows/` | `gates.yml`, `image.yml`, `rehearsal.yml`, `nightly.yml` |
| Root | `.gitattributes` (`* text=auto eol=lf`), `.gitignore`, `.gitleaks.toml`, `.npmrc` (`engine-strict`), `package.json` (workspaces), Prettier config |

## 4. Phase 0: Walking Skeleton (33 Steps, Slices K1–K10)

Common exit of every slice: §1 *Done*. Migration range `0001`–`0019`.

| Slice | Goal | Steps | Backend | Frontend | Seed · extra tests | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **K1** Scaffold, harness, gates, CI | An empty app is built, served, tested and gated end to end | none (smoke: shell at 320 px with `axe-core`; Go clone test; **compile test naming every `wsgrpc/v2` option of AGENTS §5**) | Layout of §3; ports `testfx` (builds the template itself) and `clock` (mutex, `Europe/Zurich`); migration runner with checksums and the no-transaction marker (`0001_infra_base`: `schema_migrations`, `domain_events`, `outbox_cursor`, `background_jobs`, `processed_commands`); `/healthz`, `/readyz`; `schulkern-e2e` with the control listener; config loading with `SCHULKERN_ENV` | Angular shell from the NgGoRPC `demo-app` template, zoneless, `tokens.css` ported from `sk.css`, strict CSP (one global stylesheet), i18n service with four dictionaries, `ui/` button, field, chip, card; **bundle size measured and written into `REQ-TECH-SYS-004`** | `e2e/` harness, `shot()`, CSP watcher, `steps.tsv` generated from §7, `ci/gates.sh`, `gates.yml`; `.gitattributes`, `.gitignore` | — · nothing in parallel |
| **K2** Login chain | A person signs in with an emailed link | `UJ-01.S6`, `E6`, `E7` | `core/auth`: magic link (hashed single-use token, 10 min, 3 per hour), cookies `__Host-session`/`__Host-refresh`, sessions, sharded refresh mutex, in-memory rate limiter; `core/jobs` runner with SMTP mail and the Go mail catalogs; `GET /theme.css` (default theme) and `GET /school.json` (school name for the login page); `0002_auth_sessions` (`school_settings`, `users`, `auth_sessions`, `auth_email_tokens`) | Routes `/login`, `/login/sent`, `/login/confirm`; boards `Login`, `LoginSent` | Seed v1: school *Spiel-Schule*, personas `UP-01`, `UP-03`, `UP-04`, `UP-09` (added in `testfx.fill`, its hash part of `TemplateName`); the mail fixture exists (`e2e/fixtures/mail.ts`, shared Mailpit at `mailpit:1025` / `http://mailpit:8025`): seeded persona addresses must be unique per clone (`mail.address()`); Go tests for token reuse, expiry, anti-enumeration. **From K1:** `0002` creates `btree_gist` and `citext`; the job runner hooks into `App.Quiesce` (which runs due work directly and does not wait), polls with `clock.Wait(ctx, d)` and takes "is it due" from `clock.Clock`; the SMTP sender limits I/O with a context (AGENTS §5, three sources of time); self-hosted Inter subset (≤ 60 KB, no Google Fonts); the login replaces the K1 start card; app classes go into `frontend/src/styles/app.css` (tokens only, no inline styles); specs import `e2e/fixtures`, call `shot(step, board)` and tag `@UJ-xx.Sy` (`@phone` where listed), Go steps carry `// @UJ-xx.Ey` above the test; everything runs through `ci/dev.sh` / `ci/gates.sh` | K1 · — |
| **K3** Transport and identity | The browser talks NgGoRPC with a ticket; forged upgrades are refused | `UJ-01.E2`, `E3`, `E4` (all `go`) | `httpapi` with `wsgrpc/v2` (full option list, `Subprotocols`, `TicketAuthenticator`), PostgreSQL `TicketStore` (`DELETE … RETURNING`), `POST /auth/ws-ticket` with `CrossOriginProtection`, `SessionService.WhoAmI` (roles, features, today, appearance), deny-by-default `core/authz` with roles + the matrix test harness (a new RPC without a row fails); `0003_auth_tickets` | `core/rpc`: `provideNgGoRpcMultiTab`, ticket fetch, `WhoAmI` store; signed-in shell with role menu and account menu | Raw RPC client fixture (**proof that `NgGoRpcClient` runs framework-free in Node; else a small frame client**); leak check in teardown | K2 · — |
| **K4** Live chain with feedback | A change reaches a second browser live | `UJ-13.S9`, `E6`, `S5` (`go`), `E5` (`go`) | `core/events`: outbox relay (single leader, `published_seq` in commit order), `EventService.Subscribe` with 60 s heartbeat and `SnapshotRequired`; `core/blob` (`os.Root`); `core/feedback`: `FeedbackService` (send with one image, own list stream), `GET /feedback/export`, `POST /feedback/{id}/close?ref=`; `0004_infra_feedback` | Lazy feature store decoding the event envelope; *Feedback* button and sheet, *Mein Feedback* list; board `Feedback` | Go tests: 50 concurrent writers skip no `published_seq`; relay backoff while the database is down; short `IdleTimeout` | K3 · K5 (other packages) |
| **K5** Staff MFA | Staff must set up and use a second factor | `UJ-01.S3`, `S8`, `S9`, `S10`, `E5` (`go`), `E9` | `internal/crypto` (AES-GCM, AAD, `key_version`, `SCHULKERN_FIELD_KEYS`), `internal/qr` (ported encoder, SVG output), stdlib TOTP with `last_used_totp_step`, recovery codes, `MFA_SETUP_REQUIRED` state, Argon2id for recovery-code hashes with the semaphore; `0005_auth_totp` | Routes `/login/totp`, `/account/second-factor`; board `Totp` (set-up, prompt, recovery code, error) | TOTP code fixture from the test clock | K3 · K4 |
| **K6** Init and boot checks | A new installation is initialised once and refuses unsafe boots | `UJ-12.E1`, `E7` (both `go`) | `schulkern init` (school name, first admin with an invitation link), `schulkern bootstrap` (roles only, idempotent, versioned), boot checks (field keys, `https` base URL in `production`) | — | Go integration tests on the real binary | K5 · K7 |
| **K7** Feature registry | Features switch on and off without touching each other | `UJ-13.E3` (`go`, CI fixture) | `core/feature`: `SCHULKERN_FEATURES`, registration of services, routes, jobs, in-transaction fact handlers, notice renderers and import kinds; `UNIMPLEMENTED` for disabled packages; `ci/import-graph` check with a fixture package | `WhoAmI.features` drives lazy routes | — | K3 · K5, K6 |
| **K8** Image, manifests, backup | The release image installs, backs up and restores in a cluster | `UJ-12.S1`, `S4`, `E2`, `E5`, `E6` (all `go`; S1, S4 in the rehearsal) | the build ID set at build time with `-ldflags -X` (WhoAmI `build` shows "dev" without it, since K4); `deploy/Dockerfile` (`FROM scratch`, `time/tzdata`, CA bundle, non-root, no `schulkern-e2e`), `deploy/k8s/base` (app, PostgreSQL, ingress, network policy with egress DNS/SMTP/443, bootstrap Job, backup and restore-test CronJobs with the `copy-self` init container), `backup`/`restore`, migration lock and relay leader for two instances, backup-age alert job, log scanner gate | — | `image.yml` (tag + digest in the job summary), `rehearsal.yml` (`kind`: bootstrap, K2 and K4 smoke against the real image, backup, restore) | K6, K7 · — |
| **K9** Upgrade and rollback | Image `N+1` replaces `N` with connected clients, and back | `UJ-12.S2`, `S3` (both `go`, rehearsal) | Migration compatibility check with the previous binary; `UNAVAILABLE` on shutdown; both `Shutdown` calls | Client resumes with `last_seen_pub_seq` after a restart | `N` = this slice's own previous commit until a rolled-out tag exists | K8 · — |
| **K10** Test instance and demo | Testers use a build and their feedback comes back; visitors try the demo without a login | `UJ-13.S4`, `S6` (`go`), `S7` (`go`), `E4`, `S11`, `E7` (`go`), `E8` (`go`) | `SCHULKERN_ENV=test`: `SCHULKERN_TESTERS` bound to personas (plus-addressed), reserved-domain mail suppressed, nightly reset keeping feedback and testers, `schulkern demo-seed`, `/gallery/<sha>/` | *Testversion* chip and *Feedback* button only in `test`; route kept with a feedback item | `deploy/k8s/overlays/test`; `nightly.yml` | K8 · K9 |

**Exit of Phase 0 (milestone 0):** all 33 steps green; rehearsal green; 50-writer and leak checks pass; first roll-out done.
**Owner can test:** sign in on the test instance with the own mailbox, set up the second factor, send feedback with a screenshot and see it listed live in a second window.

**After milestone 0, in parallel to 1A: V1 Journey videos.** A Playwright project `video` records the journey tests at a readable pace, with WebVTT subtitles from the step titles; one video per journey and locale, built by CI; every accepted milestone gets a GitHub release (`v0.1.9` for milestone 0) with the videos and the making-of attached, and the README links them (owner, 2026-12-08). No journey step of its own; it reuses the tagged tests.

## 5. Phase 1: Minimal Core (70 Steps)

Order: what `epochs` needs comes first (1A people, 1B settings), then the remaining sign-in and account work (1C: password first, Microsoft and Google last, owner 2026-12-08). Migration range `0020`–`0049`. Proto: `core.v1`, `account.v1`. Frontend areas: `features/people`, `features/settings`, `features/account`. Every RPC gets its row in the authorization matrix in the slice that adds it.

### Milestone 1A: People, Roster, Invitations, Coaches, Notifications (44 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1A.1** People and dashboard | The office sees and adds people | `UJ-17.S1`, `S2`, `S3`, `S4`, `S7`, `S9` | `core/people`: `households`, `guardians`, `students`, `student_guardians`, `academic_years`, `classes`, `student_enrollments` (grade 1–11, `coach_user_id`), staff as `users` with roles; `MasterDataService` list, search, get, create; `authz` relationship facts (guardian of, coach of, class teacher of); `core/audit` `admin_audit_log` append; `0020_core_people` | `/overview` (`Dashboard`), `/people` (`People`), `/people/:id` (`PersonDetail`), `/people/new` (`PersonEdit`); `ui/` data table with card and compact variants, key/value list, section tabs, empty state | Seed v2: the roster of AUTHORING §6 (classes, coaches, guardians incl. info-only `UP-14`) | K10 · 1B.1 |
| **1A.2** Corrections, guardians, locks | The office corrects data and manages guardian links | `UJ-17.S5`, `S6`, `S8`, `S49`, `S10`, `E1` | `field_overrides` with reason; guardian flags and unlink with `guardian_link_history`; account lock/unlock with the neutral email; `0021_field_overrides` | `PersonDetail`, `PersonEdit` states; effect line component | Go tests: override survives a write from the source | 1A.1 · 1A.4 |
| **1A.3** Rights take effect live | A role change or lock ends open sessions; other roles are denied | `UJ-01.S4`, `S11`, `UJ-17.E6`, `E7` | `CloseConnectionsWhere(…, 1008)`, ticket deletion, `AuthzFactsChanged`; secretary scope | Multi-tab sign-out; denied routes show the no-permission state | Matrix rows for every `MasterDataService` RPC × persona | 1A.2 · 1A.4 |
| **1A.4** Roster sync | The roster comes from two CSV files with a dry run | `UJ-17.S11`, `S12`, `S13`, `E2`, `E3`, `E4` | `core/adapters`: import-kind runner (upload, dry run, apply, `sync_runs`, `sync_issues`), `RosterSource` CSV, match on `external_id`, missing flagged never deleted; `0022_adapters` | `/people/import` (`RosterImport`, three steps); `ui/` steps, file drop | CSV fixtures (valid, header error, missing rows) | 1A.1 · 1A.2, 1A.3 |
| **1A.5** Sync is repeatable and core runs alone | A second sync changes nothing; local corrections survive | `UJ-17.E5`, `UJ-13.S1`, `UJ-13.E1` | Idempotent apply; sync report lists overridden fields | `core-only` navigation (*Übersicht*, *Personen*, *Einstellungen*); board `Home` | Project `core-only` run of all Phase 1 steps starts here | 1A.4 · 1A.6 |
| **1A.6** Invitation accepted | An invited person chooses language and sign-in method | `UJ-01.S1`, `S5`, `E8` | Invitations (hashed token, 7 days, scanner-safe confirm), `preferred_locale` | `/invite/:token` (`Invite`, two steps, expired state) | — | 1A.1 · 1A.4, 1A.5 |
| **1A.7** Invitation waves | The office invites in waves and sees failures | `UJ-17.S14`, `S15`, `S16`, `E11` | Wave preview and send as jobs, `email_delivery_status` (rejected address), resend | `/people/invitations` (`Invitations`) | Mailpit reject rule fixture (**verify Mailpit can reject one recipient; else a local SMTP stub in `e2e/fixtures`**) | 1A.6 · 1A.8 |
| **1A.8** Classes and coaches | The office moves coachees; everyone concerned is told | `UJ-17.S17`, `S18`, `E8` | Coach change command with optional message; `core/notify` (one row per person concerned in the change's transaction, neutral email job); `0023_notifications` | `/people/classes` (`Classes`) with the effect line and message field | Go tests: actor gets no notice; info-only guardian gets none | 1A.1 · 1A.7 |
| **1A.9** Notification list | Everyone sees what changed and who did it | `UJ-11.S17`, `E13`, `E14`, `E15` (`go`), `E18` | `ListNotifications` (server-rendered text through the renderer registry, filtered by `authz` on the subject), `MarkNotificationsRead`, scope `user:<id>` | Bell with count in the shell, `/notifications` (`Notifications`) | Vitest for the notification store | 1A.8 · 1B.1 |
| **1A.10** Contact and statistics data | The office keeps addresses, phone numbers and the statistics data, and exports a class list (the partner school's current practice, database design, 2026-12-08) | `UJ-17.S58`, `S59`, `S60`, `E30`, `S61` | `guardian_phones` (E.164), household address editing (Type S), student statistics fields with `ahv_number_sealed` (EAN-13 check digit, `internal/crypto`), the optional roster columns ([DATA-MODEL](architecture/DATA-MODEL.md), *Roster files*), class list CSV with an audit row; the print block `@media print` of the global stylesheet (`REQ-TECH-RPC-013`); `0024_people_contact_statistics` | `PersonEdit` sections *Adresse und Telefon*, *Angaben für die Statistik*; `PersonDetail`; *Liste exportieren* on `People` (boards extended in the slice) | Go tests: AHV check digit, a transplanted ciphertext fails, the audit row holds no AHV value | 1A.2, 1A.4 · 1A.9 |

**Exit of 1A:** 45 steps green in `core-only`; security review of people and adapters. **Owner can test:** upload the demo roster, correct a name with a reason, invite people in a wave, move a child to another coach and see the notice arrive for the coach and the guardian.

### Milestone 1B: Settings and Audit Trail (9 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1B.1** School settings | The admin sets name, year, holidays, sign-in methods | `UJ-17.S19`, `S20`, `S22` | `core/settings`: `SettingsService` (school name, short name, privacy notice address, school year and holidays, sign-in methods, login grade); `0030_settings` | `/settings` (`SettingsSchool`); text date field `dd.MM.yyyy` | — | 1A.1 · 1A.2–1A.9 |
| **1B.2** Time windows, sites, rooms, subjects | The admin defines the week grid and the lists modules use | `UJ-17.S24`, `S50`, `S51`, `S62`, `E10` | `time_windows` (weekday, position, start, end, kind `MODULE`/`FIXED`, label), `sites` (`classes.site_id`, `rooms.site_id`, the *Standort* filter of the people and class lists), `rooms`, `subjects` (name, three-letter prefix); `SaveTimeWindows`; `0031_time_windows_rooms_subjects` | `/settings/time-windows` (`TimeWindows`), lists in `SettingsSchool`; `ui/` week grid (preview variant) | Seed v3: the windows of AUTHORING §6 with the fixed *Coaching* block, rooms, subjects | 1B.1 · 1B.3 |
| **1B.3** Audit trail | The admin and the DPO read what was changed | `UJ-17.S25`, `E12` | Audit trail query (filters, paging); DPO read-only role; app role has `INSERT` only on `admin_audit_log` (Go test) | `/audit` (`AuditTrail`) | — | 1A.2 · 1B.2 |

**Exit of 1B:** 55 of 72 steps green. **Owner can test:** set the school year and holidays, build the week grid with a fixed coaching block, add rooms and subjects, read the audit trail.

### Milestone 1C: Sign-In Methods, Account, Appearance (17 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Seed · extra tests | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1C.1** Password | People sign in with a password next to the sign-in link | `UJ-11.S14`, `E3` (`go`), `E11` | `core/auth/passwords` ported (Argon2id `m=19456 KiB, t=2, p=1`, `MigrateOnLogin`, process-wide semaphore `cap 4`), `SetPassword` (minimum 12), password sign-in with progressive lockout per account (never per IP), email on a new method; *Passwort* on the invitation's method step; `0040_auth_password` | *Mit Passwort anmelden* on `Login`, *Passwort* in `Account` and `Invite` | Go tests: lockout through the clock, the semaphore under 20 concurrent logins | K5, 1A.6 · 1C.2 |
| **1C.2** Languages and appearance | The app follows the person's language and appearance on every device | `UJ-01.S12`, `UJ-11.S8`, `S13`, `E9` | `SetAppearance` (`users.appearance`: scheme, contrast, text size), `preferred_locale` | `/account/appearance` (`Appearance`); `data-scheme`, `data-contrast`, `data-text` on the root; language switch; locale parity gate | Vitest for the appearance service | K3 · 1C.1, 1C.3 |
| **1C.3** Account security | People manage devices and the second factor; a locked-out admin recovers | `UJ-11.S1`, `S9`, `S12`, `S2`, `E12`, `S16` (`go`) | Session list and remote sign-out, sign out everywhere, optional TOTP for guardians, step-up (second factor ≤ 10 min) with retry on the same `idempotency_key`, `schulkern recover-admin` | `/account` (`Account`), step-up prompt (`Totp`) | Go tests for step-up expiry through the clock | K5, 1A.3 · 1C.2, 1C.4 |
| **1C.4** Google and Microsoft | Invited people sign in with a school or Google account | `UJ-01.S2`, `S7`, `E1`, `E10` | OAuth with server-side PKCE and state in PostgreSQL, stdlib ID-token verification (JWKS), tenant check, `auth_oauth_links`; `0041_auth_oauth` | Provider buttons on `Login` and `Invite` | Local `httptest` OIDC providers in the harness (two tenants) | 1C.1 · 1C.2, 1C.3 |

**Exit of Phase 1 (milestone 1C):** all 72 steps green in `core-only`; authorization matrix covers every core RPC; phase review done. **Owner can test:** sign in with a password, then with Google or the school account (once registered), switch language and dark mode, sign out another device.

## 6. Phase 2: Epoch Modules (206 Steps)

Runs with core + `epochs` only (project `alone-epochs`). Migration range `0100`–`0149`. Proto: `epochs.v1`. Backend: `internal/domain/epochs/{catalog,plan,enrol,draw,decide,selfmodule,completion,report,ical,export,importer}`; frontend: `features/epochs/{teacher,student,coach,office}`. Seed v4 (added in 2A.1 and extended per slice): epochs 1–5 of 2026/27, the fixture table of `UJ-02` (Nora's plan with WS per offering), modules `WER-001`…, the offerings of the boards.

### Milestone 2A: Epochs, Modules, Offerings (51 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2A.1** Epochs and bands | The admin creates the epochs of the year and the workload bands | `UJ-17.S28`, `S29`, `E14`, `E15`, `S23`, `E26` | `epochs` (dates, enrolment window, closing week, `draw_seed`), state from the dates, `SaveEpoch` with `EPOCHS_OVERLAP`; workload bands setting; `0100_epochs` | `/modules/epochs` (`Epochs`), bands in `SettingsSchool` | — | 1B.2 · 2A.2 |
| **2A.2** Create and list modules | A teacher creates a module in one short form | `UJ-14.S1`, `S2`, `S14`, `S19`, `E1`, `E6` | `modules` (generated code: subject prefix + number; title, subject, kind, weekly hours, overview), `ListMyModules`, `CreateModule`, `UpdateModule`, all-modules list; `0101_modules` | `/modules` (`Modules`: mine, all), `/modules/new`, `/modules/:id` (`ModuleEdit` create and edit states) | Matrix rows: teacher own, admin all | 1B.2 · 2A.1 |
| **2A.3** Module rules | Rules are saved and explained, never blocking | `UJ-14.S3`, `S4`, `S5`, `E8`, `UJ-02.E3` | `module_rules` (`GRADE_RANGE`, `PREREQUISITE`, `AGREEMENT`), `SetModuleRules`, cycle check (hard stop), code stays on subject change | Rule editor in `ModuleEdit` with the school's grade labels | Go test for prerequisite cycles | 2A.2 · 2A.4 |
| **2A.4** Offer and release | A module is offered for an epoch and released live | `UJ-14.S6`, `S7`, `S15`, `S18`, `E5`, `E7` (`go`) | `module_offerings` (`DRAFT → RELEASED`), `CreateOffering`, `UpdateOffering`, `ReleaseOffering`; drafts are `NOT_FOUND` for families; events for released offerings; `0102_offerings` | `/modules/:id/offer` (`OfferingEdit`: week grid pick variant, draft, released card) | — | 2A.1, 2A.2 · 2A.3 |
| **2A.5** Offering variants | Two windows, no fixed time, groups, second teacher, places, topic | `UJ-14.S8`, `S9`, `S11`, `S12`, `S21`, `E9` | Two consecutive windows, none, group label, teachers list, `workload_ws`, min/max, `topic`, `pass_percent` | `OfferingEdit` further fields; one block per offering in `Modules` | — | 2A.4 · 2A.6 |
| **2A.6** Copy, cancel, texts, ownership | Offerings are copied and cancelled; the text blocks; others cannot edit | `UJ-14.S10`, `S16`, `S20`, `E2`, `E3`, `E10` | `CopyOffering` (no topic), `CancelOffering` without enrolments, `TEACHER_BUSY` warning with reason, completion criteria, learning goals (≤ 15), additional information | *Mehr zum Modul* in `ModuleEdit`; cancel in `OfferingEdit` | — | 2A.4 · 2A.5 |
| **2A.7** Office catalog | The office sees all offerings and authors for teachers | `UJ-17.S30`, `S31`, `S34`, `E16`, `UJ-14.S17`, `UJ-17.E25` | `CopyEpochOfferings`, catalog list, offering detail, admin authoring for a chosen teacher; secretary read-only | `/modules/catalog` (`Catalog`), `/modules/offerings/:id` (`OfferingDetail`), office state of the two forms | — | 2A.5 · 2A.8 |
| **2A.8** Personal offerings, things in use, booked rooms | Personal offerings stay private; lists in use cannot vanish; a booked room warns | `UJ-14.S13`, `E11`, `UJ-17.S27`, `E13`, `E28`, `UJ-02.E7` | `personal_for_student_id` visibility in `authz`; `TIME_WINDOW_IN_USE` warning; rooms and subjects in use are kept; room double-booking warning on release (reason, badge, audit row; a draft always saves; never a block) | Person picker in `OfferingEdit`; `TimeWindows` in-use state; room warning in `OfferingEdit` | — | 2A.6 · 2A.7 |
| **2A.9** Delete and archive modules | A never-offered module is deleted; an offered one is archived | `UJ-14.S23`, `E14` | `DeleteModule` (only while no offering was ever released; its drafts and the prerequisite rules naming it go with it; the code is not reused; else `FAILED_PRECONDITION`), `ArchiveModule`, `RestoreModule` (`modules.archived_at`; new and copied offerings refused); migration number from the orchestrator | *Modul löschen*, *Archivieren*, *Wiederherstellen* in `ModuleEdit`; filter *Archiviert* in `Modules` | Matrix rows: teacher own, admin all, other teacher denied | 2A.6 · 2A.7, 2A.8 |
| **2A.10** Week programme | A teacher describes an offering week by week; students read it | `UJ-14.S24`, `E16` | `offering_weeks` (one row per school week, five texts ≤ 200), `SaveWeekProgramme` in every state without a notice, copied by position in `CopyOffering` (dropped weeks named); migration number from the orchestrator | *Wochenprogramm* in `OfferingEdit` and on `OfferingInfo` (*Diese Woche*); both boards get the section first | Matrix rows: offering's teachers, admin; other teacher denied | 2A.6 · 2A.9 |

**Exit of 2A:** security review of authoring. **Owner can test:** as admin create the epochs; as a teacher create a module, add a rule, offer it for an epoch, release it, copy it into the next epoch; as admin see the catalog.

### Milestone 2B: Plan and Enrol (44 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2B.1** Week planner | A student picks one offering per time window | `UJ-15.S1`, `S2`, `S3`, `S4`, `S13`, `S24` | `epoch_plans` (`DRAFT`, band copied), `enrolments`, `GetPlan`, `Enrol` with `replace_enrolment_id`, `Withdraw` inside the window, WS meter rule (waiting enrolments not counted); `0110_plans_enrolments` | `/plan` (`Planner`: radio group per window with *Frei lassen*, day tabs under 900 px, pre-window state, workload band) | Vitest for the plan store | 2A.5 · 2B.2 (after the migration) |
| **2B.2** Search list | A student finds modules by search and filters | `UJ-15.S5`, `S6`, `S7`, `S8`, `S26`, `E8` | `SearchOfferings` (plain filtered query, all matches) | `/plan/search` (`Browse`: filter chips, count line, state kept in the address and on return) | — | 2B.1 · 2B.3 |
| **2B.3** Offering page, remove, undo | A student reads a module and enrols or removes with undo | `UJ-15.S9`, `S11`, `S25`, `S22`, `UJ-13.S2`, `UJ-01.S13` | Offering page data (four blocks, topic, rules evaluated for the caller), undo of a removal, start pages with `epochs` | `/plan/offerings/:id` (`OfferingInfo`), undo toast | — | 2B.1 · 2B.2 |
| **2B.4** Warnings wait for a decision | An enrolment with a warning is saved and waits | `UJ-15.S12`, `E1`, `E14`, `E3`, `UJ-02.E4`, `E6` | Warnings `RULE_GRADE`, `RULE_PREREQUISITE`, `RULE_AGREEMENT`, `CLASH`, `WINDOW_CLOSED` → `PENDING` with `student_note`; a window with two enrolments; withdraw a pending one | *Trotzdem einschreiben* sheet with warning and note; *Wartet auf Entscheid* chips | Go table test over all warning combinations | 2B.3 · 2B.5 |
| **2B.5** Places and the draw | Limited offerings are requested and drawn at window close | `UJ-15.S10`, `E4`, `UJ-02.S9`, `S15`, `S16`, `E11` (`go`) | `REQUESTED` with `alternative_offering_id`, draw job at window close per limited offering (`sha256(seed ‖ offering_id ‖ student_id)`), `draw_runs`, `WAITLISTED`, moves to alternatives, notices; `0111_draw` | *Platz anfragen* with alternative in `OfferingInfo`; result chips | Determinism test on three clones; clock-driven window close | 2B.4 · 2B.7 |
| **2B.6** Overview, waitlist, over the maximum | The office sees the enrolment state and helps where places are short | `UJ-17.S32`, `E17`, `S38`, `S39`, `S41` | `EnrolmentAdminService`: overview, `AddToWaitlist`, enrol over the maximum (`CAPACITY`), promotion when a place frees (`cancel_reason PROMOTED`) | `/modules/enrolments` (`Enrolments`), actions in `OfferingDetail` | — | 2B.5 · 2B.7 |
| **2B.7** Submit; guardians; privacy | A plan is submitted and changed; guardians act for children without a login | `UJ-02.S2`, `UJ-15.S14`, `S15`, `S30`, `E5`, `E7` (`go`) | `SubmitPlan`; a change returns a submitted or confirmed plan to `DRAFT` and tells the coach; guardian acting for a child without a login; read-only for others | `Planner` submitted state, child switcher, read-only state | Matrix rows: student, guardian (custody, info-only), stranger | 2B.4 · 2B.5, 2B.6 |
| **2B.8** Trial participation | A student takes part on trial and can turn it into an enrolment | `UJ-15.S28`, `S29`, `E13` | `enrolments.trial`, warning `TRIAL`, no WS, no draw, convert | *Schnuppern* action and marks in `OfferingInfo`, `Planner`, `Browse` | — | 2B.5 · 2B.6 |

**Exit of 2B:** **Owner can test (with the student tester):** plan a week on the phone, search and enrol, enrol in spite of a rule, request a limited place with an alternative, see the draw result after the window closes on the demo clock.

### Milestone 2C: Coach and Teacher Decide (27 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2C.1** Coachees' plans | The coach confirms, returns and tunes plans | `UJ-16.S2`, `S3`, `S4`, `E4`, `E10`, `UJ-02.S10` | `CoachService`: list, `ConfirmPlan` (`WORKLOAD_LOW` with reason), `ReturnPlan` (`coach_note`), target band | `/coachees` (`CoachPlans`: list, detail view with pinned *Plan bestätigen*) | — | 2B.7 · 2C.2 |
| **2C.2** Decide pending enrolments | The teacher or coach accepts or rejects, live | `UJ-16.S1`, `S7`, `S8`, `E1` (`go`), `E2`, `E3` | `DecideEnrolment` (comment required on reject; full offering → `WAITLISTED`), to-do counts | `/start` for teachers (`TeacherWeek`), decision card in `CoachPlans`, `TeacherModule` | Matrix: only the offering's teacher, the coach, the office | 2B.4 · 2C.1 |
| **2C.3** On behalf | Staff enrol for a student, marked and audited | `UJ-16.S5`, `S6`, `S25`, `UJ-17.S35`, `S36`, `E27` | `Enrol` on behalf (`entered_by`), decider's own entry accepted in the same call, secretary's stays `PENDING` | Acting-for state of `Planner`; office decision in `OfferingDetail` | — | 2C.2 · 2C.4 |
| **2C.4** My week | Families see the confirmed timetable | `UJ-15.S16`, `S17`, `E6`, `UJ-17.S54` | Week projection (states, fixed blocks), live rights change for info-only | `/start` for students and guardians (`MyWeek`: *Als Nächstes*, day list on phones, tabs *Woche · Abschlüsse · Auswertung*) | — | 2C.1 · 2C.3, 2C.5 |
| **2C.5** Who is missing | The office and coaches see who has no confirmed plan; reminders go out | `UJ-02.S5`, `UJ-17.S26`, `S52`, `S53`, `UJ-16.E8` (`go`) | `SendPlanReminder` (draft or no plan → family; submitted → coach), dashboard figures, person page with `epochs`, plans follow a coach change | `Dashboard` enrolment state, `PersonDetail` with band and plan link | — | 2C.1 · 2C.4 |

**Exit of 2C:** security review of decisions and on-behalf actions. **Owner can test:** as coach accept and reject pending enrolments with the child, send a plan back with a note, confirm it; as guardian see *Meine Woche* of the child.

### Milestone 2D: Self Modules, Changes, Cancellations, Requests (20 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2D.1** Self modules | A student proposes a self module; the coach decides | `UJ-02.S3`, `UJ-15.S21`, `S23`, `E10`, `UJ-16.E5` | `self_modules` (`PROPOSED → REVISION_REQUESTED → APPROVED`, `decision_comment`), counts WS, occupies its window; `0120_self_modules` | `/plan/self-module` (`SelfModule`), `/coachees/self-modules/:id` (`SelfModuleReview`) | — | 2C.1 · 2D.2–2D.4 |
| **2D.2** Change a released offering | A teacher or the admin changes an offering with enrolments; all are told | `UJ-14.E12`, `E13`, `UJ-17.S47`, `S55` | `UpdateOffering` in any state with notices (old → new, message), clash warnings in plans, maximum below confirmed (`CAPACITY` with reason), window change of an epoch | Effect line in `OfferingEdit`, `Epochs`; clash state in `Planner`, `CoachPlans` | Go test: three groups notified once each | 2C.2 · 2D.1, 2D.3 |
| **2D.3** Cancel and move | Offerings are cancelled and students moved, with notices | `UJ-14.E4`, `UJ-17.S40`, `E18`, `S37` | `CancelOffering` with enrolments (`OFFERING_CANCELLED`, `EPOCH_STARTED` warning), `MoveEnrolment` (`MOVED`) | Cancel and move panels in `OfferingDetail`, `Enrolments` | — | 2B.6 · 2D.2 |
| **2D.4** Requests to the rule owner | Removal after the window and places over the maximum are decided by their owner | `UJ-15.E2`, `UJ-16.S24`, `UJ-17.S45`, `S46`, `E21` | `core/override`: `override_requests`, replay with `override_reason`; owners: coach (removal), offering's teacher (capacity), admin (all); `0121_override_requests` | *Anfragen* panels in `CoachPlans`, `TeacherModule`; `/requests` (`Requests`) | Matrix rows for `OverrideService` | 2C.2 · 2D.1 |
| **2D.5** Several students at once | The school admin enrols several students in one offering in one step | `UJ-17.S57`, `E29` | `EnrolStudents` (one transaction: per-student warnings, enrolled students skipped, one `override_reason` for the run, accepted on behalf, one audit row per enrolment, one notice per teacher per run) | Add panel with a multi-select person picker in `OfferingDetail` | Matrix rows: school admin only | 2C.3, 2D.4 · 2D.2 |

**Exit of 2D:** **Owner can test:** move a released module to another time and see who is told; cancel an under-filled offering; ask for a removal after the window as a student and decide it as coach.

### Milestone 2E: Lists, Calendar, Notification Choice, Import, Printouts (20 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2E.1** Participant lists and exports | Lists as CSV and A4 PDF; the enrolments export with its history | `UJ-16.S9`, `S10`, `UJ-17.S42`, `E19`, `UJ-13.S3` | `internal/pdf` (first use: A4 table, Helvetica), `ExportSink` CSV with history, `MISSING_EXTERNAL_ID` warning, `trial` column | Participants tab in `TeacherModule`; `/exports` (`Exports`) | PDF golden-file test | 2C.2 · 2E.2–2E.4 |
| **2E.2** Calendar | Week plans as `.ics` file and subscription | `UJ-15.S18`, `S19`, `E9` (`go`), `UJ-16.S14`, `UJ-11.S11` | Own iCal writer, `ical_feeds` (hashed token, renew), `GET /ical/v1/{file}`, per student, family and teacher; only confirmed enrolments; `0130_ical` | *Kalender exportieren* in `MyWeek`, `TeacherWeek`, `Account` | iCal validity test | 2C.4 · 2E.1 |
| **2E.3** Notification choice; feature off | People choose how they are told; a disabled feature answers `UNIMPLEMENTED` | `UJ-11.S10`, `E10`, `UJ-13.S10`, `UJ-13.E2` (`go`) | `notification_preferences` per topic (immediately, daily, off), daily digest job; `0131_notification_prefs` | Notification section of `Account` | Clock-driven digest test | 1A.9 · 2E.1 |
| **2E.4** Catalog import | The existing modules and offerings come in once from CSV | `UJ-17.S48`, `E23`, `E24` | Import kind `catalog` on the adapter runner (`modules.csv`, `offerings.csv`, existing `external_id` skipped and listed, offerings as `DRAFT`) | `/modules/import` (`ModuleImport`) | CSV fixtures | 2A.7 · 2E.1 |
| **2E.5** Printouts | The control sheet of an offering, a student's week plan, the coach's week overview and the module catalogue as A4 PDF | `UJ-16.S26`, `UJ-15.S31`, `UJ-16.S29`, `UJ-15.S34`, `UJ-16.E13` (`go`) | Four layouts on `internal/pdf`: control sheet (four weeks per page, names repeated), week plan (week grid, totals, completion status), coach overview (summary page, then one week plan per coachee), catalogue (by subject, with goals and places) | *Kontrollblatt als PDF* in `TeacherModule` and `Exports`; *Wochenplan als PDF* in `MyWeek` and `CoachPlans`; *Wochenübersicht als PDF* in `CoachPlans`; *Katalog als PDF* in `Browse` | PDF golden files (PNG check of every column) | 2E.1, 2C.4 · 2E.2–2E.4 |

**Exit of 2E:** **Owner can test:** print a participant list, subscribe to the family calendar on the phone, choose a daily summary, import a sample catalog.

### Milestone 2F: Completions, Self-Reflection, Weekly Reflection, Time Log, Individual Goals (23 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2F.1** Record completions | The teacher records who completed a module | `UJ-02.S7`, `E9`, `UJ-16.S11`, `S12`, `E6`, `E7` | `module_completions`, `RecordCompletions` (`CLOSING_WEEK_PASSED` with reason), notices per completion; `0140_completions` | *Abschluss* tab in `TeacherModule` (compact rows, pinned save bar with effect line) | — | 2C.2 · 2F.3 |
| **2F.2** Completion sheet | Assessment, second attempt, goal ratings; self modules | `UJ-16.S21`, `S22`, `S23`, `S13`, `E11`, `E12` | `assessed_on`, `required_percent`, `retake_on`, `retake_percent`, `goal_ratings` (goal text copied), coach records self modules, `GetCompletionSheet` | *Abschlussblatt* in `TeacherModule`, completion block in `SelfModuleReview` | — | 2F.1 · 2F.3 |
| **2F.3** Completions and self-reflection for the student | The student sees completions and reflects before and after the assessment | `UJ-15.S20`, `S27`, `E12`, `E15`, `E16` (`go`) | `self_reflections` (one payload per enrolment), `SaveSelfReflection`, `GetSelfReflection`, read-only once the completion is recorded; `0141_self_reflections` | `/start/completions` (`Completions`), `/start/reflection/:enrolment` (`SelfReflection`, autosave) | Matrix: student, guardian with `academic_view`, coach, offering's teachers | 2F.1 (2F.2 for the teacher's side-by-side view) · 2F.2 |
| **2F.4** Weekly and epoch reflection; time log | The student reflects per week and per epoch and logs time for a self module | `UJ-15.S32`, `UJ-15.E17` (`go`), `UJ-15.S33`, `UJ-15.E18` | `plan_reflections` (per week, `NULL` week = epoch), `self_module_time_entries`, save and get RPCs, read-only after the epoch or the completion; migration number from the orchestrator (`0142_…`) | *Wochen* and *Epoche* in `SelfReflection` (autosave), time log in `SelfModule` and `SelfModuleReview`, week count in `CoachPlans` | Matrix: student, guardian with `academic_view`, coach, admin; other teachers denied | 2F.3, 2D.1 · 2F.2 |
| **2F.5** Individual learning goals | A teacher adapts the learning goals for one participant | `UJ-16.S28`, `UJ-16.E15` (`go`) | `enrolments.individual_goals`, `SetIndividualGoals` (until the completion is recorded, else `FAILED_PRECONDITION`), self-ratings of changed goals dropped, `goal_ratings` copied from them, notices to family and coach; migration number from the orchestrator | *Individuelle Lernziele* on the sheet in `TeacherModule`, mark *individuell* in `SelfReflection`; the `TeacherModule` board gets the editor first | Matrix rows: offering's teachers, admin; other teacher, coach, family denied | 2F.2, 2F.3 · 2F.4 |

**Exit of 2F:** security review of completions. **Owner can test:** as teacher fill a completion sheet with a second attempt; as student rate the learning goals and see the completion appear live.

### Milestone 2G: Reports, School Statistics and Real-Size Seed (21 Steps)

| Slice | Goal | Steps | Backend | Frontend (boards) | Extra | Needs · parallel |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **2G.1** Epoch report on screen | Students and guardians see the epoch report | `UJ-02.S8`, `E10` (`go`), `E12`, `E13`, `E15`, `UJ-15.E11` | `ReportService` epoch report computed on request (in target on WS completed, withdrawn and trial rows, provisional state) | `/start/report` (`Reports`: epoch view; value bar, stat tile, legend) | Go tests for every sum of the `UJ-02` fixture | 2F.2 · 2G.3 |
| **2G.2** Year report and PDFs | The year report and both PDFs | `UJ-02.S11`, `S12` | Year report; PDF of epoch and year report (A4, boards `ReportPdf`, `ReportYearPdf`) | Year view in `Reports`, *Als PDF exportieren* | PDF golden files | 2G.1, 2E.1 · 2G.3 |
| **2G.3** Coach statistics | The coach sees the group and writes remarks | `UJ-16.S15`, `S16`, `S19`, `S20`, `E9` | Coach statistics per epoch and year, `coach_remark` (≤ 500), admin opens any coach | `/coachees/reports` (`CoachReports`) | — | 2G.1 · 2G.2 |
| **2G.4** Coach PDFs | Group overview and all reports in one file | `UJ-16.S17`, `S18` | Group overview PDF, merged reports PDF | Export actions in `CoachReports` | PDF golden files | 2G.2, 2G.3 · 2G.5 |
| **2G.5** Real-size seed | The demo school has the size of a real one | `UJ-13.S8` | `demo-seed` with about 50 pupils, 60–80 offerings per epoch, 12–14 enrolments per pupil, written through the domain services | Planner and search checked at that size (`UJ-13.S8`) | — | 2B.2 · 2G.4 |
| **2G.6** School statistics, a teacher's year list, modules that do not count | The admin sees the whole school per student and per subject; a teacher lists the own students of the year; a module marked *zählt nicht* leaves every sum | `UJ-17.S56`, `UJ-16.S27`, `UJ-16.E14` (`go`), `UJ-14.S22`, `UJ-14.E15` | School statistics per epoch or year (grade filter, per student and per subject, no trials or study time), PDF; a teacher's students of the year with CSV; `modules.excluded_from_evaluation` set by `UpdateModule` and left out of the plan meter, the reports and both statistics like study time | School scope and *Pro Fach* in `CoachReports`; year list in `Modules`; *Zählt nicht in der Auswertung* in `ModuleEdit`, chip *Zählt nicht* in `Planner`, `OfferingInfo`, `Reports` | PDF golden files; Go tests for the subject sums of the `UJ-02` fixture | 2G.3, 2G.4 · 2G.5 |

**Exit of Phase 2:** all 208 steps green in `alone-epochs`, the Phase 1 steps still green in `core-only`; phase code review and security review done and recorded in Status; roll-out. **Owner can test:** a full epoch cycle on the test instance (teacher creates and releases, student plans and enrols, coach decides and confirms, draw, timetable, completion, self-reflection, epoch report as PDF). The owner accepts the build and approves the production tag bump; the school imports its real roster.

## 7. Step → Slice Table (Source of `e2e/steps.tsv`)

Kind is `playwright` unless listed here as `go`: `UJ-01.E2`–`E5`; `UJ-02.E10`, `E11`; `UJ-11.S16`, `E3`, `E15`; all of `UJ-12`; `UJ-13.S5`, `S6`, `S7`, `E2`, `E3`, `E5`, `E7`, `E8`; `UJ-14.E7`; `UJ-15.E7`, `E9`, `E16`, `E17`; `UJ-16.E1`, `E8`, `E13`, `E14`, `E15`.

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
| K10 | UJ-13.S4, UJ-13.S6, UJ-13.S7, UJ-13.E4, UJ-13.S11, UJ-13.E7, UJ-13.E8 |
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
| 2A.1 | UJ-17.S28, UJ-17.S29, UJ-17.E14, UJ-17.E15, UJ-17.S23, UJ-17.E26 |
| 2A.2 | UJ-14.S1, UJ-14.S2, UJ-14.S14, UJ-14.S19, UJ-14.E1, UJ-14.E6 |
| 2A.3 | UJ-14.S3, UJ-14.S4, UJ-14.S5, UJ-14.E8, UJ-02.E3 |
| 2A.4 | UJ-14.S6, UJ-14.S7, UJ-14.S15, UJ-14.S18, UJ-14.E5, UJ-14.E7 |
| 2A.5 | UJ-14.S8, UJ-14.S9, UJ-14.S11, UJ-14.S12, UJ-14.S21, UJ-14.E9 |
| 2A.6 | UJ-14.S10, UJ-14.S16, UJ-14.S20, UJ-14.E2, UJ-14.E3, UJ-14.E10 |
| 2A.7 | UJ-17.S30, UJ-17.S31, UJ-17.S34, UJ-17.E16, UJ-14.S17, UJ-17.E25 |
| 2A.8 | UJ-14.S13, UJ-14.E11, UJ-17.S27, UJ-17.E13, UJ-17.E28, UJ-02.E7 |
| 2A.9 | UJ-14.S23, UJ-14.E14 |
| 2A.10 | UJ-14.S24, UJ-14.E16 |
| 2B.1 | UJ-15.S1, UJ-15.S2, UJ-15.S3, UJ-15.S4, UJ-15.S13, UJ-15.S24 |
| 2B.2 | UJ-15.S5, UJ-15.S6, UJ-15.S7, UJ-15.S8, UJ-15.S26, UJ-15.E8 |
| 2B.3 | UJ-15.S9, UJ-15.S11, UJ-15.S25, UJ-15.S22, UJ-13.S2, UJ-01.S13 |
| 2B.4 | UJ-15.S12, UJ-15.E1, UJ-15.E14, UJ-15.E3, UJ-02.E4, UJ-02.E6 |
| 2B.5 | UJ-15.S10, UJ-15.E4, UJ-02.S9, UJ-02.S15, UJ-02.S16, UJ-02.E11 |
| 2B.6 | UJ-17.S32, UJ-17.E17, UJ-17.S38, UJ-17.S39, UJ-17.S41 |
| 2B.7 | UJ-02.S2, UJ-15.S14, UJ-15.S15, UJ-15.S30, UJ-15.E5, UJ-15.E7 |
| 2B.8 | UJ-15.S28, UJ-15.S29, UJ-15.E13 |
| 2C.1 | UJ-16.S2, UJ-16.S3, UJ-16.S4, UJ-16.E4, UJ-16.E10, UJ-02.S10 |
| 2C.2 | UJ-16.S1, UJ-16.S7, UJ-16.S8, UJ-16.E1, UJ-16.E2, UJ-16.E3 |
| 2C.3 | UJ-16.S5, UJ-16.S6, UJ-16.S25, UJ-17.S35, UJ-17.S36, UJ-17.E27 |
| 2C.4 | UJ-15.S16, UJ-15.S17, UJ-15.E6, UJ-17.S54 |
| 2C.5 | UJ-02.S5, UJ-17.S26, UJ-17.S52, UJ-17.S53, UJ-16.E8 |
| 2D.1 | UJ-02.S3, UJ-15.S21, UJ-15.S23, UJ-15.E10, UJ-16.E5 |
| 2D.2 | UJ-14.E12, UJ-14.E13, UJ-17.S47, UJ-17.S55 |
| 2D.3 | UJ-14.E4, UJ-17.S40, UJ-17.E18, UJ-17.S37 |
| 2D.4 | UJ-15.E2, UJ-16.S24, UJ-17.S45, UJ-17.S46, UJ-17.E21 |
| 2D.5 | UJ-17.S57, UJ-17.E29 |
| 2E.1 | UJ-16.S9, UJ-16.S10, UJ-17.S42, UJ-17.E19, UJ-13.S3 |
| 2E.2 | UJ-15.S18, UJ-15.S19, UJ-15.E9, UJ-16.S14, UJ-11.S11 |
| 2E.3 | UJ-11.S10, UJ-11.E10, UJ-13.S10, UJ-13.E2 |
| 2E.4 | UJ-17.S48, UJ-17.E23, UJ-17.E24 |
| 2E.5 | UJ-16.S26, UJ-15.S31, UJ-16.S29, UJ-15.S34, UJ-16.E13 |
| 2F.1 | UJ-02.S7, UJ-02.E9, UJ-16.S11, UJ-16.S12, UJ-16.E6, UJ-16.E7 |
| 2F.2 | UJ-16.S21, UJ-16.S22, UJ-16.S23, UJ-16.S13, UJ-16.E11, UJ-16.E12 |
| 2F.3 | UJ-15.S20, UJ-15.S27, UJ-15.E12, UJ-15.E15, UJ-15.E16 |
| 2F.4 | UJ-15.S32, UJ-15.E17, UJ-15.S33, UJ-15.E18 |
| 2F.5 | UJ-16.S28, UJ-16.E15 |
| 2G.1 | UJ-02.S8, UJ-02.E10, UJ-02.E12, UJ-02.E13, UJ-02.E15, UJ-15.E11 |
| 2G.2 | UJ-02.S11, UJ-02.S12 |
| 2G.3 | UJ-16.S15, UJ-16.S16, UJ-16.S19, UJ-16.S20, UJ-16.E9 |
| 2G.4 | UJ-16.S17, UJ-16.S18 |
| 2G.5 | UJ-13.S8 |
| 2G.6 | UJ-17.S56, UJ-16.S27, UJ-16.E14, UJ-14.S22, UJ-14.E15 |

Self-check (run after every change to this table or to the phase rows; must print nothing): the step IDs of this table equal the non-`COULD` steps of phases 0–2 in the *Phases* table, each exactly once.

## 8. Risks and Their Slice-Level Mitigation

| Risk | Mitigation | Where |
| :--- | :--- | :--- |
| NgGoRPC v2 (released 2026-12-06) differs from the option names in AGENTS §5 | A compile test references every named option and method before anything is built on it | K1 |
| The raw RPC client for denial steps does not run outside Angular | Resolved in K3: `NgGoRpcClient` runs in the Node test process with a ticket fetched through the context's cookies (`e2e/fixtures/rpc.ts`) | K3 |
| The bundle budget is unrealistic | Done in K1: empty shell 69 224 bytes gzip against the enforced 102 400 (`REQ-TECH-SYS-004`); watch the number in every slice profile | K1, then every slice |
| Flaky "live" tests with zero retries | Clock + `quiesce` instead of waits; every new test runs five times before a slice is accepted; nightly repeat run | every slice |
| Agents weaken gates to get green | Gate configuration, thresholds and `steps.tsv` are orchestrator-only; the diff of a slice may not touch them | every slice |
| Fixture drift over 250 tests | One seed package with exported constants; tests never hold literals of names, dates or WS | K2 onward |
| Mailpit cannot reject a single recipient | Check in 1A.7; else a local SMTP stub in the harness | 1A.7 |
| The owner's inputs arrive late (push permission, registry, SMTP, OAuth) | K1–K9 and phases 1–2 run locally without them; the roll-out at each milestone end waits and is recorded in Status | K8, K10, 1C.4 |
| On a Linux host the toolchain container runs as uid 0, so files it writes into the bind-mounted checkout (`ci/.out`, `e2e/.bin`, `backend/web/dist`, `frontend/dist`) belong to root | Unchanged in K1; fix when a Linux developer machine or self-hosted runner is used | K8 |
| A slice turns out larger than one run | The agent stops after the happy-path steps, reports, and the orchestrator splits the slice here in the plan | every slice |
| One PDF writer for lists and reports | Built once in 2E.1 with a golden-file test; 2G.2 and 2G.4 only add layouts | 2E.1 |

## 9. Later Phases (Planned in Slices When Phase 2 Is Accepted)

**Open from phase 0, not yet in a slice:** pruning published events older than 7 days ([REALTIME §2](architecture/REALTIME-AND-TRANSPORT.md)); it belongs with the retention jobs and is planned with them.

**3: Finance & meals** (owner, 2026-12-08: directly after Phase 2, so the partner school can drop its old databases and licences). `finance`: split contracts with Rappen splits, deposits, variable charges from `billable_lines`, credit notes; QR-bill v2.4; camt `.001.08` reconciliation; Banana CSV; dunning; GeBüV archive. `meals`: subscriptions per weekday, single-day changes by the guardian, cutoff and *Kulanz*, weekly menu with allergens, kitchen view on a paired tablet (device pairing, `REQ-CUST-GOV-020`). Every billable meal is a core `billable_lines` row: `finance` invoices it, and without `finance` it leaves through the `BillingSink` CSV (`UJ-03.E11`). **Meals without absences:** `meals` never calls `absences`. A family cancels a meal in `meals` itself (`UJ-03.S11`); when `absences` arrives in Phase 6 it emits the core fact `StudentAbsenceChanged` and `meals` registers a handler that cancels the meals of those days in the same transaction ([ADR-24](DECISIONS.md)). With `absences` off the fact never occurs, so the handler is simply never called; no interface default is needed. Exit: generated QR-bills validate against the SIX samples; a camt file reconciles idempotently; `meals` passes its steps alone (`alone-meals`, also without `finance`) and `finance` alone (`alone-finance`).

**4: Payroll** (owner, 2026-12-08: directly after Phase 3, so the partner school can also drop its old staff database; [ADR-28](DECISIONS.md)). One phase-level slice plan is written when Phase 3 ends; until then this row and the journey [UJ-18](user-journeys/UJ-18-payroll.md) are the plan. `payroll`: rate sets per calendar year and pay profiles with history (IBAN and AHV number field-encrypted with `internal/crypto`); the monthly run (draft, recompute, warnings, approval by the school admin with step-up); payslip PDFs from the in-house writer; one `pain.001.001.09` file per run from the shared `internal/iso20022` package (it never imports `finance`); correction runs; the monthly withholding tax list; in January the salary certificates in the layout of form 11 and the AHV annual list as CSV and PDF. No Swissdec transmission, no cantonal tax tables, no barcode on the certificate (the tax office copy is made with the free SSK tool, ADR-28). Exit: a September run of the seed staff gives the payslip figures of `UJ-18` to the Rappen; the payment file passes the Swiss Payment Standards schema; an approved run cannot change; `payroll` passes its steps alone (`alone-payroll`).

**5: Theme studio, schedules & accounts.** School theme by the admin ([ADR-26](DECISIONS.md): five values, PNG logo, live restyle), switching languages and sign-in providers off, the office's handling of other people's calendar links; half-day schedules (`bit(10)`, `WITHOUT OVERLAPS`, `PERIOD` FK) and change requests; passkeys, four-eyes recovery, offboarding (password sign-in is Phase 1, slice 1C.1); scheduled HTTPS roster fetch. Exit: a schedule change runs end to end, alone and together with `epochs` (the planner then warns about windows outside the attended half-days, through `Presence`).

**6: Health, learning & daily operations.** `health` (`audit` schema DDL, health profiles, key rotation); learning reports and support plans (`SHOULD`); absences cascading through in-transaction handlers to `meals` (built in Phase 3), `bus` and `care`; bus manifest with the offline vault; care with pickup verification; the childcare cost certificate of `finance` (`UJ-05.S7`, needs `care`); substitutions; A4 fallback prints. Exit: one absence updates every enabled feature in one transaction, and `absences`, `bus` and `care` each pass their steps alone.

**7: Safety.** Roll call, missing-child cases and escalation, late/early pickups, proxy absences, pickup restrictions, emergency broadcasts with acknowledgements. Exit: an unreported absence raises the alert live and escalates.

**8: Communication.** Announcements with RSVP, read receipts and nudges; photo consent; Web Push (`SHOULD`); threads with quiet hours; conferences; the child calendar fed by every enabled feature through `CalendarSource`. Exit: quiet hours hold and release messages on time; two parents racing for one conference slot get one booking.

**9: Admissions & lifecycle.** Inquiry form, pipeline, trial days, offer, atomic acceptance through `Lifecycle`; address and guardian changes with live rights invalidation; withdrawal with exit checklist. Exit: an inquiry becomes an enrolled student without re-typing.

**10: Privacy & M365.** Co-consent, DPO viewer, DSAR export, retention job, deletion requests, privacy notices; M365 via Graph ([ADR-17](DECISIONS.md)). Exit: a data export contains every enabled feature's data; expired data is deleted on the simulated date.

**11: Release.** Full day-1 import with all features, rollover wizard, pupil lists on request, remaining operator commands and watchdog alerts, maintenance notice and reload prompt, incident response, benchmark on `1 vCPU / 1 GB`. The own-VM install path is built only if a school asks for it. Exit: the rollover is all-or-nothing under a kill test; the benchmark meets the budgets of [OVERVIEW](architecture/OVERVIEW.md).
