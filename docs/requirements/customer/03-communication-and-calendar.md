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
