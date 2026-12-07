# Customer Requirements: Communication ("Klapp, but better"), Conferences & Calendar

Each requirement carries a unique identifier (`REQ-CUST-COMM-*`) referenced by User Journeys (`UJ-*`) and E2E tests.

---

## 1. Structured School-Home Communication (Replacing Signal Groups)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-001` | MUST | **Targeted Announcements & Digital Letters (`Elternbriefe`):** Staff send announcements to the whole school, a stage, an epoch module, a bus route, or custom groups, with PDF/file attachments, optional structured RSVP/consent questions, and read-receipt tracking with 1-click reminder nudges to unread households. |
| `REQ-CUST-COMM-002` | MUST | **Events, Excursions, Project Weeks & Camps (`Klassenlager`):** Staff publish single-day excursions and multi-day camps with registration deadlines, meal/gear options, downloadable packing lists, and automatic visibility in every participating child's calendar. |
| `REQ-CUST-COMM-003` | MUST | **Structured 1:1 Threads (No Chaotic Group Chats):** Parents and teachers communicate via topic-tagged 1:1 threads linked to the child (with optional co-teacher or leadership inclusion), preventing unmoderated parent-chat escalation. |
| `REQ-CUST-COMM-004` | MUST | **Teacher Quiet Hours with Active-Duty Emergency Bypass:** Schools configure teacher quiet hours (e.g., `17:30–07:30` and weekends). Parents can write anytime, but standard messages are queued until the next working window—**whereas** morning absences cascade immediately, and urgent logistics during active after-school care (`Hort`), active bus runs, or multi-day camps (`Lager`) route immediately to the designated on-duty staff inbox. |
| `REQ-CUST-COMM-005` | MUST | **Dual Portal + Privacy-Safe Email Delivery:** Announcements, event notices, and unread messages notify parents both live in the portal and via email (instant or configurable daily digest). Sensitive health/absence reasons are never included in plaintext emails. |

---

## 2. Parent-Teacher Conferences (`Standort- & Elterngespräche`)

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-006` | MUST | **Collision-Free Conference Slot Booking:** Teachers publish available interview time slots for a conference period. Parents book slots in real time; the system prevents teacher double-booking and prevents an attending parent from booking overlapping slots across multiple siblings. |
| `REQ-CUST-COMM-007` | MUST | **Separated Parents Support:** Separated guardians can either co-attend a single booked conference slot or book two independent slots if configured for the child, and cancelling a slot immediately frees it for re-booking. |

---

## 3. Unified Child Calendar & External iCal Feed

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-008` | MUST | **Single Aggregated Calendar per Child:** Parents (and OS students) see a live week/month/agenda calendar combining all 8 time sources: (1) active weekly half-days, (2) allocated epoch & self-directed modules, (3) meal bookings, (4) bus pickup/drop-off times & stops, (5) after-school/holiday care, (6) active absences (visually overlaid on cancelled items), (7) excursions/camps/conferences, and (8) school holidays & cantonal public holidays. |
| `REQ-CUST-COMM-009` | MUST | **Revocable Privacy-Safe `.ics` Subscription:** Each guardian can generate and 1-click rotate/revoke personal `webcal://` / HTTPS `.ics` subscription links (per child or combined across siblings) for Apple Calendar, Google Calendar, and Outlook, displaying neutral titles (`"Abgemeldet"`, `"Mittagstisch"`, `"Schulbus 07:42 Haltestelle Dorf"`) without confidential medical notes. |

---

## 4. Multilingual Swiss UX (`i18n`) & Delivery Reliability

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-010` | MUST | **Swiss Multilingual Portal (`de-CH`, `fr-CH`, `it-CH`, `en`) & Bounce Visibility:** Every user selects their preferred UI and notification language (`de-CH` default using strict Swiss `ss` orthography, plus `fr-CH`, `it-CH`, `en`), which also governs system emails and Swiss QR-bill payment-part labels. Hard SMTP bounces or delivery failures flag the affected guardian email on the administration dashboard so unreachable families are spotted immediately. |

---

## 5. Notification Control, Media Consent & Parent Participation

| ID | Priority | Requirement & Acceptance Criteria |
| :--- | :--- | :--- |
| `REQ-CUST-COMM-011` | MUST | **Notification Preference Centre:** Each user chooses, per category (announcements, messages, logistics, finance, emergencies), whether to be notified instantly, in a daily digest, or only in the portal. **Emergency broadcasts and missing-child alerts can never be muted.** |
| `REQ-CUST-COMM-012` | SHOULD | **Web Push Notifications (Opt-In per Device):** Users of the installed PWA can enable push notifications per device. Push payloads carry only a neutral title and a deep link (e.g. *"New message from school"*), never names of other children, health or absence details. Devices can be removed from the account settings at any time. |
| `REQ-CUST-COMM-013` | MUST | **Photo & Media Consent Enforcement:** When staff attach photos to announcements, event reports or a gallery, they tag the children shown. Publishing is blocked for any tagged child without active photo/media consent for that audience (internal portal vs. public website), and revoking consent hides already published photos of that child within one minute. |
| `REQ-CUST-COMM-014` | SHOULD | **Message Attachments, Absence Replies & Delegation:** 1:1 threads support attachments (allow-listed file types, size limit). Teachers can set an out-of-office period with an automatic reply and a delegate (e.g. the co-teacher or substitute) who receives new threads in the meantime. |
| `REQ-CUST-COMM-015` | SHOULD | **Parent Volunteer Shifts (`Elternmitarbeit`):** The school publishes volunteer shifts (cleaning, events, transport, garden) with capacities. Households sign up, swap or cancel shifts, and see their progress against the household's annual hour obligation. At year end the school can optionally bill unfulfilled hours at a configured rate. |
| `REQ-CUST-COMM-016` | COULD | **Moderated Parent Council Channel (`Elternrat`):** Parent representatives can send moderated announcements to the parents of their class or stage (pre-approved by leadership), without opening a reply-all group chat. |
