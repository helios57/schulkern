// Bundle gate (REQ-TECH-SYS-004): the initial JavaScript and CSS of the built app, gzipped and with Brotli, as a browser gets it over https. Initial
// means what index.html loads before anything is shown: its scripts, stylesheets and module
// preloads, plus the shell's dictionary of one locale (it is fetched before the first render; the
// largest locale counts). The dictionary chunks are identified from the build stats
// (dist/schulkern/browser-stats.json): the outputs that hold src/i18n/<locale>/shell.json.
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { brotliCompressSync, gzipSync } from 'node:zlib';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const dist = join(root, 'frontend', 'dist', 'schulkern', 'browser');
const statsPath = join(root, 'frontend', 'dist', 'schulkern', 'browser-stats.json');
const { initialBundleGzipBytes: budget, initialBundleBrotliBytes: brotliBudget } = JSON.parse(
  readFileSync(join(root, 'ci', 'budgets.json'), 'utf8'),
);

const gz = (name) => gzipSync(readFileSync(join(dist, name)), { level: 9 }).length;
const br = (name) => brotliCompressSync(readFileSync(join(dist, name))).length;
const index = readFileSync(join(dist, 'index.html'), 'utf8');
// The school theme is the one stylesheet index.html links that the build does not write: the server
// serves it (GET /theme.css, about 0.1 KB; ci/profile.sh measures it with every screen). A build
// file of that name would never be served, so it must not exist.
const SERVED = 'theme.css';
if (existsSync(join(dist, SERVED))) {
  console.error(`bundle: the build holds a file ${SERVED}; that name belongs to the server (GET /${SERVED})`);
  process.exit(1);
}
const initial = new Set();
for (const m of index.matchAll(/<script[^>]+src="([^"]+)"/g)) initial.add(m[1]);
for (const m of index.matchAll(/<link[^>]+rel="(?:stylesheet|modulepreload)"[^>]+href="([^"]+)"/g))
  if (m[1] !== SERVED) initial.add(m[1]);
if (initial.size === 0) {
  console.error('bundle: not measured: index.html loads no script or stylesheet');
  process.exit(2);
}

let js = 0;
let css = 0;
let brotli = 0;
for (const name of initial) {
  brotli += br(name);
  if (name.endsWith('.css')) css += gz(name);
  else js += gz(name);
}

if (!existsSync(statsPath)) {
  console.error('bundle: not measured: dist/schulkern/browser-stats.json is missing (statsJson in angular.json)');
  process.exit(2);
}
const stats = JSON.parse(readFileSync(statsPath, 'utf8'));
const perLocale = new Map(); // locale -> gzip bytes of the lazy chunks that hold its shell dictionary
const perLocaleBrotli = new Map();
for (const [output, { inputs }] of Object.entries(stats.outputs ?? {})) {
  if (initial.has(output)) continue; // already counted
  for (const input of Object.keys(inputs ?? {})) {
    const dictionary = input.match(/(?:^|\/)src\/i18n\/([^/]+)\/shell\.json$/);
    if (!dictionary) continue;
    perLocale.set(dictionary[1], (perLocale.get(dictionary[1]) ?? 0) + gz(output));
    perLocaleBrotli.set(dictionary[1], (perLocaleBrotli.get(dictionary[1]) ?? 0) + br(output));
  }
}
if (perLocale.size === 0 && !Object.keys(stats.inputs ?? {}).some((i) => /src\/i18n\/[^/]+\/shell\.json$/.test(i))) {
  console.error('bundle: not measured: the build stats name no shell dictionary (src/i18n/<locale>/shell.json)');
  process.exit(2);
}
const locale = Math.max(0, ...perLocale.values());

const total = js + css + locale;
brotli += Math.max(0, ...perLocaleBrotli.values());
const kb = (n) => (n / 1024).toFixed(1);
console.log(
  `bundle: initial ${kb(total)} KB gzip = ${total} bytes (JavaScript ${kb(js)} KB, CSS ${kb(css)} KB, one locale ${kb(locale)} KB); ` +
    `budget ${kb(budget)} KB; with Brotli ${kb(brotli)} KB, budget ${kb(brotliBudget)} KB; index.html ${kb(gz('index.html'))} KB on top`,
);
if (total > budget) {
  console.error(`bundle: ${total} bytes exceed the budget of ${budget} bytes (ci/budgets.json, REQ-TECH-SYS-004)`);
  process.exit(1);
}
if (brotli > brotliBudget) {
  console.error(
    `bundle: ${brotli} bytes with Brotli exceed the budget of ${brotliBudget} bytes (ci/budgets.json, REQ-TECH-SYS-004)`,
  );
  process.exit(1);
}
