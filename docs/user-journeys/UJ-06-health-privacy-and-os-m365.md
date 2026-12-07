# User Journey `UJ-06`: nDSG Health Consent, Tamper-Evident Audit Log & OS M365 Lifecycle

- **Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS student Nora, 14), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-09` (School Admin), `UP-10` (DPO Marc)
- **Requirements:** `REQ-CUST-GOV-002` – `REQ-CUST-GOV-008`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-018`, `REQ-TECH-SEC-005`, `REQ-TECH-SEC-006`, `REQ-TECH-DB-004`, `REQ-TECH-DB-006`
- **Preconditions:**
  1. Leo (Grade 3) and Nora (Grade 8, `school_level = 'OS'`) enrolled.
  2. `AES-256-GCM` key `key_version = 1`; hash-chained `audit` schema owned by `schulkern_audit_owner`, app role limited to `audit.append`.
  3. Graph v1.0 test server: `429` + `Retry-After`, `404` for groups younger than 15 min, async team creation.

## Scenarios

### `UJ-06.S1` — Health Consent, AES-GCM+AAD Storage & DSV Audit
1. **Action:** `UP-01` grants *Health & Emergency Care Consent* for Leo (*Photo/Website Consent* stays declined) and saves tag `Peanut (Anaphylaxis — EpiPen in backpack)` and note `Pediatric allergist Dr. Huber, annual checkup`.
2. **Expected:**
   - `student_health_profiles`: `AES-256-GCM`, `AAD = leo_id:medical_note`.
   - `UP-05`'s meal tablet shows only `Peanut (Anaphylaxis)`.
   - `UP-04` reads Leo's emergency card before the forest excursion.
   - `UP-10`'s Audit Verifier shows `CREATE` (`UP-01`) and `READ` (`UP-04`) with actor, timestamp, student ID, purpose; `VerifyChain() == VALID` (Art. 4 Abs. 5 DSV).

### `UJ-06.S2` — Co-Consent (Art. 16 ZGB) & OS Microsoft 365 Lifecycle
1. **Action:** `UP-01` and Nora grant *OS Microsoft 365 Workspace Consent*. `UP-09` publishes OS Epoch 2 allocations.
2. **Expected (`background_jobs`):**
   - Leo: zero M365 jobs (`school_level < OS`).
   - Nora's class: `POST /education/classes` (app-only) → `POST /teams` with `educationClass` template bound to the class group, `UP-04` as owner → poll the async operation → add Nora via `/groups/{id}/members` (school email and display name only).
   - Simulated `429 Retry-After: 1` and `404` (group younger than 15 min) are retried.
   - `m365_sync_bindings` → `TEAM_READY` without waiting for OneNote.
   - Nora's open portal shows *Open in Microsoft Teams* without reload.
3. **Action:** Epoch 2 ends.
4. **Expected:** `POST /teams/{id}/archive`; team `isArchived = true`.
5. **Action:** An OS test student is withdrawn mid-year.
6. **Expected:** `student_enrollments.active_period` and child `PERIOD` rows end in one `pgx.Tx`; a job revokes M365 memberships and account access.

### `UJ-06.S3` — nDSG Data Export & Download Logging
1. **Action:** `UP-04` uploads Nora's Semester 1 *Lernbericht* PDF; `UP-01` downloads it, then requests an Art. 25 / Art. 28 nDSG data export.
2. **Expected:** Download logged. Export: JSON + summary PDF of all family and child data, consents, invoices, communications; `EXPORT` written via `audit.append`.

### `UJ-06.S4` — Rectification & Deletion vs. Retention
1. **Action:** `UP-01` requests correction of Leo's misspelled middle name and deletion of an excursion photo and a 2-year-old absence note.
2. **Expected:** `UP-10` gets a task with a 30-day counter. Name corrected (admin audit row); photo and note deleted. The report says finalized invoices naming Leo are blocked, not deleted (GeBüV 10 y); `UP-01` gets this decision.

### `UJ-06.S5` — Processing Register & Privacy Notice Re-Acknowledgement
1. **Action:** `UP-10` exports the processing register. `UP-09` publishes a notice update (new SMTP processor).
2. **Expected:** Register lists per data category: purpose, retention, processors (Microsoft 365 for OS only, EU/EFTA-hosted), storage location (Switzerland). At next login every user must acknowledge the notice; stored with the notice version.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-06.E1` | SQL copies Leo's encrypted `medical_note` `BYTEA` into Nora's row; Nora's profile is read. | Decryption fails (`AAD` mismatch `leo_id != nora_id`); high-severity alert; no data returned. |
| `UJ-06.E2` | As schema owner, change 1 byte of an audit entry. | `VerifyChain()` names the broken SHA-256 link; alert email to operator and DPO; daily off-host export still has the original. |
| `UJ-06.E4` | `UP-01` revokes *Health Consent* (or *M365 Consent*). | Health fields vanish from operational views (admin follow-up if safety-critical); M365 removal from active classes queued at once. |
| `UJ-06.E5` | Health consent revoked while Leo has a safety-critical anaphylaxis tag. | Details hidden at once; *"safety-critical allergy: contact parents"* flag stays for kitchen and teachers until `UP-09` closes a follow-up task; logged as vital-interest processing. |
| `UJ-06.E6` | DSAR open 25 days. | DPO dashboard amber; red at 30 days (Art. 25 nDSG). |
| `UJ-06.E7` | `Decrypt` with a `key_version` removed from `SCHULKERN_FIELD_KEYS`. | `CiphertextKeyUnavailable` + alert; never empty data. |
