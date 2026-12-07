# User Journey `UJ-05`: Split-Household Tuition, SIX IG 2.4 QR-Billing & `camt.054` Reconciliation

- **Actors:** `UP-08` (Finance Thomas), `UP-01` (Parent Mirjam), `UP-02` (separated parents Reto & Sandra)
- **Requirements:** `REQ-CUST-FIN-001` – `REQ-CUST-FIN-018`, `REQ-CUST-COMM-010`, `REQ-TECH-DB-006`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-006`, `REQ-TECH-RPC-005`
- **Preconditions:**
  1. Creditor: `QR-IBAN` `CH44 3199 9123 0008 8901 2`, 6-digit QR participant prefix, Type S address.
  2. Keller (`UP-01`): single debtor (*Seefeldstrasse 42, 8008 Zürich*), 10% sibling discount on child 2, monthly instalments plus meal/bus/care lines.
  3. Wyss (`UP-02`): 50/50 `tuition_contract` for Mael. Reto: `street = "Hofmatt"`, `building_number = NULL`, `postal_code = "3550"`, `town = "Langnau im Emmental"`, `country_code = "CH"`. Sandra: `"Bernstrasse"`, `"8"`, `"3600"`, `"Thun"`, `"CH"`.

## Scenarios

### `UJ-05.S1` — Charge Aggregation, Split Invoices & QR-Bill PDF
1. **Action:** `UP-08` runs October billing, reviews drafts (Leo's post-cutoff meal from `UJ-03.S2` before waiver, Mael's 50/50 split, weekday bus charges), clicks *Finalize & Issue*.
2. **Expected:**
   - One invoice each for `UP-01`, Reto, Sandra, each with a 27-digit mod-10 `QRR`.
   - A4 PDFs archived immutably, `sha256` recorded.
   - Reto's QR payload: `SPC` / `0200` / `S`, `StrtNm` `Hofmatt`, empty `BldgNb`, `PstCd` `3550`, `TwnNm` `Langnau im Emmental`, `Ctry` `CH`, `CHF`, type `QRR`; passes SIX IG 2.4 validation.
   - Live: Reto sees only his 50% invoice, Sandra only hers.

### `UJ-05.S2` — `camt.054` Batch, Partial Payment & Unmatched Queue
1. **Action:** `UP-08` uploads a `camt.054.001.08` with one `<Ntry>` and 3 `<TxDtls>`:
   - Tx 1: full payment, `UP-01`'s October `QRR` (`AcctSvcrRef = "BANK-REF-001"`).
   - Tx 2: 60% of Reto's October `QRR` (`"BANK-REF-002"`).
   - Tx 3: `NON` transfer, text `"Schulgeld Mael Oma"` (`"BANK-REF-003"`).
2. **Expected:** Tx 1 → `PAID`, `UP-01`'s open finance screen turns green without reload. Tx 2 → `PARTIALLY_PAID` with exact remaining balance. Tx 3 → clearing queue; `UP-08` assigns it to Sandra's open invoice in 2 clicks.

### `UJ-05.S3` — Accounting Export (Banana CSV; Bexio/Abacus When Built)
1. **Action:** `UP-08` exports October bookings as Banana CSV (UTF-8, Swiss SME chart of accounts). If built: also to a local Bexio OAuth2 + REST test server and as Abacus `AbaConnect` XML.
2. **Expected:** Each export validates against its schema and records an immutable batch digest.

### `UJ-05.S4` — 5-Rappen Split Remainder & *Gutschrift*
1. **Action:** Mael's net monthly contract is `CHF 1'000.05` (`100005` Rappen), split 50/50: Reto (`fr-CH`), Sandra (`de-CH`).
2. **Expected:** Primary share `CHF 500.05` (`50005`, French labels), secondary `CHF 500.00` (`50000`, German labels); sum `100005`.
3. **Action:** `UP-08` issues a partial *Gutschrift* of `CHF 45.00` on `UP-01`'s finalized camp fee invoice.
4. **Expected:** Original PDF unchanged in the 10-year archive. A linked immutable credit note PDF lowers `UP-01`'s balance live and exports as a reversing voucher.

### `UJ-05.S5` — Income-Based Tuition Declaration
1. **Action:** Sandra uploads her tax assessment PDF and declares her income band. `UP-08` reviews (step-up re-auth) and sets tariff *C* from `2027-08-16`.
2. **Expected:** Visible to finance and Sandra only, not Reto. The 2027/28 tariff preview changes for Sandra's 50% only. Decision in the admin audit trail. The retention job deletes the document after the retention period.

### `UJ-05.S6` — Payment Plan Pauses Dunning, then Debt Collection Export
1. **Action:** Reto's October invoice is 30 days overdue (*1st dunning*). `UP-08` agrees a 3-instalment plan; Reto misses instalment 2.
2. **Expected:** 3 new QR-bills (new QRRs, linked to the original); dunning on the original paused. The missed instalment resumes dunning at the next stage. After the final stage `UP-08` exports a debt collection dossier PDF (`REQ-CUST-FIN-017`).

### `UJ-05.S7` — Annual Childcare Cost Certificate
1. **Action:** On `2027-01-10`, `UP-01` downloads the 2026 childcare certificate.
2. **Expected:** Only paid *Hort* and holiday care for 2026, per child (Leo); no tuition, meals or bus. Matches payment allocations to the Rappen. In `UP-01`'s language.

### `UJ-05.S8` — Overpayment Credit & `pain.001` Refund
1. **Action:** `camt.054` pays CHF 1'250.00 on a CHF 1'200.00 invoice (QRR match).
2. **Expected:** Invoice `PAID`; CHF 50.00 credit, offset on the next invoice. On payout request `UP-08` approves (step-up re-auth); a `pain.001.001.09` file passes Swiss Payment Standards schema validation; a payout voucher is recorded.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-05.E1` | Same `camt.054` uploaded again (or `camt.053` with the same `AcctSvcrRef`s). | `UNIQUE (bank_account_id, acct_svcr_ref)`: `0 new bookings, 3 duplicates skipped`. |
| `UJ-05.E2` | `EUR` invoice with `QR-IBAN` + `QRR`. | Rejected by service and DB constraint; `EUR` needs `IBAN` + ISO 11649 `SCOR` or `NON`. |
| `UJ-05.E3` | `UP-09` or `UP-08` overwrites or deletes a finalized invoice PDF within 10 years (GeBüV). | `PERMISSION_DENIED`; correct only via *Gutschrift* / *Stornorechnung*. |
| `UJ-05.E4` | Reto: `GET /api/v1/invoices/{sandras_invoice_id}/qr.pdf`. | HTTP 403 (`guardian_id` not on Sandra's `billing_account`). |
| `UJ-05.E5` | Valid-checksum `QRR` matching no invoice. | Clearing queue, reason `UNKNOWN_REFERENCE`; never auto-assigned. |
| `UJ-05.E6` | Finance adds info-only father `UP-14` Daniel as debtor without his acceptance. | Warning *"no accepted contract share"*; `UP-08` can proceed with a reason (e.g. court order), shown as a badge on the contract and in the audit trail. |
| `UJ-05.E7` | `pain.001` refund above the credit balance. | Warning with the balance; `UP-08` overrides with a reason and step-up, or reduces the amount. |
| `UJ-05.E8` | Two concurrent billing runs (two tabs). | Second gets `ALREADY_EXISTS` (advisory lock per billing period); no duplicate invoices or QRRs. |
| `UJ-05.E9` | Debtor opted in to eBill via the optional adapter (`REQ-CUST-FIN-018`, test server). | Delivered via adapter; QR-bill PDF still generated and archived; on failure the PDF goes by email. |
