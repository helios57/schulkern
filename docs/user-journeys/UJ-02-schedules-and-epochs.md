# User Journey `UJ-02`: Weekly Half-Day Schedule Change, Epoch Plans, Fair Places & Module Completion

- **Actors:** `UP-01` (Parent Mirjam), `UP-03` (OS Student Nora), `UP-04` (Teacher/Coach Lukas), `UP-09` (School Admin)
- **Requirements:** `REQ-CUST-ACAD-001`–`REQ-CUST-ACAD-010`, `REQ-CUST-ACAD-012`–`REQ-CUST-ACAD-014`, `REQ-CUST-ACAD-016`–`REQ-CUST-ACAD-018`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-021`, `REQ-TECH-RPC-005`, `REQ-TECH-DB-001`, `REQ-TECH-DB-002`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-013`
- **Features:** `epochs`: S2, S3, S5, S7, E3, E4, E6, E7, E9 (also run without `schedules` in `UJ-13.S2`). `schedules`: S1, S4, E1, E2, E5. `learning` + `health`: S6, E8. Calendar entries are asserted only in `UJ-04.S4` (`comm`).
- **Preconditions:**
  1. Leo (primary) enrolled `[2026-08-17, 2027-07-31)`, 6 half-days (`Mon AM, Tue AM/PM, Wed AM, Thu AM/PM`). Mael (Primary 4): two households (`UP-02`).
  2. Nora (`UP-03`, OS 8), 8 half-days, coach `UP-04`, target band 22–24 WS (weekly hours); attended and completed *Holzwerkstatt I* in Epoch 1.
  3. Time windows (school setting): Mon, Tue, Thu `W1 08:30–09:30`, `W2 09:45–10:45`, `W3 11:00–12:00`, `W4 13:30–14:30`, `W5 14:45–15:45`; Wed, Fri `W1 08:45–09:45`, `W2 10:00–11:00`, then coaching `11:00–11:45`.
  4. School year 2026/27 has 5 epochs. Epoch 2 `[2026-10-26, 2026-12-19)`, closing week 14.–18.12.2026, enrolment window `2026-09-28`–`2026-10-09` open.
  5. Teacher `UP-04` has created the module *Holzwerkstatt II* (title, subject, kind, 2 WS, description; generated code; rule *"Holzwerkstatt I besucht"*) and released its offering (Tue W4–W5, max 12). The other released offerings of Epoch 2 include *Robotik-Labor* (Tue W4, 1 WS, max 8, rule *"ab OS 8"*, another teacher), *Töpfern* (Tue W4, 1 WS, min 6, no maximum), *Geografie: Alpen* in groups G1 (Tue W2) and G2 (Tue W3), study time *Lernzeit* (Mon W1, no WS).

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-02.S1` — Half-Day Change, Preview & Atomic `daterange` Split
1. **Action:** `UP-01` requests 7 half-days for Leo (adding `Fri AM`) from `2026-10-19`; `UP-09` approves.
2. **Expected:** Preview shows the tuition delta and needed bus/meal changes (each only if that feature is on). The request appears live for `UP-09`. Approval ends the old schedule on `2026-10-19` and starts the new one that day, no gap or overlap; `UP-01` sees `APPROVED` and the new schedule live. Mael's schedule is visible to both Reto and Sandra, whichever household he is in.

### `UJ-02.S2` — Epoch Plan in the Week Planner, Fair Draw & Coach Confirmation
1. **Action:** `UP-03` picks 13 offerings for Epoch 2, one per window. In the search list (*Module suchen*) she types *"chor"*, sets the filter *passt in meine freien Zeitfenster* and enrols in *Chor* (Wed W2). The others she picks in the week planner: *Geschichte: Entdeckungen* (Mon W2), *Englisch A2* (Mon W3), *Mathematik: Prozentrechnen* (Mon W4), *Französisch B1* (Tue W1), *Geografie: Alpen G1* (Tue W2), *Holzwerkstatt II* (Tue W4–W5), *Deutsch: Erzählen* (Wed W1), *Naturlehre: Wasser G1* (Thu W1), *Geometrie: Dreiecke* (Thu W2), *Theater* (Thu W4–W5), *Deutsch: Rechtschreibung* (Fri W1), *Klassenrat* (Fri W2), plus *Lernzeit* (Mon W1), and submits the plan. Eleven other students of OS 8 and 9 request *Robotik-Labor*, each with the alternative *Töpfern*.
2. **Expected:** The search list shows only released offerings, each with one action (*Einschreiben*, *Platz anfragen* or *Eingeschrieben* → *Entfernen*); *Chor* appears in the planner at Wed W2 at once (same plan). Nora's picks carry no warning (she attended *Holzwerkstatt I*). Offerings without a maximum are `CONFIRMED` at once; *Holzwerkstatt II* and *Robotik-Labor* are `REQUESTED`. Nora's plan shows `19 WS` against her 22–24 band with the hint *"3 WS unter deinem Ziel"* (a hint, not a stop; `20.5 WS` with the self module of `UJ-02.S3`). The plan is `SUBMITTED` and appears live on `UP-04`'s coachee list; `UP-01` sees it read-only.
3. **Action:** The window closes on `2026-10-09` (draw seed `20261009`); `UP-09` repeats the draw; `UP-04` confirms Nora's plan.
4. **Expected:** *Holzwerkstatt II* (11 requests, 12 places) is confirmed for all without a draw. *Robotik-Labor* (11 requests, 8 places) confirms the first 8 in the seed's lottery order; the other 3 are `WAITLISTED` and moved to *Töpfern*, marked *moved by the draw*. The repeated draw gives the identical result. Nora's plan becomes `CONFIRMED`; *My week* shows her timetable by window live for Nora and `UP-01`; `UP-04`'s participant list for *Holzwerkstatt II* shows 11.

### `UJ-02.S3` — *Selbstmodul* Proposal & Coach Approval
1. **Action:** `UP-03` proposes the self module *Solar-Wetterstation* (goals, commitments, `1.5 WS`, no fixed time); coach `UP-04` requests a revision; Nora revises; `UP-04` approves.
2. **Expected:** Each state (`SUBMITTED`, `REVISION_REQUESTED`, `APPROVED`) appears live on the other side. The approved self module is part of Nora's plan (14 modules, `20.5 WS`, hint *"1.5 WS unter deinem Ziel"*) and is listed in *My week* under *ohne feste Zeit*.

### `UJ-02.S4` — Rejection with Reason, Withdrawal
1. **Action:** `UP-09` rejects `UP-01`'s request to drop Leo's `Thu PM` (*"mandatory core half-day for Grade 3"*). `UP-01` withdraws a second request (adding `Wed PM`) before review.
2. **Expected:** `REJECTED` with reason and `WITHDRAWN` both show live; the schedule is unchanged.

### `UJ-02.S5` — No Confirmed Plan, Under-Filled Offering & Move After Confirmation
1. **Action:** At window close 4 OS students have no confirmed plan; *Töpfern* has only the 3 students moved by the draw (minimum 6). `UP-09` sends the reminder and cancels *Töpfern* before the epoch starts. One student leaves *Robotik-Labor*. After confirmation `UP-09` moves Nora from *Geografie: Alpen G1* to *G2* (*"coach recommendation"*).
2. **Expected:** The 4 students appear on their coaches' lists and get a neutral reminder email; nothing is assigned automatically. The 3 *Töpfern* students and their coaches are told (portal + neutral email) and pick again in Tue W4. The freed *Robotik-Labor* place goes to the first waitlisted student in lottery order, live. Nora's move updates *My week* and both participant lists live, sends a neutral email to Nora, her guardians and both teachers, and writes one audit row (before, after, reason); with an M365 binding a job moves her between teams.

### `UJ-02.S6` — *Lernbericht* Release & Support Plan
1. **Action:** `UP-04` drafts Leo's semester *Lernbericht* from the template, a co-teacher comments, `UP-04` releases it.
2. **Expected:** Immutable A4 PDF (`sha256`) in `UP-01`'s documents; Mael's report reaches both Reto and Sandra; likewise info-only father `UP-14` with Lina's report. Leo's support plan (speech therapy `Wed 10:00–10:45`) is visible only to `UP-04` and `UP-01`, each read logged via `audit.append`; with `comm` on, the calendar shows *Therapie* only.

### `UJ-02.S7` — Module Completion & Workload Statistics at Epoch End
1. **Action:** In the closing week (14.–18.12.2026) `UP-04` records the completion for his *Holzwerkstatt II* participants: Nora `COMPLETED`, tests `85 %`, assignments `90 %`, a comment. The teacher of *Deutsch: Rechtschreibung* records Nora as `NOT_COMPLETED` with a comment; her other modules are `COMPLETED`.
2. **Expected:** Nora and `UP-01` see each completion live in the module overview. The statistic reads *"Epoche 2: 20.5 WS eingeschrieben, 19 abgeschlossen"* and adds to the semester total. In the Epoch 3 planner *Holzwerkstatt III* (rule *"Holzwerkstatt II besucht"*) shows no rule warning for Nora.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-02.E1` | `UP-01` requests 4 half-days; `UP-09` reviews. | Warning *"below the 5 half-day minimum"*, submit still possible. `UP-09` approves with reason *"medical, until Easter"*: badge + audit row. Without a reason the database rejects it. `UP-12` trying the same override gets `PERMISSION_DENIED`; the request stays pending. |
| `UJ-02.E2` | Schedule `[2027-06-01, 2027-08-15)` runs past the enrollment end (`2027-07-31`). | Rejected (integrity); the UI offers to extend the enrollment. |
| `UJ-02.E3` | `UP-04` adds a prerequisite rule that closes a cycle *A* ↔ *B* (2 or 3 hops). Another teacher edits `UP-04`'s module *Holzwerkstatt II*. | Rejected, cycle named (integrity). `PERMISSION_DENIED` for the other teacher. |
| `UJ-02.E4` | An OS 8 student who has not attended *Holzwerkstatt I* enrols in *Holzwerkstatt II* with the note *"habe zu Hause eine Werkbank"*. An OS 7 coachee of `UP-04` enrols in *Robotik-Labor* (rule *"ab OS 8"*). `UP-04` accepts the first as the offering's teacher (comment *"Einführung in Woche 1"*) and, after talking with the child, rejects the second as coach (comment *"nächstes Jahr"*). A teacher who is neither tries to decide. | Both enrolments are saved as `PENDING` (*wartet auf Entscheid*) with their warning (*"Holzwerkstatt I nicht besucht"*, `RULE_PREREQUISITE`; *"ab OS 8"*, `RULE_GRADE`), count as open WS in the plan and appear live on `UP-04`'s list of pending decisions. Accepted: `REQUESTED` (the offering has a maximum, the draw is ahead), badge with the comment. Rejected: `REJECTED` with the comment; Tue W4 is free again. Each student and their guardians see the outcome live and get a neutral email. The other teacher gets `PERMISSION_DENIED`. |
| `UJ-02.E5` | Two admins approve conflicting requests for one student at once. | Serialized; the second gets a conflict and reloads. |
| `UJ-02.E6` | A student adds an offering 1 minute after the enrolment window closed (`clock.Clock`). | Saved as `PENDING` with the warning *"Einschreibefenster geschlossen"* (`WINDOW_CLOSED`), listed for the coach and the offering's teacher. The coach accepts it: `CONFIRMED` because a place is free (`WAITLISTED` otherwise); a rejection needs a comment. The student cannot remove an enrolment alone after the window: that goes to the coach as a request. |
| `UJ-02.E7` | Two offerings in one room in the same time window (`REQ-CUST-ACAD-017`). | Room warning; opening the enrolment window needs an override reason (audited). |
| `UJ-02.E8` | Kitchen (`UP-05`) or finance (`UP-08`) requests Leo's support plan. | `PERMISSION_DENIED`, logged via `audit.append`. |
| `UJ-02.E9` | `UP-04` records a completion for *Robotik-Labor* (not his offering). Nora picks *Robotik-Labor* in Tue W4, already taken by *Holzwerkstatt II*. A coachee submits a plan with `14.5 WS` (minimum 16). | `PERMISSION_DENIED` for the completion. The clash is saved as `PENDING` with the warning *"Zeitfenster schon belegt"* (`CLASH`); `UP-04` as her coach accepts the double booking with a comment (badge) or rejects it. Workload warning *"unter dem Minimum"*: `UP-04` confirms the plan with a reason (*"written agreement with the parents"*); without a reason the plan stays `SUBMITTED`. |
