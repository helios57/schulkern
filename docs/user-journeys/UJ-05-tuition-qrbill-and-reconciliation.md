# User Journey `UJ-05`: Split-Household Tuition, SIX IG 2.4 QR-Billing & `camt.054` Reconciliation

- **Primary Actors:** `UP-08` (Finance Admin Thomas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra)
- **Covered Customer Requirements:** `REQ-CUST-FIN-001` – `REQ-CUST-FIN-018`, `REQ-CUST-COMM-010`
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

### `UJ-05.S3` — Accounting Export (Banana CSV; Bexio/Abacus When Built) + 10y Archive Check
1. **Action:** `UP-08` triggers the October booking export as a **Banana**-compatible CSV (UTF-8, Swiss SME chart of accounts). If the `SHOULD` adapters are built, the same run is repeated against a local **Bexio** OAuth2 + REST test server and as an **Abacus** `AbaConnect` XML file.
2. **Expected Result:** All three exports validate cleanly against target schemas and record immutable batch digests.

### `UJ-05.S4` — Exact 5-Rappen Split Remainder & Formal GeBüV Credit Note (`Gutschrift`)
1. **Action (Odd Split Total):** Mael's (`UP-02`) net monthly contract after scholarship adjustment equals `CHF 1'000.05` (`100005` Rappen) split `50% / 50%` between Reto (`fr-CH` locale) and Sandra (`de-CH` locale).
2. **Expected Result:** Deterministic 5-Rappen split assigns `CHF 500.05` (`50005` Rappen, French QR-bill labels) to primary share and `CHF 500.00` (`50000` Rappen, German QR-bill labels) to secondary share (`50005 + 50000 == 100005`, zero Rappen lost).
3. **Action (Credit Note):** `UP-08` issues a formal partial `Gutschrift` (`CHF 45.00`) against `UP-01`'s finalized camp fee invoice. Original PDF remains untouched in the 10-year archive while a linked immutable Credit Note PDF reduces `UP-01`'s open balance live and exports as a reversing voucher.

### `UJ-05.S5` — Income-Based Tuition Declaration
1. **Action:** During the declaration window, Sandra (`UP-02`) uploads her tax assessment PDF and declares her income band. `UP-08` reviews it (step-up re-auth required) and assigns tariff level *C* from `2027-08-16`.
2. **Expected Result:** The declaration is access-restricted to finance and Sandra, so Reto cannot see it. The tariff preview for 2027/28 updates for Sandra's 50% share only, and the decision is recorded in the admin audit trail. After the retention period, the retention job deletes the uploaded document.

### `UJ-05.S6` — Payment Plan Pauses Dunning, then Debt Collection Export
1. **Action:** Reto's October invoice is 30 days overdue and reaches *1st dunning*. `UP-08` agrees a 3-instalment payment plan, then Reto misses instalment 2.
2. **Expected Result:** The payment plan issues three new QR-bills (new QRRs, each linked to the original invoice) and pauses dunning on the original invoice. The missed instalment resumes dunning at the next stage. After the final stage, `UP-08` exports a debt collection dossier PDF (`REQ-CUST-FIN-017`).

### `UJ-05.S7` — Annual Childcare Cost Certificate
1. **Action:** On `2027-01-10`, `UP-01` downloads the 2026 childcare certificate.
2. **Expected Result:** The PDF lists only **paid** *Hort* and holiday care amounts for calendar year 2026, per child (Leo), and excludes tuition, meals and bus. Amounts reconcile exactly to the payment allocations in Rappen. It is localised in `UP-01`'s language.

### `UJ-05.S8` — Overpayment Credit Balance & `pain.001` Refund
1. **Action:** A `camt.054` import contains a payment of CHF 1'250.00 against an invoice of CHF 1'200.00 (QRR match).
2. **Expected Result:** The invoice is `PAID`, and CHF 50.00 becomes a credit balance that is offset automatically on the next invoice. When the family asks for a payout, `UP-08` approves the refund with step-up re-auth, and the system generates a valid `pain.001.001.09` file (Swiss Payment Standards schema validation in the test). The refund is recorded as a payout voucher.

---

## Edge, Idempotency & Compliance Cases

| Case ID | Trigger / Edge Condition | Expected System & DB Behavior |
| :--- | :--- | :--- |
| `UJ-05.E1` | `UP-08` uploads the **exact same `camt.054` XML file a second time** (or a daily `camt.053` containing the same `AcctSvcrRef`s). | `UNIQUE (tenant_id, bank_account_id, acct_svcr_ref)` skips all 3 already-processed transactions idempotently (`0 new bookings, 3 duplicates skipped`); zero double credits. |
| `UJ-05.E2` | Attempt to create an `EUR` invoice using `QR-IBAN` + `QRR` (forbidden by Schulkern policy, aligned with SIX IG 2.4: `QR-IBAN` + `QRR` are reserved for `CHF`). | Rejected by service and DB constraint (`EUR` requires regular `IBAN` + ISO 11649 `SCOR` or `NON`). |
| `UJ-05.E3` | `UP-09` (School Admin) or `UP-08` attempts to overwrite or delete a finalized invoice PDF within the 10-year GeBüV retention window. | Blocked (`PERMISSION_DENIED` / immutable storage rule); corrections require issuing a formal credit note (*Gutschrift* / *Stornorechnung*). |
| `UJ-05.E4` | `UP-02` Reto attempts `GET /api/v1/invoices/{sandras_invoice_id}/qr.pdf`. | Rejected with HTTP 403 (`guardian_id` not authorized on Sandra's `billing_account`). |
| `UJ-05.E5` | A `camt.054` contains a valid-checksum `QRR` that matches no invoice (e.g. old system reference). | The payment goes to the clearing queue with reason `UNKNOWN_REFERENCE`, never auto-assigned. |
| `UJ-05.E6` | Finance tries to add info-only father `UP-14` Daniel as a billing debtor without his explicit acceptance. | Blocked. A new debtor requires an accepted contract share. |
| `UJ-05.E7` | A `pain.001` refund is requested for more than the available credit balance. | `FAILED_PRECONDITION`, and no file is generated. |
| `UJ-05.E8` | A billing run is started twice concurrently (two finance tabs). | The second run fails with `ALREADY_EXISTS` (advisory lock per tenant + billing period). Zero duplicate invoices or QRRs. |
| `UJ-05.E9` | A debtor has opted in to eBill through the optional network adapter (`REQ-CUST-FIN-018`, test adapter server). | The invoice is delivered through the adapter. The QR-bill PDF is still generated and archived, and a delivery failure falls back to email delivery of the PDF. |
