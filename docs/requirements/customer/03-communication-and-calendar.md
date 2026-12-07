# Customer Requirements — Communication, Conferences & Calendar (`REQ-CUST-COMM`)

Goal: replace chat groups with structured, calm communication that protects teachers' time ("Klapp, but better").

| ID | Prio | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-001` | MUST | **Announcements & letters (*Elternbriefe*):** targeted to school, stage, class, module, bus route or a custom group. Attachments, optional RSVP/consent questions, read receipts and a 1-click reminder to unread households. |
| `REQ-CUST-COMM-002` | MUST | **Events & camps:** excursions, project weeks and camps with registration deadline, options, packing lists, and automatic entries in participants' calendars. |
| `REQ-CUST-COMM-003` | MUST | **1:1 threads, no group chats:** topic-tagged threads per child between guardian and teacher, optionally with a co-teacher or leadership. |
| `REQ-CUST-COMM-004` | MUST | **Quiet hours with duty bypass:** configurable teacher quiet hours (e.g. `17:30–07:30`, weekends) queue normal messages until the next working window. Absences and urgent logistics during active care, bus trips or camps reach the on-duty inbox immediately. |
| `REQ-CUST-COMM-005` | MUST | **Portal + privacy-safe email:** every notification appears in the portal and by email (instant or digest). Emails never contain health or absence reasons. |
| `REQ-CUST-COMM-006` | MUST | **Conference booking:** teachers publish slots, and guardians book live. No teacher double booking, and no overlapping bookings for the same guardian across siblings. |
| `REQ-CUST-COMM-007` | MUST | **Separated parents at conferences:** joint attendance or two separate slots (if enabled). Cancelling frees the slot immediately. |
| `REQ-CUST-COMM-008` | MUST | **Child calendar:** a live week/month/agenda view merging half-days, modules, meals, bus times, care, absences (overlaid), events/conferences and holidays. |
| `REQ-CUST-COMM-009` | MUST | **iCal feed:** a personal, rotatable/revocable `.ics` URL per child or family, with neutral titles (*"Abgemeldet"*, *"Mittagstisch"*) and no confidential notes. |
| `REQ-CUST-COMM-010` | MUST | **Languages & bounces:** per-user language for UI, email and QR-bill labels: `de-CH` (Swiss `ss`), `fr-CH`, `it-CH`, `en` ([ADR-15](../../DECISIONS.md)). Hard email bounces are flagged on the admin dashboard. |
| `REQ-CUST-COMM-011` | MUST | **Notification preferences:** per category: instant, daily digest or portal only. Emergency broadcasts and missing-child alerts cannot be muted. |
| `REQ-CUST-COMM-012` | SHOULD | **Web Push (opt-in per device):** neutral title + deep link only. Devices are removable in settings. Email remains the guaranteed channel ([ADR-12](../../DECISIONS.md)). |
| `REQ-CUST-COMM-013` | MUST | **Photo consent enforcement:** staff tag children in photos. Publishing is blocked for children without photo consent for that audience, and revoking consent hides their photos within one minute. |
| `REQ-CUST-COMM-014` | SHOULD | **Attachments & out-of-office:** allow-listed attachment types with a size limit. Teacher out-of-office with an automatic reply and a delegate. |
| `REQ-CUST-COMM-015` | SHOULD | **Parent volunteer shifts (*Elternmitarbeit*):** shifts with capacity, sign-up/swap, household hour obligation, and an optional year-end billing draft for missing hours. |
| `REQ-CUST-COMM-016` | COULD | **Parent council channel:** one-way announcements by parent representatives after leadership approval. No reply-all. |
