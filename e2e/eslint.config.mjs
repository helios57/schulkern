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

export default tseslint.config(
  { ignores: ['node_modules/', 'test-results/', 'playwright-report/', 'gallery/', '.bin/'] },
  {
    files: ['**/*.ts'],
    extends: [eslint.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: { parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname } },
    rules: {
      '@typescript-eslint/no-floating-promises': 'error',
      // AGENTS.md §6.1: no fixed waits, no focused, skipped or expected-to-fail tests. The step gate
      // (ci/steps.mjs) judges the results; these rules keep the sources honest as well.
      // Timers are fixed waits too, whichever way they are reached.
      'no-restricted-imports': [
        'error',
        {
          // timers, timers/promises, node:timers, node:timers/promises
          patterns: [{ regex: '^(node:)?timers(/|$)', message: NO_WAIT }],
        },
      ],
      'no-restricted-syntax': [
        'error',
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
      ],
    },
  },
);
