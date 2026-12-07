# User Journey `UJ-02`: Weekly Half-Day Schedule Change & Fair Epoch Module Allocation

- **Primary Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora), `UP-04` (Teacher/Mentor Lukas), `UP-09` (School Admin)
- **Covered Customer Requirements:** `REQ-CUST-ACAD-001` – `REQ-CUST-ACAD-010`
- **Covered Technical Requirements:** `REQ-TECH-DB-001`, `REQ-TECH-DB-002`, `REQ-TECH-DB-003`, `REQ-TECH-RPC-005`, `REQ-TECH-RPC-006`

---

## Preconditions (Test Seed)
1. Primary student **Leo** (`UP-01`'s son) is enrolled `[2026-08-17, 2027-07-31)` with 6 half-days (`Mon AM/PM, Tue AM, Wed AM, Thu AM/PM`, `bit_count = 6`).
2. OS student **Nora** (`UP-03`) is enrolled with 8 half-days and has completed *Woodworking I* in Epoch 1.
3. Epoch 2 (`[2026-10-19, 2026-11-20)`) selection window is open with modules: *Woodworking II* (prerequisite: *Woodworking I*, capacity: 12), *Robotics Lab* (capacity: 2 in test seed to force contention), and *Lernatelier Eigenmodul*.

---

## Happy-Path Scenarios

### `UJ-02.S1` — Weekly Half-Day Change Request, Conflict Preview & Atomic `daterange` Split
1. **Action:** `UP-01` opens Leo's schedule and requests switching from 6 half-days to 7 half-days (adding `Fri AM`) effective `2026-10-19` (Epoch 2 boundary).
2. **Expected Preview:** UI displays calculated monthly tuition delta and highlights whether `Fri AM` requires bus/meal subscription updates.
3. **Action:** `UP-01` submits (`SUBMITTED`). On `UP-09`'s open admin dashboard, the request appears **live without reload**. `UP-09` clicks *Approve*.
4. **Expected DB & Live UI Result:** Inside one `pgx.Tx`, Leo's existing `student_weekly_schedules` row is truncated to `[2026-08-17, 2026-10-19)` and the new 7-half-day row `[2026-10-19, 2027-07-31)` is inserted (`WITHOUT OVERLAPS` satisfied). `UP-01`'s open browser updates status to `APPROVED` and refreshes Leo's future calendar live.

### `UJ-02.S2` — Ranked Epoch Preferences, Prerequisite Validation & Fair Allocation
1. **Action:** `UP-03` (Nora) ranks Epoch 2 choices: `#1 Woodworking II` (eligible via completed prerequisite), `#2 Robotics Lab`. Two other OS students also rank `#1 Robotics Lab` (exceeding capacity 2).
2. **Action:** `UP-09` triggers deterministic Deferred-Acceptance allocation with a fixed audit seed, reviews the preview board (zero capacity overflows, zero half-day mismatches), and clicks *Publish Epoch 2*.
3. **Expected Live Result:** All connected student, parent (`UP-01`), and teacher (`UP-04`) portals receive live `domain_events` deltas updating Epoch 2 schedules and child calendars within `< 50 ms` without reload.

### `UJ-02.S3` — Self-Directed Module (`Eigenmodul`) Proposal & Mentor Approval
1. **Action:** `UP-03` submits an `Eigenmodul` proposal for Thursday afternoon (*"Solar Weather Station"*, learning goals, materials).
2. **Expected Live Result:** Mentor `UP-04` sees the proposal appear live, requests one goal clarification (`REVISION_REQUESTED`), `UP-03` updates it live, and `UP-04` approves (`APPROVED`), locking the Thursday PM slot in Nora's calendar.

---

## Edge, Concurrency & Error Cases

| Case ID | Trigger / Edge Condition | Expected System & DB Behavior |
| :--- | :--- | :--- |
| `UJ-02.E1` | Parent attempts to submit a schedule with only **4 half-days** (`bit_count = 4`), or bypasses UI via raw RPC. | Rejected by service validation **and** PostgreSQL `CHECK (bit_count(halfdays_mask) >= 5)` constraint (`INVALID_ARGUMENT`). |
| `UJ-02.E2` | Admin attempts to insert a schedule period `[2027-06-01, 2027-08-15)` extending beyond `student_enrollments.active_period` (`2027-07-31`). | Rejected by PostgreSQL 18 `PERIOD` foreign key constraint. |
| `UJ-02.E3` | Admin attempts to configure *Module A* requiring *Module B* while *Module B* already requires *Module A* (2-hop or 3-hop cycle). | Cycle detected by `WITH RECURSIVE ... CYCLE` query and rejected (`FAILED_PRECONDITION`). |
| `UJ-02.E4` | Student without *Woodworking I* attempts to rank *Woodworking II* via manipulated RPC payload. | Server rejects preference submission due to unmet prerequisite. |
| `UJ-02.E5` | Two admins click *Approve* concurrently on conflicting schedule requests for the same student. | Serialized cleanly in PostgreSQL (`FOR UPDATE` + `WITHOUT OVERLAPS`); second request fails gracefully with conflict error, zero corrupted timelines. |
