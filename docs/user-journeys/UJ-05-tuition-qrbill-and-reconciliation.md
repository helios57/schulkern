# User Journey `UJ-05`: Split-Household Tuition, SIX IG 2.4 QR-Billing & `camt.054` Reconciliation

- **Actors:** `UP-08` (Finance Thomas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra)
- **Requirements:** `REQ-CUST-COMM-010`, `REQ-CUST-FIN-001`–`REQ-CUST-FIN-010`, `REQ-CUST-FIN-013`–`REQ-CUST-FIN-018`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-006`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-006`, `REQ-TECH-SEC-010`
- **Features:** `finance` for every step; meal, bus and care lines come from core `billable_lines` and appear only if those features are on.
- **Preconditions:**
  1. Creditor QR-IBAN `CH44 3199 9123 0008 8901 2`, 6-digit participant prefix, Type S address.
  2. Keller (`UP-01`): single debtor (*Seefeldstrasse 42, 8008 Zürich*), 10 % sibling discount, monthly instalments plus meal/bus/care lines.
  3. Wyss: 50/50 contract for Mael. Reto: `Hofmatt` (no building number), `3550 Langnau im Emmental`. Sandra: `Bernstrasse 8`, `3600 Thun`.

## Scenarios

### `UJ-05.S1` — Charge Aggregation, Split Invoices & QR-Bill PDF
1. **Action:** `UP-08` runs October billing, reviews drafts (Leo's meals without the one waived in `UJ-03.S2`, Mael's split, bus charges) and issues them.
2. **Expected:** One invoice each for `UP-01`, Reto and Sandra with its own 27-digit QRR; A4 PDFs archived with `sha256`. Reto's payload (Type `S`, `StrtNm Hofmatt`, empty `BldgNb`, `CHF`, `QRR`) passes SIX IG 2.4 validation. Each parent sees only their own invoice.

### `UJ-05.S2` — `camt.054` Batch, Partial Payment & Unmatched Queue
1. **Action:** `UP-08` uploads a `camt.054.001.08`: full payment of `UP-01`'s QRR (`BANK-REF-001`), 60 % of Reto's (`BANK-REF-002`), and a reference-less transfer *"Schulgeld Mael Oma"* (`BANK-REF-003`).
2. **Expected:** `UP-01`'s invoice turns `PAID` on her open screen; Reto's is `PARTIALLY_PAID` with the exact rest; the third waits in the clearing queue and `UP-08` assigns it to Sandra's invoice in 2 clicks.

### `UJ-05.S3` — Accounting Export (Banana CSV)
1. **Action:** `UP-08` exports October bookings as Banana CSV (UTF-8, Swiss SME chart of accounts).
2. **Expected:** Valid Banana import; batch digest recorded. Other accounting adapters bring their own test when built.

### `UJ-05.S4` — 5-Rappen Split Remainder & *Gutschrift*
1. **Action:** Mael's contract is `CHF 1'000.05` per month, split 50/50 (Reto `fr-CH`, Sandra `de-CH`). `UP-08` then issues a `CHF 45.00` *Gutschrift* on `UP-01`'s finalized camp invoice.
2. **Expected:** Reto `CHF 500.05` (French labels), Sandra `CHF 500.00` (German); sum `100005` Rappen. The camp PDF is unchanged; a linked credit note lowers `UP-01`'s balance live and exports as a reversing voucher.

### `UJ-05.S5` — Income-Based Tuition Declaration
1. **Action:** Sandra uploads her tax assessment and declares her income band; `UP-08` reviews it (step-up) and sets tariff *C* from `2027-08-16`.
2. **Expected:** Visible to finance and Sandra only. The 2027/28 preview changes only Sandra's share. Decision audited; the document is deleted at the end of its retention.

### `UJ-05.S6` — Payment Plan Pauses Dunning, then Debt Collection Export
1. **Action:** Reto's October invoice is 30 days overdue. `UP-08` agrees a 3-instalment plan; Reto misses instalment 2.
2. **Expected:** 3 linked QR-bills; dunning on the original pauses, then resumes at the next stage after the miss. After the last stage `UP-08` exports a debt-collection dossier PDF (`REQ-CUST-FIN-017`).

### `UJ-05.S7` — Annual Childcare Cost Certificate
1. **Action:** On `2027-01-10`, `UP-01` downloads the 2026 childcare certificate.
2. **Expected:** Only paid *Hort* and holiday care for Leo in 2026, matching payments to the Rappen, in her language.

### `UJ-05.S8` — Overpayment Credit & `pain.001` Refund
1. **Action:** A `camt.054` pays `CHF 1'250.00` on a `CHF 1'200.00` invoice; `UP-01` asks for a payout; `UP-08` approves (step-up).
2. **Expected:** Invoice `PAID` with `CHF 50.00` credit; a `pain.001.001.09` file that passes the Swiss Payment Standards schema; a payout voucher.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-05.E1` | The same `camt.054` again (or a `camt.053` with the same `AcctSvcrRef`s). | *0 new bookings, 3 duplicates skipped*. |
| `UJ-05.E2` | `EUR` invoice with QR-IBAN + QRR. | Hard stop (bank format); the form offers IBAN with `SCOR` or no reference. |
| `UJ-05.E3` | `UP-08` or `UP-09` tries to overwrite or delete a finalized invoice PDF. | `PERMISSION_DENIED` (GeBüV); *Gutschrift* or *Storno* offered. |
| `UJ-05.E4` | Reto requests Sandra's QR-bill PDF by URL. | HTTP 403. |
| `UJ-05.E5` | A valid QRR that matches no invoice. | Clearing queue, `UNKNOWN_REFERENCE`; never auto-assigned. |
| `UJ-05.E6` | `UP-08` adds info-only father `UP-14` as debtor without his acceptance. | Warning *"no accepted contract share"*; `UP-08` proceeds with a reason (badge, audit). |
| `UJ-05.E7` | Refund above the credit balance. | Warning with the balance; `UP-08` overrides with reason and step-up, or lowers the amount. |
| `UJ-05.E8` | Two billing runs for one period start at once. | The second gets `ALREADY_EXISTS`; no duplicate invoices or QRRs. |
| `UJ-05.E9` | A debtor uses eBill via the optional adapter (`REQ-CUST-FIN-018`, test server). | Delivered via the adapter; PDF still archived; on failure the PDF goes by email. |
