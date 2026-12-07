// @ts-check
import eslint from '@eslint/js';
import tseslint from 'typescript-eslint';

export default tseslint.config(
  { ignores: ['node_modules/', 'test-results/', 'playwright-report/', 'gallery/', '.bin/'] },
  {
    files: ['**/*.ts'],
    extends: [eslint.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: { parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname } },
    rules: {
      '@typescript-eslint/no-floating-promises': 'error',
      // AGENTS.md §6.1: no fixed waits, no focused or skipped tests (test.fixme is the step gate's business).
      'no-restricted-syntax': [
        'error',
        {
          selector: "CallExpression[callee.property.name='waitForTimeout']",
          message: 'No fixed waits: assert the state, or move the clock and quiesce.',
        },
        {
          selector: "CallExpression[callee.name='setTimeout']",
          message: 'No fixed waits: assert the state, or move the clock and quiesce.',
        },
        {
          selector: "MemberExpression[object.name='test'][property.name=/^(only|skip)$/]",
          message: 'No test.only and no test.skip.',
        },
      ],
    },
  },
);
