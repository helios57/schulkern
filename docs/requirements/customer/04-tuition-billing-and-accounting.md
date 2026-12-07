# Customer Requirements — Tuition, QR-Bills & Accounting (`REQ-CUST-FIN`)

Standards: SIX IG QR-bill v2.4 (valid 14 Nov 2026), Swiss Payment Standards `camt.05x.001.08` / `pain.001.001.09`, Art. 958f OR / GeBüV ([ADR-14](../../DECISIONS.md)).

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-001` | MUST | **Family finance view:** billing-authorised guardians see contracts, instalment plans, itemised variable charges (meals, bus, care, camps), open/overdue/paid status, payments and PDF downloads, live. |
| `REQ-CUST-FIN-002` | MUST | **Tariffs & split debtors:** tariffs by grade and half-days, sibling and scholarship reductions, and split shares per contract (e.g. 50/50 to two addresses, or tuition to A and extras to B). |
| `REQ-CUST-FIN-003` | MUST | **Variable charges:** at billing cutoff, billable meals, rides, care and event fees become draft lines for finance review before issuing. |
| `REQ-CUST-FIN-004` | MUST | **QR-bill PDF:** A4 with receipt and payment part per SIX IG v2.4 (allowed fonts, sizes and character set). `CHF`: QR-IBAN + 27-digit QRR. `EUR`: IBAN + SCOR or no reference; QR-IBAN with EUR is rejected. |
| `REQ-CUST-FIN-005` | MUST | **Type S addresses:** postal code, town and country are required; street and building number are optional (farms, *Postfach*). The UI warns when the house number is typed into the street field. Input is validated against the SIX character set. |
| `REQ-CUST-FIN-006` | MUST | **Bank reconciliation:** upload `camt.054`/`camt.053` (`.001.08`). QRR/SCOR payments match automatically (partial and overpayments included). Duplicates are skipped via `AcctSvcrRef`, and unmatched payments go to a clearing queue. |
| `REQ-CUST-FIN-007` | SHOULD | **Dunning:** configurable stages (reminder → 1st → 2nd), with a hold switch per debtor. |
| `REQ-CUST-FIN-008` | MUST | **Accounting export:** booking CSV (accounts, cost centers, VAT codes) that imports into Banana and works for any fiduciary. Bexio/Abacus adapters are `SHOULD` ([ADR-16](../../DECISIONS.md)). |
| `REQ-CUST-FIN-009` | MUST | **10-year archive (GeBüV):** issued PDFs, credit notes, camt files and export batches are stored unalterably with SHA-256 hashes in a hash-chained manifest. Integrity is checked periodically, and the procedure is documented. |
| `REQ-CUST-FIN-010` | MUST | **Credit notes & exact splits:** corrections only via *Gutschrift*/*Storno* referencing the original. Percentage splits use 5-Rappen rounding with the remainder on share 0, so shares always sum to the total. |
| `REQ-CUST-FIN-011` | MUST | **Fees & deposits:** enrollment fee and refundable deposit are invoiced on acceptance and tracked separately. The deposit is offset or refunded on exit. |
| `REQ-CUST-FIN-012` | MUST | **Pro rata & notice periods:** mid-year starts and exits are billed pro rata (day or month). The notice period sets the contractual end, and the final invoice shows the calculation. |
| `REQ-CUST-FIN-013` | SHOULD | **Credit balances & refunds:** overpayments become a credit that is offset automatically. Refunds approved with step-up produce a `pain.001.001.09` file for e-banking (no bank connection). |
| `REQ-CUST-FIN-014` | SHOULD | **Income-based tuition:** a yearly self-declaration with documents. Finance sets the tariff level for the next year. Only finance and the declaring guardian can see it, and it is deleted after retention. |
| `REQ-CUST-FIN-015` | SHOULD | **Payment plans:** an overdue amount is split into instalments with their own QR-bills. Dunning pauses while instalments are paid. |
| `REQ-CUST-FIN-016` | SHOULD | **Childcare cost certificate:** in January, a certificate of paid care costs per child for the previous calendar year (for the tax deduction). |
| `REQ-CUST-FIN-017` | COULD | **Debt collection dossier:** a PDF with debtor data, invoices and dunning history for the debt collection office (*Betreibung*). |
| `REQ-CUST-FIN-018` | COULD | **eBill:** delivery via an eBill network partner. The QR-bill PDF stays the default. |
