# Customer Requirements: Core Academics, 6 Epochs & Weekly Schedules

Each requirement below carries a unique identifier (`REQ-CUST-ACAD-*`) referenced by User Journeys (`UJ-*`) and automated E2E tests.

---

## 1. Parent Portal & Child Overview

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ACAD-001` | MUST | **Multi-Child Parent Overview:** Parents with one or more enrolled children see a unified child switcher displaying each child's stage/grade (*Kindergarten, Primarschule, Orientierungsschule/OS*), assigned learning mentor (*Lernbegleitung*), active weekly half-day schedule, current epoch modules, and today's logistics status. |
| `REQ-CUST-ACAD-002` | MUST | **Separated / Shared-Custody Visibility:** Both custodial parents living in separate households (*Wechselmodell*) can view their linked child's academic schedule, epoch modules, and learning documents according to their guardian permission flags (`custody`, `academic_view`). |

---

## 2. Weekly Half-Day Schedules (`Wochenplan-Halbtage`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ACAD-003` | MUST | **10 Half-Days Model & Minimum 5 Rule:** A school week consists of 10 half-days (Monday–Friday, Morning & Afternoon). Every active student schedule MUST include **at least 5 half-days** (`>= 5`), plus any stage-specific mandatory core half-days configured by the school. |
| `REQ-CUST-ACAD-004` | MUST | **Schedule Change Request Workflow:** Parents can submit a schedule change request specifying the desired new half-day combination, requested effective start date (validated against school notice deadlines / epoch boundaries), and a short reason. Status progresses transparently (`SUBMITTED` → `UNDER_REVIEW` → `APPROVED` / `REJECTED`) with instant live status updates. |
| `REQ-CUST-ACAD-005` | MUST | **Impact Preview & Seamless Period Split:** Before submitting and before administrative approval, the system displays any resulting conflicts with active epoch modules, meal subscriptions, bus rides, and (if tuition is half-day tiered) the calculated tuition delta. Approval splits the current schedule on the effective date without historical data loss or date overlaps. |

---

## 3. 6-Epoch System, Electives & Self-Directed Modules (`Epochen & Eigenmodule`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ACAD-006` | MUST | **6-Epoch Academic Year Structure:** School administration defines an academic year divided into 6 sequential epochs (typically 3–4 weeks each) with explicit preference-window deadlines, allocation dates, and active date ranges. |
| `REQ-CUST-ACAD-007` | MUST | **Module Catalog & Prerequisite Rules:** Teachers and leadership publish epoch modules specifying eligible grades/levels, scheduled half-days, room/resource limits, min/max student capacity, and optional prerequisite modules (preventing circular prerequisites). |
| `REQ-CUST-ACAD-008` | MUST | **Ranked Wish Submission:** During an open epoch selection window, students (from the configured grade upward) and/or parents submit ranked module preferences, validated live against the child's active half-days and completed prerequisites. |
| `REQ-CUST-ACAD-009` | MUST | **Fair Capacity Allocation & Teacher Review:** Administration runs a deterministic fair matching algorithm (respecting capacities, prerequisites, and half-day attendance), reviews/adjusts placements in a visual board before publishing, and publishes final allocations live to all families and teachers. |
| `REQ-CUST-ACAD-010` | MUST | **Self-Directed Modules (`Eigenmodule` / `Lernatelier`):** Students can propose a self-directed project module (topic, learning goals, required mentor check-ins, half-day slot). Mentors review, request revisions, or approve the proposal and record qualitative completion feedback at the end of the epoch. |
| `REQ-CUST-ACAD-011` | MUST | **School Year Rollover Wizard (`Schuljahreswechsel`):** Administration prepares the upcoming academic year in a guided preview wizard that promotes cohorts (including `Primarschule` → `OS` stage transitions that trigger OS digital-workspace consent requests), rolls forward active weekly half-day schedules, meal/bus subscriptions, and tuition contracts into the new year's `[start, end)` `daterange`, graduates departing students cleanly, and archives prior-year epochs. |

---

## 4. Allocation Edge Cases, Learning Documentation & Special Needs

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ACAD-012` | MUST | **Allocation Fallbacks & Post-Publication Corrections:** Students who submit no wishes (or wishes after the deadline) are placed automatically into modules with remaining capacity that fit their half-days and prerequisites, flagged for review. Modules below their configured minimum capacity can be cancelled before publication, with their students re-allocated by the next-ranked wish. After publication, administration can move individual students manually; affected families, students and teachers are notified live, and every move is recorded in the administrative audit trail. |
| `REQ-CUST-ACAD-013` | MUST | **Schedule Change Rejection & Withdrawal:** Administration can reject a change request with a mandatory reason (visible to the family), and families can withdraw a pending request themselves. Neither action changes the active schedule. |
| `REQ-CUST-ACAD-014` | SHOULD | **Learning Reports & Progress Conversations (`Lernberichte` / `Standortgespräche`):** Mentors draft semester learning reports per student from structured templates (competence areas, qualitative text, optional OS grades), circulate them for co-teacher input, and release them to guardians (and OS students) as immutable PDFs in the document repository. Conference outcomes and agreed goals can be recorded as a short protocol visible to the attending guardians. |
| `REQ-CUST-ACAD-015` | SHOULD | **OS Transition Support (`Übertritt`):** For OS students, the school can issue transition documents (report extracts, attendance confirmation) for upper secondary school (*Gymnasium/FMS*) or apprenticeship (*Lehre*) applications, and record *Schnupperlehre* days as planned absences that do not count against leave quotas. |
| `REQ-CUST-ACAD-016` | SHOULD | **Special Educational Needs & Therapies (`Förderplanung`):** Authorised staff maintain individual support plans (goals, measures, review dates) and recurring external therapy slots during school time (speech therapy, psychomotor therapy). Support plans are classified as **sensitive personal data** (same encryption, consent and DSV audit tier as health data) and are invisible to kitchen, bus, finance and unassigned staff. |
| `REQ-CUST-ACAD-017` | COULD | **Rooms & Resource Conflicts:** Modules and conferences can reference rooms or shared resources (workshop, gym, school van); the system warns about double bookings in the module board and conference publication. |
