# User Journey `UJ-04`: Announcements, Quiet-Hours Messaging, Conferences & iCal Sync

- **Actors:** `UP-04` (Teacher Lukas), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-07` (Care Claudia), `UP-08` (Finance Thomas), `UP-09` (School Admin), `UP-12` (Secretary), `UP-14` (Anna and info-only father Daniel Graf)
- **Requirements:** `REQ-CUST-COMM-001`–`REQ-CUST-COMM-009`, `REQ-CUST-COMM-011`–`REQ-CUST-COMM-017`, `REQ-CUST-GOV-010`, `REQ-CUST-GOV-021`, `REQ-TECH-SYS-005`, `REQ-TECH-SYS-007`, `REQ-TECH-RPC-009`, `REQ-TECH-DB-002`, `REQ-TECH-DB-004`, `REQ-TECH-DB-006`, `REQ-TECH-SEC-004`, `REQ-TECH-QA-010`
- **Features:** `comm`: S1–S3, S5–S12 (S12: class phone list), S40–S42, S50–S56, E1, E3–E5, E7–E11, E40, E50–E55, E60. `comm` + `care`: S60. `comm` + `safety`: S61. `comm` + `epochs`: S62. `comm` + `epochs` + `meals` + `schedules`: S4. `comm` + `absences` + `bus` + `care`: S63. The calendar shows what the enabled features put into it. Core: E2 (the iCal feed, like the token and the file of S4), E6 (notifications).
- **Preconditions:** teacher quiet hours `17:30–07:30` Mon–Fri and all weekend; for S60 the *Hort* duty `15:30–18:30` (`UP-07`), for S61 a 3-day OS *Klassenlager* running with a duty leader; `UP-04` offers 6 conference slots from `16:00` in 30-minute steps; the school offers the class phone list, expects 12 volunteer hours per household and allows PDF, JPEG and PNG attachments up to 10 MB.
- **Phone (390 px):** S1–S9, S11, S12, S40, S42, S50, S51, S53, S54, S55, S60, S61, S62 and S63 also run in the phone project (boards `Announcements`, `AnnouncementEdit`, `AnnouncementDetail`, `Messages`, `Conferences`, `ChildCalendar` (the agenda comes first), `Consents`, `Volunteers`, `PhoneList`, `Account`, `SettingsSchool`).

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-04.S1` — Targeted Event Announcement with Registration
1. **Action:** `UP-04` publishes the event *Autumn Forest Excursion* (*Herbstwaldausflug*, `2026-10-06`) to his class *3./4. Klasse* with a packing-list PDF, registration deadline `2026-10-02` and the option *"Needs school rain boots? Yes/No"*. `UP-01` opens it from the list, registers Leo and answers *No* (screens: `Announcements`, `AnnouncementEdit`, `AnnouncementDetail`).
2. **Expected:** Live for `UP-01` and `UP-02` and in Leo's and Mael's calendars; emails in Mailpit without sensitive content. For `UP-01` the announcement stands under *Zu erledigen* until she has answered. The registration list shows Leo with *No*, live.

### `UJ-04.S2` — Quiet Hours Hold a Message Until the Morning
1. **Action:** Tuesday `20:15`, `UP-01` messages `UP-04` about Leo's reading (screens: `Messages`); on Wednesday he answers.
2. **Expected:** Before she sends it, the form names the quiet hours. Then she reads *"Saved — will be delivered to Lukas Meier at 07:30 tomorrow (quiet hours)"*. He has no entry, no notice and no email until `07:30`; then the message stands live in his list as new, with one notice and one email that names only the topic *Neue Nachricht*, no child and no content, and her page no longer says that it waits. His answer reaches her live.

### `UJ-04.S3` — Conference Booking for Siblings
1. **Action:** `UP-01` books `16:00` for Leo with `UP-04`, then `16:00` for Nora with another teacher (screens: `Conferences`).
2. **Expected:** The first booking shows live on `UP-04`'s list. For the second she is warned *"you already have a conference at 16:00"* with `16:30` suggested and takes it (*Trotzdem 16:00 buchen* is allowed).

### `UJ-04.S4` — Child Calendar & `.ics` Feed
1. **Action:** On `2026-10-06`, `UP-01` opens Leo's calendar as agenda, week and month (screens: `ChildCalendar`) and goes to the week of `2026-11-02`; there `UP-04` publishes an event for Friday. She looks at October, then at Nora's days. Then she creates her iCal link, fetches it twice and renews it (screens: `Account`).
2. **Expected:** On a phone the agenda comes first. The week shows the entries of every enabled feature: the half-days he attends, the module *Holzwerkstatt I* with time and room, *Mittagstisch*, his mother's conference (*Elterngespräch*, without its topic or the teacher) and, live, the event; October shows the autumn holidays. The feed is valid RFC 5545 (`CRLF`, 75-byte folding, `Europe/Zurich`, `Cache-Control: private, no-store`, `ETag`) with the same entries, each with the child's first name, and the holidays once; an unchanged calendar answers `304`. The old link returns `404` after the renewal. Under Nora's name stands nothing of Leo's.

### `UJ-04.S5` — Photo Consent on Publication
1. **Action:** `UP-01` gives Leo's photo consent for the audience *Klasse* (screens: `Consents`, reached from `Account`); Mael's is given. `UP-04` attaches 3 photos for the class, one of them as a file, tags Leo and Mael, publishes, and then tags a classmate without photo consent on the third and publishes again (screens: `AnnouncementEdit`, `AnnouncementDetail`).
2. **Expected:** Publishing stops (consent: hard stop), naming the child to `UP-04` only and offering *Foto 3 aus der Serie entfernen*; nothing is sent. Before that it stops because the third photo says nothing about who is on it (the children, or *Man erkennt kein Kind*); a picture added as a file stands with the photos, and the form says what to do with a child of another class. It publishes after removal. The families of the class see the two photos and no trace of the third.

### `UJ-04.S6` — Volunteer Shifts & Hour Obligation
1. **Action:** `UP-09` publishes *Spring Cleaning* (`Sat 09:00–12:00`, 8 places, 3 h). `UP-01` signs up, then swaps to the afternoon garden shift (screens: `Volunteers`).
2. **Expected:** Places update live (8 → 7 → 8, the garden shift one less); Keller shows `3 / 12 h`: the hours of a shift count from the sign-up. At year end `UP-08`'s report lists the households below target and creates draft lines for the ones he ticks (`REQ-CUST-COMM-015`); nothing is issued automatically, and no family is told.

### `UJ-04.S7` — Notification Preferences: Announcements as a Digest, Messages at Once
1. **Action:** `UP-01` sets *Mitteilungen der Schule* to *Täglich* and *Nachrichten* to *Sofort* (screens: `Account`). Three announcements and one teacher reply follow.
2. **Expected:** The two topics have a choice each. The reply arrives by email at once; the three announcements come as one digest email at `18:00`. The page says that emergencies cannot be muted (that an emergency comes in spite of a digest: `UJ-09.S5`).

### `UJ-04.S8` — Out-of-Office Delegation
1. **Action:** `UP-01` writes to `UP-04` about Leo; he has it. Then he enters in his account that he is away from `2026-11-09` to `2026-11-12`; without a delegate the form does not save. He chooses the co-teacher Ruth Ammann, leaves the school's text and reads it as a family will (screens: `Account`). On `2026-11-10` `UP-01` answers in the same thread, and starts another one with him (screens: `Messages`).
2. **Expected:** The form names who reads until when. `UP-01` has the auto-reply at once, marked *Automatische Antwort*, with the last day and the delegate's name; the delegate got a notice, sees in her messages for whom she stands in, reads what arrived live and answers with the mark *In Vertretung von Lukas Meier*. In the thread from before she sees the new message and *"Frühere Nachrichten sieht nur Lukas Meier."*, and nothing of what was written to him alone. He gets no email about it. On `2026-11-13` `UP-04` sees the full history, both get a notice that the period ended, the delegate's open page empties, and she no longer reads his threads (`PERMISSION_DENIED` by raw RPC).

### `UJ-04.S9` — Read Receipts & Reminder to Unread Households
1. **Action:** `UP-04` sends an announcement to the custom group *Waldgruppe* (Leo and Mael, so three households: Mirjam, Reto, Sandra). Only `UP-01` has opened it; `UP-04` clicks *Ungelesene erinnern* (screens: `AnnouncementEdit`, `AnnouncementDetail`, `Notifications`).
2. **Expected:** The counter reads `1 / 3 households read` live; the reminder reaches only Reto and Sandra; when Reto opens it the counter reads `2 / 3`.

### `UJ-04.S10` — Separated Parents Book Separate Slots
1. **Action:** With *Getrennte Termine für getrennte Eltern* on (the school's default, `SettingsSchool`), Reto books `17:00` and Sandra `17:30` for Mael with `UP-04`; then Reto cancels (screens: `Conferences`, `Notifications`).
2. **Expected:** Both bookings succeed and neither parent sees the other's booking details; `17:00` is free again for other families right after the cancellation, and `UP-04` gets a notice.

### `UJ-04.S11` — Web Push on One Device
1. **Action:** `UP-01` switches *Push auf diesem Gerät* on on her phone (screens: `Account`). While she is writing to the office there, a teacher writes to her about Leo, and she taps the push (screens: `Messages`). Later she is no longer signed in on the phone, and he writes again. She signs in, switches the push off, and he writes a third time. She switches it on once more, signs out, and he writes again.
2. **Expected:** The first message triggers one push with only *"Neue Nachricht"* and a deep link (payload decrypted in the test, no child's name, no word of the message); the phone shows it, and the email still arrives. After the tap the page stays with her half-written message and shows the notice with *Öffnen*, which leads to the thread; with no window of the portal open the tap opens one. The second push arrives although nobody is signed in, and the tap leads to the sign-in and after it to the thread; the switch is still on. The account explains that iPhone and iPad need the app on the home screen and how to sign in there. Her desktop, without the switch, gets no push. After switching off only the email comes, and so it is after signing out.

### `UJ-04.S12` — Class Phone List with Consent
1. **Action:** In her account `UP-01`, who has two numbers, chooses her mobile, reads what the list will show and who sees it, and then agrees for Leo; Sandra (`UP-02`) has not agreed; then `UP-01` opens *Telefonliste* of Leo's class (screens: `Account`, `PhoneList`).
2. **Expected:** The number stands on the card before she agrees. The consent is for Leo's class alone; Nora's stays off until she agrees for her. The list shows the guardians who agreed, with name, child and the shared number (Mirjam's mobile); Sandra is not on it; no address or email appears. When Mirjam withdraws her consent, her row disappears from every open list live. A class without a shared number shows *Noch niemand teilt eine Nummer.*

### `UJ-04.S40` — Quiet Hours and Attachments: the School's Defaults, a Teacher's Own Hours
1. **Action:** `UP-09` opens the card *Kommunikation* of the school settings, sets the teachers' quiet hours to `17:30–07:30` and the whole weekend and the attachments to PDF, JPEG and PNG up to 10 MB, and changes the German text of the automatic answer during an absence (screens: `SettingsSchool`). `UP-04` chooses *Eigene Zeit* `18:30–07:00` in his account (screens: `Account`). At `18:00` `UP-01` writes to him and tries to attach a 12 MB PDF (screens: `Messages`).
2. **Expected:** The message reaches `UP-04` at once, because his own hours count. The file is refused at the field, naming the allowed types and *10 MB*; the text of the message stays, and a PDF that is allowed goes with it and opens for him. Teachers without own hours get a notice of the school's new hours, `UP-04` none. Both changes are audited.

### `UJ-04.S41` — A Published Event Is Changed, Then Cancelled
1. **Action:** `UP-04` moves the start of the excursion of `UJ-04.S1` from `08:30` to `09:00` with a message, and the day before cancels it with a message (screens: `AnnouncementEdit`, `AnnouncementDetail`, `Notifications`).
2. **Expected:** Each registered family gets one notice per change, before → after, with who did it and the message; a family that is not registered gets none. The calendars show the new time, then no excursion. The announcement stays, marked *Der Anlass ist abgesagt.*, without a registration button.

### `UJ-04.S42` — Teacher Publishes Conference Slots and Cancels a Booked One
1. **Action:** `UP-04` publishes 6 slots of 30 minutes from `16:00` on `2026-10-07` for his class, in *Zimmer 3*. `UP-01` books `16:00`; later `UP-04` cancels this conference with a message and removes the slot (screens: `Conferences`, `Notifications`).
2. **Expected:** The guardians of the class who may book get one notice that they can book. The booking stands live on his list. After the cancellation `UP-01` gets the notice with the message, and her page says so and offers the free slots; `16:00` is gone; `UP-04` himself gets no notice.

### `UJ-04.S50` — The Office Keeps the Slots of a Teacher
1. **Action:** `UP-12` offers slots for `UP-04` (his class, `2026-10-07`, from `16:00`). `UP-01` books `16:00` for Leo; `UP-12` enters Reto, one of Mael's two parents, at `16:30`. On `2026-10-07` `UP-04` is ill, and `UP-12` cancels his whole day with one message (screens: `Conferences`, `Notifications`).
2. **Expected:** `UP-04` is told of the slots offered for him. The form for Mael ticks nobody in advance, because his parents have two households. The cancellation is one step: `UP-01`, Reto and `UP-04` get one notice each with the message, however many conferences of theirs it was; no slot of the day can be booked any more, and the slots of another day stay. `UP-01`'s page says that the day has no slots left; once she has booked one on the other day, it says no more about the cancellation.

### `UJ-04.S51` — A Guardian Moves Her Conference
1. **Action:** `UP-01` holds `16:00` for Leo with `UP-04` and moves it. While she looks, `16:30` is booked by another family; she takes `17:30` (screens: `Conferences`, `Notifications`).
2. **Expected:** The slot that went away is named, with the next free ones, and nothing of hers changed. The move is one step: `17:30` is hers before `16:00` is free, `UP-04` sees it live and gets one notice, old → new.

### `UJ-04.S52` — A Child Comes to the Group After the Event Was Sent
1. **Action:** `UP-04` sent the excursion to his coachees. `UP-09` gives Mael to another coach and Anna to `UP-04`; the next morning comes (screens: `AnnouncementDetail`).
2. **Expected:** Anna's mother gets the notice of the event and answers within the normal deadline. Sandra still reads it; her page says that Mael no longer belongs to the recipients, offers no answer, and nothing is to do. `UP-04`'s list has Anna and no longer Mael. A letter would reach nobody new.

### `UJ-04.S53` — A Teacher Who Is a Father: Two Views
1. **Action:** `UP-04` is also the father of Leo. He publishes the excursion of `UJ-04.S1`, looks at *Post* as a teacher, and switches to his view as a parent (screens: `Announcements`, `AnnouncementDetail`).
2. **Expected:** As a teacher he finds what he wrote with the registrations, without a card for his own child. As a parent he writes and manages nothing, finds the event under *Zu erledigen* with its deadline and registers Leo.

### `UJ-04.S54` — A Long List
1. **Action:** `UP-01` has 50 letters that are newer than the excursion she has not answered; she opens *Post*, then *Zu erledigen*, then *Mehr laden* (screens: `Announcements`).
2. **Expected:** The list shows 50 and offers *Mehr laden*, which brings the rest; *Zu erledigen* holds the excursion from the start, although it is not among the 50.

### `UJ-04.S55` — The Office: a Paper and the Public Photos
1. **Action:** `UP-01` gives Leo's photo consent for *Öffentlich* and takes it back. In *Post → Einwilligungen* `UP-12` ticks the entry off, then finds Mael, enters what his father Reto (`UP-02`) signed on paper for *Klasse*, first without a note, then with *Ordner 3* (screens: `Consents`).
2. **Expected:** Before she confirms, `UP-01` reads that the school takes down what it can and that print cannot be taken back. The office gets the entry live and a notice; ticked off, it names who did it. A paper needs a note, which only the office reads. Mael's parents are told, and his mother's page shows the consent, whose it is and who entered it.

### `UJ-04.S56` — A Child of Another Class Joins an Event with Photos
1. **Action:** `UP-04` sends an event to *Meine Coachees*, Leo and Mael of his class, with a photo of each. Leo's family agreed to photos for *Klasse*, Mael's also for *Schule*. Then Ben of the *Basisstufe* gets `UP-04` as his coach, and the next morning the event reaches his family (screens: `AnnouncementDetail`).
2. **Expected:** How far a photo goes is asked whenever it is shown: Leo's is hidden from everyone from then on, Mael's stays. `UP-04` reads that photo 1 is hidden because the event now also goes to a family of another class and a consent for that is missing, without a name. The families see one photo and no word about the other. When `UP-01` agrees for *Schule*, Leo's photo is back, live.

### `UJ-04.S60` — An Urgent Message to the *Hort*
1. **Action:** Wednesday `17:45`, `UP-01` chooses *Hort* as the recipient and writes that she comes later for Leo (screens: `Messages`).
2. **Expected:** The *Hort* can be chosen only while its duty runs; the form names who is on duty and until when. The message is marked *Dringend* and appears live in the duty inbox on `UP-07`'s care tablet, whatever her quiet hours and notification choice are. After the duty she no longer reads it, and `UP-01` reads that the duty is over and whom she can write to.

### `UJ-04.S61` — An Urgent Message to the Camp
1. **Action:** Wednesday evening `UP-01` writes an urgent message for Nora to the running *Klassenlager* (screens: `Messages`).
2. **Expected:** It bypasses the quiet hours of the teacher who leads the camp and appears live in the camp's duty inbox, marked *Dringend*.

### `UJ-04.S62` — A Letter to the Participants of an Offering
1. **Action:** Ruth Ammann teaches *Theater Mittelstufe* and is neither the class teacher nor the coach of its three children. She writes a letter, chooses *Meine Angebote* and publishes it (screens: `AnnouncementEdit`, `AnnouncementDetail`).
2. **Expected:** The form ticks her only offering and counts `3 Kinder · 2 Haushalte`. The family of a participant reads the letter live, with the name of the offering; a family of the same class whose child does not take part has nothing. An event would also reach a child who joins the offering later.

### `UJ-04.S63` — Bus, Care and Absences in the Child's Calendar
1. **Action:** Leo rides the morning bus, has the *Hort* on Tuesday afternoon and is reported sick with fever for Wednesday. `UP-01` opens his calendar (screens: `ChildCalendar`) and fetches her iCal link.
2. **Expected:** The bus with its time and stop, the *Hort* with its times, and *Abgemeldet* on Wednesday, in the calendar and as `Leo: Abgemeldet` in the feed, never the fever or another reason; on that day neither bus nor *Hort*. A guardian whom a pickup restriction names sees no bus and no *Hort*, in neither of the two (`REQ-CUST-SAFE-012`).

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-04.E1` | Two parents book the last `16:00` slot in the same millisecond (screens: `Conferences`). | One wins; the other gets `ALREADY_EXISTS` and reads *"16:00 wurde eben von jemand anderem gebucht"* with the next free slots; both UIs update live. |
| `UJ-04.E2` | Inspect the stored iCal token and the access log after a fetch. | Only the hash is stored; the log shows `/ical/v1/[REDACTED].ics`. |
| `UJ-04.E3` | The class teacher of the *Basisstufe* sends a consent form (screens: `AnnouncementEdit`). Anna consents for Lina; the info-only father Daniel (`UP-14`) opens it and answers it via raw RPC (screens: `AnnouncementDetail`, `Consents`). | `PERMISSION_DENIED`; he reads the form and what holds for Lina without any control, with the sentence why, and not who decided; only Anna's answer counts. Then the teacher takes the form back: it needs no answer any more, live. |
| `UJ-04.E60` | Sandra (`UP-02`) writes to `UP-04` about Mael and to the office. She begins an answer in one thread and opens the other. Reto and a teacher who does not teach Mael ask for the thread by raw RPC. Then `UP-09` leaves her the information alone, while the thread is open. Anna's mother wrote to Anna's coach Ruth Ammann, with `UP-04`, the class teacher, reading along; `UP-09` gives Anna another coach (screens: `Messages`). | What she typed stays in its thread and never stands in the other. Reto and the teacher get `PERMISSION_DENIED`. Her open page says at once that there is no such conversation for her, and her list is empty; `UP-04` still reads the thread, with the note that she can no longer read here, and cannot answer. Anna's mother reads live that Ruth Ammann does not read here any more and that `UP-04` does, her list names him, and Ruth Ammann gets `PERMISSION_DENIED`. |
| `UJ-04.E4` | A 25 MB `.exe` renamed to `.pdf` is uploaded to a thread. | Rejected before storage (magic bytes, allow-list, size). |
| `UJ-04.E5` | Messages held over the DST weekends (`2026-10-25`, `2027-03-28`). | Delivered once at `07:30` local on Monday. |
| `UJ-04.E6` | A push endpoint returns `410 Gone`, another one `503`, a third one `403`, and a fourth one never answers. | The first subscription is deleted without a retry. The busy and the silent service are left alone for some minutes, or as long as they ask, and get their pushes when they answer again. The third one ends, and the switch says why. The other devices still get pushes, and a sign-in link sent meanwhile arrives as always. |
| `UJ-04.E7` | The *Elternrat* messages all Grade 3 parents (`REQ-CUST-COMM-016`). | `PENDING_APPROVAL` until `UP-09` approves, then a one-way announcement; replies go 1:1 to the sender; no addresses exposed. |
| `UJ-04.E8` | Sandra registers Mael for the excursion of `UJ-04.S1` on `2026-10-03`, one day after the deadline (screens: `AnnouncementDetail`, `Requests`, `Notifications`). | Warning *"deadline passed"*; the registration goes to `UP-04` (the event's author) as a request; he accepts it with a reason (badge, audit row) and Mael is on the list, or declines with a reason. The request shows the answers that hold and those asked for. Sandra and Reto are told the decision with its reason; had Reto asked for something else, he would have a request and a decision of his own. |
| `UJ-04.E9` | `UP-09` switches *Getrennte Termine für getrennte Eltern* off, the default for new slots; Sandra books a second slot for Mael while Reto holds `17:00` (screens: `SettingsSchool`, `Conferences`). | Warning *"Mael already has a conference (17:00)"*; she is offered to join that slot, or to ask `UP-04`, who may enter her in a slot of her own; joining shows both parents on `UP-04`'s list, tells `UP-04` and Reto, and no second slot is taken. |
| `UJ-04.E50` | One day after the deadline Sandra asks to register Mael with boots, Reto without (screens: `AnnouncementDetail`, `Requests`). | Reto reads *Weitere Anfrage* and sends his own. `UP-04` finds two requests, each with its message and its answers before → after; he accepts Reto's. Reto gets the decision; Sandra's request stays open, says that Mael is registered until then, and she is not told Reto's answer as if it were hers. |
| `UJ-04.E51` | `UP-09` writes to Leo and Chloé; Chloé's mother was never invited (screens: `AnnouncementDetail`). | Her household is listed *ohne Zugang*; the counter is `0 / 1`, the reminder names and reaches `UP-01` alone, and no email goes to the mother. |
| `UJ-04.E52` | One day after the deadline Sandra asked to register Mael. `UP-09` makes her an information-only guardian, and the next morning comes (screens: `AnnouncementDetail`, `Announcements`). | Her request is gone from `UP-04`'s list. She gets one notice that it is closed, with the reason; her page follows without a reload and offers no answer. Her list says that only she sees what she has read. |
| `UJ-04.E53` | `UP-01` shares her mobile with Leo's class; then `UP-12` enters another mobile for her. She agrees again, and `UP-09` switches the phone lists off and on again. Sandra (`UP-02`) has no number (screens: `Account`, `PhoneList`, `SettingsSchool`). | Each time her consent has ended for good: with the new number nobody sees one of hers until she agrees to it, and after the switch she is asked again. While the lists are off, an open list reads *Die Schule bietet keine Telefonliste an.*, and the account shows no card. Sandra's card says that the office enters her number. |
| `UJ-04.E54` | Sandra (`UP-02`) gives Mael's photo consent for *Klasse*; Reto, who may consent too, says no; later he changes it (screens: `Consents`). | One no is enough: Sandra's page shows *Nicht eingewilligt* live, who decided what and when, and that no holds until Reto changes it; she gets a notice. With his yes the consent holds. |
| `UJ-04.E55` | `UP-01` agrees to a consent form for Leo, then `UP-04` changes its question. `UP-01` gives the photo consent for *Klasse*, then `UP-09` gives that audience another name (screens: `AnnouncementEdit`, `AnnouncementDetail`, `SettingsSchool`, `Consents`). | A consent holds for the text she read. Before saving, the author reads that answers for 1 child end, and the school admin that consents for 1 child end. Afterwards nothing holds any more: `UP-01`'s open pages say that her answer was for the old version and ask again, she gets a notice, and an answer to the old version is `ABORTED` `stale`. |
| `UJ-04.E10` | `UP-01` revokes Leo's photo consent after photos tagging him were published (screens: `Consents`, `AnnouncementDetail`). | A warning names the effect for *Klasse* first (each audience has its own true words). Leo's photos are hidden from everyone within one minute (`clock.Clock`), also at their direct address; the other photos of the set stay. She gets a confirmation; the author reads which photo is hidden since when because a consent was revoked, without a name. The author cannot unmark a child on it, only take the photo out. |
| `UJ-04.E11` | Teacher `UP-04`, a guardian of another class and Sandra (`UP-02`), once she has the information alone, request the phone list of Leo's class by ID. She shared her number before, and `UP-01` has the list open (screens: `PhoneList`). | `PERMISSION_DENIED` for all three: only guardians of a child in the class who are not info-only see it; the class teacher uses the office's contact data. Sandra's consent ends with her right: her row leaves the open list at once, she cannot share a number either, and the page of the list says *Für dich gibt es keine Telefonliste.* |
| `UJ-04.E40` | All 8 places of *Spring Cleaning* are taken. Reto (`UP-02`) wants to help too (screens: `Volunteers`, `Requests`). | Warning *"Alle 8 Plätze sind besetzt"*; his sign-up goes to `UP-09` as a request. She accepts it with a reason (9 of 8, *Ausnahme*, audit row) or declines with one, and Reto is told; she may also enter a household over the places herself, with a reason. The hours of other households stay closed to him (`PERMISSION_DENIED`). |
