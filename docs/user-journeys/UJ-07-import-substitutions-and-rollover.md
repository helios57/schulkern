# User Journey `UJ-07`: Day-1 CSV Onboarding, Staff Substitutions (`Stellvertretung`) & School Year Rollover

- **Primary Actors:** `UP-09` (School Admin Dr. Tobler), `UP-04` (Teacher Lukas & Substitute Teacher), `UP-01` / `UP-02` (Parents), `UP-03` (Student promoted to `OS`)
- **Covered Customer Requirements:** `REQ-CUST-GOV-009`, `REQ-CUST-OPS-012`, `REQ-CUST-COMM-010`, `REQ-CUST-ACAD-011`, `REQ-CUST-ADM-006`, `REQ-CUST-ADM-008`
- **Covered Technical Requirements:** `REQ-TECH-SYS-005`, `REQ-TECH-SYS-006`, `REQ-TECH-RPC-008`, `REQ-TECH-DB-001`, `REQ-TECH-DB-007`

---

## Preconditions (Test Seed)
1. Fresh school tenant *Freie Schule Aare* provisioned for Day-1 production cutover (`2026/27`).
2. CSV seed bundle prepared containing 40 households (including `fr-CH` and `en` expat guardians, separated households, and rural Type S addresses without house numbers), 55 students, weekly half-day bitmasks, bus stops, and tuition contracts—plus 3 intentional validation errors in the first dry-run file.

---

## Happy-Path Scenarios

### `UJ-07.S1` — Day-1 CSV Dry-Run Validation, Atomic Bulk Import & Staged Invitation Wave
1. **Action:** `UP-09` uploads the Day-1 Onboarding CSV bundle in **Dry-Run Mode**.
2. **Expected Dry-Run Report:** Zero database rows committed; UI reports exact line/column diagnostics for the 3 seeded errors (Row 12: `< 5` half-days; Row 24: invalid Swiss IBAN checksum; Row 31: missing `postal_code`).
3. **Action:** `UP-09` uploads the corrected CSV bundle, approves commit, and triggers *Invitation Wave 1 (Primary Guardians)*.
4. **Expected Result:** All 40 households, 55 temporal `student_enrollments`, schedules, bus subscriptions, and tuition contracts commit atomically in one `pgx.Tx`. Localized invitation emails (`de-CH` without `ß`, `fr-CH`, `en`) dispatch via `background_jobs`. A simulated hard SMTP bounce on one typoed guardian email immediately raises an actionable *Email Bounced* alert badge on `UP-09`'s admin dashboard (`REQ-CUST-COMM-010`).

### `UJ-07.S2` — Morning Sick-Leave Substitution (`Stellvertretung`) with Automatic Expiry
1. **Action:** At `06:50` Wednesday, homeroom teacher `UP-04` reports sick for Wednesday–Thursday (`[2026-11-04, 2026-11-06)`). `UP-09` assigns substitute teacher *Sarah Kunz* to `UP-04`'s Primary cohort for `[2026-11-04, 2026-11-06)`.
2. **Expected Live Result:**
   - *Sarah Kunz*'s open portal **immediately** gains live access to the class attendance list, Leo's consented peanut-anaphylaxis emergency card (read logged in the separated Art. 4 DSV audit sink!), and urgent day-logistics threads—without altering `UP-04`'s permanent class/epoch ownership.
   - Advancing injected `clock.Clock` past `2026-11-06 00:00` automatically revokes *Sarah Kunz*'s temporary cohort access (`PERMISSION_DENIED` on subsequent health/attendance queries).

### `UJ-07.S3` — Guided School Year Rollover Wizard (`Schuljahreswechsel` `2026/27` → `2027/28`)
1. **Action:** In June 2027, `UP-09` launches the *School Year Rollover Wizard* targeting academic year `[2027-08-16, 2028-07-31)`.
2. **Expected Preview & Execution:**
   - Promotes grades (`Grade 6 Primary` → `Grade 7 OS`, automatically queuing *OS Microsoft 365 Workspace Consent* requests to affected parents & rising OS students per `REQ-CUST-GOV-006`—**without** provisioning M365 until consent is granted!).
   - Graduates `OS Grade 9` students cleanly at `2027-07-31` (scheduling M365 deprovisioning while retaining report cards & financial records per retention rules).
   - Clones continuing students' weekly half-day schedules, meal/bus subscriptions, and tuition contracts seamlessly into `[2027-08-16, 2028-07-31)` (`WITHOUT OVERLAPS` satisfied adjacent to `[2026-08-17, 2027-08-16)`).

### `UJ-07.S4` — Re-Enrollment Confirmation, Grade Repetition & Rollover Preview
1. **Action:** In April 2027, `UP-09` opens re-enrollment for 2027/28. 52 of 55 families confirm, `UP-01` asks to add `Fri AM` for Leo, and 3 families do not respond. `UP-09` marks one Grade 4 student to repeat the grade.
2. **Expected Result:** The leadership dashboard lists the 3 non-responders for follow-up. The rollover preview (`UJ-07.S3`) shows the repeating student staying in Grade 4 with the Grade 4 tariff and module catalog, and includes Leo's requested schedule as a pending change request effective `2027-08-16`.

---

## Edge & Safety Cases

| Case ID | Trigger / Edge Condition | Expected System & Security Behavior |
| :--- | :--- | :--- |
| `UJ-07.E1` | Re-submitting the exact same CSV import command (`idempotency_key` replay after network hiccup). | `processed_commands` returns the cached import result with **zero** duplicate students, households, or contracts. |
| `UJ-07.E2` | Substitute teacher attempts to access student tuition invoices or another non-substituted class's health records. | Rejected with `PERMISSION_DENIED`. |
| `UJ-07.E3` | The rollover preview detects 2 students whose contract ends before the new year without a withdrawal record. | Execution is blocked until each case is resolved (withdraw or extend). The preview is recomputed and nothing is committed partially. |
| `UJ-07.E4` | Bus driver `UP-06` is sick; `UP-09` assigns `UP-11` Sarah Kunz as substitute driver for *Route Nord* for one day. | Sarah sees the *Route Nord* manifest and emergency numbers only during the active trip window on that day. The next day she gets `PERMISSION_DENIED`. |
| `UJ-07.E5` | The rollover is executed and the server crashes halfway (process killed). | The single transaction rolls back entirely. A re-run with the same `idempotency_key` succeeds once, and there is never a half-promoted school. |
