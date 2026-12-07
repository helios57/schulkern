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
| `REQ-CUST-FIN-004` | MUST | **Norm-Compliant Swiss QR-Bill PDF (SIX IG 2.4):** Every finalized invoice generates a print- and e-banking-ready A4 PDF with perforated receipt + payment part conforming strictly to **SIX Implementation Guidelines QR-bill v2.4** (valid from 14 Nov 2026; v2.3 remains accepted by banks until Nov 2027): `CHF` invoices use the school's `QR-IBAN` + 27-digit `QRR`; optional `EUR` invoices use standard `IBAN` + ISO 11649 `SCOR`. |
| `REQ-CUST-FIN-005` | MUST | **Type S Structured Addresses (Including Rural Swiss Addresses):** Creditor and debtor addresses are stored and encoded strictly as **Type S** structured fields (`street`, `building_number`, `postal_code`, `town`, `country_code`). Valid Swiss addresses without a house number (rural hamlets/farms such as *«Hofmatt»* or *Postfach*) are fully supported without artificial placeholder errors, while preventing combined `"Street 12"` entry errors via smart UI hints. |

---

## 3. ISO 20022 Bank Reconciliation & Swiss Accounting Adapters

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-006` | MUST | **Automated `camt.054` / `camt.053` Reconciliation:** Finance staff upload ISO 20022 `camt.054` (collective QR batch breakdowns) and `camt.053` XML bank statements. Payments with valid `QRR`/`SCOR` match automatically to invoices/installments (handling partial payments and overpayments), duplicate imports are rejected idempotently via bank `AcctSvcrRef`, and unmatched transfers appear in a manual clearing queue. |
| `REQ-CUST-FIN-007` | SHOULD | **Configurable Dunning Workflow (`Mahnwesen`):** Overdue invoices progress through configurable reminder stages (friendly reminder → 1st dunning → 2nd dunning) with per-debtor pause/hold switches for families in active payment-plan discussions. |
| `REQ-CUST-FIN-008` | MUST | **Accounting Export:** Finance exports finalized invoices, credit notes and payments with accounts, cost centers and VAT codes as a booking CSV that imports directly into **Banana Accounting** and can be processed by any fiduciary. Direct adapters for **Bexio** (OAuth2 REST) and **Abacus** (`AbaConnect` XML) are `SHOULD` and are built when a partner school uses them ([D-14](../../DECISIONS.md)). |
| `REQ-CUST-FIN-009` | MUST | **10-Year Immutable Financial Archive (Art. 958f OR / GeBüV):** Issued invoice PDFs, credit notes, imported `camt` XML files, and accounting export batches are retained unalterably with cryptographic integrity hashes for at least **10 years** past fiscal year-end. |
| `REQ-CUST-FIN-010` | MUST | **Formal Credit Notes (`Gutschrift` / `Storno`) & Exact 5-Rappen Split Rounding:** Because finalized invoices cannot be overwritten under GeBüV, finance staff can issue formal full or partial credit/reversal notes (`Stornorechnung` / `Gutschrift`) referencing the original invoice, automatically adjusting open debtor balances and accounting exports. Percentage splits (e.g., 50%/50% shared-custody contracts) apply deterministic Swiss 5-Rappen rounding so split invoices always sum to the exact contract total without Rappen drift. |

---

## 4. Fees, Deposits, Refunds & Family Financial Situations

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-FIN-011` | MUST | **Enrollment Fees & Deposits (`Einschreibegebühr` / `Kaution`):** Finance configures one-time enrollment fees and refundable deposits. They are invoiced on contract acceptance, tracked separately from tuition, and deposits are offset against the final invoice or refunded on exit. |
| `REQ-CUST-FIN-012` | MUST | **Mid-Year Entry & Exit (Pro-Rata & Notice Periods):** Contracts that start or end during the year are billed pro rata by day or month (configurable). Exits respect the contractual notice period (e.g. 3 months to the end of a semester), and the final invoice shows the calculation transparently. |
| `REQ-CUST-FIN-013` | SHOULD | **Overpayments, Credit Balances & Refunds:** Overpayments become a credit balance on the billing account and are offset automatically against the next invoice. On request or exit, finance approves a refund, and the system generates an ISO 20022 `pain.001` credit transfer file for upload to e-banking (Schulkern never connects to a bank directly). |
| `REQ-CUST-FIN-014` | SHOULD | **Income-Based Tuition (`Einkommensabhängiges Schulgeld`):** Families can submit an income self-declaration with supporting documents (tax assessment) during a yearly window. Finance assigns the tariff level, effective for the following school year. Declarations are visible only to finance and the billing-authorised guardians, and are deleted after the configured retention. |
| `REQ-CUST-FIN-015` | SHOULD | **Payment Plans & Deferrals:** Finance can agree individual payment plans (split an overdue amount into instalments with their own QR-bills) that automatically pause dunning for the covered invoices while instalments are paid on time. |
| `REQ-CUST-FIN-016` | SHOULD | **Annual Childcare Cost Certificate (`Bescheinigung Betreuungskosten`):** In January, guardians can download a certificate of paid after-school and holiday care costs for the previous calendar year (per billing account and child), usable for the Swiss tax deduction of third-party childcare costs. |
| `REQ-CUST-FIN-017` | COULD | **Debt Collection Handover (`Betreibung`):** After the final dunning stage, finance can export a debt collection dossier (debtor data, invoices, dunning history) as a PDF for manual submission to the debt collection office. |
| `REQ-CUST-FIN-018` | COULD | **eBill Delivery:** Optional delivery of invoices to the Swiss eBill network through a configured network partner adapter; QR-bill PDF delivery remains the default. |
