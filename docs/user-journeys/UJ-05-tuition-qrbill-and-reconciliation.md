# User Journey `UJ-05`: Split-Household Tuition, SIX IG 2.4 QR-Billing & `camt.054` Reconciliation

- **Primary Actors:** `UP-08` (Finance Admin Thomas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra)
- **Covered Customer Requirements:** `REQ-CUST-FIN-001` – `REQ-CUST-FIN-010`, `REQ-CUST-COMM-010`
- **Covered Technical Requirements:** `REQ-TECH-DB-006`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-006`, `REQ-TECH-RPC-005`

---

## Preconditions (Test Seed)
1. School creditor profile configured with Swiss `QR-IBAN` (`CH44 3199 9123 0008 8901 2`), 6-digit BESR/QR participant prefix, and Type S school address.
2. **Keller family (`UP-01`):** 100% single debtor (*Seefeldstrasse 42, 8008 Zürich*), sibling discount 10% on second child, monthly installments + variable meal/bus/care lines.
3. **Wyss separated parents (`UP-02`):** 50% / 50% split `tuition_contract` for Mael:
   - Debtor A (Reto): Rural Type S address **`street = "Hofmatt"`, `building_number = NULL`, `postal_code = "3550"`, `town = "Langnau im Emmental"`, `country_code = "CH"`**.
   - Debtor B (Sandra): Type S address `street = "Bernstrasse"`, `building_number = "8"`, `postal_code = "3600"`, `town = "Thun"`, `country_code = "CH"`.

---

## Happy-Path Scenarios

### `UJ-05.S1` — Variable Charge Aggregation, Split Invoice Issuance & SIX IG 2.4 QR-Bill PDF
1. **Action:** `UP-08` runs the October billing cycle, reviews draft lines (including Leo's billable post-cutoff meal from `UJ-03.S2` before waiver, Mael's 50%/50% tuition split, and weekday-assigned bus charges), and clicks *Finalize & Issue*.
2. **Expected System & PDF Verification:**
   - Generates distinct invoices and 27-digit mod-10 `QRR` numbers for `UP-01`, `UP-02` Reto, and `UP-02` Sandra.
   - Pure-Go PDF generator produces A4 PDFs stored in the content-addressed immutable archive (`sha256` recorded).
   - **SIX IG 2.4 Payload Validation:** Reto's QR payload encodes `SPC` / `0200` / `S` (Type S structured address) with `Hofmatt` in `StrtNm`, empty `BldgNb` line, `3550` in `PstCd`, `Langnau im Emmental` in `TwnNm`, `CH` in `Ctry`, `CHF` currency, `QRR` type, and valid 27-digit QRR—passing strict SIX v2.4 schema rules without errors.
   - **Strict Debtor Isolation:** Reto's portal updates live with *only* his 50% invoice; Sandra sees *only* her 50% invoice.

### `UJ-05.S2` — `camt.054` Collective Batch Import, Partial Payment & Unmatched Queue
1. **Action:** `UP-08` uploads a `camt.054.001.08` XML file containing a collective QR batch (`<Ntry>`) with 3 `<TxDtls>` transactions:
   - Tx 1: Full payment of `UP-01`'s October `QRR` (`AcctSvcrRef = "BANK-REF-001"`).
   - Tx 2: Partial payment (60%) of Reto's October `QRR` (`AcctSvcrRef = "BANK-REF-002"`).
   - Tx 3: Unreferenced `NON` bank transfer with free-text `"Schulgeld Mael Oma"` (`AcctSvcrRef = "BANK-REF-003"`).
2. **Expected Live Result:**
   - Tx 1 marks `UP-01`'s invoice `PAID` (`UP-01`'s open finance screen turns green **live without reload**).
   - Tx 2 marks Reto's invoice `PARTIALLY_PAID` with exact remaining balance.
   - Tx 3 lands in `UP-08`'s manual clearing queue, where `UP-08` assigns it to Sandra's open invoice in 2 clicks.

### `UJ-05.S3` — Bexio, Abacus (`AbaConnect`) & Banana Accounting Exports + 10y Archive Check
1. **Action:** `UP-08` triggers October accounting exports for **Bexio** (against local `auth.bexio.com` OAuth2 + REST test server), **Abacus** (`AbaConnect` ZIP containing valid XML + invoice PDFs), and **Banana** (UTF-8 TSV matching Swiss SME chart of accounts).
2. **Expected Result:** All three exports validate cleanly against target schemas and record immutable batch digests.

### `UJ-05.S4` — Exact 5-Rappen Split Remainder & Formal GeBüV Credit Note (`Gutschrift`)
1. **Action (Odd Split Total):** Mael's (`UP-02`) net monthly contract after scholarship adjustment equals `CHF 1'000.05` (`100005` Rappen) split `50% / 50%` between Reto (`fr-CH` locale) and Sandra (`de-CH` locale).
2. **Expected Result:** Deterministic 5-Rappen split assigns `CHF 500.05` (`50005` Rappen, French QR-bill labels) to primary share and `CHF 500.00` (`50000` Rappen, German QR-bill labels) to secondary share (`50005 + 50000 == 100005`, zero Rappen lost).
3. **Action (Credit Note):** `UP-08` issues a formal partial `Gutschrift` (`CHF 45.00`) against `UP-01`'s finalized camp fee invoice. Original PDF remains untouched in the 10-year archive while a linked immutable Credit Note PDF reduces `UP-01`'s open balance live and exports as a reversing voucher.

---

## Edge, Idempotency & Compliance Cases

| Case ID | Trigger / Edge Condition | Expected System & DB Behavior |
| :--- | :--- | :--- |
| `UJ-05.E1` | `UP-08` uploads the **exact same `camt.054` XML file a second time** (or a daily `camt.053` containing the same `AcctSvcrRef`s). | `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)` skips all 3 already-processed transactions idempotently (`0 new bookings, 3 duplicates skipped`); zero double credits. |
| `UJ-05.E2` | Attempt to create an `EUR` invoice using `QR-IBAN` + `QRR` (disallowed since SIX IG 2.4 / 14 Nov 2026). | Rejected by service and DB constraint (`EUR` requires regular `IBAN` + ISO 11649 `SCOR` or `NON`). |
| `UJ-05.E3` | `UP-09` (School Admin) or `UP-08` attempts to overwrite or delete a finalized invoice PDF within the 10-year GeBüV retention window. | Blocked (`PERMISSION_DENIED` / immutable storage rule); corrections require issuing a formal credit note (*Gutschrift* / *Stornorechnung*). |
| `UJ-05.E4` | `UP-02` Reto attempts `GET /api/v1/invoices/{sandras_invoice_id}/qr.pdf`. | Rejected with HTTP 403 (`guardian_id` not authorized on Sandra's `billing_account`). |
