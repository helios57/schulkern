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
- Events: `onClick="{{ handler }}"`, `onChange="{{ handler }}"` with functions from `renderVals()`. State: `this.state` in the constructor (`constructor(props){ super(props); this.state = {…}; }`) and `this.setState`.
- Lists: `<sc-for list="{{ items }}" as="it" hint-placeholder-count="3">…{{ it.title }}…</sc-for>`. Per-item handlers are attached in `renderVals()` (`items.map(x => ({...x, pick: () => this.setState(...)}))`).
- Branches: `<sc-if value="{{ flag }}" hint-placeholder-val="{{ true }}">…</sc-if>`. There is no else: compute both flags.
- The script is classic JS: `class Component extends DCLogic`, no imports, no TypeScript, no `innerHTML`. `data-props` is single-quoted JSON.
- Links between boards: `<a href="Other.dc.html">`. Style the `<a>` itself as a button (`class="sk-btn"`); never nest a `<button>` in a link.
- Icons: inline stroke SVG with `class="sk-i" viewBox="0 0 24 24" aria-hidden="true"`; never emoji.

## 4. Shell and role menus

The brand block and menu markup are identical on every screen of a role (copy from an existing board). Labels are short so they fit the phone bottom bar; at most five entries.

| Role | Menu (label → board) |
| :--- | :--- |
| Student / guardian | Start → `MyWeek` · Module → `Planner` (week plan) and `Browse` (search and enrol), joined by two tab links · Konto → `Account` |
| Teacher / coach | Start → `TeacherWeek` · Coachees → `CoachPlans` · Module → `Modules` (own modules; create, offer for an epoch, release; participants in `TeacherModule`) · Konto → `Account` |
| Office / school admin | Übersicht → `Dashboard` · Personen → `People` · Module → `Catalog` · Exporte → `Exports` · Einstellungen → `SettingsSchool` (the bottom bar shows the short label "Schule": `<span class="sk-only-desk">Einstellungen</span><span class="sk-only-phone">Schule</span>`) |

Mark the current entry with `aria-current="page"`.

## 5. Mobile first and best practice

1. **Design the phone layout first**, then let it widen. Use the responsive helpers in `sk.css`, not fixed widths: `sk-cols` (wrapping columns: children get `flex: <grow> 1 <min-width>px; min-width: 0`), `sk-pagehead` (title + actions), `sk-actions`, `sk-fieldrow` (1 → 2 columns), `sk-kv` (label/value list), `sk-table sk-table--cards` (table on desktop, cards on phones; every `<td>` needs `data-label`), `sk-only-phone` / `sk-only-desk` (only when the two layouts truly differ, as in the planner's week grid).
2. **No horizontal scrolling at 320 px.** Long tables use `sk-table--cards`; grids use `repeat(auto-fit, minmax(…, 1fr))`.
3. **Semantics:** landmarks (`header`, `nav`, `main`, `aside`, `section` with `aria-label`), exactly one `h1`, real `<button>`, `<a href>`, `<label for>` + `<input id>`, `<fieldset><legend>` for groups, `<table>` with `<th>`, lists as `ul`/`ol`.
4. **Forms:** one column on phones; label above the field; `sk-help` for hints; errors as `sk-error` text next to the field plus `aria-invalid="true"`; correct `type`, `autocomplete` and `inputmode`; 16 px inputs; the primary action last (or first in `sk-pagehead` on wide screens); destructive actions separated and never primary.
5. **Targets ≥ 44 px, visible focus (`:focus-visible` is in `sk.css`), contrast via tokens only:** never write a colour literal; use `var(--sk-*)`.
6. **Status is icon + word**, never colour alone (`sk-chip--ok|warn|danger|primary|accent`).
7. **Rules warn, people decide (ADR-23, ADR-27):** enrolling always works. A module rule that is not met, an occupied time window or a closed enrolment window shows as a warning; the action reads *Trotzdem einschreiben* and the enrolment gets the chip *Wartet auf Entscheid* until the teacher or coach accepts or rejects it (*Annehmen* / *Zurückweisen* with a comment). Other soft rules show an `sk-banner` with a reason field and a *Trotzdem …* button for the owner of the rule. No dead ends, no disabled primary buttons without an explanation.
8. **Live and feedback:** live data carries the `sk-live` dot; saving shows an inline `role="status"` text or an `sk-toast`; empty lists use `sk-empty` with the next action.
9. **Copy:** `de-CH` (always `ss`, never the sharp s), short, addressed with *du* for students and guardians and neutral imperative for staff. Dates `dd.MM.yyyy`, 24-hour times, `1,5 WS`.
10. **Calendar export:** every timetable view offers *Kalender exportieren*: `.ics herunterladen` (one-time file) and *Kalender abonnieren* (private feed link, with *Link erneuern*).

## 6. Sample data

Synthetic only: *Spiel-Schule*, the personas in [PROFILES.md](../docs/user-profiles/PROFILES.md) (Nora Keller OS 8, parent Mirjam Keller, coach/teacher Lukas Meier, …) and invented names. Epoch 2 = 26.10.–18.12.2026, enrolment 28.09.–09.10.2026, closing week 14.–18.12. Time windows: Mon/Tue/Thu 08:30, 09:45, 11:00, 13:30, 14:45 (60 min); Wed/Fri 08:45, 10:00, then coaching at 11:00. Modules and Nora's plan: see `Planner.dc.html`. Never use data of a real school or person.

## 7. Registering a board

Add both files to `project/canvas.json` (`boards` + `order`; desktop entry with `"expand": "fill"`, phone entry 390 × 844, `"is_interactive": true` when handlers exist) and a row to the screen table in [README.md](README.md) with the journey steps it shows. Then republish the canvas.

## 8. Looking at the result

Boards must be looked at before they are handed over. With a Chrome that was started with `--remote-debugging-port=9222` and is signed in to claude.ai:

```bash
node design/tools/shot.mjs "https://claude.ai/artifact/GSm4XCAcXxqHWVFanRvW2L#artboard-<Name>" out.png 1600 1000
```

The script opens the canvas focused on that board in a new tab, saves a screenshot and closes the tab. Check both boards of a screen (`<Name>` and `<Name>Phone`): nothing clipped or overlapping, no horizontal scroll, readable in light and dark (Tweaks).
