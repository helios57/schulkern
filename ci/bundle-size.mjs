// Bundle gate (REQ-TECH-SYS-004): the initial JavaScript and CSS of the built app, gzipped. Initial
// means what index.html loads before anything is shown: its scripts, stylesheets and module
// preloads, plus the largest locale dictionary (one is always fetched before the first render).
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const dist = join(root, 'frontend', 'dist', 'schulkern', 'browser');
const budget = JSON.parse(readFileSync(join(root, 'ci', 'budgets.json'), 'utf8')).initialBundleGzipBytes;

const gz = (name) => gzipSync(readFileSync(join(dist, name)), { level: 9 }).length;
const index = readFileSync(join(dist, 'index.html'), 'utf8');
const initial = new Set();
for (const m of index.matchAll(/<script[^>]+src="([^"]+)"/g)) initial.add(m[1]);
for (const m of index.matchAll(/<link[^>]+rel="(?:stylesheet|modulepreload)"[^>]+href="([^"]+)"/g)) initial.add(m[1]);
if (initial.size === 0) {
  console.error('bundle: not measured: index.html loads no script or stylesheet');
  process.exit(2);
}

let js = 0;
let css = 0;
for (const name of initial) {
  if (name.endsWith('.css')) css += gz(name);
  else js += gz(name);
}
// The dictionaries are the lazy chunks under 2 KB (one small JSON module per locale); one of them is
// always loaded, so the largest counts.
const dictionaries = readdirSync(dist).filter(
  (n) => /^chunk-.*\.js$/.test(n) && !initial.has(n) && readFileSync(join(dist, n)).length < 2048,
);
const locale = Math.max(0, ...dictionaries.map(gz));

const total = js + css + locale;
const kb = (n) => (n / 1024).toFixed(1);
console.log(
  `bundle: initial ${kb(total)} KB gzip = ${total} bytes (JavaScript ${kb(js)} KB, CSS ${kb(css)} KB, one locale ${kb(locale)} KB); ` +
    `budget ${kb(budget)} KB; index.html ${kb(gz('index.html'))} KB on top`,
);
if (total > budget) {
  console.error(`bundle: ${total} bytes exceed the budget of ${budget} bytes (ci/budgets.json, REQ-TECH-SYS-004)`);
  process.exit(1);
}
