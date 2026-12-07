# Customer Requirements — Academics, Half-Day Schedules & Epochs (`REQ-CUST-ACAD`)

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ACAD-001` | MUST | **Multi-child overview:** a guardian sees all linked children with stage/grade, mentor (*Lernbegleitung*), active half-day schedule, current modules and today's logistics status. |
| `REQ-CUST-ACAD-002` | MUST | **Shared-custody visibility:** every guardian with `custody` or `academic_view` sees the child's schedule, modules and learning documents, independent of household. |
| `REQ-CUST-ACAD-003` | MUST | **10 half-days, minimum 5:** a week has 10 half-days (Mon–Fri, AM/PM). Every schedule has `>= 5` half-days plus any stage-specific mandatory half-days configured by the school. |
| `REQ-CUST-ACAD-004` | MUST | **Schedule change request:** a custodial guardian requests a new half-day combination with an effective date and a reason. Notice deadlines and epoch boundaries are warnings that the administration can override ([ADR-23](../../DECISIONS.md)). Status `SUBMITTED → UNDER_REVIEW → APPROVED / REJECTED` updates live. |
| `REQ-CUST-ACAD-005` | MUST | **Impact preview & period split:** before submit and approval, the UI shows conflicts with modules, meals and bus, plus the tuition delta. Approval splits the schedule at the effective date without gaps, overlaps or lost history. |
| `REQ-CUST-ACAD-006` | MUST | **6-epoch year:** administration defines 6 epochs per school year with wish window, allocation date and active date range. |
| `REQ-CUST-ACAD-007` | MUST | **Module catalog:** modules have eligible grades, half-day slots, room, min/max capacity and optional prerequisites. Circular prerequisites are rejected; for a single student, staff can waive a prerequisite or exceed the capacity with a reason. |
| `REQ-CUST-ACAD-008` | MUST | **Ranked wishes:** during the window, students (from a configured grade) and/or guardians rank modules. Wishes are validated live against half-days and completed prerequisites. |
| `REQ-CUST-ACAD-009` | MUST | **Fair allocation:** a deterministic algorithm (seeded, reproducible) respects capacity, prerequisites and half-days. Administration reviews and adjusts it on a board, then publishes live to families and teachers. |
| `REQ-CUST-ACAD-010` | MUST | **Self-directed modules (*Eigenmodule*):** a student proposes topic, goals, check-ins and slot. The mentor requests revisions or approves, and records qualitative feedback at epoch end. |
| `REQ-CUST-ACAD-011` | MUST | **School-year rollover (*Schuljahreswechsel*):** a preview wizard promotes cohorts (Primary → OS triggers M365 consent requests), rolls schedules, subscriptions and contracts into the new year, graduates leavers and archives epochs. Execution is all-or-nothing. |
| `REQ-CUST-ACAD-012` | MUST | **Allocation fallbacks & corrections:** non-submitters and late submitters are auto-placed (flagged `AUTO_ASSIGNED`). Under-filled modules can be cancelled before publishing, with their students re-allocated. Post-publication moves notify everyone affected and are audited. |
| `REQ-CUST-ACAD-013` | MUST | **Reject & withdraw:** administration rejects a change request with a reason visible to the family, and the family can withdraw a pending request. Neither changes the active schedule. |
| `REQ-CUST-ACAD-014` | SHOULD | **Learning reports (*Lernberichte*):** the mentor drafts from a template, co-teachers comment, and the release produces an immutable PDF for guardians (and OS students). Conference protocols are visible to the attending guardians. |
| `REQ-CUST-ACAD-015` | SHOULD | **OS transition (*Übertritt*):** transition documents for Gymnasium/apprenticeship applications. *Schnupperlehre* days are a separate leave type, shown apart in the leave summary. |
| `REQ-CUST-ACAD-016` | SHOULD | **Special needs (*Förderplanung*):** support plans (goals, measures, reviews) and recurring therapy slots. Support plans are in the health tier ([ADR-07](../../DECISIONS.md)). |
| `REQ-CUST-ACAD-017` | COULD | **Rooms & resources:** modules and conferences reference rooms/resources, and double bookings show a warning. |
