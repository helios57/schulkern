// e2e/steps.tsv and the step gate (AGENTS.md §6.3, §10 *Step gate*).
//
//   node ci/steps.mjs write   regenerate e2e/steps.tsv and the numbers of PLAN's phase overview from PLAN §7, and the numbers of
//                             requirements, journeys, steps, personas and ADRs in the two READMEs (orchestrator only)
//   node ci/steps.mjs check   the gate on the sources:
//     1. e2e/steps.tsv equals what PLAN §7 generates, so do the numbers of steps and slices of the phases, the numbers in the
//        READMEs are the counted ones, and every step exists in a journey;
//     2. every @UJ-xx.Sy tag belongs to a row, sits in a test of the row's kind, and no step
//        has two tests; a Playwright test carries @phone exactly when its journey lists the step
//        under "Phone", and a Playwright test that is not test.fixme calls shot('<its step>', …);
//     3. steps of finished slices have exactly one test that is not test.fixme;
//        The suite of a step (core, one feature alone, or all; ci/suites.mjs) stands in the Features line
//        of its journey, its spec file carries it in its name (*.<feature>.spec.ts), and a feature is
//        one line of e2e/features.txt;
//     4. the other steps of the milestones in Status (a list) may be missing or test.fixme and are listed.
//   node ci/steps.mjs check --playwright=<report.json> --go=<go-test.json>   also the gate on the results:
//     5. the test of every step of a finished slice has run and passed: a Playwright step in the
//        desktop project of its suite in the JSON report (a "Phone" step also in the phone project of
//        the suite), a Go step as a "pass" event of `go test -json`;
//     6. every test of the Playwright report, tagged or not, in every project, ran and passed.
//        The one exception is a tagged test.fixme of a slice that is not finished.
//        The source text cannot show that: a test inside test.describe.fixme, with test.fixme() in
//        its body, commented out, or in a Go file behind an unused build tag reads like a test.
//   --playwright-list=<list.json>   (`playwright test --list --reporter=json`) also:
//     7. every test of the suite, in every project, is in the report: a merged report that lacks
//        a shard, or a run cut short, fails.
//   --root=<dir> judges another tree (ci/selftest.sh plants violations in a copy).
//
// A Playwright step is tagged in the title: test('… @UJ-01.S6', …) or test.fixme('… @UJ-01.S6', …).
// A Go step is tagged in a comment line directly above its test function: // @UJ-12.E1
// The milestones being built (Milestone, a comma list) and the finished slices (Finished slices, an
// explicit set) come from the Status table of docs/PLAN.md. Every slice of a milestone before the
// earliest one under Milestone must be finished. Against every base of growthBases (the commit before
// the push in CI, the merge bases with main locally, and every first-parent commit that changed the
// row) the set only grows, every step of a slice finished there stays in a finished slice, and the
// earliest milestone never moves back. Without any base the output says NOT CHECKED, never a silent pass.
import { spawnSync } from 'node:child_process';
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { journeySuites, projectsOf, readFeatures, suiteOfSpec } from './suites.mjs';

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
  const sliceMilestone = new Map();
  for (const line of section.split('\n')) {
    const row = line.match(/^\| ([0-9A-Z]+(?:\.\d+[a-z]?)?|K\d+) \| (.*) \|$/);
    if (!row || row[1] === 'Slice') continue;
    const slice = row[1];
    const phase = slice.startsWith('K') ? '0' : slice.match(/^\d+/)[0];
    const milestone = slice.startsWith('K') ? '0' : slice.split('.')[0];
    sliceMilestone.set(slice, milestone);
    for (const step of row[2].match(new RegExp(STEP, 'g')) ?? []) {
      const kind = goSteps.has(step) || goJourneys.has(step.slice(0, 5)) ? 'go' : 'playwright';
      rows.push({ step, phase, milestone, slice, kind });
    }
  }

  // The milestones in §7 order. A slice may have no steps ("—"): K1, and one whose function was dropped.
  const milestoneOrder = [...new Set(['0', ...rows.map((r) => r.milestone)])];

  // Milestone: exactly a comma-separated list of the milestones being built ("1C, 1D"); each must
  // have rows in §7.
  const milestoneText = plan.match(/^\| \*\*Milestone\*\* \| ([^|]*?) \|/m)?.[1];
  if (milestoneText === undefined) throw new Error('PLAN Status: Milestone is missing');
  if (!/^\d+[A-Z]?(, \d+[A-Z]?)*$/.test(milestoneText))
    throw new Error(`PLAN Status: Milestone must be a list like "1C, 1D", not "${milestoneText}"`);
  const milestones = new Set(milestoneText.split(', '));
  for (const m of milestones)
    if (!milestoneOrder.includes(m)) throw new Error(`PLAN Status: Milestone ${m} has no slice in PLAN §7`);
  const currentMilestone = [...milestones].join(', ');

  // Finished slices: an explicit list, e.g. "K1–K10, 1A.1–1A.10, 1C.1, 1C.2" (a range is
  // <first>–<last> of one milestone, en dash or hyphen). Slices run in parallel lanes, so the
  // order of §7 says nothing about which are done.
  const finishedText = plan.match(/^\| \*\*Finished slices\*\* \| ([^|]*?) \|/m)?.[1];
  if (finishedText === undefined) throw new Error('PLAN Status: Finished slices is missing');
  const finished = parseFinished(finishedText, sliceMilestone, 'PLAN Status');

  // (a) Every slice of every milestone before the earliest one under Milestone is finished, so the
  // set cannot be emptied or hollowed out.
  const earliest = Math.min(...[...milestones].map((m) => milestoneOrder.indexOf(m)));
  for (const [slice, m] of sliceMilestone)
    if (milestoneOrder.indexOf(m) < earliest && !finished.has(slice))
      throw new Error(
        `PLAN Status: Finished slices lacks ${slice}, a slice of milestone ${m}, which comes before ${currentMilestone}`,
      );

  if (finished.size === 0) throw new Error('PLAN Status: Finished slices is empty; K1 at least is finished');

  // (b) The set only grows, no finished slice is hollowed out and the earliest milestone never
  // moves back, compared with each base (see the header and growthBases).
  const bases = growthBases();
  if (bases.length === 0)
    console.log(
      'steps: NOT CHECKED: no merge base with main or origin/main and no SCHULKERN_STEPS_BASE, so "Finished slices only grows" was skipped',
    );
  const headSlice = new Map(rows.map((r) => [r.step, r.slice]));
  let journeySteps = null;
  for (const base of bases) {
    const basePlan = base.read('docs/PLAN.md');
    if (basePlan === null) throw new Error(`step gate: the base ${base.name} has no docs/PLAN.md`);
    const baseText = basePlan.match(/^\| \*\*Finished slices\*\* \| ([^|]*?) \|/m)?.[1];
    if (baseText === undefined) {
      // One-time allowance: a base whose step gate does not read the row yet, i.e. the one change
      // that brings this gate to main. Every later base has the gate and the row, so it ends there.
      if ((base.read('ci/steps.mjs') ?? '').includes('Finished slices'))
        throw new Error(`step gate: the base ${base.name} reads Finished slices but its PLAN Status lacks the row`);
      console.log(`steps: the base ${base.name} predates Finished slices: growth not compared (one-time allowance)`);
      continue;
    }
    const baseFinished = parseFinished(baseText, null, base.name);
    for (const slice of baseFinished)
      if (!finished.has(slice))
        throw new Error(`PLAN Status: Finished slices drops ${slice}, which ${base.name} lists`);
    // Every step of a slice finished in the base is still in a finished slice, unless no journey
    // holds the step any more: moving steps out of a finished slice would hollow it out.
    for (const line of (base.read('e2e/steps.tsv') ?? '').split('\n').slice(1)) {
      const [step, , , slice] = line.split('\t');
      if (!step || !baseFinished.has(slice)) continue;
      const now = headSlice.get(step);
      if (now !== undefined && finished.has(now)) continue;
      journeySteps ??= stepsInJourneys();
      if (!journeySteps.has(step)) continue;
      throw new Error(
        `PLAN §7: ${step} belonged to the finished slice ${slice} in ${base.name}, now ${now ? `to the unfinished slice ${now}` : 'to no slice'}`,
      );
    }
    // An older base wrote prose after the milestone ("0 for the step gate (…)"): its leading token counts.
    const baseMilestones = (basePlan.match(/^\| \*\*Milestone\*\* \| ([^|]*?) \|/m)?.[1] ?? '')
      .split(', ')
      .map((m) => m.match(/^\d+[A-Z]?(?![^ ])/)?.[0])
      .filter((m) => m && milestoneOrder.includes(m));
    const baseEarliest = Math.min(...baseMilestones.map((m) => milestoneOrder.indexOf(m)));
    if (baseMilestones.length > 0 && earliest < baseEarliest)
      throw new Error(
        `PLAN Status: Milestone ${currentMilestone} moves before ${baseMilestones.join(', ')} of ${base.name}`,
      );
  }
  return { rows, milestones, currentMilestone, finished };
}

// The Needs graph and the boards of the pages that are not built yet (see the call in check).
function checkBoards(rows, finished) {
  const plan = read('docs/PLAN.md');
  const needs = new Map();
  for (const line of plan.split('\n')) {
    const m = line.match(/^\| \*\*((?:K\d+)|(?:\d+[A-H]\.\d+[a-z]?))\*\*/);
    if (!m) continue;
    const cells = line.split(' | ');
    const last = cells[cells.length - 1].replace(/ \|$/, '');
    needs.set(
      m[1],
      [...last.matchAll(/\b(K\d+|\d+[A-H]\.\d+[a-z]?)\b/g)].map((x) => x[1]),
    );
  }
  for (const [slice, list] of needs)
    for (const d of list) if (!needs.has(d)) fail(`PLAN: ${slice} needs ${d}, which has no slice row`);
  const state = new Map();
  const visit = (s, path) => {
    if (state.get(s) === 1) return fail(`PLAN: the Needs graph has a cycle: ${[...path, s].join(' -> ')}`);
    if (state.get(s) === 2) return;
    state.set(s, 1);
    for (const d of needs.get(s) ?? []) visit(d, [...path, s]);
    state.set(s, 2);
  };
  for (const s of needs.keys()) visit(s, []);

  // The boards of the pages that are not built yet: design/README §6, "| `Board` | slice | shows |".
  const builder = new Map();
  const toDraw = new Set();
  for (const line of read('design/README.md').split('\n')) {
    const m = line.match(/^\| `([A-Z][A-Za-z]+)`( \(to draw\))? \| (K\d+|\d+[A-H]\.\d+[a-z]?) \|/);
    if (!m) continue;
    const [, board, drawLater, slice] = m;
    if (builder.has(board)) fail(`design/README §6: the board ${board} has two rows`);
    builder.set(board, slice);
    if (drawLater) toDraw.add(board);
    if (!needs.has(slice)) fail(`design/README §6: the board ${board} names ${slice}, which has no slice row in PLAN`);
    if (finished.has(slice))
      fail(
        `design/README §6: the page ${board} is built (${slice} is finished): its board, its row and its (screens: …) go`,
      );
  }
  const drawn = new Set(
    readdirSync(join(root, 'design', 'project'))
      .filter((name) => name.endsWith('.dc.html'))
      .map((name) => name.replace(/(Phone)?\.dc\.html$/, ''))
      .filter((name) => name !== 'Main'),
  );
  for (const board of drawn)
    if (!builder.has(board)) fail(`design/project/${board}.dc.html has no row in design/README §6`);
  for (const board of builder.keys())
    if (!drawn.has(board) && !toDraw.has(board)) fail(`design/README §6: the board ${board} is not in design/project`);
  const text = new Map();
  for (const name of readdirSync(join(root, 'docs', 'user-journeys'))) {
    if (!/^UJ-.*\.md$/.test(name)) continue;
    let current = null;
    for (const line of read(`docs/user-journeys/${name}`).split('\n')) {
      const head = line.match(/^(?:### `|\| `)(UJ-\d{2}\.[SE]\d+)/);
      if (head) current = head[1];
      else if (line.startsWith('#')) current = null;
      if (current) text.set(current, (text.get(current) ?? '') + line + '\n');
    }
  }
  const closure = (s, seen = new Set()) => {
    for (const d of needs.get(s) ?? [])
      if (!seen.has(d)) {
        seen.add(d);
        closure(d, seen);
      }
    return seen;
  };
  for (const r of rows) {
    const reach = closure(r.slice);
    for (const m of (text.get(r.step) ?? '').matchAll(/\(screens: ([^)]*)\)/g))
      for (const b of m[1].matchAll(/`?([A-Z][A-Za-z]+)`?/g)) {
        const by = builder.get(b[1]);
        if (!by) fail(`${r.step} (slice ${r.slice}) names the board ${b[1]}, which design/README §6 does not list`);
        else if (by !== r.slice && !reach.has(by))
          fail(`${r.step} (slice ${r.slice}) names the board ${b[1]}, built in ${by}, which ${r.slice} does not need`);
      }
  }
}

// The step IDs that the journeys hold.
function stepsInJourneys() {
  const steps = new Set();
  for (const name of readdirSync(join(root, 'docs', 'user-journeys'))) {
    if (!name.endsWith('.md')) continue;
    for (const m of read(`docs/user-journeys/${name}`).matchAll(/^(?:### `|\| `)(UJ-\d{2}\.[SE]\d+)/gm))
      steps.add(m[1]);
  }
  return steps;
}

// The bases the Finished slices set is compared with:
// - --base-root=<dir>: one directory with the base's docs/PLAN.md, e2e/steps.tsv and ci/steps.mjs
//   (the selftest);
// - every first-parent commit of HEAD that changed the row (git log -G), so a shrinking push that
//   was cancelled, red or force-pushed over is judged by the next one;
// - CI=true: also SCHULKERN_STEPS_BASE, the commit before the push or the pull request's base
//   (gates.yml); missing, all zeros (a new branch) or not a commit fails;
// - locally: also SCHULKERN_STEPS_BASE if set, else the merge bases of HEAD with main and origin/main.
// SCHULKERN_STEPS_BASE equal to HEAD always fails: the check would compare HEAD with itself.
function growthBases() {
  // With --root (another tree, e.g. a selftest copy) the GIT_DIR and GIT_WORK_TREE that ci/gates.sh
  // sets for the real checkout must not leak in, or git would answer for the checkout instead.
  const gitEnv = { ...process.env };
  if (option('root')) for (const name of ['GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE']) delete gitEnv[name];
  const git = (...args) => {
    const r = spawnSync('git', ['-C', root, ...args], { encoding: 'utf8', env: gitEnv });
    return r.status === 0 ? r.stdout : null;
  };
  const fromRev = (rev, name = rev) => ({
    name,
    read: (path) => git('show', `${rev}:${path}`)?.replace(/\r\n/g, '\n') ?? null,
  });
  const dir = option('base-root');
  if (dir)
    return [
      {
        name: dir,
        read: (path) =>
          existsSync(join(dir, path)) ? readFileSync(join(dir, path), 'utf8').replace(/\r\n/g, '\n') : null,
      },
    ];
  const env = (process.env.SCHULKERN_STEPS_BASE ?? '').trim();
  const commit = (rev) => git('rev-parse', '--verify', '--quiet', `${rev}^{commit}`)?.trim() || null;
  const head = commit('HEAD');
  const bases = new Map();
  if (process.env.CI === 'true') {
    if (env === '')
      throw new Error(
        'step gate: CI=true needs SCHULKERN_STEPS_BASE (the commit before the push, or the pull request base)',
      );
    if (/^0+$/.test(env))
      throw new Error(
        'step gate: no usable base: SCHULKERN_STEPS_BASE is all zeros (a new branch); the gates run on pushes to main and on pull requests',
      );
  }
  if (env !== '' && !/^0+$/.test(env)) {
    const base = commit(env);
    if (!base) throw new Error(`step gate: no usable base: ${env} is not a commit in this checkout`);
    if (base === head)
      throw new Error(`step gate: the base ${env} is HEAD itself, so the growth check would compare HEAD with HEAD`);
    bases.set(base, env);
  } else {
    for (const ref of ['main', 'origin/main']) {
      if (!commit(ref)) continue;
      const base = git('merge-base', 'HEAD', ref)?.trim();
      if (base && base !== head) bases.set(base, `merge base with ${ref} (${base.slice(0, 12)})`);
    }
  }
  if (head) {
    const changed = git(
      'log',
      '--first-parent',
      '--format=%H',
      '-G',
      '\\*\\*Finished slices\\*\\*',
      'HEAD',
      '--',
      'docs/PLAN.md',
    );
    for (const sha of (changed ?? '').split('\n').map((s) => s.trim()))
      if (sha && sha !== head && !bases.has(sha)) bases.set(sha, `first-parent commit ${sha.slice(0, 12)}`);
  }
  return [...bases].map(([rev, name]) => fromRev(rev, name));
}

// The slices of a Finished slices cell; with known (slice → milestone) every slice must exist in §7.
function parseFinished(finishedText, known, where) {
  const finished = new Set();
  for (const token of finishedText.split(',').map((t) => t.trim().replace(/`/g, ''))) {
    if (token === '') continue;
    const range = token.match(/^(K|\d+[A-Z]\.)(\d+)\s*[–-]\s*(K|\d+[A-Z]\.)?(\d+)$/);
    if (range && range[3] !== undefined && range[3] !== range[1])
      throw new Error(
        `${where}: Finished slices: the range ${token} spans two milestones; list each milestone on its own`,
      );
    const ids = range
      ? Array.from({ length: Number(range[4]) - Number(range[2]) + 1 }, (_, i) => `${range[1]}${Number(range[2]) + i}`)
      : [token];
    if (ids.length === 0) throw new Error(`${where}: Finished slices: empty range ${token}`);
    for (const id of ids) {
      if (known && !known.has(id))
        throw new Error(`${where}: Finished slices names ${id}, which PLAN §7 does not list`);
      finished.add(id);
    }
  }
  return finished;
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

  // The suite as `playwright test --list --reporter=json` collects it: every test of it in every
  // project must be in the report, so a shard that did not report (or a report cut short) fails.
  const listPath = option('playwright-list');
  let unreported = null;
  if (listPath !== undefined) {
    unreported = [];
    if (!existsSync(listPath)) unreported.push(`not measured: no list of the suite at ${listPath}`);
    else {
      const key = (spec, test) => `${spec.file}:${spec.line}:${spec.column} ${spec.title} [${test.projectName}]`;
      const collect = (path) => {
        const keys = new Set();
        const walk = (suite) => {
          for (const spec of suite.specs ?? []) for (const test of spec.tests ?? []) keys.add(key(spec, test));
          for (const child of suite.suites ?? []) walk(child);
        };
        for (const suite of JSON.parse(readFileSync(path, 'utf8')).suites ?? []) walk(suite);
        return keys;
      };
      const listed = collect(listPath);
      const reported = specs && playwrightPath ? collect(playwrightPath) : new Set();
      if (listed.size === 0) unreported.push('not measured: the list of the suite holds no test');
      for (const k of listed) if (!reported.has(k)) unreported.push(k);
    }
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
    unreported,
    missingPlaywrightReport: playwrightPath !== undefined && !specs,
    verdict(row, tag) {
      if (row.kind === 'playwright') {
        if (!specs) return 'not measured: no Playwright report (run the journeys gate)';
        const tagged = specs.filter((s) => new RegExp(`@${row.step.replace('.', '\\.')}\\b`).test(s.title));
        if (tagged.length !== 1)
          return `the Playwright report holds ${tagged.length} tests with this tag (commented out, or not collected?)`;
        // The project whose result counts follows from the name of the spec file; a step listed under "Phone"
        // counts only when it also passed at 390 px.
        const projects = projectsOf(suiteOfSpec(tag.path));
        for (const project of phone.has(row.step) ? [projects.desktop, projects.phone] : [projects.desktop]) {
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

// The sentence of PLAN that says how many steps and slices the phases hold, as §7 and the journeys count them; null without one.
function phaseNumbers(rows) {
  const old = read('docs/PLAN.md').match(/^Phases 0–2 hold .*? steps are in no phase/m)?.[0];
  if (!old) return null;
  const of = (first, last) => rows.filter((r) => Number(r.phase) >= first && Number(r.phase) <= last);
  const slices = (list) => new Set(list.map((r) => r.slice)).size;
  const [early, third, later] = [of(0, 2), of(3, 3), of(4, 11)];
  const each = [0, 1, 2].map((p) => of(p, p).length).join(' · ');
  const now =
    `Phases 0–2 hold ${early.length} steps (${each}) in ${slices(early)} slices, ` +
    `Phase 3 holds ${third.length} in ${slices(third)} slices and ` +
    `phases 4–11 hold ${later.length} in ${slices(later)} slices; ` +
    `${[...stepsInJourneys()].filter((s) => !rows.some((r) => r.step === s)).length} steps are in no phase`;
  return { old, now };
}

// The documents that say how much the specification holds, with the text as it stands and as it is counted.
function specNumbers() {
  const count = (text, re) => (text.match(re) ?? []).length;
  const files = ['customer', 'technical'].flatMap((d) =>
    readdirSync(join(root, 'docs', 'requirements', d)).map((name) => `docs/requirements/${d}/${name}`),
  );
  const requirements = files
    .filter((f) => f.endsWith('.md'))
    .map(read)
    .join('\n');
  const of = (priority) =>
    count(requirements, new RegExp(`^\\| \`REQ-[A-Z]+-[A-Z]+-\\d{3}\` \\| ${priority} \\|`, 'gm'));
  const all = count(requirements, /^\| `REQ-[A-Z]+-[A-Z]+-\d{3}`/gm);
  const [must, should, could] = ['MUST', 'SHOULD', 'COULD'].map(of);
  if (must + should + could !== all)
    fail(`${all - must - should - could} requirements have no priority MUST, SHOULD or COULD`);
  const journeys = readdirSync(join(root, 'docs', 'user-journeys')).filter((name) => /^UJ-.*\.md$/.test(name)).length;
  const steps = new Set(stepsInJourneys()).size;
  const personas = count(read('docs/user-profiles/PROFILES.md'), /^\| `UP-\d{2}`/gm);
  const decisions = count(read('docs/DECISIONS.md'), /^### ADR-\d{2}/gm);
  return [
    [
      'docs/requirements/README.md',
      /^## Catalogue: .*$/m,
      `## Catalogue: ${all} Requirements (${must} MUST · ${should} SHOULD · ${could} COULD)`,
    ],
    ...[...read('docs/requirements/README.md').matchAll(/^(\| .* \| `(REQ-[A-Z]+-[A-Z]+)` \| .* \|) +\d+ \|$/gm)].map(
      (m) => [
        'docs/requirements/README.md',
        m[0],
        `${m[1]} ${count(requirements, new RegExp(`^\\| \`${m[2]}-\\d{3}\``, 'gm'))} |`,
      ],
    ),
    [
      'README.md',
      /^\| 🗂️ Specification \|.*$/mu,
      `| 🗂️ Specification | **${all}** requirements · **${journeys}** journeys · **${steps}** tested steps · **${personas}** personas · **${decisions}** ADRs | CI gate |`,
    ],
  ].map(([path, where, now]) => ({
    path,
    old: read(path).match(where instanceof RegExp ? where : literal(where))?.[0] ?? '',
    now,
  }));
}
const literal = (text) => new RegExp(text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));

const { rows, milestones, currentMilestone, finished } = parsePlan();
const command = process.argv[2];

if (command === 'write') {
  writeFileSync(join(root, 'e2e', 'steps.tsv'), toTsv(rows));
  const numbers = phaseNumbers(rows);
  if (numbers)
    writeFileSync(
      join(root, 'docs', 'PLAN.md'),
      read('docs/PLAN.md').replace(numbers.old, () => numbers.now),
    );
  for (const { path, old, now } of specNumbers())
    if (old)
      writeFileSync(
        join(root, path),
        read(path).replace(old, () => now),
      );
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
  const numbers = phaseNumbers(rows);
  if (!numbers) fail('PLAN: the sentence "Phases 0–2 hold … steps are in no phase" is missing');
  else if (numbers.old !== numbers.now)
    fail(`PLAN says "${numbers.old}", counted: "${numbers.now}"; the orchestrator runs: node ci/steps.mjs write`);

  for (const { path, old, now } of specNumbers())
    if (old !== now) fail(`${path} says "${old}", counted: "${now}"; the orchestrator runs: node ci/steps.mjs write`);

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

  // 1a. every Playwright step has a suite (ci/suites.mjs), and what a finished slice needs is in the list of features
  const features = readFeatures(root);
  const known = (suite) => suite === 'core' || (suite === 'all' ? features.length > 1 : features.includes(suite));
  const suites = new Map();
  for (const name of readdirSync(join(root, 'docs', 'user-journeys'))) {
    const journey = name.match(/^(UJ-\d{2}).*\.md$/)?.[1];
    if (!journey) continue;
    const { of, problems } = journeySuites(journey, read(`docs/user-journeys/${name}`));
    for (const problem of problems) fail(problem);
    for (const r of rows) if (r.step.startsWith(`${journey}.`)) suites.set(r.step, of(r.step));
  }
  for (const r of rows)
    if (r.kind === 'playwright' && suites.get(r.step) === undefined)
      fail(`${r.step}: the Features line of its journey does not say with which features it runs (ci/suites.mjs)`);
  for (const file of walk(join(root, 'e2e'), (n) => n.endsWith('.spec.ts'))) {
    const suite = suiteOfSpec(relative(root, file).replaceAll('\\', '/'));
    if (!known(suite))
      fail(
        `${relative(root, file).replaceAll('\\', '/')}: no project runs it: ` +
          (suite === 'all'
            ? 'all needs two features in e2e/features.txt'
            : `e2e/features.txt lacks the feature ${suite}`),
      );
  }

  // 1b. boards and needs: the Needs graph of the slice tables (PLAN §4) has no cycle; design/README §6
  // and design/project hold the same boards, only of pages that no finished slice has built; and every
  // board a step names is built by its own slice or by a slice it needs, transitively.
  checkBoards(rows, finished);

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
    const suite = suites.get(tag.step);
    if (row && suite !== undefined && suiteOfSpec(tag.path) !== suite)
      fail(
        `${tag.where}: ${tag.step} runs in the project ${projectsOf(suite).desktop} (the Features line of its journey), so its spec must be named ` +
          `${suite === 'core' ? '<name>.spec.ts' : `<name>.${suite}.spec.ts`}`,
      );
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
    } else if (milestones.has(r.milestone)) {
      const where =
        r.kind === 'playwright' ? `playwright in ${projectsOf(suites.get(r.step) ?? 'core').desktop}` : r.kind;
      if (!t) open.push(`${r.step} (${r.slice}, ${where}): no test yet`);
      else if (t.fixme) open.push(`${r.step} (${r.slice}, ${where}): test.fixme at ${t.where}`);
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
      // Lanes build in two milestones at once, so a tagged test.fixme of any unfinished slice may be skipped.
      const openFixme = row && !finished.has(row.slice) && tests.get(step)?.fixme === true;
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
  // 7. every test the suite holds is in the report (a shard that did not report fails here)
  if (results?.unreported?.length) {
    const [first] = results.unreported;
    fail(
      first.startsWith('not measured')
        ? first
        : `not measured: the Playwright report lacks ${results.unreported.length} test runs of the suite (a shard that did not report?), the first: ${first}`,
    );
  }

  for (const line of open) console.log(`steps: open in milestone ${currentMilestone}: ${line}`);
  const inMilestone = rows.filter((r) => milestones.has(r.milestone)).length;
  console.log(
    `steps: ${rows.length} steps in phases 0-${Math.max(...rows.map((r) => Number(r.phase)))}; finished slices (${finished.size}): ${green} of ${required} required tests ` +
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
