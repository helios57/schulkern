# User Journey `UJ-18`: Monthly Payroll, Payslips, Salary Payments and the Year End

- **Actors:** `UP-08` (Finance Thomas), `UP-09` (School admin Karin), `UP-04` (Teacher Lukas), `UP-11` (Substitute Sarah), `UP-05` (Kitchen Elena), `UP-06` (Bus driver Beat), `UP-07` (Care Claudia), `UP-12` (Secretary Andrea), `UP-10` (DPO Marc)
- **Requirements:** `REQ-CUST-PAY-001`–`REQ-CUST-PAY-014`, `REQ-CUST-COMM-005`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-009`, `REQ-TECH-SYS-011`, `REQ-TECH-DB-006`, `REQ-TECH-SEC-005`, `REQ-TECH-SEC-010`
- **Features:** core + `payroll` for every step (Phase 4, [ADR-28](../DECISIONS.md)); no other feature is needed.
- **Boards:** `PayrollRuns`, `PayrollRun`, `StaffPay`, `PayrollSettings`, `PayrollYearEnd`, `MyPayslips`, and the A4 boards `PayslipPdf`, `PayrollListPdf` and `SalaryCertificatePdf` ([design/README §6](../../design/README.md)).
- **Phone (390 px):** S1, S2, S4, S6 and S13 also run in the phone project.
- **Preconditions:**
  1. *Spiel-Schule*, canton Fribourg. Rate set 2026 exists. Salary account of the school: a valid test IBAN of the seed; payday the 25th; compensation fund member number `FR-000123`. Finance `UP-08` works for the fiduciary and is not on the payroll.
  2. Pay profiles from `2027-01-01` (all with a seed test IBAN and AHV number unless stated, BVG as an amount from the fund's statement, NBU insured unless stated):
     - Lukas (`UP-04`): monthly CHF 8,000.00 at 80 %, 13th salary with December, BVG CHF 412.50 (created in S2).
     - Andrea (`UP-12`): monthly CHF 6,400.00 at 50 %, 13th salary monthly, BVG CHF 140.00.
     - Elena (`UP-05`): monthly CHF 5,200.00 at 80 %, BVG CHF 180.00, withholding tax (from 2027-09-01, set in S8; the approved runs of January–August stay without it).
     - Claudia (`UP-07`): monthly CHF 6,000.00 at 60 %, BVG CHF 150.00, family allowances CHF 530.00 (two child allowances of CHF 265.00 from the fund's decision), no IBAN.
     - Beat (`UP-06`): monthly CHF 3,600.00 at 50 %, AHV status *past the reference age*, no BVG.
     - Karin (`UP-09`): monthly CHF 13,000.00 at 100 %, 13th salary with December, BVG CHF 900.00.
     - Sarah (`UP-11`): hourly (created in S3).
     - From `2027-11-01` (for the November draft of S22, E18 and E19 and the year end; the January–October runs do not contain them): the kitchen helper Rosa Wirz (born 1961, monthly CHF 1,800.00 at 100 %, no BVG, AHV status *regular*) and the student helper Jonas Rey (born 2010, monthly CHF 1,500.00, no BVG, AHV status *regular*), both with a seed test IBAN and AHV number.
  3. Approved regular runs for January–August 2027 exist (seeded through the domain service with the same profiles; Sarah has 20 hours in each month).
  4. For the year-end steps (S13, S14, S19, S41, E10, E16) every regular run of 2027 is approved, with Sarah's 20 hours in each month, Elena's withholding tax from September (S8), Andrea's correction (S11), Marco from November (S17) with his days of illness (S20), Rosa as *past the reference age* from November (S22) and Jonas as *regular* (E19): ten people.

"Live" means within 2 s without reload (AGENTS.md §6). All amounts are CHF; every contribution is rounded to 5 Rappen. "Net" is the amount paid out (*Auszahlung*); the screens and the payslip also show the *Nettolohn* before the lines without deductions (family allowances, expenses, *Taggeld*, a correction). The German interface writes `6’400.00`; the texts quoted here use the plain apostrophe.

## Scenarios

### `UJ-18.S1` — Rate Set 2027
1. **Action:** On `2027-01-11` `UP-08` creates the rate set 2027 as a copy of 2026 (*Sätze 2026 übernehmen und prüfen*) and checks it against the funds' letters: AHV/IV/EO 5.30 % + 5.30 %, ALV 1.10 % + 1.10 % up to CHF 148,200, NBU 1.20 % up to CHF 148,200 (insurer), BU 0.10 %, family fund 2.27 %, two cantonal funds 0.04 % each, administration costs 4.30 % of the AHV/IV/EO contributions, pensioner allowance CHF 1,400 per month, BVG entry threshold CHF 23,040, reference age 65 (screens: `PayrollSettings`).
2. **Expected:** The set 2027 is saved and shown next to 2026; the change is in the audit trail with the field names; a staff member without the finance or admin role sees no *Lohn* menu.

### `UJ-18.S40` — Payday, Salary Account and Employer
1. **Action:** On `2027-01-11` `UP-08` opens *Zahltag, Lohnkonto, Arbeitgeber* in the payroll settings, enters the employer's address Schulweg 1, 3000 Spielhausen, himself as the contact and the phone number `000 000 00 00`, and saves (screens: `PayrollSettings`).
2. **Expected:** The card shows the payday (*am 25., am Wochenende der Freitag davor*), the salary account, the member number `FR-000123` and the employer with contact and phone, as the payment file and field I of the salary certificate use them; the change is in the audit trail with the field names; nobody gets a notice.

### `UJ-18.S2` — Monthly Pay Profile
1. **Action:** `UP-08` opens Lukas in the payroll staff list and enters the profile from `2027-01-01`: monthly CHF 8,000.00 at 100 %, employment 80 %, 13th salary with December, BVG CHF 412.50, NBU insured, AHV status *regular*, born `1984-03-12`, address Lindenweg 4, 3000 Spielhausen, employed from `2027-01-01`, AHV number `756.1234.5678.97`, IBAN `CH93 0076 2011 6238 5295 7` (screens: `StaffPay`).
2. **Expected:** The profile shows *Monatslohn CHF 6'400.00*; IBAN and AHV number are stored encrypted and shown masked (`CH93 •••• •••• •••• •••5 7`, `756.••••.••••.97`); the audit trail lists the change with the field names `iban` and `ahv_number`, without their values.

### `UJ-18.S3` — Hourly Pay Profile
1. **Action:** `UP-08` enters Sarah's profile from `2027-01-01`: hourly CHF 45.00, holiday pay 10.64 %, no 13th salary, NBU not insured (fewer than 8 hours a week), AHV status *regular*, BVG none (screens: `StaffPay`).
2. **Expected:** Saved; the profile says *Stundenlohn, Ferienentschädigung 10.64 % separat ausgewiesen*; Sarah appears in every run with an hours field.

### `UJ-18.S4` — September Run as a Draft
1. **Action:** On `2027-09-20` `UP-08` starts the run *September 2027*, enters 20 hours for Sarah and a one-off line *Spesen* CHF 120.00 for Andrea, marked *not subject to AHV* (screens: `PayrollRuns`, `PayrollRun`).
2. **Expected:** Seven draft payslips. Lukas: gross 6,400.00; AHV/IV/EO 339.20, ALV 70.40, NBU 76.80, BVG 412.50; net 5,501.10. Sarah: 900.00 + holiday pay 95.76 = 995.76; AHV/IV/EO 52.80, ALV 10.95; net 932.01. Andrea: 3,200.00 + 13th share 266.67 = 3,466.67; AHV/IV/EO 183.75, ALV 38.15, NBU 41.60, BVG 140.00; expenses 120.00; net 3,183.17. Karin: net 11,126.95. The draft lists one warning, *Claudia Schmid: keine IBAN*; the net pay totals 29,581.58, and the employer contributions per fund are AHV/IV/EO 1,697.25, ALV 340.70, administration costs 145.90, family fund 726.95, two cantonal funds 12.80 each and BU 32.75, together 2,969.15 (without the pension fund, which bills its employer share itself); the run is `DRAFT`.

### `UJ-18.S5` — Approval, Payslips and Notices
1. **Action:** `UP-09` opens the September draft, acknowledges the warning with the reason *Claudia wird bar ausbezahlt* and approves; the step-up asks for her second factor (screens: `Totp`, `PayrollRun`, `PayrollRuns`, `PayslipPdf`).
2. **Expected:** The run is `APPROVED` with the reason as a badge; seven payslip PDFs (A4 portrait, each in the person's language) are archived with `sha256`; each of the seven gets a notice *Deine Lohnabrechnung September 2027 ist bereit* and a neutral email without an amount (screens: `Notifications`). `UP-08`'s open run list shows the new state live.

### `UJ-18.S6` — Own Payslip on the Phone
1. **Action:** Lukas opens *Meine Lohnabrechnungen* in his account on the phone and downloads September 2027 (screens: `MyPayslips`, `PayslipPdf`).
2. **Expected:** He sees only his own payslips (January–September 2027); the PDF shows every line of S4 and net CHF 5,501.10, with the payment to his masked IBAN.

### `UJ-18.S7` — Payment File
1. **Action:** `UP-08` downloads the payment file of September 2027 (step-up) (screens: `Totp`, `PayrollRun`).
2. **Expected:** One `pain.001.001.09` that passes the Swiss Payment Standards schema: 6 transactions, sum CHF 25,875.18, from the school's salary account, requested execution date `2027-09-24` (the 25th is a Saturday); Claudia (CHF 3,706.40) is listed under *manuell auszahlen*. The file is archived with `sha256` and the download is in the audit trail.

### `UJ-18.S8` — Withholding Tax by Hand
1. **Action:** Elena holds a B permit. `UP-08` enters tariff code `A0N` and rate 6.95 % from the cantonal table in her profile from `2027-09-01`; after the approval of September he downloads the withholding tax list of September 2027 (screens: `StaffPay`, `PayrollRun`, `PayslipPdf`, `PayrollListPdf`).
2. **Expected:** Elena's September payslip: gross 4,160.00; AHV/IV/EO 220.50, ALV 45.75, NBU 49.90, BVG 180.00, withholding tax 289.10; net 3,374.75. The list (CSV and A4 PDF) has one row: Elena, her AHV number, `A0N`, 4,160.00, 6.95 %, 289.10, and the totals.

### `UJ-18.S9` — Staff Past the Reference Age
1. **Action:** The September run computes Beat's payslip (AHV status *past the reference age*) (screens: `PayrollRun`, `PayslipPdf`).
2. **Expected:** Gross 1,800.00; AHV/IV/EO 21.20 on CHF 400.00 (the part above the allowance of CHF 1,400.00), no ALV, NBU 21.60; net 1,757.20; the payslip names the allowance.

### `UJ-18.S10` — Family Allowances and a Manual Payment
1. **Action:** The September run computes Claudia's payslip; after the approval `UP-08` marks her payment under *Manuell auszahlen* as paid in cash on `2027-09-24` (*Barzahlung erfassen*) (screens: `PayrollRun`, `PayslipPdf`).
2. **Expected:** Gross 3,600.00; AHV/IV/EO 190.80, ALV 39.60, NBU 43.20, BVG 150.00; family allowances 530.00 (not subject to AHV); net 3,706.40. The manual payment is recorded with date and person; the approved payslip is unchanged.

### `UJ-18.S11` — Correction Run
1. **Action:** On `2027-10-04` `UP-08` learns that Andrea works 60 % since September. He changes her profile from `2027-09-01` to 60 % and starts a correction run for September 2027; `UP-09` approves it (step-up) (screens: `Totp`, `PayrollRun`, `StaffPay`, `PayrollRuns`, `MyPayslips`, `PayslipPdf`, `Notifications`).
2. **Expected:** The correction run lists only Andrea, old → new: gross 3,466.67 → 4,160.00 (3,840.00 + 13th share 320.00), AHV/IV/EO 183.75 → 220.50, ALV 38.15 → 45.75, NBU 41.60 → 49.90; net 3,183.17 → 3,823.85; difference CHF 640.68, paid with its own `pain.001.001.09` file. Andrea gets a correction payslip and a notice; her original September payslip keeps its `sha256`.

### `UJ-18.S12` — December: 13th Salary and the ALV Ceiling
1. **Action:** `UP-08` starts the December 2027 run; `UP-09` approves it (screens: `PayrollRun`, `PayslipPdf`).
2. **Expected:** Lukas: 6,400.00 + 13th salary 6,400.00 = 12,800.00. Karin: 13,000.00 + 13th salary 13,000.00 = 26,000.00; AHV/IV/EO 1,378.00; ALV 135.85 and NBU 148.20, both only on CHF 12,350.00, because her ALV and NBU salary reaches CHF 148,200 for the year; BVG 900.00; net 23,437.95.

### `UJ-18.S13` — Salary Certificates
1. **Action:** On `2028-01-10` `UP-08` creates the salary certificates 2027; Lukas downloads his in his account (screens: `PayrollYearEnd`, `SalaryCertificatePdf`, `MyPayslips`, `Notifications`).
2. **Expected:** One A4 portrait PDF per person paid in 2027, in the layout of form 11, in whole francs as the form asks. Lukas: AHV number, date of birth, period `01.01.2027–31.12.2027`, his address in field H, field 1 salary 83,200 (eleven months of 6,400.00 and December 12,800.00), field 8 gross 83,200, field 9 contributions 6,323, field 10.1 BVG 4,950, field 11 net 71,927, field 15 *Teilzeitbeschäftigung 80 %*; field G is crossed on every certificate because `UP-08` leaves *Das Personal kann in der Schule verbilligt essen* ticked. Claudia: field 1 49,560 with her family allowances, named in field 15. Marco: field 1 12,400, field 7 *Krankentaggeld* 1,600, field 8 14,000. Each person gets a notice. Beside field H each PDF carries a PDF417 barcode that a PDF417 decoder (dev tool) reads back as a ZIP with entry `txab` holding the XML `SalaryDeclarationTxAB` with Lukas' AHV number, period and the same field values *(Go)*.

### `UJ-18.S41` — A Late Correction Replaces the Salary Certificate
1. **Action:** On `2028-02-07`, after S13, the pension fund's statement shows that Andrea's BVG deduction for December 2027 is CHF 150.00, not 140.00. `UP-08` corrects her profile from `2027-12-01` and starts a correction run for December 2027; `UP-09` approves it (screens: `PayrollRun`, `PayrollYearEnd`, `SalaryCertificatePdf`, `MyPayslips`, `Notifications`).
2. **Expected:** Andrea's certificate 2027 is issued again: field 10.1 1,690 (before 1,680), field 11 39,310 (before 39,320), and field 15 says *Dieser Lohnausweis ersetzt den Lohnausweis vom 10.01.2028.* The first certificate stays archived with its `sha256`; her account lists both, the valid one first. She gets one notice for the correction payslip and one for the new certificate, both without an amount; the other nine certificates stay as they are.

### `UJ-18.S14` — AHV Annual Salary List
1. **Action:** On `2028-01-10` `UP-08` downloads the AHV annual list 2027 (screens: `PayrollYearEnd`, `PayrollListPdf`).
2. **Expected:** CSV and A4 PDF with member number `FR-000123` and one row per person: Lukas AHV salary 83,200.00 and ALV salary 83,200.00; Karin 169,000.00 and 148,200.00; Marco 12,399.60 and 12,399.60 (November 7,499.80 and December 4,899.80 after the sickness reduction and the top-up of S20; his *Taggeld* is not salary); Andrea includes the correction of S11; Beat 4,800.00 (only the part above the monthly allowance) and no ALV salary; totals of ten people 422,642.08 and 396,242.08. On the screen the AHV numbers are masked, in the files they are complete. The download is in the audit trail.

### `UJ-18.S15` — Accounting Export (`REQ-CUST-PAY-011`, `MUST`)
1. **Action:** `UP-08` maps the payroll accounts once in the settings (a debit and a credit account per line type) and exports the September 2027 run as a booking CSV (screens: `PayrollSettings`, `PayrollRun`).
2. **Expected:** A Banana-compatible CSV with one booking each for gross wages, every deduction, every employer contribution and the net pay; debits and credits are 71,114.01 each.

### `UJ-18.S16` — One-Time Import of the Pay Profiles
1. **Action:** On `2027-01-11`, before the first run, `UP-08` uploads `pay_profiles.csv` exported from the old staff database with the profiles of Andrea, Elena, Claudia, Beat and Karin (valid from `2027-01-01`), checks the dry run and imports (screens: `StaffPay`).
2. **Expected:** Dry run: *5 neu, 0 schon vorhanden, 0 Fehler*. After the import the five profiles carry the values of precondition 2 (Elena still without withholding tax, set in S8); IBAN and AHV number are stored encrypted and shown masked; the audit trail has one entry per profile with the field names and no values; nobody gets a notice or an email.

### `UJ-18.S17` — Profile with Holiday Pay, Two 13th-Salary Payments, Pay Grade and Cost Centre
1. **Action:** On `2027-11-02` `UP-08` adds the daily sickness benefit rates `0.50 %` + `0.50 %` to the rate set 2027 and the cost centre *Sekundarstufe I* to the payroll settings, and enters the profile of the new teacher Marco Brun from `2027-11-01`: monthly CHF 7,500.00 at 100 %, employment 80 %, holiday pay 8.33 %, 13th salary in two payments (June and November), BVG CHF 300.00, NBU and sickness benefit insured, pay grade *Stufe 5*, cost centre *Sekundarstufe I* (screens: `PayrollSettings`, `StaffPay`).
2. **Expected:** The profile shows *Monatslohn CHF 6'000.00*, *Ferienentschädigung 8.33 % auf dem Monatslohn*, *Lohnstufe Stufe 5*, *Kostenstelle Sekundarstufe I* and the 13th salary of 2027 pro rata by months of employment: *1'000.00 (2 von 12 Monaten), beide Hälften im November, weil der Juni vor dem Eintritt liegt*. The audit trail lists the field names without values.

### `UJ-18.S23` — Marco's First Payslip: Holiday Pay, 13th Salary and Sickness Benefit Insurance
1. **Action:** `UP-08` starts the November 2027 run (with the profile of S17); `UP-09` approves it (screens: `PayrollRun`, `PayslipPdf`).
2. **Expected:** Marco's payslip: monthly salary 6,000.00, holiday pay 8.33 % 499.80 (on the monthly salary only, not on the 13th salary), 13th salary 1,000.00 (pro rata, both halves in November), gross 7,499.80; AHV/IV/EO 397.50, ALV 82.50, NBU 90.00, sickness benefit insurance 37.50, BVG 300.00; net 6,592.30; the employer's sickness benefit share 37.50 is among the employer contributions. The PDF shows *Lohnstufe Stufe 5* and *Grundlohn 7'500.00 bei 80 %*.

### `UJ-18.S24` — Cost Centre in the Booking CSV
1. **Action:** `UP-08` exports the booking CSV of the approved November 2027 run (screens: `PayrollRun`).
2. **Expected:** Marco's booking lines carry the cost centre *Sekundarstufe I*; the lines of the others have none; debits equal credits.

### `UJ-18.S18` — Run Overview
1. **Action:** After the approval of September `UP-08` opens the overview of the run and downloads it as PDF and CSV (screens: `PayrollRun`, `PayrollListPdf`).
2. **Expected:** One row per person (seven): Lukas gross 6,400.00, AHV/IV/EO 339.20, ALV 70.40, NBU 76.80, BVG 412.50, net 5,501.10; a totals row equals the sum of the rows. The A4 portrait PDF fits one page; both files are archived with the run (`sha256`).

### `UJ-18.S19` — Annual List for the Accident and Sickness Insurers
1. **Action:** On `2028-01-10` `UP-08` downloads the insurers' list 2027 (screens: `PayrollYearEnd`, `PayrollListPdf`).
2. **Expected:** CSV and A4 portrait PDF, one row per person with name, AHV number, AHV-subject salary, capped salary, NBU and sickness benefit insured, employment percentage: Lukas 83,200.00 / 83,200.00 (December included), NBU yes, sickness benefit no, 80 %; Karin 169,000.00 / 148,200.00, yes, no, 100 %; Marco 12,399.60 / 12,399.60 (November and December after the sickness reduction and the top-up; the insurer's *Taggeld* is not in it), yes, yes, 80 %; Beat 4,800.00 / 21,600.00 (his whole salary is insured, without the AHV allowance); Sarah 11,949.12 / 11,949.12, no, no, *Stundenlohn*; Andrea 60 %, her last percentage of the year; totals 422,642.08 / 421,442.08; no gender column; the download is in the audit trail.

### `UJ-18.S20` — Daily Benefit with Net Compensation
1. **Action:** In December 2027 Marco is ill from `2027-12-06` for ten days (a day counts 1/30 of his monthly salary of CHF 6,000.00, so CHF 200.00, the basis of the payroll and of the insurer). The insurer pays 80 %, CHF 160.00 a day, and the employer continues the pay in full, so his statement says that he is to receive `CHF 2'000.00` for those days. `UP-08` enters on his December draft the line *Taggeld* with 10 days at `CHF 160.00` and the net amount `CHF 2'000.00` from the statement; because the insurer pays instead of the salary for those days, he also enters the one-off line *Lohnkürzung Krankheit* −2,000.00 (10 days × 200.00, subject to AHV), and recomputes (screens: `PayrollRun`, `PayslipPdf`).
2. **Expected:** The draft shows *Taggeld* 1,600.00 without any deduction (the insurer's benefit is not AHV or ALV salary, `REQ-CUST-PAY-014`) and *Netto-Ausgleich* +400.00, the difference to the statement's 2,000.00: a positive adjustment is the employer's top-up, salary subject to AHV/IV/EO and ALV like any one-off line marked subject, so the two lines add up to 2,000.00. The salary lines: 6,000.00 + holiday pay 499.80 − sickness reduction 2,000.00 + *Netto-Ausgleich* 400.00 = AHV-subject 4,899.80; AHV/IV/EO 259.70, ALV 53.90, NBU 58.80, sickness benefit insurance 24.50, BVG 300.00; net salary 4,202.90; net pay with the *Taggeld* 4,202.90 + 1,600.00 = 5,802.90. After the approval Marco's payslip PDF carries the *Taggeld*, the *Netto-Ausgleich* and the sickness reduction.

### `UJ-18.S21` — Warning: BVG Entry Threshold Reached without a BVG Deduction
1. **Action:** On `2027-11-03` `UP-08` enters the profile of the kitchen aide Nina Roos from `2027-11-01`: AHV status *regular*, monthly CHF 3,500.00 at 100 %, no 13th salary, BVG `0.00`; the rate set 2027 holds the entry threshold `23,040.00`. He recomputes the November draft; `UP-09` approves (screens: `PayrollSettings`, `StaffPay`, `PayrollRun`).
2. **Expected:** The draft warns *Nina Roos: BVG-Eintrittsschwelle (23'040.00) erreicht, aber kein BVG-Abzug* (yearly pay 42,000.00); the approval asks for a reason (*Aufnahme in die Pensionskasse ab Januar*), which is stored; the run is not blocked and Nina's payslip has no BVG line.

### `UJ-18.S22` — Warning: Birth Year Contradicts the AHV Status
1. **Action:** In the same November draft `UP-08` has the profile of the kitchen helper Rosa Wirz (born 1961, monthly CHF 1,800.00 at 100 %, no BVG, AHV status *regular*). He sets her status to *past the reference age* and recomputes (screens: `StaffPay`, `PayrollRun`).
2. **Expected:** Before the change the draft warns *Rosa Wirz: Jahrgang 1961, Rentenalter erreicht, AHV-Status ist «regulär»* (AHV/IV/EO 95.40, ALV 19.80 as set); after it the warning is gone and the payslip shows AHV/IV/EO 21.20 (only the part above the allowance of 1,400.00) and no ALV. Her profile has no BVG warning (yearly pay 21,600.00 is below the threshold).

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-18.E1` | Lukas calls `PayrollService.ListRuns` with the raw RPC client and opens the URL of Andrea's September payslip PDF. | `PERMISSION_DENIED`; HTTP 403; nothing is written to the audit trail as a download. |
| `UJ-18.E2` | Andrea (`UP-12`, secretary) looks for the payroll and calls `PayrollService.GetPayProfile` for Lukas. | No *Lohn* menu; `PERMISSION_DENIED`. Her own payslips are listed in her account (screens: `MyPayslips`). |
| `UJ-18.E3` | `UP-08` starts a second regular run for September 2027 while the first exists (also two starts at once) (screens: `PayrollRuns`). | `ALREADY_EXISTS`; one run, one set of payslips; the screen says *Den Lauf September 2027 gibt es schon.* and links to it. |
| `UJ-18.E4` | `UP-08` tries to approve the September draft; then `UP-09`, whose second factor is 25 min old, approves. | `UP-08`: `PERMISSION_DENIED` (only the school admin approves); `UP-09`: the step-up prompt first, then the approval (screens: `Totp`). |
| `UJ-18.E5` | `UP-08` still has the September draft open while `UP-09` approves it, and saves a one-off line for Lukas; then a raw RPC call changes Lukas's BVG line and another deletes the payment file. | `FAILED_PRECONDITION` each time (approved is final); the screen says *Nicht gespeichert: Dieser Lauf ist freigegeben und damit endgültig.* and offers *Korrekturlauf starten*; payslips and file keep their `sha256` (screens: `PayrollRun`). |
| `UJ-18.E6` | On `2028-01-20` `UP-08` starts the January 2028 run without a rate set 2028. | Refused: *Lohnsätze 2028 fehlen.*, with *Sätze 2027 übernehmen und prüfen*; after copying the set the run starts (screens: `PayrollRuns`, `PayrollSettings`). |
| `UJ-18.E7` | `UP-08` enters the IBAN `CH93 0076 2011 6238 5295 8` (wrong check digits), then the QR-IBAN `CH44 3199 9123 0008 8901 2`, then the AHV number `756.9217.0769.84`. | Each is refused at input with the reason (check digits; a QR-IBAN cannot receive salary payments; AHV check digit); nothing is saved (screens: `StaffPay`). |
| `UJ-18.E8` | In the November 2027 run no hours are entered for Sarah; `UP-09` approves (screens: `PayrollRun`). | Warning *Sarah Kunz: keine Stunden*; the approval needs a reason; Sarah gets no payslip for November and no notice. |
| `UJ-18.E9` | The notices of S5 are delivered by email (Mailpit) and to a push subscription. | The email names the month and the link to *Meine Lohnabrechnungen*, never an amount, IBAN or name of another person; the push text is neutral. |
| `UJ-18.E10` | Elena leaves on `2027-10-31` (offboarding, her account is locked); the November run is started; in January `UP-08` creates the certificates (screens: `StaffPay`, `PayrollYearEnd`, `SalaryCertificatePdf`). | No November payslip for Elena; her certificate covers `01.01.2027–31.10.2027` with field 1 salary 41,600, field 11 net 36,638 and field 12 withholding tax 578 (578.20: September and October, 2 × 289.10; her rate is entered from September); the list marks her *Konto gesperrt, per Post schicken*; `UP-08` downloads it to post it to her. |
| `UJ-18.E11` | `UP-08` changes Lukas's IBAN; `UP-09` and the DPO `UP-10` open the audit trail. | An entry *Lohnprofil geändert: iban* with actor and time and no value; the payment-file download of S7 is listed (screens: `AuditTrail`, `StaffPay`). |
| `UJ-18.E12` | Before the October 2027 run, Sarah's September hours turn out to be 18, not 20; `UP-08` corrects them in a correction run for September, `UP-09` approves it, then the October run (Sarah 20 hours) is started (screens: `PayrollRun`, `PayslipPdf`). | Correction: Sarah 932.01 → 838.83, difference −93.18; no payment file for it; Sarah's October payslip carries the line *Korrektur September 2027* −93.18 and nets 838.83. |
| `UJ-18.E13` | After S16 `UP-08` uploads the same file again, with two more rows: one whose IBAN has wrong check digits and one for `ehemalig@example.ch`, which belongs to no staff member. | Dry run: *0 neu, 5 schon vorhanden, 2 Fehler*; the five are listed as skipped and stay unchanged; the errors name file, line and column (IBAN check digits; unknown staff member) without showing the IBAN; the import adds nothing (screens: `StaffPay`). |
| `UJ-18.E14` | `UP-08` uploads `pay_profiles.csv` with three new rows: AHV number `7561234567897` (no dots, valid) with bank text *Kantonalbank, Konto 12-345*; AHV number `7561234567890` (wrong check digit) with a valid IBAN; a valid row with the cost centre *Sek I*, which the settings do not hold. | Dry run: *0 neu, 3 Fehler*; the errors name file, line and column (*IBAN ungültig*; *AHV-Nummer: Prüfziffer*; *Kostenstelle unbekannt*) without showing an IBAN or AHV number; nothing is guessed, and nothing is imported while the file has an error (screens: `StaffPay`). |
| `UJ-18.E15` | `UP-08` sets Marco's two 13th-salary months both to *November*. | Refused: *Bitte zwei verschiedene Monate wählen.*; nothing saved (screens: `StaffPay`). |
| `UJ-18.E16` | `UP-08` requests the insurers' list for 2029, for which no run is approved. | Refused: *Für 2029 gibt es keinen abgeschlossenen Lauf.*, with a link to the runs (screens: `PayrollYearEnd`). |
| `UJ-18.E17` | `UP-08` enters on Lukas's December 2027 draft a *Taggeld* of 2 days at `CHF 150.00` with the statement's amount `CHF 300.00`; he is not insured for the daily sickness benefit. | Warning *Lukas Meier: nicht bei der Taggeldversicherung versichert*; the line stays; the approval needs a reason (screens: `PayrollRun`). |
| `UJ-18.E18` | The November draft holds Andrea (BVG `140.00`, yearly pay 49,920.00 since S11) and the student helper Jonas Rey (monthly CHF 1,500.00, yearly 18,000.00, no BVG, born 2010). | No BVG warning for either: Andrea has a deduction, Jonas is below the threshold; Beat (*past the reference age*, no BVG) is not warned either (screens: `PayrollRun`). |
| `UJ-18.E19` | In the November 2027 draft Jonas Rey (born 2010) has AHV status *regular*. | Warning *Jonas Rey: Jahrgang 2010, AHV-pflichtig erst ab 2028*; `UP-09` approves with a reason; nothing is refused and nothing is computed from the age (screens: `PayrollRun`). |
| `UJ-18.E20` | The settings map no account for *Familienzulagen*; `UP-08` exports the booking CSV of the approved September 2027 run (Claudia's family allowances are in it), then maps the account and exports again (screens: `PayrollSettings`, `PayrollRun`). | The first export is refused (a booking line without an account would be rejected by Banana and the fiduciary): *Konto fehlt für: Familienzulagen*, with the list of every unmapped line type and the link *Kontenzuordnung*; no file is created or archived. After the mapping the CSV has one booking each for gross wages, every deduction, every employer contribution and the net pay, and debits equal credits. |
| `UJ-18.E21` | The setup of this step (not the seed) adds three helpers from `2027-11-01`, each monthly CHF 2,400.00, no BVG: Lea Brand with the 13th salary *monthly*; Tom Egli with the 13th salary *with December*, whose employment ends on `2027-11-20`; Ivo Hug with the 13th salary in two payments (June and December), whose employment ends on `2027-11-30`. `UP-08` computes the November 2027 draft (screens: `StaffPay`, `PayrollRun`, `PayslipPdf`). | Lea's payslip carries *13. Monatslohn* 200.00 (one twelfth in each month employed). Tom's November run is his last: it pays the pro rata 13th salary 200.00 (*1 von 12 Monaten*, November counted in full although it ends on the 20th), and he has no December payslip. His monthly salary is not cut by days: the draft names the end (*Anstellung endet am 20.11.2027*), and finance enters a one-off line if part of the month is not paid. Ivo's November payslip carries both halves, 100.00 and 100.00 (*1 von 12 Monaten*): the June half lies before his start, the December half after his end. |
| `UJ-18.E22` | As in `UJ-18.S20`, but the insurer's statement says `CHF 1'549.98` for the ten days while the *Taggeld* is 1,600.00 (screens: `PayrollRun`). | *Netto-Ausgleich* −50.00 (−50.02 rounded to 5 Rappen), without any deduction and outside the AHV and ALV salary: the AHV-subject salary is 4,499.80 (6,000.00 + holiday pay 499.80 − sickness reduction 2,000.00), and the year-end lists count the reduction line only. |
| `UJ-18.E40` | In S40 `UP-08` enters the QR-IBAN `CH44 3199 9123 0008 8901 2` as the salary account (screens: `PayrollSettings`). | Refused at input: *Das ist eine QR-IBAN. Von ihr kann keine Zahlung ausgehen.*; nothing is saved. |
