// Theme gate (AGENTS.md §5 Theme, ADR-26): no raw colour outside src/styles/tokens.css, and
// nothing that needs 'unsafe-inline' styles. ESLint enforces the same for component styles and
// style attributes with better positions; this check also covers stylesheets.
//   - hex colours and colour functions anywhere in .css, .html and .ts files;
//   - CSS named colours in value position in .css files and in [style.*] bindings (red, white, …;
//     transparent, currentColor and inherit name no colour and stay allowed);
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

const HEX = /#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})\b/i;
const FUNCTION = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(/i;
const INLINE_STYLE = /\sstyle\s*=\s*["']/i;
// A whole word: not part of an identifier such as --sk-red or .sk-chip--white, and not a function (tan()).
const NAMED_COLOUR = new RegExp(String.raw`(?<![\w-])(?:${NAMED.split(' ').join('|')})(?![\w-]|\s*\()`, 'i');
const STYLE_BINDING = /\[style\.[\w.-]+\]\s*=\s*"([^"]*)"|\[style\.[\w.-]+\]\s*=\s*'([^']*)'/g;

// The values of the declarations on a line of CSS: what follows a colon, up to the end of the
// declaration. Selectors (a:hover{…}) pass through here as well and hold no colour names.
const cssValues = (line) => [...line.matchAll(/:([^;{}]*)/g)].map((m) => m[1]).join(' ');

const problems = [];
let files = 0;
let inComment = false;
for (const file of walk(src)) {
  const name = relative(root, file).replaceAll('\\', '/');
  if (name === 'frontend/src/styles/tokens.css') continue;
  files++;
  const css = name.endsWith('.css');
  inComment = false;
  readFileSync(file, 'utf8')
    .split('\n')
    .forEach((raw, i) => {
      let line = raw;
      if (css) {
        // comments name colours freely
        if (inComment) {
          const end = line.indexOf('*/');
          if (end < 0) return;
          line = line.slice(end + 2);
          inComment = false;
        }
        line = line.replace(/\/\*.*?\*\//g, '');
        const start = line.indexOf('/*');
        if (start >= 0) {
          line = line.slice(0, start);
          inComment = true;
        }
      }
      // `color-mix(in oklch, var(--sk-warn) 35%, transparent)` mixes tokens; it names a colour space, not a colour.
      const code = line.replace(/color-mix\(in [a-z]+,/gi, 'color-mix(');
      if (HEX.test(code) || FUNCTION.test(code.replace(/color-mix\(/gi, 'mix(')))
        problems.push(`${name}:${i + 1}: colour literal; use a --sk-* token`);
      if (css) {
        // font names and urls are strings, not colours
        const named = cssValues(code.replace(/"[^"]*"|'[^']*'|url\([^)]*\)/g, '')).match(NAMED_COLOUR);
        if (named) problems.push(`${name}:${i + 1}: named colour "${named[0]}"; use a --sk-* token`);
      } else {
        for (const binding of code.matchAll(STYLE_BINDING)) {
          const named = (binding[1] ?? binding[2]).match(NAMED_COLOUR);
          if (named)
            problems.push(`${name}:${i + 1}: named colour "${named[0]}" in a style binding; use a --sk-* token`);
        }
        if (INLINE_STYLE.test(code)) problems.push(`${name}:${i + 1}: style attribute; use a class or [style.prop]`);
      }
    });
}

if (files === 0) {
  console.error('styles: not measured: no files under frontend/src');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`styles: ${p}`);
  process.exit(1);
}
console.log(`styles: ok (${files} files without colour literals, named colours or style attributes)`);
