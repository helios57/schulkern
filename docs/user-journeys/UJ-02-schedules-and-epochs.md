# User Journey `UJ-02`: Weekly Half-Day Schedule Change & Fair Epoch Module Allocation

- **Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora), `UP-04` (Teacher/Mentor Lukas), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-ACAD-001`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`–`REQ-CUST-ACAD-017`, `REQ-TECH-DB-001`, `REQ-TECH-DB-002`, `REQ-TECH-DB-003`, `REQ-TECH-RPC-005`, `REQ-TECH-RPC-006`, `REQ-CUST-GOV-021`
- **Preconditions:**
  1. Leo (primary, `UP-01`'s son) enrolled `[2026-08-17, 2027-07-31)`, 6 half-days (`Mon AM/PM, Tue AM, Wed AM, Thu AM/PM`, `bit_count = 6`).
  2. Nora (`UP-03`, OS) enrolled with 8 half-days; completed *Woodworking I* in Epoch 1.
  3. Epoch 2 (`[2026-10-19, 2026-11-20)`) window open: *Woodworking II* (requires *Woodworking I*, capacity 12), *Robotics Lab* (capacity 2), *Lernatelier Eigenmodul*.

## Scenarios

### `UJ-02.S1` — Half-Day Change, Preview & Atomic `daterange` Split
1. **Action:** `UP-01` requests 7 half-days for Leo (adding `Fri AM`) from `2026-10-19`.
2. **Expected:** Preview shows the monthly tuition delta and whether `Fri AM` needs bus/meal changes.
3. **Action:** `UP-01` submits (`SUBMITTED`); it appears on `UP-09`'s open dashboard within 2 s. `UP-09` approves.
4. **Expected:** In one transaction the `student_weekly_schedules` row is truncated to `[2026-08-17, 2026-10-19)` and a 7-half-day row `[2026-10-19, 2027-07-31)` inserted (`WITHOUT OVERLAPS` holds). Within 2 s `UP-01` sees `APPROVED` and the new calendar.

### `UJ-02.S2` — Ranked Preferences, Prerequisites & Fair Allocation
1. **Action:** `UP-03` ranks `#1 Woodworking II`, `#2 Robotics Lab`. Two other OS students rank `#1 Robotics Lab`.
2. **Action:** `UP-09` runs Deferred-Acceptance with a fixed audit seed, checks the preview (zero capacity overflows, zero half-day mismatches), clicks *Publish Epoch 2*.
3. **Expected:** Student, parent (`UP-01`) and teacher (`UP-04`) portals show Epoch 2 schedules and calendars within 2 s.

### `UJ-02.S3` — *Eigenmodul* Proposal & Mentor Approval
1. **Action:** `UP-03` proposes an *Eigenmodul* for Thursday PM (*"Solar Weather Station"*, goals, materials).
2. **Expected:** Mentor `UP-04` sees it live, requests a clarification (`REVISION_REQUESTED`), `UP-03` updates, `UP-04` approves (`APPROVED`); Thursday PM locked in Nora's calendar. Each change visible within 2 s.

### `UJ-02.S4` — Rejection with Reason, Withdrawal
1. **Action:** `UP-01` requests dropping Leo's `Thu PM` from `2026-11-23`. `UP-09` rejects: *"Thursday PM is a mandatory core half-day for Grade 3"*.
2. **Expected:** `REJECTED` with reason shown live to `UP-01`; schedule unchanged. A second request (adding `Wed PM`) is withdrawn before review (`WITHDRAWN`): schedule unchanged, removed live from `UP-09`'s queue.

### `UJ-02.S5` — Non-Submitters, Under-Filled Module & Post-Publication Move
1. **Action:** Epoch 3: 4 OS students submit nothing; *Pottery* has 3 of minimum 6. `UP-09` cancels *Pottery* and re-runs (same seed).
2. **Expected:** The 3 *Pottery* students get their next eligible choice. The 4 non-submitters fill free capacity matching half-days and prerequisites, flagged `AUTO_ASSIGNED`. Same seed gives identical allocation.
3. **Action:** After publication `UP-09` moves Nora from *Robotics Lab* to *Woodworking II*, reason *"mentor recommendation"*.
4. **Expected:** Nora's, `UP-01`'s and both teachers' views update live. One `admin_audit_log` row with before/after and reason. With an M365 epoch team binding, the membership job moves her between Teams.

### `UJ-02.S6` — *Lernbericht* Release & Support Plan
1. **Action:** `UP-04` drafts Leo's semester *Lernbericht* from the template, a co-teacher comments, `UP-04` releases it.
2. **Expected:** Immutable PDF (A4 portrait, `sha256` recorded) in `UP-01`'s documents; same for info-only father `UP-14` Daniel with Lina's report. Leo's *Förderplan* (speech therapy `Wed 10:00–10:45`) visible to `UP-04` and `UP-01` only; every read logged via `audit.append`. Calendar shows *"Therapie"* without details.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-02.E1` | `UP-01` requests a schedule with 4 half-days (`bit_count = 4`); `UP-09` reviews it. | `UP-01` sees the warning *"below the 5 half-day minimum"* and can still submit. `UP-09` approves with override reason *"medical, until Easter"*: saved with `override_reason`, *Override* badge, admin audit row. Without a reason the DB `CHECK` rejects it. |
| `UJ-02.E2` | Period `[2027-06-01, 2027-08-15)` beyond `student_enrollments.active_period` (`2027-07-31`). | Rejected by the `PERIOD` foreign key; the UI offers `UP-09` to extend the enrollment first. |
| `UJ-02.E3` | Prerequisite cycle *Module A* ↔ *Module B* (2- or 3-hop). | Found by `WITH RECURSIVE ... CYCLE`; `FAILED_PRECONDITION`. |
| `UJ-02.E4` | Student without *Woodworking I* ranks *Woodworking II*. | Warning *"prerequisite missing"*; the wish is kept pending. `UP-09` waives the prerequisite with a reason (badge, audit row) or declines it. |
| `UJ-02.E5` | Two admins approve conflicting requests for one student concurrently. | Serialized (`FOR UPDATE` + `WITHOUT OVERLAPS`); second gets a conflict error; timeline intact. |
| `UJ-02.E6` | Wishes submitted 1 minute after window close (`clock.Clock`). | Saved as *late* and sent to `UP-09`, who accepts them with a reason before the allocation run; otherwise the student is treated as a non-submitter (`UJ-02.S5`). |
| `UJ-02.E7` | Two modules in one room at overlapping half-days (`REQ-CUST-ACAD-017`). | Room-conflict warning; publish needs an explicit acknowledgement, stored in the audit trail. |
| `UJ-02.E8` | Kitchen (`UP-05`) or Finance (`UP-08`) calls `GetSupportPlan` for Leo. | `PERMISSION_DENIED`; denial logged via `audit.append`. |
