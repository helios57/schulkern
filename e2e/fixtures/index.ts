import type { BrowserContext, BrowserContextOptions, Page } from '@playwright/test';
import { Watch, watchContext } from './csp';
import { test as harness, expect as hardExpect } from './harness';
import { type Mail, mailFor } from './mail';
import { profilePage } from './profile';
import { shot } from './shot';
import { Recorder, SOFT_TEXTS } from './video';

/** What a further browser context may differ in: who is signed in, and on which device (UJ-11.S1), and on which server (a test with a second server). */
export type NewPageOptions = Pick<BrowserContextOptions, 'storageState' | 'userAgent' | 'baseURL'>;

/**
 * The test object of every spec: `import { test, expect } from '../fixtures';`
 *
 *   server   the test's own schulkern-e2e process and database clone, with its clock and quiesce()
 *   launch   launch(): a further server for the same test (isolation, restarts)
 *   page     the test's page. Its browser context is watched: a CSP violation or an uncaught error
 *            on any of its pages fails the test
 *   newTab   newTab(): a further page in the test's own browser context (the same person in a second
 *            tab: the same cookies and storage), watched like `page`
 *   newPage  newPage(): a page in a further browser context of its own (a second person, for the
 *            "live" steps), watched in the same way. newTab() and newPage() are the only ways to a
 *            further page or context:
 *            browser.newContext() and context.newPage() are not allowed in a spec (eslint.config.mjs)
 *   watch    what the watched pages reported; only a test of the policy or the watcher needs it
 *   shot     shot(step, board): overflow check at 320 px, axe-core, gallery screenshot of `page`;
 *            shot(step, board, other) for a page that newTab() or newPage() returned
 *   mail     the test's own recipient addresses and their mail in the shared Mailpit
 *   recorder in the project `video` only: notes pages, focus and shots for the journey videos (video.ts)
 */
export const test = harness.extend<{
  recorder: Recorder;
  watch: Watch;
  newTab: () => Promise<Page>;
  newPage: (options?: NewPageOptions) => Promise<Page>;
  shot: (step: string, board: string, on?: Page) => Promise<void>;
  mail: Mail;
}>({
  // Set up before the contexts and written after they are closed, when every page video is complete.
  // eslint-disable-next-line no-empty-pattern -- Playwright reads the fixtures a fixture needs from this pattern
  recorder: async ({}, use, testInfo) => {
    const recorder = new Recorder(testInfo);
    await use(recorder);
    await recorder.write();
  },

  // Set up before the contexts and judged after they are closed.
  // eslint-disable-next-line no-empty-pattern -- Playwright reads the fixtures a fixture needs from this pattern
  watch: async ({}, use) => {
    const watch = new Watch();
    await use(watch);
    watch.check();
  },

  context: async ({ context, watch, recorder }, use) => {
    recorder.watch(context);
    await watchContext(context, watch);
    await use(context);
  },

  page: async ({ page }, use, testInfo) => {
    const stopProfile = await profilePage(page, testInfo);
    await use(page);
    await stopProfile();
  },

  // A further page of the test's own context, which is watched: the watcher takes every page a
  // context opens (csp.ts), and the context closes its pages when the test ends.
  newTab: async ({ context }, use) => {
    await use(() => context.newPage());
  },

  // It depends on baseURL and so on the server: the contexts are closed before the server's leak check.
  newPage: async (
    {
      browser,
      baseURL,
      locale,
      timezoneId,
      viewport,
      userAgent,
      deviceScaleFactor,
      isMobile,
      hasTouch,
      contextOptions,
      watch,
      recorder,
    },
    use,
  ) => {
    const contexts: BrowserContext[] = [];
    try {
      await use(async (options = {}) => {
        // The same device and language as the test's own context (playwright.config.ts).
        const context = await browser.newContext({
          baseURL,
          locale,
          timezoneId,
          viewport,
          userAgent,
          deviceScaleFactor,
          isMobile,
          hasTouch,
          // The project `video` records every context (playwright.config.ts); no other project does.
          ...(contextOptions.recordVideo ? { recordVideo: contextOptions.recordVideo } : {}),
          ...options,
        });
        contexts.push(context);
        recorder.watch(context);
        await watchContext(context, watch);
        return context.newPage();
      });
    } finally {
      await Promise.all(contexts.map((context) => context.close()));
    }
  },

  shot: async ({ page, gallery, recorder }, use) => {
    await use(async (step, board, on = page) => {
      await shot(on, step, board, gallery);
      await recorder.shot(on, step, board);
    });
  },

  mail: async ({ server }, use) => {
    await use(mailFor(server.database));
  },
});

// Hard everywhere but in a video run of another locale than de-CH (video.ts, SOFT_TEXTS).
export const expect = SOFT_TEXTS ? hardExpect.configure({ soft: true }) : hardExpect;
