import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { type Page, expect } from '@playwright/test';
import axe, { type AxeResults } from 'axe-core';
import { REPO } from './harness';
import { recordScreen } from './profile';

/** Where gallery screenshots go (the test image serves them at /gallery/<sha>/, slice K10). */
const GALLERY = process.env['SCHULKERN_GALLERY_DIR'] ?? join(REPO, 'e2e', 'gallery');

const WIDTHS = [
  { width: 320, height: 568 },
  { width: 1280, height: 800 },
] as const;

/**
 * axe-core (WCAG 2.2 AA) on the page as it stands. It runs in the page itself and once per document it is loaded: AxeBuilder loads it
 * twice for every check and evaluates the result in a page of its own, which was the largest part of a shot. That is for pages
 * with frames, and the app has none (looked at below).
 */
async function violations(page: Page): Promise<string[]> {
  expect(page.frames(), 'the page has no frames, which this check would leave out').toHaveLength(1);
  if (!(await page.evaluate(() => 'axe' in window))) await page.evaluate(axe.source);
  const result = (await page.evaluate(
    (values) =>
      (window as unknown as { axe: typeof axe }).axe.run(document, {
        runOnly: { type: 'tag', values },
        resultTypes: ['violations'],
      }),
    ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'],
  )) as AxeResults;
  return result.violations.map((v) => `${v.id}: ${v.help} (${v.nodes.map((n) => n.target.join(' ')).join(', ')})`);
}

/**
 * shot(step, board): the one helper every Playwright step calls on each screen it reaches
 * (AGENTS.md §6.3). At 320 px and at 1280 px it checks that the page does not scroll sideways,
 * runs axe-core (WCAG 2.2 AA) and, in the gallery project, stores the screenshot as
 * <step>.<board>.<width>.png. The viewport is restored afterwards.
 */
export async function shot(page: Page, step: string, board: string, gallery: boolean): Promise<void> {
  await recordScreen(page, step, board);
  const original = page.viewportSize();
  try {
    for (const size of WIDTHS) {
      await page.setViewportSize(size);

      // The document does not scroll in the signed-in shell: .sk-main does, so it is measured too.
      const overflow = await page.evaluate(() =>
        Math.max(
          document.documentElement.scrollWidth - window.innerWidth,
          ...[...document.querySelectorAll<HTMLElement>('.sk-main')].map((m) => m.scrollWidth - m.clientWidth),
        ),
      );
      expect(overflow, `${step} ${board}: the page scrolls sideways at ${size.width} px`).toBeLessThanOrEqual(0);

      // A width-only element must not show on the other side of the 900 px breakpoint (sk.css): a class that
      // loses against a later display rule leaks the desktop layout onto the phone (issue #156).
      const leaks = await page.evaluate(() => {
        const wide = window.innerWidth >= 900;
        const hide = wide ? '.sk-until-wide, .sk-only-phone' : '.sk-only-wide';
        return [...document.querySelectorAll<HTMLElement>(hide)]
          .filter((e) => e.checkVisibility())
          .map((e) => `${e.tagName.toLowerCase()}.${[...e.classList].join('.')}[${e.dataset['e2e'] ?? ''}]`);
      });
      expect(leaks, `${step} ${board}: elements for the other breakpoint are visible at ${size.width} px`).toEqual([]);

      expect(await violations(page), `${step} ${board}: axe-core violations at ${size.width} px`).toEqual([]);

      if (gallery) {
        mkdirSync(GALLERY, { recursive: true });
        // Content scrolls inside .sk-main, which a full-page capture does not see: grow the viewport to hold it.
        const hidden = await page.evaluate(() =>
          Math.max(
            0,
            ...[...document.querySelectorAll<HTMLElement>('.sk-main')].map((m) => m.scrollHeight - m.clientHeight),
          ),
        );
        if (hidden > 0) await page.setViewportSize({ width: size.width, height: size.height + hidden });
        await page.screenshot({
          path: join(GALLERY, `${step}.${board}.${size.width}.png`),
          fullPage: true,
          animations: 'disabled',
        });
      }
    }
  } finally {
    if (original) await page.setViewportSize(original);
  }
}
