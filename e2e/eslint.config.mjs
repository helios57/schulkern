// @ts-check
import eslint from '@eslint/js';
import tseslint from 'typescript-eslint';

const NO_WAIT = 'No fixed waits: assert the state, or move the clock and quiesce.';
const NO_SKIP =
  'A test that does not run, or is expected to fail, proves nothing: no .only, .skip, .fail or .slow, ' +
  'no describe.fixme and no test.fixme() inside a test. The only form is test.fixme("title @UJ-xx.Sy", …) ' +
  'for a step of a slice that is not finished (the step gate lists it).';

const NO_DESTRUCTURE =
  'Call test.… as written: no destructuring and no alias of `test` (const { skip } = test), which would hide a skipped or focused test from the rules.';

const NO_TIMEOUT =
  'No waiting time of its own: "live" is 2 s, set once (fixtures/live.ts, playwright.config.ts). ' +
  'No timeout or intervals option on expect(…), expect.poll(…), a matcher, an action or a navigation; ' +
  'an assertion that needs longer points at something slow.';

const NO_RAW_CONTEXT =
  'Only watched pages: use the fixtures `page`, `newTab()` (a further page of the same person) and `newPage()` ' +
  '(a page in a further browser context, a second person). ' +
  'A context or page opened by hand is not watched for CSP violations and uncaught errors.';

// AGENTS.md §6.1: no fixed waits, no focused, skipped or expected-to-fail tests. The step gate
// (ci/steps.mjs) judges the results; these rules keep the sources honest as well.
// Timers are fixed waits too, whichever way they are reached.
const HONEST_TESTS = [
  { selector: "CallExpression[callee.property.name='waitForTimeout']", message: NO_WAIT },
  { selector: 'CallExpression[callee.name=/^(setTimeout|setInterval)$/]', message: NO_WAIT },
  // globalThis.setTimeout(…), window.setInterval(…)
  { selector: 'CallExpression[callee.property.name=/^(setTimeout|setInterval)$/]', message: NO_WAIT },
  // import('node:timers/promises') and require('timers')
  { selector: 'ImportExpression[source.value=/^(node:)?timers/]', message: NO_WAIT },
  { selector: "CallExpression[callee.name='require'][arguments.0.value=/^(node:)?timers/]", message: NO_WAIT },
  // const { skip, fixme } = test; const { skip } = test.describe; const t = test: the rules
  // below look at member expressions and would not see what is called afterwards.
  { selector: "VariableDeclarator[init.name='test']", message: NO_DESTRUCTURE },
  { selector: "VariableDeclarator[id.type='ObjectPattern'][init.object.name='test']", message: NO_DESTRUCTURE },
  { selector: "AssignmentExpression[right.name='test']", message: NO_DESTRUCTURE },
  {
    selector: "AssignmentExpression[left.type='ObjectPattern'][right.object.name='test']",
    message: NO_DESTRUCTURE,
  },
  // the same from any object, also in a parameter list: ({}, { skip }) => …
  { selector: 'ObjectPattern > Property[key.name=/^(only|skip|fail|slow|fixme)$/]', message: NO_DESTRUCTURE },
  // test.only, test.skip, test.fail, test.slow, test.describe.skip, testInfo.skip, … on any object
  { selector: 'MemberExpression[property.name=/^(only|skip|fail|slow)$/]', message: NO_SKIP },
  // the same written as test['skip']
  {
    selector: 'MemberExpression[computed=true][property.value=/^(only|skip|fail|slow|fixme)$/]',
    message: NO_SKIP,
  },
  // fixme on anything but `test` itself: test.describe.fixme, testInfo.fixme
  { selector: "MemberExpression[property.name='fixme']:not([object.name='test'])", message: NO_SKIP },
  // test.fixme that is not called with a tagged title: test.fixme(), test.fixme(condition, …), a bare reference
  {
    selector:
      "MemberExpression[object.name='test'][property.name='fixme']:not(CallExpression[arguments.0.value=/@UJ-[0-9]{2}[.][SE][0-9]+/] > .callee)",
    message: NO_SKIP,
  },
];

// A longer timeout is a fixed wait in disguise, and shorter intervals hide a slow page:
// expect(x, { timeout }), expect.poll(f, { timeout, intervals }), toHaveText('…', { timeout }),
// toPass({ intervals }), click({ timeout }), goto(url, { timeout }), written as a name or as a string.
const NO_OWN_TIMEOUTS = [
  { selector: 'ObjectExpression > Property[key.name=/^(timeout|intervals)$/]', message: NO_TIMEOUT },
  { selector: 'ObjectExpression > Property[key.value=/^(timeout|intervals)$/]', message: NO_TIMEOUT },
  // page.setDefaultTimeout(…), context.setDefaultNavigationTimeout(…); test.setTimeout(…) is a
  // setTimeout call and caught above.
  { selector: 'CallExpression[callee.property.name=/^setDefault(Navigation)?Timeout$/]', message: NO_TIMEOUT },
];

// AGENTS.md §6.3: the CSP watcher runs on every page of every test. Only fixtures/ opens contexts
// and pages, and it watches each one (fixtures/index.ts).
const WATCHED_PAGES_ONLY = [
  {
    selector: 'CallExpression[callee.property.name=/^(newContext|newPage|launchPersistentContext)$/]',
    message: NO_RAW_CONTEXT,
  },
  {
    selector:
      'CallExpression[callee.computed=true][callee.property.value=/^(newContext|newPage|launchPersistentContext)$/]',
    message: NO_RAW_CONTEXT,
  },
  // const { newContext } = browser, also in a parameter list: the rules above would not see the call.
  {
    selector: 'ObjectPattern > Property[key.name=/^(newContext|launchPersistentContext)$/]',
    message: NO_RAW_CONTEXT,
  },
];

export default tseslint.config(
  { ignores: ['node_modules/', 'test-results/', 'video-results/', 'playwright-report/', 'gallery/', '.bin/'] },
  {
    files: ['**/*.ts'],
    extends: [eslint.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: { parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname } },
    rules: {
      '@typescript-eslint/no-floating-promises': 'error',
      'no-restricted-imports': [
        'error',
        {
          // timers, timers/promises, node:timers, node:timers/promises
          patterns: [{ regex: '^(node:)?timers(/|$)', message: NO_WAIT }],
        },
      ],
      'no-restricted-syntax': ['error', ...HONEST_TESTS, ...NO_OWN_TIMEOUTS, ...WATCHED_PAGES_ONLY],
    },
  },
  // An options list replaces the one above, it does not add to it.
  {
    // The fixtures open the contexts and pages they watch.
    files: ['fixtures/**/*.ts'],
    rules: { 'no-restricted-syntax': ['error', ...HONEST_TESTS, ...NO_OWN_TIMEOUTS] },
  },
  {
    // The pacing of the how-to videos (PLAN V1): the one fixed wait of e2e/, page.waitForTimeout in
    // Recorder.shot(), which runs only in the project `video` (no gate). Every other rule stays:
    // no timers, no own timeouts, no skipped tests. Nowhere else may wait.
    files: ['fixtures/video.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...HONEST_TESTS.filter((rule) => !rule.selector.includes("'waitForTimeout'")),
        ...NO_OWN_TIMEOUTS,
      ],
    },
  },
  {
    // The one file that sets waiting times: the time a test may take, an action, a navigation.
    // The timeout of the assertions is "live" and nothing else.
    files: ['playwright.config.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...HONEST_TESTS,
        ...WATCHED_PAGES_ONLY,
        {
          selector: "Property[key.name='expect'] Property[key.name='timeout']:not([value.name='LIVE_MS'])",
          message: NO_TIMEOUT,
        },
        { selector: "Property[key.name='expect'] Property[key.name='intervals']", message: NO_TIMEOUT },
      ],
    },
  },
);
