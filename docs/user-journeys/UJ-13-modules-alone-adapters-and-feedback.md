# User Journey `UJ-13`: Epoch Modules Alone, Adapters to Existing Systems & Test-Build Feedback

- **Actors:** `UP-09` (School Admin), `UP-03` (OS Student Nora), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher/Mentor Lukas), `UP-15` (Operator Ivo)
- **Requirements:** `REQ-CUST-ACAD-002`, `REQ-CUST-ACAD-006`–`REQ-CUST-ACAD-009`, `REQ-CUST-ACAD-012`, `REQ-CUST-GOV-009`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-009`–`REQ-TECH-SYS-011`, `REQ-TECH-QA-011`
- **Features:** core + `epochs` only for S1–S3 and E1–E3 (the point of this journey). S4 and E4 are core, on the test instance.
- **Preconditions:**
  1. A fresh installation with `SCHULKERN_FEATURES=epochs` ([ADR-24](../DECISIONS.md)): no half-day schedules, meals, finance or other features.
  2. The school's existing administration system exports two UTF-8 CSV files with fixed English headers and its own IDs: `students.csv` (56 rows: `external_id`, name, grade, class, optional student email, guardian 1/2 name + email; one row lacks the grade) and `staff.csv` (6 teachers).
  3. The test instance runs the same build with `SCHULKERN_ENV=test` and the synthetic demo school; `SCHULKERN_TESTERS` binds `UP-09`'s real mailbox to the admin persona ([ADR-25](../DECISIONS.md)).

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-13.S1` — Epochs Only, Roster from the Existing System
1. **Action:** `UP-09` uploads both files as a dry run, commits, and starts invitation wave 1 (OS students, guardians, teachers).
2. **Expected:** 55 students, their guardians (linked, `INVITED`, `custody` + `academic_view`), 6 teachers and the classes exist with `external_source = 'roster-csv'` and their `external_id`s; the row without a grade is listed in the sync report and not imported. The navigation shows only *People*, *Epochs & modules*, *Exports* and *Settings*. No invitation leaves before the wave; primary pupils get none (no login). Invited users sign in by magic link or the school's Microsoft accounts.

### `UJ-13.S2` — Full Epoch Cycle Without Schedules
1. **Action:** `UP-09` creates Epoch 2 `[2026-10-19, 2026-11-21)` with the offerings *Woodworking II* (OS, `Thu PM`, 12 places, `UP-04`), *Robotics Lab* (OS, `Thu PM`, 2 places) and *Pottery* (Grades 3–6, `Thu PM`, 12 places), and opens the wish window. `UP-03` ranks her wishes; Reto ranks *Pottery* for Mael; class teacher `UP-04` enters *Pottery* for Leo on his behalf. `UP-09` sends the reminder to non-submitters, runs the allocation (seed `20261009`) and publishes.
2. **Expected:** As `UJ-02.S2`, checking only module slots because no half-day schedule exists: every student with an eligible offering has exactly one module on `Thu PM`, non-submitters are `AUTO_ASSIGNED`, nobody is unplaced; same seed, same result. Sandra sees Mael's wish and result as Reto does. Leo's wish is marked *entered by Lukas Meier* (audited). Students and guardians see the *My modules* week view live; `UP-04` sees his participant list and downloads it as CSV and A4 PDF. The emails (*window open*, *reminder*, *results published*) name no child and no module.

### `UJ-13.S3` — Results to the Existing System
1. **Action:** After publishing, `UP-09` opens *Exports* for Epoch 2; `UP-04` subscribes to his teacher iCal feed.
2. **Expected:** A CSV of allocations with the students' `external_id`s and the Schulkern module codes. `UP-04`'s iCal feed (core) lists his module sessions. With an export target configured, the same export runs after every publish or move.

### `UJ-13.S4` — Feedback on a Test Build
1. **Action:** On the test instance `UP-09` signs in as a tester (magic link to her real mailbox, TOTP), taps *Feedback* on the allocation board, writes *"Show the 2nd choice next to each name"* and attaches a photo of her screen.
2. **Expected:** Stored with route, build ID (short commit SHA), locale, viewport and the image. The next Claude Code session fetches it with `GET /feedback/export` (token) or `schulkern feedback export`, turns it into a requirement/journey change and then code, and closes it with the commit reference (`POST /feedback/{id}/close?ref=<commit>`). The item and her tester account survive the nightly demo reset.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-13.E1` | `UP-09` corrects Nora's name locally (reason *"spelling per passport"*); the next roster upload changes her class and no longer contains one student. | The class follows the source. The name stays as a `field_overrides` entry (badge, reason; [ADR-23](../DECISIONS.md)) and the sync report lists it. The missing student is flagged for review, never deleted. Rows are matched on `external_id` only. |
| `UJ-13.E2` | A client calls `ReportAbsence` while the `absences` feature is disabled. | `UNIMPLEMENTED`; no routes, jobs or handlers of disabled features run, except their maintenance hooks (retention, key rotation). Enabling the feature later works on the existing people data without a migration step. |
| `UJ-13.E3` | A code change makes `internal/domain/epochs` import `internal/domain/schedules`. | CI fails the feature import-graph check; features may import only `internal/core/...` and shared libraries. |
| `UJ-13.E4` | The same build runs with `SCHULKERN_ENV=production`. | No *Feedback* button; `/feedback/*` and `/gallery/*` answer `404`; `demo-seed` refuses to run against a production database. |
