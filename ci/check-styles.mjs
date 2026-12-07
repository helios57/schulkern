// Theme gate (AGENTS.md §5 Theme, ADR-26): no raw colour outside src/styles/tokens.css, and
// nothing that needs 'unsafe-inline' styles. ESLint enforces the same for component styles and
// style attributes with better positions; this check also covers stylesheets.
//   - hex colours and colour functions anywhere in .css, .html and .ts files;
//   - CSS named colours and system colours (red, white, Canvas, ButtonText, …; transparent,
//     currentColor and inherit name no colour and stay allowed)
//       · in the value of a CSS declaration, read up to its `;` also across lines,
//       · in [style.*], [style] and [ngStyle] bindings (also the object form {color: 'red'}),
//       · in the colour attributes of SVG and HTML (fill, stroke, stop-color, …), bound or not,
//       · as a quoted string in a .ts file ('red'), wherever it ends up;
//   - style attributes in templates.
// tokens.css is exempt: it is generated from design/project/sk.css, and the `generated` gate fails
// when it differs from what the port script writes, so a hand edit cannot hide there.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const src = join(root, 'frontend', 'src');

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== 'gen') yield* walk(path);
    } else if (/\.(css|html|ts)$/.test(entry.name)) yield path;
  }
}

// CSS Color Module Level 4, named colours (without transparent and currentColor).
const NAMED =
  'aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue blueviolet brown burlywood ' +
  'cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue darkcyan darkgoldenrod darkgray ' +
  'darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid darkred darksalmon darkseagreen ' +
  'darkslateblue darkslategray darkslategrey darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey dodgerblue ' +
  'firebrick floralwhite forestgreen fuchsia gainsboro ghostwhite gold goldenrod gray green greenyellow grey honeydew ' +
  'hotpink indianred indigo ivory khaki lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan ' +
  'lightgoldenrodyellow lightgray lightgreen lightgrey lightpink lightsalmon lightseagreen lightskyblue lightslategray ' +
  'lightslategrey lightsteelblue lightyellow lime limegreen linen magenta maroon mediumaquamarine mediumblue ' +
  'mediumorchid mediumpurple mediumseagreen mediumslateblue mediumspringgreen mediumturquoise mediumvioletred ' +
  'midnightblue mintcream mistyrose moccasin navajowhite navy oldlace olive olivedrab orange orangered orchid ' +
  'palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum powderblue purple ' +
  'rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown seagreen seashell sienna silver skyblue ' +
  'slateblue slategray slategrey snow springgreen steelblue tan teal thistle tomato turquoise violet wheat white ' +
  'whitesmoke yellow yellowgreen';
// CSS Color Module Level 4, system colours and the deprecated ones browsers still map to them.
// They are colours the page does not control: outside the tokens they break the theme and the contrast.
const SYSTEM =
  'accentcolor accentcolortext activetext buttonborder buttonface buttontext canvas canvastext field fieldtext ' +
  'graytext highlight highlighttext linktext mark marktext selecteditem selecteditemtext visitedtext ' +
  'activeborder activecaption appworkspace background buttonhighlight buttonshadow captiontext inactiveborder ' +
  'inactivecaption inactivecaptiontext infobackground infotext menu menutext scrollbar threeddarkshadow threedface ' +
  'threedhighlight threedlightshadow threedshadow window windowframe windowtext';
// System colour names that are also everyday words; as a bare quoted string in TypeScript
// ('menu', 'canvas') they mean something else. In a CSS value or a colour attribute they count.
const EVERYDAY = new Set(['background', 'canvas', 'field', 'highlight', 'mark', 'menu', 'scrollbar', 'window']);

const HEX = /#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})\b/i;
const FUNCTION = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(/i;
const INLINE_STYLE = /\sstyle\s*=\s*["']/i;
const words = (list) => list.split(' ').join('|');
// A whole word: not part of an identifier such as --sk-red, .sk-chip--white or .red, and not a function (tan()).
const whole = (list) => new RegExp(String.raw`(?<![\w.#-])(?:${words(list)})(?![\w-]|\s*\()`, 'i');
const NAMED_COLOUR = whole(NAMED);
const SYSTEM_COLOUR = whole(SYSTEM);
// Properties whose value names something else: an area, an animation, a font, a property that
// changes. `grid-area: menu` and `transition: background .2s` hold no system colour.
const NAMING_PROPERTY =
  /^(?:grid-(?:area|row|column|template)|animation|transition|will-change|font|counter-|view-transition|container|anchor|position-anchor|(?:-webkit-|-moz-)?appearance|cursor|content|display|list-style)/i;
// The first colour name in a value: a named colour anywhere, a system colour unless the property names things.
const colourIn = (value, property = '') => {
  const named = value.match(NAMED_COLOUR);
  const system = NAMING_PROPERTY.test(property) ? null : value.match(SYSTEM_COLOUR);
  return !system || (named && named.index <= system.index) ? named : system;
};
const QUOTED_NAME = new RegExp(
  String.raw`(["'\`])\s*(${words(NAMED)}|${words(
    SYSTEM.split(' ')
      .filter((w) => !EVERYDAY.has(w))
      .join(' '),
  )})\s*\1`,
  'gi',
);
// [style.color]="…", [style]="…", [ngStyle]="…", in a template or as a host binding ('[style.color]': '…').
const STYLE_BINDING = /\[(?:style(?:\.([\w-]+)[\w.-]*)?|ngStyle)\]["']?\s*[=:]\s*(?:"([^"]*)"|'([^']*)'|`([^`]*)`)/g;
// fill="…", [attr.fill]="…", stop-color='…' and the other attributes that take a colour.
const COLOUR_ATTRIBUTE =
  /(?<![\w-])(?:\[attr\.)?(fill|stroke|stop-color|flood-color|lighting-color|color|bgcolor)\]?["']?\s*[=:]\s*(?:"([^"]*)"|'([^']*)'|`([^`]*)`)/gi;
// A CSS declaration: property, colon, value up to the end of the declaration, also across lines.
// Selectors (a:hover{…}) pass through here as well and hold no colour names.
const DECLARATION = /([\w-]+)\s*:([^;{}]*)/g;

// Comments name colours freely. They are blanked, not cut, so that positions stay.
const blank = (text) => text.replace(/[^\n]/g, ' ');
const withoutCssComments = (text) => text.replace(/\/\*[\s\S]*?\*\//g, blank);
const lineOf = (text, index) => text.slice(0, index).split('\n').length;

const problems = [];
let files = 0;
for (const file of walk(src)) {
  const name = relative(root, file).replaceAll('\\', '/');
  if (name === 'frontend/src/styles/tokens.css') continue;
  files++;
  const css = name.endsWith('.css');
  const raw = readFileSync(file, 'utf8');
  const text = css ? withoutCssComments(raw) : raw;
  const report = (index, message) => problems.push(`${name}:${lineOf(text, index)}: ${message}`);

  text.split('\n').forEach((line, i) => {
    // `color-mix(in oklch, var(--sk-warn) 35%, transparent)` mixes tokens; it names a colour space, not a colour.
    const code = line.replace(/color-mix\(in [a-z]+,/gi, 'color-mix(');
    if (HEX.test(code) || FUNCTION.test(code.replace(/color-mix\(/gi, 'mix(')))
      problems.push(`${name}:${i + 1}: colour literal; use a --sk-* token`);
    if (!css && INLINE_STYLE.test(code))
      problems.push(`${name}:${i + 1}: style attribute; use a class or [style.prop]`);
  });

  if (css) {
    for (const declaration of text.matchAll(DECLARATION)) {
      // font names and urls are strings, not colours
      const value = declaration[2].replace(/"[^"]*"|'[^']*'|url\([^)]*\)/g, blank);
      const named = colourIn(value, declaration[1]);
      if (named)
        report(
          declaration.index + declaration[0].length - declaration[2].length + named.index,
          `named colour "${named[0]}"; use a --sk-* token`,
        );
    }
    continue;
  }

  for (const binding of text.matchAll(STYLE_BINDING)) {
    const named = colourIn(binding[2] ?? binding[3] ?? binding[4], binding[1]);
    if (named) report(binding.index, `named colour "${named[0]}" in a style binding; use a --sk-* token`);
  }
  for (const attribute of text.matchAll(COLOUR_ATTRIBUTE)) {
    const named = colourIn(attribute[2] ?? attribute[3] ?? attribute[4]);
    if (named)
      report(
        attribute.index,
        `named colour "${named[0]}" in the attribute ${attribute[1]}; use a class with a --sk-* token (or currentColor)`,
      );
  }
  if (name.endsWith('.ts') && !name.endsWith('.spec.ts')) {
    for (const quoted of text.matchAll(QUOTED_NAME))
      report(quoted.index, `named colour "${quoted[2]}" as a string; use a class with a --sk-* token`);
  }
}

if (files === 0) {
  console.error('styles: not measured: no files under frontend/src');
  process.exit(2);
}
if (problems.length) {
  for (const p of [...new Set(problems)]) console.error(`styles: ${p}`);
  process.exit(1);
}
console.log(`styles: ok (${files} files without colour literals, named or system colours or style attributes)`);
