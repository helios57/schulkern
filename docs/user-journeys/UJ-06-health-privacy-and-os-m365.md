# User Journey `UJ-06`: nDSG Health Consent, Tamper-Evident Audit Log & OS M365 Lifecycle

- **Primary Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora, Age 14), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-09` (School Admin), `UP-10` (DPO / Auditor Marc)
- **Covered Customer Requirements:** `REQ-CUST-GOV-002` – `REQ-CUST-GOV-008`, `REQ-CUST-GOV-014`, `REQ-CUST-GOV-018`
- **Covered Technical Requirements:** `REQ-TECH-SEC-005`, `REQ-TECH-SEC-006`, `REQ-TECH-DB-004`, `REQ-TECH-DB-005`, `REQ-TECH-DB-006`

---

## Preconditions (Test Seed)
1. Primary student **Leo** (Grade 3) and OS student **Nora** (Grade 8, `school_level = 'OS'`) are enrolled.
2. Separate `AES-256-GCM` key (`key_version = 1`) and isolated append-only hash-chained audit sink (test-local directory owned by a separate OS user, mirroring `/var/lib/schulkern-audit/` in production) are active.
3. Local HTTP test server simulating Microsoft Graph v1.0 Education & Teams endpoints (`Retry-After` 429 + async SharePoint `filesFolder` readiness) is running.

---

## Happy-Path Scenarios

### `UJ-06.S1` — Granular Health Consent, AES-GCM+AAD Storage & Art. 4 DSV Read/Write Audit Trail
1. **Action:** `UP-01` grants explicit *Health & Emergency Care Consent* for Leo (leaving *Photo/Website Consent* declined!) and saves:
   - Dietary/Allergy tag: `Peanut (Anaphylaxis — EpiPen in backpack)`
   - Confidential medical note: `Pediatric allergist Dr. Huber, annual checkup`.
2. **Expected Crypto & Role Visibility:**
   - Stored in `student_health_profiles` encrypted with `AES-256-GCM` and `AAD = tenant_id:leo_id:medical_note`.
   - `UP-05` (Kitchen) sees **only** `Peanut (Anaphylaxis)` on the meal prep tablet.
   - `UP-04` (Leo's teacher) opens Leo's emergency medical card prior to the forest excursion → reads action plan.
3. **Expected Art. 4 Abs. 5 DSV Audit Verification:**
   - `UP-10` (DPO Marc) opens the Audit Verifier: sees tamper-evident hash-chained entries for `UP-01`'s `CREATE` and `UP-04`'s `READ` (actor, timestamp, student ID, purpose), with `VerifyChain() == VALID` stored outside PostgreSQL.

### `UJ-06.S2` — Adolescent Co-Consent (Art. 16 ZGB) & OS Microsoft 365 Provisioning Lifecycle
1. **Action:** `UP-01` and capable 14-year-old OS student `UP-03` (Nora) grant *OS Microsoft 365 Workspace Consent*. `UP-09` publishes OS Epoch 2 allocations.
2. **Expected Async Job Flow (Pure-Go Graph REST Client):**
   - Primary student **Leo** receives **zero** M365 sync jobs (`school_level < OS`).
   - For Nora's OS class & Epoch 2 module, `background_jobs` creates `educationClass`, assigns `UP-04` as explicit `teachers/$ref` Owner, adds Nora to `members/$ref` (sending **only** school email + display name), calls `PUT /groups/{id}/team`, handles a simulated `HTTP 429 Retry-After: 1` cleanly, and transitions `m365_sync_bindings` to `TEAM_READY` **without hanging on app-only OneNote tab initialization**.
   - Nora's (`UP-03`) open OS portal lights up the *Open in Microsoft Teams* link **live without reload**.
3. **Action (Epoch End & Student Withdrawal):** Epoch 2 ends → job archives Epoch 2 Team (`isArchived = true`, read-only). Later, test triggers mid-year withdrawal for an OS test student → `student_enrollments.active_period` and child `PERIOD` tables soft-terminate cleanly in one `pgx.Tx`, and deprovisioning job revokes M365 group memberships/account access.

### `UJ-06.S3` — Art. 25 / Art. 28 nDSG Subject Data Export & Document Download Logging
1. **Action:** `UP-04` uploads Nora's Semester 1 *Lernbericht* PDF; `UP-01` downloads it (download logged). `UP-01` then requests an **Art. 25 / Art. 28 nDSG Personal Data Export**.
2. **Expected Result:** System produces a structured JSON + summary PDF archive of all family/child data, consents, invoices, and communications, while recording an `EXPORT` entry in the DSV audit chain.

### `UJ-06.S4` — Rectification & Deletion Request Balanced against Legal Retention
1. **Action:** `UP-01` requests rectification of Leo's misspelled middle name and deletion of an old excursion photo and of a 2-year-old absence note.
2. **Expected Result:** `UP-10` (DPO) receives a request task with a 30-day deadline counter. Rectification is applied (admin audit row). The photo and absence note are deleted. The deletion report confirms that finalized invoices naming Leo are **blocked, not deleted** (GeBüV 10 y), and `UP-01` receives the decision with this explanation.

### `UJ-06.S5` — Processing Register Export & Privacy Notice Re-Acknowledgement
1. **Action:** `UP-10` exports the processing register. Then `UP-09` publishes a privacy notice update (new processor: SMTP provider change).
2. **Expected Result:** The register lists every data category with purpose, retention, recipients/processors (Microsoft 365 for OS only) and the storage location (Switzerland). At their next login, all users must acknowledge the new notice before continuing, and the acknowledgement is stored with the notice version.

---

## Edge, Cryptographic & Compliance Cases

| Case ID | Trigger / Attack Simulation | Expected System & Security Behavior |
| :--- | :--- | :--- |
| `UJ-06.E1` | **Ciphertext Transplant Attack:** Direct SQL test copies Leo's encrypted `medical_note` `BYTEA` into Nora's row in PostgreSQL and queries Nora's profile. | `AES-256-GCM` decryption fails authentication immediately (`AAD` mismatch `leo_id != nora_id`), raising a high-severity security alert instead of returning Leo's health data. |
| `UJ-06.E2` | **Audit Tampering Detection:** Test modifies 1 byte of an entry inside the separated DSV audit JSONL file on disk. | `audit.VerifyChain()` detects broken SHA-256 chain at exact line index and raises `AuditIntegrityAlert` on `/metrics`. |
| `UJ-06.E3` | **Cross-Tenant Query Bug Simulation:** Repository test executes `SELECT * FROM students` without a `WHERE tenant_id = ...` filter inside a `pgx.Tx` scoped to Tenant B. | PostgreSQL 18 `FORCE ROW LEVEL SECURITY` returns **0 rows** from Tenant A. |
| `UJ-06.E4` | `UP-01` revokes *Health Consent* (or *M365 Consent*). | Allergy/health fields immediately cease displaying on operational views (prompting admin follow-up if safety-critical); M365 revocation queues immediate removal from active M365 classes. |
| `UJ-06.E5` | `UP-01` revokes health consent while Leo has a **safety-critical** anaphylaxis tag. | Detailed health data is hidden immediately. A minimal *"safety-critical allergy: contact parents"* flag remains visible to the kitchen and to teachers until `UP-09` resolves a follow-up task with the parents; this is documented as legitimate interest in vital protection and logged. |
| `UJ-06.E6` | A DSAR is still open 25 days after the request. | The DPO dashboard shows an amber deadline warning, turning red at 30 days (Art. 25 nDSG). |
| `UJ-06.E7` | Repository code calls `Decrypt` with a `key_version` that has been removed from `SCHULKERN_FIELD_KEYS`. | Fails closed with `CiphertextKeyUnavailable` and an alert. It never returns empty data silently. |
