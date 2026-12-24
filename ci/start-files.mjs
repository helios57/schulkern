// Start gate (REQ-TECH-SYS-004): how many files each start page needs, how much travels, and in how many waves they come. A wave is one
// way to the server and back: index.html, then what it names, then everything the lists in boot.js name (frontend/scripts/starts.mjs). A
// file that no list names is found only when the one before it has arrived, one wave later, and what that one needs one wave later again.
// The lists are read from the boot.js that is shipped, the imports from the build's statistics. That a page asks for nothing else is
// asserted in the browser (e2e/smoke/start.spec.ts).
//   node ci/start-files.mjs [<build directory with browser/ and browser-stats.json>]
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { brotliCompressSync } from 'node:zlib';
import { STARTS, filesOf, initialFiles } from '../frontend/scripts/starts.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const build = process.argv[2] ?? join(root, 'frontend', 'dist', 'schulkern');
const browser = join(build, 'browser');
const { startWaves, startFiles, startBrotliBytes } = JSON.parse(readFileSync(join(root, 'ci', 'budgets.json'), 'utf8'));
const { outputs } = JSON.parse(readFileSync(join(build, 'browser-stats.json'), 'utf8'));
const lists = readFileSync(join(browser, 'boot.js'), 'utf8').match(/var lists = (\{"files".*\});/)?.[1];
if (!lists) {
  console.error('start: not measured: boot.js holds no lists (frontend/scripts/embed.mjs writes them)');
  process.exit(2);
}
const { files, starts } = JSON.parse(lists);
const initial = initialFiles(browser);
const sizes = new Map();
const size = (name) => {
  if (!sizes.has(name)) sizes.set(name, brotliCompressSync(readFileSync(join(browser, name))).length);
  return sizes.get(name);
};
const listed = (start, locale) => [...starts[start].all, ...starts[start][locale]].map((i) => files[i]);
const importedBy = (name) =>
  (outputs[name]?.imports ?? []).filter((i) => i.kind === 'import-statement').map((i) => i.path);

let bad = false;
const fail = (message) => {
  console.error(`start: ${message}`);
  bad = true;
};
for (const start of Object.keys(STARTS)) {
  // Before the sign-in there is no shell; every other page stands in it.
  const parts = start === 'login' || start === 'shell' ? [start] : ['shell', start];
  let most = { files: 0, bytes: 0, waves: 0 };
  for (const locale of ['de-CH', 'fr-CH', 'it-CH', 'en']) {
    const needed = new Set(parts.flatMap((p) => filesOf(outputs, initial, p, locale)));
    const known = new Set([...initial, ...parts.flatMap((p) => listed(p, locale))]);
    const late = [...needed].filter((name) => !known.has(name));
    // Three waves with nothing late. A late file waits at least for the file that imports it, so the longest chain of late files counts.
    const depth = (name) =>
      1 +
      Math.max(
        0,
        ...importedBy(name)
          .filter((i) => late.includes(i))
          .map(depth),
      );
    const waves = 3 + Math.max(0, ...late.map(depth));
    const all = [...new Set([...needed, ...known])].filter((name) => name !== 'theme.css');
    if (waves > startWaves)
      fail(
        `${start} (${locale}) needs ${waves} waves, at most ${startWaves}: no list names ${late.join(', ')} (frontend/scripts/starts.mjs)`,
      );
    most = {
      files: Math.max(most.files, all.length),
      bytes: Math.max(
        most.bytes,
        all.reduce((sum, name) => sum + size(name), 0),
      ),
      waves: Math.max(most.waves, waves),
    };
  }
  console.log(`start: ${start}: ${most.files} files, ${(most.bytes / 1024).toFixed(0)} KB, ${most.waves} waves`);
  if (most.files > startFiles) fail(`${start} loads ${most.files} files, at most ${startFiles}`);
  if (most.bytes > startBrotliBytes) fail(`${start} loads ${most.bytes} bytes, at most ${startBrotliBytes}`);
}
if (bad) process.exit(1);
