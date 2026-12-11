# User Journey `UJ-06`: nDSG Health Consent, Tamper-Evident Audit Log & OS M365 Lifecycle

- **Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora, 14), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-09` (School Admin), `UP-10` (DPO Marc)
- **Requirements:** `REQ-CUST-OPS-005`, `REQ-CUST-GOV-002`–`REQ-CUST-GOV-008`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-018`, `REQ-TECH-DB-004`, `REQ-TECH-DB-006`, `REQ-TECH-DB-008`, `REQ-TECH-SEC-005`, `REQ-TECH-SEC-006`
- **Features:** `health`: S1, E1, E4, E5, E7. `epochs` + `m365`: S2, E9. Core: S3–S5, E2, E6, E8.
- **Preconditions:** Leo (Grade 3) and Nora (Grade 8, OS) enrolled; field key `v1`; the app role may only execute the granted `audit` functions (`append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune`). Nora has a health note (*hay fever*) with consent. Local Graph test server with `429` + `Retry-After`, `404` for young groups, async team creation.

## Scenarios

### `UJ-06.S1` — Health Consent, AES-GCM+AAD Storage & Access Log
1. **Action:** `UP-01` grants health consent for Leo (photo consent stays declined) and saves the tag *Peanut (anaphylaxis, EpiPen in backpack)* and the note *"Paediatric allergist Dr. Huber, annual check-up"*. She also adds *Ruth Keller* (grandmother, pickup allowed) as second emergency contact. `UP-04` opens Leo's emergency card before the excursion.
2. **Expected:** The note is stored encrypted, bound to Leo and the field. The kitchen tablet shows only the tag *Peanut (anaphylaxis)* (consent-gated, not health tier). The emergency card lists both contacts in priority order. `UP-10`'s audit viewer lists `CREATE` (`UP-01`) and `READ` (`UP-04`) with actor, time, student and purpose; `VerifyChain` reports `VALID` ([ADR-08](../DECISIONS.md)).

### `UJ-06.S2` — Co-Consent (Art. 16 ZGB) & OS Microsoft 365 Lifecycle
1. **Action:** `UP-01` and Nora both grant the M365 consent. The Epoch 2 enrolment window closes and coach `UP-04` confirms Nora's plan.
2. **Expected:** No M365 job for Leo (below the Microsoft 365 grade, default OS 7). For Nora's offering *Holzwerkstatt II*: class and team (template `educationClass`, owner `UP-04`) created and polled, Nora added (school email and name only); `429`/`404` retried; `TEAM_READY` without waiting for OneNote; *Open in Microsoft Teams* appears live.
3. **Action:** Epoch 2 ends; later an OS test student is withdrawn mid-year.
4. **Expected:** The team is archived (`isArchived = true`). The withdrawal ends the enrollment and its dependent periods in one transaction, and a job removes the student's M365 memberships.

### `UJ-06.S3` — nDSG Data Export & Download Logging
1. **Action:** `UP-04` uploads Nora's *Lernbericht* PDF; `UP-01` downloads it, then requests her data export (Art. 25/28 nDSG).
2. **Expected:** The download is logged. The export (JSON + summary PDF) contains all family and child data, consents, invoices and messages; `EXPORT` is written via `audit.append`.

### `UJ-06.S4` — Rectification & Deletion vs. Retention
1. **Action:** `UP-01` asks to correct Leo's misspelled middle name and to delete an excursion photo and a 2-year-old absence note.
2. **Expected:** `UP-10` gets a task with a 30-day counter. The name is corrected (admin audit row); photo and note are deleted. The answer to `UP-01` states that finalized invoices naming Leo are blocked, not deleted (GeBüV, 10 years).

### `UJ-06.S5` — Processing Register & Privacy Notice Re-Acknowledgement
1. **Action:** `UP-10` exports the processing register. `UP-09` publishes a privacy-notice update (new SMTP processor).
2. **Expected:** The register lists purpose, retention and processors per data category (Microsoft 365 for students from the Microsoft 365 grade, EU/EFTA-hosted; storage in Switzerland). At their next login all users acknowledge the new notice; the version is stored.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-06.E1` | SQL copies Leo's encrypted note into Nora's row; Nora's profile is read. | Decryption fails (AAD mismatch); high-severity alert; no data returned. |
| `UJ-06.E2` | As schema owner, change 1 byte of an audit entry. | `VerifyChain` names the broken link; alert email to operator and DPO; the daily off-host export still has the original. |
| `UJ-06.E4` | `UP-01` revokes Nora's health consent, then her M365 consent. | Nora's health note vanishes from operational views at once; M365 removal from active classes is queued at once. |
| `UJ-06.E5` | `UP-01` revokes Leo's health consent while he has the anaphylaxis tag. | Details and note hidden at once. Only the flag *"safety-critical allergy: contact parents"* stays for supervising staff (kitchen, teachers, care) until `UP-09` closes a follow-up task with the parents: the vital-interest exception of `REQ-CUST-GOV-004`, recorded in the audit log. |
| `UJ-06.E6` | A data-export request has been open for 25 days. | DPO dashboard shows it amber; red at 30 days. |
| `UJ-06.E7` | Decrypt with a `key_version` no longer in `SCHULKERN_FIELD_KEYS`. | `CiphertextKeyUnavailable` + alert; never empty data. |
| `UJ-06.E8` | Finance (`UP-08`) and another family's guardian request Nora's *Lernbericht* PDF by URL. | `PERMISSION_DENIED` for both; no entry in the download log except the denial. A second upload by `UP-04` becomes version 2; version 1 stays in the history. |
| `UJ-06.E9` | Every request the M365 job of `UJ-06.S2` sent to the Graph test server is inspected. | Only school email, display name and class/epoch membership; no health, absence, address or finance field in any payload. |
