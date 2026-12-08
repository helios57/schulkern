import type { BrowserContext, BrowserContextOptions, Page } from '@playwright/test';
import { Watch, watchContext } from './csp';
import { test as harness, expect } from './harness';
import { type Mail, mailFor } from './mail';
import { profilePage } from './profile';
import { shot } from './shot';

/** What a further browser context may differ in: who is signed in. */
export type NewPageOptions = Pick<BrowserContextOptions, 'storageState'>;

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
 */
export const test = harness.extend<{
  watch: Watch;
  newTab: () => Promise<Page>;
  newPage: (options?: NewPageOptions) => Promise<Page>;
  shot: (step: string, board: string, on?: Page) => Promise<void>;
  mail: Mail;
}>({
  // Set up before the contexts and judged after they are closed.
  // eslint-disable-next-line no-empty-pattern -- Playwright reads the fixtures a fixture needs from this pattern
  watch: async ({}, use) => {
    const watch = new Watch();
    await use(watch);
    watch.check();
  },

  context: async ({ context, watch }, use) => {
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
    { browser, baseURL, locale, timezoneId, viewport, userAgent, deviceScaleFactor, isMobile, hasTouch, watch },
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
          ...options,
        });
        contexts.push(context);
        await watchContext(context, watch);
        return context.newPage();
      });
    } finally {
      await Promise.all(contexts.map((context) => context.close()));
    }
  },

  shot: async ({ page, gallery }, use) => {
    await use((step, board, on = page) => shot(on, step, board, gallery));
  },

  mail: async ({ server }, use) => {
    await use(mailFor(server.database));
  },
});

export { expect };
