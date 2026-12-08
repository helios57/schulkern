# Frontend & UX

Rationale: [ADR-04, ADR-12, ADR-13, ADR-15, ADR-23, ADR-24, ADR-26](../DECISIONS.md). Requirements: `REQ-TECH-RPC-004`–`012`, `REQ-TECH-SYS-004`. Visual design: [design/README.md](../../design/README.md).

## 1. Stack

Angular 22: standalone, zoneless, signals and Signal Forms, Vitest browser mode. **One lazy route tree per feature**; the shell builds its navigation from `WhoAmI` (enabled features × roles), so a disabled feature ships no menu entry and its chunk is never fetched. State lives in small per-feature `@Injectable` stores (`signal`/`computed`, `rpcSignal()`). No UI library: about 10 own primitives (`sk-btn`, `sk-card`, `sk-dialog`, `sk-sheet`, `sk-table`, …), one SVG sprite, OKLCH CSS tokens (`< 15 KB` CSS). **Styles are one global stylesheet** ported from `sk.css`: no component `styles`, `inlineCritical: false`, no `style` attributes (dynamic values through `[style.prop]`), so the CSP keeps `style-src 'self'` ([AGENTS.md §5](../../AGENTS.md)). The project is set up from the NgGoRPC repository's `demo-app` (Angular 22, Vitest, TypeScript 6.0).

## 2. Layout (320 px First)

| Breakpoint | Width | Shell |
| :--- | :--- | :--- |
| mobile | 320–699 px | 56 px top bar (child switcher / role), bottom bar with up to 5 destinations (the office has five) |
| tablet | 700–1023 px | 72 px icon rail, large touch toggles (kitchen, bus, care); the week planner keeps its day tabs until its container is 900 px wide; lists open their detail as an own view |
| desktop | ≥ 1024 px | 220 px sidebar, master-detail (enrolment overview, coach list, reconciliation, reviews) |

Pointer Events only; native `<dialog>`; `aria-live` for connection state and toasts. Targets, inputs and WCAG level: [AGENTS.md §5](../../AGENTS.md).

## 3. Design System & Theme ([ADR-26](../DECISIONS.md))

The source of truth is [`design/project/sk.css`](../../design/project/sk.css) (tokens and primitives) with [design/README.md](../../design/README.md); the Angular styles are a port of it.

- **Three layers:** (1) five theme values `--sk-h` (brand hue), `--sk-c` (intensity), `--sk-ah` (accent hue), `--sk-r` (corners), `--sk-font`; (2) semantic tokens (`--sk-bg`, `--sk-surface`, `--sk-text`, `--sk-primary`, `--sk-ok`, …) derived from them in `tokens.css`; (3) components, which use only semantic tokens. CI rejects raw colour literals outside `tokens.css`.
- **School theme (admin, `REQ-CUST-GOV-022`):** stored in `school_settings.theme`. `GET /theme.css` (~1 KB, `ETag`) sets the five values on `:root`. The defaults in `tokens.css` are declared inside `@layer sk-defaults`; `/theme.css` is unlayered, so it wins whatever the order of the two links, and the theme adds no inline style or script. `SchoolThemeChanged` makes every client swap the link: live, no reload. The login page, emails and PDFs use the same logo and primary colour (converted to sRGB on the server). The logo is stored as PNG: the Theme Studio rasterises an uploaded SVG in the browser, the server re-encodes the PNG and serves it at `GET /logo.png`.
- **Contrast by construction:** lightness is fixed per token role; the admin picks hue and intensity only. On save the server computes WCAG contrast for both schemes (text ≥ 4.5:1, controls ≥ 3:1) and adjusts lightness if a colour would fail. It never rejects a colour ([ADR-23](../DECISIONS.md)).
- **Personal appearance (every user, `REQ-CUST-GOV-023`):** scheme (device / light / dark), high contrast (≥ 7:1), text size (100 / 112 / 125 %) as `data-scheme`, `data-contrast`, `data-text` on `<html>`. Stored in `users.appearance` with the language in `users.preferred_locale` (follows the user across devices; `users.appearance_version` lets a client drop an older live change `AppearanceChanged`) and mirrored in `localStorage` (`sk.prefs`); a small external boot script (`public/boot.js`) applies the mirror before first paint, and the login page's language switch writes only the mirror. A demo session keeps its choice in `auth_sessions.demo_appearance`, because the demo visitors share a persona's account. Paired devices keep their own setting.
- **Fonts:** Inter by default, or the system font, or Atkinson Hyperlegible; self-hosted subsets ≤ 60 KB each (never Google Fonts: the CSP allows only `'self'`), and only the chosen one is loaded. Until slice K2 adds the Inter file the shell uses the system font.

## 4. Locales & Formats

- `de-CH` (default), `fr-CH`, `it-CH`, `en`, all four complete in v1 ([ADR-15](../DECISIONS.md)); `users.preferred_locale` also governs emails, PDFs and QR-bill labels.
- **Mechanism:** a small signal-based translation service with one JSON dictionary per feature and locale, loaded lazily with the feature (no `@angular/localize`; the locale can change at runtime). Emails and PDFs use Go catalogs. CI checks that every key exists in all four locales. Keys are typed: the compiler derives the key union from the `de-CH` dictionaries (one line per dictionary in `core/i18n/keys.ts`), so an unknown key fails the build.
- Swiss formats in every locale: `CHF 1'250.00` from integer Rappen, `dd.MM.yyyy`, 24-hour times, weeks start Monday, `Europe/Zurich`.

## 5. Warnings & Overrides ([ADR-23](../DECISIONS.md))

`warnings[]` render as an inline banner in the form or card that caused them (no dialog, no shared sheet): the rule's owner sees a required reason field and a *Trotzdem …* button that resends the same command (same `idempotency_key`); others see the action that sends the request to the rule's owner (the office; in `epochs` the student's coach or the offering's teacher), which stores an override request ([PROTO §4](PROTO-CONTRACTS.md)). Overridden records show an *Override* badge with the reason on hover/tap. Enrolment warnings in `epochs` need no override: the warning is shown on the offering before the tap, the sheet takes an optional note, and the enrolment is saved as *wartet auf Entscheid* (§7).

## 6. PWA & Caching

- **Installable** via a manifest. iOS onboarding explains *Add to Home Screen*, needed for Web Push and for the storage exemption on bus tablets ([ADR-12, ADR-13](../DECISIONS.md)).
- **Service worker** caches only hashed static assets, never `/auth`, `/api`, `/ical`, `/theme.css` or the socket.
- **`core/offline-vault`:** encrypted IndexedDB with a non-extractable in-memory key, scoped to a trip or event window, rebuildable from the server; idempotent commands sync on reconnect. Used by `bus` (`MUST`) and evacuation/excursion lists (`SHOULD`).

## 7. Cross-Cutting UI

- **Role switcher:** multi-role users switch views; each view has its own stores.
- **Step-up sheet:** an interceptor catches `STEP_UP_REQUIRED`, prompts for TOTP or passkey, and retries the same command.
- **Notification list:** a bell in the header with the unread count, live. The list shows each notice with what changed (before → after), who did it, the optional message and the time, and links to its subject; opening an entry marks it read (`REQ-CUST-COMM-005`; who is told: [PROFILES §3](../user-profiles/PROFILES.md)). The texts arrive rendered by the server in the user's language, so the shell needs no feature dictionary for them. A command that will tell other people says so before saving (*"11 Einschreibungen: Alle werden informiert."*) and offers the optional message field.
- **Alert banner:** emergencies and missing-child alerts (`role="alert"`) stay on every route until acknowledged.
- **Printing (owner, 2026-12-08: everything printable):** official documents (reports, certificates, control sheet, week plans, the module catalogue) are server PDFs, A4 portrait. Every other screen prints, or saves as PDF, from the browser through one `@media print` block in the global stylesheet (`REQ-TECH-RPC-013`): A4 portrait, no navigation, buttons, feedback button or other controls, a header with the screen title, the school name and the print date, content at full width, table rows not split across pages, links as plain text; no inline style, so the CSP stays strict.
- **Lists keep their place:** a list's search text and filters live in the route's query parameters, and the scroll position is restored, so *back* from a detail page returns to the same row with the same search and filters. First used by *Module suchen* (`REQ-CUST-ACAD-008`); every later list follows it. The document does not scroll, only `.sk-main` does, so the scroll position lives in `.sk-main.scrollTop`: the shell resets it to 0 and moves focus to `<main tabindex="-1">` (unless focus is already inside it) on a navigation to a new path (a change of query parameters only keeps both), and a list that needs its place restores `.sk-main.scrollTop` itself.
- **Device mode:** paired tablets show only their scope view, with *Sign in personally* for anything else.
- **Week views:** `epochs` has its own *My week* view, so it works without `comm`; the merged child calendar (all `CalendarSource`s) ships with `comm`.
- **`epochs` screens** ([ADR-27](../DECISIONS.md), boards in [`design/`](../../design/README.md)), all built on one week grid component (weekdays × `time_windows`; one column per day on a phone):
  - *Meine Module* (teacher): own modules with their offerings per epoch, each with its state (`DRAFT`, `RELEASED`), enrolments vs. places and the number of pending decisions. Actions: *Modul erstellen*, *Für Epoche anbieten*, *Aus letzter Epoche übernehmen*, *Freigeben*.
  - *Modul erstellen*: one short form with title, subject, kind, weekly hours and description; the code is generated. Completion criteria, learning goals (a list of up to 15 lines that can be added, removed and reordered) and additional information sit in a collapsed *Mehr zum Modul* section, rules (grade range, modules attended before, agreement) in a collapsed *Regeln* section. Saving offers *Für Epoche anbieten* as the next step.
  - *Für Epoche anbieten*: epoch, then weekday and window(s) picked on the week grid or *ohne feste Zeit*; the topic of the epoch, group, room, second teacher, pass mark, minimum and maximum are optional. *Als Entwurf speichern* or *Freigeben*; a released offering appears live for students. The same form changes a released offering, also when students are enrolled: before saving it states how many enrolments are affected and how many plans get a clash, and takes an optional short message for the notification.
  - *Epoch plan* (student, guardian, coach on behalf) with two views of the same plan:
    - *Week planner*: pick released offerings per window, kind and workload on every card, optional alternative for limited offerings.
    - *Module suchen*: the epoch's released offerings as a list with a text search (module, topic, subject, teacher) and filter chips (subject, weekday, kind, *passt in meine freien Zeitfenster*, *Plätze frei*). Each row has one action: *Einschreiben*, *Platz anfragen* (offering with a maximum) or *Eingeschrieben* → *Entfernen* (during the window at once, with a toast that offers *Rückgängig*).
    - Both show a rule, clash or window warning on the offering before the tap, the enrolment state (*wartet auf Entscheid*, `REQUESTED`, `CONFIRMED`, `REJECTED` with the comment), the running workload against the target band with pending enrolments as *offen*, and *Submit*. The offering page has the second action *Schnuppern* (trial participation, `REQ-CUST-ACAD-021`); a trial is marked *Schnuppern* wherever the enrolment is shown and offers *Regulär einschreiben*.
  - *My week*: the confirmed timetable with states (`PENDING`, `REQUESTED`, `WAITLISTED`), self modules and the closing week marked.
  - *Pending decisions* (*Offene Entscheide*; in *Meine Module* for own offerings and in the coach list for own coachees): student, offering, warnings, the student's note; *Annehmen* (comment optional) or *Zurückweisen* (comment required). The same two verbs decide a request and a self module; a plan is decided with *Bestätigen* / *Zurückgeben*.
  - *Coach list*: coachees with plan state, workload vs. band, pending decisions and open requests; confirm or change a plan.
  - *Enrolment overview* (office): per offering requests vs. places, draw result and waitlist, under-filled offerings with *Cancel*, move with reason.
  - *Catalog* (office): all modules and offerings of an epoch in every state, by weekday and window; filter by subject, kind and teacher; the same forms as the teacher's. *Module importieren* (school admin) is the catalog import (`REQ-CUST-ACAD-022`) in the three steps of the roster import: files, dry run with counts and issues, commit and report.
  - *Participant list* (teacher): participants per offering, CSV/PDF, and at the end of the epoch the completion sheet per participant (status, assessment date, percent required and achieved, assignments, second attempt, a three-level rating per learning goal, comment). Students open the same sheet read-only from *Meine Abschlüsse*, guardians from the child's *Modulabschlüsse*.
  - *Selbstreflexion* (student, or a guardian for a child without a login; `REQ-CUST-ACAD-020`): per enrolled module the learning goals with a three-level self-rating and three short answers before the assessment, a short review after it; the completion sheet shows it next to the teacher's rating.
  - *Auswertung* (student, guardian; `REQ-CUST-ACAD-019`): pick an epoch or the school year. The epoch report shows class, coach and band, WS enrolled vs. completed, the modules (a table, cards on a phone) with status, percentages and comment, the self modules, the summary by subject and the coach's remark; the year report shows the epochs, the school-year totals, the subjects and all modules. A *vorläufig* badge lists the open completions. *PDF* downloads the server PDF. No chart library; the view updates live.
  - *Auswertungen* (coach; the school admin for any coach): the coachees per epoch or school year with WS enrolled, WS completed, band, modules not completed and the *unter dem Ziel* badge. A row opens the student's report, where the coach edits the remark. *Gruppenübersicht als PDF* and *Alle Berichte als PDF*.
- **Test instance** ([ADR-25](../DECISIONS.md)): when `WhoAmI` reports `SCHULKERN_ENV=test`, every route shows a *Feedback* button (note, route, build ID, locale, viewport, and an image the tester may attach). It is the same build that ships to production, where the button and its service are off.
- **Selectors:** `data-e2e="<area>.<component>.<action>"` on every interactive element; tests never select by CSS class or translated text. The same tests produce the screenshot gallery (default locale on every build, the other three nightly).
