# Customer Requirements — Tuition, QR-Bills & Accounting (`REQ-CUST-FIN`)

**Feature** ([ADR-24](../../DECISIONS.md)): `finance`. Other features write billable lines to core `billable_lines`; `finance` consumes them, and without it they go to the `BillingSink` CSV. Standards: [ADR-14](../../DECISIONS.md), [ADR-16](../../DECISIONS.md).

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-001` | MUST | **Family finance view:** billing guardians see contracts, instalments, itemised charges, open/overdue/paid status, payments and PDFs, live. |
| `REQ-CUST-FIN-002` | MUST | **Tariffs & split debtors:** by grade and half-days, sibling and scholarship reductions, split shares per contract (50/50, or tuition to A and extras to B). Finance can set a contract's monthly amount by hand from a date, with a reason (badge next to the tariff amount, audited); the billing guardians are told (the partner school's current practice, database design, 2026-12-08: most amounts are set by hand). |
| `REQ-CUST-FIN-003` | MUST | **Variable charges:** at billing cutoff, `billable_lines` (meals, rides, care, event fees) become draft invoice lines for review. |
| `REQ-CUST-FIN-004` | MUST | **QR-bill PDF:** A4 receipt + payment part per SIX IG v2.4. `CHF`: QR-IBAN + 27-digit QRR; `EUR`: IBAN + SCOR or none (EUR + QR-IBAN is a hard stop). |
| `REQ-CUST-FIN-005` | MUST | **Type S addresses:** postal code, town, country required; street and number optional (farms, *Postfach*). Warns on a house number in the street field; text outside the SIX character set is transliterated or flagged. |
| `REQ-CUST-FIN-006` | MUST | **Bank reconciliation:** `camt.054`/`camt.053` `.001.08` upload; QRR/SCOR payments match automatically (partial and overpayments too), duplicates skipped via `AcctSvcrRef`, unmatched to a clearing queue. |
| `REQ-CUST-FIN-007` | SHOULD | **Dunning:** configurable stages (reminder → 1st → 2nd), hold per debtor. |
| `REQ-CUST-FIN-008` | MUST | **Accounting export:** booking CSV (accounts, cost centers, VAT codes) for Banana and any fiduciary; Bexio/Abacus adapters only on request ([ADR-24](../../DECISIONS.md)). |
| `REQ-CUST-FIN-009` | MUST | **10-year archive (GeBüV):** issued PDFs, credit notes, camt files and export batches stored unalterably with SHA-256 in a hash-chained manifest, checked periodically. |
| `REQ-CUST-FIN-010` | MUST | **Credit notes & exact splits:** corrections only via *Gutschrift*/*Storno*; 5-Rappen rounding with the remainder on share 0, so shares sum to the total. |
| `REQ-CUST-FIN-011` | MUST | **Fees & deposits:** enrollment fee and refundable deposit invoiced on acceptance, tracked separately, offset or refunded on exit. |
| `REQ-CUST-FIN-012` | MUST | **Pro rata & notice:** mid-year starts and exits billed pro rata (day or month); the notice period sets the end; the final invoice shows the calculation. |
| `REQ-CUST-FIN-013` | SHOULD | **Credits & refunds:** overpayments become a credit offset automatically; refunds (step-up) produce a `pain.001.001.09` file; a refund above the balance warns. |
| `REQ-CUST-FIN-014` | SHOULD | **Income-based tuition:** yearly self-declaration with documents; finance sets next year's level as a percentage of the full tariff (the partner school's current practice, database design, 2026-12-08). Visible to finance and the declaring guardian only; deleted after retention. |
| `REQ-CUST-FIN-015` | SHOULD | **Payment plans:** overdue amounts split into instalments with own QR-bills; dunning pauses meanwhile. |
| `REQ-CUST-FIN-016` | SHOULD | **Childcare cost certificate:** each January, paid care costs per child for the tax deduction: the care share of the tuition (a monthly amount finance sets on the contract, times the months paid), paid meals and, once `care` is on, paid care bookings; children above the age limit finance sets are left out (the partner school's current practice, database design, 2026-12-08). Built in Phase 3 with `finance`, because the care share comes from the tuition (owner, 2026-12-08). |
| `REQ-CUST-FIN-017` | COULD | **Debt collection dossier:** debtor data, invoices and dunning history as PDF for the *Betreibung* office. |
| `REQ-CUST-FIN-018` | COULD | **eBill:** via an eBill network partner; the QR-bill PDF stays default. |
