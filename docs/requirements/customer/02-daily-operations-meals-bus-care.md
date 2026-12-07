# Customer Requirements: Daily Operations — Absence Cascade, Meals, Bus & Care

Each requirement carries a unique identifier (`REQ-CUST-OPS-*`) referenced by User Journeys (`UJ-*`) and E2E tests.

---

## 1. Single-Action Child Absence & Atomic Cascade

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-001` | MUST | **One-Tap Child Absence Submission:** Parents can report a child absent for a half-day, full day, or date range with category (*Illness, Medical/Dental Appointment, Family Leave / Jokertag*) and optional confidential note for the teacher. |
| `REQ-CUST-OPS-002` | MUST | **Instant Multi-Role Cascade (Zero Duplicate Reporting):** Submitting (or cancelling/shortening) an absence immediately and atomically updates: (1) classroom/epoch attendance lists, (2) the kitchen's live meal count, (3) the school bus driver's live stop manifest, (4) after-school care (`Hort`) attendance, and (5) the child's calendar—without requiring separate messages or page reloads. |

---

## 2. School Meals & Kitchen Operations (`Mittagstisch`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-003` | MUST | **Recurring Meal Subscriptions & Single-Day Overrides:** Parents manage recurring weekday meal subscriptions (e.g., every Tue & Thu) as well as ad-hoc single-day additions or cancellations. |
| `REQ-CUST-OPS-004` | MUST | **Cutoff Deadlines vs. Billing Separation:** Schools configure booking and free-cancellation cutoffs (e.g., cancel free until `08:00` on the meal day). Cancelling *after* `08:00` immediately removes the child from the kitchen's live preparation count (preventing food waste) while keeping the meal flagged as **billable** unless waived by administration (*Kulanz*). |
| `REQ-CUST-OPS-005` | MUST | **Privacy-Minimized Live Kitchen Tablet View:** Kitchen staff see live meal totals (Standard / Vegetarian / Vegan) and a per-child checklist showing **only** child name, menu preference, and explicit dietary/allergy warnings (including highlighted anaphylaxis alerts)—never medical diagnoses or absence reasons. |

---

## 3. School Bus Logistics (`Schulbus`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-006` | MUST | **Routes, Ordered Stops & Alternating Custody Stops:** Administration manages bus routes and ordered stops with scheduled morning pickup and afternoon drop-off times. Subscriptions are configurable per weekday and direction (outbound/inbound), natively supporting children commuting between two separated parent households on different weekdays. |
| `REQ-CUST-OPS-007` | MUST | **Single-Ride Exceptions:** Parents (within school cutoff rules) and staff can record single-day ride exceptions: *"Not riding today"*, *"Direct parent pickup"*, or *"Different stop today (if capacity allows)"*. |
| `REQ-CUST-OPS-008` | MUST | **Mobile Driver Live Manifest & Offline Dead-Zone Mode:** Bus drivers view a mobile-optimized per-stop manifest showing only children actually riding that trip, record 1-tap boarding/alighting check-ins, and retain read/check-in capability across rural cellular dead zones with automatic sync on reconnect. |
| `REQ-CUST-OPS-009` | MUST | **Purpose-Bound Emergency Numbers on Bus:** Guardian emergency phone numbers are accessible to the bus driver **only during the active trip window** for children on that route, and disappear once the route is completed. |

---

## 4. After-School & Holiday Care (`Hort & Ferienbetreuung`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-010` | MUST | **Care Slot Booking, Capacities & Waitlists:** Schools publish morning/afternoon care (`Randzeiten`/`Hort`) and holiday camp blocks with capacities, registration deadlines, and automatic waitlist promotion. |
| `REQ-CUST-OPS-011` | MUST | **Check-In & Authorized Pickup Verification:** Care staff check children in/out and see the verified list of **authorized pickup persons** (`Abholberechtigte` with relationship, phone, and optional photo/ID note) plus any explicit pickup restrictions before releasing a child. |

---

## 5. Staff Absences & Temporary Substitutions (`Stellvertretung`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-012` | MUST | **Date-Bounded Staff Substitution (`Stellvertretung`):** When a homeroom teacher, epoch teacher, care lead, or bus driver is absent, school administration assigns a substitute staff member for the exact date/period. The substitute immediately receives live access to that cohort's attendance list, consented allergy/emergency cards, urgent duty messages, or active bus manifest for the substitution window—automatically expiring when the period ends without altering permanent class ownership. |

---

## 6. Menus, Transport Disruptions & Outage Fallbacks

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-013` | SHOULD | **Weekly Menu Plan with Allergen Declaration:** The kitchen publishes the weekly menu (standard / vegetarian / vegan) with the 14 declarable allergens (Swiss food information ordinance, LIV), visible to families and in the child calendar. Children whose consented allergy tags match a declared allergen are highlighted on the kitchen tablet for that day. |
| `REQ-CUST-OPS-014` | COULD | **Staff & Guest Meals:** Staff and visitors can be added to the daily meal count (name + menu type only) and billed via a monthly staff meal export. |
| `REQ-CUST-OPS-015` | SHOULD | **Bus Delay & Disruption Notices:** The driver (one tap with preset delays: `+5`, `+10`, `+20 min`, *"route cancelled"*) or administration can announce a delay or cancellation for a running or upcoming trip. Only guardians of children riding that trip are notified live (portal, Web Push and email). The notice disappears automatically when the trip ends. |
| `REQ-CUST-OPS-016` | MUST | **Printable Outage Fallbacks:** Class rosters, the daily kitchen list, each bus manifest and the consented emergency card set can be printed as A4 portrait PDFs at any time. Every printout carries a print timestamp and a "contains confidential data, destroy after use" notice, and the print is recorded. Each morning a staff member can pre-print the fallback set so that operations continue during a full server or network outage. |
| `REQ-CUST-OPS-017` | SHOULD | **Ad-Hoc Care & Holiday Camp Booking:** Guardians can book a single care afternoon at short notice (if capacity and a configurable lead time allow) and register for holiday care weeks with per-day options. Late cancellations follow the same cutoff/billable separation as meals. |
