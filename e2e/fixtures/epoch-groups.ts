import type { Locator } from '@playwright/test';
import { expect } from './index';

/** Opens every folded epoch of a module's card (REQ-CUST-ACAD-106), so its offerings can be clicked. */
export async function openEpochs(card: Locator): Promise<Locator> {
  const groups = card.getByTestId('modules.card.epoch');
  await expect(groups.first()).toBeVisible();
  for (let i = 0; i < (await groups.count()); i++) {
    if ((await groups.nth(i).getAttribute('open')) === null)
      await groups.nth(i).getByTestId('modules.card.epoch.name').click();
    await expect(groups.nth(i)).toHaveAttribute('open', '');
  }
  return card;
}
