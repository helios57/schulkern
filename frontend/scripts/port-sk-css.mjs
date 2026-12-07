// Ports design/project/sk.css (the source of truth, design/README.md) to the app:
//   src/styles/tokens.css   theme values and semantic tokens (the only file with colour literals)
//   src/styles/sk.css       the sk-* primitives
// The design boards scope everything to a ".sk" frame and switch layouts with a container query;
// the app uses :root and the same breakpoints as media queries. Run it when a design change was
// accepted (design/README.md §7): ci/dev.sh npm run port:css -w frontend
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const source = readFileSync(join(here, '..', '..', 'design', 'project', 'sk.css'), 'utf8').replace(/\r\n/g, '\n');

const marker = '/* type */';
const cut = source.indexOf(marker);
if (cut < 0) throw new Error('port-sk-css: the "/* type */" section marker is missing in sk.css');

const port = (css) =>
  css
    .replace(/^\.sk-frame\{[^}]*\}\n/m, '')
    .replace(/^\.sk\{/m, ':root{')
    .replace(/\.sk\[data-/g, ':root[data-')
    .replace(/\.sk \*,\.sk \*::before,\.sk \*::after\{/g, '*,*::before,*::after{')
    .replace(/\.sk :focus-visible/g, ':focus-visible')
    .replace(/\{\.sk \*\{/g, '{*{')
    .replace(/@container sk \(/g, '@media (');

const head = (what) =>
  `/* Generated from design/project/sk.css by frontend/scripts/port-sk-css.mjs. Do not edit: change the\n   design source and run the script. ${what} */\n\n`;

const tokens = port(source.slice(0, cut)).replace(/^\/\*[\s\S]*?\*\/\n\n/, '');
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
writeFileSync(
  join(out, 'tokens.css'),
  head('Theme values and semantic tokens; the only stylesheet that may hold colour literals.') +
    tokens.trimEnd() +
    '\n',
);
writeFileSync(
  join(out, 'sk.css'),
  head('The sk-* primitives; they use semantic tokens only.') + primitives.trimEnd() + '\n',
);
console.log('port-sk-css: wrote src/styles/tokens.css and src/styles/sk.css');
