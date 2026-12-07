# User Journey `UJ-04`: Announcements, Quiet-Hours Messaging, Conferences & iCal Sync

- **Primary Actors:** `UP-04` (Teacher Lukas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-07` (Care Claudia), `UP-09` (School Admin)
- **Covered Customer Requirements:** `REQ-CUST-COMM-001` – `REQ-CUST-COMM-009`, `REQ-CUST-COMM-011` – `REQ-CUST-COMM-016`
- **Covered Technical Requirements:** `REQ-TECH-DB-002`, `REQ-TECH-DB-004`, `REQ-TECH-SEC-004`, `REQ-TECH-RPC-005`

---

## Preconditions (Test Seed)
1. Teacher quiet hours policy is configured as `17:30–07:30` Mon–Fri and all weekend.
2. Active *Hort* duty window runs `15:30–18:30` (`UP-07` Claudia on duty), and an active OS 3-day *Autumn Camp* (`Klassenlager`) is running with camp duty leader assigned.
3. Teacher `UP-04` publishes 6 parent-teacher conference slots (`[16:00, 16:30)`, `[16:30, 17:00)`, ...).

---

## Happy-Path Scenarios

### `UJ-04.S1` — Targeted Announcement, Structured RSVP, Read Receipts & 1-Click Nudge
1. **Action:** `UP-04` publishes an *Autumn Forest Excursion* announcement to Primary Grades 3–4 with packing-list PDF attachment and structured question (*"Needs school rain boots? Yes/No"*).
2. **Expected Result:** Appears live in `UP-01` and `UP-02` portals, adds excursion entry to Leo's and Mael's calendars, and enqueues privacy-safe notification emails (verified in Mailpit).
3. **Action:** `UP-01` opens the announcement and answers *No*: `UP-04`'s read-receipt counter updates **live** (`1 / 2 households read`). `UP-04` clicks *"Remind unread"* → only `UP-02` receives a reminder email.

### `UJ-04.S2` — Quiet Hours Hold vs. Active-Duty (`Hort` / `Lager`) Immediate Bypass
1. **Action (Standard Pedagogical Thread during Quiet Hours):** At `20:15` Tuesday, `UP-01` sends a 1:1 message to `UP-04` (*"Question about Leo's reading portfolio"*).
2. **Expected Result:** `UP-01` sees *"Saved — will be delivered to Lukas Meier at 07:30 tomorrow (Quiet Hours)"*. `UP-04` receives **zero** live push or email at `20:15`; native `background_jobs` worker delivers it cleanly at `07:30` Wednesday.
3. **Action (Active Duty Urgent Logistics during Quiet Hours):** At `17:45` (inside teacher quiet hours `> 17:30`, while *Hort* is still active until `18:30`), `UP-01` sends an urgent *Hort Pickup Delay* notice (*"Train delayed 10 min"*), and `UP-01` sends an urgent *Camp Logistics* message for Nora's active *Autumn Camp*.
4. **Expected Result:** Both urgent messages **bypass classroom quiet hours** and appear **instantly live** on `UP-07`'s *Hort* tablet and the Camp Duty inbox.

### `UJ-04.S3` — Collision-Free Conference Booking across Siblings & Separated Parents
1. **Action (Sibling Protection):** `UP-01` books `[16:00, 16:30)` for **Leo** with Teacher A, then tries to book `[16:00, 16:30)` for sibling **Nora** with Teacher B with herself (`UP-01`) as sole attendee.
2. **Expected Result:** Blocked (`guardian_id` GiST exclusion overlap on `UP-01`), prompting `UP-01` to pick `[16:30, 17:00)` instead.
3. **Action (Separated Parents):** For **Mael**, `UP-02` Reto books `[17:00, 17:30)` and Sandra books an independent slot `[17:30, 18:00)` (both succeed). Reto later cancels `[17:00, 17:30)` → soft-cancelled row (`status = 'CANCELLED'`) immediately frees `[17:00, 17:30)` for another family (`WHERE status = 'CONFIRMED'` partial exclusion).

### `UJ-04.S4` — Aggregated Child Calendar & Privacy-Redacted `.ics` Subscription
1. **Action:** `UP-01` generates an iCal feed URL `/ical/v1/{token}.ics` and fetches it via HTTP client.
2. **Expected Result:** Valid RFC 5545 output (`CRLF`, 75-byte line folding, `VTIMEZONE: Europe/Zurich`, `Cache-Control: private, no-store`, `ETag` present) containing all 8 schedule/epoch/meal/bus/care/absence/event/holiday sources, with Leo's fever absence rendered neutrally as `SUMMARY:Leo – Abgemeldet` (zero medical text). Clicking *Rotate Link* immediately invalidates the old token (`404`).

### `UJ-04.S5` — Photo Consent Enforcement on Publication
1. **Action:** `UP-04` attaches 3 excursion photos to an announcement and tags Leo, Mael and a classmate whose family declined *Photo/Website Consent*.
2. **Expected Result:** Publishing is blocked, naming the affected child (visible to `UP-04` only), with options to remove the photo or blur it before upload. After the photo is removed, the post publishes. When `UP-01` later revokes Leo's photo consent, Leo's tagged photos are hidden from every viewer within one minute.

### `UJ-04.S6` — Parent Volunteer Shift Sign-Up & Hour Obligation
1. **Action:** `UP-09` publishes a *Spring Cleaning* shift (`Sat 09:00–12:00`, 8 places, 3 h). `UP-01` signs up, and later swaps to the afternoon garden shift.
2. **Expected Result:** Capacities update live. The Keller household's progress shows `3 / 12 h`. At year end, `UP-08` runs the obligation report, and the households below their target get an optional draft billing line (`REQ-CUST-COMM-015`) for finance review. Nothing is issued automatically.

### `UJ-04.S7` — Notification Preferences, Digest & Web Push
1. **Action:** `UP-01` sets announcements to *daily digest* and messages to *instant*, and enables Web Push on her iPhone PWA.
2. **Expected Result:** Three announcements during the day produce **one** digest email at `18:00`. A teacher reply produces an instant Web Push whose payload contains only *"Neue Nachricht"* + a deep link (verified by decrypting the push payload in the test). An emergency broadcast still arrives instantly despite the digest setting.

### `UJ-04.S8` — Out-of-Office Delegation
1. **Action:** `UP-04` sets out-of-office `[2026-11-09, 2026-11-13)` with delegate co-teacher. `UP-01` opens a new thread about Leo.
2. **Expected Result:** `UP-01` sees the automatic reply. The thread is visible to the delegate, who can answer, and `UP-04` regains it after returning, with the full history.

---

## Edge, Concurrency & Security Cases

| Case ID | Trigger / Edge Condition | Expected System & DB Behavior |
| :--- | :--- | :--- |
| `UJ-04.E1` | Two parents simultaneously click *Book* on `UP-04`'s last `[16:00, 16:30)` slot within the same millisecond. | PostgreSQL GiST exclusion constraint guarantees exactly 1 winner and 1 clean conflict response (`ALREADY_EXISTS`), updating both UIs live. |
| `UJ-04.E2` | Inspect PostgreSQL `ical_feeds` table and HTTP access logs after `.ics` fetch. | Only `SHA-256(token)` exists in DB; HTTP access log redacts `/ical/v1/[REDACTED].ics`. |
| `UJ-04.E3` | Info-only father `UP-14` Daniel tries to answer an RSVP consent form for Lina's excursion via raw RPC. | `PERMISSION_DENIED` (no `consent_authority`). He can read the announcement, and Anna's answer is the only one that counts. |
| `UJ-04.E4` | A parent uploads a `.exe` renamed to `.pdf` (25 MB) to a thread. | Rejected by magic-byte sniffing + allow-list + size limit (`http.MaxBytesReader`) before the blob store is touched. |
| `UJ-04.E5` | Messages are queued during quiet hours over the DST weekends (clocks change on Sunday `2026-10-25` and Sunday `2027-03-28`). | Delivered exactly once at `07:30` local time on the following Monday, never at `06:30` or `08:30` and never twice (`clock.Clock` time-travel test). |
| `UJ-04.E6` | A push subscription endpoint returns `410 Gone`. | The subscription is deleted, no retries happen, and the other devices of the user still receive pushes. |
| `UJ-04.E7` | A parent representative (`Elternrat`) sends a message to all Grade 3 parents (`REQ-CUST-COMM-016`). | It is held as `PENDING_APPROVAL` until leadership approves it, then delivered as a one-way announcement. Recipients can reply only 1:1 to the sender, and the recipients' email addresses are never exposed. |
