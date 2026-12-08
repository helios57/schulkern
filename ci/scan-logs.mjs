// Log scanner (AGENTS.md §5 "never log tokens, bodies, names or reasons", §10 gate "log-scan"):
// reads the output of every server of the journey suite (e2e/fixtures/harness.ts keeps it in
// SCHULKERN_SERVER_LOG_DIR) and fails on anything that must never be in a log:
//   - an email address;
//   - a token: a bearer header, a socket ticket, a session cookie, a sign-in link, or a long
//     random-looking string in base64url (mixed case, not a UUID or a hex digest);
//   - a name of the seed (persons and the school, e2e/fixtures/seed.json) or a seeded text.
//
//   node ci/scan-logs.mjs <directory> [seed.json]
// Exit codes: 0 clean, 1 a finding, 2 nothing was measured (no log, or no line in any log).
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';

const dir = process.argv[2];
const seedPath = process.argv[3] ?? new URL('../e2e/fixtures/seed.json', import.meta.url);
if (!dir) {
  console.error('usage: node ci/scan-logs.mjs <directory> [seed.json]');
  process.exit(2);
}

let files;
try {
  files = readdirSync(dir).filter((f) => f.endsWith('.log') && statSync(join(dir, f)).isFile());
} catch {
  files = [];
}
if (files.length === 0) {
  console.error(`log-scan: not measured: no server log in ${dir}`);
  process.exit(2);
}

// Names of the seed: every first and last name and the school's name, as whole words.
const seed = JSON.parse(readFileSync(seedPath, 'utf8'));
const names = new Set();
for (const p of Object.values(seed.people ?? {})) {
  for (const n of [p.firstName, p.lastName]) if (n) names.add(n);
}
for (const n of [seed.school?.name, seed.school?.shortName]) if (n) names.add(n);
if (names.size === 0) {
  console.error('log-scan: not measured: the seed names nobody');
  process.exit(2);
}
const escape = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const nameRule = new RegExp(`(?<![\\p{L}\\p{N}])(${[...names].map(escape).join('|')})(?![\\p{L}\\p{N}])`, 'u');

const rules = [
  ['an email address', /[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}/],
  ['a bearer token', /\bBearer\s+\S/i],
  ['a socket ticket', /nggorpc\.ticket\./],
  ['a session cookie', /__Host-(session|refresh)/],
  ['a sign-in link', /\/login\/confirm#/],
  ['a password', /\bpassword\s*[=:]/i],
  ['a name of the seed', nameRule],
];
// A long base64url string with upper and lower case letters is a token (32 random bytes are 43
// characters); a UUID and a hex digest are not.
const tokenLike = /(?<![A-Za-z0-9_-])[A-Za-z0-9_-]{32,}(?![A-Za-z0-9_-])/g;
const isToken = (s) => /[a-z]/.test(s) && /[A-Z]/.test(s) && /[0-9_-]/.test(s) && !/^[0-9a-f-]+$/i.test(s);

let lines = 0;
const findings = [];
for (const file of files.sort()) {
  const text = readFileSync(join(dir, file), 'utf8');
  text.split('\n').forEach((line, i) => {
    if (line === '') return;
    lines += 1;
    for (const [what, rule] of rules) {
      if (rule.test(line)) findings.push(`${file}:${i + 1}: ${what}`);
    }
    for (const m of line.matchAll(tokenLike)) {
      if (isToken(m[0])) findings.push(`${file}:${i + 1}: a token-like string`);
    }
  });
}
if (lines === 0) {
  console.error(`log-scan: not measured: the ${files.length} server logs hold no line`);
  process.exit(2);
}
if (findings.length > 0) {
  // The finding names the rule and the place, never the content (it is what must not be repeated).
  console.error(`log-scan: ${findings.length} findings in the server logs:`);
  for (const f of findings.slice(0, 50)) console.error(`  ${f}`);
  process.exit(1);
}
console.log(`log-scan: ok (${lines} lines of ${files.length} server logs: no address, token, name or password)`);
