# User Journey `UJ-04`: Announcements, Quiet-Hours Messaging, Conferences & iCal Sync

- **Actors:** `UP-04` (Teacher Lukas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-07` (Care Claudia), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-COMM-001`–`REQ-CUST-COMM-009`, `REQ-CUST-COMM-011`–`REQ-CUST-COMM-016`, `REQ-TECH-DB-002`, `REQ-TECH-DB-004`, `REQ-TECH-SEC-004`, `REQ-TECH-RPC-005`
- **Preconditions:**
  1. Teacher quiet hours `17:30–07:30` Mon–Fri and all weekend.
  2. *Hort* duty `15:30–18:30` (`UP-07`); a 3-day OS *Autumn Camp* (*Klassenlager*) running with a camp duty leader.
  3. `UP-04` has published 6 conference slots (`[16:00, 16:30)`, `[16:30, 17:00)`, ...).

## Scenarios

### `UJ-04.S1` — Targeted Announcement, RSVP, Read Receipts & Reminder
1. **Action:** `UP-04` publishes *Autumn Forest Excursion* to Primary Grades 3–4 with a packing-list PDF and question *"Needs school rain boots? Yes/No"*.
2. **Expected:** Live in `UP-01` and `UP-02` portals; excursion added to Leo's and Mael's calendars; notification emails without sensitive content in Mailpit.
3. **Action:** `UP-01` opens it and answers *No*: counter shows `1 / 2 households read` within 2 s. *"Remind unread"* emails only `UP-02`.

### `UJ-04.S2` — Quiet-Hours Hold vs. Duty (*Hort* / *Lager*) Bypass
1. **Action:** Tuesday `20:15`, `UP-01` messages `UP-04` 1:1 (*"Question about Leo's reading portfolio"*).
2. **Expected:** `UP-01` sees *"Saved — will be delivered to Lukas Meier at 07:30 tomorrow (Quiet Hours)"*. No push or email to `UP-04` at `20:15`; `background_jobs` delivers at `07:30` Wednesday.
3. **Action:** `17:45` (quiet hours, *Hort* active until `18:30`): `UP-01` sends an urgent *Hort Pickup Delay* (*"Train delayed 10 min"*) and an urgent *Camp Logistics* message for Nora's camp.
4. **Expected:** Both bypass quiet hours and appear within 2 s on `UP-07`'s tablet and in the camp duty inbox.

### `UJ-04.S3` — Conflict-Free Conferences for Siblings & Separated Parents
1. **Action:** `UP-01` books `[16:00, 16:30)` for Leo with Teacher A, then `[16:00, 16:30)` for Nora with Teacher B, herself sole attendee.
2. **Expected:** Warning *"you already have a conference at 16:00"* with `[16:30, 17:00)` suggested; `UP-01` picks it (or books anyway, e.g. if her partner attends).
3. **Action:** For Mael, Reto books `[17:00, 17:30)`, Sandra `[17:30, 18:00)`; both succeed. Reto cancels: row `status = 'CANCELLED'`, slot immediately bookable (exclusion `WHERE status = 'CONFIRMED'`).

### `UJ-04.S4` — Child Calendar & Redacted `.ics` Feed
1. **Action:** `UP-01` creates `/ical/v1/{token}.ics` and fetches it over HTTP.
2. **Expected:** Valid RFC 5545 (`CRLF`, 75-byte folding, `VTIMEZONE: Europe/Zurich`, `Cache-Control: private, no-store`, `ETag`) with all 8 sources (schedule, epoch, meal, bus, care, absence, event, holiday). Fever absence is `SUMMARY:Leo – Abgemeldet`, no medical text. *Rotate Link* makes the old token `404` immediately.

### `UJ-04.S5` — Photo Consent on Publication
1. **Action:** `UP-04` attaches 3 photos tagging Leo, Mael and a classmate whose family declined *Photo/Website Consent*.
2. **Expected:** Publish blocked, naming the child (to `UP-04` only), with remove or blur options; publishes after removal. When `UP-01` revokes Leo's consent, his tagged photos are hidden from all viewers within one minute.

### `UJ-04.S6` — Volunteer Shifts & Hour Obligation
1. **Action:** `UP-09` publishes *Spring Cleaning* (`Sat 09:00–12:00`, 8 places, 3 h). `UP-01` signs up, then swaps to the afternoon garden shift.
2. **Expected:** Capacities update live; Keller household shows `3 / 12 h`. At year end `UP-08`'s obligation report offers optional draft billing lines for households below target (`REQ-CUST-COMM-015`); nothing issued automatically.

### `UJ-04.S7` — Notification Preferences, Digest & Web Push
1. **Action:** `UP-01` sets announcements to *daily digest*, messages to *instant*, enables Web Push on her iPhone PWA.
2. **Expected:** Three announcements yield one digest email at `18:00`. A teacher reply triggers an instant push with only *"Neue Nachricht"* + deep link (payload decrypted in test). Emergency broadcasts still arrive instantly.

### `UJ-04.S8` — Out-of-Office Delegation
1. **Action:** `UP-04` sets out-of-office `[2026-11-09, 2026-11-13)` with a co-teacher delegate. `UP-01` starts a thread about Leo.
2. **Expected:** `UP-01` gets the auto-reply. The delegate can read and answer; `UP-04` regains the thread with full history on return.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-04.E1` | Two parents book the last `[16:00, 16:30)` slot in the same millisecond. | GiST exclusion: 1 winner, 1 `ALREADY_EXISTS`; both UIs update live. |
| `UJ-04.E2` | Inspect `ical_feeds` and HTTP access logs after a fetch. | Only `SHA-256(token)` stored; log shows `/ical/v1/[REDACTED].ics`. |
| `UJ-04.E3` | Info-only father `UP-14` Daniel answers an RSVP consent form for Lina via raw RPC. | `PERMISSION_DENIED` (no `consent_authority`). He can read it; only Anna's answer counts. |
| `UJ-04.E4` | `.exe` renamed to `.pdf` (25 MB) uploaded to a thread. | Rejected by magic bytes + allow-list + size limit (`http.MaxBytesReader`) before storage. |
| `UJ-04.E5` | Messages queued in quiet hours over DST weekends (Sunday `2026-10-25`, Sunday `2027-03-28`). | Delivered once at `07:30` local on Monday, never `06:30`/`08:30`, never twice (`clock.Clock`). |
| `UJ-04.E6` | Push endpoint returns `410 Gone`. | Subscription deleted, no retries; other devices still get pushes. |
| `UJ-04.E7` | *Elternrat* messages all Grade 3 parents (`REQ-CUST-COMM-016`). | `PENDING_APPROVAL` until leadership approves, then a one-way announcement. Replies 1:1 to sender only; recipient emails never exposed. |
