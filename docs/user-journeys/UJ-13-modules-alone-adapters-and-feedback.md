# User Journey `UJ-13`: Epoch Modules Alone, Adapters to Existing Systems & Test-Build Feedback

- **Actors:** `UP-09` (School Admin), `UP-03` (OS Student Nora), `UP-04` (Teacher/Mentor Lukas), `UP-15` (Operator Ivo)
- **Requirements:** `REQ-TECH-SYS-010`, `REQ-TECH-SYS-011`, `REQ-TECH-QA-011`, `REQ-CUST-ACAD-006`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`, `REQ-CUST-GOV-021`
- **Preconditions:**
  1. A fresh installation with only core + the `epochs` feature enabled ([ADR-24](../DECISIONS.md)). No half-day schedules, meals, finance or other features.
  2. The school's existing administration system exports a roster CSV (students, grades, classes, teachers, guardians' emails) with its own IDs, published at a configured HTTPS URL.
  3. A test build of the same release runs on the test instance with the synthetic demo school ([ADR-25](../DECISIONS.md)).

## Scenarios

### `UJ-13.S1` — Epochs Only, Roster from the Existing System
1. **Action:** `UP-15` sets `SCHULKERN_FEATURES=epochs` and the roster source URL. The nightly roster job runs; `UP-09` logs in.
2. **Expected:** 55 students, 6 teachers and the classes are created with `external_source = 'roster-csv'` and their external IDs. The navigation shows only *People* and *Epochs & modules*. Students and teachers get invitations (or log in with the school's Microsoft accounts).

### `UJ-13.S2` — Full Epoch Cycle Without Schedules
1. **Action:** `UP-09` creates Epoch 2 with 3 modules and opens the wish window. `UP-03` ranks her wishes; `UP-09` runs the allocation and publishes; `UP-04` sees his module lists.
2. **Expected:** Works exactly as in `UJ-02.S2`, except that the half-day check uses only the module slots (a student cannot get two modules in the same slot), because no half-day schedule exists. Same seed, same result.

### `UJ-13.S3` — Results to the Existing System
1. **Action:** After publishing, `UP-09` opens *Exports* for Epoch 2.
2. **Expected:** A CSV of allocations with the source system's student and module IDs, plus one iCal feed per teacher. The same export runs automatically after every publish or move when an export target is configured.

### `UJ-13.S4` — Feedback on a Test Build
1. **Action:** On the test instance, `UP-09` (as a tester) taps *Feedback* on the allocation board, writes *"Show the 2nd choice next to each name"* and attaches the automatic screenshot.
2. **Expected:** Stored with route, build ID, locale and viewport. `schulkern feedback export` returns it as Markdown for the next Claude Code session, which turns it into a requirement/journey change and then code.

## Edge Cases

| ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-13.E1` | The next roster sync changes Nora's class, and `UP-09` had corrected her name locally. | The class follows the source. The local name stays as an override (badge, reason; [ADR-23](../DECISIONS.md)) and the sync report lists it. A student missing from the source is flagged for review, never deleted. |
| `UJ-13.E2` | A client calls `ReportAbsence` while the `absences` feature is disabled. | `UNIMPLEMENTED`; no jobs or event consumers of disabled features run. Enabling it later works on the existing people data without migration steps. |
| `UJ-13.E3` | A code change makes `internal/domain/epochs` import `internal/domain/schedules`. | CI fails the feature import-graph check; features may import only `internal/core/...` and shared libraries. |
| `UJ-13.E4` | A production build is opened. | No *Feedback* button and no feedback endpoint; demo seeding refuses to run against a production database. |
