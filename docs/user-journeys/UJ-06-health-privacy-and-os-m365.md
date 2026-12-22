# User Journey `UJ-06`: nDSG Health Consent, Tamper-Evident Audit Log & OS M365 Lifecycle

- **Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora, 14), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-12` (Secretary Andrea)
- **Requirements:** `REQ-CUST-OPS-005`, `REQ-CUST-GOV-002`–`REQ-CUST-GOV-008`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-018`, `REQ-TECH-DB-004`, `REQ-TECH-DB-006`, `REQ-TECH-DB-008`, `REQ-TECH-SEC-005`, `REQ-TECH-SEC-006`, `REQ-TECH-SEC-013`
- **Features:** `health`: S1, S20, S21, E1, E2, E4, E5, E7, E20, E21. `epochs` + `m365`: S2, E9. Core: S3–S5, E6, E8.
- **Preconditions:** Leo (Grade 3) and Nora (Grade 8, OS) enrolled; field key `v1`; the app role may only execute the granted `audit` functions (`append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune`). Nora has a health note (*hay fever*) with consent. Local Graph test server with `429` + `Retry-After`, `404` for young groups, async team creation.
- **Phone (390 px):** S1 also runs in the phone project (boards `HealthProfile`, `EmergencyCard`, `HealthAccessLog`).

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios

### `UJ-06.S1` — Health Consent, AES-GCM+AAD Storage & Access Log
1. **Action:** `UP-01` opens *Gesundheit und Notfall* from Leo's entry on *Start*, clicks *Einwilligung erteilen* for *Gesundheitsangaben* (*Fotos* stays *Abgelehnt*) and saves the allergy *Erdnuss*, marked *Lebensbedrohlich*, the *Notfallhinweis* *«EpiPen im Rucksack»* and the *Notiz* *«Kinderallergologe, jährliche Kontrolle»*. She adds *Ruth Keller* (*Grossmutter*, *Darf abholen*) as second emergency contact. Before the excursion `UP-04` opens Leo's *Notfallkarte* and confirms with his second factor. `UP-10` filters *Zugriffe* on Leo and clicks *Jetzt prüfen* (screens: `Home`, `HealthProfile`, `EmergencyCard`, `HealthAccessLog`).
2. **Expected:** The page tells her for each entry who reads it, and lists under *Wer darf was lesen* the roles and that every access is logged. *Notfallhinweis* and *Notiz* are stored encrypted, bound to Leo and the field *(Go)*. The kitchen tablet shows only *Erdnuss (Anaphylaxie)* (consent-gated tag, not health tier). The emergency card shows allergy, *Notfallhinweis* and both contacts in priority order with their numbers, not the note, and says that this access is logged. The access log lists *Erfasst* (`UP-01`) and *Gelesen* (`UP-04`, purpose *Notfallkarte*) with person, time, student and field names, never the content; the chain reads *Unverändert* (`VerifyChain` reports `VALID`, [ADR-08](../DECISIONS.md)), and `UP-10`'s own look is an entry too *(Go)*.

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

### `UJ-06.S20` — Order and Removal of the Emergency Contacts
1. **Action:** `UP-01` moves *Ruth Keller* up and later removes her; `UP-04` has Leo's *Notfallkarte* open (screens: `HealthProfile`, `EmergencyCard`).
2. **Expected:** The card follows live: Ruth Keller is number 1, then only Mirjam Keller is left. The last contact offers no removal. The contacts need no health consent.

### `UJ-06.S21` — The Coach Reads the Parents' Note
1. **Action:** On Leo's *Notfallkarte*, opened from his student page, `UP-04` (class teacher and coach) clicks *Notiz lesen* (screens: `PersonDetail`, `EmergencyCard`, `HealthAccessLog`).
2. **Expected:** The note opens; `UP-10`'s log has a second entry *Gelesen* for the field *Notiz* with the purpose *Notiz der Eltern*. *(Go)* A substitute in her window reads the card, and the note answers `PERMISSION_DENIED`, logged.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-06.E1` | SQL copies Leo's encrypted note into Nora's row; Nora's profile is read. | Decryption fails (AAD mismatch); high-severity alert; no data returned. |
| `UJ-06.E2` | As schema owner, change 1 byte of audit entry 1281; the daily check runs (`clock.Clock`), and `UP-10` opens *Zugriffe* (screens: `HealthAccessLog`). | The page reads *Gebrochen bei Eintrag 1'281* and marks the entry: `VerifyChain` names the broken link; alert email to operator and DPO without a student or a health detail; the daily off-host export still has the original. |
| `UJ-06.E4` | `UP-01` revokes Nora's health consent, then her M365 consent. | Nora's health note vanishes from operational views at once; M365 removal from active classes is queued at once. |
| `UJ-06.E5` | `UP-01` clicks *Zurückziehen* next to *Gesundheitsangaben* and confirms, while Leo has the life-threatening allergy; `UP-04` and `UP-09` have their pages open; two days later `UP-09` talks to her and clicks *Geklärt, Hinweis entfernen* (screens: `HealthProfile`, `EmergencyCard`, `Dashboard`, `Notifications`, `HealthAccessLog`). | Before she confirms, the page says what disappears and what stays. *Notfallhinweis* and *Notiz* are gone at once, live. Only the flag *"Sicherheitskritische Allergie: Eltern kontaktieren"* stays for supervising staff (kitchen, teachers, care): the vital-interest exception of `REQ-CUST-GOV-004`, recorded in the access log as such. `UP-09` gets the notice *"Bitte mit den Eltern von Leo Keller sprechen"*, which names no health detail, and the to-do on *Übersicht*. Without confirming the talk she cannot close it (*"Bitte zuerst das Gespräch bestätigen."*); closed, the flag disappears live and `UP-01` gets a notice. A new consent of the parents closes the to-do too *(Go)*. |
| `UJ-06.E6` | A data-export request has been open for 25 days. | DPO dashboard shows it amber; red at 30 days. |
| `UJ-06.E7` | The server runs with a `SCHULKERN_FIELD_KEYS` that no longer holds the `key_version` of Leo's entries; `UP-01` opens *Gesundheit und Notfall* (screens: `HealthProfile`). | `CiphertextKeyUnavailable` + alert. The page reads *"Leos Angaben lassen sich gerade nicht lesen. Es ist nichts gelöscht."* and marks the two fields *Nicht lesbar*, with *Nochmals versuchen* and without editing; never empty data. The allergy (core tag) and the emergency contacts still show. |
| `UJ-06.E8` | Finance (`UP-08`) and another family's guardian request Nora's *Lernbericht* PDF by URL. | `PERMISSION_DENIED` for both; no entry in the download log except the denial. A second upload by `UP-04` becomes version 2; version 1 stays in the history. |
| `UJ-06.E9` | Every request the M365 job of `UJ-06.S2` sent to the Graph test server is inspected. | Only school email, display name and class/epoch membership; no health, absence, address or finance field in any payload. |
| `UJ-06.E20` | `UP-08` (finance) and `UP-12` (secretary) request Leo's health profile through the raw RPC; `UP-10` filters *Zugriffe* on *Abgelehnt* (screens: `HealthAccessLog`). | `PERMISSION_DENIED` for both, no data returned; the log lists both as *Abgelehnt* with person, role, time and student. With a filter that matches nothing the page says so. |
| `UJ-06.E21` | `UP-04` searches *Notfallkarten* for Ben Aeschlimann, who is neither in his class nor his coachee, and requests his card through the raw RPC (screens: `EmergencyCard`). | *"Kein Kind mit diesem Namen in deiner Klasse oder unter deinen Coachees."*; the call answers `PERMISSION_DENIED`, logged. |
