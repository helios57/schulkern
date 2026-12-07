# Frontend & UX

Rationale: [ADR-04, ADR-12, ADR-13, ADR-15](../DECISIONS.md). Requirements: `REQ-TECH-RPC-004`–`011`, `REQ-TECH-SYS-004`.

## 1. Stack

Angular 22: standalone, zoneless, signals and Signal Forms, lazy routes per role area, Vitest browser-mode tests. State lives in small `@Injectable` stores (`signal`/`computed`, `rpcSignal()`). There is no UI library: about 10 own primitives (`sk-btn`, `sk-card`, `sk-dialog`, `sk-sheet`, `sk-table`, …), one SVG sprite, and OKLCH CSS tokens (`< 15 KB` CSS).

## 2. Layout (320 px First)

| Breakpoint | Width | Shell |
| :--- | :--- | :--- |
| mobile | 320–428 px | 56 px top bar (child switcher / role), bottom nav with 4 destinations |
| tablet | 429–1023 px | 72 px icon rail, large touch toggles (kitchen, bus, care) |
| desktop | ≥ 1024 px | 220 px sidebar, master-detail (allocation board, reconciliation, reviews) |

**Rules:**
- Pointer Events only.
- Tap targets `>= 44×44 px`. Inputs `>= 16 px` with `inputmode` and `autocomplete` (`one-time-code`, `webauthn`).
- Light/dark theme plus a 1-tap high-contrast mode (`>= 7:1`) for sunlight and kitchens.
- Native `<dialog>` for modals. `aria-live` for connection state and toasts.
- WCAG 2.2 AA, checked by `axe-core` on every E2E page.

## 3. Locales & Formats

- **Locales:** `de-CH` (default, always `ss`), `fr-CH`, `it-CH` and `en`, all four shipped in v1 ([ADR-15](../DECISIONS.md)). Stored in `users.preferred_locale`, which also governs emails, PDFs and QR-bill labels. French and Italian use Swiss number formats (`CHF 1'250.00`) like German.
- **Formats:** `CHF 1'250.00` from integer Rappen; dates as `dd.MM.yyyy`; 24-hour times; weeks start on Monday; school times always in `Europe/Zurich`.

## 4. PWA & Caching

- **Installable** via a manifest. iOS onboarding explains *Add to Home Screen*, which is needed for Web Push and for the storage exemption on bus tablets ([ADR-12, ADR-13](../DECISIONS.md)).
- **Service worker** caches only hashed static assets. It never caches `/auth`, `/api`, `/ical` or the socket.
- **`core/offline-vault`:** encrypted IndexedDB with a non-extractable in-memory key, scoped to a trip or event window and rebuildable from the server. Idempotent commands sync on reconnect. Used by the bus (`MUST`) and by evacuation/excursion lists (`SHOULD`).

## 5. Cross-Cutting UI

- **Role switcher:** multi-role users switch views, and each view has its own stores.
- **Step-up sheet:** an interceptor catches `STEP_UP_REQUIRED`, prompts for a passkey or TOTP, and retries the same command.
- **Alert banner:** emergencies and missing-child alerts (`role="alert"`) stay until acknowledged, on every route.
- **Printing:** always the server PDF (A4 portrait), never browser print CSS.
- **Device mode:** paired tablets show only their scope view, with a *Sign in personally* button for anything else.
- **Selectors:** `data-e2e="<area>.<component>.<action>"` on every interactive element. Tests never select by CSS class or translated text.
