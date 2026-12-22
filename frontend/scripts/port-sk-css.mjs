// Ports design/project/sk.css (the source of truth, design/README.md) to the app:
//   src/styles/tokens.css   theme values and semantic tokens (the only file with colour literals)
//   src/styles/sk.css       the sk-* primitives
// The design boards scope everything to a ".sk" frame and switch layouts with a container query;
// the app uses :root and the same breakpoints as media queries. The five values of the school theme
// (--sk-h, --sk-c, --sk-ah, --sk-r, --sk-font) are emitted in the cascade layer sk-defaults, so the
// unlayered GET /theme.css wins whatever the order of the two links (FRONTEND-AND-UX §3).
//
//   ci/dev.sh npm run port:css -w frontend     write both files (after an accepted design change,
//                                              design/README.md §7)
//   node scripts/port-sk-css.mjs --check       the gate: fail when a file differs from what the
//                                              script writes (a stale port or a hand edit)
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const source = readFileSync(join(here, '..', '..', 'design', 'project', 'sk.css'), 'utf8').replace(/\r\n/g, '\n');

const marker = '/* type */';
const cut = source.indexOf(marker);
if (cut < 0) throw new Error('port-sk-css: the "/* type */" section marker is missing in sk.css');

// The tokens apply to the page and, for a preview with other theme values (the theme studio), to any element with
// the class sk-theme-scope: a derived token takes its value where it is declared, so the scope declares them all again.
const scoped = (css) =>
  css
    .replace(/^:root\{/gm, ':root,.sk-theme-scope{')
    .replace(/^:root(\[data-[^{]+)\{/gm, (_, attributes) => `:root${attributes},.sk-theme-scope${attributes}{`);

const port = (css) =>
  css
    .replace(/^\.sk-frame\{[^}]*\}\n/m, '')
    .replace(/^\.sk\{/m, ':root{')
    .replace(/\.sk\[data-/g, ':root[data-')
    .replace(/\.sk \*,\.sk \*::before,\.sk \*::after\{/g, '*,*::before,*::after{')
    .replace(/\.sk :focus-visible/g, ':focus-visible')
    .replace(/\{\.sk \*\{/g, '{*{')
    .replace(/@container sk \(/g, '@media (');

// The school theme's five values leave the first :root block and go into the layer.
const THEME = ['--sk-h', '--sk-c', '--sk-ah', '--sk-r', '--sk-font'];
function layerTheme(css) {
  const start = css.indexOf(':root{');
  const end = css.indexOf('}', start);
  if (start < 0 || end < 0) throw new Error('port-sk-css: the first :root block is missing');
  let block = css.slice(start, end);
  const defaults = [];
  for (const name of THEME) {
    const declaration = new RegExp(`(^|[\\s;{])${name}:([^;]+);[ \\t]*`);
    const found = block.match(declaration);
    if (!found) throw new Error(`port-sk-css: the theme value ${name} is missing in the first block of sk.css`);
    defaults.push(`${name}:${found[2].trim()}`);
    block = block.replace(declaration, '$1');
  }
  // drop a line that held nothing else
  block = block.replace(/\n[ \t]+(?=\n)/g, '');
  return `@layer sk-defaults{:root{${defaults.join('; ')}}}\n` + css.slice(0, start) + block + css.slice(end);
}

const head = (what) =>
  `/* Generated from design/project/sk.css by frontend/scripts/port-sk-css.mjs. Do not edit: change the\n   design source and run the script. ${what} */\n\n`;

const tokens = scoped(layerTheme(port(source.slice(0, cut)).replace(/^\/\*[\s\S]*?\*\/\n\n/, '')));
const primitives = port(source.slice(cut));

for (const [name, css] of [
  ['tokens.css', tokens],
  ['sk.css', primitives],
]) {
  if (/\.sk[ {[:,]/.test(css) || css.includes('@container')) {
    throw new Error(`port-sk-css: ${name} still holds a .sk scope or a container query; extend the script`);
  }
}

const out = join(here, '..', 'src', 'styles');
const files = [
  [
    'tokens.css',
    head(
      'Theme values and semantic tokens; the only stylesheet that may hold colour literals. The school theme defaults sit in @layer sk-defaults, so the unlayered /theme.css wins.',
    ) +
      tokens.trimEnd() +
      '\n',
  ],
  ['sk.css', head('The sk-* primitives; they use semantic tokens only.') + primitives.trimEnd() + '\n'],
];

if (process.argv.includes('--check')) {
  let stale = false;
  for (const [name, css] of files) {
    let current = '';
    try {
      current = readFileSync(join(out, name), 'utf8').replace(/\r\n/g, '\n');
    } catch {
      // a missing file differs
    }
    if (current !== css) {
      stale = true;
      console.error(
        `port-sk-css: src/styles/${name} differs from what design/project/sk.css generates ` +
          '(a stale port or a hand edit); run: ci/dev.sh npm run port:css -w frontend',
      );
    }
  }
  if (stale) process.exit(1);
  console.log('port-sk-css: src/styles/tokens.css and src/styles/sk.css match design/project/sk.css');
} else {
  for (const [name, css] of files) writeFileSync(join(out, name), css);
  console.log('port-sk-css: wrote src/styles/tokens.css and src/styles/sk.css');
}
