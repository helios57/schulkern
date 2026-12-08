# Customer Requirements — Daily Operations: Absences, Meals, Bus, Care (`REQ-CUST-OPS`)

**Features** ([ADR-24](../../DECISIONS.md)): `absences` 001, 002 · `meals` 003–005, 013, 014 · `bus` 006–009, 015 · `care` 010, 011, 017 · core 012, 016. Promise: **one absence report updates every affected role instantly.**

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-001` | MUST | **One-tap absence:** half-day, day or range, with category (illness, appointment, family leave) and an optional note for teachers only. |
| `REQ-CUST-OPS-002` | MUST | **Cascade:** reporting, cancelling or shortening an absence updates attendance, kitchen count, bus manifest, care and the child's overview live, without extra messages. It happens in the reporting transaction, through handlers that the enabled features register with core ([ADR-24](../../DECISIONS.md)); features never call each other. |
| `REQ-CUST-OPS-003` | MUST | **Meal subscriptions:** recurring weekdays plus single-day changes. A guardian cancels or adds a single meal in `meals` itself, so the feature works without `absences`; with `absences` on, an absence cancels the meals of its days through the core fact `StudentAbsenceChanged`, for which `meals` registers a handler ([ADR-24](../../DECISIONS.md)). |
| `REQ-CUST-OPS-004` | MUST | **Cutoff vs. billing:** free cancellation until a cutoff (e.g. `08:00`); later, the child leaves the kitchen count but the meal stays billable unless finance waives it (*Kulanz*). Every billable meal is a row in core `billable_lines`: `finance` turns the lines into invoices; without `finance` the finance role or the office exports them as the `BillingSink` CSV for the school's own accounting (each line exported once). |
| `REQ-CUST-OPS-005` | MUST | **Kitchen view:** live totals (standard/vegetarian/vegan) and per child name, menu and consented diet/allergen tags (anaphylaxis highlighted); never diagnoses or absence reasons. |
| `REQ-CUST-OPS-006` | MUST | **Routes & stops:** ordered stops with AM/PM times; subscriptions per weekday and direction (different stops for two households). |
| `REQ-CUST-OPS-007` | MUST | **Ride exceptions:** *not riding*, *parent pickup*, *different stop*. A full trip offers alternatives or a request to the office, which can overbook with a reason the driver sees. |
| `REQ-CUST-OPS-008` | MUST | **Driver manifest:** today's riders per stop with one-tap boarding/alighting; works through dead zones, syncs on reconnect ([ADR-13](../../DECISIONS.md)). |
| `REQ-CUST-OPS-009` | MUST | **Trip-bound emergency numbers:** guardian phones of riders, only while the trip is active. |
| `REQ-CUST-OPS-010` | MUST | **Care booking:** *Hort* and holiday blocks with capacity, deadlines and automatic waitlist promotion; staff can exceed capacity or deadline with a reason. |
| `REQ-CUST-OPS-011` | MUST | **Pickup verification:** before release, care staff see authorised pickup persons (relationship, phone, optional photo/ID note) and restrictions. |
| `REQ-CUST-OPS-012` | MUST | **Substitution (*Stellvertretung*):** a date-bounded substitute gets the operational access of the person replaced (roll call, emergency cards, duty messages, manifest), expiring automatically. |
| `REQ-CUST-OPS-013` | SHOULD | **Menu & allergens:** weekly menu with declared allergens (Swiss LIV groups); matching consented allergy tags are highlighted for the kitchen. |
| `REQ-CUST-OPS-014` | COULD | **Staff & guest meals:** in the count (name + menu only), exported monthly. |
| `REQ-CUST-OPS-015` | SHOULD | **Bus delay notice:** one tap (`+5/+10/+20 min`, *cancelled*) notifies only that trip's families; expires at trip end. |
| `REQ-CUST-OPS-016` | MUST | **Printable fallbacks:** rosters, kitchen list, bus manifests and emergency cards as A4 portrait PDFs with print time and confidentiality footer; printing is logged ([ADR-13](../../DECISIONS.md)). |
| `REQ-CUST-OPS-017` | SHOULD | **Ad-hoc & holiday care:** same-day bookings within lead time and capacity (overridable), holiday weeks per day; late cancellations follow care's own cutoff setting. |
