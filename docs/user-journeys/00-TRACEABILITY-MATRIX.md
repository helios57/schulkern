# Master Traceability Matrix (`UP` ↔ `REQ` ↔ `UJ` ↔ E2E Specs)

This matrix guarantees **zero untested requirements** and **zero orphan code**. During implementation, every row below maps directly to an automated Playwright E2E spec (`e2e/uj-0X-*.spec.ts`) and Go `testdb` integration test.

---

## 1. Customer Requirements Coverage (`REQ-CUST-*`)

| Requirement ID | Summary | Primary Personas | Verified in Journey Step(s) | Planned E2E Spec |
| :--- | :--- | :--- | :--- | :--- |
| `REQ-CUST-ACAD-001` | Multi-child switcher & overview | `UP-01` | `UJ-01.S1`, `UJ-02.S1` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-002` | Separated / shared-custody academic visibility | `UP-02` | `UJ-03.S3`, `UJ-04.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-ACAD-003` | 10 half-days model & `>= 5` rule | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E1` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-004` | Schedule change request & approval workflow | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E5` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-005` | Conflict/fee preview & seamless `daterange` split | `UP-01`, `UP-09` | `UJ-02.S1`, `UJ-02.E2` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-006` | 6-epoch academic year lifecycle | `UP-09` | `UJ-02.S2` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-007` | Module catalog & cycle-free prerequisite DAG | `UP-04`, `UP-09` | `UJ-02.S2`, `UJ-02.E3` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-008` | Ranked epoch preference submission | `UP-03`, `UP-01` | `UJ-02.S2`, `UJ-02.E4` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-009` | Fair capacity allocation & live publication | `UP-09`, `UP-03`, `UP-04` | `UJ-02.S2` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-010` | Self-directed modules (`Eigenmodule`) workflow | `UP-03`, `UP-04` | `UJ-02.S3` | `e2e/uj-02-schedules-epochs.spec.ts` |
| `REQ-CUST-ACAD-011` | School year rollover wizard (`Schuljahreswechsel`) | `UP-09`, `UP-03` | `UJ-07.S3` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-OPS-001` | One-tap child absence submission | `UP-01` | `UJ-03.S1`, `UJ-03.E2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-002` | Atomic 5-way live absence cascade (0 reload) | `UP-01`, `UP-04`..`UP-07` | `UJ-03.S1`, `UJ-03.E4` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-003` | Recurring meal subscriptions & day overrides | `UP-01`, `UP-05` | `UJ-03.S1`, `UJ-03.S2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-004` | Meal cutoff vs. billable flag + Kulanz waiver | `UP-01`, `UP-05`, `UP-08` | `UJ-03.S2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-005` | Privacy-minimized live kitchen tablet view | `UP-05` | `UJ-03.S1`, `UJ-03.E1`, `UJ-06.S1` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-006` | Bus routes, stops & alternating custody stops | `UP-02`, `UP-06`, `UP-09` | `UJ-03.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-007` | Single-ride bus exceptions | `UP-01`, `UP-06` | `UJ-03.S1`, `UJ-03.E2` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-008` | Driver live manifest & offline dead-zone check-in | `UP-06` | `UJ-03.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-009` | Active-trip-only emergency phone visibility | `UP-06` | `UJ-03.S3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-010` | Care (`Hort`/holiday) capacities & waitlists | `UP-01`, `UP-07` | `UJ-03.S1`, `UJ-03.S4` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-011` | Care check-out & authorized pickup verification | `UP-07`, `UP-09` | `UJ-03.S4`, `UJ-03.E3` | `e2e/uj-03-absence-cascade.spec.ts` |
| `REQ-CUST-OPS-012` | Date-bounded staff substitution (`Stellvertretung`) | `UP-09`, `UP-04` | `UJ-07.S2`, `UJ-07.E2` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-COMM-001` | Announcements, structured RSVP & read-receipt nudge | `UP-04`, `UP-01`, `UP-02` | `UJ-04.S1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-002` | Excursions, project weeks & camps (`Klassenlager`) | `UP-04`, `UP-01`, `UP-03` | `UJ-04.S1`, `UJ-04.S2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-003` | Structured 1:1 threads (no group-chat chaos) | `UP-01`, `UP-04` | `UJ-04.S2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-004` | Teacher Quiet Hours + active-duty emergency bypass | `UP-01`, `UP-04`, `UP-07` | `UJ-04.S2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-005` | Dual Portal + privacy-redacted SMTP delivery | `UP-01`, `UP-02` | `UJ-04.S1`, `UJ-03.E1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-006` | Collision-free teacher & sibling conference booking | `UP-01`, `UP-04` | `UJ-04.S3`, `UJ-04.E1` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-007` | Separated parents conference booking & cancellation | `UP-02`, `UP-04` | `UJ-04.S3` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-008` | Unified 8-source live child calendar | `UP-01`, `UP-03` | `UJ-02.S2`, `UJ-03.S1`, `UJ-04.S4` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-009` | Revocable privacy-safe `.ics` calendar feed | `UP-01` | `UJ-04.S4`, `UJ-04.E2` | `e2e/uj-04-comms-calendar.spec.ts` |
| `REQ-CUST-COMM-010` | Swiss `i18n` (`de-CH`/`fr-CH`/`it-CH`/`en`) & SMTP bounce alert | `UP-02`, `UP-09` | `UJ-05.S4`, `UJ-07.S1` | `e2e/uj-07-import-rollover.spec.ts` |
| `REQ-CUST-FIN-001` | Live parent finance overview & PDF download | `UP-01`, `UP-02` | `UJ-05.S1`, `UJ-05.S2`, `UJ-05.E4` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-002` | Tariffs, discounts & split-debtor contracts | `UP-08`, `UP-02` | `UJ-05.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-003` | Automated variable meal/bus/care billing lines | `UP-08` | `UJ-05.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-004` | Norm-compliant Swiss QR-bill PDF (SIX IG 2.4) | `UP-08`, `UP-01`, `UP-02` | `UJ-05.S1`, `UJ-05.E2` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-005` | Type S structured addresses (incl. no-house-number) | `UP-02`, `UP-08` | `UJ-05.S1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-006` | `camt.054`/`053` auto-reconciliation & `AcctSvcrRef` dedup | `UP-08`, `UP-01`, `UP-02` | `UJ-05.S2`, `UJ-05.E1` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-007` | Configurable dunning workflow with hold switch | `UP-08` | `UJ-05.S2` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-008` | Bexio, Abacus (`AbaConnect`) & Banana exports | `UP-08` | `UJ-05.S3` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-009` | 10-year immutable GeBüV financial archive | `UP-08`, `UP-09` | `UJ-05.S1`, `UJ-05.E3` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-FIN-010` | Credit notes (`Gutschrift`) & 5-Rappen split rounding | `UP-08`, `UP-02` | `UJ-05.S4` | `e2e/uj-05-tuition-qrbill.spec.ts` |
| `REQ-CUST-GOV-001` | Invite-only onboarding, 5 login methods & staff MFA | `UP-01`..`UP-10` | `UJ-01.S1`..`UJ-01.S4`, `UJ-01.E1`..`E5` | `e2e/uj-01-auth-onboarding.spec.ts` |
| `REQ-CUST-GOV-002` | Encrypted student document repository & audit | `UP-04`, `UP-01`, `UP-09` | `UJ-06.S3` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-003` | Prioritized emergency contacts | `UP-01`, `UP-04`, `UP-06` | `UJ-03.S3`, `UJ-06.S1` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-004` | Granular health consent & Art. 16 ZGB OS co-consent | `UP-01`, `UP-03` | `UJ-06.S1`, `UJ-06.S2`, `UJ-06.E4` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-005` | Art. 4 DSV read/write audit & Art. 25/28 nDSG export | `UP-10`, `UP-01` | `UJ-06.S1`, `UJ-06.S3`, `UJ-06.E2` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-006` | Strict `OS`-only + consent gate for Microsoft 365 | `UP-03`, `UP-09` | `UJ-06.S2`, `UJ-06.E4` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-007` | Async OS Class Team lifecycle, archive & withdrawal | `UP-09`, `UP-03`, `UP-04` | `UJ-06.S2` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-008` | Strict M365 data minimization on Swiss tenant | `UP-03`, `UP-10` | `UJ-06.S2` | `e2e/uj-06-privacy-m365.spec.ts` |
| `REQ-CUST-GOV-009` | Day-1 CSV dry-run validation & bulk onboarding | `UP-09` | `UJ-07.S1`, `UJ-07.E1` | `e2e/uj-07-import-rollover.spec.ts` |

---

## 2. Technical Requirements Coverage (`REQ-TECH-*`)

| Technical ID | Summary | Verified By |
| :--- | :--- | :--- |
| `REQ-TECH-SYS-001`..`006` | `< 40 MB` idle RSS, single static binary, stdlib-first dependency gate, `< 100 KB` gzipped bundle, streaming I/O, Protobuf `BYTEA` & integer Rappen | CI Build/Size Gate + `UJ-05.S4` + Phase 7 1-vCPU/1-GB Load Suite |
| `REQ-TECH-RPC-001`..`008` | `NgGoRPC v2.0.0`, `WINDOW_UPDATE` + byte limits, WebTransport fallback, `nggorpc/multi-tab`, `resilientStream`, Zoneless Signals, graceful shutdown, `320 px` UX & `i18n` | `UJ-01.S4`, `UJ-03.E4`, `UJ-07.S1` + Chaos Suite (`e2e/chaos.spec.ts`) |
| `REQ-TECH-DB-001`..`007` | PG18 `WITHOUT OVERLAPS` + deferrable `PERIOD` FKs, `bit(10)` & GiST constraints, commit-ordered outbox, native job queue, `InTenantTx` `FORCE RLS`, pure-Go PDF/XML/iCal, `processed_commands` | `UJ-02.E1`..`E5`, `UJ-03.E4`, `UJ-04.E1`, `UJ-05.S1`..`S4`, `UJ-06.E3`, `UJ-07.E1` |
| `REQ-TECH-SEC-001`..`008` | In-house `lernja` auth/OAuth2/PKCE (`m=19MiB`), staff MFA, PG `TicketStore` + `1008` revocation, CSRF & iCal hashing, `AES-GCM+AAD`, separated Art. 4 DSV hash chain, WebCrypto bus cache, HTTP `CSP`/`HSTS` | `UJ-01.S1`..`E5`, `UJ-03.S3`, `UJ-04.E2`, `UJ-06.E1`..`E2` |
| `REQ-TECH-QA-001`..`007` | Zero-mock/zero-bypass `testdb` + `clock.Clock`, 100% merged Go + V8 coverage, 1:1 `UJ-*` E2E tags, Toxiproxy chaos, `goroutineleak` + hub gauge checks, backup/restore, `axe-core` & PII gate | Enforced on every Pull Request in CI |
