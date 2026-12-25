# Authoring Design Boards

How to add or change a screen in `design/project/`. Read [README.md](README.md) (tokens, primitives, theme) and one existing screen first; **`project/Planner.dc.html` + `project/PlannerPhone.dc.html` are the reference implementation.**

## 1. One screen = two boards

- `<Name>.dc.html`: the responsive screen. Shown on the canvas as the desktop board (1280 px wide, fluid).
- `<Name>Phone.dc.html`: a 30-line wrapper that mounts the same screen at 390 × 844 with `<dc-import name="<Name>" frame="phone" …>`. Copy `PlannerPhone.dc.html` and change the name and `<title>`.

Never fork the markup for phone and desktop. One markup, responsive CSS.

## 2. File skeleton (copy exactly)

```html
<!doctype html>
<html lang="de">
<head>
<meta charset="utf-8">
<title>Screen title</title>
<script src="./support.js"></script>
<link rel="stylesheet" href="./sk.css">
</head>
<body>
<x-dc>
<helmet>
<link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700&display=swap" rel="stylesheet">
<style>
body{margin:0}
a{color:inherit}
</style>
</helmet>
<div class="sk sk-frame" data-scheme="{{scheme}}" data-contrast="{{contrast}}" style="--sk-h: {{hue}}; {{frame}}">
<div class="sk-app">
  <header class="sk-brand"> logo · "Spiel-Schule" · avatar </header>
  <nav class="sk-menu" aria-label="Hauptnavigation"> role menu (§4) </nav>
  <main class="sk-main"> one <h1 class="sk-h1">, then content </main>
</div>
</div>
</x-dc>
<script type="text/x-dc" data-dc-script data-props='{"hue":{"editor":"range","default":220,"min":0,"max":360,"step":5,"unit":"°","section":"School theme"},"scheme":{"editor":"enum","default":"light","options":["light","dark","high contrast"],"section":"Personal appearance"},"frame":{"editor":null,"default":"desktop"},"$preview":{"width":1280,"height":900}}'>
class Component extends DCLogic {
  renderVals() {
    const mode = this.props.scheme ?? 'light';
    const phone = this.props.frame === 'phone';
    return {
      hue: this.props.hue ?? 220,
      scheme: mode === 'dark' ? 'dark' : 'light',
      contrast: mode === 'high contrast' ? 'high' : 'normal',
      frame: phone ? 'width: 390px; height: 844px; overflow: hidden' : 'min-height: 900px'
    };
  }
}
</script>
</body>
</html>
```

`$preview.height` and the desktop `min-height` are the same number: the height the screen needs at 1280 px (over-tall beats clipped). Pages without navigation (login, invitation) use `<div class="sk-app sk-app--bare">` with only `<main class="sk-main">`.

## 3. Format rules that fail silently

- Keep the `support.js` line exactly; close every non-void element; quote every attribute; no `<iframe>`; no network except the Google Fonts link.
- `{{ name }}` is a lookup into `renderVals()` only, never an expression. Compute everything in `renderVals()`.
- Attributes: `x="{{ v }}"` passes the raw value; `x="a {{v}} b"` interpolates a string (used for `class` and `style`).
- An attribute made only of several lookups (`x="{{a}}; {{b}}"`) is dropped silently: it must contain literal text or be one lookup computed in `renderVals()`.
- Events: `onClick="{{ handler }}"`, `onChange="{{ handler }}"` with functions from `renderVals()`. State: `this.state` in the constructor (`constructor(props){ super(props); this.state = {…}; }`) and `this.setState`.
- Lists: `<sc-for list="{{ items }}" as="it" hint-placeholder-count="3">…{{ it.title }}…</sc-for>`. Per-item handlers are attached in `renderVals()` (`items.map(x => ({...x, pick: () => this.setState(...)}))`).
- Branches: `<sc-if value="{{ flag }}" hint-placeholder-val="{{ true }}">…</sc-if>`. There is no else: compute both flags.
- The script is classic JS: `class Component extends DCLogic`, no imports, no TypeScript, no `innerHTML`. `data-props` is single-quoted JSON.
- Links between boards: `<a href="Other.dc.html">`. Style the `<a>` itself as a button (`class="sk-btn"`); never nest a `<button>` in a link.
- Icons: inline stroke SVG with `class="sk-i" viewBox="0 0 24 24" aria-hidden="true"`; never emoji.

## 4. Shell and role menus

The brand block and menu markup are identical on every screen of a role (copy from an existing board). Labels are short so they fit the phone bottom bar, which has five places.

**More than five entries** (several features on): the bottom bar keeps the first four entries of the role's order and *Mehr* on the fifth place, a button (`sk-more`) that opens a panel above the bar (`sk-more-list`) with the other entries in their order and with their full labels; *Mehr* reads as current (`aria-current="true"`) while one of them is open, and Escape or a click outside closes the panel. The icon rail and the sidebar show every entry and no *Mehr*. The rule holds for every role and every combination of features; no feature drops or hides an entry of another. Drawn on `BillingRun` (tweak *menue*).

| Role | Menu (label → board) |
| :--- | :--- |
| Student / guardian | Start → `MyWeek` (links to `Completions` and `Reports`; `Completions` links to both) · Module → `Planner` (week plan) and `Browse` (search and enrol), joined by two tab links · Konto → `Account` |
| Teacher / coach | Start → `TeacherWeek` · Coachees → `CoachPlans` (plans) and `CoachReports` (statistics), joined by the tabs *Pläne · Übersicht · Auswertungen* with `PlanOverview` (the office has it in its menu as *Wochenpläne*; only the board itself draws the third tab and the entry); a self module is reviewed and completed in `SelfModuleReview` · Module → `Modules` (own modules; create, offer for an epoch, release; participants in `TeacherModule`) · Personen → `ContactList`, `EmergencyList`, `Diagnoses` and `ClassList` (tab links *Telefonliste · Notfallliste · Diagnosen · Klassenliste*; the tab *Notfallliste* only while `health` is on, the care staff has it beside the coach list) · Konto → `Account` |
| Info-only guardian / pickup person | Start → `Guardians` · Rechnungen (only a debtor) · Konto → `Account` |
| Data protection officer | Gesuche → `Privacy` (tabs *Gesuche · Aufbewahrung · Verzeichnis*) · Zugriffe → `HealthAccessLog` (`health` on) · Protokoll → `AuditTrail` · Vorfall → `Incident` · Konto → `Account` |
| Office / school admin | Übersicht → `Dashboard` (links to `CoachReports`) · Personen → `People` (tab links *Liste · Telefonliste · Klassenliste · Klassen und Coaches · Einladungen · Import*) · Module → `Catalog` · Exporte → `Exports` · Einstellungen → `SettingsSchool` (the bottom bar shows the short label "Schule": `<span class="sk-only-desk">Einstellungen</span><span class="sk-only-phone">Schule</span>`) |
| Finance (`meals` on, `finance` off) | Start → `Home` · Mittagstisch → `MealSubscription` and `StaffMeals` (tab links *Abos · Personal und Gäste*) · Exporte → `Exports` (only its own cards) · Konto → `Account` |
| Kitchen | Küche → `Kitchen` · Menüplan → `MenuPlan` · Konto → `Account`; a paired device has no menu |
| Finance (`finance` on) | Rechnungen → `BillingRun` and `Debtor`, joined by two tab links (*Abrechnung · Schuldner*) · Zahlungen → `Payments` · Mahnungen → `Dunning` · Tarife → `Tariffs` · Export → `FinanceExport`, first of the tab links *Buchhaltung · Übersichten · Jahresabschluss* (the bottom bar shows the short labels "Rechnung", "Zahlung" and "Mahnung"); *Konto* is in the account menu |

With `meals` on, guardians, teachers, the office and finance get the entry *Mittagstisch* before *Exporte*, *Einstellungen* and *Konto*: guardian → `MealSubscription` and `MenuPlan` (tab links *Abo · Menüplan*), teacher → `StaffMeals`, office → `MealSubscription` and `StaffMeals`; kitchen, bus and care staff sign up for their own meal with *Mein Essen* → `StaffMeals` in the account menu instead of an entry. The lunch boards show an installation with the core and `meals` only. With `finance` and `meals` on, finance has six entries, *Mittagstisch* before *Export*: on the phone *Rechnung · Zahlung · Mahnung · Tarife · Mehr*, and *Mehr* holds *Mittagstisch* and *Export*. The office with `epochs` and `meals`: *Übersicht · Personen · Module · Mittagstisch · Mehr*.

With `finance` on a guardian with `billing` gets *Rechnungen* → `FamilyFinance` before *Konto*; a staff member who is a debtor opens hers with *Meine Rechnungen* in the account menu.

With `payroll` on, finance and the school admin get *Lohn* → `PayrollRuns`, `StaffPay`, `PayrollYearEnd` and `PayrollSettings`, joined by the tab links *Läufe · Personal · Jahresende · Einstellungen*; it stands before *Konto* or *Einstellungen*. The payroll boards show an installation with the core and `payroll` only (finance: Start · Lohn · Konto). With more than five entries the phone rule above applies. Every paid staff member opens her payslips with *Meine Lohnabrechnungen* in the account menu.

Every view has the entry *Termine* → `Dates` after the entries of the features and before *Zugangsdaten*, *Einstellungen* and *Konto*; `DateForm`, `DateKinds`, `DateImport` and `DateLetters` (from there `DateLetter`) open from it. Only the boards of the dates draw the entry.

With `logins` on, guardians, students, teachers and the office get the entry *Zugangsdaten* (phone: *Zugänge*) → `Logins` before *Einstellungen* and *Konto*, the data protection officer the same entry → `LoginLog`; `LoginEntry`, `LoginServices` and `LoginLog` open from the head of `Logins`. The logins boards show an installation with the core and `logins` only.

With `weekplans` on, students and guardians get the entry *Wochenplan* → `WeekTaskPlan`, teachers, the care staff and the school admin → `WeekTasks`, whose rows open `WeekTaskPlan` and `WeekTaskForm`; `WeekTaskLevels` opens from its head. Whoever makes, reads or has none does not get the entry. These boards show an installation with the core and `weekplans` only.

`schedules`, `health` and `learning` add no entry to a menu that already has *Coachees* or *Module*. **Guardian:** *Stundenplan* → `Schedule`, *Gesundheit und Notfall* → `HealthProfile` and *Dokumente* → `Documents` are links of the child on *Start* (`Home`, `MyWeek`); the pages have a back link *Start*. **Teacher:** *Berichte* → `LearningReport` and *Notfallkarten* → `EmergencyCard` are section links beside *Pläne · Auswertungen*; without `epochs` they are menu entries (*Berichte*, *Notfall*). The year reports stand under the same *Berichte* with the tab pair *Noch offen* → `YearReportTodo` · *Alle Berichte* → `YearReports`; care staff whom a template names get *Berichte* → `YearReportTodo` as an entry. **School admin:** *Halbtage* → `ScheduleDecision` is a section link beside *Anfragen*, and so is *Jahresberichte* → `YearReports`, for the secretary too; *Einstellungen* → `YearReportTemplate`. A person with several roles sees the current view under the school's name and switches it with *Ansicht* in the account menu.

With `comm` on, every role except the kitchen gets the entry *Post* before *Exporte*, *Einstellungen* and *Konto* → `Announcements`, with the tab links *Mitteilungen* → `Announcements` · *Nachrichten* → `Messages` · *Gespräche* → `Conferences` · *Mithelfen* (staff: *Helfereinsätze*) → `Volunteers` · *Telefonliste* → `PhoneList`, each only for the roles that have it; a guardian also gets *Kalender* → `ChildCalendar` after *Start*. With `admissions` on, the office gets *Aufnahme* → `Admissions` after *Personen*, a teacher *Schnuppertage* → `TrialFeedback`. The boards of a feature show an installation with the core and that feature only. `Inquiry` and `Applicant` have no menu.

**The next school year** is an entry of nobody's menu: *Schuljahr 2027/28* → `Rollover` is a tab of *Personen* for the office while the year is in preparation or released and has not begun, with the tab links *Übersicht* → `Rollover` · *Kinder* → `YearStudents` · *Halbtage und Mittagessen* → `YearWeeks` (with `schedules` or `meals`); the overview and the settings link to it too. A family opens `YearFamily` from a card on *Start* until the first school day.

Mark the current entry with `aria-current="page"`.

The daily features (`absences`, `meals`, `bus`, `care`, `safety`) share one entry per role: guardians **Alltag** (tabs *Absenz · Mittagstisch · Bus · Hort · Abholung*; a school with only one of them shows that one by its own name, so *Mittagstisch* is an entry of its own only while `meals` is the one daily feature), teachers and care **Präsenz** (*Wer ist da · Präsenzkontrolle · Absenzen · Besuche · Mittagsliste · Übersicht · Ausflug · Unfall*), the office **Alltag** (*Wer ist da · Absenzen · Besuche · Mittagsliste · Blockzeiten · Schulbus · Urlaub · Vertretungen · Abholverbote · Ausdrucke · Vermisst · Rundmeldung*, by role; it takes the place of *Blockzeiten*). *Schulbus* of the office is who rides when (`BusRiders`); the lines, the groups of the care and the prepared broadcasts are pages of the settings (`BusRoutes`, `CareOffers`, `BroadcastTemplates`), linked there while their feature is on. *Wer ist da* stands first, because in an emergency nobody searches; the assembly point opens from there and from the red bar of a running alarm. The staff plan (`StaffPlan`) is a section link of *Personen* for the office and *Mein Einsatz* in the account menu for everybody else on the staff. Only enabled features have a tab. Up to five tabs wrap; more scroll in one row on the phone, with the current one in view. A paired tablet has no navigation. The screens people use under stress (`RollCall`, `MissingCase`, `PickupRelease`, `CareRoster`, `BusTrip`, `Broadcast`, `AssemblyPoint`, `Evacuation`, `Excursion`, `Medication`) have one main action per state, targets of 64 px, and a red or green block with icon and words that says the state first.

The avatar in the brand block is the account menu (`<details class="sk-acct">` with name, role, *Konto*, *Darstellung*, *Abmelden*); after the menu comes the sidebar footer `<div class="sk-me" aria-hidden="true">` (shown from 1024 px): there the same account menu opens upward from that person block, so name, role, role switcher, *Konto*, *Darstellung* and *Abmelden* are reachable on every width. The shell's name, initials and role follow the signed-in person of the board state (guardian, school admin). An installation without `epochs` has only *Start* → `Home`, the entries of its other features and *Konto*. Copy both blocks from an existing board.

## 5. Mobile first and best practice

1. **Design the phone layout first**, then let it widen. Use the responsive helpers in `sk.css`, not fixed widths: `sk-cols` (wrapping columns: children get `flex: <grow> 1 <min-width>px; min-width: 0`), `sk-pagehead` (title + actions), `sk-actions`, `sk-fieldrow` (1 → 2 columns), `sk-kv` (label/value list), `sk-table sk-table--cards` (table on desktop, cards on phones; every `<td>` needs `data-label`), `sk-only-phone` / `sk-only-desk` (only when the two layouts truly differ, as in the planner's week grid).
2. **No horizontal scrolling at 320 px.** Long tables use `sk-table--cards`; grids use `repeat(auto-fit, minmax(…, 1fr))`.
3. **Semantics:** landmarks (`header`, `nav`, `main`, `aside`, `section` with `aria-label`), exactly one `h1`, real `<button>`, `<a href>`, `<label for>` + `<input id>`, `<fieldset><legend>` for groups, `<table>` with `<th>`, lists as `ul`/`ol`.
4. **Forms:** one column on phones; label above the field; `sk-help` for hints; errors as `sk-error` text next to the field plus `aria-invalid="true"`; correct `type`, `autocomplete` and `inputmode`; 16 px inputs; the primary action last (or first in `sk-pagehead` on wide screens); destructive actions separated and never primary.
5. **Targets ≥ 44 px, visible focus (`:focus-visible` is in `sk.css`), contrast via tokens only:** never write a colour literal; use `var(--sk-*)`.
6. **Status is icon + word**, never colour alone (`sk-chip--ok|warn|danger|primary|accent`).
7. **Rules warn, people decide (ADR-23, ADR-27):** enrolling always works. A module rule that is not met, an occupied time window or a closed enrolment window shows as a warning; the action reads *Trotzdem einschreiben* and the enrolment gets the chip *Wartet auf Entscheid* until the teacher or coach accepts or rejects it (*Annehmen*, comment optional; *Zurückweisen*, comment required). Other soft rules show an `sk-banner` with a reason field and a *Trotzdem …* button for the owner of the rule. No dead ends, no disabled primary buttons without an explanation. A prerequisite reads *«… besucht»* (attended), never *abgeschlossen*. Pending enrolments never appear in `Requests`; that board holds only override requests (removal after the window, a place over the maximum, a registration after the deadline, an expired offer, a full volunteer shift).
8. **Flexible, but always communicated (ADR-23):** every form whose saving tells other people (changing or cancelling an offering, moving a student or a coachee, enrolling on someone's behalf, changing time windows or epoch dates, deciding a pending enrolment, sending a plan back) shows one effect line directly before the primary action: `<div class="sk-notice-line" role="note">` with the bell icon and a sentence that names who is told and ends with *werden informiert*, followed by the optional field *Nachricht dazu (freiwillig)*. No reason is asked unless a soft rule is overridden. Every signed-in shell carries the bell (`sk-bell` with `sk-bell-count`, `aria-label` with the count) in the brand block; it opens `Notifications`.
9. **Live and feedback:** live data carries the `sk-live` dot; saving shows an inline `role="status"` text or an `sk-toast`; empty lists use `sk-empty` with the next action. Live regions are persistent: every shell carries one visually hidden polite region (`<div class="sk-vh" role="status" aria-live="polite">`) that toasts and saved messages are written into, and a form keeps its own `role="status"` element in the DOM even while empty. Field errors use `aria-invalid` + `aria-describedby` (no `role="alert"` per field); on a failed save the first invalid field gets the focus.
10. **Copy:** `de-CH` (always `ss`, never the sharp s), short, addressed with *du* for students and guardians, *Sie* for families without an account (`Inquiry`, `Applicant` behind the link, their emails) and neutral imperative for staff. Dates `dd.MM.yyyy`, 24-hour times, `1,5 WS`.
11. **Calendar export:** every timetable view offers *Kalender exportieren*: `.ics herunterladen` (one-time file) and *Kalender abonnieren* (private feed link, with *Link erneuern*).

11. **Decisions and wording:** the primary action is the last button of a group. Verbs: *Annehmen / Zurückweisen* (enrolment, request, self module), *Bestätigen / Zurückgeben* (plan). Optional fields read *(freiwillig)*; the message field is always the auto-growing textarea *Nachricht dazu (freiwillig)*. Dates are text fields `dd.MM.yyyy`, never the native date picker.
12. **Three widths:** look at 390 px, 768 px (icon rail; planner day tabs; list then detail) and 1280 px. A phone's first screen shows the main thing: pin the main action (`sk-pin-bottom`) and the workload band (`sk-pin-top`).
13. **Phone weeks:** a read-only week on a phone is the mini grid with module codes plus a day list with full title, time, room and teacher; every cell and row links to the offering. Never invent short names.
14. **Inline styles:** allowed on boards for one-off geometry only; anything repeated becomes a class in `sk.css`. The application has no inline styles (strict CSP).
15. **Demo switches** (Tweaks) live in `data-props`, not in the screen markup.

## 6. Sample data

Synthetic only: *Spiel-Schule*, the personas in [PROFILES.md](../docs/user-profiles/PROFILES.md) and the cast below. It is the same cast the journeys name, so boards and E2E fixtures agree. Grade rules read with the class label (*Ab OS 8*, *Bis zur 6. Klasse*): *Robotik-Labor* is *Ab OS 8*, *Berufswahl* *Ab OS 9*. Never use data of a real school or person; an unrelated person never shares a surname with someone in the cast.

Payroll boards: every figure is the one of `UJ-18` (accounts are an example chart). Every IBAN and AHV number is a published example, `CH93 0076 2011 6238 5295 7`, `CH56 0483 5012 3456 7800 9` (school) and `756.1234.5678.97`, the same for everyone, and masked wherever [ADR-28](../docs/DECISIONS.md) masks it.

**School:** 55 students in 5 classes, 85 guardians, 8 staff (6 teachers, school admin, secretary). Epoch 1 = 17.08.–09.10.2026 (closing week 05.–09.10.), Epoch 2 = 26.10.–18.12.2026 (enrolment 28.09.–09.10.2026 18:00, closing week 14.–18.12.), draw seed `20261009`. Time windows: Mon/Tue/Thu 08:30, 09:45, 11:00, 13:30, 14:45 (60 min); Wed/Fri 08:45, 10:00, then coaching 11:00–11:45.

| Staff | Role on the boards | Modules |
| :--- | :--- | :--- |
| Karin Tobler (`UP-09`) | *Schulleitung*, school admin | — |
| Andrea Brunner (`UP-12`) | *Sekretariat* | — |
| Thomas Frei (`UP-08`) | Finance (step-up example in `Totp`) | — |
| Marco Brun (teacher), Rosa Wirz, Nina Roos and Jonas Rey (kitchen, Jonas a student helper), Tom Egli (caretaker), Lea Brand, Ivo Hug | Payroll only (`UJ-18`, from November 2027), with Elena Rossi, Beat Zimmermann, Claudia Schmid and Sarah Kunz of PROFILES | — |
| Lukas Meier (`UP-04`) | Class teacher 3./4. Klasse; coach of 10 (eight OS students, Leo, Mael) | *Lernzeit* (Mon W1), *Mathematik: Prozentrechnen*, *Geometrie*, *Holzwerkstatt I–III*, *Werken*, *Werkstatt: Velo flicken*, *Klassenrat* |
| Petra Lang | Class teacher OS 7/8; coach of 11 | *Deutsch*, *Geschichte*, *Geografie*, *Berufswahl* |
| Simon Hunziker | Class teacher OS 8/9; coach of 9 | *Robotik-Labor*, *Fotografie*, *Mathematik: Gleichungen*, *Bruchrechnen*, *Naturlehre*, *Schulgarten* (Epoch 2; Epoch 3: Thu W4 `13:30–14:30`, 1 WS, no maximum) |
| Ruth Ammann | No own class; coach of 7 (3./4. Klasse) | *Töpfern*, *Handarbeit*, *Kochen*, *Bildnerisches Gestalten*, *Zeichnen* (Epoch 2: Wed W1, 1 WS, no maximum, subject *Gestalten*, prefix `GST`; Epoch 3: Thu `14:30–15:00`, own time) |
| Daniel Ryser | Class teacher 5./6. Klasse; coach of 8 | *Englisch*, *Französisch*, *Sport*, *Bewegung und Entspannung*, *Theater* |
| Miriam Hofer | Class teacher Basisstufe; coach of 10 | *Chor*, *Schulband*, *Lernzeit* (other windows) |

| Students (class, coach) | Used for |
| :--- | :--- |
| Nora Keller (OS 8, Lukas Meier; `UP-03`), brother Leo Keller (3. Klasse, Lukas Meier), mother Mirjam Keller (`UP-01`) | Signed-in student and guardian; target 22–24 WS, 19 WS before the self module *Solar-Wetterstation* |
| Jonas Flury (OS 9), Luca Bianchi (OS 8), Elin Bucher (OS 7), Finn Gerber (OS 8), Lara Wenger (OS 7), Mia Roth (OS 9), Tim Aebi (OS 7): coach Lukas Meier | Coach lists, participants, reports; Jonas is below the minimum, Luca has no plan |
| Mael Wyss (4. Klasse, Lukas Meier), parents Reto and Sandra Wyss (`UP-02`) | Requests, guardian examples |
| Yara Sommer (OS 8), Selina Liechti (OS 8), Noah Stucki (OS 7), Emma Vogel (6. Klasse): coach Petra Lang | Pending enrolment (Yara), place over the maximum (Selina), draw list |
| Julia Widmer (6. Klasse, mother Katrin Widmer), Levin Kaufmann (5. Klasse), Marco Bieri, Laura Dubach, Dario Zaugg, Ben Kaufmann, Simon Eggenberger, Chloé Favre: coach Daniel Ryser; Emma Vogel: coach Petra Lang | The nine children of the *Mittelstufe* in *Lernwil*: year report boards |
| Sofia Berisha (OS 9), Valentin Sigrist (OS 8), Olivia Nyffeler (OS 8), Kevin Imhof (OS 9), Robin Portmann (OS 9, locked): coach Simon Hunziker | Participants, people states |
| Ben Kaufmann (6. Klasse) and Levin Kaufmann (5. Klasse): coach Daniel Ryser | Rule decision by the office (Ben), roster sync (Levin) |
| Milan Kovac (OS 9, guest, added by hand; guardian Jana Kovac) | Manual person, requests |
| Samuel Rüegg, Tobias Suter, Nina Schär, Alina Tanner, Rafael Oberli, Lea Pfister, Anna Nussbaum (3./4. Klasse) with their parents; Ruth and Karl Keller, Leo's grandparents; Peter Wenger, a neighbour of the Kellers; Hélène Favre (`fr-CH`) | Roll call, bus, care and safety boards |
| Émile Dubois (born 2022), parents Sophie and Julien Dubois (`UP-13`); Mila Keller (born 2022, sister of Nora and Leo); Ava Brügger, Lio Marti, Ilan Steck, Noa Zimmerli (mother Vera Zimmerli; the child who enters 2027/28 in `UJ-07`) | Applicants of `admissions`: no account, no class |
| Marc Bühler (`UP-10`, *Datenschutz*), Claudia Schmid (`UP-07`, *Betreuung*), Marco Lehmann (partner of Anna Graf, pickup only), Daniel Graf (info-only) | Privacy requests and incidents, pickup list, rights of guardians |
| Alma Zurbriggen (3. Klasse from 15.03.2027, mother Nadine Zurbriggen) | The pro rata invoice of a start in the middle of the month |
| Lina Graf (Kindergarten, *Lernwil*, mother Anna Graf, info-only father Daniel Graf; `UP-14`), Mia Meier (Kindergarten, daughter of the teacher Lukas Meier, class teacher and coach Miriam Hofer; also the person with two roles), Nico Steffen (Kindergarten, no class yet, mother Eva Steffen), household of Petra and Marc Odermatt | Finance reports, import of the open items |

The boards of half-days, health and reports also use Ruth Keller (Leo's grandmother, emergency contact), Sarah Kunz (`UP-11`, substitute and successor of Lukas Meier), Marc Bühler (`UP-10`, data protection), Lea Studer (5./6. Klasse) and Ben Aeschlimann (Basisstufe), both coached by Miriam Hofer. Half-days: Leo 6 (Mo–Do morning, Di and Do afternoon), Mael 7 (all mornings, Di and Do afternoon). Health data on a board is Leo's peanut allergy only.

The finance boards also use the debtors of `UJ-05`: Petra and Marc Odermatt (Finn, 2. Klasse), Anna Graf (Lina, Kindergarten; Daniel Graf is an info-only guardian) and Lukas Meier for his daughter Mia. Amounts read `CHF 1’265.00` (typographic apostrophe, as `de-CH` formats it); only the QR payment part uses a space. IBANs are published examples only: `CH44 3199 9123 0008 8901 2` (QR-IBAN) and `CH58 0079 1123 0008 8901 2` (SIX IG QR-bill, Annex A), `CH56 0483 5012 3456 7800 9` and `CH93 0076 2011 6238 5295 7`.

Guardians on the boards belong to a student of the cast (Ursula Aebi, Carla Bianchi, Stefan Bucher, Hélène Favre, Martin and Petra Gerber, Besim Berisha, Thomas Zaugg). The full roster is in `People.dc.html` and `Classes.dc.html` (identical lists); a new name goes there first. Module → teacher follows the staff table. Nora's plan: see `Planner.dc.html`.

## 7. Registering a board

Add the screen to its section in `SECTIONS` of `tools/layout.py` and run `python design/tools/layout.py`: it rebuilds `project/canvas.json` from the boards on disk (size from `$preview`, phone wrapper beside the desktop board, `is_interactive` when handlers exist, 794 × 1123 boards as A4 pages). Add a row to the screen table in [README.md](README.md) with the journey steps the board shows and run the screen-coverage checks of [AGENTS.md §8](../AGENTS.md). Then republish the changed boards, `sk.css` and the index.

## 8. Looking at the result

Boards must be looked at before they are handed over. With a Chrome that was started with `--remote-debugging-port=9222` and is signed in to claude.ai:

```bash
node design/tools/shot.mjs Planner out/Planner 1450 2000            # desktop board, one screenshot
node design/tools/shot.mjs PlannerPhone out/PlannerPhone 1450 1300 auto   # phone board, paged through
node design/tools/shot.mjs play:Modules out/ModulesAll 1450 1300 0 "click('Alle Module')"   # another state
node design/tools/shot.mjs canvas out/canvas 2400 1400               # whole canvas, to see overlaps
```

The tool opens the board in a new tab, prints diagnostics as one JSON line (frame size, horizontal overflow, clipped boxes, targets under 44 px, raw `{{…}}`, sharp s), saves screenshots clipped to the board and closes the tab. Run one board after another: a tab that loses the foreground gives a blank picture. In the canvas view clicks and the mouse wheel do nothing; `play:<Name>` opens one board where they work.

Check both boards of a screen (`<Name>` and `<Name>Phone`): nothing clipped or overlapping, no horizontal scroll, readable in light and dark (Tweaks). Then rebuild the index with `python design/tools/layout.py` when a board was added or its `$preview` size changed, and publish.
