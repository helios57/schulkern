# Customer Requirements — Daily Operations: Absences, Meals, Bus, Care (`REQ-CUST-OPS`)

Core promise: **one absence report updates every affected role instantly**.

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-OPS-001` | MUST | **One-tap absence:** half-day, day or date range, with a category (illness, appointment, family leave) and an optional note visible only to teachers. |
| `REQ-CUST-OPS-002` | MUST | **Atomic cascade:** reporting, cancelling or shortening an absence updates attendance, the kitchen count, the bus manifest, care attendance and the child calendar in one transaction, live, with no extra messages. |
| `REQ-CUST-OPS-003` | MUST | **Meal subscriptions:** recurring weekdays plus single-day additions or cancellations. |
| `REQ-CUST-OPS-004` | MUST | **Cutoff vs. billing:** free cancellation until a configured cutoff (e.g. `08:00`). A later cancellation still removes the child from the kitchen count, but the meal stays billable unless finance waives it (*Kulanz*). |
| `REQ-CUST-OPS-005` | MUST | **Kitchen view:** live totals (standard/vegetarian/vegan) and a per-child list with name, menu and allergy tags (anaphylaxis highlighted). Never diagnoses or absence reasons. |
| `REQ-CUST-OPS-006` | MUST | **Routes & stops:** ordered stops with morning and afternoon times. Subscriptions per weekday and direction, so a child can use different stops for two households. |
| `REQ-CUST-OPS-007` | MUST | **Ride exceptions:** within cutoffs: *not riding*, *parent pickup*, *different stop*. If the trip is full, the guardian is offered alternatives or can ask the office, which can overbook with a reason the driver sees. |
| `REQ-CUST-OPS-008` | MUST | **Driver manifest:** per-stop list of today's riders with 1-tap boarding/alighting. It keeps working through dead zones and syncs on reconnect ([ADR-13](../../DECISIONS.md)). |
| `REQ-CUST-OPS-009` | MUST | **Trip-bound emergency numbers:** the driver sees guardian phone numbers for children on the trip only while the trip is active. |
| `REQ-CUST-OPS-010` | MUST | **Care booking:** before/after-school care (*Hort*) and holiday blocks with capacity, deadlines and automatic waitlist promotion. Staff can book beyond capacity or deadline with a reason. |
| `REQ-CUST-OPS-011` | MUST | **Check-out & pickup verification:** care staff see authorised pickup persons (relationship, phone, optional photo/ID note) and any restrictions before releasing a child. |
| `REQ-CUST-OPS-012` | MUST | **Staff substitution (*Stellvertretung*):** a date-bounded substitute gets the substituted person's operational access (roll call, emergency cards, duty messages, manifest), which expires automatically without changing ownership. |
| `REQ-CUST-OPS-013` | SHOULD | **Menu & allergens:** a weekly menu with declared allergens (Swiss LIV allergen groups), shown to families. Matching consented allergy tags are highlighted for the kitchen. |
| `REQ-CUST-OPS-014` | COULD | **Staff & guest meals:** added to the count (name + menu only) and exported monthly for billing. |
| `REQ-CUST-OPS-015` | SHOULD | **Bus delay notice:** one tap (`+5/+10/+20 min`, *cancelled*) notifies only the families on that trip. The notice expires at trip end. |
| `REQ-CUST-OPS-016` | MUST | **Printable fallbacks:** class rosters, kitchen list, bus manifests and emergency cards as A4 portrait PDFs with a print timestamp and a confidentiality footer. Printing is logged. This is the guaranteed outage fallback ([ADR-13](../../DECISIONS.md)). |
| `REQ-CUST-OPS-017` | SHOULD | **Ad-hoc & holiday care:** same-day bookings within lead time and capacity, and holiday weeks with per-day options. Late cancellations follow the meal cutoff rules. |
