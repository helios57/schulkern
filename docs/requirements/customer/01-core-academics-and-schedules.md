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
