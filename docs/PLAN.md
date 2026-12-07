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
1. Which administration software does the school use, and what does its export look like? Until known, the roster comes in as the CSV files of [ADR-24](DECISIONS.md).
2. Owner inputs for Phase 0 ([ADR-25](DECISIONS.md)): test host and DNS name, SMTP account, Microsoft/Google OAuth client registrations, CI secrets.
3. Tester list (email → persona) for `SCHULKERN_TESTERS`.

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** proto → SQL → Go → Angular (four locales) → E2E; happy path, then edge cases, then `SHOULD`s. A phase is done when its listed `MUST` steps pass with the feature alone and with everything enabled.
3. **Just in time:** build or port a piece in the phase that first needs it (PDF writer, passkeys, offline vault, health crypto…), never earlier.
4. **Gates from day one:** `go test` + coverage, Vitest, Playwright, `axe-core`, `govulncheck`, `npm audit`, binary/bundle size, leak check, feature import graph. The journey gate covers the steps of started phases only.
5. **Built by Claude Code, accepted by users** ([ADR-25](DECISIONS.md)): every green build lands on the test instance. Before a phase is offered for acceptance, the session runs the automated code review and security review on the phase diff. The users accept by triggering the production deploy.
6. **Order by value** ([ADR-24](DECISIONS.md)): epoch modules first; phases 3–9 depend only on the core and follow the owner's order (Status).

## Phases

| Phase | Delivers | Journey steps | Requirement focus (`REQ-CUST-…` unless marked `SYS`, `RPC`, `DB`, `SEC`, `QA`, `TECH-OPS`) |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton, sessions, feature registry, design tokens, install and backup, CI, test instance, feedback | UJ-01.S1 (without the passkey part), E2–E4; UJ-12.S1–S4, E2, E5, E6; UJ-13.S4, E3, E4 | `SYS-001`–`008`, `SYS-010`; `RPC-001`–`007`; `DB-003`, `-004`, `-006`, `-009`; `QA-001`–`005`, `-011`; `TECH-OPS-001`–`004`, `-010` |
| 1 | Minimal core: logins, `authz`, people and classes, roster upload, theme | UJ-01.S2–S4, E1, E5; UJ-11.S7, S8, E7; UJ-13.S1, E1, E2 | `GOV-001`, `-009`, `-015`, `-021`, `-022`, `-023`; `SEC-001`–`004`, `-008`–`010`; `DB-010`; `QA-008`; `SYS-011`; `RPC-008`, `-012` |
| **2** | **`epochs` feature → first test version** | UJ-02.S2, S3, S5, E3, E4, E6; UJ-13.S2, S3 | `ACAD-006`–`010`, `-012`; `SYS-009` |
| 3 | `schedules`; passkeys, password, account self-service; scheduled roster fetch | UJ-02.S1, S4, E1, E2, E5; UJ-01.S1 (passkey part); UJ-11.S1–S5, E1–E5 | `ACAD-001`–`005`, `-013`; `GOV-012`, `-013` |
| 4 | `health`, `learning`, `absences`, `meals`, `bus`, `care`, device pairing | UJ-06.S1, E1, E2, E4, E5, E7; UJ-02.S6, E8; UJ-03 (all); UJ-07.S2, E2, E4; UJ-11.S6, E6; UJ-12.S5, E1, E4 | `GOV-003`, `-004`, `-020`; `ACAD-014`–`016`; `CUST-OPS-*`; `SEC-005`–`007`, `-013`; `TECH-OPS-007` |
| 5 | `safety` | UJ-09 (all) | `SAFE-*`, `RPC-010` |
| 6 | `comm` | UJ-04 (all) | `COMM-*`, `RPC-009` |
| 7 | `finance` | UJ-05 (all except E9) | `FIN-*` |
| 8 | `admissions`, family changes, withdrawal | UJ-08 (all); UJ-10.S1–S4, E1–E3, E5, E6 | `ADM-001`–`010`; `GOV-010`, `-011` |
| 9 | Privacy rights, retention, `m365` | UJ-06.S2–S5, E6; UJ-10.S5, E4 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 10 | Full import, rollover, pupil lists, incident response, benchmark → **v1.0** | UJ-07.S1, S3–S5, E1, E3, E5, E6; UJ-12.S6, E3 | `ACAD-011`; `ADM-011`; `TECH-OPS-005`, `-006`, `-008`, `-009`; `QA-009` |

`COULD` items (`ACAD-017` / `UJ-02.E7`, `FIN-018` / `UJ-05.E9`) are built only when the school asks.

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
6. `deploy/install.sh`, `backup`/`restore`, housekeeping, the weekly restore test;
7. GitHub Actions: gates, install-and-restore rehearsal, SSH deploy of green `main` builds to the test instance, `schulkern demo-seed`, `SCHULKERN_TESTERS`, screenshot gallery.

Exit: a tester logs in on the test instance with their own mailbox; a live delta reaches a second tab without reload; 50 concurrent writers skip no `published_seq`; the leak check passes; feedback left on the test instance comes back through the export; a restore from the latest backup passes in CI.

**1: Minimal core.** In order, each step usable on its own:
1. `authz` + authorization matrix test, before the first feature RPC; admin audit trail;
2. TOTP for staff (mandatory MFA) and the operator command `recover-admin`;
3. Microsoft/Google login (students and staff often have school accounts);
4. people, classes, enrollments, guardians with `external_source`/`external_id`; roster upload (`students.csv`, `staff.csv`) with dry run, sync report, `field_overrides` and admin-started invitation waves;
5. core notifications (email only), core iCal feeds, `ExportSink` (CSV);
6. school theme and personal appearance ([ADR-26](DECISIONS.md)).

Exit: the demo roster imports on the test instance; invited testers of every role log in; the admin changes the school theme and all open clients restyle live; the authorization matrix test covers every core RPC.

**2: Epoch modules.** Epochs with wish windows; module catalog and per-epoch offerings with prerequisites and cycle check; one ranked wish list per student, entered by the student, a guardian, or staff on their behalf; the seeded lottery allocation ([ADR-24](DECISIONS.md), `REQ-CUST-ACAD-009`); review board with an unplaced column; publish; fallbacks (non-submitters, cancelled offerings); audited moves; *Eigenmodule*; a "My modules" week view; participant lists as CSV and A4 PDF (first use of the PDF writer); neutral emails (window open, admin-started reminder to non-submitters, results published, moved); allocation export. Runs with only core + `epochs`; without `schedules` the slot check uses the offerings' slots only.

Exit: users run a full epoch cycle on the test instance and accept it by triggering the production deploy; the school imports its real roster.

**3: Schedules & accounts.** Half-day schedules (`bit(10)`, `WITHOUT OVERLAPS`, `PERIOD` FK) and change requests (approve/reject/withdraw, split at the effective date, fee preview through `FeePreview` when `finance` is on); passkeys, password login, device list, step-up, four-eyes recovery, offboarding; scheduled HTTPS roster fetch.

Exit: a schedule change runs end to end on the test instance, alone and together with `epochs` (the allocation then respects attended half-days through `Presence`).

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

**10: Release.** Full day-1 import with all features, rollover wizard, pupil lists on request, remaining operator commands (`revoke-all-sessions`, `export-fiscal-year`), watchdog alerts, incident response, benchmark on `1 vCPU / 1 GB`.

Exit: the rollover is all-or-nothing under a kill test; the benchmark meets the budgets of [OVERVIEW](architecture/OVERVIEW.md).
