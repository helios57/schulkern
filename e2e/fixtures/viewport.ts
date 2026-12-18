import type { Locator } from '@playwright/test';

/** The width below which the planner shows one weekday at a time (sk.css, 900 px). */
const WIDE = 900;

/**
 * Clicks a weekday tab on a narrow viewport and does nothing from 900 px, where the whole week shows.
 * It decides by the viewport width, never by the tab's visibility: that is read at once, before the page
 * has rendered the tabs, and would skip the click.
 */
export async function clickIfNarrow(tab: Locator): Promise<void> {
  if ((tab.page().viewportSize()?.width ?? WIDE) < WIDE) await tab.click();
}
