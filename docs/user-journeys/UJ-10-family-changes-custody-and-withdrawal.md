# User Journey `UJ-10`: Address & Guardian Changes, Custody Restrictions & Mid-Year Withdrawal

- **Actors:** `UP-14` (Anna & Daniel Graf), `UP-02` (Reto & Sandra Wyss), `UP-01` (Parent Mirjam), `UP-12` (Secretary Andrea), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-03` (OS Student Nora), `UP-07` (Care Claudia), `UP-04` (Coach Lukas)
- **Requirements:** `REQ-CUST-ACAD-002`, `REQ-CUST-FIN-005`, `REQ-CUST-FIN-011`, `REQ-CUST-FIN-012`, `REQ-CUST-GOV-010`, `REQ-CUST-GOV-011`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-019`, `REQ-CUST-GOV-024`, `REQ-CUST-ADM-007`, `REQ-CUST-ADM-009`, `REQ-CUST-SAFE-012`, `REQ-TECH-SYS-009`, `REQ-TECH-DB-001`, `REQ-TECH-DB-008`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-009`, `REQ-TECH-QA-010`
- **Features:** all enabled, though every step itself is core. Feature effects: invoices `finance` (S1, S4), pickup `care`/`safety` (S2, S3), `m365` (S4, E4), module enrolments `epochs` (S4). Period, retention and deletion hooks of every feature run in S4 and S5, even for a disabled feature.
- **Preconditions:** Lina Graf: Anna (sole custody, billing), Daniel (info-only, Art. 275a ZGB). Mael: 50/50 contract (`CHF 575.00` each per month); Sandra moves Thun → Spiez on `2027-03-01`. The invoice of a month is issued on the first day of the month before. Nora's tuition is `CHF 1'260.00` per month (10 % sibling discount included); January and February 2027 are invoiced. Notice: 3 months to the end of a month (the default of the withdrawal settings). `CHF 1'000.00` Keller deposit. Today is `2027-01-11` (`clock.Clock`) unless a step sets another date.
- **Phone (390 px):** S1, S2, S3 and S4 also run in the phone project (boards `AddressChange`, `Account`, `Guardians`, `PersonEdit`, `PersonDetail`, `Withdrawal`). A step without `(screens: …)` is a Go integration test on the real binary, except `E1`, which is a raw-RPC denial in Playwright.

## Scenarios

### `UJ-10.S1` — Address Change Effective from a Future Date
1. **Action:** On `2027-01-15` Sandra opens *Konto → Adresse ändern* and enters street *Seestrasse 3*, *3700 Spiez*, valid from `2027-03-01`; she takes the proposed split into street *Seestrasse* and house number *3* and saves. On `2027-01-18` `UP-08` confirms the address in *Familienänderungen* (screens: `Account`, `AddressChange`, `Dashboard`).
2. **Expected:** The form says that Reto does not see the address and that finance is told. Until `UP-08` confirms, it reads *Zu bestätigen* and Sandra can change it or take it back; afterwards it reads *Bestätigt* with date and name, and she is told. The invoice issued on `2027-02-01` shows Thun, the one issued on `2027-03-01` shows Spiez, QR payload included; Reto sees neither address. `UP-09`'s overview lists *Haltestelle prüfen: Mael Wyss*. One audit row.

### `UJ-10.S2` — New Guardian Joins a Patchwork Household
1. **Action:** `UP-09` adds Anna's partner *Marco Lehmann* as Lina's guardian with the pickup right only and invites him; Marco accepts and opens *Start* (screens: `PersonEdit`, `Guardians`).
2. **Expected:** No right is preselected for a person added by hand; the effect line says that Marco is told and Anna and Daniel are not. Marco is on `UP-07`'s pickup list for Lina (*neu seit 11.01.2027*). He sees only times, dates and announcements, no learning reports, invoices or health data; Daniel's view is unchanged.

### `UJ-10.S3` — Custody Change Takes Effect Immediately
1. **Action:** A court restricts Reto's custody today. With his 2 tabs open (one with a half-filled absence form), `UP-09` sets him to *Nur Information* (he keeps *Rechnungen*) with the reason, and records a pickup restriction (*Abholverbot*) with the document *KESB 2027-014* in the one form for it (`UJ-09.S32`), linked from the page (screens: `PersonEdit`, `PickupRestrictions`, `PersonDetail`, `Guardians`, `AddressChange`, `Notifications`).
2. **Expected:** Live, both tabs show the reduced view with *Deine Rechte für Mael haben sich soeben geändert* and the rights before → after; he stays logged in. Sending the absence gets `PERMISSION_DENIED` and the page says that nothing was saved. The restriction shows as a red banner with document and validity on Mael's person page and on `UP-07`'s pickup list, and nowhere in Reto's view, notice or data export. Billing is unchanged: Reto still opens his invoices, and `UP-08` gets the task *Vertrag prüfen*, without the reason. Reto is told what changed, Sandra is not; from then on he gets no notice about Mael, because the restriction names him (his own rights and invoices excepted). All audited, old → new, with the reason.

### `UJ-10.S4` — Mid-Year Withdrawal with Exit Checklist & Final Invoice
1. **Action:** On `2027-01-14` `UP-01` opens *Konto → Kind abmelden* and withdraws Nora, last day `2027-02-12`; the form shows the contract end `2027-04-30`. On `2027-01-15` `UP-09` opens the request from the overview, sees what ends and the final invoice, and confirms the exit `2027-02-12` with tuition to `2027-04-30` (screens: `Account`, `Withdrawal`, `Dashboard`, `StudentDocuments`, `SchoolConfirmationPdf`, `FamilyFinance`, `ProRataInvoicePdf`, `Notifications`).
2. **Expected:** Until the confirmation nothing changes for Nora, and `UP-01` can take the request back. One transaction ends Nora's schedules, module enrolments and subscriptions on `2027-02-12`, then her enrollment. Final invoice: March and April 2027 (`2 × CHF 1'260.00`) minus the deposit, `CHF 1'520.00`, with the calculation. `UP-01`, coach `UP-04`, class teacher Petra Lang and the teachers of Nora's offerings are told (last day, who), never the reason. The checklist shows each point as done, planned or by hand, among them *Wohngemeinde über den Austritt informieren*. On `2027-02-13` Nora's account is disabled and her M365 removal is queued. The *Schulbestätigung* PDF carries a verification code, which the office finds on Nora's documents page. `UP-01` stays active (Leo) and can download Nora's documents until `2028-02-12`.

### `UJ-10.S5` — Retention Expiry After Exit
1. **Action:** `clock.Clock` passes the retention dates of Nora's data.
2. **Expected:** The nightly job deletes absence notes, messages and expired documents, anonymises attendance; invoices stay blocked 10 years after fiscal year-end. `UP-10` reviews the report.

### `UJ-10.S30` — Withdrawal Settings of the School
1. **Action:** `UP-09` opens *Einstellungen → Austritt*, sets the notice period to 2 months to the end of a month, partial months *nach Schultagen* and the documents to 18 months, adds the point *Bibliotheksbücher zurück* to the checklist by hand and saves (screens: `SettingsSchool`).
2. **Expected:** The defaults were 3 months to month end, by calendar days, 12 months, and the two points of the partner school. A new withdrawal of Leo with the last day `2027-02-12` proposes the contract end `2027-03-31`; a withdrawal that is already confirmed keeps its dates, and a new offer of admission names the new period. One audit row (before → after).

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-10.E1` | Info-only Daniel withdraws Lina. | `PERMISSION_DENIED`. |
| `UJ-10.E2` | On `2027-01-11` Anna changes her login email with *E-Mail ändern* and confirms the link sent to the new address; a second time Anna's old address clicks *Änderung stoppen* (screens: `Account`, `LoginSent`). | Links to both addresses. The account shows the change as *Noch nicht wirksam* with the time until which the old address may object; until then she signs in with the old one. It applies 24 h after the new address confirmed; her other sessions are revoked. The objection stops the change, and the old address stays. |
| `UJ-10.E3` | A guardian is removed while holding an unused WS ticket. | Ticket deleted in the same transaction; redeem fails `401`. |
| `UJ-10.E4` | After S4 (Epoch 3 runs, Nora is in a team). | Her membership is removed on `2027-02-13`; the team stays for the others. |
| `UJ-10.E5` | `UP-09` and Ruth Ammann, who holds the school admin role for this step, edit Reto's flags at once; `UP-09` saves second (screens: `PersonEdit`). | The second save gets `ABORTED: STALE`: the page names who changed the person, shows the new state and asks to check and save again; nothing is overwritten. |
| `UJ-10.E6` | An optional 10th-year student turns 18 (`REQ-CUST-GOV-019`). | Student asked to take over data rights; guardian access to messages, reports and health data becomes consent-based (default off); a paying guardian keeps invoices. |
| `UJ-10.E7` | A new pupil (*Alma Zurbriggen*, grade *3. Klasse*, `CHF 1'265.00` per month) starts on `2027-03-15`, in the middle of the month (screens: `FamilyFinance`, `ProRataInvoicePdf`). | The first invoice bills March pro rata by day and shows the calculation, on the screen and in the PDF: `CHF 1'265.00 × 17 / 31 = CHF 693.70`; from April the full instalment. |
| `UJ-10.E8` | At a withdrawal the final invoice (`CHF 600.00`) is lower than the `CHF 1'000.00` deposit. | The invoice is settled from the deposit; the remaining `CHF 400.00` becomes a credit that `UP-08` pays out through the refund flow (`UJ-05.S8`). |
