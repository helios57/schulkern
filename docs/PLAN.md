# Delivery Plan

## Status

Update this section in the last commit of every session ([CLAUDE.md](../CLAUDE.md) rule 11).

| | |
| :--- | :--- |
| **Phase** | 0, not started. Specification and design are complete; no application code exists. |
| **Accepted build** | none |
| **Next step** | Phase 0, step 1: port `testdb` and `clock` |
| **Order of phases 3–9** | default (as listed below) |
| **Open feedback** | none |

**Open owner questions**
1. Which administration software does the school use, and what does its export look like? Unknown; the owner has asked the school (2026-12-07). Until answered, the roster comes in as the CSV files of [ADR-24](DECISIONS.md). The same holds for an export of the existing modules and offerings: its format is unknown (asked); until then the catalog import takes the two CSV files of `REQ-CUST-ACAD-022`.
2. SMTP relay and sender address, and the Microsoft/Google OAuth client registrations (the owner decides; needed before Phase 0, step 7 and Phase 1, step 3).
3. Where does production for the school run: on the same cluster as the test instance, or elsewhere (own VM path of [ADR-20](DECISIONS.md))?
4. Image build: GitHub Actions pushing to the owner's container registry, or a mirror on the hosting project's forge that builds it? Decide with the hosting project before Phase 0, step 7.
5. Open points from the journey review (2026-12-07); until answered, the journeys assert the behaviour in brackets: (a) the room double-booking warning on the offering form is `REQ-CUST-ACAD-017` (`COULD`, `UJ-02.E7`, in no phase): build it in Phase 2?

**Answered**
- Review decisions (2026-12-07, recorded in [ADR-27](DECISIONS.md) and [DATA-MODEL §4](architecture/DATA-MODEL.md)): a change by the student or a guardian returns a submitted or confirmed plan to a draft and tells the coach (`UJ-15.S30`); a removal after the window is decided by the coach in the coachee's plan, a place over the maximum by the offering's teacher in the participant list, and the school admin sees all requests (`UJ-15.E2`, `UJ-16.S24`); the draw runs by itself at window close, without preview or manual run; the catalog import is one-time; the school theme studio, switching languages or sign-in providers off and the office's handling of other people's calendar links are Phase 3.
- Epoch modules (owner, 2026-12-07; recorded in [ADR-27](DECISIONS.md)): *in the target* is judged on WS completed; accepting a pending enrolment needs no comment, rejecting needs one; the offering's teacher and the school admin may always change the time, room or teachers of a released offering, also with enrolments, and everyone concerned is informed (`UJ-14.S15`, `UJ-14.E12`, `UJ-17.S47`); trial participation is wanted and confirmed as specified in `REQ-CUST-ACAD-021`; the self-reflection is part of the first `epochs` version (`REQ-CUST-ACAD-020`, `MUST`, Phase 2); a one-time import of the existing modules and offerings is wanted (`REQ-CUST-ACAD-022`, `UJ-17.S48`).
- Change notices (owner, 2026-12-07; table *Changes and who is informed* in [PROFILES §3](user-profiles/PROFILES.md)): a roster sync and the office's corrections of master data tell nobody personally (the office reads the sync report, `UJ-17.S13`); a change of the school year or the holidays tells nobody personally (calendar and feeds follow live); when a guardian's link or rights change, only that guardian is told (`UJ-17.S8`); locking or unlocking an account sends that person a neutral email without the reason (`UJ-01.S4`, `UJ-17.S10`); work for staff arrives as a notice besides the to-do list (`UJ-16.S1`); every recorded completion is a notice of its own for the family and the coach, bundled by the daily digest (`UJ-16.S11`).
- Hosting (2026-12-07): the owner's hosting project runs the test instance as containers on the owner's Kubernetes cluster in Switzerland and provides the namespace, DNS name, TLS, secret store and off-site backup mirror ([ADR-25](DECISIONS.md), [OPERATIONS §4](architecture/OPERATIONS-AND-DEPLOYMENT.md)). Host names and secrets stay out of this repository. When a first image exists, send its tag + digest and the `deploy/k8s/` path to the hosting project.
- Testers (2026-12-07): the owner, bound to the school-admin and guardian personas, and one student tester, bound to the OS-student persona. Their email addresses live only in the cluster's secret store (`SCHULKERN_TESTERS`), never in the repository.

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** proto → SQL → Go → Angular (four locales) → E2E; happy path, then edge cases, then `SHOULD`s. A phase is done when its listed `MUST` steps pass with the feature alone and with everything enabled.
3. **Just in time:** build or port a piece in the phase that first needs it (PDF writer, passkeys, offline vault, health crypto…), never earlier.
4. **Gates from day one:** `go test` + coverage, Vitest, Playwright, `axe-core`, `govulncheck`, `npm audit`, binary/bundle size, leak check, feature import graph. The journey gate covers the steps of started phases only.
5. **Built by Claude Code, accepted by users** ([ADR-25](DECISIONS.md)): every green build is a test build; bumping its tag in `deploy/k8s/overlays/test` puts it on the test instance. Before a phase is offered for acceptance, the session runs the automated code review and security review on the phase diff. The users accept a build, and the owner approves the production tag bump.
6. **Order by value** ([ADR-24](DECISIONS.md)): epoch modules first; phases 3–9 depend only on the core and follow the owner's order (Status).

## Phases

| Phase | Delivers | Journey steps | Requirement focus (`REQ-CUST-…` unless marked `SYS`, `RPC`, `DB`, `SEC`, `QA`, `TECH-OPS`) |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton, sessions, feature registry, design tokens, container image and manifests, backup, CI, test instance, feedback | UJ-01.S3, S6, S8–S10, E2–E7, E9; UJ-12.S1–S4, E1, E2, E5–E7; UJ-13.S4–S7, S9, E3–E6 | `SYS-001`–`008`, `SYS-010`; `RPC-001`–`007`; `DB-003`, `-004`, `-006`, `-009`; `QA-001`–`005`, `-011`; `TECH-OPS-001`–`004`, `-010` |
| 1 | Minimal core: logins, `authz`, people, classes and coaches, time windows, roster upload, theme | UJ-01.S1, S2, S4, S5, S7, S11, S12, E1, E8, E10; UJ-11.S1, S2, S8, S9, S12, S13, S16, S17, E9, E12–E15; UJ-13.S1, E1; UJ-17.S1–S20, S22, S24, S25, S49–S51, E1–E8, E10–E12 | `ACAD-001`; `GOV-001`, `-009`, `-012` (sessions, second factor), `-015`, `-021`, `-023`–`-025`; `COMM-005`, `-010`; `SEC-001`–`004`, `-008`–`010`; `DB-010`; `QA-008`; `SYS-011`; `RPC-008`, `-012` |
| **2** | **`epochs` feature → first test version** | UJ-01.S13; UJ-02.S2, S3, S5, S7–S12, S15, S16, E3, E4, E6, E9–E13, E15; UJ-11.S10, S11, E10; UJ-13.S2, S3, S8, S10, E2; UJ-14 (all); UJ-15 (all); UJ-16 (all); UJ-17.S23, S26–S32, S34–S42, S45–S48, S52–S55, E13–E19, E21, E23–E28 | `ACAD-006`–`010`, `-012`, `-018`–`-022`; `COMM-009`, `-011` (core part); `SYS-009` |
| 3 | `schedules`; passkeys, password, account self-service; scheduled roster fetch | UJ-01.E11; UJ-02.S1, S4, S13, S14, E1, E2, E5, E14; UJ-11.S3–S5, S7, S14, S15, E1–E5, E7, E8, E11, E16, E17; UJ-17.S21, S44, E9, E22 | `ACAD-002`–`005`, `-013`; `GOV-012` (recovery), `-013`, `-022` |
| 4 | `health`, `learning`, `absences`, `meals`, `bus`, `care`, device pairing | UJ-06.S1, E1, E2, E4, E5, E7; UJ-02.S6, E8; UJ-03 (all except S9); UJ-07.S2, E2, E4; UJ-11.S6, E6; UJ-12.S5, E4 | `GOV-003`, `-004`, `-020`; `ACAD-014`–`016`; `CUST-OPS-*`; `SEC-005`–`007`, `-013`; `TECH-OPS-007` |
| 5 | `safety` | UJ-09 (all) | `SAFE-*`, `RPC-010` |
| 6 | `comm` | UJ-04 (all except E7) | `COMM-*`, `RPC-009` |
| 7 | `finance` | UJ-05 (all except S10, E9) | `FIN-*` |
| 8 | `admissions`, family changes, withdrawal | UJ-08 (all); UJ-10.S1–S4, E1–E3, E5, E7, E8 | `ADM-001`–`010`; `GOV-010`, `-011` |
| 9 | Privacy rights, retention, `m365` | UJ-06.S2–S5, E6, E8, E9; UJ-10.S5, E4 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 10 | Full import, rollover, pupil lists, incident response, benchmark → **v1.0** | UJ-07.S1, S3–S6, E1, E3, E5–E7; UJ-12.S6, S7, E3 | `ACAD-011`; `ADM-011`; `TECH-OPS-005`, `-006`, `-008`, `-009`; `QA-009` |

`COULD` items (`ACAD-017` / `UJ-02.E7`, `OPS-014` / `UJ-03.S9`, `COMM-016` / `UJ-04.E7`, `FIN-017` / `UJ-05.S10`, `FIN-018` / `UJ-05.E9`, `GOV-019` / `UJ-10.E6`) are in no phase and built only when the school asks; the HTTPS export target (`UJ-17.S43`, `UJ-17.E20`) is in no phase either and is built when the school's administration system is known. Every other step is in exactly one phase. Steps listed under *Phone* in a journey header run a second time at 390 px in the same phase.

```mermaid
flowchart LR
    P0["0 skeleton"] --> P1["1 core"] --> P2["2 epochs<br/>first test version"] --> P39["3–9 features<br/>in the owner's order"] --> P10["10 v1.0"]
```

## Phase Notes

**0: Walking skeleton.** In order:
1. port `testdb` and `clock`; migration runner, outbox relay, job runner, blob store (`os.Root`);
2. `schulkern init`, invitation + magic link + cookies + session, `wsgrpc/v2` with the PG `TicketStore`;
3. feature registry (`SCHULKERN_FEATURES`, `UNIMPLEMENTED`, import-graph check, in-transaction handler registry);
4. `FeedbackService` as the sample service: proto (unary + stream) → table → Angular page → Playwright test, with the *Feedback* button and the export/close endpoints;
5. design tokens (`tokens.css` from `design/project/sk.css`), `/theme.css` with the default theme, the shell at 320 px;
6. the container image (`FROM scratch`, plain HTTP, probes) and `deploy/k8s/` (kustomize: app, PostgreSQL, ingress, network policy, bootstrap Job, backup and restore-test CronJobs); `backup`/`restore`, housekeeping;
7. GitHub Actions: gates, bootstrap-and-restore rehearsal of the manifests, image push to the owner's container registry, tag bump in `overlays/test` (rolled out by the hosting project), `schulkern demo-seed`, `SCHULKERN_TESTERS`, screenshot gallery in the test image.

Exit: a tester logs in on the test instance with their own mailbox; a live delta reaches a second tab without reload; 50 concurrent writers skip no `published_seq`; the leak check passes; feedback left on the test instance comes back through the export; a restore from the latest backup passes in CI.

**1: Minimal core.** In order, each step usable on its own:
1. `authz` + authorization matrix test, before the first feature RPC; admin audit trail;
2. TOTP for staff (mandatory MFA) and the operator command `recover-admin`;
3. Microsoft/Google login (students and staff often have school accounts);
4. people, classes, enrollments, guardians with `external_source`/`external_id`; each student's coach (`coach_user_id`); roster upload (`students.csv`, `staff.csv`) with dry run, sync report, `field_overrides` and admin-started invitation waves; the office screens for it (dashboard, people list, person page and form, classes and coaches, invitations; `REQ-CUST-GOV-025`);
5. school settings (`REQ-CUST-GOV-024`: name, school year and holidays, languages, sign-in methods and login grade, workload bands, `time_windows`), the invitation page, the account page (devices, sign-out, second factor) and the audit trail viewer;
6. core notifications: the notification list in the header and the neutral email, written by core `notify` in the transaction of a change (`REQ-CUST-COMM-005`; who is told: PROFILES §3), first used by the coach change, guardian links, roles and account locks; core iCal feeds, `ExportSink` (CSV);
7. school theme and personal appearance ([ADR-26](DECISIONS.md)).

Exit: the demo roster imports on the test instance; invited testers of every role log in; the admin changes the school theme and all open clients restyle live; the authorization matrix test covers every core RPC.

**2: Epoch modules** ([ADR-27](DECISIONS.md)). In order, each step usable on the test instance:
1. epochs of the school year (default 5) with enrolment window and closing week; teacher authoring in *Meine Module*: a module in one short form (title, subject, kind, weekly hours, description; generated code; optional completion criteria, learning goals and additional information; optional rules with the cycle check), per-epoch offerings (group, topic, weekday + windows or no fixed time, teachers, workload in WS, pass mark, optional min/max, personal offerings visible only to their circle), `DRAFT → RELEASED`, copy from an earlier epoch; the catalog import (`modules.csv`, `offerings.csv`) through the adapter runner of Phase 1;
2. the week planner and the search list (*Module suchen*) on the same plan: a student enrols in released offerings; enrolments with a rule, clash or window warning are saved as `PENDING`; a workload below the minimum warns on the plan; total WS against the target band; removal with undo inside the window; the list keeps search, filters and position; trial participation (*Schnuppern*); guardians build it for children without a login, the coach or the office enrols on behalf (marked, audited);
3. places: immediate confirmation without a maximum; `REQUESTED` with an optional alternative for limited offerings; the seeded draw at window close, waitlist and automatic promotion;
4. decisions and coach view: the offering's teacher or the coach accepts or rejects pending enrolments (comment, live, neutral email); coachees' plans, confirmation (`DRAFT → SUBMITTED → CONFIRMED`), the lists of students without a confirmed plan and of undecided enrolments, removal requests after the window (`override_requests`);
5. self modules (proposal, revision, approval); cancelling an under-filled offering; changing a released offering that has enrolments (its teacher or the school admin; students, guardians and coaches are told, a clash warns); audited moves with notifications;
6. *My week* timetable; participant lists as CSV and A4 PDF (first use of the PDF writer); iCal per student, family and teacher (download and subscription); the exports page with the enrolments CSV, export target and history; the requests inbox; the notices of every `epochs` row of *Changes and who is informed* (PROFILES §3) and the neutral emails (window open, admin-started reminder), following each person's notification choice;
7. completion at the end of the epoch: the completion sheet (`COMPLETED` / `NOT_COMPLETED`, assessment date, percent required and achieved, second attempt, rating per learning goal, comment) with the epoch's WS enrolled vs. completed in the module overview; the student's self-reflection before and after the assessment, shown next to the teacher's rating (`REQ-CUST-ACAD-020`); withdrawn enrolments;
8. reports (`REQ-CUST-ACAD-019`): epoch report and year report per student (*Auswertung*), coach statistics with the remark (*Auswertungen*), all computed on request; then their PDFs with the writer from step 6 (student epoch report, year report, group overview, all coachees in one file);
9. the demo seed at the size of a real school (`UJ-13.S8`).

Runs with only core + `epochs`; without `schedules` no half-day check applies.

Exit: the testers run a full epoch cycle on the test instance (a teacher creates and releases a module, search and plan, a pending enrolment decided, draw, confirmation, timetable, completion, epoch report as PDF) and accept it; the owner approves the production tag bump and the school imports its real roster.

**3: Schedules & accounts.** Half-day schedules (`bit(10)`, `WITHOUT OVERLAPS`, `PERIOD` FK) and change requests (approve/reject/withdraw, split at the effective date, fee preview through `FeePreview` when `finance` is on); passkeys, password login, device list, step-up, four-eyes recovery, offboarding; scheduled HTTPS roster fetch.

Exit: a schedule change runs end to end on the test instance, alone and together with `epochs` (the planner then warns about windows outside the attended half-days, through `Presence`).

**4: Health, learning & daily operations.** `health` (`aesgcm` with AAD, `audit` schema, health profiles, key rotation); learning reports and support plans (`SHOULD`); absences cascading through in-transaction handlers to `meals`, `bus` and `care`; kitchen view on a paired tablet; bus manifest with the offline vault; care with pickup verification; substitutions; A4 fallback prints. Billable lines go to core `billable_lines`, consumed by `finance` or the `BillingSink` CSV.

Exit: one absence updates every enabled feature in one transaction, and each of the four features passes its steps alone.

**5: Safety.** Roll call, missing-child cases and escalation, late/early pickups, proxy absences, pickup restrictions, emergency broadcasts with acknowledgements. `SHOULD`: evacuation, excursion mode, incidents, medication.

Exit: an unreported absence raises the alert live and escalates; a broadcast reaches portal and email with acknowledgement tracking.

**6: Communication.** Announcements with RSVP, read receipts and nudges; photo consent; notification preferences and digests (Web Push `SHOULD`); threads with quiet hours; conferences; the child calendar fed by every enabled feature through `CalendarSource`.

Exit: quiet hours hold and release messages on time; two parents racing for one conference slot get one booking.

**7: Finance.** Split contracts with Rappen splits, deposits, variable charges from `billable_lines`, credit notes; QR-bill v2.4 (Helvetica + `/Differences`, ported QR encoder); camt `.001.08` reconciliation; Banana CSV; GeBüV archive. `SHOULD`: dunning, payment plans, refunds (`pain.001.001.09`), income-based tariffs, certificates.

Exit: generated QR-bills validate against the SIX samples; a camt file reconciles idempotently.

**8: Admissions & lifecycle.** Inquiry form, pipeline, trial days, offer, atomic acceptance through `Lifecycle`; address and guardian changes with live rights invalidation; withdrawal with exit checklist.

Exit: an inquiry becomes an enrolled student without re-typing; a custody change closes the affected streams live.

**9: Privacy & M365.** Co-consent, DPO viewer, DSAR export, retention job, deletion requests, privacy notices; M365 via Graph ([ADR-17](DECISIONS.md)).

Exit: a data export contains every enabled feature's data; expired data is deleted on the simulated date; M365 runs against the local Graph fake.

**10: Release.** Full day-1 import with all features, rollover wizard, pupil lists on request, remaining operator commands (`revoke-all-sessions`, `export-fiscal-year`), watchdog alerts, incident response, benchmark on `1 vCPU / 1 GB`. The own-VM install path (`deploy/install.sh`, systemd, Caddy, `age` + `sftp`) is built only if a school asks for it.

Exit: the rollover is all-or-nothing under a kill test; the benchmark meets the budgets of [OVERVIEW](architecture/OVERVIEW.md).
