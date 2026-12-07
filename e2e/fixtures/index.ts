import { type PageProblem, watchPage } from './csp';
import { test as harness, expect } from './harness';
import { profilePage } from './profile';
import { shot } from './shot';

/**
 * The test object of every spec: `import { test, expect } from '../fixtures';`
 *
 *   server   the test's own schulkern-e2e process and database clone, with its clock and quiesce()
 *   page     watched: a CSP violation or an uncaught error fails the test
 *   shot     shot(step, board): overflow check at 320 px, axe-core, gallery screenshot
 */
export const test = harness.extend<{ shot: (step: string, board: string) => Promise<void> }>({
  page: async ({ page }, use, testInfo) => {
    const problems: PageProblem[] = [];
    await watchPage(page, problems);
    const stopProfile = await profilePage(page, testInfo);
    await use(page);
    await stopProfile();
    expect(problems, 'the page reported CSP violations or uncaught errors').toEqual([]);
  },

  shot: async ({ page, gallery }, use) => {
    await use((step, board) => shot(page, step, board, gallery));
  },
});

export { expect };
