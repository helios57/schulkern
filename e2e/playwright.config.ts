import { readFileSync } from 'node:fs';
import { availableParallelism } from 'node:os';
import { join } from 'node:path';
import { defineConfig, devices } from '@playwright/test';
import type { HarnessOptions } from './fixtures/harness';
import { LIVE_MS } from './fixtures/live';
import { VIDEO_LOCALE, VIDEO_OUTPUT_DIR, VIDEO_PROJECT, VIDEO_SIZE, VIDEO_SLOW_MO_MS } from './fixtures/video';

/** The features with journeys of their own, one per line of features.txt: a new feature is one new line (AGENTS.md §6.4). */
const FEATURES = readFileSync(join(import.meta.dirname, 'features.txt'), 'utf8')
  .split('\n')
  .map((line) => line.replace(/#.*/, '').trim())
  .filter((line) => line !== '');

/** The journeys of any feature, *.<feature>.spec.ts, also of one that the list lacks (ci/steps.mjs refuses it): no core project runs them. */
const FEATURE_SPECS = 'journeys/**/*.*.spec.ts';

/** The suites besides the core: each feature alone, and "all" for the journeys that need two of them (ci/suites.mjs names the projects). */
const SUITES = [
  ...FEATURES.map((name) => ({ name, desktop: `alone-${name}`, features: name })),
  ...(FEATURES.length > 1 ? [{ name: 'all', desktop: 'all', features: FEATURES.join(',') }] : []),
];

const DESKTOP = { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 } };
const PHONE = { ...devices['Pixel 7'], viewport: { width: 390, height: 844 } };

/**
 * Journey and smoke tests (AGENTS.md §6). Every test gets its own database clone and its own
 * schulkern-e2e process (fixtures/harness.ts), so tests run in parallel and never share state.
 * Ported from lernja-e2e: retries 0, traces on failure; not ported: its shared stage.
 */
export default defineConfig<HarnessOptions>({
  testDir: '.',
  testMatch: ['smoke/**/*.spec.ts', 'journeys/**/*.spec.ts'],
  outputDir: 'test-results',
  globalSetup: './fixtures/global-setup.ts',

  fullyParallel: true,
  forbidOnly: true,
  retries: 0,
  // Half as many workers as processor threads, at most 6: with 8 on 12 threads a run took as long as with 6 and 1 GB more memory. Each needs
  // about 1.2 GB (its server with the race detector, its browser, Node).
  workers:
    Number(process.env['SCHULKERN_E2E_WORKERS']) || Math.min(6, Math.max(2, Math.floor(availableParallelism() / 2))),
  timeout: 30_000,
  // "Live" means within 2 s without reload (AGENTS.md §6.3); no assertion waits longer (fixtures/live.ts).
  expect: { timeout: LIVE_MS },

  // The JSON report feeds the step gate (ci/steps.mjs): a finished step counts only when its test
  // passed in the project of its suite. ci/gates-inner.sh sets PLAYWRIGHT_JSON_OUTPUT_NAME, and for one
  // shard of a sharded run PLAYWRIGHT_BLOB_OUTPUT_FILE: the gate journeys-report merges the blob
  // reports of all shards into that JSON report.
  reporter: [
    ['list'],
    ['html', { open: 'never', outputFolder: 'playwright-report' }],
    ['json', { outputFile: process.env['PLAYWRIGHT_JSON_OUTPUT_NAME'] ?? 'test-results/report.json' }],
    ...(process.env['PLAYWRIGHT_BLOB_OUTPUT_FILE'] ? [['blob'] as ['blob']] : []),
  ],

  use: {
    locale: 'de-CH',
    timezoneId: 'Europe/Zurich',
    testIdAttribute: 'data-e2e',
    // Without the film pictures of every page, which cost a tenth of the processor time of all tests that pass: a failed test still leaves
    // the snapshot of the page at every step, the network, the console and the screenshot of the end.
    trace: { mode: 'retain-on-failure', screenshots: false },
    screenshot: 'only-on-failure',
    actionTimeout: 5_000,
    navigationTimeout: 10_000,
  },

  projects: [
    // Signs the staff personas in for real once per run and keeps their sessions in the run's
    // session template (setup/sessions.setup.ts, AGENTS.md §6.8 Sessions); the projects below need it.
    {
      name: 'setup',
      testMatch: 'setup/*.setup.ts',
      use: { ...DESKTOP, features: '', gallery: false },
    },
    // Core without any feature: every test but those of a feature.
    {
      name: 'core-only',
      dependencies: ['setup'],
      testIgnore: FEATURE_SPECS,
      use: { ...DESKTOP, features: '', gallery: true },
    },
    // The steps listed under "Phone" in a journey header carry the tag @phone and run a second time here.
    {
      name: 'phone',
      dependencies: ['setup'],
      grep: /@phone\b/,
      testIgnore: FEATURE_SPECS,
      use: { ...PHONE, features: '', gallery: false },
    },
    // Core with one feature alone, and with all of them: the journeys of that suite, and its @phone steps at 390 px.
    ...SUITES.flatMap(({ name, desktop, features }) => [
      {
        name: desktop,
        dependencies: ['setup'],
        testMatch: `journeys/**/*.${name}.spec.ts`,
        use: { ...DESKTOP, features, gallery: true },
      },
      {
        name: `phone-${name}`,
        dependencies: ['setup'],
        grep: /@phone\b/,
        testMatch: `journeys/**/*.${name}.spec.ts`,
        use: { ...PHONE, features, gallery: false },
      },
    ]),
    // The how-to videos (PLAN V1): only while ci/videos.sh sets SCHULKERN_VIDEO_LOCALE, so no gate
    // ever runs it. The tagged journey tests on the desktop, in that locale, at a readable pace
    // (fixtures/video.ts), every browser context recorded.
    ...(VIDEO_LOCALE
      ? [
          {
            name: VIDEO_PROJECT,
            dependencies: ['setup'],
            testMatch: 'journeys/**/*.spec.ts',
            testIgnore: FEATURE_SPECS,
            grep: /@UJ-\d{2}\.[SE]\d+\b/,
            outputDir: VIDEO_OUTPUT_DIR,
            // The pace makes a test longer: slowMo on every action and the hold after each shot().
            timeout: 180_000,
            use: {
              ...devices['Desktop Chrome'],
              viewport: VIDEO_SIZE,
              locale: VIDEO_LOCALE,
              features: '',
              gallery: false,
              trace: 'off' as const,
              screenshot: 'off' as const,
              launchOptions: { slowMo: VIDEO_SLOW_MO_MS },
              contextOptions: { recordVideo: { dir: `${VIDEO_OUTPUT_DIR}/raw`, size: VIDEO_SIZE } },
            },
          },
        ]
      : []),
  ],
});
