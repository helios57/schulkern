# Design System & Theme

Rationale: [ADR-26](../docs/DECISIONS.md) (theme), [ADR-27](../docs/DECISIONS.md) (epoch modules). Requirements: `REQ-CUST-GOV-022`, `REQ-CUST-GOV-023`, `REQ-TECH-RPC-012`, `REQ-TECH-RPC-008`. Frontend rules: [FRONTEND-AND-UX](../docs/architecture/FRONTEND-AND-UX.md).

## 1. Sources

| What | Where |
| :--- | :--- |
| Tokens and primitives (**source of truth**) | [`project/sk.css`](project/sk.css) |
| Reference screens (markup + sample data) | `project/*.dc.html`, laid out by `project/canvas.json` |
| Rendered canvas for review | <https://claude.ai/artifact/GSm4XCAcXxqHWVFanRvW2L> (private to the owner; share from the page) |

The Angular app ports `sk.css` to `frontend/src/styles/tokens.css` + the `sk-*` primitives and must stay visually identical to the boards. Boards load Inter from Google Fonts for preview only; the app self-hosts its fonts.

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
| School theme | Administrator | `--sk-h` brand hue (0–360) · `--sk-c` intensity (subtle `.05`, normal `.11`, strong `.16`) · `--sk-ah` accent hue · `--sk-r` corners (sharp `3px`, soft `10px`, round `18px`) · `--sk-font` (Inter, system, Atkinson Hyperlegible) · logo + short name · default scheme | `school_settings.theme` → `GET /theme.css` |
| Personal appearance | Every user | `data-scheme` (`light`, `dark`; "device" resolves via `prefers-color-scheme`) · `data-contrast` (`normal`, `high`) · `data-text` (`100`, `112`, `125`) · language | `users.appearance`, mirrored locally for the first paint |

- **Contrast by construction:** lightness is fixed per token role, so any hue keeps WCAG AA (text ≥ 4.5:1, controls ≥ 3:1; high contrast ≥ 7:1). The server re-checks the computed colours and nudges lightness if needed; it never rejects a colour.
- **Presets:** Aare (220 / .11 / 70, default), Wald (155 / .10 / 60), Beere (355 / .13 / 200), Schiefer (255 / .05 / 70), Terrakotta (40 / .12 / 220), Violett (300 / .12 / 85).
- **Reach:** app, login page, emails (logo + button colour) and PDFs (logo + rule colour, converted to sRGB on the server).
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

`sk-btn` (`--primary`, `--soft` for a second-rank positive action such as *Annehmen*, `--ghost`, `--flush` for a ghost button used as a text link, `--danger`, `--icon`, `--block`) · `sk-input` + `sk-label` · `sk-seg` (segmented choice, `aria-pressed`) · `sk-switch` · `sk-card` · `sk-sheet` · `sk-banner` (warning/override) · `sk-toast` · `sk-chip` (`--primary`, `--accent`, `--ok`, `--warn`, `--danger`) · `sk-rank` (`--soft`, `--auto`) · `sk-meter` · `sk-avatar` · `sk-logo` · `sk-topbar` · `sk-nav` (phone) · `sk-side` (desktop) · `sk-table` · `sk-row` (list row / selectable row) · `sk-row--info` (note on the primary tint) · `sk-slot` (one time window in a week grid: `--pending`, `--study`, `--free`, `--empty`, `--warn`).

Layout and data helpers: `sk-cols`, `sk-pagehead`, `sk-actions` (`--fill`: buttons share the row on wide screens too), `sk-fieldrow`, `sk-kv` (label/value list), `sk-table--cards` (table → cards on phones; a `td` without `data-label` gets no label), `sk-stack` (chips stacked in a cell: right-aligned on cards, left-aligned in the table), `sk-tabs` (sub-navigation of a section, current link with `aria-current="page"`), `sk-steps`, `sk-empty`, `sk-only-phone` / `sk-only-desk`. Phone bands: `sk-pin-top` (slim status band pinned under the top bar, e.g. the WS meter in `Planner` and `Browse`) and `sk-pin-bottom` (the primary action pinned above the bottom bar, e.g. *Plan einreichen*, *Einschreiben*); from 700 px both are ordinary blocks.

Communication: `sk-notice-line` (effect line before a primary action whose saving tells other people, followed by the optional message field; rule in [AUTHORING §5](AUTHORING.md)) · `sk-bell` + `sk-bell-count` (bell with the unread count in the brand block of every signed-in shell).

Figures: `sk-stat` on an `sk-card` (key-figure tile: `sk-over` label, `sk-stat-value` + unit, optional chip, hint line) · `sk-bar` (`--sm`) with `sk-bar-track` (planned or enrolled), `sk-bar-fill` (done) and an optional `sk-bar-tick` (target), always next to the label and the numbers as text · `sk-legend` with `sk-key` (`--track`, `--tick`). PDF boards (`ReportPdf`, `ReportYearPdf`) keep their own black-ink styles.

Shells (one markup, three tiers; container query on the canvas, media query in the app): phone < 700 px = 56 px top bar + content + 64 px bottom nav (destinations come from the enabled features; short labels); tablet 700–1023 px = 72 px icon rail; desktop ≥ 1024 px = 220 px sidebar with the signed-in person at its foot (`sk-me`). The avatar in the top bar is the account menu (`sk-acct`: name, role, *Konto*, *Darstellung*, *Abmelden*, other roles). On desktop the same menu opens upward from the person block at the foot of the sidebar. The week grid of the planner appears from 900 px (`sk-only-wide` / `sk-until-wide`, day tabs below); master and detail sit side by side only from 1024 px (`sk-split`, `sk-from-desk` / `sk-below-desk`: below it list, then detail with a back link). In the app only `.sk-main` scrolls; the brand, the menu and the person block stay in place (from 700 px a fixed sidebar; on phones the top bar and bottom navigation). The bottom bar and pinned bands add `env(safe-area-inset-bottom)`.

More primitives: spacing and radius tokens (`--sk-space-1…8`, `--sk-r-card`, `--sk-r-sheet`), `sk-vstack`, `sk-cluster`, `sk-grow`; `sk-list` (compact list: title, one meta line, status right; rows may be links; `data-unread`, `sk-dot`), `sk-chiprow` (one scrolling row of filter chips on phones), `sk-vh-phone` (heading kept for assistive technology only on phones), `sk-sysbar` (the one system banner: connection, session), `sk-skeleton` (loading). The segmented control marks the chosen option with tint + ring; buttons and segments may wrap (no `nowrap`), so long labels and other languages fit at 320 px. Also: `sk-table--compact` (with `sk-table--cards`: on phones a row is the title plus one wrapping meta line), `sk-vh` (visually hidden; the shell's persistent live region), `sk-account-label` / `sk-account-sep` (role switcher *Ansicht* in the account menu when a person has several roles).

**Boards and the application:** boards may carry inline `style` attributes for one-off geometry; the application has none (strict CSP, one global stylesheet ported from `sk.css`). Dynamic geometry (grid position, meter width) is set through class + custom property bindings or `<progress>`.

### Components to build (Angular)

| Component | Boards | Variants |
| :--- | :--- | :--- |
| Shell (brand, bell, account menu, navigation) | all signed-in | student 3, teacher 4, office 5 entries; bottom bar, rail, sidebar; bare (`Login`, `LoginSent`, `Invite`, `Totp`; the routes `/login/totp` and `/account/second-factor`, which a staff session reaches before its second factor, use it too); the account menu summary names its owner in a visually hidden text (`sk-vh`), not an `aria-label`, which axe flags as `label-content-name-mismatch` next to the visible initials |
| Page head | most | over-line, title, chips, actions, back link |
| Button | all | primary, soft, ghost, flush, danger, icon, block; link as button |
| Field | forms | text, select, auto-growing textarea, number, search, time, text date `dd.MM.yyyy`, percent; help, error (`aria-invalid` + `aria-describedby`) |
| Message field + effect line | every form that tells others | who is told, *Nachricht dazu (freiwillig)* |
| Segmented control | many | toggle, navigation links, with icon, three-level rating, day tabs with count |
| Switch, checkbox | few | — |
| Chip | most | neutral, primary, accent, ok, warn, danger; always icon + word for a status |
| Card, sheet | most | — |
| Warning banner (override) | 15 | plain; with reason field and *Trotzdem …* |
| Decision card | `TeacherWeek`, `TeacherModule`, `CoachPlans`, `OfferingDetail` | open, accepted, rejected; trial; request (removal, place over the maximum) |
| Toast | several | plain, with *Rückgängig* |
| System banner, skeleton, error and not-found states | `Main` | connection lost / back, session expired, loading, server error |
| Workload band | `Planner`, `Browse`, `CoachPlans`, `SelfModuleReview` | pinned on phone; hint line |
| Meter, value bar, legend, stat tile | reports, lists | places, progress; bar with target tick |
| Week grid | `Planner`, `MyWeek`, `CoachPlans`, `TeacherWeek`, `OfferingEdit`, `TimeWindows` | choose (radio group per window with *Frei lassen*, info button, warning sheet), read (codes on phones + day list), pick, preview; cell states chosen, pending, study, free, empty, warn, covered, fixed |
| Option row | `Planner`, `ModuleEdit`, `OfferingInfo`, `Classes`, `Requests` | radio, pressed |
| Compact list / data table | lists | list on phones, table on desktop; cards variant |
| Key/value list, steps, file drop, empty state, collapse | several | — |
| Filter chips | `Browse` | dropdown, toggle; one scrolling row on phones |
| Offering card, module card (one block per offering, epoch control), coachee row, notice row, completion row + sheet, rule row | `Browse`; `Modules`; `CoachPlans`; `Notifications`; `TeacherModule`; `ModuleEdit`, `OfferingInfo` | — |
| Calendar export | `MyWeek`, `TeacherWeek`, `Account` | file, subscription, renew |
| Child switcher, language switch, section tabs | guardian views; `Login`, `Appearance`; people section, student *Start* | — |
| Person picker | `OfferingEdit`, `Classes`, `OfferingDetail` | a `<select>` (about 55 students) |
| Not drawn | — | step-up sheet (uses the sheet + field components) |

## 6. Reference Screens

Every board is a screen of the app: each action, state and warning on it is asserted by at least one journey step (`REQ-TECH-QA-003`), and every step names its boards as `(screens: …)`. The table lists the steps per board; the last column names the step that also runs at 390 px (the *Phone* board of the screen). The check in [AGENTS.md §8](../AGENTS.md) keeps table, boards and journeys in step.

| Board | Shows | Journey steps | Also at 390 px |
| :--- | :--- | :--- | :--- |
| `Main` | Tokens, type, shape, all primitives in both schemes | — (design system, no user flow) | — |
| `Login` | Sign-in link, password, Microsoft/Google, language switch, test-build chip | `UJ-01.S2`, `UJ-01.S6`, `UJ-01.S7`, `UJ-01.S12`, `UJ-01.E1`, `UJ-01.E10`, `UJ-01.E11`, `UJ-11.S9`, `UJ-11.S14`, `UJ-11.S18`, `UJ-11.S19`, `UJ-11.S20`, `UJ-11.S21`, `UJ-11.E20`, `UJ-13.E4`, `UJ-17.S19`, `UJ-17.S21` | `UJ-01.S6` |
| `LoginSent` | States: link sent (resend, limit), link opened (scanner-safe confirm), link expired; the confirmation of a further sign-in address (to be drawn in slice 1D.13) | `UJ-01.S6`, `UJ-01.S9`, `UJ-01.E1`, `UJ-01.E6`, `UJ-01.E7`, `UJ-17.S10`, `UJ-11.S19`, `UJ-11.E20` | `UJ-01.S6` |
| `Invite` | Invitation: who invites, role, children or class, language; choice of the next sign-in method | `UJ-01.S1`, `UJ-01.S2`, `UJ-01.S3`, `UJ-01.S5`, `UJ-01.S7`, `UJ-01.E8`, `UJ-01.E11`, `UJ-11.S14` | `UJ-01.S5` |
| `Totp` | Second factor: set-up, then the recovery codes shown once after activation (a view of this board, not yet drawn), challenge, wrong code, recovery code, step-up | `UJ-01.S3`, `UJ-01.S8`, `UJ-01.S9`, `UJ-01.S10`, `UJ-01.E9`, `UJ-11.S2`, `UJ-11.S12`, `UJ-11.E12`, `UJ-11.E21`, `UJ-18.S5`, `UJ-18.S7`, `UJ-18.S11`, `UJ-18.E4` | `UJ-01.S8` |
| `Home` | Core start page of an installation without `epochs`: a guardian sees the child overview (class, class teacher, coach), everyone else a short start with notifications and account; on the demo instance with the *Demo* marker and *Rolle wechseln* | `UJ-01.S5`, `UJ-13.S11`, `UJ-17.S8`, `UJ-17.S49` |
| `Account` | Profile, sign-in methods, further sign-in addresses with their confirmation (to be drawn in slice 1D.13) and linked Google and Microsoft accounts with *Entfernen* (to be drawn in slice 1D.14), devices and sessions, notification choices, calendar export | `UJ-01.S7`, `UJ-04.S7`, `UJ-04.S11`, `UJ-10.E2`, `UJ-11.S1`, `UJ-11.S9`, `UJ-11.S10`, `UJ-11.S11`, `UJ-11.S12`, `UJ-11.S13`, `UJ-11.S14`, `UJ-11.S18`, `UJ-11.S19`, `UJ-11.S20`, `UJ-11.S21`, `UJ-11.E10`, `UJ-11.E11`, `UJ-11.E19`, `UJ-11.E20`, `UJ-11.E21`, `UJ-11.E22`, `UJ-17.E7` | `UJ-11.S1` |
| `Notifications` | Everyone: notification list behind the bell in the header (unread count; what changed before → after, who did it, the optional message, time; link to the subject; read state) | `UJ-02.S16`, `UJ-11.S17`, `UJ-11.E13`, `UJ-11.E14`, `UJ-11.E18`, `UJ-18.S5`, `UJ-17.E42`, `UJ-17.S72`, `UJ-17.E48` | `UJ-11.S17` |
| `Appearance` | User: scheme, high contrast, text size, language, preview | `UJ-11.S8`, `UJ-11.S13`, `UJ-11.E9`, `UJ-17.S21`, `UJ-17.E22`, `UJ-17.S74` | `UJ-11.S8` |
| `ThemeStudio` | Admin: presets, hue, intensity, accent, corners, font, default scheme, logo, preview, contrast check | `UJ-11.S7`, `UJ-11.S15`, `UJ-11.E7`, `UJ-11.E8`, `UJ-11.E16` | `UJ-11.S15` |
| `Demo` | Demo instance only (`SCHULKERN_DEMO=1`): *Demo ausprobieren* with one profile per role (name, role), the optional link *Wie entstand Schulkern?* to the tutorial videos, *Testversion* chip; built from the components and tokens of the `Login` board | `UJ-13.S11`, `UJ-13.S12` | `UJ-13.S11` |
| `Feedback` | Test instance: feedback sheet (note, image, what is sent along), sent state | `UJ-13.S4`, `UJ-13.S9`, `UJ-13.S10`, `UJ-13.E6` | `UJ-13.S4` |
| `Dashboard` | Office: what needs attention, quick links, epoch phases, last audit entries | `UJ-01.S1`, `UJ-17.S1`, `UJ-17.S5`, `UJ-17.S13`, `UJ-17.S14`, `UJ-17.S16`, `UJ-17.S26`, `UJ-17.S45` | `UJ-17.S1` |
| `People` | Office: students, guardians, staff; search, filters, selection, invite, grouped class list and its print view (to be drawn in slice 1D.6) | `UJ-01.S1`, `UJ-01.E8`, `UJ-13.S1`, `UJ-17.S2`, `UJ-17.S3`, `UJ-17.S4`, `UJ-17.S7`, `UJ-17.S9`, `UJ-17.S10`, `UJ-17.S16`, `UJ-17.S22`, `UJ-17.E6`, `UJ-17.E11`, `UJ-17.S60`, `UJ-17.S61`, `UJ-17.S62`, `UJ-13.S12`, `UJ-17.S67`, `UJ-17.E36`, `UJ-17.S72`, `UJ-17.E47`, `UJ-17.S77` | `UJ-17.S2` |
| `PersonDetail` | Office: master data (every teacher: a read-only view without account, rights and actions, to be drawn in slice 2D.16), local corrections, account and invitation, guardians and rights, roles, lock, offboarding, the student's level with *Stufe ändern* and *Auf Klassenstufe zurücksetzen* (to be drawn in slice 2D.15) | `UJ-01.S4`, `UJ-01.S11`, `UJ-11.S2`, `UJ-11.S4`, `UJ-13.E1`, `UJ-17.S4`, `UJ-17.S5`, `UJ-17.S6`, `UJ-17.S7`, `UJ-17.S8`, `UJ-17.S9`, `UJ-17.S10`, `UJ-17.S15`, `UJ-17.S16`, `UJ-17.S18`, `UJ-17.S36`, `UJ-17.S49`, `UJ-17.S52`, `UJ-17.E3`, `UJ-17.E4`, `UJ-17.S58`, `UJ-17.S59`, `UJ-13.S12`, `UJ-17.S73`, `UJ-17.S74`, `UJ-17.E53`, `UJ-17.S75`, `UJ-17.S76`, `UJ-17.E54`, `UJ-17.S78`, `UJ-17.E55`, `UJ-17.E56` | `UJ-17.S4`, `UJ-17.S78` |
| `PersonEdit` | Office: edit or add a person, guardians and rights, reason for a correction of imported data, *Stufe ändern* (to be drawn in slice 2D.15) | `UJ-17.S5`, `UJ-17.S7`, `UJ-17.S8`, `UJ-17.S9`, `UJ-17.S54`, `UJ-17.E1`, `UJ-17.S58`, `UJ-17.S59`, `UJ-17.E30`, `UJ-13.S12`, `UJ-17.E36`, `UJ-17.S72`, `UJ-17.S74`, `UJ-17.S76` | `UJ-17.S5` |
| `RosterImport` | Office: roster sync in three steps (files, dry run with counts and issues, commit and report); the school's levels next to the column `grade` and a renamed class under *Ausnahme bleibt* (to be drawn in slices 1D.16 and 1D.17) | `UJ-13.S1`, `UJ-13.E1`, `UJ-17.S11`, `UJ-17.S12`, `UJ-17.S13`, `UJ-17.E2`, `UJ-17.E3`, `UJ-17.E4`, `UJ-17.E5`, `UJ-17.S71`, `UJ-17.S73`, `UJ-17.E46`, `UJ-17.E48`, `UJ-17.E51`, `UJ-17.S74` | `UJ-17.S12` |
| `Invitations` | Office: new wave with recipients and email preview, sent waves, resend, undeliverable | `UJ-17.S14`, `UJ-17.S15`, `UJ-17.S16`, `UJ-17.S22`, `UJ-17.E11` | `UJ-17.S14` |
| `Classes` | Office: classes, coaches with their coachees, move coachees; the levels of each class and, for the school admin, *Klassen bearbeiten* (to be drawn in slices 1D.16 and 1D.17) | `UJ-11.S17`, `UJ-17.S17`, `UJ-17.S18`, `UJ-17.S53`, `UJ-17.E8`, `UJ-17.S71`, `UJ-17.S72`, `UJ-17.E46`, `UJ-17.E47`, `UJ-17.E48`, `UJ-17.E49`, `UJ-17.E51`, `UJ-17.S74` | `UJ-17.S17` |
| `SettingsSchool` | Admin: school, school year and holidays, languages, sign-in, workload bands, subject colour from the palette of 12; the school's levels (*Stufen*) with their grades and the warning for grades without a level, the 13 grades with number, built-in label, own label, *Standard* and *HarmoS-Bezeichnungen*, and the classes with site, class teacher, count, levels, *Im Import*, *Archiviert* and *Wiederherstellen* (to be drawn in slices 1D.16 and 1D.17) | `UJ-01.E11`, `UJ-17.S19`, `UJ-17.S20`, `UJ-17.S21`, `UJ-17.S22`, `UJ-17.S23`, `UJ-17.S24`, `UJ-17.S50`, `UJ-17.S51`, `UJ-17.E9`, `UJ-17.E22`, `UJ-17.E26`, `UJ-17.E28`, `UJ-17.S62`, `UJ-17.S63`, `UJ-17.S69`, `UJ-17.S71`, `UJ-17.S72`, `UJ-17.S73`, `UJ-17.E46`, `UJ-17.E47`, `UJ-17.E48`, `UJ-17.E49`, `UJ-17.E50`, `UJ-17.E51`, `UJ-17.S74`, `UJ-17.E52`, `UJ-17.E53`, `UJ-17.S77` | `UJ-17.S19` |
| `TimeWindows` | Admin: weekly grid per day, add, change, copy, week preview, warning for windows in use; from two grids on the time grids per site and level with their scope and the classes they reach (*Raster hinzufügen*, *Raster entfernen*; to be drawn in slice 2D.10), the *Arten* of a grid with kind and colour (to be drawn in slice 2D.11) | `UJ-17.S24`, `UJ-17.S27`, `UJ-17.E10`, `UJ-17.E13`, `UJ-17.S69`, `UJ-17.S70`, `UJ-17.E44`, `UJ-17.E45`, `UJ-17.E50` | `UJ-17.S24` |
| `AuditTrail` | Admin, DPO: audit entries with filters and CSV export | `UJ-14.E12`, `UJ-17.S18`, `UJ-17.S25`, `UJ-17.S36`, `UJ-17.E12`, `UJ-18.E11` | `UJ-17.S25` |
| `Requests` | Office: open override requests with warnings and effect, approve or decline with a reason, decided list | `UJ-14.E4`, `UJ-17.S45`, `UJ-17.S46`, `UJ-17.E21` | `UJ-17.S45` |
| `Exports` | Office: enrolments CSV, participant lists and control sheets, calendars, export target, history | `UJ-13.S3`, `UJ-16.S26`, `UJ-17.S42`, `UJ-17.S43`, `UJ-17.S44`, `UJ-17.E19`, `UJ-17.E20`, `UJ-17.E25` | `UJ-17.S42` |
| `Epochs` | Admin: epochs of the year with states, form with overlap warning, copy offerings | `UJ-17.S28`, `UJ-17.S29`, `UJ-17.S30`, `UJ-17.S55`, `UJ-17.E14`, `UJ-17.E15`, `UJ-17.E16` | `UJ-17.S28` |
| `Catalog` | Office: offerings of an epoch by weekday and time window, filters, states and hints, reminder, *Zeitraster* from two grids on (to be drawn in slice 2D.10) | `UJ-14.S6`, `UJ-14.S16`, `UJ-14.S17`, `UJ-17.S28`, `UJ-17.S30`, `UJ-17.S31`, `UJ-17.S32`, `UJ-17.S34`, `UJ-17.S48`, `UJ-17.S68`, `UJ-17.E13`, `UJ-17.E24`, `UJ-17.E25`, `UJ-17.S69` | `UJ-17.S31` |
| `ModuleImport` | Admin: catalog import in three steps (`modules.csv` and `offerings.csv`, dry run with counts and issues, commit and report) | `UJ-17.S48`, `UJ-17.E23` | `UJ-17.S48` |
| `OfferingDetail` | Office: places, pending decisions, participants, waitlist, facts; move, over the maximum, waitlist, cancel, add several students at once, *Ganze Klasse hinzufügen* (to be drawn in slice 2D.5) | `UJ-02.S9`, `UJ-02.S16`, `UJ-16.E3`, `UJ-17.S34`, `UJ-17.S35`, `UJ-17.S37`, `UJ-17.S38`, `UJ-17.S39`, `UJ-17.S40`, `UJ-17.S41`, `UJ-17.S47`, `UJ-17.S57`, `UJ-17.E18`, `UJ-17.E29`, `UJ-17.S66`, `UJ-17.E37`, `UJ-17.E40`, `UJ-17.E43` | `UJ-17.S34` |
| `Enrolments` | Office (read-only for teachers, to be drawn in slice 2D.12): plan progress, reminder to those without a plan, limited offerings, draw preview and result, cancel an under-filled offering | `UJ-02.S5`, `UJ-02.S9`, `UJ-02.S15`, `UJ-13.S8`, `UJ-13.S10`, `UJ-15.E13`, `UJ-17.S26`, `UJ-17.S32`, `UJ-17.S40`, `UJ-17.E17`, `UJ-16.S32` | `UJ-17.S32` |
| `Modules` | Teacher: own modules with their offering state, places and pending decisions; all modules of the school; own students of the school year with CSV, subject colour and own time on the offering blocks | `UJ-02.E9`, `UJ-14.S1`, `UJ-14.S6`, `UJ-14.S7`, `UJ-14.S10`, `UJ-14.S11`, `UJ-14.S12`, `UJ-14.S14`, `UJ-14.S15`, `UJ-14.S16`, `UJ-14.S19`, `UJ-14.S23`, `UJ-14.E3`, `UJ-14.E4`, `UJ-14.E12`, `UJ-14.E14`, `UJ-14.E16`, `UJ-16.S9`, `UJ-16.S27`, `UJ-17.S47`, `UJ-14.S25`, `UJ-17.S63`, `UJ-14.E21`, `UJ-14.S26`, `UJ-14.S27`, `UJ-17.S70`, `UJ-16.S32` | `UJ-14.S19` |
| `ModuleEdit` | Teacher: module form (title, subject, kind, weekly hours, description), rules, generated code, *Zählt nicht in der Auswertung*, delete (never offered) or archive | `UJ-02.E3`, `UJ-14.S1`, `UJ-14.S2`, `UJ-14.S3`, `UJ-14.S4`, `UJ-14.S5`, `UJ-14.S9`, `UJ-14.S17`, `UJ-14.S20`, `UJ-14.S22`, `UJ-14.S23`, `UJ-14.E1`, `UJ-14.E6`, `UJ-14.E8`, `UJ-14.E10`, `UJ-14.E14`, `UJ-16.E12`, `UJ-14.E21`, `UJ-16.E17` | `UJ-14.S1` |
| `OfferingEdit` | Teacher: offer for an epoch on the mini week grid or with an own start and end time, room, places, group, second teacher, personal offering, week programme (*Wochenprogramm*, one row per school week), release with warnings, the school admin's *Lehrperson wechseln* on a saved offering, the school admin's *Angebot absagen* of an offering with enrolments, *Zeitraster* (to be drawn in slice 2D.10) and *Art* (to be drawn in slice 2D.11) | `UJ-02.E7`, `UJ-14.S6`, `UJ-14.S8`, `UJ-14.S9`, `UJ-14.S11`, `UJ-14.S12`, `UJ-14.S13`, `UJ-14.S15`, `UJ-14.S17`, `UJ-14.S18`, `UJ-14.S21`, `UJ-14.S24`, `UJ-14.E2`, `UJ-14.E5`, `UJ-14.E9`, `UJ-14.E12`, `UJ-14.E13`, `UJ-14.E16`, `UJ-17.S47`, `UJ-14.S25`, `UJ-14.E17`, `UJ-14.E18`, `UJ-14.E19`, `UJ-14.E20`, `UJ-17.E18`, `UJ-17.E43`, `UJ-14.S26`, `UJ-14.S27` | `UJ-14.S6` |
| `TeacherWeek` | Teacher: to-dos, pending decision, timetable by time window with *Zeitraster* from two grids on (to be drawn in slice 2D.10), own offerings, calendar export, *Wochenplan ansehen* (search by name; to be drawn in slice 2D.9) | `UJ-01.S13`, `UJ-16.S1`, `UJ-16.S8`, `UJ-16.S14`, `UJ-02.S3`, `UJ-16.S11`, `UJ-16.S24`, `UJ-14.S26`, `UJ-16.S31` | `UJ-16.S1` |
| `TeacherModule` | Teacher: participants with *Wochenplan* per row (to be drawn in slice 2D.9), read-only for every other teacher (to be drawn in slice 2D.12), list as CSV/PDF, control sheet as PDF (to be drawn in slice 2E.5), pending decision, module completion, individual learning goals of one participant (to be drawn in slice 2F.5) | `UJ-02.S7`, `UJ-02.S15`, `UJ-02.E4`, `UJ-14.S19`, `UJ-14.E13`, `UJ-15.S2`, `UJ-15.S27`, `UJ-15.S28`, `UJ-15.E13`, `UJ-16.S8`, `UJ-16.S9`, `UJ-16.S10`, `UJ-16.S11`, `UJ-16.S12`, `UJ-16.S21`, `UJ-16.S22`, `UJ-16.S23`, `UJ-16.S24`, `UJ-16.S26`, `UJ-16.S28`, `UJ-16.E6`, `UJ-16.E7`, `UJ-16.E11`, `UJ-16.E12`, `UJ-17.S37`, `UJ-17.S45`, `UJ-16.E16`, `UJ-16.E17`, `UJ-16.E18`, `UJ-16.E19`, `UJ-16.S31`, `UJ-16.S32`, `UJ-16.E23` | `UJ-16.S9` |
| `CoachPlans` | Coach: coachees with plan state and workload in any epoch (epoch choice; the plans of earlier school years without actions, `REQ-CUST-ACAD-040`; to be drawn in slice 2D.9), one plan as a week grid, *Andere Stufe freischalten* and *Freigeschaltet* with *Aufheben* (to be drawn in slice 2D.13), the coachee's level with *Stufe ändern* and *Auf Klassenstufe zurücksetzen* (to be drawn in slice 2D.15), the read-only *Wochenplan ansehen* of any student for every teacher (to be drawn in slice 2D.9) with *Personenseite* next to the name (to be drawn in slice 2D.16), target band, pending decision, confirm, send back, enrol on behalf, week plan and week overview as PDF (to be drawn in slice 2E.5), weekly and epoch reflections (read-only, weeks filled in), the coachee's *Mein Ziel*, read-only (to be drawn in slice 2F.4) | `UJ-02.S2`, `UJ-02.S5`, `UJ-02.S10`, `UJ-02.E6`, `UJ-14.E12`, `UJ-15.S12`, `UJ-15.S14`, `UJ-15.S28`, `UJ-15.S30`, `UJ-15.S31`, `UJ-15.S32`, `UJ-15.S35`, `UJ-15.E1`, `UJ-15.E2`, `UJ-15.E3`, `UJ-15.E11`, `UJ-16.S2`, `UJ-16.S3`, `UJ-16.S4`, `UJ-16.S5`, `UJ-16.S6`, `UJ-16.S7`, `UJ-16.S24`, `UJ-16.S25`, `UJ-16.E2`, `UJ-16.E3`, `UJ-16.E4`, `UJ-16.E10`, `UJ-17.S23`, `UJ-17.S46`, `UJ-17.S53`, `UJ-17.E17`, `UJ-17.E27`, `UJ-16.S29`, `UJ-15.S37`, `UJ-16.S30`, `UJ-16.S31`, `UJ-16.E21`, `UJ-16.E22`, `UJ-16.S33`, `UJ-16.E24`, `UJ-16.E25`, `UJ-17.E54`, `UJ-17.S78` | `UJ-16.S2`, `UJ-17.S78` |
| `SelfModuleReview` | Coach and school admin (from the student's plan, back to it): self-module proposal, effect on the workload with the warning *Zeitfenster schon belegt*, approve or ask for a revision; the student's time log | `UJ-02.S3`, `UJ-15.S23`, `UJ-15.S33`, `UJ-16.S13`, `UJ-16.E5`, `UJ-16.E20`, `UJ-17.E41` | `UJ-02.S3` |
| `CoachReports` | Coach: statistics per epoch or school year, coachee summary, remark, group and combined PDF; school admin: whole school per student or per subject, grade filter, PDF | `UJ-16.S15`, `UJ-16.S16`, `UJ-16.S17`, `UJ-16.S18`, `UJ-16.S19`, `UJ-16.S20`, `UJ-16.E9`, `UJ-17.S56` | `UJ-16.S15` |
| `Planner` | Student, guardian: epoch plan as a week planner on the student's time grid (the offerings of her grid and of the grids unlocked for her per time window, one choice; those of another grid with their real times; *Freigeschaltet* with *Aufheben* and *Andere Stufe freischalten* when the office opens the plan, to be drawn in slice 2D.13), *Entfernen* with *Rückgängig* on a choice without a fixed time, workload against the target band, submit, subject colour on the offering cards and real times of an own-time offering and its clash warning *Zeitfenster schon belegt* with the real times (built in slice 2B.9), the read-only state of a plan the coach confirmed with the hint to ask the coach (slice 2D.6) | `UJ-02.S2`, `UJ-02.S3`, `UJ-02.S16`, `UJ-13.S2`, `UJ-13.S8`, `UJ-14.S7`, `UJ-14.S11`, `UJ-14.S21`, `UJ-14.S22`, `UJ-14.E12`, `UJ-15.S1`, `UJ-15.S2`, `UJ-15.S3`, `UJ-15.S4`, `UJ-15.S10`, `UJ-15.S11`, `UJ-15.S12`, `UJ-15.S13`, `UJ-15.S14`, `UJ-15.S15`, `UJ-15.S21`, `UJ-15.S24`, `UJ-15.S25`, `UJ-15.S28`, `UJ-15.S29`, `UJ-15.S30`, `UJ-15.E5`, `UJ-15.E14`, `UJ-16.S3`, `UJ-16.S4`, `UJ-16.S5`, `UJ-16.S6`, `UJ-16.S25`, `UJ-17.S36`, `UJ-17.S40`, `UJ-17.S52`, `UJ-17.E27`, `UJ-15.E20`, `UJ-15.E22`, `UJ-14.E23`, `UJ-15.S37`, `UJ-15.E26`, `UJ-15.S36`, `UJ-17.E41`, `UJ-15.S38`, `UJ-15.S39`, `UJ-16.S33`, `UJ-17.S75`, `UJ-16.E24`, `UJ-17.S76` | `UJ-15.S1` |
| `Browse` | Student, guardian: search list with text search, filters (the filter *Art* lists the *Arten* of the student's grid), one action per offering, warnings, states, subject colour (built in slice 2B.2) and own time on the cards, *Katalog als PDF* (to be drawn in slice 2E.5), read-only with the hint on a plan the coach confirmed (slice 2D.6) | `UJ-02.S2`, `UJ-13.S8`, `UJ-14.S7`, `UJ-14.S9`, `UJ-14.S13`, `UJ-14.S18`, `UJ-14.S21`, `UJ-14.E11`, `UJ-15.S5`, `UJ-15.S6`, `UJ-15.S7`, `UJ-15.S8`, `UJ-15.S9`, `UJ-15.S11`, `UJ-15.S12`, `UJ-15.S13`, `UJ-15.S25`, `UJ-15.S26`, `UJ-15.E1`, `UJ-15.E2`, `UJ-15.E8`, `UJ-16.S7`, `UJ-17.S55`, `UJ-15.S34`, `UJ-15.E22`, `UJ-15.E23`, `UJ-14.E23`, `UJ-14.E24`, `UJ-14.E25`, `UJ-15.S37`, `UJ-15.S39`, `UJ-15.E28`, `UJ-16.S33`, `UJ-16.E24` | `UJ-15.S5` |
| `OfferingInfo` | Student, guardian: offering page with rules, places, alternative, warning, note, decision, week programme with the current week marked, subject colour (built in slice 2B.3), own time and its clash warning with the real times (built in slice 2B.9), read-only with the hint on a plan the coach confirmed (slice 2D.6) | `UJ-02.E4`, `UJ-02.E6`, `UJ-14.S2`, `UJ-14.S20`, `UJ-14.S21`, `UJ-14.S22`, `UJ-14.S24`, `UJ-15.S9`, `UJ-15.S10`, `UJ-15.S12`, `UJ-15.S22`, `UJ-15.S26`, `UJ-15.S28`, `UJ-15.S29`, `UJ-15.E1`, `UJ-15.E3`, `UJ-15.E4`, `UJ-16.S7`, `UJ-15.E20`, `UJ-15.S37` | `UJ-15.S9` |
| `SelfModule` | Student: self-module form and its states (draft, proposed, revision requested, approved; *Vorschlag entscheiden* for the coach and the school admin); time log of an approved self module (entries, totals, field errors, read-only after the completion; read-only with the hint on a plan the coach confirmed, slice 2D.6) | `UJ-02.S3`, `UJ-15.S21`, `UJ-15.S23`, `UJ-15.S33`, `UJ-15.E10`, `UJ-15.E18`, `UJ-15.E25`, `UJ-15.S37`, `UJ-17.E41` | `UJ-02.S3` |
| `MyWeek` | Student, guardian: confirmed week grid, child switcher, next modules, calendar export, week plan as PDF (to be drawn in slice 2E.5), the field *Mein Ziel* (to be drawn in slice 2F.4), subject colour (built in slice 2C.4) and own time on the blocks | `UJ-01.S13`, `UJ-02.S10`, `UJ-02.E6`, `UJ-15.S15`, `UJ-15.S16`, `UJ-15.S17`, `UJ-15.S18`, `UJ-15.S19`, `UJ-15.S21`, `UJ-15.S31`, `UJ-15.E2`, `UJ-15.E6`, `UJ-15.E11`, `UJ-16.S5`, `UJ-16.E10`, `UJ-17.S27`, `UJ-17.S37`, `UJ-17.S41`, `UJ-17.S46`, `UJ-17.S54`, `UJ-17.S57`, `UJ-15.S35`, `UJ-15.E19`, `UJ-15.E21`, `UJ-17.E38`, `UJ-15.S38`, `UJ-15.S39` | `UJ-15.S16`, `UJ-15.E27` |
| `Completions` | Student, guardian: module completions per epoch and school year | `UJ-02.S7`, `UJ-15.S17`, `UJ-15.S20`, `UJ-15.S27`, `UJ-16.S11`, `UJ-16.S12`, `UJ-16.S13`, `UJ-16.S21`, `UJ-16.S22`, `UJ-16.S23`, `UJ-16.E12` | `UJ-15.S20` |
| `SelfReflection` | Student, guardian: self-reflection for one module (three-level self-rating per learning goal, three short answers before the assessment, review after it; read-only once the completion is recorded; individual goals marked *individuell*); weekly reflection per school week and epoch reflection (three answers each, read-only after the epoch) | `UJ-15.S27`, `UJ-15.S32`, `UJ-15.E12`, `UJ-15.E15`, `UJ-16.S28`, `UJ-15.E24`, `UJ-16.E18`, `UJ-16.E17` | `UJ-15.S27` |
| `Reports` | Student, guardian: epoch report and year report on screen, provisional state, PDF export | `UJ-02.S8`, `UJ-02.S11`, `UJ-02.S12`, `UJ-02.E12`, `UJ-02.E13`, `UJ-02.E15`, `UJ-13.S8`, `UJ-14.E15`, `UJ-15.E11`, `UJ-15.E13`, `UJ-16.S16`, `UJ-16.S22` | `UJ-02.S8` |
| `ReportPdf` | Server PDF: epoch report, A4 portrait, one page | `UJ-02.S11`, `UJ-02.E13` | — (PDF) |
| `ReportYearPdf` | Server PDF: year report, A4 portrait, two pages | `UJ-02.S12` | — (PDF) |

**Week grid:** the same grid (weekdays × the windows of one time grid; the student's own grid in a view of one student) appears in `Planner` (one day at a time on the phone), `MyWeek` and `CoachPlans`; an offering that spans two windows spans two rows. Build it as one component.

Sample data is synthetic (*Spiel-Schule*, the personas). UI copy on the boards is `de-CH` (always `ss`).

**Boards to draw** (drawn before their slice starts; each then gets a row above, a `Phone` board where it has a phone step, and the journey names it in `(screens: …)` instead of *new boards*):

| Board (planned) | Shows | Journey steps |
| :--- | :--- | :--- |
| PayrollSettings | Finance, admin: rate sets per calendar year (copy last year), payday, salary account, fund member number, account mapping | `UJ-18.S1`, `UJ-18.S15`, `UJ-18.S17`, `UJ-18.S21`, `UJ-18.E6`, `UJ-18.E20` |
| StaffPay | Finance, admin: staff list with pay kind, and one person's pay profile with its history (masked IBAN and AHV number, withholding tax, allowances); the one-time import of the profiles (dry run, report) | `UJ-18.S2`, `UJ-18.S3`, `UJ-18.S8`, `UJ-18.S16`, `UJ-18.S17`, `UJ-18.S21`, `UJ-18.S22`, `UJ-18.E7`, `UJ-18.E13`, `UJ-18.E14`, `UJ-18.E15` |
| PayrollRuns | Finance, admin: runs by month with state, start a run, correction runs | `UJ-18.S4`, `UJ-18.E6` |
| PayrollRun | Finance, admin: one run: payslips per person, hours and one-off lines, warnings, totals and employer contributions, approve (admin), payment file, withholding tax list, manual payments, old → new of a correction | `UJ-18.S4`, `UJ-18.S5`, `UJ-18.S7`, `UJ-18.S8`, `UJ-18.S11`, `UJ-18.S12`, `UJ-18.S15`, `UJ-18.S23`, `UJ-18.S24`, `UJ-18.S18`, `UJ-18.S20`, `UJ-18.S21`, `UJ-18.S22`, `UJ-18.E5`, `UJ-18.E17`, `UJ-18.E18`, `UJ-18.E19`, `UJ-18.E20` |
| MyPayslips | Every paid staff member: own payslips and salary certificates (also on the phone) | `UJ-18.S6`, `UJ-18.S13`, `UJ-18.E2` |
| PayslipPdf | Server PDF: payslip, A4 portrait | `UJ-18.S6`, `UJ-18.S23` |
| SalaryCertificatePdf | Server PDF: salary certificate in the layout of form 11 with the PDF417 barcode beside field H, A4 portrait | `UJ-18.S13` |
| PayrollYearEnd | Finance, admin: year end: salary certificates, AHV annual list, insurers' list | `UJ-18.S13`, `UJ-18.S14`, `UJ-18.S19`, `UJ-18.E16` |
| ChoreList | Class teacher, admin (every teacher reads every class): chores of a class, assignment by weeks, weekly check, counts; family view of the own child's chores | `UJ-19.S1`, `UJ-19.S2`, `UJ-19.S3`, `UJ-19.S20`, `UJ-19.E1`, `UJ-19.E2`, `UJ-19.E23`, `UJ-19.E28`, `UJ-19.E29`, `UJ-19.S21` |
| PassList | Office, guardians, teachers: pass kinds, a student's passes, the list for a class on a date (CSV, PDF) | `UJ-19.S4`, `UJ-19.S5`, `UJ-19.S6`, `UJ-19.E3`, `UJ-19.E4`, `UJ-19.E32`, `UJ-19.E33` |
| CheckRounds | Office, admin, every teacher (read), guardian: plan a doctor or dentist round, entries with state, excuse, list for the visitor (state only) | `UJ-19.S7`, `UJ-19.S8`, `UJ-19.S9`, `UJ-19.E5`, `UJ-19.E7`, `UJ-19.E20`, `UJ-19.E22`, `UJ-19.E30`, `UJ-19.E34`, `UJ-19.E36` |
| LetterComposer | Secretary, admin, class teacher (own class only): write a serial letter, audience filter, preview with reach counts, send, sent report | `UJ-19.S10`, `UJ-19.S11`, `UJ-19.S13`, `UJ-19.S19`, `UJ-19.E8`, `UJ-19.E9`, `UJ-19.E11`, `UJ-19.E19`, `UJ-19.E21`, `UJ-19.E24`, `UJ-19.E26`, `UJ-19.E27` |
| LetterPdf | Server PDF: serial letters, A4 portrait, one- or two-sided; the class teacher prints the own class's letters | `UJ-19.S12`, `UJ-19.S19`, `UJ-19.E19` |
| SurveyAdmin | Admin: open and remind a survey, statements, who is missing | `UJ-19.S14`, `UJ-19.S17`, `UJ-19.E18` |
| SurveyAnswer | Student, guardian: answer an offering or coach survey once, anonymity notice | `UJ-19.S15`, `UJ-19.S17`, `UJ-19.E13`, `UJ-19.E14`, `UJ-19.E31` |
| SurveyResults | Teacher, coach, admin: results after closing, whatever the number of answers | `UJ-19.S16`, `UJ-19.S18`, `UJ-19.E15`, `UJ-19.E35` |
| DaySheet | Office, teacher: choose epoch and date, per window the students with the toggle *nicht da*, class filter, *Blockzeiten als PDF* (Phase 2, slice 2E.6) | `UJ-17.S64`, `UJ-17.S65`, `UJ-17.E32`, `UJ-17.E33`, `UJ-17.E34`, `UJ-17.E35` |
| DaySheetPdf | Server PDF: day sheet *Blockzeiten*, one row per person, one column per time window, offerings coloured by subject, notes column, A4 portrait | `UJ-17.S65`, `UJ-17.E34` |

Their names are written without backticks until the board file exists, so the checks of [AGENTS.md §8](../AGENTS.md) read only drawn boards.

## 7. Changing the Design

1. Edit `project/sk.css` and the affected board(s); republish the canvas (same URL) so users can review it.
2. After the users agree, port the change with `ci/dev.sh npm run port:css -w frontend` (`tokens.css` and `sk.css` in the app are generated; the `generated` gate fails when they differ from the port's output) and update the screenshots through the journey tests.
3. A new screen for a later feature gets a board first, built only from existing tokens and primitives; a new primitive needs a line in §5.
4. A new or changed board is finished only with its row in §6 and journey steps for every action, state and warning it shows ([AGENTS.md §6, §8](../AGENTS.md)); sample data follows the personas and the journeys' preconditions.
