# Delivery Plan

## Principles

1. **Traceable:** every table, RPC, screen and test maps to a `REQ-*` and a `UJ-*` step ([matrix](user-journeys/00-TRACEABILITY-MATRIX.md)).
2. **Vertical slices:** proto → SQL → Go → Angular → E2E, happy path first, then edge cases, then `SHOULD`s. A phase is done when all its `MUST` steps pass.
3. **Gates from day one:** `go test` + coverage, Vitest, Playwright, `axe-core`, `govulncheck`, `npm audit`, binary/bundle size, leak check.

## Phases

| Phase | Delivers | Journeys | Requirement focus |
| :---: | :--- | :--- | :--- |
| 0 | Walking skeleton | — | `REQ-TECH-SYS-*`, `RPC-001`–`007`, `DB-003`/`004`/`006`/`009`, `QA-001`–`005` |
| 1 | Auth, accounts, devices, master data, import, health-tier foundation | UJ-01, UJ-11, UJ-07.S1, UJ-06.S1 | `GOV-001`, `-003`, `-004`, `-009`, `-012`, `-013`, `-015`, `-020`; `SEC-*` |
| 2 | Schedules, epochs, allocation, learning documents | UJ-02 | `ACAD-*` (except `011`) |
| 3 | Absence cascade, kitchen, bus, care, substitutions, printouts | UJ-03, UJ-07.S2 | `OPS-*`, `SEC-007` |
| 3b | Roll call, missing-child alerts, free half-days, emergencies | UJ-09 | `SAFE-*`, `RPC-010` |
| 4 | Announcements, threads, conferences, calendar, notifications | UJ-04 | `COMM-*`, `RPC-009` |
| 5 | Tuition, QR-bills, reconciliation, accounting export | UJ-05 | `FIN-*` |
| 5b | Admissions, family changes, withdrawal | UJ-08, UJ-10 | `ADM-*`, `GOV-010`, `-011` |
| 6 | Privacy rights, documents, retention, Microsoft 365 | UJ-06 | `GOV-002`, `-005`–`-008`, `-014`, `-016`–`-019`; `DB-008` |
| 7 | Rollover, pupil lists, operations, benchmark → **v1.0** | UJ-07.S3–S5, UJ-12 | `ACAD-011`, `ADM-011`, `OPS-*`, `QA-009` |

```mermaid
flowchart LR
    P0 --> P1 --> P2 --> P3 --> P3b --> P6
    P3 --> P4 --> P6
    P3 --> P5 --> P5b --> P6 --> P7
```

## Phase Notes

**0: Walking skeleton.** Port `testdb` + `clock` first. Then build:
- the migration runner, the outbox relay and the job runner;
- `wsgrpc/v2` with the PG `TicketStore`, the blob store (`os.Root`) and the PDF writer skeleton;
- one proto service (unary + stream) → one table → one Angular page → one Playwright test;
- deployment to a 1 GB VM via the install guide.

Exit: a live delta appears in a second tab without reload; 50 concurrent writers produce no skipped `published_seq`; the leak check passes; all CI gates run.

**1: Identity and foundation.** Build order, each step usable on its own:
1. invitations + magic link + cookies + WS ticket;
2. TOTP + passkeys (staff MFA);
3. `authz` + authorization matrix test (before the first domain RPC) + master data + CSV import;
4. device pairing;
5. password;
6. Google/Microsoft;
7. account self-service.

Then the health-tier foundation that Phases 2–3 depend on: `aesgcm` with AAD, the `audit` schema, consents, emergency contacts, health profiles and the allergy-tag projection. `schulkern init` creates the school.

**2: Academics.** Schedules with `bit(10)` + `WITHOUT OVERLAPS` + `PERIOD` FK; change requests (approve/reject/withdraw, split at the effective date, fee preview); epochs, modules, the prerequisite cycle check, wishes, seeded Deferred Acceptance, fallbacks and audited moves. `SHOULD`: learning reports, support plans.

**3: Operations.** The single-transaction cascade to attendance, meals, bus and care. Kitchen view with menu/allergen matching on a paired tablet. Bus manifest with the offline vault on a home-screen-installed tablet. Care with pickup verification. Substitutions. A4 fallback prints.

**3b: Safety.** Roll call, missing-child cases and escalation, late/early pickups, proxy absences, school-defined leave rules (quota, notice, blocked dates; Fribourg defaults), pickup restrictions, emergency broadcasts with acknowledgements. `SHOULD`: evacuation, excursion mode, incidents, medication.

**4: Communication.** Announcements with RSVP, read receipts and nudges; photo-consent enforcement; preferences, digests and email (Web Push `SHOULD`); threads with quiet hours and duty bypass; conferences with exclusion constraints; child calendar; iCal.

**5: Finance.** Split contracts with Rappen splits, deposits, variable charges, credit notes; QR-bill v2.4 (Helvetica + `/Differences`, ported QR encoder); camt `.001.08` reconciliation; Banana CSV; GeBüV archive manifest + fiscal-year export. `SHOULD`: dunning, payment plans, refunds (`pain.001.001.09`), income-based tariffs, certificates.

**5b: Lifecycle.** Inquiry form, pipeline, trial days, offer, atomic acceptance; address and guardian changes with live rights invalidation; withdrawal with exit checklist.

**6: Privacy & M365.** Co-consent, DPO viewer, DSAR export, documents, the retention job, deletion requests, privacy notices. M365 via Graph behind its config flag ([ADR-17](DECISIONS.md)). The release never depends on it.

**7: Release.** Rollover wizard with re-enrollment and repetition; pupil-list export (`SHOULD`); operator CLI (`init`, `backup`/`restore`, `rotate-keys`, `revoke-all-sessions`, `export-fiscal-year`), watchdog, install guide, `UJ-12`; benchmark on `1 vCPU / 1 GB`; full manual restore. Optional external penetration test before the first school goes live.
