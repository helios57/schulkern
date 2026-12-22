import { type Page, expect } from '@playwright/test';

/** Chooses a person on the demo start page the tab shows, without loading it. */
export async function become(page: Page, persona: string, start = '/'): Promise<void> {
  await page.getByTestId(`auth.demo.pick-${persona}`).click();
  await expect(page).toHaveURL(start);
}
