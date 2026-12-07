// @ts-check
import eslint from '@eslint/js';
import tseslint from 'typescript-eslint';

const NO_WAIT = 'No fixed waits: assert the state, or move the clock and quiesce.';
const NO_SKIP =
  'A test that does not run, or is expected to fail, proves nothing: no .only, .skip, .fail or .slow, ' +
  'no describe.fixme and no test.fixme() inside a test. The only form is test.fixme("title @UJ-xx.Sy", …) ' +
  'for a step of a slice that is not finished (the step gate lists it).';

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
      'no-restricted-syntax': [
        'error',
        { selector: "CallExpression[callee.property.name='waitForTimeout']", message: NO_WAIT },
        { selector: "CallExpression[callee.name='setTimeout']", message: NO_WAIT },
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
