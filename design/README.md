# Design System & Theme

Rationale: [ADR-26](../docs/DECISIONS.md). Requirements: `REQ-CUST-GOV-022`, `REQ-CUST-GOV-023`, `REQ-TECH-RPC-012`, `REQ-TECH-RPC-008`. Frontend rules: [FRONTEND-AND-UX](../docs/architecture/FRONTEND-AND-UX.md).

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
4. **Rules warn, people decide** ([ADR-23](../docs/DECISIONS.md)): one warning pattern (`sk-banner` + reason field + *Trotzdem …* button); overridden records carry an *Override* chip.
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
| `--sk-accent` · `--sk-on-accent` · `--sk-accent-soft` | Highlights (new, automatic) |
| `--sk-ok` · `--sk-warn` · `--sk-danger` (+ `-soft`) | Status |
| `--sk-focus` · `--sk-shadow-1` · `--sk-shadow-2` | Focus ring · elevation |
| `--sk-fs-xs … --sk-fs-3xl` | 12 · 14 · 16 · 18 · 22 · 28 · 36 px × text-size setting |

Spacing 4 · 8 · 12 · 16 · 24 · 40 px. Corners: control `--sk-r`, card `+4px`, sheet `+8px`. Icons: one inline SVG sprite, 24-unit grid, stroke 1.8, `currentColor`.

## 5. Primitives

`sk-btn` (`--primary`, `--ghost`, `--danger`, `--icon`, `--block`) · `sk-input` + `sk-label` · `sk-seg` (segmented choice, `aria-pressed`) · `sk-switch` · `sk-card` · `sk-sheet` · `sk-banner` (warning/override) · `sk-toast` · `sk-chip` (`--primary`, `--accent`, `--ok`, `--warn`, `--danger`) · `sk-rank` (`--soft`, `--auto`) · `sk-meter` · `sk-avatar` · `sk-logo` · `sk-topbar` · `sk-nav` (phone) · `sk-side` (desktop) · `sk-table` · `sk-row` (list row / selectable row).

Shells: phone = 56 px top bar + content + 64 px bottom nav (destinations come from the enabled features); desktop = 220 px sidebar + content, master–detail where a board needs it.

## 6. Reference Screens

| Board | Shows | Journey steps |
| :--- | :--- | :--- |
| `Main` | Tokens, type, shape, all primitives in both schemes | — |
| `ThemeStudio` | Admin: presets, hue, intensity, accent, corners, font, logo, live preview, contrast check | `UJ-11.S7`, `UJ-11.E7` |
| `Appearance` | User: scheme, high contrast, text size, language | `UJ-11.S8` |
| `Login` | Magic link, Microsoft/Google, language switch, test-build badge | `UJ-01.S1`, `UJ-01.S2` |
| `Wishes` | Student ranks modules; missing prerequisite goes to the office | `UJ-02.S2`, `UJ-02.E4`, `UJ-13.S2` |
| `MyModules` | Parent/student: week view, published modules, *Eigenmodul*, epoch progress | `UJ-02.S2`, `UJ-02.S3`, `UJ-13.S2` |
| `TeacherModule` | Teacher: participant list, PDF/CSV | `UJ-13.S2`, `UJ-13.S3` |
| `AllocationBoard` | Office: result tiles, warnings, modules with capacity, move with override reason | `UJ-02.S2`, `UJ-02.S5`, `UJ-13.S2` |
| `Catalog` | Office: six epochs, wish window, module offerings | `UJ-02.S5`, `UJ-13.S2` |

Sample data is synthetic (*Freie Schule Aare*, the personas). UI copy on the boards is `de-CH` (always `ss`).

## 7. Changing the Design

1. Edit `project/sk.css` and the affected board(s); republish the canvas (same URL) so users can review it.
2. After the users agree, port the change to `tokens.css` / the primitives and update the screenshots through the journey tests.
3. A new screen for a later feature gets a board first, built only from existing tokens and primitives; a new primitive needs a line in §5.
