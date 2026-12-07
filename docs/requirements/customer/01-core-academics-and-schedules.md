# Customer Requirements — Academics, Half-Day Schedules & Epochs (`REQ-CUST-ACAD`)

**Features** ([ADR-24](../../DECISIONS.md)): `epochs` 006–010, 012, 017 (built first) · `schedules` 003–005, 013 · `learning` 014–016 · core 001, 002, 011.

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-ACAD-001` | MUST | **Multi-child overview:** a guardian sees each linked child with grade, mentor (*Lernbegleitung*) and, per enabled feature, schedule, modules and today's logistics. |
| `REQ-CUST-ACAD-002` | MUST | **Shared-custody visibility:** every guardian with `custody` or `academic_view` sees schedule, modules and learning documents, regardless of household. |
| `REQ-CUST-ACAD-003` | MUST | **10 half-days, minimum 5:** Mon–Fri AM/PM. Fewer than 5, or missing stage-mandatory half-days, is an overridable warning ([ADR-23](../../DECISIONS.md)). |
| `REQ-CUST-ACAD-004` | MUST | **Schedule change request:** a custodial guardian requests a new combination with effective date and reason; notice deadlines and epoch boundaries are overridable warnings. `SUBMITTED → UNDER_REVIEW → APPROVED / REJECTED`, live. |
| `REQ-CUST-ACAD-005` | MUST | **Impact preview & period split:** the UI previews conflicts with modules, meals, bus and the tuition delta (enabled features). Approval splits the schedule at the effective date without gaps, overlaps or lost history. |
| `REQ-CUST-ACAD-006` | MUST | **6-epoch year:** each epoch has a wish window, an allocation date and an active date range. |
| `REQ-CUST-ACAD-007` | MUST | **Module catalog:** eligible grades, half-day slots, room, min/max capacity, optional prerequisites. Prerequisite cycles are rejected; staff can waive a prerequisite or exceed capacity for one student with a reason. |
| `REQ-CUST-ACAD-008` | MUST | **Ranked wishes:** in the window, students (from a configured grade) and/or guardians rank modules, checked live against half-days (module slots only without `schedules`) and completed prerequisites. |
| `REQ-CUST-ACAD-009` | MUST | **Fair allocation:** a seeded, reproducible algorithm respects capacity, prerequisites and half-days; the admin adjusts it on a board, then publishes live. |
| `REQ-CUST-ACAD-010` | MUST | **Self-directed modules (*Eigenmodule*):** the student proposes topic, goals, check-ins and slot; the mentor requests revisions or approves, and gives feedback at epoch end. |
| `REQ-CUST-ACAD-011` | MUST | **School-year rollover (*Schuljahreswechsel*):** a preview wizard promotes cohorts (Primary → OS triggers M365 consent requests), rolls enabled features into the new year, graduates leavers, archives epochs; all-or-nothing. |
| `REQ-CUST-ACAD-012` | MUST | **Allocation fallbacks:** non- and late submitters are auto-placed (`AUTO_ASSIGNED`); under-filled modules can be cancelled before publishing and re-allocated; moves after publishing notify everyone affected and are audited. |
| `REQ-CUST-ACAD-013` | MUST | **Reject & withdraw:** a rejection shows its reason to the family; the family can withdraw a pending request. Neither changes the active schedule. |
| `REQ-CUST-ACAD-014` | SHOULD | **Learning reports (*Lernberichte*):** drafted from a template, commented by co-teachers, released as an immutable PDF to guardians (and OS students). Conference protocols go to the attending guardians. |
| `REQ-CUST-ACAD-015` | SHOULD | **OS transition (*Übertritt*):** documents for Gymnasium/apprenticeship applications; *Schnupperlehre* is a separate leave type. |
| `REQ-CUST-ACAD-016` | SHOULD | **Special needs (*Förderplanung*):** support plans (goals, measures, reviews) and therapy slots, health tier ([ADR-07](../../DECISIONS.md)). |
| `REQ-CUST-ACAD-017` | COULD | **Rooms:** modules and conferences reference rooms; double bookings warn. |
