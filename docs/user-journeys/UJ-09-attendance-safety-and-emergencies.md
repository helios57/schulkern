# User Journey `UJ-09`: Roll Call, Missing-Child Alert, Leave Requests & Emergencies

- **Actors:** `UP-04` (Teacher Lukas), `UP-11` (Substitute Sarah), `UP-12` (Secretary Andrea), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-14` (Anna & Daniel Graf), `UP-07` (Care Claudia), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-ACAD-015`, `REQ-CUST-OPS-007`, `REQ-CUST-OPS-016`, `REQ-CUST-COMM-011`, `REQ-CUST-GOV-003`, `REQ-CUST-GOV-010`, `REQ-CUST-ADM-009`, `REQ-CUST-SAFE-001`–`REQ-CUST-SAFE-012`, `REQ-TECH-SYS-007`, `REQ-TECH-RPC-010`, `REQ-TECH-DB-004`, `REQ-TECH-SEC-009`, `REQ-TECH-SEC-013`, `REQ-TECH-QA-004`, `REQ-TECH-QA-010`, `REQ-CUST-OPS-001`, `REQ-CUST-OPS-011`, `REQ-CUST-COMM-005`, `REQ-TECH-SEC-007`
- **Features:** `safety`: S1, S2, S5, S6, S8–S11, S31, S32, S41, S42, S47, S50, S45, S46, S52, S54, S55, E1, E3–E5, E7, E9, E30, E41–E43, E45–E49, E51–E55. `safety` + `care`: S49, S51. `absences` (proxy absences, leave requests): S3, S4, E2, E8, E10. `safety` + `absences`: S30, E56. `safety` + `health`: S7, S12, S33, S43, S48, S53, E6, E44, E50; with `care`: S44. Cascades reach `meals`, `bus`, `care` when on.
- **Preconditions:**
  1. `UP-04`'s class *3./4. Klasse*: 9 students, Nina Schär reported absent for Wednesday morning, 8 expected; Leo's absence unreported. Deadlines `08:30` and `13:45`; guardian window 15 min; take-over time 5 min; duty number `044 000 33 99`.
  2. Lina Graf: active KESB pickup restriction for Daniel (recorded in S32, there not yet active). Leo has 1 approved leave day this year.
- **Phone (390 px):** S1–S7, S9–S12, S30, S32, S33, S41–S44, S45–S47, S49–S51, S54 and S55 also run in the phone project (boards `RollCall`, `MissingCase`, `PickupAnnounce`, `Absences`, `LeaveRequest`, `LeaveQueue`, `Broadcast`, `BroadcastStatus`, `Evacuation`, `IncidentReport`, `Excursion`, `AttendanceOverview`, `PickupRestrictions`, `Medication`).
- **Push:** the urgent alerts go to the portal, by email and as Web Push from `UJ-03.S46` on, which is built before the roll call; other notices get push with `UJ-04.S11`.

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-09.S1` — Roll Call & Missing-Child Alert with Escalation
1. **Action:** `08:10`, `UP-04` opens roll call (reported absences prefilled), marks Leo *Fehlt* with one tap and submits (screens: `RollCall`, `MissingCase`, `Home`).
2. **Expected:** Live, each custodial guardian gets an unmutable alert. The portal shows *"Leo ist heute nicht in der Schule angekommen. Bitte bestätigen."*; push and email say only *"Wichtige Mitteilung der Schule – bitte sofort öffnen"* with a deep link (no name, no detail).
3. **Action:** No answer by `08:25` (`clock.Clock`).
4. **Expected:** `UP-12` and every school admin get an escalation task with emergency contacts. `UP-12` takes it (*Ich übernehme*, live for the others), notes *Nicht erreicht* for Mirjam at `08:27`, reaches the grandmother (*"ill, forgot to report"*) and closes the case with that outcome (screens: `MissingCase`, `Dashboard`); `UP-01` is told that the alert is over; timeline: alert → escalation → taken → each call with its result → outcome. The absence itself is `UJ-09.S30`.

### `UJ-09.S2` — Pre-Announced Early Pickup
1. **Action:** `UP-01` announces Leo's `11:00` pickup by *Ruth Keller*; at `11:02` `UP-04` records it (screens: `PickupAnnounce`, `RollCall`).
2. **Expected:** At `11:00` roll call shows the pickup; Ruth is on the pickup list; Leo is `LEFT_EARLY (11:02, Ruth Keller)`; his return ride (and any *Hort* booking) for that day is cancelled. `UP-01` sees *Abgeholt 11:02 (Ruth Keller)* live.

### `UJ-09.S3` — Proxy Absence by Phone
1. **Action:** `07:40`, Reto calls; `UP-12` records Mael absent (full day, illness), caller *"Reto Wyss, father"* (screens: `Absences`).
2. **Expected:** The `UJ-03.S1` cascade runs. Reto and Sandra get *"Absenz vom Sekretariat in Ihrem Namen erfasst"* without the category; the record names `UP-12` and the caller.

### `UJ-09.S4` — Leave Requests Decided Individually
1. **Action:** `UP-01` requests a day off for Leo (`2027-03-12`), later 3 days for a family trip (`2027-04-21`–`23`) (screens: `LeaveRequest`, `LeaveQueue`).
2. **Expected:** Both stay `PENDING` and appear in `UP-09`'s queue with Leo's leave so far (`1 day`). `UP-09` approves the first (cascades as an absence) and 1 trip day, rejecting the rest with a reason; without a reason the form refuses (*Bitte eine Begründung angeben.*). `UP-01` sees each decision live (*Bewilligt*, *Teilweise bewilligt*); summary `3 Tage`.

### `UJ-09.S5` — Storm Closure Broadcast with Acknowledgement Tracking
1. **Action:** `06:30`, `UP-09` sends the template *"Schule geschlossen – Sturmwarnung"* school-wide in three screens: what, to whom, check in the four languages and send (screens: `Broadcast`, `BroadcastStatus`, `Home`, `CallListPdf`).
2. **Expected:** Each guardian gets it in their language (`de-CH` for `UP-01`, `fr-CH` for Hélène Favre) despite digest or mute, with a banner until acknowledged (*Gelesen, quittieren*). A household counts once, whoever of it acknowledges. A household whose email the mail server has not taken yet reads *E-Mail verzögert* with its phone number until it is delivered or acknowledged. The counter reaches all but 2 of the households of the fixture (`53 / 55` on the board); `UP-12` prints the 2 missing as an A4 call list.

### `UJ-09.S6` — Evacuation Drill with Offline Headcount
1. **Action:** Wednesday `10:05`, `UP-09` starts a drill (*Übung starten*; an emergency is S42); `UP-04` (his class), `UP-11` (substitute of the class *5./6. Klasse*) and `UP-07` (morning care) open their headcount lists; `UP-04` is offline for 2 min (screens: `Evacuation`).
2. **Expected:** Every list and the running page are headed *Übung*. Each list holds exactly the children who are expected on site at `10:05` under that person; Nina Schär, reported absent, is on none. `UP-09` sees live how many are missing, their names per group and which list is offline. Offline marks sync once on reconnect; `100 % accounted` at `10:11`. `UP-09` ends the drill: logged with duration; the cached list is unreadable afterwards.

### `UJ-09.S7` — Accident Report
1. **Action:** Leo falls at break; `UP-04` files an accident report (time, place, what happened, cooling pack, witness, no doctor) (screens: `IncidentReport`, `IncidentPdf`).
2. **Expected:** `UP-01` is notified live without a detail, reads the report and can download the PDF for the insurance. The entry is health tier: encrypted, visible only to involved staff, `UP-09` and guardians, each access via `audit.append`.

### `UJ-09.S8` — Pickup Restriction Enforcement
1. **Action:** Daniel Graf comes to *Hort* for Lina; `UP-07` opens her card and calls the school admins; `UP-09` declines (screens: `CareRoster`, `PickupRelease`, `PickupRestrictions`).
2. **Expected:** `UP-07` sees the red banner *"Abholung durch Vater nicht berechtigt (KESB-Entscheid)"* with the document reference; release blocked (court order, `FAILED_PRECONDITION`), and Lina stays also when nobody answers; the card names Anna's number and the police (117) in case he does not leave. `UP-09` sees who is there, calls Anna and taps *Nicht mitgeben*; no exception for the day is offered, only the link to *Abholverbote* for a new decision of the authority *(Go: an authorization for him is refused, `FAILED_PRECONDITION`)*; `UP-07` sees it live. Daniel's portal names the restriction nowhere; where Lina is (bus, care, pickup) it says that the school gives this information by phone.

### `UJ-09.S9` — Excursion Mode with Offline Participant List
1. **Action:** `UP-04` starts excursion mode for *Herbstwald-Ausflug* (`09:00–15:00`) with 8 of the 9 students (Nina is reported absent), confirms with his second factor and loses network (screens: `Excursion`).
2. **Expected:** Participant list, consented emergency cards and guardian phones readable offline; every opened child starts with 144, then the card, then the contacts (a child without a card shows 144, the phones and *Es sind keine Gesundheitsangaben da*, which does not say why); the access log holds one entry per loaded card; departure and return headcounts sync later. On Miriam Hofer's excursion with Lina the red note of the pickup restriction stands above the list, with *Schulleitung rufen*, Anna's number and 117. At `15:00` nothing is wiped. *Ausflug beenden* works only with every child counted or handed over; then the cache is unreadable *(Go: at midnight in any case, when nobody ended it)*.

### `UJ-09.S10` — Attendance Overview & Frequent-Absence Flag
1. **Action:** Class teacher `UP-04` opens the attendance overview of his class for the school year so far; one pupil (Tobias Suter) has 6 late arrivals in the last 4 weeks (threshold 5) (screens: `AttendanceOverview`).
2. **Expected:** Per student: reported, unreported, late, leave. That pupil is flagged for a supportive talk. No reasons shown; the yearly export is anonymised. In a class without a class teacher each coach of its children sees the overview of her own coachees *(Go)*.

### `UJ-09.S11` — A Late Arrival Closes the Open Case
1. **Action:** Samuel Rüegg, marked *Fehlt* at `08:10`, arrives at `08:35`, after the guardian window was set to 30 min; `UP-04` marks `LATE (08:35)` (screens: `RollCall`, `MissingCase`, `Home`).
2. **Expected:** The open missing-child case closes with the outcome *verspätet angekommen*; the guardians' alert banner disappears live; no escalation task is created.

### `UJ-09.S12` — Medication Administration
1. **Action:** With consent and a medication plan (antihistamine `15:45`), `UP-07`, signed in personally on the care tablet (a paired device records no dose), records Leo's dose at `15:45`. Another day the dose is not recorded by `16:15` (`clock.Clock`) (screens: `Medication`).
2. **Expected:** The administration log shows drug, dose, time and `UP-07`; health tier (encrypted, each access via `audit.append`); `UP-01` sees it. The unrecorded dose reminds `UP-07` after 30 min and is then clarified (S43, S53); after 5 more minutes others are told (S48); the notice and the email name neither the child nor the drug.

### `UJ-09.S30` — A Closed Case Becomes an Absence
1. **Action:** On the case that `UJ-09.S1` closed as *krank, vergessen zu melden*, `UP-12` taps *Absenz erfassen* and saves (screens: `MissingCase`, `Absences`).
2. **Expected:** The form opens with Leo, today, *Krankheit* and the caller of the case (Ruth Keller, grandmother) filled in; saving runs the cascade of `UJ-03.S1` and tells `UP-01`. The roll-call entry stays *not reported* in the overview of S10, because nobody had reported it.

### `UJ-09.S31` — Settings of the Roll Call
1. **Action:** Under *Einstellungen → Tagesbetrieb und Sicherheit* `UP-09` enters `8.30h` as the deadline of the morning and 45 min as the guardian window, corrects them to `08:45` and 20 min, sets the afternoon to `14:00`, switches *Alarm auch an Info-Eltern* on and the late threshold to 4 in 4 weeks (screens: `SettingsDaily`).
2. **Expected:** *Bitte eine Uhrzeit wie 08:30 angeben.* and *Bitte 5 bis 30 Minuten angeben.*, nothing saved; then saved with an audit row, nobody told. From then on the task *Präsenzkontrolle fehlt* appears at `08:45` and `14:00`, a case escalates after 20 min, and an info-only guardian without a pickup restriction gets the alert too (E42).

### `UJ-09.S32` — Recording a Pickup Restriction
1. **Action:** `UP-09` records that Daniel Graf may not pick up Lina: document *KESB 2026-114*, valid `2026-09-18`–`2027-07-31`; the class teacher Miriam Hofer opens the roll call of the class *Basisstufe* (screens: `PickupRestrictions`, `RollCall`, `CareRoster`).
2. **Expected:** The restriction is *Aktiv* with who recorded it, with an audit row. The red note shows live on the roll call and on the care card, and on an excursion with Lina (S9); on the roll call it has *Schulleitung rufen*, Anna's number and 117, for every teacher who opens the list, also a substitute. The form says that Daniel is not told; he gets no notice and no event. After `UP-09` ends it, the note disappears. *(Go)* A teacher and the secretary recording one: `PERMISSION_DENIED`; Daniel reading it: `NOT_FOUND`.

### `UJ-09.S33` — Medication Plan by the Guardian
1. **Action:** `UP-01` opens *Medikamente* for Leo without the health consent, grants it, and enters the plan: *Cetirizin*, `5 ml`, `15:45`, the signed authorisation as a PDF (screens: `Medication`).
2. **Expected:** Without the consent *Für Leo fehlt die Einwilligung für Gesundheitsdaten.* with the link to it, and no plan (`FAILED_PRECONDITION`); then the plan is *Aktiv* and `UP-07`, who is told without the drug, sees the dose as due at `15:45`. Health tier like S12.

### `UJ-09.S41` — Nobody Is Reached: Police & School Admin
1. **Action:** In the case of S1 `UP-12` calls Mirjam (`08:27`) and Ruth (`08:29`), taps *Nicht erreicht* for both, then *Niemand erreicht: Polizei*, calls 117 and taps *Polizei informiert, 08:33*. At `08:50` the police finds Leo (screens: `MissingCase`, `Dashboard`).
2. **Expected:** Each try is stored with person, time and result. The page leads to 117 with what to say (name, date of birth, class, what happened, where, when and by whom he was last seen, address, who was called) and to search the building and the bus; every school admin is told live and by a notice that names no detail. After *Polizei informiert* the case stays open, `UP-01`'s alert reads *Die Polizei sucht Leo* with *Leo ist bei mir* and both numbers. `UP-12` closes with *Von der Polizei gefunden*; `UP-01` and the school admins are told that the alert is over.

### `UJ-09.S42` — A Real Evacuation, Started by a Teacher, Ended with a Child Missing
1. **Action:** Thursday `13:40`, `UP-09` is out of the house. `UP-04` taps *Präsenz → Evakuation → Ernstfall starten*. Petra Lang's phone is dead; Ruth Ammann counts her group *OS 7/8* with *Selbst zählen*. Julia Widmer is not found; `UP-04` taps *Beenden, 1 Kind fehlt*, enters *Einsatzleitung Feuerwehr* and confirms (screens: `Evacuation`, `MissingCase`).
2. **Expected:** Everyone who supervises children gets the list at once, headed *Ernstfall*, `UP-09` a notice; the page offers 118 and 144. Ruth's marks count live, with her name. Before the end the page names Julia, her group and who was told; her guardians are told at once by portal, email and push, without her name outside the portal; the log holds *50 von 51*, the duration, who ended it, and Julia as missing. Her missing-child case is open at once, without a guardian window, with her emergency contacts, for the office, every school admin and `UP-04` (E48). When Petra's phone comes back, its marks add nothing twice and reopen nothing.

### `UJ-09.S43` — An Overdue Dose Is Clarified First
1. **Action:** Thursday `16:15`, Leo's dose of `15:45` is not recorded. `UP-07` answers *Hat Leo die Dosis schon bekommen?* with *Ja* and enters `15:50` (screens: `Medication`).
2. **Expected:** The page never offers to give the dose before the question. *Ja* stores the real time and who gave it, not the time of the entry, and `UP-01` sees it live. Health tier like S12.

### `UJ-09.S44` — The Emergency Medicine Is Given
1. **Action:** `16:03`, Leo reacts to a snack in the *Hort*. `UP-07` taps *Notfall* (`UJ-06.S30`), calls 144, gives the EpiPen and, signed in, records it at `16:05` under *Notfallmedikament* (screens: `CareRoster`, `Medication`).
2. **Expected:** The page puts 144 before the record. The log shows the medicine, the time and `UP-07`. `UP-01` and every school admin are told at once to open the portal and call the school; notice and email name neither the medicine nor the reason. Health tier like S12.

### `UJ-09.S47` — Taken, but Nothing Happens
1. **Action:** In S1 `UP-12` takes the case at `08:26` and is called away. At `08:31` `UP-09` opens it and takes it over (screens: `MissingCase`, `Dashboard`).
2. **Expected:** At `08:31` the case is open for all again, live and by a notice: *seither kein Eintrag*. `UP-09` reads who had it and calls; `UP-12` sees that she has it. An entry (a call, *Nicht erreicht*, a note) starts the 5 minutes anew. Without waiting, too, anybody entitled can take a case over from another. *(Go)* The same holds for a pickup request, a bus case, a child not collected and a dose.

### `UJ-09.S48` — A Reminder Nobody Answers
1. **Action:** `16:15` Leo's dose of `15:45` is not recorded and `UP-07` is reminded; `16:20` still no entry (screens: `Dashboard`, `Medication`).
2. **Expected:** Every school admin reads *Hort: eine Gabe ist nicht geklärt* with the number of the *Hort*, and Mirjam gets a notice to call it; neither names the medicine nor, outside the portal, the child. The page of `UP-07` said so beforehand. An entry of S43, S53 or E50 ends it for all, live.

### `UJ-09.S49` — *Ein Kind fehlt* in Care, Alone at `17:10`
1. **Action:** `UP-07` is alone with six children; Lea Pfister is gone. On the paired tablet she taps *Ein Kind fehlt*, chooses Lea and reports; nobody takes the case (screens: `CareRoster`, `MissingCase`).
2. **Expected:** The office, every school admin and Lea's mother are told at once, without the guardian window. The tablet shows her mother's number, the duty number and 117 from the first second and not to leave the others alone; each try is stored with *Horttablet*. *Lea ist wieder da* closes the case and tells everyone. Children who were booked and never came to care are on the same list.

### `UJ-09.S50` — A Child Is Gone After the Roll Call
1. **Action:** `10:20`, after the break Lea is not back; `UP-04` opens the submitted roll call, taps *Ein Kind fehlt seither* and chooses her (screens: `RollCall`, `MissingCase`).
2. **Expected:** The same as S49 for his class: a case at once, with *seit 10:20 nicht mehr in der Klasse* and *zuletzt gesehen 10:00, Pausenplatz* on the case, in her mother's alert and in the words for the police; the roll call of `08:10` keeps *da*. He may call from the first second, and the office sees his calls.

### `UJ-09.S51` — Evacuation from the Care Tablet, a Child Missing After a Drill
1. **Action:** `17:10`, `UP-07` taps *Evakuation* on the paired tablet and starts a drill. After it Samuel is not there; she ends it with him missing (screens: `CareRoster`, `Evacuation`, `MissingCase`).
2. **Expected:** The start page puts 118 first. The tablet starts it as *Horttablet*, and its list holds the children in care. Ending names Samuel, says that a missing child is searched after a drill too, tells his parents at once, and opens his case at once with the contacts for her, the office and every school admin.

### `UJ-09.S52` — The Office Calls Before the Window Ends
1. **Action:** `08:12`, two minutes after the alert, `UP-12` opens Leo's case and calls Mirjam (screens: `MissingCase`).
2. **Expected:** The page shows the contacts at once and says that she may call now and when the case becomes urgent. Her call is stored; Mirjam's answer on the phone closes the case like in S1, and nothing escalates at `08:25`.

### `UJ-09.S53` — An Overdue Dose Nobody Knows About
1. **Action:** Another day `UP-07` answers *Ich weiss es nicht*, calls Mirjam, who says to give it, and records `16:22` (screens: `Medication`).
2. **Expected:** *Nein* and *Ich weiss es nicht* say *Noch nichts geben: Familie anrufen* with the numbers of the guardians with `custody`, 144 and Tox Info 145. The entry holds the real time and that the family agreed. `UP-01` sees it live and gets a notice, without the drug, that a dose was late.

### `UJ-09.S54` — Found: the Police Is Called Off
1. **Action:** In S41, before the police finds him, Ruth brings Leo at `08:50`; `UP-12` taps *Kind gefunden* (screens: `MissingCase`).
2. **Expected:** Before the outcome the page asks to call 117 and say that he is there; the case closes with *Polizei weiss es, 08:52*, *(Go)* also when `UP-04` marks him `LATE`, when Mirjam answers *Leo ist bei mir* or *ist wieder da* is tapped on another screen (until then it stays open, `FAILED_PRECONDITION`), not when the police found him, and the timeline holds it. Mirjam and the school admins are told that the alert is over; her alert no longer says that the police is searching.

### `UJ-09.S55` — The Excursion Comes Back Later
1. **Action:** At `14:40` the train of the excursion of S9 is cancelled; `UP-04` taps *Wir kommen später*, enters `15:45` and reports. Rafael's mother collects him on the way (*Abgeholt, von Heidi Oberli*). At `15:50` he counts the others and ends the excursion (screens: `Excursion`, `Notifications`).
2. **Expected:** The office, every school admin and the guardians of the eight participants are told at once: *Herbstwald-Ausflug: zurück um 15:45 statt 15:00*, without a child's name. After `15:00` list, cards and numbers stay readable, also without a network; past the time without a new one the page asks for it. *Ausflug beenden* counts Rafael as handed over, then everything is wiped. *(Go)* A guardian whom a pickup restriction names is not told; without a network the page says that nobody knows the new time and to call the duty number.

### `UJ-09.S45` — The Parents Call: the Child Did Not Get Home
1. **Action:** `16:40` Reto calls the duty number: Mael is not at home. `UP-09` opens *Vermisst → Fall eröffnen*, chooses Mael and the caller, reads where he was last seen, and opens the case. Another day Daniel Graf asks by phone where Lina is, and `UP-09` chooses Lina (screens: `MissingCase`, `Dashboard`).
2. **Expected:** Before the case exists the form says *Zuletzt gesehen: 16:10, Hofmatt Abzweigung, aus dem Bus gestiegen (Beat Zimmermann)* with his number, and the marks before it. The case has no guardian window; Sandra, the office and every school admin are told at once (*nicht zu Hause angekommen*), and it goes on like S41. A caller who is no guardian opens the same case and is named in it; the page says to tell her nothing about the child. For Lina *Abholverbot: keine Auskunft* with Daniel's name stands above *Zuletzt gesehen* as soon as she is chosen, whoever calls, and that Anna is to be called; Daniel gets no alert and no answer.

### `UJ-09.S46` — A Young Child Is Not Collected at Noon
1. **Action:** `11:45` school ends; at `11:55` nobody has come for Lia Bachmann of the *Basisstufe*. Miriam Hofer taps *Nicht abgeholt* on the roll call and chooses her (screens: `RollCall`, `Dashboard`).
2. **Expected:** The page says to stay with her and shows the contacts in order, the duty number and 117; each *Nicht erreicht* is stored. After 5 minutes without somebody reached every school admin is told. She ends it with *Abgeholt* and by whom, or *Dem Hort übergeben*, which puts Lia on the roster of the *Hort* live and tells her mother where she is. Without a network the page says that the report has not gone out, with the duty number and 117. *(Go)* Whom a pickup restriction names is refused here too.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-09.E1` | A roll call is not submitted by `08:30`, the one of the afternoon not by `13:45` (screens: `RollCall`, `MissingCase`, `Dashboard`). | Task *Präsenzkontrolle fehlt* to `UP-12` and the teacher, live on both screens, and after 5 minutes without an entry to every school admin; no parent alerts until recorded. When Lukas Meier does not answer his phone, `UP-12` asks in the class and takes the roll call herself (*Präsenz selbst erfassen*). |
| `UJ-09.E2` | Info-only Daniel reports Lina absent or requests leave. | `PERMISSION_DENIED`. Missing-child alerts for info-only parents only if enabled (default off). |
| `UJ-09.E3` | A guardian answers *Leo ist bei mir* during escalation (screens: `MissingCase`). | Case closes with that outcome; `UP-12` reads *Nicht mehr anrufen* live; the guardian is offered to report the absence. |
| `UJ-09.E4` | Emergency broadcast while SMTP is down (a Go test; the state is on `BroadcastStatus`). | Portal and push at once; email retries; *E-Mail verzögert* per household; acknowledgements still count. |
| `UJ-09.E5` | Two staff mark the same child at once, one offline (screens: `RollCall`). | Offline the list says so and keeps working. Both marks kept; count +1; no conflict. |
| `UJ-09.E6` | `UP-11` opens an accident report from last week's substitution class. | `PERMISSION_DENIED` (substitution ended). |
| `UJ-09.E7` | First school day after spring DST (Tuesday `2027-03-30`: the clocks change on Easter Sunday `2027-03-28`, and Easter Monday is a holiday). | Deadline fires at `08:30` local. |
| `UJ-09.E8` | `UP-01` requests 3 *Schnupperlehre* days for Nora (`REQ-CUST-ACAD-015`) (screens: `LeaveRequest`, `LeaveQueue`, `TransitionPdf`). | Leave type `SCHNUPPERLEHRE`, listed separately; transition document (attendance confirmation + report extract) downloadable. |
| `UJ-09.E9` | `UP-01` announces an early pickup by a neighbour who is not on Leo's pickup list (screens: `PickupAnnounce`, `RollCall`, `PickupRelease`). | Warning for `UP-01` when announcing and a red note for `UP-04` at pickup; release only after `UP-01` adds the person to the list or `UP-09` records an emergency authorization. |
| `UJ-09.E10` | `UP-04` records a proxy absence for Lina (Kindergarten, not his class) via raw RPC. | `PERMISSION_DENIED`; proxy absences are recorded by the office. |
| `UJ-09.E30` | Asked by the alert of S1, `UP-01` answers *Ich weiss nicht, wo Leo ist* at `08:14` (screens: `MissingCase`, `Dashboard`). | The case escalates at once, without waiting for `08:25`: `UP-12` reads *Bitte sofort anrufen* with the emergency contacts; `UP-01` sees that the school is searching, with the numbers of the school and the police. |
| `UJ-09.E41` | Afternoon roll call, the secretary's office is closed: Leo's case escalates at `13:55`, and nobody in the office takes it (screens: `RollCall`, `MissingCase`). | At `14:00` `UP-04`, who submitted the roll call, reads *Im Büro übernimmt niemand* with the emergency contacts and the duty number, opens the case and calls; his calls are stored like the office's. When `UP-09` signs in she takes the case over from him, with every entry so far. |
| `UJ-09.E42` | The alert to info-only guardians is on. Tobias Suter is missing; his father Rolf (info-only for this step) answers *Tobias ist bei mir* (screens: `MissingCase`). | The case stays open: the office reads the answer as a hint and whom to ask (Anita Suter, `custody`), and the escalation runs as set. |
| `UJ-09.E43` | During the drill of S6 smoke is seen: `UP-04` taps *Es ist ein Ernstfall*, and `UP-11` taps *Ernstfall starten* at the same moment (screens: `Evacuation`). | One evacuation: the marks stay, every list is headed *Ernstfall* live, `UP-11`'s start joins it, and the log holds both starts. *(Go)* A drill started while an emergency runs opens nothing and shows the running one. |
| `UJ-09.E44` | Claudia Schmid records Leo's dose at `15:45`; Ruth Ammann, who holds the care role for this step and has the page still open, records it at `15:46` (screens: `Medication`). | The second record is refused (`ALREADY_EXISTS`): *Schon erfasst: 15:45, Claudia Schmid*, please do not give it again. One entry in the log. Without a network the page says *Kein Netz: nichts ist gespeichert*, to write the dose on the printed card and to give nothing while it is unclear. |
| `UJ-09.E45` | `UP-04` marks Alina Tanner *Fehlt* and submits without a network (screens: `RollCall`). | The page says in red *Der Alarm ist nicht hinausgegangen* and shows the duty number to call. Back online the mark is sent once, and the guardian window starts then. |
| `UJ-09.E46` | On the way back of the excursion of S9 Lea Pfister is not there; `UP-04` taps *Ein Kind fehlt* (*Ausflug beenden* with an uncounted child asks the same) (screens: `Excursion`, `MissingCase`, `Dashboard`). | He chooses Lea and taps *Schule alarmieren*: a missing-child case for the office and every school admin, without the guardian window; her guardians are told; the page shows 117, the duty number and her mother's number. Without a network it says *Der Alarm ist nicht hinausgegangen*, with 117 first. The excursion stays open and its lists readable after `15:00` until Lea is found, at the latest until midnight; then the case page keeps the contacts. *Von der Familie abgeholt* asks by whom and ends it without a case; a person with a pickup restriction is refused *(Go)*. |
| `UJ-09.E47` | Before `UP-09` records the restriction of S32, Daniel had put Lina's grandfather on the pickup list, set *darf allein gehen* to *immer*, announced an early pickup, changed a stop and put the grandfather first among the emergency contacts (screens: `PickupRestrictions`, `CareRoster`). | After saving, the page lists all five with *Aufheben* and *Bestätigen*. Until she decides, the safe value holds everywhere: he is not on the list, *allein gehen: nie*, no early pickup, the usual stop, Anna first in every call list, on the care card, the roll call, the trip and the printed lists. She confirms the grandfather and lifts the rest, with an audit row each. Daniel is not told; Anna is told by phone. |
| `UJ-09.E48` | After S42 the office is empty; `UP-04`, class teacher of the *3./4. Klasse*, who ended the evacuation, opens the case of Julia Widmer of the *5./6. Klasse* (screens: `Evacuation`, `MissingCase`). | He gets her contacts, the duty number and 117, though she is not in his class, and his calls are stored. *(Go)* Petra Lang, class teacher of the *OS 7/8*, who neither reported nor ended anything: `PERMISSION_DENIED`, also after 5 minutes; Daniel Ryser, Julia's class teacher: open once nobody has taken it for 5 minutes. |
| `UJ-09.E49` | Simon Hunziker smells smoke and opens *Evakuation* without a network (screens: `Evacuation`). | 118 stands above the start and works without the app. The page says *Kein Netz: Klassenliste auf Papier nehmen*; when a colleague has started, she counts his group with *Selbst zählen* from his paper list. |
| `UJ-09.E50` | In S53 nobody of Leo's family answers (screens: `Medication`). | *Niemand erreicht: nicht geben*; the entry is *Nicht gegeben* with the reason, and `UP-01` gets a notice, without the drug. The page never offers to give it all the same. |
| `UJ-09.E51` | Lina Graf is missing, the alert to info-only guardians is on (screens: `MissingCase`). | Only Anna is alerted. Daniel, whom the pickup restriction names, gets nothing (also no notice that an emergency card was opened), reads nothing and is not in the call list. The case carries the red note *Abholverbot für Daniel Graf*, and *Das sagst du der Polizei* names him and the document, because Lina may be with him. *(Go)* When no guardian may be alerted, the case escalates at once. |
| `UJ-09.E52` | S49 and S50 without a network: `UP-07` on the tablet and `UP-04` on his phone report Lea (screens: `CareRoster`, `RollCall`). | Both pages say *Der Alarm ist nicht hinausgegangen* and that nobody knows until they call, with the duty number and 117. The report goes out once when the network is back, with the time of the tap; two reports are one case *(Go)*. |
| `UJ-09.E53` | In S42 the network is gone when `UP-04` ends the evacuation with Julia missing (screens: `Evacuation`). | *Der Alarm ist nicht hinausgegangen*: tell the fire service on site, then the duty number, then 117. The list stays readable until the end is transferred; then the case and the alerts come, once. |
| `UJ-09.E54` | `10:32`, a stranger walks through the building; `UP-04` calls 117 and taps *Fremde Person: im Zimmer bleiben*; Samuel is on the toilet (screens: `Evacuation`, `Dashboard`, `MissingCase`). | Everyone who supervises children and every school admin gets it at once and without a sound: shut the door, do not evacuate, do not speak to the person alone. Each group answers whether it is complete; *Ein Kind ist draussen* names Samuel to all and opens a case for the office and every school admin. His parents are not alerted yet, the one exception to *at once*: the case says so, `UP-04` reads not to call them, and only `UP-09` has *Eltern jetzt informieren*. `UP-04` or a school admin gives the all-clear; Samuel is still missing, so the alert goes to his parents in that moment. *(Go)* Found before it, they get none. Families are told nothing else by it; the school admin decides on a broadcast. |
| `UJ-09.E55` | During the drill of S6 a stranger is seen: `UP-11` taps *Fremde Person: im Zimmer bleiben*. Two minutes later smoke rises, and `UP-07` taps *Ernstfall starten* (screens: `Evacuation`, `Dashboard`). | Each alarm replaces the one before at once for everybody: first every list and the running page turn into *Im Zimmer bleiben*, *Die Evakuation gilt nicht mehr*, without a sound; then into *Ernstfall*, *Im Zimmer bleiben gilt nicht mehr*, with 118 first and a new count. A child who is still outside keeps her case. The log holds the three alarms with who replaced which and when. *(Go)* One row is open at any time, also when both are tapped at the same moment; a drill replaces neither. |
| `UJ-09.E56` | A pickup restriction names Reto, who keeps `custody` for this step. At `07:10` he reports Mael absent for today; another day he does it by phone and asks for leave on `2027-03-12` (screens: `AbsenceReport`, `Absences`, `LeaveQueue`). | His form shows no list of what follows, and he reads *Deine Meldung ist bei der Schule. Sie ruft dich an*, never why and never a decision. Nothing cascades: Mael is expected at the roll call, on the bus and in care, and *Fehlt* alerts Sandra as in S1. `UP-12` reads *Von Reto Wyss gemeldet, Abholverbot: zuerst Sandra Wyss anrufen* with her number; she confirms only after *Gesprochen mit* (then the cascade of `UJ-03.S1` runs and Sandra gets the notice) or declines. On the phone the form shows the same red note when she chooses him as the caller. The leave request carries the note for `UP-09`. *(Go)* A late arrival the same; without the name of the guardian spoken to: `INVALID_ARGUMENT`; he reads neither Sandra's reports nor the decision. |
