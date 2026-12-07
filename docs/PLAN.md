# Delivery Plan

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** proto → SQL → Go → Angular (four locales) → E2E; happy path, then edge cases, then `SHOULD`s. A phase is done when its `MUST` steps pass with the feature alone and with everything enabled.
3. **Just in time:** build or port a piece in the phase that first needs it (PDF writer, passkeys, offline vault, health crypto…), never earlier.
4. **Gates from day one:** `go test` + coverage, Vitest, Playwright, `axe-core`, `govulncheck`, `npm audit`, binary/bundle size, leak check, feature import graph.
5. **Built by Claude Code, accepted by users** ([ADR-25](DECISIONS.md)): every green build lands on the test instance with a screenshot gallery; a phase reaches production only after users accept its test build.
6. **Order by value** ([ADR-24](DECISIONS.md)): epoch modules first; phases 3–9 depend only on the core and follow the owner's priorities.

## Phases

| Phase | Delivers | Journeys | Requirement focus |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton, feature registry, test instance, feedback | UJ-13.S4, UJ-13.E3, UJ-13.E4 | `REQ-TECH-SYS-*`, `RPC-001`–`007`, `DB-003`/`004`/`006`/`009`, `QA-001`–`005`, `QA-011` |
| 1 | Minimal core: login, `authz`, people and classes, roster adapter | UJ-01 (core parts), UJ-07.S1 (core parts), UJ-13.S1, UJ-13.E1, UJ-13.E2 | `GOV-001`, `-003`, `-004`, `-009`, `-012`, `-013`, `-015`, `-021`; `SEC-*` (auth parts); `SYS-010`, `SYS-011` |
| **2** | **`epochs` feature → first test version** | UJ-02.S2, S3, S5, E3, E4, E6; UJ-13.S2, UJ-13.S3 | `ACAD-006`–`010`, `-012` |
| 3 | `schedules`, `learning`, passkeys, password, account self-service | UJ-02.S1, S4, S6, E1, E2, E5, E8; UJ-11 | `ACAD-001`–`005`, `-013`–`-016` |
| 4 | `health`, `absences`, `meals`, `bus`, `care`, device pairing | UJ-06.S1, UJ-03, UJ-07.S2, UJ-11.S6 | `OPS-*`, `GOV-020`, `SEC-007` |
| 5 | `safety` | UJ-09 | `SAFE-*`, `RPC-010` |
| 6 | `comm` | UJ-04 | `COMM-*`, `RPC-009` |
| 7 | `finance` | UJ-05 | `FIN-*` |
| 8 | `admissions`, family changes, withdrawal | UJ-08, UJ-10 | `ADM-*`, `GOV-010`, `-011` |
| 9 | Privacy rights, retention, `m365` | UJ-06 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 10 | Rollover, pupil lists, operations, benchmark → **v1.0** | UJ-07.S3–S5, UJ-12 | `ACAD-011`, `ADM-011`, `OPS-*`, `QA-009` |

`COULD` items (e.g. room conflicts, `ACAD-017` / `UJ-02.E7`) are built only when the school asks.

## Phase Notes

**0: Walking skeleton.** Port `testdb` + `clock` first. Then:
- migration runner, outbox relay, job runner, blob store (`os.Root`);
- `wsgrpc/v2` with the PG `TicketStore`;
- feature registry (`SCHULKERN_FEATURES`, `UNIMPLEMENTED`, import-graph check);
- one proto service (unary + stream) → one table → one Angular page → one Playwright test;
- CI deploy of green `main` builds to the test instance, `schulkern demo-seed`, screenshot gallery, *Feedback* button and `schulkern feedback export`.

Exit: a live delta reaches a second tab without reload; 50 concurrent writers skip no `published_seq`; the leak check passes; feedback left on the test instance comes back via the export.

**1: Minimal core.** In order, each step usable on its own:
1. invitations + magic link + cookies + WS ticket;
2. Microsoft/Google login (students and staff often have school accounts);
3. TOTP for staff (mandatory MFA; passkeys follow in Phase 3);
4. `authz` + authorization matrix test, before the first feature RPC;
5. people, classes, enrollments with `external_source`/`external_id`; CSV roster adapter (upload + scheduled HTTPS fetch) with sync report and overrides;
6. `ExportSink` (CSV, iCal) and `schulkern init`.

**2: Epoch modules.** Epochs with wish windows; module catalog with prerequisites and cycle check; ranked wishes; seeded Deferred Acceptance; review board; publish; fallbacks (non-submitters, cancelled modules); audited moves; *Eigenmodule*; allocation exports. Runs with only core + `epochs`; without `schedules` the slot check uses module slots only.

Exit: users run a full epoch cycle on the test instance and accept it; the school then installs it in production with its real roster.

**3: Schedules, learning & accounts.** Half-day schedules (`bit(10)`, `WITHOUT OVERLAPS`, `PERIOD` FK) and change requests (approve/reject/withdraw, split at the effective date, fee preview when `finance` is on); passkeys, password login, account self-service. `SHOULD`: learning reports (first use of the PDF writer), support plans.

**4: Daily operations.** `health` (`aesgcm` with AAD, `audit` schema, health profiles); absences cascading via events to `meals`, `bus` and `care`; kitchen view on a paired tablet; bus manifest with the offline vault; care with pickup verification; substitutions; A4 fallback prints. Billable lines go to `finance` if enabled, else to the `BillingSink` CSV.

**5: Safety.** Roll call, missing-child cases and escalation, late/early pickups, proxy absences, leave requests decided by leadership, pickup restrictions, emergency broadcasts with acknowledgements. `SHOULD`: evacuation, excursion mode, incidents, medication.

**6: Communication.** Announcements with RSVP, read receipts and nudges; photo consent; preferences, digests and email (Web Push `SHOULD`); threads with quiet hours; conferences; child calendar; iCal.

**7: Finance.** Split contracts with Rappen splits, deposits, variable charges, credit notes; QR-bill v2.4 (Helvetica + `/Differences`, ported QR encoder); camt `.001.08` reconciliation; Banana CSV; GeBüV archive. `SHOULD`: dunning, payment plans, refunds (`pain.001.001.09`), income-based tariffs, certificates.

**8: Admissions & lifecycle.** Inquiry form, pipeline, trial days, offer, atomic acceptance; address and guardian changes with live rights invalidation; withdrawal with exit checklist.

**9: Privacy & M365.** Co-consent, DPO viewer, DSAR export, retention job, deletion requests, privacy notices; M365 via Graph ([ADR-17](DECISIONS.md)).

**10: Release.** Rollover wizard, pupil lists on request, operator CLI (`backup`/`restore`, `rotate-keys`, `revoke-all-sessions`, `export-fiscal-year`), watchdog, `UJ-12` with the automated install-and-restore rehearsal, benchmark on `1 vCPU / 1 GB`.
