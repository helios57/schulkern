# User Journey `UJ-13`: Epoch Modules Alone, Adapters to Existing Systems & Test-Build Feedback

- **Actors:** `UP-09` (School Admin), `UP-03` (OS Student Nora), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher/Coach Lukas), `UP-15` (Operator Ivo)
- **Requirements:** `REQ-CUST-ACAD-002`, `REQ-CUST-ACAD-006`–`REQ-CUST-ACAD-009`, `REQ-CUST-ACAD-012`, `REQ-CUST-COMM-009`, `REQ-CUST-GOV-009`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-009`–`REQ-TECH-SYS-011`, `REQ-TECH-QA-011`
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
1. **Action:** `UP-09` checks the time windows in *Settings* (as in `UJ-02`) and creates Epoch 2 `[2026-10-26, 2026-12-19)` with its enrolment window. In *Meine Module* teacher `UP-04` creates the module *Holzwerkstatt II* (title, subject, kind, 2 WS, description; rule OS 7–9), offers it for Epoch 2 (Tue W4–W5, max 12), saves the draft and releases it. `UP-09` creates and releases, for their teachers, *Robotik-Labor* (OS 7–9, Tue W4, 1 WS, max 8), *Töpfern* (OS 7–9, Tue W4, 1 WS) and *Werken* (grades 3–6, Thu W4, 1 WS). No module has a prerequisite rule (fresh installation, no earlier epoch). The enrolment window opens. `UP-03` builds and submits her own plan, using the search list and the planner; Reto builds Mael's plan (*Werken*); class teacher `UP-04` enrols Leo in *Werken* on his behalf. Eleven OS students request *Robotik-Labor* with the alternative *Töpfern*. `UP-09` sends the reminder; the window closes (draw seed `20261009`); the coaches confirm the plans.
2. **Expected:** *Holzwerkstatt II* gets a generated code; as a draft it is invisible to Nora, and on release it appears live in her planner and search list. As `UJ-02.S2`, checking only time windows because no half-day schedule exists: no student has two offerings in one window; *Robotik-Labor* confirms 8 in the seed's lottery order and moves the other 3 to *Töpfern*; same seed, same result; nothing is assigned automatically. Sandra sees Mael's plan as Reto does. Leo's enrolment is marked *entered by Lukas Meier* (audited). Students and guardians see *My week* live; `UP-04` sees his participant list and downloads it as CSV and A4 PDF. The emails (*window open*, *reminder*, *plan confirmed*) name no child and no module.

### `UJ-13.S3` — Results to the Existing System
1. **Action:** After the plans are confirmed, `UP-09` opens *Exports* for Epoch 2; `UP-03` downloads her week as an `.ics` file from *My week*, and `UP-03` and `UP-04` subscribe to their iCal feeds.
2. **Expected:** A CSV of enrolments with the students' `external_id`s and the Schulkern module codes. The downloaded file and Nora's iCal feed (core) list her windows weekly through Epoch 2; `UP-04`'s lists his offerings. With an export target configured, the same export runs after every confirmation or move.

### `UJ-13.S4` — Feedback on a Test Build
1. **Action:** On the test instance `UP-09` signs in as a tester (magic link to her real mailbox, TOTP), taps *Feedback* on the enrolment overview, writes *"Show the workload next to each name"* and attaches a photo of her screen.
2. **Expected:** Stored with route, build ID (short commit SHA), locale, viewport and the image. The next Claude Code session fetches it with `GET /feedback/export` (token) or `schulkern feedback export`, turns it into a requirement/journey change and then code, and closes it with the commit reference (`POST /feedback/{id}/close?ref=<commit>`). The item and her tester account survive the nightly demo reset.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-13.E1` | `UP-09` corrects Nora's name locally (reason *"spelling per passport"*); the next roster upload changes her class and no longer contains one student. | The class follows the source. The name stays as a `field_overrides` entry (badge, reason; [ADR-23](../DECISIONS.md)) and the sync report lists it. The missing student is flagged for review, never deleted. Rows are matched on `external_id` only. |
| `UJ-13.E2` | A client calls `ReportAbsence` while the `absences` feature is disabled. | `UNIMPLEMENTED`; no routes, jobs or handlers of disabled features run, except their maintenance hooks (retention, key rotation). Enabling the feature later works on the existing people data without a migration step. |
| `UJ-13.E3` | A code change makes `internal/domain/epochs` import `internal/domain/schedules`. | CI fails the feature import-graph check; features may import only `internal/core/...` and shared libraries. |
| `UJ-13.E4` | The same build runs with `SCHULKERN_ENV=production`. | No *Feedback* button; `/feedback/*` and `/gallery/*` answer `404`; `demo-seed` refuses to run against a production database. |
