# Customer Requirements: Tuition Contracts, Swiss QR-Bill & Accounting

Each requirement carries a unique identifier (`REQ-CUST-FIN-*`) referenced by User Journeys (`UJ-*`) and E2E tests.

---

## 1. Tuition Contracts, Split Billing & Parent Finance Portal

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-001` | MUST | **Transparent Parent Finance Overview:** Billing-authorized guardians view active tuition contracts, installment schedules (monthly, quarterly, semi-annual, annual), itemized variable charges (billable meals, bus subscriptions, after-school/holiday care, camps), open/overdue/paid statuses, incoming payments, and 1-click PDF invoice downloads—updated live without page reload. |
| `REQ-CUST-FIN-002` | MUST | **Tariffs, Discounts & Split-Debtor Contracts:** Finance administration configures grade/half-day tuition tariffs, sibling discounts, scholarship/income reductions, and **split-debtor shares** (e.g., 50% Mother / 50% Father at separate addresses, or base tuition to Debtor A and variable care/meals to Debtor B). |
| `REQ-CUST-FIN-003` | MUST | **Automated Variable Charge Aggregation:** At each billing run cutoff, billable meals, bus rides, after-school care hours, and event contributions are collected into draft invoice lines for finance review before finalization and issuance. |

---

## 2. Swiss QR-Bill Compliance (SIX IG v2.3 / v2.4)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-004` | MUST | **Norm-Compliant Swiss QR-Bill PDF (SIX IG 2.4):** Every finalized invoice generates a print- and e-banking-ready A4 PDF with perforated receipt + payment part conforming strictly to **SIX Implementation Guidelines QR-bill v2.4** (effective 14 Nov 2026): `CHF` invoices use the school's `QR-IBAN` + 27-digit `QRR`; optional `EUR` invoices use standard `IBAN` + ISO 11649 `SCOR`. |
| `REQ-CUST-FIN-005` | MUST | **Type S Structured Addresses (Including Rural Swiss Addresses):** Creditor and debtor addresses are stored and encoded strictly as **Type S** structured fields (`street`, `building_number`, `postal_code`, `town`, `country_code`). Valid Swiss addresses without a house number (rural hamlets/farms such as *«Hofmatt»* or *Postfach*) are fully supported without artificial placeholder errors, while preventing combined `"Street 12"` entry errors via smart UI hints. |

---

## 3. ISO 20022 Bank Reconciliation & Swiss Accounting Adapters

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-006` | MUST | **Automated `camt.054` / `camt.053` Reconciliation:** Finance staff upload ISO 20022 `camt.054` (collective QR batch breakdowns) and `camt.053` XML bank statements. Payments with valid `QRR`/`SCOR` match automatically to invoices/installments (handling partial payments and overpayments), duplicate imports are rejected idempotently via bank `AcctSvcrRef`, and unmatched transfers appear in a manual clearing queue. |
| `REQ-CUST-FIN-007` | SHOULD | **Configurable Dunning Workflow (`Mahnwesen`):** Overdue invoices progress through configurable reminder stages (friendly reminder → 1st dunning → 2nd dunning) with per-debtor pause/hold switches for families in active payment-plan discussions. |
| `REQ-CUST-FIN-008` | MUST | **Swiss Fiduciary Exports (Bexio, Abacus, Banana):** Finance exports finalized invoices, payments, cost centers, and VAT codes cleanly to **Bexio** (OAuth2 REST via `auth.bexio.com`), **Abacus** (`AbaConnect` XML/ZIP including PDF vouchers), and **Banana Accounting** (Swiss SME chart-of-accounts import table). |
| `REQ-CUST-FIN-009` | MUST | **10-Year Immutable Financial Archive (Art. 958f OR / GeBüV):** Issued invoice PDFs, credit notes, imported `camt` XML files, and accounting export batches are retained unalterably with cryptographic integrity hashes for at least **10 years** past fiscal year-end. |
| `REQ-CUST-FIN-010` | MUST | **Formal Credit Notes (`Gutschrift` / `Storno`) & Exact 5-Rappen Split Rounding:** Because finalized invoices cannot be overwritten under GeBüV, finance staff can issue formal full or partial credit/reversal notes (`Stornorechnung` / `Gutschrift`) referencing the original invoice, automatically adjusting open debtor balances and accounting exports. Percentage splits (e.g., 50%/50% shared-custody contracts) apply deterministic Swiss 5-Rappen rounding so split invoices always sum to the exact contract total without Rappen drift. |
