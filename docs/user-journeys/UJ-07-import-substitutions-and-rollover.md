# User Journey `UJ-07`: Day-1 CSV Onboarding, Substitutions (*Stellvertretung*) & School Year Rollover

- **Actors:** `UP-09` (School Admin Dr. Tobler), `UP-04` (Teacher Lukas, substitute), `UP-01` / `UP-02` (Parents), `UP-03` (student promoted to `OS`)
- **Requirements:** `REQ-CUST-GOV-009`, `REQ-CUST-OPS-012`, `REQ-CUST-COMM-010`, `REQ-CUST-ACAD-011`, `REQ-CUST-ADM-006`, `REQ-CUST-ADM-008`, `REQ-CUST-ADM-011`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-006`, `REQ-TECH-RPC-008`, `REQ-TECH-DB-001`, `REQ-TECH-DB-007`, `REQ-CUST-GOV-021`
- **Preconditions:**
  1. Fresh installation, *Freie Schule Aare*, `2026/27`.
  2. CSV bundle: 40 households (`fr-CH`/`it-CH`/`en` guardians, separated households, Type S addresses without house number), 55 students, half-day bitmasks, bus stops, tuition contracts; the first file has 3 errors.

## Scenarios

### `UJ-07.S1` — CSV Dry-Run, Atomic Import & Invitation Wave
1. **Action:** `UP-09` uploads the bundle in dry-run mode.
2. **Expected:** Zero rows committed. Diagnostics: row 12 `< 5` half-days, row 24 invalid IBAN checksum, row 31 missing `postal_code`.
3. **Action:** `UP-09` uploads the corrected bundle, commits, triggers *Invitation Wave 1 (Primary Guardians)*.
4. **Expected:** 40 households, 55 `student_enrollments`, schedules, bus subscriptions, contracts in one `pgx.Tx`. Invitations (`de-CH` "ss" only, `fr-CH`, `it-CH`, `en`) via `background_jobs`. A simulated hard bounce shows an *Email Bounced* badge on `UP-09`'s dashboard (`REQ-CUST-COMM-010`).

### `UJ-07.S2` — Sick-Leave Substitution with Automatic Expiry
1. **Action:** Wednesday `06:50`, `UP-04` reports sick Wednesday–Thursday. `UP-09` assigns *Sarah Kunz* to `UP-04`'s Primary cohort for `[2026-11-04, 2026-11-06)`.
2. **Expected:**
   - Sarah's open portal gets attendance list, Leo's anaphylaxis card (read logged via `audit.append`) and urgent day-logistics threads live. `UP-04`'s ownership unchanged.
   - `clock.Clock` past `2026-11-06 00:00`: health/attendance queries return `PERMISSION_DENIED`.

### `UJ-07.S3` — Rollover Wizard (*Schuljahreswechsel* `2026/27` → `2027/28`)
1. **Action:** June 2027, `UP-09` runs the rollover for `[2027-08-16, 2028-07-31)`.
2. **Expected:**
   - `Grade 6 Primary` → `Grade 7 OS`; *OS Microsoft 365 Workspace Consent* requests queued (`REQ-CUST-GOV-006`); no M365 provisioning before consent.
   - `OS Grade 9` graduates at `2027-07-31`; M365 deprovisioning scheduled; report cards and financial records kept.
   - Continuing students' schedules, meal/bus subscriptions and contracts cloned into `[2027-08-16, 2028-07-31)`, adjacent to `[2026-08-17, 2027-08-16)` (`WITHOUT OVERLAPS` holds).

### `UJ-07.S4` — Re-Enrollment, Grade Repetition & Preview
1. **Action:** April 2027, re-enrollment for 2027/28 opens. 52 of 55 families confirm, `UP-01` asks to add `Fri AM` for Leo, 3 do not respond. `UP-09` marks one Grade 4 student as repeating.
2. **Expected:** Dashboard lists the 3 non-responders. The `UJ-07.S3` preview keeps the repeater in Grade 4 (Grade 4 tariff and module catalog) and shows Leo's change as pending from `2027-08-16`.

### `UJ-07.S5` — Pupil Lists on Request
1. **Action:** A municipality asks for the current pupil list. `UP-09` exports the lists with reference date `2026-09-01`.
2. **Expected:** One PDF + CSV per home municipality: pupil name, birth date, grade, guardians' address. Pupils with two households appear under the municipality of residence recorded on the enrollment. The export is logged in the admin audit trail.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-07.E1` | Import command replayed (same `idempotency_key`). | `processed_commands` returns the cached result; zero duplicates. |
| `UJ-07.E2` | Substitute opens tuition invoices or another class's health records. | `PERMISSION_DENIED`. |
| `UJ-07.E3` | Preview finds 2 students whose contract ends before the new year, no withdrawal record. | Both are flagged in the preview with *withdraw* / *extend* actions. `UP-09` may proceed anyway with a reason: they are left out of the new year and listed in the rollover report. Nothing partially committed. |
| `UJ-07.E4` | Driver `UP-06` sick; `UP-11` Sarah Kunz substitutes on *Route Nord* for one day. | Manifest and emergency numbers visible only in that day's trip window; next day `PERMISSION_DENIED`. |
| `UJ-07.E5` | Rollover process killed halfway. | Full rollback; re-run with the same `idempotency_key` succeeds once; never half-promoted. |
| `UJ-07.E6` | 2 pupils have no home municipality on their enrollment; a teacher (`UP-04`) tries to export the lists. | Warning listing the 2 pupils with a link to fix them; `UP-09` can export anyway, and they appear under *"Municipality unknown"*. `UP-04` gets `PERMISSION_DENIED`. |
