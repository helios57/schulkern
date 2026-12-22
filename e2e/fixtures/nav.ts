import type { Page } from '@playwright/test';

/** Clicks an entry of the navigation (`shell.nav.<id>`); on the phone it opens *Mehr* first when the entry stands behind it. */
export async function openEntry(page: Page, id: string): Promise<void> {
  const entry = page.getByTestId(`shell.nav.${id}`);
  await entry.waitFor({ state: 'attached' });
  if (!(await entry.isVisible())) await page.getByTestId('shell.more').click();
  await entry.click();
}
