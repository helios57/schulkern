// Splits the Go packages or the journey spec files into N parts of about equal duration, for the
// parallel jobs of the CI workflow (.github/workflows/gates.yml, ci/gates-inner.sh). Playwright's
// own --shard and a plain split of `go list` balance only by count, so slow specs and packages that
// sit together made one part much longer than the others.
//
//   node ci/shard-plan.mjs <go|journeys> i/N < items   prints the items of part i, one per line
//   node ci/shard-plan.mjs record --go=<go-test.json> --playwright=<playwright.json>
//                                                       rewrites ci/shard-durations.json from the
//                                                       reports of a full run
//   node ci/shard-plan.mjs check-go <go-test.json> < packages
//                                                       fails unless every package ran exactly once
//
// Every item of the input goes into exactly one part (greedy: the longest item first, into the part
// with the least time so far; ties by name and part number, so every job computes the same plan).
// An item without a recorded duration counts with the median, so a new package or spec still runs.
// The durations only balance the parts: a stale file makes a part longer, never drops a test, and the
// gate journeys-report still demands every collected test and every part's Go report.
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const FILE = join(dirname(fileURLToPath(import.meta.url)), 'shard-durations.json');
const MODULE = 'github.com/helios57/schulkern/backend/';

const fail = (message) => {
  console.error(`shard-plan: ${message}`);
  process.exit(2);
};

export function plan(items, durations, n) {
  const known = Object.values(durations).sort((a, b) => a - b);
  const median = known.length ? known[Math.floor(known.length / 2)] : 1;
  const weight = (item) => durations[item] ?? median;
  const sorted = [...new Set(items)].sort((a, b) => weight(b) - weight(a) || (a < b ? -1 : a > b ? 1 : 0));
  const parts = Array.from({ length: n }, () => ({ load: 0, items: [] }));
  for (const item of sorted) {
    let best = parts[0];
    for (const p of parts) if (p.load < best.load) best = p;
    best.load += weight(item);
    best.items.push(item);
  }
  return parts.map((p) => p.items.sort());
}

const [mode, arg, ...rest] = process.argv.slice(2);
if (mode === 'record') {
  const opts = Object.fromEntries(
    [arg, ...rest].filter(Boolean).map((a) => {
      const m = a.match(/^--(go|playwright)=(.+)$/);
      if (!m) fail(`unknown option "${a}"`);
      return [m[1], m[2]];
    }),
  );
  if (!opts.go || !opts.playwright) fail('record needs --go=<go-test.json> and --playwright=<playwright.json>');
  const go = {};
  for (const line of readFileSync(opts.go, 'utf8').split('\n')) {
    if (!line.trim()) continue;
    const e = JSON.parse(line);
    if (!e.Test && (e.Action === 'pass' || e.Action === 'fail') && e.Package.startsWith(MODULE)) {
      go[e.Package.slice(MODULE.length)] = Math.round(e.Elapsed);
    }
  }
  const journeys = {};
  const walk = (suite) => {
    for (const s of suite.suites ?? []) walk(s);
    for (const spec of suite.specs ?? []) {
      for (const t of spec.tests ?? []) {
        for (const r of t.results ?? []) {
          journeys[spec.file] = (journeys[spec.file] ?? 0) + r.duration / 1000;
        }
      }
    }
  };
  walk(JSON.parse(readFileSync(opts.playwright, 'utf8')));
  delete journeys['setup/sessions.setup.ts'];
  const rounded = (o) =>
    Object.fromEntries(
      Object.keys(o)
        .sort()
        .map((k) => [k, Math.max(1, Math.round(o[k]))]),
    );
  writeFileSync(FILE, JSON.stringify({ go: rounded(go), journeys: rounded(journeys) }, null, 2) + '\n');
  console.log(
    `shard-plan: recorded ${Object.keys(go).length} Go packages and ${Object.keys(journeys).length} spec files`,
  );
} else if (mode === 'check-go') {
  // Every package of `go list` (stdin) has exactly one package result (pass, fail or skip for a
  // package without tests) in the merged go test report: no part is missing, none ran twice.
  if (!arg) fail('check-go needs the merged go test report');
  const results = new Map();
  for (const line of readFileSync(arg, 'utf8').split('\n')) {
    if (!line.trim()) continue;
    const e = JSON.parse(line);
    if (!e.Test && ['pass', 'fail', 'skip'].includes(e.Action))
      results.set(e.Package, (results.get(e.Package) ?? 0) + 1);
  }
  const listed = readFileSync(0, 'utf8')
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean);
  if (listed.length === 0) fail('no packages on stdin');
  const missing = listed.filter((p) => !results.has(p));
  const twice = [...results].filter(([, n]) => n > 1).map(([p]) => p);
  const unknown = [...results.keys()].filter((p) => !listed.includes(p));
  if (missing.length || twice.length || unknown.length) {
    for (const p of missing) console.error(`shard-plan: no result for the package ${p}`);
    for (const p of twice) console.error(`shard-plan: the package ${p} ran in more than one part`);
    for (const p of unknown)
      console.error(`shard-plan: the report holds the package ${p}, which go list does not name`);
    process.exit(1);
  }
  console.log(`shard-plan: every one of the ${listed.length} packages ran once`);
} else if (mode === 'go' || mode === 'journeys') {
  const m = (arg ?? '').match(/^([1-9][0-9]*)\/([1-9][0-9]*)$/);
  if (!m || Number(m[1]) > Number(m[2])) fail(`the part "${arg}" is not i/N with 1 <= i <= N`);
  const items = readFileSync(0, 'utf8')
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean);
  if (items.length === 0) fail('no items on stdin');
  const parts = plan(items, JSON.parse(readFileSync(FILE, 'utf8'))[mode] ?? {}, Number(m[2]));
  const mine = parts[Number(m[1]) - 1];
  if (mine.length === 0)
    fail(`part ${arg} holds no ${mode === 'go' ? 'package' : 'spec file'}; lower the number of parts`);
  console.log(mine.join('\n'));
} else {
  fail('usage: node ci/shard-plan.mjs <go|journeys> i/N < items, or record --go=… --playwright=…');
}
