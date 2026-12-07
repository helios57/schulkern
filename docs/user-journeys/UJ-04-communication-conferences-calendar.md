# User Journey `UJ-04`: Announcements, Quiet-Hours Messaging, Conferences & iCal Sync

- **Actors:** `UP-04` (Teacher Lukas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-07` (Care Claudia), `UP-08` (Finance Thomas), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-COMM-001`–`REQ-CUST-COMM-009`, `REQ-CUST-COMM-011`–`REQ-CUST-COMM-016`, `REQ-CUST-GOV-010`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-007`, `REQ-TECH-RPC-009`, `REQ-TECH-DB-002`, `REQ-TECH-DB-004`, `REQ-TECH-DB-006`, `REQ-TECH-SEC-004`, `REQ-TECH-QA-010`
- **Features:** `comm`: S1–S6, S8, E1, E3–E5, E7. Core: the iCal feed (S4 token and file, E2) and notifications (S7, E6). S4's calendar shows whatever enabled features feed it (here all).
- **Preconditions:** teacher quiet hours `17:30–07:30` Mon–Fri and all weekend; *Hort* duty `15:30–18:30` (`UP-07`); a 3-day OS *Klassenlager* running with a duty leader; `UP-04` offers 6 conference slots from `16:00` in 30-minute steps.

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-04.S1` — Targeted Announcement, RSVP, Read Receipts & Reminder
1. **Action:** `UP-04` publishes the event *Autumn Forest Excursion* to Grades 3–4 with a packing-list PDF, registration deadline `2026-10-02` and the option *"Needs school rain boots? Yes/No"*. `UP-01` registers Leo and answers *No*; `UP-04` clicks *Remind unread*. Sandra registers Mael one day after the deadline.
2. **Expected:** Live for `UP-01` and `UP-02` and in Leo's and Mael's calendars; emails in Mailpit without sensitive content. Counter `1 / 3 households read` live; the reminder reaches only Reto and Sandra. The registration list shows Leo with *No*; Sandra's late registration gets the warning *"deadline passed"* and goes to `UP-04`, who accepts it with a reason.

### `UJ-04.S2` — Quiet-Hours Hold vs. Duty (*Hort* / *Lager*) Bypass
1. **Action:** Tuesday `20:15`, `UP-01` messages `UP-04` about Leo's reading. Wednesday `17:45` she sends an urgent *Hort pickup delay* and an urgent camp message for Nora.
2. **Expected:** The first shows *"Saved — will be delivered to Lukas Meier at 07:30 tomorrow (quiet hours)"* and reaches him at `07:30`. The urgent ones bypass quiet hours and appear live on `UP-07`'s tablet and in the camp duty inbox.

### `UJ-04.S3` — Conflict-Free Conferences for Siblings & Separated Parents
1. **Action:** `UP-01` books `16:00` for Leo (Teacher A), then `16:00` for Nora (Teacher B). Reto books `17:00` and Sandra `17:30` for Mael; Reto cancels.
2. **Expected:** `UP-01` is warned *"you already have a conference at 16:00"* with `16:30` suggested and takes it (booking anyway is allowed). Reto's and Sandra's bookings succeed; `17:00` is free again right after the cancellation.

### `UJ-04.S4` — Child Calendar & Redacted `.ics` Feed
1. **Action:** `UP-01` creates her iCal link, fetches it, then rotates it.
2. **Expected:** Valid RFC 5545 (`CRLF`, 75-byte folding, `Europe/Zurich`, `Cache-Control: private, no-store`, `ETag`) with all 9 sources (schedule, epoch modules, meal, bus, care, absence, event, conference, holiday). Leo's fever reads `Leo – Abgemeldet`. The old link returns `404` after rotation.

### `UJ-04.S5` — Photo Consent on Publication
1. **Action:** `UP-04` attaches 3 photos tagging Leo, Mael and a classmate without photo consent. Later `UP-01` revokes Leo's photo consent.
2. **Expected:** Publishing stops (consent: hard stop), naming the child to `UP-04` only and offering to remove the photo from the set; it publishes after removal. After the revocation Leo's photos are hidden from everyone within one minute.

### `UJ-04.S6` — Volunteer Shifts & Hour Obligation
1. **Action:** `UP-09` publishes *Spring Cleaning* (`Sat 09:00–12:00`, 8 places, 3 h). `UP-01` signs up, then swaps to the afternoon garden shift.
2. **Expected:** Places update live; Keller shows `3 / 12 h`. At year end `UP-08`'s report offers optional draft lines for households below target (`REQ-CUST-COMM-015`); nothing is issued automatically.

### `UJ-04.S7` — Notification Preferences, Digest & Web Push
1. **Action:** `UP-01` sets announcements to *daily digest*, messages to *instant*, enables push on her home-screen iPhone app. Three announcements and one teacher reply follow.
2. **Expected:** One digest email at `18:00`. The reply triggers a push with only *"Neue Nachricht"* and a deep link (payload decrypted in the test). Emergency broadcasts still arrive instantly.

### `UJ-04.S8` — Out-of-Office Delegation
1. **Action:** `UP-04` is out of office `[2026-11-09, 2026-11-13)` with a co-teacher as delegate; `UP-01` starts a thread about Leo.
2. **Expected:** Auto-reply to `UP-01`; the delegate reads and answers; `UP-04` sees the full history on return.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-04.E1` | Two parents book the last `16:00` slot in the same millisecond. | One wins; the other gets `ALREADY_EXISTS` with the next free slots; both UIs update live. |
| `UJ-04.E2` | Inspect the stored iCal token and the access log after a fetch. | Only the hash is stored; the log shows `/ical/v1/[REDACTED].ics`. |
| `UJ-04.E3` | Info-only father `UP-14` answers a consent form for Lina via raw RPC. | `PERMISSION_DENIED`; he can read it; only Anna's answer counts. |
| `UJ-04.E4` | A 25 MB `.exe` renamed to `.pdf` is uploaded to a thread. | Rejected before storage (magic bytes, allow-list, size). |
| `UJ-04.E5` | Messages held over the DST weekends (`2026-10-25`, `2027-03-28`). | Delivered once at `07:30` local on Monday. |
| `UJ-04.E6` | A push endpoint returns `410 Gone`. | Subscription deleted, no retries; other devices still get pushes. |
| `UJ-04.E7` | The *Elternrat* messages all Grade 3 parents (`REQ-CUST-COMM-016`). | `PENDING_APPROVAL` until `UP-09` approves, then a one-way announcement; replies go 1:1 to the sender; no addresses exposed. |
