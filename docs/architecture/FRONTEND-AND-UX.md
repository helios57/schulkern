# Frontend & UX

Rationale: [ADR-04, ADR-12, ADR-13, ADR-15, ADR-24](../DECISIONS.md). Requirements: `REQ-TECH-RPC-004`–`011`, `REQ-TECH-SYS-004`.

## 1. Stack

Angular 22: standalone, zoneless, signals and Signal Forms, Vitest browser mode. **One lazy route tree per feature**; the shell builds its navigation from `WhoAmI` (enabled features × roles), so a disabled feature ships no menu entry and its chunk is never fetched. State lives in small per-feature `@Injectable` stores (`signal`/`computed`, `rpcSignal()`). No UI library: about 10 own primitives (`sk-btn`, `sk-card`, `sk-dialog`, `sk-sheet`, `sk-table`, …), one SVG sprite, OKLCH CSS tokens (`< 15 KB` CSS).

## 2. Layout (320 px First)

| Breakpoint | Width | Shell |
| :--- | :--- | :--- |
| mobile | 320–428 px | 56 px top bar (child switcher / role), bottom nav with 4 destinations |
| tablet | 429–1023 px | 72 px icon rail, large touch toggles (kitchen, bus, care) |
| desktop | ≥ 1024 px | 220 px sidebar, master-detail (allocation board, reconciliation, reviews) |

Pointer Events only; native `<dialog>`; `aria-live` for connection state and toasts; light/dark plus a 1-tap high-contrast mode (`>= 7:1`). Targets, inputs and WCAG level: [AGENTS.md §5](../../AGENTS.md).

## 3. Locales & Formats

- `de-CH` (default), `fr-CH`, `it-CH`, `en`, all four complete in v1 ([ADR-15](../DECISIONS.md)); `users.preferred_locale` also governs emails, PDFs and QR-bill labels.
- Swiss formats in every locale: `CHF 1'250.00` from integer Rappen, `dd.MM.yyyy`, 24-hour times, weeks start Monday, `Europe/Zurich`.

## 4. Warnings & Overrides ([ADR-23](../DECISIONS.md))

One shared `sk-warning` sheet renders `warnings[]`: staff who may override see *Override* with a required reason field and resend the same command (same `idempotency_key`); others see *Send to the office*. Overridden records show an *Override* badge with the reason on hover/tap.

## 5. PWA & Caching

- **Installable** via a manifest. iOS onboarding explains *Add to Home Screen*, needed for Web Push and for the storage exemption on bus tablets ([ADR-12, ADR-13](../DECISIONS.md)).
- **Service worker** caches only hashed static assets, never `/auth`, `/api`, `/ical` or the socket.
- **`core/offline-vault`:** encrypted IndexedDB with a non-extractable in-memory key, scoped to a trip or event window, rebuildable from the server; idempotent commands sync on reconnect. Used by `bus` (`MUST`) and evacuation/excursion lists (`SHOULD`).

## 6. Cross-Cutting UI

- **Role switcher:** multi-role users switch views; each view has its own stores.
- **Step-up sheet:** an interceptor catches `STEP_UP_REQUIRED`, prompts for passkey or TOTP, and retries the same command.
- **Alert banner:** emergencies and missing-child alerts (`role="alert"`) stay on every route until acknowledged.
- **Printing:** always the server PDF (A4 portrait), never browser print CSS.
- **Device mode:** paired tablets show only their scope view, with *Sign in personally* for anything else.
- **Test builds** ([ADR-25](../DECISIONS.md)): a *Feedback* button on every route (note + automatic screenshot, route, build, locale, viewport). Not compiled into production builds.
- **Selectors:** `data-e2e="<area>.<component>.<action>"` on every interactive element; tests never select by CSS class or translated text. The same tests produce the screenshot gallery.
