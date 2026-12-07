# Customer Requirements — Communication, Conferences & Calendar (`REQ-CUST-COMM`)

**Features** ([ADR-24](../../DECISIONS.md)): core 005, 009–012 (notifications and iCal) · `comm` all others (announcements, threads, conferences, the calendar view). Goal: calm, structured communication instead of chat groups.

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-001` | MUST | **Announcements & letters (*Elternbriefe*):** to school, stage, class, module, route or custom group; attachments, optional RSVP/consent questions, read receipts, one-click reminder to unread households. |
| `REQ-CUST-COMM-002` | MUST | **Events & camps:** registration deadline, options, packing lists, entries in participants' calendars. |
| `REQ-CUST-COMM-003` | MUST | **1:1 threads, no group chats:** topic-tagged threads per child between guardian and teacher, optionally with a co-teacher or the school admin. |
| `REQ-CUST-COMM-004` | MUST | **Quiet hours with duty bypass:** teacher quiet hours (e.g. `17:30–07:30`, weekends) hold messages until the next working window; absences and urgent logistics during care, trips or camps reach the on-duty inbox at once. |
| `REQ-CUST-COMM-005` | MUST | **Portal + privacy-safe email:** every notification in the portal and by email (instant or digest); emails never contain health or absence reasons. |
| `REQ-CUST-COMM-006` | MUST | **Conference booking:** teachers publish slots, guardians book live. One booking per slot; a guardian's overlapping bookings across siblings warn ([ADR-23](../../DECISIONS.md)). |
| `REQ-CUST-COMM-007` | MUST | **Separated parents:** joint attendance or two separate slots (if enabled); cancelling frees the slot at once. |
| `REQ-CUST-COMM-008` | MUST | **Child calendar:** live week/month/agenda of half-days, the module timetable by time window, meals, bus, care, absences, events, conferences and holidays (enabled features, via the core `CalendarSource`). Without `comm`, each feature shows its own view (e.g. *My week* in `epochs`). |
| `REQ-CUST-COMM-009` | MUST | **Calendar export (iCal):** every timetable view offers *Kalender exportieren*: a one-time `.ics` download and a rotatable `.ics` subscription URL per student, family or teacher, fed by the enabled features (with `epochs`: the confirmed module timetable for the epoch's weeks); neutral titles (*"Abgemeldet"*, *"Mittagstisch"*), no confidential notes. The subscription URL is shown only when it is created or renewed; renewing makes the old URL invalid at once. Guardians get the family calendar on the account page; the office can download or renew the calendar of any student or teacher. |
| `REQ-CUST-COMM-010` | MUST | **Languages & bounces:** per-user language (`de-CH`, `fr-CH`, `it-CH`, `en`) for UI, email, PDFs and QR-bill labels ([ADR-15](../../DECISIONS.md)); hard bounces (the mail server rejects the address) show on the admin dashboard. |
| `REQ-CUST-COMM-011` | MUST | **Notification preferences:** per category (those of the enabled features) instant, daily digest (`18:00`) or portal only; emergency broadcasts and missing-child alerts cannot be muted. |
| `REQ-CUST-COMM-012` | SHOULD | **Web Push (opt-in per device):** neutral title that never names a child, + deep link; email stays guaranteed ([ADR-12](../../DECISIONS.md)). |
| `REQ-CUST-COMM-013` | MUST | **Photo consent:** staff tag children; publishing stops for children without consent for that audience until they are removed from the photo set (blurring is optional); revoked consent hides photos within 1 min. |
| `REQ-CUST-COMM-014` | SHOULD | **Attachments & out-of-office:** allow-listed types with a size limit; out-of-office with auto-reply and delegate. |
| `REQ-CUST-COMM-015` | SHOULD | **Volunteer shifts (*Elternmitarbeit*):** capacity, sign-up/swap, household hour obligation, optional year-end billing draft for missing hours. |
| `REQ-CUST-COMM-016` | COULD | **Parent council channel:** one-way announcements by parent representatives after the school admin's approval. |
