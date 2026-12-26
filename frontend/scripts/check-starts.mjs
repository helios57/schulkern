// What the frame and a start page load on their own, right after they stand, is named in starts.mjs (REQ-TECH-SYS-004; `npm run check:starts
// -w frontend`): a part that no list names comes one more way to the server later. The gate reads the sources, without a build: every import()
// and every loadStyles() of the frame and of the start pages leads to a module or a sheet of STARTS, or stands in LATER with the reason why it
// is not needed at the start. It sees neither the texts nor what a component inside a page loads; e2e/smoke/start.spec.ts does, in a browser.
import { readFileSync } from 'node:fs';
import { dirname, join, posix } from 'node:path';
import { fileURLToPath } from 'node:url';
import { STARTS } from './starts.mjs';

/** Loaded by the frame or a start page, but only after a click. */
const LATER = {
  'core/feedback/feedback.sheet': 'the sheet of the feedback, when somebody opens it',
  'feedback.css': 'its style sheet',
  'core/shell/step-up.sheet': 'the prompt for the second factor, when an action asks for it',
};

const app = join(dirname(fileURLToPath(import.meta.url)), '..', 'src', 'app');
const lists = Object.values(STARTS);
const modules = new Set(lists.flatMap((s) => s.modules));
const known = new Set([...modules, ...lists.flatMap((s) => s.styles.map((name) => `${name}.css`))]);
const problems = [];
const seen = new Set();
// The routes name every page of an area, and the build follows them.
for (const page of ['core/shell/shell', ...[...modules].filter((m) => !m.endsWith('.routes'))]) {
  const source = readFileSync(join(app, `${page}.ts`), 'utf8');
  const parts = [...source.matchAll(/\bimport\(\s*'(\.[^']+)'/g)].map((m) => posix.join(posix.dirname(page), m[1]));
  const sheets = new Map([...source.matchAll(/import (\w+) from '[^']*\/([\w-]+\.css)'/g)].map((m) => [m[1], m[2]]));
  for (const [, names] of source.matchAll(/\bloadStyles\(([^)]*)\)/g))
    for (const name of names.split(',').map((n) => n.trim())) if (name) parts.push(sheets.get(name) ?? name);
  for (const part of parts) {
    seen.add(part);
    if (!known.has(part) && !LATER[part])
      problems.push(`${page}.ts loads ${part}, which no list of frontend/scripts/starts.mjs names`);
  }
}
for (const part of Object.keys(LATER)) if (!seen.has(part)) problems.push(`nobody loads ${part} any more (LATER)`);
if (seen.size === 0) problems.push('not measured: the frame loads nothing on its own');
if (problems.length > 0) {
  for (const p of problems) console.error(`starts: ${p}`);
  process.exit(1);
}
console.log(`starts: ok (${seen.size} parts that the frame and the start pages load on their own)`);
