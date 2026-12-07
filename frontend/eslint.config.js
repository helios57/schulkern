// @ts-check
// ESLint flat config, from the NgGoRPC demo-app template (ESLint 10 + angular-eslint 22).
const eslint = require('@eslint/js');
const tseslint = require('typescript-eslint');
const angular = require('angular-eslint');

// Strict CSP (AGENTS.md §5): one global stylesheet, no component styles.
const NO_COMPONENT_STYLES = {
  selector: "Decorator[expression.callee.name='Component'] Property[key.name=/^(styles|styleUrl|styleUrls)$/]",
  message: 'No component styles: the CSP is style-src self. Use the global stylesheet.',
};
// The keys are typed (core/i18n/keys.ts): `ng build` fails on a key no dictionary holds. A cast
// switches that off, so it is allowed only in specs (for keys of dictionaries a spec makes up).
const NO_KEY_CAST = 'No cast to I18nKey: the key must be one that the de-CH dictionaries hold (core/i18n/keys.ts).';
const NO_I18N_KEY_CASTS = [
  { selector: "TSAsExpression > TSTypeReference[typeName.name='I18nKey']", message: NO_KEY_CAST },
  { selector: "TSTypeAssertion > TSTypeReference[typeName.name='I18nKey']", message: NO_KEY_CAST },
  { selector: "TSSatisfiesExpression > TSTypeReference[typeName.name='I18nKey']", message: NO_KEY_CAST },
];
// AGENTS.md §6.1: a test that does not run proves nothing. Vitest counts it.skip, it.todo,
// describe.skip and a focused run as success; ci/vitest-report.mjs judges the results as well.
const NO_SKIP =
  'A test that does not run, or is expected to fail, proves nothing: no .skip, .todo, .only, .skipIf, .runIf or .fails, no xit, xdescribe, fit or fdescribe.';
const NO_SKIPPED_TESTS = [
  { selector: 'MemberExpression[property.name=/^(skip|todo|only|skipIf|runIf|fails)$/]', message: NO_SKIP },
  {
    selector: 'MemberExpression[computed=true][property.value=/^(skip|todo|only|skipIf|runIf|fails)$/]',
    message: NO_SKIP,
  },
  { selector: 'CallExpression[callee.name=/^(xit|xtest|xdescribe|fit|fdescribe)$/]', message: NO_SKIP },
  // const { skip } = it; const t = describe: the rules above would not see what is called afterwards.
  { selector: 'VariableDeclarator[init.name=/^(it|test|describe|suite)$/]', message: NO_SKIP },
  { selector: 'VariableDeclarator[init.object.name=/^(it|test|describe|suite)$/]', message: NO_SKIP },
  { selector: 'ObjectPattern > Property[key.name=/^(skip|todo|only|skipIf|runIf|fails)$/]', message: NO_SKIP },
];

module.exports = tseslint.config(
  { ignores: ['dist/', '.angular/', 'src/gen/', 'node_modules/'] },
  {
    files: ['**/*.ts'],
    extends: [eslint.configs.recommended, ...tseslint.configs.recommended, ...angular.configs.tsRecommended],
    processor: angular.processInlineTemplates,
    languageOptions: {
      parserOptions: { projectService: true, tsconfigRootDir: __dirname },
    },
    rules: {
      '@angular-eslint/prefer-signals': 'error',
      '@angular-eslint/prefer-signal-model': 'error',
      '@angular-eslint/prefer-output-readonly': 'error',
      '@angular-eslint/no-uncalled-signals': 'error',
      '@angular-eslint/no-async-lifecycle-method': 'error',
      '@angular-eslint/no-implicit-take-until-destroyed': 'error',
      '@angular-eslint/directive-selector': ['error', { type: 'attribute', prefix: 'sk', style: 'camelCase' }],
      '@angular-eslint/component-selector': ['error', { type: 'element', prefix: 'sk', style: 'kebab-case' }],
      'no-restricted-syntax': ['error', NO_COMPONENT_STYLES, ...NO_I18N_KEY_CASTS],
    },
  },
  {
    // An options list replaces the one above, it does not add to it.
    files: ['**/*.spec.ts'],
    rules: {
      'no-restricted-syntax': ['error', NO_COMPONENT_STYLES, ...NO_SKIPPED_TESTS],
    },
  },
  {
    files: ['**/*.html'],
    extends: [...angular.configs.templateRecommended, ...angular.configs.templateAccessibility],
    rules: {
      '@angular-eslint/template/prefer-self-closing-tags': 'error',
      '@angular-eslint/template/prefer-template-literal': 'error',
      '@angular-eslint/template/prefer-at-empty': 'error',
      '@angular-eslint/template/prefer-contextual-for-variables': 'error',
      '@angular-eslint/template/prefer-ngsrc': 'error',
      '@angular-eslint/template/no-duplicate-attributes': 'error',
      // $any() switches the template type check off, and with it the check of the i18n keys.
      '@angular-eslint/template/no-any': 'error',
      '@angular-eslint/template/no-inline-styles': ['error', { allowNgStyle: false, allowBindToStyle: true }],
    },
  },
);
