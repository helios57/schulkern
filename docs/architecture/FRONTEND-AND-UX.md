# Frontend & UX

Rationale: [ADR-04, ADR-12, ADR-13, ADR-15, ADR-23, ADR-24, ADR-26](../DECISIONS.md). Requirements: `REQ-TECH-RPC-004`–`012`, `REQ-TECH-SYS-004`. Visual design: [design/README.md](../../design/README.md).

## 1. Stack

Angular 22: standalone, zoneless, signals and Signal Forms, Vitest browser mode. **One lazy route tree per feature**; the shell builds its navigation from `WhoAmI` (enabled features × roles), so a disabled feature ships no menu entry and its chunk is never fetched. State lives in small per-feature `@Injectable` stores (`signal`/`computed`, `rpcSignal()`). No UI library: about 10 own primitives (`sk-btn`, `sk-card`, `sk-dialog`, `sk-sheet`, `sk-table`, …), one SVG sprite, OKLCH CSS tokens (`< 15 KB` CSS).

## 2. Layout (320 px First)

| Breakpoint | Width | Shell |
| :--- | :--- | :--- |
| mobile | 320–428 px | 56 px top bar (child switcher / role), bottom nav with up to 4 destinations |
| tablet | 429–1023 px | 72 px icon rail, large touch toggles (kitchen, bus, care) |
| desktop | ≥ 1024 px | 220 px sidebar, master-detail (enrolment overview, coach list, reconciliation, reviews) |

Pointer Events only; native `<dialog>`; `aria-live` for connection state and toasts. Targets, inputs and WCAG level: [AGENTS.md §5](../../AGENTS.md).

## 3. Design System & Theme ([ADR-26](../DECISIONS.md))

The source of truth is [`design/project/sk.css`](../../design/project/sk.css) (tokens and primitives) with [design/README.md](../../design/README.md); the Angular styles are a port of it.

- **Three layers:** (1) five theme values `--sk-h` (brand hue), `--sk-c` (intensity), `--sk-ah` (accent hue), `--sk-r` (corners), `--sk-font`; (2) semantic tokens (`--sk-bg`, `--sk-surface`, `--sk-text`, `--sk-primary`, `--sk-ok`, …) derived from them in `tokens.css`; (3) components, which use only semantic tokens. CI rejects raw colour literals outside `tokens.css`.
- **School theme (admin, `REQ-CUST-GOV-022`):** stored in `school_settings.theme`. `GET /theme.css` (~1 KB, `ETag`) sets the five values on `:root` and is linked before the app CSS, so the theme adds no inline style or script. `SchoolThemeChanged` makes every client swap the link: live, no reload. The login page, emails and PDFs use the same logo and primary colour (converted to sRGB on the server).
- **Contrast by construction:** lightness is fixed per token role; the admin picks hue and intensity only. On save the server computes WCAG contrast for both schemes (text ≥ 4.5:1, controls ≥ 3:1) and adjusts lightness if a colour would fail. It never rejects a colour ([ADR-23](../DECISIONS.md)).
- **Personal appearance (every user, `REQ-CUST-GOV-023`):** scheme (device / light / dark), high contrast (≥ 7:1), text size (100 / 112 / 125 %) as `data-scheme`, `data-contrast`, `data-text` on `<html>`. Stored in `users.appearance` (follows the user across devices) and mirrored in `localStorage`; a small external boot script applies the mirror before first paint. Paired devices keep their own setting.
- **Fonts:** Inter by default, or the system font, or Atkinson Hyperlegible; self-hosted subsets ≤ 60 KB each, and only the chosen one is loaded.

## 4. Locales & Formats

- `de-CH` (default), `fr-CH`, `it-CH`, `en`, all four complete in v1 ([ADR-15](../DECISIONS.md)); `users.preferred_locale` also governs emails, PDFs and QR-bill labels.
- **Mechanism:** a small signal-based translation service with one JSON dictionary per feature and locale, loaded lazily with the feature (no `@angular/localize`; the locale can change at runtime). Emails and PDFs use Go catalogs. CI checks that every key exists in all four locales.
- Swiss formats in every locale: `CHF 1'250.00` from integer Rappen, `dd.MM.yyyy`, 24-hour times, weeks start Monday, `Europe/Zurich`.

## 5. Warnings & Overrides ([ADR-23](../DECISIONS.md))

One shared `sk-warning` sheet renders `warnings[]`: the rule's owner sees *Override* with a required reason field and resends the same command (same `idempotency_key`); others see *Send to the office* (in `epochs`: *Send to my coach*), which stores an override request ([PROTO §4](PROTO-CONTRACTS.md)). Overridden records show an *Override* badge with the reason on hover/tap.

## 6. PWA & Caching

- **Installable** via a manifest. iOS onboarding explains *Add to Home Screen*, needed for Web Push and for the storage exemption on bus tablets ([ADR-12, ADR-13](../DECISIONS.md)).
- **Service worker** caches only hashed static assets, never `/auth`, `/api`, `/ical`, `/theme.css` or the socket.
- **`core/offline-vault`:** encrypted IndexedDB with a non-extractable in-memory key, scoped to a trip or event window, rebuildable from the server; idempotent commands sync on reconnect. Used by `bus` (`MUST`) and evacuation/excursion lists (`SHOULD`).

## 7. Cross-Cutting UI

- **Role switcher:** multi-role users switch views; each view has its own stores.
- **Step-up sheet:** an interceptor catches `STEP_UP_REQUIRED`, prompts for TOTP or passkey, and retries the same command.
- **Alert banner:** emergencies and missing-child alerts (`role="alert"`) stay on every route until acknowledged.
- **Printing:** always the server PDF (A4 portrait), never browser print CSS.
- **Device mode:** paired tablets show only their scope view, with *Sign in personally* for anything else.
- **Week views:** `epochs` has its own *My week* view, so it works without `comm`; the merged child calendar (all `CalendarSource`s) ships with `comm`.
- **`epochs` screens** ([ADR-27](../DECISIONS.md), boards in [`design/`](../../design/README.md)), all built on one week grid component (weekdays × `time_windows`; one column per day on a phone):
  - *Epoch plan* (student, guardian, coach on behalf): pick offerings per window, kind and workload on every card, running workload against the target band, optional alternative for limited offerings, warnings via `sk-warning`, *Submit*.
  - *My week*: the confirmed timetable with states (`REQUESTED`, `WAITLISTED`), self modules and the closing week marked.
  - *Coach list*: coachees with plan state, workload vs. band and open requests; confirm or change a plan.
  - *Enrolment overview* (office): per offering requests vs. places, draw result and waitlist, under-filled offerings with *Cancel*, move with reason.
  - *Catalog*: offerings by weekday and window, filter by subject, kind and grade.
  - *Participant list* (teacher): participants per offering, CSV/PDF, completion entry at the end of the epoch.
- **Test instance** ([ADR-25](../DECISIONS.md)): when `WhoAmI` reports `SCHULKERN_ENV=test`, every route shows a *Feedback* button (note, route, build ID, locale, viewport, and an image the tester may attach). It is the same build that ships to production, where the button and its service are off.
- **Selectors:** `data-e2e="<area>.<component>.<action>"` on every interactive element; tests never select by CSS class or translated text. The same tests produce the screenshot gallery (default locale on every build, the other three nightly).
