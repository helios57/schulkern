// e2e/steps.tsv and the step gate (AGENTS.md §6.3, PLAN §1 "Gate per milestone").
//
//   node ci/steps.mjs write   regenerate e2e/steps.tsv from PLAN §7 (orchestrator only)
//   node ci/steps.mjs check   the gate on the sources:
//     1. e2e/steps.tsv equals what PLAN §7 generates, and every step exists in a journey;
//     2. every @UJ-xx.Sy tag belongs to a row, sits in a test of the row's kind, and no step
//        has two tests; a Playwright test carries @phone exactly when its journey lists the step
//        under "Phone", and a Playwright test that is not test.fixme calls shot('<its step>', …);
//     3. steps of finished slices have exactly one test that is not test.fixme;
//     4. the other steps of the current milestone may be missing or test.fixme and are listed.
//   node ci/steps.mjs check --playwright=<report.json> --go=<go-test.json>   also the gate on the results:
//     5. the test of every step of a finished slice has run and passed: a Playwright step in the
//        project core-only of the JSON report (a "Phone" step also in the project phone), a Go
//        step as a "pass" event of `go test -json`;
//     6. every test of the Playwright report, tagged or not, in every project, ran and passed.
//        The one exception is a tagged test.fixme of the current milestone (listed as open).
//        The source text cannot show that: a test inside test.describe.fixme, with test.fixme() in
//        its body, commented out, or in a Go file behind an unused build tag reads like a test.
//   --root=<dir> judges another tree (ci/selftest.sh plants violations in a copy).
//
// A Playwright step is tagged in the title: test('… @UJ-01.S6', …) or test.fixme('… @UJ-01.S6', …).
// A Go step is tagged in a comment line directly above its test function: // @UJ-12.E1
// The current milestone and the next slice come from the Status table of docs/PLAN.md; the slices
// before the next one (in the order of PLAN §7) are finished.
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const option = (name) => process.argv.find((a) => a.startsWith(`--${name}=`))?.slice(name.length + 3);
const root = option('root') ?? join(dirname(fileURLToPath(import.meta.url)), '..');
const read = (path) => readFileSync(join(root, path), 'utf8').replace(/\r\n/g, '\n');
const STEP = /UJ-\d{2}\.[SE]\d+/;
const fail = (message) => {
  console.error(`steps: ${message}`);
  process.exitCode = 1;
};

// ---- PLAN §7 → rows -------------------------------------------------------------------------

function parsePlan() {
  const plan = read('docs/PLAN.md');
  const section = plan.slice(plan.indexOf('\n## 7. '), plan.indexOf('\n## 8. '));
  if (!section.includes('| Slice | Steps |')) throw new Error('PLAN §7: the slice table is missing');

  // "Kind is `playwright` unless listed here as `go`: `UJ-01.E2`–`E5`; …; all of `UJ-12`; …"
  const sentence = section.match(/listed here as `go`:(.*)/);
  if (!sentence) throw new Error('PLAN §7: the sentence that lists the go steps is missing');
  const goSteps = new Set();
  const goJourneys = new Set();
  for (const part of sentence[1].split(';')) {
    const whole = part.match(/all of `(UJ-\d{2})`/);
    if (whole) {
      goJourneys.add(whole[1]);
      continue;
    }
    let journey = null;
    let previous = null;
    for (const token of part.matchAll(/(–)?`((UJ-\d{2})\.)?([SE])(\d+)`/g)) {
      const [, range, , j, letter, number] = token;
      if (j) journey = j;
      if (!journey) throw new Error(`PLAN §7: no journey for ${token[0]}`);
      if (range && previous && previous.letter === letter) {
        for (let n = previous.number + 1; n <= Number(number); n++) goSteps.add(`${journey}.${letter}${n}`);
      } else {
        goSteps.add(`${journey}.${letter}${number}`);
      }
      previous = { letter, number: Number(number) };
    }
  }

  const rows = [];
  for (const line of section.split('\n')) {
    const row = line.match(/^\| ([0-9A-Z]+(?:\.\d+)?|K\d+) \| (.*) \|$/);
    if (!row || row[1] === 'Slice') continue;
    const slice = row[1];
    const phase = slice.startsWith('K') ? '0' : slice[0];
    const milestone = slice.startsWith('K') ? '0' : slice.split('.')[0];
    for (const step of row[2].match(new RegExp(STEP, 'g')) ?? []) {
      const kind = goSteps.has(step) || goJourneys.has(step.slice(0, 5)) ? 'go' : 'playwright';
      rows.push({ step, phase, milestone, slice, kind });
    }
  }

  const status = (label) => plan.match(new RegExp(`^\\| \\*\\*${label}\\*\\* \\| ([0-9A-Z.]+)`, 'm'))?.[1];
  const currentMilestone = status('Milestone');
  const nextSlice = status('Next slice');
  if (!currentMilestone || !nextSlice) throw new Error('PLAN Status: Milestone or Next slice is missing');
  return { rows, currentMilestone, nextSlice };
}

const HEADER = 'step\tphase\tmilestone\tslice\tkind';
const toTsv = (rows) =>
  [HEADER, ...rows.map((r) => [r.step, r.phase, r.milestone, r.slice, r.kind].join('\t'))].join('\n') + '\n';

// The steps a journey header lists under "Phone (390 px)": "S5, S6, S8, S9 also run in the phone
// project", "S1–S5, S9 and S16 also run …". They run a second time at 390 px (AGENTS.md §6.3).
function phoneSteps() {
  const steps = new Set();
  for (const name of readdirSync(join(root, 'docs', 'user-journeys'))) {
    const journey = name.match(/^(UJ-\d{2}).*\.md$/)?.[1];
    if (!journey) continue;
    const line = read(`docs/user-journeys/${name}`).match(/^- \*\*Phone[^*]*\*\*(.*)$/m);
    if (!line) continue;
    let previous = null;
    for (const [, range, letter, digits] of line[1].split('also run')[0].matchAll(/(–)?\b([SE])(\d+)\b/g)) {
      const number = Number(digits);
      const from = range && previous?.letter === letter ? previous.number + 1 : number;
      for (let n = from; n <= number; n++) steps.add(`${journey}.${letter}${n}`);
      previous = { letter, number };
    }
  }
  return steps;
}

// ---- tags in the tests ------------------------------------------------------------------------

function* walk(dir, accept) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!['node_modules', 'test-results', 'playwright-report', 'gallery', '.bin', 'dist', 'gen'].includes(entry.name))
        yield* walk(join(dir, entry.name), accept);
    } else if (accept(entry.name)) {
      yield join(dir, entry.name);
    }
  }
}

function findTags() {
  const tags = [];
  const scan = (dir, accept, kind, classify) => {
    for (const file of walk(join(root, dir), accept)) {
      const lines = readFileSync(file, 'utf8').split('\n');
      lines.forEach((line, i) => {
        for (const match of line.matchAll(new RegExp(`@(${STEP.source})\\b`, 'g'))) {
          const path = relative(root, file).replaceAll('\\', '/');
          tags.push({ step: match[1], kind, where: `${path}:${i + 1}`, path, ...classify(lines, i) });
        }
      });
    }
  };
  scan(
    'e2e',
    (n) => n.endsWith('.spec.ts'),
    'playwright',
    (lines, i) => {
      if (/^[ ]*([/][/]|[/*]|[*])/.test(lines[i]))
        return { problem: 'the tag sits in a comment; a commented-out test is no test' };
      const phone = /@phone\b/.test(lines[i]);
      if (/\btest\.fixme\(/.test(lines[i])) return { fixme: true, phone };
      if (!/\btest\(/.test(lines[i])) return { problem: 'the tag must be in the title of test(…) or test.fixme(…)' };
      // The body of the test: up to the line that closes it. The sources are formatted by Prettier
      // (a gate), so that line is "});" at the indentation of the line that opens the test.
      const indent = lines[i].match(/^\s*/)[0];
      let end = i;
      if (!/\}\);\s*$/.test(lines[i])) {
        end = lines.findIndex((line, n) => n > i && line.trimEnd() === `${indent}});`);
        if (end < 0) end = lines.length - 1;
      }
      const body = lines
        .slice(i, end + 1)
        .map((line) => line.replace(/^\s*\/\/.*$/, ''))
        .join('\n');
      return { fixme: false, phone, body };
    },
  );
  scan(
    'backend',
    (n) => n.endsWith('_test.go'),
    'go',
    (lines, i) => {
      let next = i + 1;
      while (next < lines.length && lines[next].startsWith('//')) next++;
      const test = (lines[next] ?? '').match(/^func (Test\w+)\(t \*testing\.T\)/);
      if (lines[i].startsWith('//') && test) return { fixme: false, goTest: test[1] };
      return { problem: 'the tag must be a comment line directly above its func TestXxx(t *testing.T)' };
    },
  );
  return tags;
}

// ---- results of the test runs -------------------------------------------------------------------

// The project whose result counts for a Playwright step (the phone project repeats @phone steps).
const PROJECT = 'core-only';
const PHONE_PROJECT = 'phone';

const passedIn = (run) => {
  const outcomes = (run.results ?? []).map((r) => r.status);
  return (
    run.status === 'expected' &&
    run.expectedStatus === 'passed' &&
    outcomes.length > 0 &&
    outcomes.every((o) => o === 'passed')
  );
};
const describeRun = (run) =>
  `status ${run.status}, expected ${run.expectedStatus}, results ${(run.results ?? []).map((r) => r.status).join(',') || 'none'}`;

// Returns null without the two report options, else { verdict(row, tag), specs } where verdict is
// the reason why the step's test does not count as passed, or '' when it passed.
function loadResults(phone) {
  const playwrightPath = option('playwright');
  const goPath = option('go');
  if (playwrightPath === undefined && goPath === undefined) return null;

  // Playwright JSON report: suites nest; a spec is one test() with one entry per project.
  let specs = null;
  if (playwrightPath && existsSync(playwrightPath)) {
    specs = [];
    const walkSuite = (suite) => {
      for (const spec of suite.specs ?? []) specs.push(spec);
      for (const child of suite.suites ?? []) walkSuite(child);
    };
    for (const suite of JSON.parse(readFileSync(playwrightPath, 'utf8')).suites ?? []) walkSuite(suite);
  }

  // go test -json: one event per line; a test that ran and passed has an event with Action "pass".
  let goPassed = null;
  let goOther = null;
  if (goPath && existsSync(goPath)) {
    goPassed = new Set();
    goOther = new Map();
    for (const line of readFileSync(goPath, 'utf8').split('\n')) {
      if (!line.startsWith('{')) continue;
      let event;
      try {
        event = JSON.parse(line);
      } catch {
        continue;
      }
      if (!event.Test || !['pass', 'fail', 'skip'].includes(event.Action)) continue;
      const key = `${event.Package} ${event.Test}`;
      if (event.Action === 'pass') goPassed.add(key);
      else goOther.set(key, event.Action);
    }
  }
  const goModule = existsSync(join(root, 'backend', 'go.mod'))
    ? read('backend/go.mod').match(/^module (\S+)/m)?.[1]
    : undefined;

  return {
    specs,
    missingPlaywrightReport: playwrightPath !== undefined && !specs,
    verdict(row, tag) {
      if (row.kind === 'playwright') {
        if (!specs) return 'not measured: no Playwright report (run the journeys gate)';
        const tagged = specs.filter((s) => new RegExp(`@${row.step.replace('.', '\\.')}\\b`).test(s.title));
        if (tagged.length !== 1)
          return `the Playwright report holds ${tagged.length} tests with this tag (commented out, or not collected?)`;
        // A step listed under "Phone" counts only when it also passed at 390 px.
        for (const project of phone.has(row.step) ? [PROJECT, PHONE_PROJECT] : [PROJECT]) {
          const run = (tagged[0].tests ?? []).find((t) => t.projectName === project);
          if (!run) return `the test did not run in the project ${project}`;
          if (!passedIn(run)) return `the test did not pass in the project ${project} (${describeRun(run)})`;
        }
        return '';
      }
      if (!goPassed) return 'not measured: no go test report (run the go-test gate)';
      if (!goModule) return 'not measured: backend/go.mod names no module';
      const key = `${goModule}/${dirname(tag.path).replace(/^backend\/?/, '')}`.replace(/\/$/, '') + ` ${tag.goTest}`;
      if (goPassed.has(key)) return '';
      return goOther.has(key)
        ? `go test reports ${tag.goTest} as ${goOther.get(key)}`
        : `go test did not run ${tag.goTest} (a build tag no gate sets, or a file the compiler leaves out?)`;
    },
  };
}

// ---- commands -----------------------------------------------------------------------------------

const { rows, currentMilestone, nextSlice } = parsePlan();
const command = process.argv[2];

if (command === 'write') {
  writeFileSync(join(root, 'e2e', 'steps.tsv'), toTsv(rows));
  console.log(`steps: wrote e2e/steps.tsv (${rows.length} steps)`);
} else if (command === 'check') {
  // 1. the file, the plan and the journeys agree
  let file = '';
  try {
    file = read('e2e/steps.tsv');
  } catch {
    fail('e2e/steps.tsv is missing; the orchestrator runs: node ci/steps.mjs write');
  }
  if (file && file !== toTsv(rows))
    fail('e2e/steps.tsv differs from PLAN §7; the orchestrator runs: node ci/steps.mjs write');

  const seen = new Set();
  for (const r of rows) {
    if (seen.has(r.step)) fail(`${r.step} is listed twice in PLAN §7`);
    seen.add(r.step);
  }
  const inJourneys = new Set();
  for (const name of readdirSync(join(root, 'docs', 'user-journeys'))) {
    if (!/^UJ-.*\.md$/.test(name)) continue;
    for (const m of read(`docs/user-journeys/${name}`).matchAll(/^(?:### `|\| `)(UJ-\d{2}\.[SE]\d+)/gm))
      inJourneys.add(m[1]);
  }
  for (const r of rows)
    if (!inJourneys.has(r.step)) fail(`${r.step} (slice ${r.slice}) does not exist in docs/user-journeys`);

  // 2. tags
  const byStep = new Map(rows.map((r) => [r.step, r]));
  const phone = phoneSteps();
  const tests = new Map();
  for (const tag of findTags()) {
    const row = byStep.get(tag.step);
    if (tag.problem) fail(`${tag.where}: @${tag.step}: ${tag.problem}`);
    else if (!row) fail(`${tag.where}: @${tag.step} is not a step of e2e/steps.tsv`);
    else if (row.kind !== tag.kind) fail(`${tag.where}: @${tag.step} must be a ${row.kind} test`);
    else if (tests.has(tag.step)) fail(`${tag.where}: @${tag.step} already has a test at ${tests.get(tag.step).where}`);
    else tests.set(tag.step, tag);
    if (tag.problem || tag.kind !== 'playwright') continue;
    if (phone.has(tag.step) && !tag.phone)
      fail(
        `${tag.where}: ${tag.step} is listed under Phone in its journey; the title must carry @phone (it then also runs at 390 px)`,
      );
    if (!phone.has(tag.step) && tag.phone)
      fail(`${tag.where}: the title carries @phone, but the journey does not list ${tag.step} under Phone`);
    if (!tag.fixme && !new RegExp(`\\bshot\\(\\s*['"\`]${tag.step.replace('.', '\\.')}['"\`]`).test(tag.body))
      fail(
        `${tag.where}: the test of ${tag.step} does not call shot('${tag.step}', board): no overflow check, no axe-core, no gallery screenshot`,
      );
  }

  // 3. and 4. finished slices need their test; the rest of the current milestone is listed
  const slices = [...new Set(rows.map((r) => r.slice))];
  const sliceOrder = ['K1', ...slices.filter((s) => s !== 'K1')];
  const nextIndex = sliceOrder.indexOf(nextSlice);
  if (nextIndex < 0) fail(`PLAN Status names the next slice ${nextSlice}, which PLAN §7 does not list`);
  const finished = new Set(sliceOrder.slice(0, Math.max(nextIndex, 0)));

  // 5. the results, when the reports are given
  const results = loadResults(phone);

  let required = 0;
  let green = 0;
  const open = [];
  for (const r of rows) {
    const t = tests.get(r.step);
    if (finished.has(r.slice)) {
      required++;
      if (!t) fail(`${r.step} (finished slice ${r.slice}) has no ${r.kind} test`);
      else if (t.fixme)
        fail(`${t.where}: ${r.step} belongs to the finished slice ${r.slice} and may not be test.fixme`);
      else if (results) {
        const verdict = results.verdict(r, t);
        if (verdict) fail(`${t.where}: ${r.step} (finished slice ${r.slice}): ${verdict}`);
        else green++;
      } else green++;
    } else if (r.milestone === currentMilestone) {
      if (!t) open.push(`${r.step} (${r.slice}, ${r.kind}): no test yet`);
      else if (t.fixme) open.push(`${r.step} (${r.slice}, ${r.kind}): test.fixme at ${t.where}`);
    }
  }

  // 6. every test of the Playwright report ran and passed
  let ran = 0;
  let counted = 0;
  if (results?.missingPlaywrightReport) fail('not measured: no Playwright report (run the journeys gate)');
  if (results?.specs) {
    for (const spec of results.specs) {
      const step = spec.title.match(new RegExp(`@(${STEP.source})\\b`))?.[1];
      const row = step && byStep.get(step);
      // The one test that may be skipped: test.fixme('… @UJ-xx.Sy') of a slice of the current milestone that is not finished.
      const openFixme =
        row && row.milestone === currentMilestone && !finished.has(row.slice) && tests.get(step)?.fixme === true;
      for (const run of spec.tests ?? []) {
        ran++;
        counted++;
        if (passedIn(run)) continue;
        if (openFixme && run.status === 'skipped') continue;
        counted--;
        fail(
          `${spec.file ?? '?'}:${spec.line ?? '?'}: "${spec.title}" did not pass in the project ${run.projectName} (${describeRun(run)}); ` +
            'only a test that ran and passed counts',
        );
      }
    }
    if (ran === 0) fail('not measured: the Playwright report holds no test');
  }

  for (const line of open) console.log(`steps: open in milestone ${currentMilestone}: ${line}`);
  const inMilestone = rows.filter((r) => r.milestone === currentMilestone).length;
  console.log(
    `steps: ${rows.length} steps in phases 0-2; finished slices before ${nextSlice}: ${green} of ${required} required tests ` +
      `${results ? 'passed (judged by the Playwright and go test reports)' : 'present (sources only, results not judged)'}; ` +
      `milestone ${currentMilestone}: ${inMilestone - open.length} of ${inMilestone} steps tested, ${open.length} open` +
      (results?.specs
        ? `; ${counted} of the ${ran} test runs of the Playwright report passed or are an open test.fixme`
        : ''),
  );
} else {
  console.error('usage: node ci/steps.mjs write|check');
  process.exitCode = 2;
}
