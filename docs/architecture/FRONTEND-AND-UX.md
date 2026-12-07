# Frontend Architecture, Mobile-First UX, Swiss i18n & Accessibility

Ported and adapted from our proven `lernja-web` and `NgGoRPC v2.0.0` frontend standards, stripped down to pure Angular 22 Zoneless Signals with zero unnecessary dependencies.

---

## 1. Mobile-First Layout & Viewport Contract (`320 px` Canonical)

Parents reporting a sick child at `07:10`, bus drivers checking children in at a roadside stop, and kitchen staff glancing at a wall tablet all rely on compact touch screens. Every view is designed for **`320 px` (`mobile-narrow`) first** and adapts upward without horizontal scrolling:

| Breakpoint Token | Width | Shell Navigation & Layout |
| :--- | :--- | :--- |
| `--bp-mobile-narrow` | `320–375 px` | **Canonical baseline:** 56 px top bar (child switcher / role badge) + full-height content + 64 px bottom navigation bar (4 primary destinations, `>= 44×44 px` tap targets). |
| `--bp-mobile` | `376–428 px` | Single-column cards with generous spacing. |
| `--bp-tablet` | `429–1023 px` | Left 72 px icon rail (Kitchen & Bus wall/vehicle tablet optimization; oversized check-in toggles). |
| `--bp-desktop` | `1024 px+` | Expanded 220 px sidebar + multi-column master-detail views (Epoch allocation board, `camt.054` reconciliation, schedule review). |

### Interaction & Ergonomics Rules
1. **W3C Pointer Events Only:** Interactive components bind `pointerdown` / `pointerup` (never mouse-only hover affordances) so touch, stylus, and mouse share one code path.
2. **Tap Targets & iOS Input Safety:** Every button, toggle, and link enforces a **`44 × 44 CSS px`** minimum hit area (WCAG 2.5.5). All `<input>`, `<select>`, and `<textarea>` elements use `font-size >= 16px` (preventing iOS Safari forced viewport zoom), explicit `inputmode` (`numeric`, `email`, `tel`), and `autocomplete` (`one-time-code` for TOTP, `webauthn` for Passkeys).
3. **High-Contrast Outdoor & Kitchen Tablet Theme:** Built on semantic **OKLCH CSS custom properties** (`tokens.css`: `--bg`, `--surface`, `--text`, `--blue`, `--green`, `--amber`, `--red`) supporting automatic system light/dark mode plus a 1-tap **High-Contrast Daylight Mode** (`AAA` `>= 7:1` contrast) for bus drivers in direct sunlight and steamy kitchen displays.
4. **Zero External Icon or UI Libraries:** A single inline/sprite 24×24 SVG icon set (`<sk-icon name="...">`) and ~10 lightweight Angular primitives (`sk-btn`, `sk-card`, `sk-badge`, `sk-dialog`, `sk-sheet`, `sk-table`) keep total CSS `< 15 KB` gzipped.

---

## 2. Swiss Localization (`i18n`) & Formatting Rules

Swiss private schools serve multilingual local and international families across cantonal borders:

- **Supported UI Locales:**
  - **`de-CH` (Default — Swiss Standard German):** Strictly enforces Swiss orthography (**never `ß`**, always `ss`: *Strasse, grösser, schliessen, Fussgänger*).
  - **`fr-CH` (Swiss French)** and **`en` (International English)** ship with v1. **`it-CH` (Swiss Italian)** is added when a school needs it; message keys and formatting already support it ([D-15](../DECISIONS.md)).
- **Per-User Locale Persistence:** Stored on `users.preferred_locale` (`de-CH` default). Outbound notifications (Magic Links, system emails) and **generated Swiss QR-bill PDFs** (`DE` / `FR` / `IT` / `EN` payment-part labels per SIX IG 2.4!) automatically render in each recipient guardian's `preferred_locale`.
- **Canonical Swiss Formatting:**
  - **Currency:** `CHF 1'250.00` (apostrophe thousands grouping, 2 decimal places derived from integer Rappen).
  - **Dates & Times:** `dd.MM.yyyy` (`07.12.2026`), 24-hour clock (`07:45`), ISO week starting **Monday**, timezone pinned to `Europe/Zurich` for school schedules regardless of whether a parent travels abroad.

---

## 3. Progressive Web App (PWA) & Strict Cache Security

- **Installable Without App Stores:** Ships a `manifest.webmanifest` and Apple touch metadata so parents, OS students, kitchen staff, and bus drivers can install Schulkern to their home screen as a standalone app.
- **Strict Service Worker Boundary (Zero Plaintext PII in Cache):**
  - The Service Worker caches **only** content-hashed static application bundles (`*.js`, `*.css`, self-hosted fonts, SVG sprite).
  - It **never** intercepts or caches `/auth/*`, `/api/*`, `/ical/*`, or WebSocket traffic.
  - The **only** offline domain payload is the active school-bus route manifest (`REQ-TECH-SEC-007`), stored in IndexedDB encrypted with a non-extractable in-memory WebCrypto `CryptoKey` that evaporates when the tab closes, the trip finishes, or a `1008` session revocation arrives.

---

## 4. Accessibility & Deterministic E2E Selector Discipline

- **WCAG 2.2 AA & Swiss `eCH-0059 v3` Compliance:** Every PR runs `@axe-core/playwright` across mobile and desktop viewports with **zero** `critical` or `serious` violations allowed. Dialogs use native `<dialog>` focus trapping; live connection/toast banners use `aria-live="polite"`.
- **Stable `data-e2e` Contract:** Every interactive control, status badge, and list row carries a deterministic `data-e2e="<domain>.<component>.<action>"` attribute (e.g., `data-e2e="absence.form.submit"`, `data-e2e="kitchen.count.vegetarian"`). Playwright tests select exclusively via `data-e2e` and ARIA roles—never brittle CSS classes or translated label strings.

---

## 5. Cross-Cutting Frontend Primitives

- **`core/offline-vault`:** a reusable encrypted IndexedDB store with a non-extractable in-memory `CryptoKey` and window-bound lifetime (bus trips, evacuation rosters, excursion lists), plus a queue of idempotent commands that is flushed on reconnect (`REQ-TECH-RPC-010`).
- **Role switcher:** multi-role users (`TEACHER | GUARDIAN`) switch views in the top bar. Each view has its own Signal stores, so guardian data never renders in staff lists.
- **Step-up prompt:** a global interceptor catches `STEP_UP_REQUIRED`, shows the passkey/TOTP sheet in place, and retries the original command with the same `idempotency_key`.
- **Emergency banner:** emergency broadcasts and missing-child alerts render in a non-dismissible top banner (`role="alert"`) until acknowledged, on every route and in every role view.
- **Print views:** printing always downloads the server-generated A4 PDF (`REQ-TECH-SYS-009`) instead of using browser print CSS, so that layouts are identical on every device.
- **Maintenance & version banner:** driven by the event stream (`REQ-TECH-RPC-011`). Drafts of messages and forms are kept in memory or `sessionStorage` (never health data) across the automatic reload.
