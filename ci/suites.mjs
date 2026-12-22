// The suites of the journey tests (AGENTS.md §6.4): with which features a step runs, and in which Playwright projects.
//
//   suite "core"        core without any feature: projects core-only and phone; every spec without a feature in its name
//   suite "<feature>"   core and this feature alone: projects alone-<feature> and phone-<feature>; *.<feature>.spec.ts
//   suite "all"         every feature of the list, for a step that needs two of them: projects all and phone-all; *.all.spec.ts
//
// The one list of features is e2e/features.txt, one per line: a new feature is one new line. e2e/playwright.config.ts makes the
// projects from it and ci/steps.mjs judges the reports with it. The shards (ci/shard-plan.mjs) and the CI workflow split and run
// spec files, whatever features there are, so they need no list.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/** The features of e2e/features.txt; "#" starts a comment. */
export function readFeatures(root) {
  return readFileSync(join(root, 'e2e', 'features.txt'), 'utf8')
    .split('\n')
    .map((line) => line.replace(/#.*/, '').trim())
    .filter((line) => line !== '');
}

/** The suite a spec file belongs to, by its name. */
export const suiteOfSpec = (path) => path.match(/\.([^./]+)\.spec\.ts$/)?.[1] ?? 'core';

/** The projects of a suite: the desktop one, which every step needs, and the one that repeats the @phone steps. */
export function projectsOf(suite) {
  if (suite === 'core') return { desktop: 'core-only', phone: 'phone' };
  if (suite === 'all') return { desktop: 'all', phone: 'phone-all' };
  return { desktop: `alone-${suite}`, phone: `phone-${suite}` };
}

// "- **Features:** …" of a journey header. What it reads, the rest of the line is prose:
//   <who> for every step            the suite of every step that no list names; also "core only" and "all enabled"
//   <who>[ only][ (…)]: S1, S3–S5 (…) and E2      the suite of these steps
// <who> is "core", "`finance`", "core + `epochs`" (one feature: that suite), "`finance` + `meals`" (two: all) or "all enabled".
const NAME = String.raw`(?:[Cc]ore|\x60[a-z0-9]+\x60)`;
const WHO = String.raw`(?:[Aa]ll enabled|${NAME}(?: (?:\+|with) ${NAME})*)`;
const ITEM = String.raw`[SE]\d+(?:–[SE]?\d+)?(?: \([^)]*\))?`;
const DEFAULT = new RegExp(String.raw`(${WHO}) for every step|([Cc]ore) only\b(?!:)|([Aa]ll enabled)(?!:| \()`);
const LIST = new RegExp(
  String.raw`(${WHO})(?: without \x60[a-z0-9]+\x60)?(?: only)?(?: \([^)]*\))?: (${ITEM}(?:(?:, | and )${ITEM})*)`,
  'g',
);

const suiteOf = (who) => {
  if (/^all enabled$/i.test(who)) return 'all';
  const features = [...new Set([...who.matchAll(/`([a-z0-9]+)`/g)].map((m) => m[1]))];
  return features.length === 0 ? 'core' : features.length === 1 ? features[0] : 'all';
};

/** The suites of a journey by its header: { of(step) → suite or undefined, problems }. */
export function journeySuites(journey, text) {
  const line = text.match(/^- \*\*Features:\*\* (.*)$/m)?.[1];
  if (line === undefined) return { of: () => undefined, problems: [`${journey} has no Features line`] };
  const problems = [];
  const named = new Map();
  for (const [, who, list] of line.matchAll(LIST)) {
    const suite = suiteOf(who);
    // Without the remarks in brackets, which may name other steps.
    for (const [, letter, from, , to] of list.replace(/ \([^)]*\)/g, '').matchAll(/([SE])(\d+)(–[SE]?(\d+))?/g))
      for (let n = Number(from); n <= Number(to ?? from); n++) {
        const step = `${journey}.${letter}${n}`;
        if (named.has(step) && named.get(step) !== suite)
          problems.push(
            `${step} stands under ${named.get(step)} and under ${suite} in the Features line of its journey`,
          );
        named.set(step, suite);
      }
  }
  const all = line.match(DEFAULT);
  const rest = all ? suiteOf(all[1] ?? all[2] ?? all[3]) : undefined;
  return { of: (step) => named.get(step) ?? rest, problems };
}
