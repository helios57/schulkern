import type { Locator, Page } from '@playwright/test';

/** The width below which the planner shows one weekday at a time (sk.css, 900 px). */
const WIDE = 900;

/** The page is narrower than 900 px: a week is a list of days. */
export const isNarrow = (page: Page): boolean => (page.viewportSize()?.width ?? WIDE) < WIDE;

/**
 * Clicks a weekday tab on a narrow viewport and does nothing from 900 px, where the whole week shows.
 * It decides by the viewport width, never by the tab's visibility: that is read at once, before the page
 * has rendered the tabs, and would skip the click.
 */
export async function clickIfNarrow(tab: Locator): Promise<void> {
  if (isNarrow(tab.page())) await tab.click();
}
