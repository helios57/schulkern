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
// AGENTS.md §6.1: no fixed waits. A spec that waits on a real timer is slow and flaky; fake timers
// (vi.useFakeTimers, vi.advanceTimersByTime) move the time instead.
const NO_WAIT = 'No fixed waits in a spec: assert the state, or use fake timers (vi.useFakeTimers) and advance them.';
const NO_TIMERS_IN_SPECS = [
  { selector: 'CallExpression[callee.name=/^(setTimeout|setInterval)$/]', message: NO_WAIT },
  // globalThis.setTimeout(…), window.setInterval(…)
  { selector: 'CallExpression[callee.property.name=/^(setTimeout|setInterval)$/]', message: NO_WAIT },
  {
    selector: 'CallExpression[callee.computed=true][callee.property.value=/^(setTimeout|setInterval)$/]',
    message: NO_WAIT,
  },
];
// AGENTS.md §5: business time is the server's (Europe/Zurich, from WhoAmI); a device's clock and
// zone are whatever its owner set. The one file that may read the browser clock is
// core/browser-clock.ts, for what happens on the device only. performance.now() measures a
// duration and is fine; new Date(value) converts and is fine.
const NO_CLOCK =
  'No browser clock: "today" and every business time come from the server (WhoAmI). For a time on the device only, use deviceNow() of core/browser-clock.ts.';
const NO_BROWSER_CLOCK = [
  { selector: "NewExpression[callee.name='Date'][arguments.length=0]", message: NO_CLOCK },
  // Date() without new: the current time as a string
  { selector: "CallExpression[callee.name='Date']", message: NO_CLOCK },
  { selector: "CallExpression[callee.object.name='Date'][callee.property.name='now']", message: NO_CLOCK },
  { selector: "CallExpression[callee.object.name='Date'][callee.property.value='now']", message: NO_CLOCK },
  // new globalThis.Date(), window.Date.now()
  { selector: "NewExpression[callee.property.name='Date'][arguments.length=0]", message: NO_CLOCK },
  { selector: "CallExpression[callee.object.property.name='Date'][callee.property.name='now']", message: NO_CLOCK },
  // const D = Date; const { now } = Date: the rules above would not see what is called afterwards.
  { selector: "VariableDeclarator[init.name='Date']", message: NO_CLOCK },
  {
    selector: "MemberExpression[object.name='Date'][property.name='now']:not(CallExpression > .callee)",
    message: NO_CLOCK,
  },
];

/** A failed navigation does not throw (app.config.ts): a page of the sign-in would say for good that the next one is opening. */
const NO_BARE_NAVIGATION = [
  {
    selector: "CallExpression[callee.property.name='navigateByUrl']",
    message: 'NavigationNote.goTo() says whether the page opened (core/navigation-note.ts).',
  },
];

// Whose page sends a request is said in one place, for every request (core/page-owner.ts).
const ONE_FETCH = 'Ask the server through PageOwner.fetch: it says whose page asks (AUTH-AND-SECURITY §2).';
const NO_FETCH = [
  { selector: "CallExpression[callee.name='fetch']", message: ONE_FETCH },
  {
    // window.fetch, this.document.defaultView.fetch; PageOwner is always called owner, and a page may have a method of that name.
    selector:
      "CallExpression[callee.property.name='fetch']:not([callee.object.name='owner']):not([callee.object.property.name='owner']):not([callee.object.type='ThisExpression'])",
    message: ONE_FETCH,
  },
  { selector: "ImportSpecifier[imported.name='HttpClient']", message: ONE_FETCH },
  { selector: 'NewExpression[callee.name=/^(XMLHttpRequest|EventSource)$/]', message: ONE_FETCH },
  { selector: "CallExpression[callee.object.name='navigator'][callee.property.name='sendBeacon']", message: ONE_FETCH },
];

// A part that loads on its own, or its texts, asks again when the connection is back (core/lazy-card.ts); a bare call stays without it for good when the network
// or the server is away for a moment. A route is another matter: its page does not open, and says so (BY_THEMSELVES).
const TEXTS_MESSAGE = 'A card brings its texts with cardTexts() of core/lazy-card.ts: they come with the connection.';
const NO_LOST_PARTS = [
  { selector: "CallExpression[callee.property.name='register'][callee.object.name='i18n']", message: TEXTS_MESSAGE },
  {
    selector: "CallExpression[callee.property.name='register'][callee.object.property.name='i18n']",
    message: TEXTS_MESSAGE,
  },
  {
    selector:
      "CallExpression[callee.property.name='register'] > MemberExpression > CallExpression > Identifier[name='I18n']",
    message: TEXTS_MESSAGE,
  },
  {
    selector:
      "ImportExpression:not(CallExpression[callee.name='lazyCard'] *):not(CallExpression[callee.property.name='cardOf'] *)",
    message:
      'A part of a page or of the shell loads with lazyCard() of core/lazy-card.ts: it comes with the connection.',
  },
];

/** The files where a part is loaded and not lost: a page that does not open says so, and a click can be repeated. */
const BY_THEMSELVES = [
  'src/app/**/*.routes.ts',
  'src/app/**/*.i18n.ts',
  'src/app/app.config.ts',
  'src/app/core/shell/features.ts',
  'src/app/core/i18n/i18n.ts',
  'src/app/core/lazy-card.ts',
  'src/app/core/calendar/calendar.ts',
  'src/app/ui/date-input.ts',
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
      'no-restricted-syntax': [
        'error',
        NO_COMPONENT_STYLES,
        ...NO_I18N_KEY_CASTS,
        ...NO_BROWSER_CLOCK,
        ...NO_FETCH,
        ...NO_LOST_PARTS,
      ],
    },
  },
  {
    // The one fetch, and the school's public name and theme, which the page reads before anybody is known.
    files: ['src/app/core/page-owner.ts', 'src/app/core/school.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        NO_COMPONENT_STYLES,
        ...NO_I18N_KEY_CASTS,
        ...NO_BROWSER_CLOCK,
        ...NO_LOST_PARTS,
      ],
    },
  },
  {
    files: ['src/app/core/auth/**/*.ts', 'src/app/core/account/**/*.ts', 'src/app/core/notifications/**/*.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        NO_COMPONENT_STYLES,
        ...NO_I18N_KEY_CASTS,
        ...NO_BROWSER_CLOCK,
        ...NO_FETCH,
        ...NO_LOST_PARTS,
        ...NO_BARE_NAVIGATION,
      ],
    },
  },
  {
    // The routes, the dictionaries by language, the start of the app, the one place that asks again, and the calendar, which a click opens again.
    files: BY_THEMSELVES,
    rules: {
      'no-restricted-syntax': ['error', NO_COMPONENT_STYLES, ...NO_I18N_KEY_CASTS, ...NO_BROWSER_CLOCK, ...NO_FETCH],
    },
  },
  {
    files: ['src/app/core/{auth,account,notifications}/**/*.{routes,i18n}.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        NO_COMPONENT_STYLES,
        ...NO_I18N_KEY_CASTS,
        ...NO_BROWSER_CLOCK,
        ...NO_FETCH,
        ...NO_BARE_NAVIGATION,
      ],
    },
  },
  {
    // An options list replaces the one above, it does not add to it.
    files: ['src/app/core/browser-clock.ts'],
    rules: {
      'no-restricted-syntax': ['error', NO_COMPONENT_STYLES, ...NO_I18N_KEY_CASTS, ...NO_FETCH, ...NO_LOST_PARTS],
    },
  },
  {
    // A spec may make up keys and set the clock it tests with; it may not skip or wait.
    files: ['**/*.spec.ts'],
    rules: {
      'no-restricted-syntax': ['error', NO_COMPONENT_STYLES, ...NO_SKIPPED_TESTS, ...NO_TIMERS_IN_SPECS],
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
