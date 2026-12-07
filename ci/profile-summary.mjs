// Summarises a profile run (ci/profile.sh) and compares it with ci/profile-baseline.tsv, the numbers
// of the previous slice. A regression needs a fix or a stated reason in the slice report
// (AGENTS.md §10); this script only reports. --write-baseline stores the current numbers.
import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const out = join(root, 'ci', '.out', 'profile');
const baselinePath = join(root, 'ci', 'profile-baseline.tsv');
const read = (name) => (existsSync(join(out, name)) ? readFileSync(join(out, name), 'utf8') : '');
const tsv = (name) =>
  read(name)
    .trim()
    .split('\n')
    .slice(1)
    .filter(Boolean)
    .map((line) => line.split('\t'));
const median = (values) => {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted.length ? sorted[Math.floor(sorted.length / 2)] : 0;
};

/** metric → { value, unit, detail } */
const now = new Map();
const put = (metric, value, unit, detail = '') => now.set(metric, { value: String(value), unit, detail });

put('binary_bytes', statSync(join(out, 'schulkern')).size, 'bytes', 'release binary, CGO_ENABLED=0 -trimpath -s -w');
put(
  'bundle_initial_gzip_bytes',
  Number(read('bundle.txt').match(/= (\d+) bytes/)?.[1] ?? 0),
  'bytes',
  'initial JS + CSS + one locale',
);

const rss = tsv('rss.tsv').map((r) => Number(r[1]));
put('idle_rss_bytes', median(rss), 'bytes', `median of ${rss.length} server processes right after start`);
put('idle_rss_max_bytes', Math.max(0, ...rss), 'bytes', 'largest of them');

// Playwright's JSON report: every test with its duration.
const tests = [];
const collect = (suite) => {
  for (const spec of suite.specs ?? [])
    for (const test of spec.tests ?? [])
      for (const result of test.results ?? [])
        tests.push({ title: spec.title, ms: result.duration, status: result.status });
  for (const child of suite.suites ?? []) collect(child);
};
const report = read('playwright.json');
if (report) for (const suite of JSON.parse(report).suites ?? []) collect(suite);
writeFileSync(
  join(out, 'tests.tsv'),
  ['test\tduration_ms\tstatus', ...tests.map((t) => `${t.title}\t${t.ms}\t${t.status}`)].join('\n') + '\n',
);
put('tests', tests.length, 'count', 'journey and smoke tests in the run');
put(
  'tests_total_ms',
  tests.reduce((sum, t) => sum + t.ms, 0),
  'ms',
  'sum of the test durations, one worker',
);
const slowest = [...tests].sort((a, b) => b.ms - a.ms)[0];
put('slowest_test_ms', slowest?.ms ?? 0, 'ms', slowest?.title ?? '');
const smoke = tests.find((t) => t.title.startsWith('is served under the strict policy'));
if (smoke) put('smoke_shell_ms', smoke.ms, 'ms', 'smoke: empty shell with shot() at 320 and 1280 px');

for (const [step, board, transferred, requests, dcl, load, fcp, script] of tsv('screens.tsv')) {
  const key = `screen:${step}:${board}`;
  put(`${key}:transferred_bytes`, transferred, 'bytes', `${requests} requests`);
  put(
    `${key}:load_ms`,
    load,
    'ms',
    `DOMContentLoaded ${dcl} ms, first contentful paint ${fcp} ms, script ${script} ms`,
  );
}

// `go tool pprof -top`: "flat flat% sum% cum cum% name" after the header line.
const top = (name, n) => {
  const lines = read(name).split('\n');
  const start = lines.findIndex((l) => /^\s*flat\s+flat%/.test(l));
  const total = lines.find((l) => l.startsWith('Showing nodes'))?.match(/of ([\d.]+\w+) total/)?.[1] ?? '';
  const entries =
    start < 0
      ? []
      : lines
          .slice(start + 1, start + 1 + n)
          .map((l) => l.trim().split(/\s+/))
          .filter((f) => f.length >= 6);
  return { total, entries: entries.map((f) => ({ flat: f[0], percent: f[1], name: f.slice(5).join(' ') })) };
};
for (const [file, label] of [
  ['cpu.txt', 'cpu'],
  ['allocs.txt', 'alloc'],
]) {
  const { total, entries } = top(file, 5);
  put(
    `${label}_total`,
    total || '0',
    'pprof',
    label === 'cpu' ? 'CPU samples of all server processes' : 'bytes allocated by all server processes',
  );
  entries.forEach((e, i) => put(`${label}_top_${i + 1}`, e.name, 'function', `${e.flat} flat (${e.percent})`));
}

const sql = read('sql.txt').match(/^#1 .*\n\s+(.*)$/m);
const sqlTotal = read('sql.txt').match(/^#1\s+total ([\d.]+) ms/m);
if (sql) put('sql_top_1', sql[1].slice(0, 120), 'statement', `total ${sqlTotal?.[1] ?? '?'} ms`);

// ---- compare with the baseline ---------------------------------------------------------------
const baseline = new Map();
if (existsSync(baselinePath)) {
  for (const line of readFileSync(baselinePath, 'utf8').split('\n')) {
    if (!line || line.startsWith('#') || line.startsWith('metric\t')) continue;
    const [metric, value, unit, detail] = line.split('\t');
    baseline.set(metric, { value, unit, detail });
  }
}

const NUMERIC = new Set(['bytes', 'ms', 'count']);
const human = (value, unit) => {
  const n = Number(value);
  if (unit === 'bytes') return n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(2)} MB` : `${(n / 1024).toFixed(1)} KB`;
  if (unit === 'ms') return `${n} ms`;
  return String(value);
};
console.log(`Profile summary (baseline: ${baseline.size ? 'ci/profile-baseline.tsv' : 'none yet'})\n`);
let regressions = 0;
for (const [metric, { value, unit, detail }] of now) {
  const before = baseline.get(metric);
  let change = '';
  if (before && NUMERIC.has(unit) && Number(before.value) > 0) {
    const delta = ((Number(value) - Number(before.value)) / Number(before.value)) * 100;
    change = `  [baseline ${human(before.value, unit)}, ${delta >= 0 ? '+' : ''}${delta.toFixed(1)} %]`;
    // Sizes are exact; timings and memory vary between runs, so only a clear rise is flagged.
    const limit = unit === 'bytes' && !metric.includes('rss') ? 2 : 25;
    if (delta > limit && metric !== 'tests' && metric !== 'tests_total_ms') {
      change += '  <-- REGRESSION? fix it or state the reason';
      regressions++;
    }
  } else if (before && !NUMERIC.has(unit) && before.value !== value) {
    change = `  [baseline: ${before.value}]`;
  }
  console.log(
    `${metric.padEnd(44)} ${NUMERIC.has(unit) ? human(value, unit).padStart(12) : value}${detail ? `  (${detail})` : ''}${change}`,
  );
}
console.log(`\n${regressions} possible regression(s) against the baseline`);

if (process.argv.includes('--write-baseline')) {
  const header =
    '# Numbers of the last accepted slice, written by ci/profile.sh --write-baseline (orchestrator only).\n' +
    '# Later slices compare against them (AGENTS.md §10 "Profile every slice").\n' +
    'metric\tvalue\tunit\tdetail\n';
  writeFileSync(
    baselinePath,
    header + [...now].map(([m, v]) => [m, v.value, v.unit, v.detail].join('\t')).join('\n') + '\n',
  );
  console.log('wrote ci/profile-baseline.tsv');
}
