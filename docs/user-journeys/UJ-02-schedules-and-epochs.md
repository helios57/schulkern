# User Journey `UJ-02`: Weekly Half-Day Schedule Change & Fair Epoch Module Allocation

- **Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora), `UP-04` (Teacher/Mentor Lukas), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-ACAD-001`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`–`REQ-CUST-ACAD-014`, `REQ-CUST-ACAD-016`, `REQ-CUST-ACAD-017`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-TECH-RPC-005`, `REQ-TECH-DB-001`, `REQ-TECH-DB-002`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-013`
- **Features:** `epochs`: S2, S3, S5, E3, E4, E6, E7 (also run without `schedules` in `UJ-13.S2`). `schedules`: S1, S4, E1, E2, E5. `learning` + `health`: S6, E8. Calendar entries are asserted only in `UJ-04.S4` (`comm`).
- **Preconditions:**
  1. Leo (primary) enrolled `[2026-08-17, 2027-07-31)`, 6 half-days (`Mon AM, Tue AM/PM, Wed AM, Thu AM/PM`). Mael (Primary 4): two households (`UP-02`).
  2. Nora (`UP-03`, OS), 8 half-days, completed *Woodworking I* in Epoch 1.
  3. Epoch 2 `[2026-10-19, 2026-11-21)`, window open. OS offerings: `Thu PM` *Woodworking II* (needs *Woodworking I*, 12 places), *Robotics Lab* (2 places), *Lernatelier* (20 places); `Tue PM` *Lernatelier* (30 places), which also hosts *Eigenmodule*. A slot is one of the 10 half-days; each student gets one module per slot that has an offering for their grade.

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-02.S1` — Half-Day Change, Preview & Atomic `daterange` Split
1. **Action:** `UP-01` requests 7 half-days for Leo (adding `Fri AM`) from `2026-10-19`; `UP-09` approves.
2. **Expected:** Preview shows the tuition delta and needed bus/meal changes (each only if that feature is on). The request appears live for `UP-09`. Approval ends the old schedule on `2026-10-19` and starts the new one that day, no gap or overlap; `UP-01` sees `APPROVED` and the new schedule live. Mael's schedule is visible to both Reto and Sandra, whichever household he is in.

### `UJ-02.S2` — Ranked Preferences, Prerequisites & Fair Allocation
1. **Action:** `UP-03` ranks `#1 Woodworking II`, `#2 Robotics Lab`; three other OS students rank `#1 Robotics Lab`, `#2 Lernatelier`. `UP-09` runs the allocation with seed `20261009`, re-runs it, and publishes Epoch 2.
2. **Expected:** Nora gets *Woodworking II*. *Robotics Lab* takes the first 2 of the 3 in the seed's lottery order; the third gets *Lernatelier* (`Thu PM`). Every OS student has exactly one module on `Tue PM` and one on `Thu PM`; slots without a wish are filled with the emptiest eligible offering and flagged `AUTO_ASSIGNED`; the *unplaced* column is empty; no student misses a wished, eligible module that still has a free place. The re-run warns *"replaces the draft"* and gives the identical result. After publishing, the student, guardian and teacher module overviews show Epoch 2 live.

### `UJ-02.S3` — *Eigenmodul* Proposal & Mentor Approval
1. **Action:** `UP-03` proposes an *Eigenmodul* for `Tue PM` (*"Solar Weather Station"*, goals, materials); mentor `UP-04` requests a revision; Nora revises; `UP-04` approves.
2. **Expected:** Each state (`SUBMITTED`, `REVISION_REQUESTED`, `APPROVED`) appears live on the other side. Approval replaces Nora's `Tue PM` allocation (*Lernatelier*, `AUTO_ASSIGNED`) with the *Eigenmodul* (audited), shown in her module overview. At epoch end `UP-04` records feedback, visible to Nora and `UP-01`.

### `UJ-02.S4` — Rejection with Reason, Withdrawal
1. **Action:** `UP-09` rejects `UP-01`'s request to drop Leo's `Thu PM` (*"mandatory core half-day for Grade 3"*). `UP-01` withdraws a second request (adding `Wed PM`) before review.
2. **Expected:** `REJECTED` with reason and `WITHDRAWN` both show live; the schedule is unchanged.

### `UJ-02.S5` — Non-Submitters, Under-Filled Module & Post-Publication Move
1. **Action:** Epoch 3: 4 OS students submit nothing; *Pottery* has 3 of its minimum 6. `UP-09` cancels *Pottery*, re-runs with the same seed, publishes, then moves Nora from *Robotics Lab* to *Woodworking II* (*"mentor recommendation"*).
2. **Expected:** The re-run warns that it replaces the draft. *Pottery* students get their next eligible choice; non-submitters are placed in the emptiest offering that fits their grade, slot and prerequisites, flagged `AUTO_ASSIGNED`. The move updates all affected views live, sends a neutral email to those affected and writes one audit row (before, after, reason); with an M365 binding a job moves her between teams.

### `UJ-02.S6` — *Lernbericht* Release & Support Plan
1. **Action:** `UP-04` drafts Leo's semester *Lernbericht* from the template, a co-teacher comments, `UP-04` releases it.
2. **Expected:** Immutable A4 PDF (`sha256`) in `UP-01`'s documents; Mael's report reaches both Reto and Sandra; likewise info-only father `UP-14` with Lina's report. Leo's support plan (speech therapy `Wed 10:00–10:45`) is visible only to `UP-04` and `UP-01`, each read logged via `audit.append`; with `comm` on, the calendar shows *Therapie* only.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-02.E1` | `UP-01` requests 4 half-days; `UP-09` reviews. | Warning *"below the 5 half-day minimum"*, submit still possible. `UP-09` approves with reason *"medical, until Easter"*: badge + audit row. Without a reason the database rejects it. `UP-12` trying the same override gets `PERMISSION_DENIED`; the request stays pending. |
| `UJ-02.E2` | Schedule `[2027-06-01, 2027-08-15)` runs past the enrollment end (`2027-07-31`). | Rejected (integrity); the UI offers to extend the enrollment. |
| `UJ-02.E3` | Prerequisite cycle *A* ↔ *B* (2 or 3 hops). | Rejected, cycle named (integrity). |
| `UJ-02.E4` | A student without *Woodworking I* ranks *Woodworking II*. | Warning *"prerequisite missing"*, wish pending; `UP-09` waives with a reason (badge, audit) or declines. |
| `UJ-02.E5` | Two admins approve conflicting requests for one student at once. | Serialized; the second gets a conflict and reloads. |
| `UJ-02.E6` | Wishes 1 minute after the window closed (`clock.Clock`). | Saved as *late* for `UP-09`, who accepts with a reason before the run; otherwise treated as non-submitter. |
| `UJ-02.E7` | Two modules in one room at overlapping slots (`REQ-CUST-ACAD-017`). | Room warning; publishing needs an override reason (audited). |
| `UJ-02.E8` | Kitchen (`UP-05`) or finance (`UP-08`) requests Leo's support plan. | `PERMISSION_DENIED`, logged via `audit.append`. |
