# Delivery Plan

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** proto → SQL → Go → Angular (all four locales) → E2E, happy path first, then edge cases, then `SHOULD`s. A phase is done when all its `MUST` steps pass, with the feature alone and with everything enabled.
3. **Gates from day one:** `go test` + coverage, Vitest, Playwright, `axe-core`, `govulncheck`, `npm audit`, binary/bundle size, leak check, feature import graph.
4. **Built by Claude Code, accepted by users** ([ADR-25](DECISIONS.md)): every green build lands on the test instance with a screenshot gallery; users review it and send feedback; a phase goes to production only after the users accept its test build.
5. **Features in order of value** ([ADR-24](DECISIONS.md)): the epoch modules first. The order after that is the default and changes whenever the owner reprioritises.

## Phases

| Phase | Delivers | Journeys | Requirement focus |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton, feature registry, test instance, feedback | UJ-13.S4, UJ-13.E3, UJ-13.E4 | `REQ-TECH-SYS-*`, `RPC-001`–`007`, `DB-003`/`004`/`006`/`009`, `QA-001`–`005`, `QA-011` |
| 1 | Minimal core: login, `authz`, people and classes, roster adapter | UJ-01 (core parts), UJ-07.S1, UJ-13.S1, UJ-13.E1, UJ-13.E2 | `GOV-001`, `-003`, `-004`, `-009`, `-012`, `-013`, `-015`, `-021`; `SEC-*`; `SYS-010`, `SYS-011` |
| **2** | **`epochs` feature → first test version for the school** | UJ-02.S2, S3, S5, E3, E4, E6, E7; UJ-13.S2, UJ-13.S3 | `ACAD-006`–`010`, `-012`, `-017` |
| 3 | `schedules`, `learning`, remaining account features | UJ-02.S1, S4, S6, E1, E2, E5, E8; UJ-11 | `ACAD-001`–`005`, `-013`–`-016` |
| 4 | `health`, `absences`, `meals`, `bus`, `care` (+ device pairing) | UJ-06.S1, UJ-03, UJ-07.S2, UJ-11.S6 | `OPS-*`, `GOV-020`, `SEC-007` |
| 5 | `safety` | UJ-09 | `SAFE-*`, `RPC-010` |
| 6 | `comm` | UJ-04 | `COMM-*`, `RPC-009` |
| 7 | `finance` | UJ-05 | `FIN-*` |
| 8 | `admissions`, family changes, withdrawal | UJ-08, UJ-10 | `ADM-*`, `GOV-010`, `-011` |
| 9 | Privacy rights, retention, `m365` | UJ-06 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 10 | Rollover, pupil lists, operations, benchmark → **v1.0** | UJ-07.S3–S5, UJ-12 | `ACAD-011`, `ADM-011`, `OPS-*`, `QA-009` |

```mermaid
flowchart LR
    P0 --> P1 --> P2["P2 epochs<br/>first test version"] --> P3 --> P4 --> P5 --> P10
    P4 --> P6 --> P10
    P1 --> P7 --> P8 --> P9 --> P10
```

Phases 3–9 depend only on the core (Phase 1), so the owner can reorder them freely; the arrows show the default.

## Phase Notes

**0: Walking skeleton.** Port `testdb` + `clock` first. Then build:
- the migration runner, the outbox relay and the job runner;
- `wsgrpc/v2` with the PG `TicketStore`, the blob store (`os.Root`) and the PDF writer skeleton;
- the feature registry (`SCHULKERN_FEATURES`, `UNIMPLEMENTED` for disabled services, the import-graph check);
- one proto service (unary + stream) → one table → one Angular page → one Playwright test;
- CI deploy of every green `main` build to the test instance, `schulkern demo-seed`, the screenshot gallery and the *Feedback* button.

Exit: a live delta appears in a second tab without reload; 50 concurrent writers produce no skipped `published_seq`; the leak check passes; a tester can leave feedback on the test instance and `schulkern feedback export` returns it.

**1: Minimal core.** Build order, each step usable on its own:
1. invitations + magic link + cookies + WS ticket;
2. Microsoft/Google login (students and staff often already have school accounts);
3. TOTP + passkeys (staff MFA);
4. `authz` + authorization matrix test (before the first feature RPC);
5. people, classes and enrollments with `external_source`/`external_id`; the CSV roster adapter (upload and scheduled HTTPS fetch) with sync report and overrides;
6. the `ExportSink` adapter (CSV, iCal) and `schulkern init`.

Password login and account self-service follow in Phase 3.

**2: Epoch modules (first test version).** Epochs with wish windows, the module catalog with prerequisites and the cycle check, ranked wishes, seeded Deferred Acceptance, the review board, publish, fallbacks (non-submitters, cancelled modules), audited moves, *Eigenmodule*, room warnings, allocation exports. Runs with only core + `epochs`; without `schedules`, the slot check uses module slots only.

Exit: the users run a full epoch cycle on the test instance and accept it; then the school installs it in production with its real roster.

**3: Schedules, learning & accounts.** Half-day schedules with `bit(10)` + `WITHOUT OVERLAPS` + `PERIOD` FK; change requests (approve/reject/withdraw, split at the effective date, fee preview when `finance` is on); password login and account self-service. `SHOULD`: learning reports, support plans.

**4: Daily operations.** The `health` feature (`aesgcm` with AAD, the `audit` schema, health profiles), then absences with the cascade to `meals`, `bus` and `care` via events. Kitchen view on a paired tablet, bus manifest with the offline vault, care with pickup verification, substitutions, A4 fallback prints. Billable lines go to `finance` if enabled, else to the `BillingSink` CSV.

**5: Safety.** Roll call, missing-child cases and escalation, late/early pickups, proxy absences, leave requests decided by leadership, pickup restrictions, emergency broadcasts with acknowledgements. `SHOULD`: evacuation, excursion mode, incidents, medication.

**6: Communication.** Announcements with RSVP, read receipts and nudges; photo consent; preferences, digests and email (Web Push `SHOULD`); threads with quiet hours; conferences; child calendar; iCal.

**7: Finance.** Split contracts with Rappen splits, deposits, variable charges, credit notes; QR-bill v2.4 (Helvetica + `/Differences`, ported QR encoder); camt `.001.08` reconciliation; Banana CSV; GeBüV archive. `SHOULD`: dunning, payment plans, refunds (`pain.001.001.09`), income-based tariffs, certificates.

**8: Admissions & lifecycle.** Inquiry form, pipeline, trial days, offer, atomic acceptance; address and guardian changes with live rights invalidation; withdrawal with exit checklist.

**9: Privacy & M365.** Co-consent, DPO viewer, DSAR export, the retention job, deletion requests, privacy notices. M365 via Graph ([ADR-17](DECISIONS.md)).

**10: Release.** Rollover wizard, pupil lists on request, operator CLI (`backup`/`restore`, `rotate-keys`, `revoke-all-sessions`, `export-fiscal-year`), watchdog, `UJ-12` with the automated install-and-restore rehearsal, benchmark on `1 vCPU / 1 GB`.
