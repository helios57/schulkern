# User Journey `UJ-04`: Announcements, Quiet-Hours Messaging, Conferences & iCal Sync

- **Primary Actors:** `UP-04` (Teacher Lukas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-07` (Care Claudia), `UP-09` (School Admin)
- **Covered Customer Requirements:** `REQ-CUST-COMM-001` – `REQ-CUST-COMM-009`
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

---

## Edge, Concurrency & Security Cases

| Case ID | Trigger / Edge Condition | Expected System & DB Behavior |
| :--- | :--- | :--- |
| `UJ-04.E1` | Two parents simultaneously click *Book* on `UP-04`'s last `[16:00, 16:30)` slot within the same millisecond. | PostgreSQL GiST exclusion constraint guarantees exactly 1 winner and 1 clean conflict response (`ALREADY_EXISTS`), updating both UIs live. |
| `UJ-04.E2` | Inspect PostgreSQL `ical_feeds` table and HTTP access logs after `.ics` fetch. | Only `SHA-256(token)` exists in DB; HTTP access log redacts `/ical/v1/[REDACTED].ics`. |
