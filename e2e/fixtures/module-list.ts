import type { Page } from '@playwright/test';

/**
 * *Alle Module der Schule* opens on the running epoch (wish #357, UJ-14.S36): a test that looks for another module chooses the
 * epoch by its number, or the whole catalog.
 */
export async function chooseEpoch(page: Page, epoch: number | 'all'): Promise<void> {
  await page.getByTestId('modules.epoch').selectOption(String(epoch));
}
