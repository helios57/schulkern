import { defineConfig, devices } from '@playwright/test';
import type { HarnessOptions } from './fixtures/harness';
import { LIVE_MS } from './fixtures/live';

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
  workers: process.env['SCHULKERN_E2E_WORKERS'] ? Number(process.env['SCHULKERN_E2E_WORKERS']) : 4,
  timeout: 30_000,
  // "Live" means within 2 s without reload (AGENTS.md §6.3); no assertion waits longer (fixtures/live.ts).
  expect: { timeout: LIVE_MS },

  // The JSON report feeds the step gate (ci/steps.mjs): a finished step counts only when its test
  // passed in the project core-only. ci/gates-inner.sh sets PLAYWRIGHT_JSON_OUTPUT_NAME.
  reporter: [
    ['list'],
    ['html', { open: 'never', outputFolder: 'playwright-report' }],
    ['json', { outputFile: process.env['PLAYWRIGHT_JSON_OUTPUT_NAME'] ?? 'test-results/report.json' }],
  ],

  use: {
    locale: 'de-CH',
    timezoneId: 'Europe/Zurich',
    testIdAttribute: 'data-e2e',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    actionTimeout: 5_000,
    navigationTimeout: 10_000,
  },

  projects: [
    // Core without any feature. `alone-epochs` joins in phase 2, `all` once it differs from it.
    {
      name: 'core-only',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, features: '', gallery: true },
    },
    // The steps listed under "Phone" in a journey header carry the tag @phone and run a second time here.
    {
      name: 'phone',
      grep: /@phone\b/,
      use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 }, features: '', gallery: false },
    },
  ],
});
