# Design System & Theme

Rationale: [ADR-26](../docs/DECISIONS.md) (theme), [ADR-27](../docs/DECISIONS.md) (epoch modules). Requirements: `REQ-CUST-GOV-022`, `REQ-CUST-GOV-023`, `REQ-TECH-RPC-012`, `REQ-TECH-RPC-008`. Frontend rules: [FRONTEND-AND-UX](../docs/architecture/FRONTEND-AND-UX.md).

## 1. Sources

| What | Where |
| :--- | :--- |
| Tokens and primitives (**source of truth**) | [`project/sk.css`](project/sk.css) |
| Boards of pages not built yet (§6) | `project/*.dc.html`, laid out by `project/canvas.json`; how to draw one: [AUTHORING.md](AUTHORING.md) |
| Rendered canvas for review | <https://claude.ai/artifact/GSm4XCAcXxqHWVFanRvW2L> (private to the owner; share from the page) |

The Angular app ports `sk.css` to `frontend/src/styles/tokens.css` + the `sk-*` primitives. Boards load Inter from Google Fonts for preview only; the app self-hosts its fonts.

## 2. Principles

1. **Calm and legible:** neutral ground tinted with the brand hue, one primary action per screen, no decoration.
2. **Phone first:** every screen works at 320 px; targets ≥ 44 px; inputs 16 px.
3. **Status is never colour alone:** icon + word (`sk-chip`), and ok/warn/danger differ in lightness too.
4. **Rules warn, people decide** ([ADR-23](../docs/DECISIONS.md)): one warning pattern (`sk-banner` + reason field + *Trotzdem …* button); overridden records carry an *Ausnahme* chip.
5. **Live:** a small green dot (`sk-live`) marks live data; no spinners for pushes.

## 3. Theme Model

A theme is a handful of CSS custom properties on the `.sk` scope (`:root` in the app). Everything else is derived in CSS.

| Layer | Who | Values | Where it lives |
| :--- | :--- | :--- | :--- |
| School theme | Administrator | `--sk-h` brand hue (0–360) · `--sk-c` intensity (subtle `.05`, normal `.11`, strong `.16`) · `--sk-ah` accent hue · `--sk-r` corners (sharp `3px`, soft `10px`, round `18px`) · `--sk-font` (Inter, system, Atkinson Hyperlegible) · logo · default scheme (the short name is a school setting, `REQ-CUST-GOV-024`) | `school_settings.theme` → `GET /theme.css` |
| Personal appearance | Every user | `data-scheme` (`light`, `dark`; "device" resolves via `prefers-color-scheme`) · `data-contrast` (`normal`, `high`) · `data-text` (`100`, `112`, `125`) · language | `users.appearance`, mirrored locally for the first paint |

- **Contrast by construction:** lightness is fixed per token role, so any hue keeps WCAG AA (text ≥ 4.5:1, controls ≥ 3:1; high contrast ≥ 7:1). A Go test computes every permitted value; no colour is ever rejected.
- **Presets:** Aare (220 / .11 / 70, default), Wald (155 / .10 / 60), Beere (355 / .13 / 200), Schiefer (255 / .05 / 70), Terrakotta (40 / .12 / 220), Violett (300 / .12 / 85).
- **Reach:** app, login page, emails (logo + button colour) and PDFs (logo + rule colour, converted to sRGB on the server).
- **Logo:** in the place of the initials (`sk-logo--img`), on light ground in both schemes; without a logo the initials of the short name.
- **Live:** `SchoolThemeChanged` makes every client swap the `/theme.css` link; no reload.

## 4. Tokens

Components use only these semantic tokens. CI rejects colour literals outside `tokens.css`.

| Token | Role |
| :--- | :--- |
| `--sk-bg` · `--sk-surface` · `--sk-sunken` | Page ground · cards and bars · wells and tracks |
| `--sk-border` · `--sk-border-strong` | Hairlines · control outlines (≥ 3:1) |
| `--sk-text` · `--sk-muted` | Body · secondary text |
| `--sk-primary` · `--sk-primary-hover` · `--sk-on-primary` | Main action |
| `--sk-primary-soft` · `--sk-primary-text` | Selection ground · brand-coloured text |
| `--sk-accent` · `--sk-on-accent` · `--sk-accent-soft` · `--sk-accent-text` | Highlights (new, place requested) |
| `--sk-ok` · `--sk-warn` · `--sk-danger` (+ `-soft`) | Status |
| `--sk-focus` · `--sk-shadow-1` · `--sk-shadow-2` | Focus ring · elevation |
| `--sk-fs-xs … --sk-fs-3xl` | 12 · 14 · 16 · 18 · 22 · 28 · 36 px × text-size setting |

Spacing 4 · 8 · 12 · 16 · 24 · 40 px. Corners: control `--sk-r`, card `+4px`, sheet `+8px`. Icons: one inline SVG sprite, 24-unit grid, stroke 1.8, `currentColor`.

## 5. Primitives

`sk-btn` (`--primary`, `--soft` for a second-rank positive action such as *Annehmen*, `--ghost`, `--flush` for a ghost button used as a text link, `--danger`, `--icon`, `--block`) · `sk-input` + `sk-label` · `sk-seg` (segmented choice, `aria-pressed`) · `sk-switch` · `sk-card` · `sk-sheet` · `sk-banner` (warning/override) · `sk-toast` · `sk-chip` (`--primary`, `--accent`, `--ok`, `--warn`, `--danger`) · `sk-rank` (`--soft`) · `sk-meter` · `sk-avatar` · `sk-logo` · `sk-topbar` · `sk-nav` (phone) · `sk-table` · `sk-row` (list row / selectable row) · `sk-row--info` (note on the primary tint) · `sk-slot` (one time window in a week grid: `--pending`, `--study`, `--free`, `--empty`, `--warn`).

Layout and data helpers: `sk-cols`, `sk-pagehead`, `sk-actions` (`--fill`: buttons share the row on wide screens too), `sk-fieldrow`, `sk-kv` (label/value list), `sk-table--cards` (table → cards on phones; a `td` without `data-label` gets no label), `sk-stack` (chips stacked in a cell: right-aligned on cards, left-aligned in the table), `sk-tabs` (sub-navigation of a section, current link with `aria-current="page"`), `sk-steps`, `sk-empty`, `sk-only-phone` / `sk-only-desk`. Phone bands: `sk-pin-top` (slim status band pinned under the top bar) and `sk-pin-bottom` (the primary action pinned above the bottom bar), used where a list is long and the band must stay in reach, e.g. in the coach's plans; from 700 px both are ordinary blocks. In the planner and the search the stand card (WS meter, enrolment deadline) and the plan bar (*Plan einreichen*) are ordinary blocks that scroll with the page at every width and cover no row or control.

Communication: `sk-save-ok` / `sk-save-bad` in `sk-save-note` (what a settings card answers at its button after *Speichern*) · `sk-notice-line` (effect line before a primary action whose saving tells other people, followed by the optional message field; rule in [AUTHORING §5](AUTHORING.md)) · `sk-bell` + `sk-bell-count` (bell with the unread count in the brand block of every signed-in shell).

Search of people: every list with people has one `sk-field` with a search input above it (hint *Name, Vorname oder Klasse*, for adults *… oder Rolle*), below it as `sk-help` how many of how many while something is typed, and for nobody one `sk-row` with *Niemand gefunden.* and *Suche leeren* (`REQ-CUST-GOV-078`; the app's part is `sk-people-search`). It stands below the filters; a board that lists people without it has it all the same.

Figures: `sk-stat` on an `sk-card` (key-figure tile: `sk-over` label, `sk-stat-value` + unit, optional chip, hint line) · `sk-bar` (`--sm`) with `sk-bar-track` (planned or enrolled), `sk-bar-fill` (done) and an optional `sk-bar-tick` (target), always next to the label and the numbers as text · `sk-legend` with `sk-key` (`--track`, `--tick`). PDFs keep their own black-ink styles.

Shells (one markup, three tiers; container query on the canvas, media query in the app): phone < 700 px = 56 px top bar + content + 64 px bottom nav (destinations come from the enabled features; short labels); tablet 700–1023 px = 72 px icon rail; desktop ≥ 1024 px = 220 px sidebar with the signed-in person at its foot (`sk-me`). The avatar in the top bar is the account menu (`sk-acct`: name, role, *Konto*, *Darstellung*, *Abmelden*, other roles). On desktop the same menu opens upward from the person block at the foot of the sidebar. The week grid of the planner appears from 900 px (`sk-only-wide` / `sk-until-wide`, day tabs below); master and detail sit side by side only from 1024 px (`sk-split`, `sk-from-desk` / `sk-below-desk`: below it list, then detail with a back link). In the app only `.sk-main` scrolls; the brand, the menu and the person block stay in place (from 700 px a fixed sidebar; on phones the top bar and bottom navigation). The bottom bar and pinned bands add `env(safe-area-inset-bottom)`.

More primitives: spacing and radius tokens (`--sk-space-1…8`, `--sk-r-card`, `--sk-r-sheet`), `sk-vstack`, `sk-cluster`, `sk-grow`; `sk-list` (compact list: title, one meta line, status right; rows may be links; `data-unread`, `sk-dot`), `sk-chiprow` (one scrolling row of filter chips on phones; the row in the search wraps instead), `sk-vh-phone` (heading kept for assistive technology only on phones), `sk-sysbar` (the one system banner: connection, session), `sk-skeleton` (loading). The segmented control marks the chosen option with tint + ring; buttons and segments may wrap (no `nowrap`), so long labels and other languages fit at 320 px. Also: `sk-table--compact` (with `sk-table--cards`: on phones a row is the title plus one wrapping meta line), `sk-vh` (visually hidden; the shell's persistent live region), `sk-account-label` / `sk-account-sep` (role switcher *Ansicht* in the account menu when a person has several roles).

**Boards and the application:** boards may carry inline `style` attributes for one-off geometry; the application has none (strict CSP, linked stylesheets only: the port of `sk.css` and one per area). Dynamic geometry (grid position, meter width) is set through class + custom property bindings or `<progress>`.

### Components

The primitives are Angular components in `frontend/src/app/ui` or plain classes. Rules a new page must keep:

- **Shell:** bottom bar, rail, sidebar; more than five entries: four and *Mehr* on the phone ([AUTHORING §4](AUTHORING.md)). Bare for the pages before the sign-in and for the second factor (`/login/totp` and `/account/second-factor`, which a staff session reaches before its second factor). The account menu names its owner in a visually hidden text (`sk-vh`), not an `aria-label`, which axe flags as `label-content-name-mismatch` next to the visible initials.
- **Field:** text, select, auto-growing textarea, number, search, time, text date `dd.MM.yyyy`, percent; help, error (`aria-invalid` + `aria-describedby`). A person picker is a `<select>` (about 55 students).
- **Message field + effect line** in every form that tells others: who is told, *Nachricht dazu (freiwillig)*.
- **Decision card:** open, accepted, rejected; a trial with *Definitiv einschreiben* and *Ausschreiben* (no decision before it takes effect).
- **System banner, skeleton, error and not-found states:** connection lost / back, session expired, loading, server error (drawn on `Main`).
- **Workload band:** scrolls with the page in the planner and the search; pinned on the phone where a coach reviews; with a hint line.
- **Week grid:** choose (a radio group per window with *Frei lassen*, info button, warning sheet), read (codes on phones + day list), pick, preview; cell states chosen, pending, study, free, empty, warn, covered, fixed.
- **Filter chips** wrap on phones, so every chip stays in sight.
- **State block** (red or green, icon, heading, one sentence, the one or two buttons that follow) and **big target** (64 px button, link or row) on the safety screens and the shared tablets.
- **Step-up** uses the sheet and the field.

## 6. Boards of Pages Not Built Yet

A board is drawn only for a page the app does not have yet (owner, 2026-12-30: a second drawing of a built page has to follow every change although the app shows the same). How a built page looks and what it does say the app, its journey steps and the screenshots of the journey tests (`shot(step, screen)`: no overflow at 320 px, `axe-core`, no CSP violation).

- **Before its slice starts** the board of a new page is drawn ([AUTHORING.md](AUTHORING.md)), with a `Phone` board where the page has a phone step. It gets a row below, and the steps that show it name it as `(screens: …)`; every action, state and warning on it is asserted by at least one of them.
- **When the page is built** its board, its row and the `(screens: …)` references go in the same change.
- `ci/steps.mjs` checks it: every board on disk has a row and every row its board (but for *to draw*), a step names only boards of its own slice or of a slice it needs, and no row names a finished slice.

`Main` is the board of the tokens, the type, the shapes and all primitives in both schemes. UI copy on the boards is `de-CH`; the sample data is synthetic. The steps of a board *to draw* are Go tests in the step table of [PLAN §7](../docs/PLAN.md) until the page exists.

| Board | Built in | Shows |
| :--- | :--- | :--- |
| `PassList` (to draw) | 1D.2 | Office, guardians, teachers: pass kinds, a student's passes, the list for a class on a date (CSV, PDF) |
| `CheckRounds` (to draw) | 1D.3 | Office, admin, every teacher (read), guardian: plan a doctor or dentist round, entries with state, excuse, list for the visitor (state only) |
| `LetterComposer` (to draw) | 1D.4 | Secretary, admin, class teacher (own class only): write a serial letter, audience filter, preview with reach counts, send, sent report |
| `LetterPdf` (to draw) | 1D.5 | Server PDF: serial letters, A4 portrait, one- or two-sided; the class teacher prints the own class's letters |
| `BillingRun` | 3B.1 | Finance: start the billing of a month (invoice date, due date, instalments and open lines), a run already begun with *Entwürfe weiter prüfen*, drafts per debtor with their lines, *Neu berechnen*, issue with the effect line, issued invoices with the PDF, a further run with *0 neue Positionen* and the lines without a debtor, the first run of a school year with the carry-over and an offset credit (states *Neues Schuljahr*, *Kein Übertrag mehr*: milestone 3C), the phone menu with *Mehr* when `meals` is on too |
| `Tariffs` | 3B.1 | Finance: tariffs by class and half-days with the billable months and the sibling discount; contracts with first and last billed month, amount by hand with a reason, shares per debtor, who pays the extras, the warning for a debtor without an accepted share, *Betreuungsanteil pro Monat* and the link *Einkommenserklärungen* (milestone 3C); billing details (creditor with country, QR-IBAN, refund IBAN, `EUR` account, payment term) with their errors |
| `FamilyFinance` | 3B.1 | Guardian with `billing` (and a staff member under *Meine Rechnungen*): open amount, invoices with lines, payments, credit notes, dunning stage and PDF, credit with the payout request, instalment plan, the amount per child, statement, billing address with the building-number warning; childcare certificate, *Einkommen angeben*, the carry-over and an offset credit (states *Betreuungskosten*, *Einkommensstufe*, *Übertrag*, *Guthaben verrechnet*: milestone 3C); a debtor finance added with a reason sees the own share only (state *Nur eigener Anteil*); the first invoice of a start in the middle of the month and the final invoice with their calculation |
| `QrBillPdf` | 3B.1 | Server PDF: invoice, A4 portrait, with receipt and payment part in the measures and headings of SIX IG v2.4 (mm in the markup; the QR codes hold the printed values), German and French, `CHF` with QRR and `EUR` with SCOR, a staff meal invoice |
| `Debtor` | 3B.6 | Finance: debtors with search, one debtor with address, open balance and who is informed, the letter salutation with its proposal, *Externe Nummer* and the link *Offene Posten übernehmen* (milestone 3C), the account with invoices, payments and credit notes, the archive digest, *Gutschrift* and *Storno* (one form), no edit button; opening items *Eröffnungssaldo* (states *Eröffnungssaldo …*: milestone 3C) |
| `CreditNotePdf` | 3B.6 | Server PDF: *Gutschrift*, *Storno* and *Auszahlungsbeleg*, A4 portrait, with the invoice they belong to |
| `Payments` | 3B.7 | Finance: bank file with its report, incoming payments with their invoice, the clearing queue with proposals and *Zuordnen*, cash payment with the invoice it goes to, the duplicate warning and the excess, *Storno* of a cash payment, refunds with approval, the warning above the credit, payment file and voucher |
| `Dunning` | 3B.10 | Finance: debtors with an open balance by stage, one debtor with stage and next stage date, *Mahnsperre*, *Ratenplan* (agree, running, ended after a missed instalment), statement by notice with a link or by email with the PDF, batch print, days per stage and days of grace for instalments |
| `StatementPdf` | 3B.10 | Server PDF: statement of account and dunning letter, A4 portrait, one page per debtor, in the debtor's language with the letter salutation, one row per billed month and the total open |
| `FinanceExport` | 3B.13 | Finance: export the bookings of a month for Banana with the warning for a charge type without an account, the part that is revenue (state *Übertrag*: the carry-over is none), the batches with their digest and *Ausnahme*, the account mapping with *Kulanz*, *Gästeessen*, *Übertrag* and *Eröffnungssaldo*; read-only for the school admin |
| `FinanceOverviews` | 3C.1 | Finance (the school admin reads it): payments of a month by payment month and by service month per level and site, the planned yearly fee per level next to billed and paid, the group *Personal*, *ohne Standort* with its warning, the payments one by one, CSV and PDF |
| `FinanceOverviewPdf` | 3C.1 | Server PDF: the three overviews of a month and its payments, A4 portrait |
| `YearEnd` | 3C.2 | Finance (the school admin reads it): cut-off date proposed from the end of the fiscal year, due, paid, of which for later, open or overpaid per debtor, the deferral view, the warning and *Vorläufig* for a date in the future, CSV and PDF |
| `YearEndPdf` | 3C.2 | Server PDF: year-end report with the deferral view, A4 portrait, *vorläufig* on every page for a date in the future |
| `FinanceSettings` | 3C.2 | Finance: end of the fiscal year, age limit of the childcare certificate and the extra line for meals on it (off by default), income bands with their percentage |
| `OpeningImport` | 3C.3 | Finance: one-time import of the open items: file, dry run with counts, new rows, rows already there, errors by file, line and column, import and its report |
| `IncomeDeclaration` | 3C.5 | Guardian: tax assessment and income band, *Wird geprüft*, the decision; finance: the declarations of a year, the review with the preview of the shares, the second factor, the level set |
| `ChildcareCertificatePdf` | 3C.6 | Server PDF: childcare cost certificate of one child, calendar year and debtor in the debtor's language, A4 portrait: Mirjam with the care share only (default) and with the extra line for meals below the total, Reto and Sandra each with the own share |
| `LearningReport` | 6B.1 | Teacher: *Berichte* (list of students with learning report, year report and support plan); the learning report as draft with the sections of the template, asking a teacher for a comment, her view, release with who receives it, released with checksum, correction as a new version |
| `SupportPlan` | 6B.1 | Teacher and guardian: goals, measures, therapy slots, reviews, who may read it and that every access is logged; second factor, edit, saved, missing consent |
| `LearningReportPdf` | 6B.1 | Server PDF: learning report, A4 portrait, version and release in the footer |
| `CareRoster` | 6C.6 | Care tablet (1024 px): the group of the day, the check-out card with who may pick up and *darf allein gehen*, not on the list, waiting for and with the authorization, nobody answers, nobody comes, handed over to the police, *Ein Kind fehlt*, *Evakuation*, *Notfall* for every child with 144 first, the last two also without a network (with the way to the *Hortliste*), the allergy or the safety flag on row and card, *Nicht an … übergeben*, picked up; signed in personally: the emergency card |
| `PickupList` | 6C.6 | Guardian: who may pick up the child, add a person, *darf allein gehen* with the note for today; the ways to an early pickup and to the medication |
| `PickupRelease` | 6C.6 | School admin: the emergency authorization of a pickup in two steps (call, decide), taken, authorized, refused |
| `Printouts` | 6C.8 | Office: the outage printouts of the enabled features and what was printed today |
| `RosterPdf` | 6C.8 | Server PDF: class list of a day with who is reported absent (no reason) and boxes to tick; as *Hortliste* who may collect, allergies and what to do in an emergency, A4 portrait |
| `KitchenListPdf` | 6C.8 | Server PDF: kitchen list with counts, names, menu and consented tags, A4 portrait |
| `EmergencyCardsPdf` | 6C.8 | Server PDF: emergency cards of a class, only children with consent, A4 portrait |
| `Substitutions` | 6C.9 | School admin: set a substitution for a class, current and ended ones; the substitute: the class with allergy tags and emergency cards, the ended substitution |
| `LeaveRequest` | 7A.4 | Guardian: leave request with type, days, half-days and reason, states, partly approved with the reason, *Schnupperlehre* apart with the transition document |
| `LeaveQueue` | 7A.4 | School admin: open leave requests with the leave so far, decide each day, reason required for a refusal |
| `TransitionPdf` | 7A.4 | Server PDF: transition document (confirmation of attendance and extract of the learning report), A4 portrait |
| `PickupAnnounce` | 7A.5 | Guardian: announce an early pickup (time, person), warning for a person not on the list, announced, picked up |
| `Broadcast` | 7A.6 | School admin: emergency broadcast in three screens: what, to whom (the whole school with all staff), check in four languages and send |
| `BroadcastStatus` | 7A.6 | Office: live acknowledgements per household, who is missing with the phone, *E-Mail verzögert*, call list |
| `CallListPdf` | 7A.6 | Server PDF: households that have not acknowledged a broadcast, with the text to read out, A4 portrait |
| `Evacuation` | 7A.7 | School admin, teacher and care (also the tablet): 118 first, start a drill or an emergency (no network at the start), missing children live by group, count another group, a drill becomes an emergency, all counted, end with a child missing, after a drill too and without a network, *Im Zimmer bleiben* for a stranger in the building with a child outside or a whole group that stays outside, one alarm replacing the other, log; headcount list, offline, complete, list wiped |
| `IncidentReport` | 7A.8 | Teacher: accident report; guardian and school admin: read it, PDF for the insurance |
| `IncidentPdf` | 7A.8 | Server PDF: accident report for the insurance, A4 portrait |
| `Excursion` | 7A.9 | Teacher: start an excursion with its participants and the second factor, headcounts at departure and return, per child 144 first, then the emergency card and the phones, also offline, *Nicht an … übergeben*, a child missing, back later than planned, ended and wiped |
| `Medication` | 7A.10 | Care, signed in personally: dose due, recorded, overdue (was it given, the real time, call the family, not given), recorded twice, emergency medicine, log; guardian: medication plan with the signed authorisation, log, consent missing |
| `Volunteers` | 8A.9 | Guardian: hours of the household, shifts with places, sign up, swap, ask for a full shift; school admin: publish, enter a household over the places; finance: households below the target and draft lines |
| `Inquiry` | 9A.1 | Public, no login: inquiry form in four languages (drawn in German and French) with the privacy notice, field errors, too many inquiries, thanks and what comes next; the honeypot field is not visible |
| `Admissions` | 9A.1 | Office: pipeline by state with the capacity per level, one application with state, bookings and trial feedback, dates with their seats, waitlist; school admin: offer, extend an expired offer, full level, admitted with the points by hand, decline, deletion report |
| `Applicant` | 9A.2 | Behind the applicant link, no login: state of the application, book the information evening and a trial day, waitlist, offer with contract and acceptance per guardian, place being checked, already accepted, expired offer, decline, withdraw, link no longer valid with a new link; in the portal: sibling application and its offer |
| `TrialFeedback` | 9A.3 | Teacher: trial days assigned to her, feedback form with the school's fields and who reads it, saved, empty state |
| `ContractPdf` | 9A.4 | Server PDF: school contract in the family's language, A4 portrait, one page: entry, half-days, tariff, fee and deposit, notice period, acceptance open or with both guardians |
| `AddressChange` | 9B.1 | Guardian: a new address of the own household from a date, the warning for a house number in the street field, *Zu bestätigen* and *Bestätigt*; finance: *Familienänderungen* with the addresses to confirm (old → new, on which invoice which address stands) |
| `StudentDocuments` | 9B.3 | Office: documents of one child with version, retention label, verification code and the log of downloads and refusals; teacher: upload a document again as version 2; guardian: the documents after the exit with the last day; the page of a refused document |
| `Withdrawal` | 9B.3 | Guardian: withdraw a child with what the last day means, the request, the confirmed exit with the documents; school admin: the request with what ends and the final invoice, the checklist (done, planned, by hand) on the day and the day after |
| `ProRataInvoicePdf` | 9B.3 | Server PDF: invoice with its calculation and payment part, A4 portrait: final invoice after a withdrawal with the deposit, a deposit higher than the final invoice (credit, no payment part), a start in the middle of the month |
| `SchoolConfirmationPdf` | 9B.3 | Server PDF: *Schulbestätigung* with verification code, A4 portrait, after the exit and while the child attends |
| `DataExport` | 10A.2 | Guardian, student: request the own data export (for whom, what it contains), in progress with the day it is due, a new date with its reason, ready to download, confirm the identity |
| `Privacy` | 10A.2 | DPO: open requests with their days (amber from 25, red from 30), check (what is left out and why) and release a data export, tell a new date, decide a correction or deletion point by point and answer, the retention report, the processing register with *Bearbeiten*, PDF and CSV |
| `DataExportPdf` | 10A.2 | Server PDF: summary of a data export, A4 portrait: controller, data with purpose, origin and retention, recipients, automated decisions, what is left out and why; the pages per person |
| `PrivacyRequest` | 10A.3 | Guardian, student: ask to correct or delete data point by point, the request in progress, the answer per point with what is blocked |
| `ProcessingRegisterPdf` | 10A.4 | Server PDF: processing register, A4 portrait, one row per data category, security measures, disclosure abroad |
| `PrivacyNotice` | 10A.4 | Everybody: read and acknowledge the privacy notice at sign-in, at the first sign-in and in an open session; school admin: versions with the count of acknowledgements, a new version per language with *Was ist neu?*, the warning for a missing language |
| `YearFamily` | 11A.2d | Family: the released next school year per child with class, grade, coach, half-days and lunch, the message of the school, the enrolment that is open, a child who is not in it, one who finishes the school, one who follows later, an information-only guardian |
| `YearWeeks` | 11A.2f | Office: half-days, midday and lunch of the next school year for a whole class, one card per child beginning with today's week, *geprüft* per child and for all, saved in one step, changed by somebody else meanwhile |
| `ReEnrollment` | 11A.3 | Guardian: answer per child for the next school year, with a wish for half-days, the answer sent; school admin: open the question with its dates and possible wishes, answers in numbers, households without an answer, wishes |
| `PupilListPdf` | 11A.4 | Server PDF: pupils of one home municipality on a reference date, A4 portrait, and the sheet *Wohngemeinde unbekannt* |
| `Incident` | 11A.5 | DPO: suspected breach in four parts: end all sessions (second factor), export both audit trails for a period, templates for the authority and the families, the record of the incident |
| `Maintenance` | 11A.6 | Everybody: the maintenance banner before and during the window, *Neue Version — neu laden* with the draft kept; a file that could not be saved because the disk is full |

**Week grid:** the weekdays × the windows of one time grid are one component on every page; an offering that spans two windows spans two rows.

## 7. Changing the Design

1. **Tokens and primitives:** edit `project/sk.css`, then port it with `ci/dev.sh npm run port:css -w frontend` (`tokens.css` and `sk.css` in the app are generated; the `generated` gate fails when they differ). A new primitive needs a line in §5.
2. **A built page** changes in the app alone, together with its journey steps.
3. **A new page** gets a board first (§6), built only from existing tokens and primitives.
