# User Journey `UJ-05`: Split-Household Tuition, SIX IG 2.4 QR-Billing & `camt.054` Reconciliation

- **Actors:** `UP-08` (Finance Thomas), `UP-04` (Teacher Lukas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra)
- **Requirements:** `REQ-CUST-COMM-010`, `REQ-CUST-FIN-001`–`REQ-CUST-FIN-010`, `REQ-CUST-FIN-012`–`REQ-CUST-FIN-021`, `REQ-CUST-GOV-009`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-CUST-GOV-028`, `REQ-CUST-OPS-014`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-006`, `REQ-TECH-SYS-011`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-006`, `REQ-TECH-SEC-010`
- **Features:** `finance` for every step (Phase 3, together with `meals`); meal, bus and care lines come from core `billable_lines` and appear only if those features are on. S19 also needs `meals` (Phase 3). S7 is Phase 3: the care share of the tuition and paid meals; paid *Hort* and holiday care join once `care` is on (Phase 6).
- **Preconditions:**
  1. Creditor QR-IBAN `CH44 3199 9123 0008 8901 2`, 6-digit participant prefix, Type S address.
  2. Keller (`UP-01`): single debtor (*Seefeldstrasse 42, 8008 Zürich*), 10 % sibling discount, monthly instalments plus meal lines (bus and care lines once those features are on).
  3. Wyss: 50/50 contract for Mael. Reto: `Hofmatt` (no building number), `3550 Langnau im Emmental`. Sandra: `Bernstrasse 8`, `3600 Thun`.
  4. Reto Wyss has accepted his wave-1 invitation (as in `UJ-01.S2`) before the journey starts.
- **Phone (390 px):** S5, S7, S12, S13, S16, S18 also run in the phone project (boards `IncomeDeclaration`, `FinanceSettings`, `YearEnd`, `FinanceOverviews`, `OpeningImport` and the boards of milestone 3B those steps name).

## Scenarios

### `UJ-05.S1` — Charge Aggregation, Split Invoices & QR-Bill PDF
1. **Action:** `UP-08` runs October billing, reviews drafts (Leo's meals without the one waived in `UJ-03.S11`, Mael's split) and issues them.
2. **Expected:** One invoice each for `UP-01`, Reto and Sandra with its own 27-digit QRR; A4 PDFs archived with `sha256`. Reto's payload (Type `S`, `StrtNm Hofmatt`, empty `BldgNb`, `CHF`, `QRR`) passes SIX IG 2.4 validation. Each parent sees only their own invoice.

### `UJ-05.S2` — `camt.054` Batch, Partial Payment & Unmatched Queue
1. **Action:** `UP-08` uploads a `camt.054.001.08`: full payment of `UP-01`'s QRR (`BANK-REF-001`), 60 % of Reto's (`BANK-REF-002`), and a reference-less transfer *"Schulgeld Mael Oma"* (`BANK-REF-003`).
2. **Expected:** `UP-01`'s invoice turns `PAID` on her open screen; Reto's is `PARTIALLY_PAID` with the exact rest; the third waits in the clearing queue and `UP-08` assigns it to Sandra's invoice in 2 clicks.

### `UJ-05.S3` — Accounting Export (Banana CSV)
1. **Action:** `UP-08` exports October bookings as Banana CSV (UTF-8, Swiss SME chart of accounts).
2. **Expected:** Valid Banana import; batch digest recorded. Other accounting adapters bring their own test when built.

### `UJ-05.S4` — 5-Rappen Split Remainder in Two Languages
1. **Action:** Mael's contract is `CHF 1'000.05` per month, split 50/50 (Reto `fr-CH`, Sandra `de-CH`); `UP-08` issues the month.
2. **Expected:** Reto `CHF 500.05` (French labels, share 0 takes the remainder), Sandra `CHF 500.00` (German); sum `100005` Rappen.

### `UJ-05.S5` — Income-Based Tuition Declaration
1. **Action:** `UP-08` has set the school's income bands (*bis CHF 50'000* 40 %, *CHF 50'001 bis 80'000* 60 %, *CHF 80'001 bis 110'000* 80 %, *über CHF 110'000* 100 %). For the school year 2027/28 Sandra uploads her tax assessment and declares her income band, *CHF 50'001 bis 80'000*; `UP-08` reviews it, keeps the proposed 60 % of the full tariff from `2027-08-16` and confirms with his second factor (screens: `IncomeDeclaration`, `FinanceSettings`).
2. **Expected:** Visible to finance and Sandra only: finance gets a notice of the declaration, and Sandra's page reads *Wird geprüft* until the decision. The 2027/28 preview changes only Sandra's share (60 % of the tariff amount of her share: `CHF 575.00` → `CHF 345.00` per month; Reto's stays `CHF 575.00`); Sandra gets a notice of her new level, Reto none. The decision is audited without the income; the declaration and its document are deleted at the end of their retention.

### `UJ-05.S6` — Payment Plan Pauses Dunning
1. **Action:** Reto's October invoice is 30 days overdue (stage *reminder*). `UP-08` agrees a 3-instalment plan; Reto misses instalment 2.
2. **Expected:** 3 linked QR-bills with their own QRRs; dunning on the original pauses while the plan is kept and resumes at the next stage after the miss.

### `UJ-05.S7` — Annual Childcare Cost Certificate
1. **Action:** `UP-08` has set the care share on Leo's contract to `CHF 240.00` per month and the age limit to the 14th birthday. In 2026 Leo's tuition for August to December and his 14 meals of November and December (`CHF 9.50` each) were paid. On `2027-01-10`, `UP-01` downloads the 2026 childcare certificate (screens: `ChildcareCertificatePdf`, `FinanceSettings`).
2. **Expected:** For Leo in 2026, only what was paid: the care share of his tuition (the monthly amount `UP-08` set on the contract, times the months paid: 5 × `CHF 240.00` = `CHF 1'200.00`), and paid meals (`CHF 133.00`; paid *Hort* and holiday care are added once `care` is on), total `CHF 1'333.00`; it matches the payments to the Rappen and is in her language. Nora is not listed, because she is above the age limit for the deduction that finance set. With `meals` off the certificate has no meal line and is issued all the same.

### `UJ-05.S8` — Overpayment Credit & `pain.001` Refund
1. **Action:** A `camt.054` pays `CHF 1'250.00` on a `CHF 1'200.00` invoice; `UP-01` asks for a payout; `UP-08` approves (step-up).
2. **Expected:** Invoice `PAID` with `CHF 50.00` credit; a `pain.001.001.09` file that passes the Swiss Payment Standards schema; a payout voucher.

### `UJ-05.S9` — *Gutschrift* on a Finalized Invoice
1. **Action:** `UP-08` issues a `CHF 45.00` *Gutschrift* on `UP-01`'s finalized camp invoice.
2. **Expected:** The camp PDF is unchanged (same `sha256`); a linked credit note lowers `UP-01`'s balance live and exports as a reversing voucher.

### `UJ-05.S10` — Debt Collection Dossier (`REQ-CUST-FIN-017`, `COULD`)
1. **Action:** After the last dunning stage of Reto's invoice `UP-08` exports the debt-collection dossier.
2. **Expected:** One PDF with debtor data, the invoices and the dunning history for the *Betreibung* office; the export is audited.

### `UJ-05.S11` — Dunning Stages and Hold per Debtor
1. **Action:** Sandra's and Reto's October invoices stay unpaid; the clock passes the configured stage dates (`clock.Clock`). `UP-08` sets a hold on Sandra.
2. **Expected:** Reto's invoice moves *reminder → 1st → 2nd* dunning on the configured days, each with its letter in his language; Sandra's stays at its stage while the hold is set. Each parent sees only their own stage.

### `UJ-05.S12` — Year-End Deferral Report at the Cut-Off Date
1. **Action:** The finance setting `fiscal_year_end` is *31.12.*; on `2027-01-12` `UP-08` opens the year-end report for the cut-off date `2026-12-31`. In the seed Anna Graf's daughter Lina (Kindergarten, site *Lernwil*) has a contract of `CHF 900.00` per month from August; August to November are paid, December (due `2026-12-01`) is open, and the January 2027 instalment was paid early on `2026-12-28` (screens: `YearEnd`, `YearEndPdf`, `FinanceSettings`, `Exports`).
2. **Expected:** For Anna Graf: due for service months up to the cut-off `CHF 4'500.00`, paid by the cut-off `CHF 4'500.00`, of which `CHF 900.00` for service months after it; open at the cut-off `CHF 900.00`. The deferral view lists `CHF 900.00` received for *Januar 2027* and `CHF 900.00` still unpaid for *Dezember 2026*, grouped by service month, site *Lernwil* and level *Kindergarten*; meal lines of the same debtors are included. CSV and A4 portrait PDF; the download is in the audit trail. The cut-off date is proposed from the setting, which `UP-08` changes in *Einstellungen der Finanzen*. `UP-09` reads the same report from *Exporte → Finanzberichte* without a way to change the setting; for `UP-04` and `UP-01` it is `PERMISSION_DENIED` *(Go)*.

### `UJ-05.S13` — Office Overviews by Payment Month, Service Month, Site and Level
1. **Action:** `UP-08` opens the overviews for December 2026. In the seed Lina's `CHF 900.00` (level *Kindergarten* of the school's default levels, `REQ-CUST-GOV-028`; site *Lernwil*) was paid on `2026-12-28` for January, Leo's `CHF 1'150.00` (*Primarschule*, site *Spielhausen*) on `2026-12-03` for December, and Lukas (`UP-04`, billing guardian of his daughter Mia) paid `CHF 1'000.00` for December on `2026-12-15`; the yearly contract amounts are `CHF 900.00`, `CHF 1'150.00` and `CHF 1'000.00` per month over eleven billable months (screens: `FinanceOverviews`, `FinanceOverviewPdf`, `Exports`).
2. **Expected:** *By payment month* (December 2026): Kindergarten / Lernwil `CHF 900.00`, Primarschule / Spielhausen `CHF 1'150.00`, group *Personal* `CHF 1'000.00`, total `CHF 3'050.00`. *By service month*: December `CHF 2'150.00`, January `CHF 900.00`. *Planned yearly fee per level*: Kindergarten `CHF 9'900.00`, Primarschule `CHF 12'650.00`, Personal `CHF 11'000.00`, each next to billed and paid. List, CSV and A4 portrait PDF; the download is in the audit trail. `UP-09` reads the same overviews from *Exporte → Finanzberichte*; for `UP-04` and `UP-01` they are `PERMISSION_DENIED` *(Go)*.

### `UJ-05.S14` — Statement of Account, Letter Salutation and Batch Print
1. **Action:** The Odermatt household (two guardians, Petra and Marc, both with `billing`; level *Primarschule*) has a contract of `CHF 1'265.00` per month: October is paid, November and December are open. `UP-08` sets the letter salutation to *Liebe Familie Odermatt* (proposed: *Sehr geehrte Familie Odermatt*), starts the first dunning stage, and prints the statements of all debtors with an open balance (the Odermatt household, Reto and Sandra Wyss) as one batch.
2. **Expected:** The Odermatt letter is an A4 portrait statement that opens with *Liebe Familie Odermatt* and lists October to December with amount due `CHF 1'265.00`, reduction `CHF 0.00`, paid and open per month and the total open `CHF 2'530.00`. Petra and Marc each get a notice with a link; their email carries no amount. The batch is one PDF of three statements, one per debtor, sorted by name, one page each.

### `UJ-05.S15` — Billing Calendar: Billable Months and First and Last Billed Month
1. **Action:** `UP-08` sets the billable months of the tariff *Primarschule* to August–June (eleven months) and, for Finn Odermatt (Primarschule), a contract of `CHF 1'265.00` with the first billed month *Oktober 2026* and the last billed month *Juni 2027*.
2. **Expected:** The contract shows nine instalments of `CHF 1'265.00` (October 2026 to June 2027) and the planned yearly fee `CHF 11'385.00`; the billing run of July 2027 creates no instalment for Finn, and none exists for August or September 2026.

### `UJ-05.S16` — Carry-Over of Open Items at the Year Change
1. **Action:** On `2027-08-02` `UP-08` creates the first invoices of the school year `2027/28`; Reto's October and November shares of `2026/27` (`CHF 575.00` each) are still unpaid, Sandra has paid hers.
2. **Expected:** Reto's August invoice holds the tuition share of `CHF 575.00` and two lines of kind `CARRY_OVER` (*Übertrag 2026/27, Oktober* and *November*, each `CHF 575.00`, with the old invoice numbers), total `CHF 1'725.00`; the two old invoices are unchanged and marked *übertragen*; Sandra's invoice has no carry-over line. Anna Graf's credit of `CHF 40.00` (S18) stays a credit balance on her account and adds no line to her invoice.

### `UJ-05.S17` — Manual Payment at the Counter
1. **Action:** On `2026-12-15` Reto pays `CHF 575.00` in cash at the school office; `UP-08` enters date, amount, debtor and the remark *Barzahlung Sekretariat*.
2. **Expected:** The payment is booked and allocated to Reto's oldest open invoice (October), which becomes *bezahlt*; it is marked *manuell*, shows in Reto's finance view live and in the audit trail with the remark; it has no edit button. Counter-entering it (*Storno*) reopens the invoice and leaves both entries visible.

### `UJ-05.S18` — One-Time Import of the Open Year's Ledger
1. **Action:** On `2026-11-23`, before the first billing run, `UP-08` uploads `opening_balances.csv` from the old fee and lunch-money databases with three rows: Odermatt, `2026-10`, `1265.00`, paid `0.00`, text *Schulgeld Oktober*; Odermatt, `2026-11`, `1265.00`, paid `1265.00` on `2026-11-20`, *Schulgeld November*; Graf, `2026-11`, `-40.00`, paid `0.00`, *Guthaben Mittagstisch* (the debtors are matched by their external numbers `E-2104` and `E-2077`); he checks the dry run and imports (screens: `OpeningImport`).
2. **Expected:** Dry run: *3 neu, 0 schon vorhanden, 0 Fehler*. After the import Odermatt's account shows an open item of `CHF 1'265.00` (October) and a paid item (November), Anna Graf's a credit of `CHF 40.00`, all marked *Eröffnungssaldo* and without an edit button; the next statement and the deferral report count them; nobody gets a notice.

### `UJ-05.S19` — Staff Meals Are Invoiced
1. **Action:** With `finance` and `meals` on, `UP-04` (Lukas) has three staff meals in November 2026 (`2026-11-03`, `-10`, `-17`; the staff price is half the pupils' `CHF 9.50`). On `2026-12-01` `UP-08` creates the invoices of the month; Lukas has his own billing account with his address.
2. **Expected:** One invoice for `UP-04` as debtor: three lines *Personalessen* at `CHF 4.75`, total `CHF 14.25`, with a QR-bill that goes to Lukas (no guardian is involved); the lines are marked consumed. A second run finds *0 neue Positionen*. Lukas finds the invoice in his account; the guest meal of `UJ-03.S9` is on no invoice.

### `UJ-05.S20` — Statement of Account by Email with the PDF Attached
1. **Action:** For the Odermatt household of S14 (Petra and Marc, both with `billing`) `UP-08` chooses *per E-Mail mit PDF* instead of the notice with a link and sends the statement.
2. **Expected:** Petra and Marc each get one email (Mailpit) in their language with the PDF attached (`kontoauszug-odermatt-2026-12.pdf`, the archived A4 portrait statement with the total open `CHF 2'530.00`, same `sha256` as in S14); the text of the email names no amount. The audit trail records the sending with two recipients and no amount.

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
| `UJ-05.E10` | `UP-08` exports October while the charge type *camp fee* has no account mapping. | Warning listing the unmapped charge type with a link to the mapping; `UP-08` fixes it, or exports with a reason (badge on the batch, audit row). |
| `UJ-05.E11` | A guardian enters *"Bernstrasse 8"* in the street field and a town with a character outside the SIX set (*"Łódź"*). | Warning suggesting to move *8* to the building number (saving as entered is allowed); the QR payload carries the transliterated town (*"Lodz"*) and still passes SIX IG 2.4 validation. |
| `UJ-05.E12` | The tariff gives Leo `CHF 1'265.00` per month; `UP-08` sets his contract to `CHF 1'150.00` by hand from `2026-11-01`, first without a reason, then with *"Vereinbarung Schulleitung, Gesuch vom 14.10.2026"*. | Without a reason: *"Bitte eine Begründung angeben."*, nothing saved. With it: the contract shows `CHF 1'150.00` with the *Ausnahme* chip next to the tariff amount, the November draft invoice uses it, one audit row (before, after, reason); `UP-01` (`billing`) sees the new amount in her finance view and gets a notice of the change. |
| `UJ-05.E13` | Finn Odermatt leaves on `2026-12-31` (withdrawal); his December invoice stays unpaid and the dunning dates pass in January. | The reminder is created; the letter is a statement of account for October to December with the *Schlussabrechnung* of the exit (`UJ-10.S4`); it goes to Petra and Marc; no instalment is created for January. |
| `UJ-05.E14` | `UP-08` asks for the year-end report with the cut-off date `2027-12-31` on `2027-01-12` (screens: `YearEnd`, `YearEndPdf`). | Warning *Stichtag liegt in der Zukunft*; the report is produced and marked *vorläufig* on every page. |
| `UJ-05.E15` | `UP-08` enters Reto's `CHF 575.00` of `2026-12-15` a second time; then a payment of `CHF 700.00` against an open `CHF 575.00`. | The duplicate warns *möglicherweise doppelt erfasst* and is saved only with a reason (badge, audit). The `CHF 700.00` pays the invoice and `CHF 125.00` becomes a credit balance. |
| `UJ-05.E16` | `opening_balances.csv` has a row for `E-9999` (no such debtor), a row with the amount `1'265,00` and a row for Odermatt with the service month `2026-06`, before the open year; then the file of S18 is uploaded again (screens: `OpeningImport`). | Dry run: the three rows are errors with file, line and column (*Schuldner unbekannt*, *Betrag ungültig*, *Monat ausserhalb des offenen Jahres*); on the second upload *0 neu, 3 schon vorhanden*; nothing is added. |
| `UJ-05.E17` | Nico Steffen (Kindergarten, no class yet, so no site) has his January invoice of `CHF 900.00` paid on `2026-12-18` (screens: `FinanceOverviews`, `FinanceOverviewPdf`). | The overview of S13 lists him under *ohne Standort* with the warning *1 Person ohne Standort*, on the screen and in the PDF; the totals include him (`CHF 3'950.00`). A month without payments reads *Keine Zahlungen in diesem Monat.* |
| `UJ-05.E18` | `UP-08` creates the invoices of `2027/28` twice, then once more after Reto paid the two old invoices. | The second run gets `ALREADY_EXISTS`; no carry-over line is added twice; the third run (after the payment) carries nothing over. |
| `UJ-05.E19` | `UP-08` sets Finn's last billed month to *September 2026* and his first to *Oktober 2026*. | Refused: *Der erste Monat liegt nach dem letzten.*; nothing saved. |
| `UJ-05.E20` | `UP-08` looks for the guest meal of `UJ-03.S9` among the billable lines and invoices November again. | The guest meal is listed with the school cost centre and no debtor; no invoice is created for it; the second November run gets *0 neue Positionen*. |
| `UJ-05.E21` | Before S20 Marc's `billing` flag is removed (he keeps `custody`); `UP-08` sends the statement by email again. | Only Petra gets the email with the PDF; Marc gets nothing, and nobody is told about it; the audit trail lists one recipient. |
| `UJ-05.E22` | After S5 Reto, Mirjam and teacher `UP-04` request Sandra's income declaration and its tax assessment through the raw RPC client and by the document URL. | `PERMISSION_DENIED`; HTTP 403; none of them lists the declaration or the level; finance (`UP-08`) and Sandra still see both. |
| `UJ-05.E23` | On `2027-01-10` Reto, who is not Leo's guardian, requests Leo's 2026 childcare cost certificate through the raw RPC client and by URL. | `PERMISSION_DENIED`; HTTP 403; the certificate is not in Reto's finance view, and Mirjam's own certificate of S7 is unchanged. |
| `UJ-05.E24` | After the import of S18 on `2026-11-23` Odermatt's October item (`CHF 1'265.00`, paid `0.00`) stays unpaid while the configured dunning days pass. | The item was due on the import day and moves to the stage *reminder* like an invoice, with its letter in the guardians' language; nobody was notified by the import itself. |
| `UJ-05.E25` | After S18 `UP-08` learns that Odermatt's October amount was `CHF 1'200.00`, not `1'265.00`, and corrects it. | The *Eröffnungssaldo* item has no edit button and stays as imported; the correction is a credit note of `CHF 65.00` linked to it, and Odermatt's open balance for October reads `CHF 1'200.00`. |
