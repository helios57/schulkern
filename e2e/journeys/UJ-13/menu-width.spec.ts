import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';

// UJ-13.S21 (issue #504, core, board Dashboard; REQ-TECH-RPC-020): the menu beside the page is as wide as its longest entry, and the handle at its right
// edge makes it wider or narrower.

const menu = (page: Page) => page.locator('#sk-menu');
const width = async (page: Page) => Math.round((await menu(page).boundingBox())!.width);
/** The entries whose name does not fit into the menu. */
const cut = (page: Page) =>
  menu(page).evaluate((nav) => {
    const right = nav.getBoundingClientRect().right;
    return [...nav.querySelectorAll('a')].filter((a) => {
      const text = document.createRange();
      text.selectNodeContents(a);
      return text.getBoundingClientRect().right > right || a.scrollWidth > a.clientWidth;
    }).length;
  });

test('Karin makes the menu wider and narrower; every name is whole, and the device keeps the width @UJ-13.S21', async ({
  page,
  shot,
}) => {
  await useSession(page, 'karin');
  await page.goto('/overview');
  const handle = page.getByTestId('shell.menu.handle');
  await expect(handle).toBeVisible();
  // Whole names in the four languages, on a wide window and on a narrow one, where they stand below the icons.
  for (const locale of ['de-CH', 'fr-CH', 'it-CH', 'en']) {
    await page.goto('/account/appearance');
    await page.getByTestId(`account.appearance.lang.${locale}`).click();
    await expect(page.locator('html')).toHaveAttribute('lang', locale);
    for (const size of [1280, 800]) {
      await page.setViewportSize({ width: size, height: 800 });
      await expect.poll(() => cut(page), `${locale} at ${size} px`).toBe(0);
    }
    await page.setViewportSize({ width: 1280, height: 800 });
  }
  await page.getByTestId('account.appearance.lang.de-CH').click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'de-CH');

  // With the mouse.
  const drag = async (to: number) => {
    const box = (await handle.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, 400);
    await page.mouse.down();
    await page.mouse.move(to, 400, { steps: 4 });
    await page.mouse.up();
  };
  await drag(300);
  await expect.poll(() => width(page)).toBe(300);
  await drag(40);
  await expect.poll(() => width(page)).toBe(64);
  // The icons alone: the name comes with the mouse and with the focus, and a screen reader has it anyway.
  const people = page.getByTestId('shell.nav.people');
  await expect(people).toHaveAccessibleName('Personen');
  await people.hover();
  await expect(page.getByTestId('shell.menu.tip')).toHaveText('Personen');
  await shot('UJ-13.S21', 'Dashboard');
  await page.mouse.move(700, 400);
  await expect(page.getByTestId('shell.menu.tip')).toHaveCount(0);
  await people.focus();
  await expect(page.getByTestId('shell.menu.tip')).toHaveText('Personen');

  // With the keys, and the next visit finds the width; Enter gives the menu the width of its longest name back.
  await handle.focus();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await expect.poll(() => width(page)).toBe(144);
  await page.reload();
  await expect.poll(() => width(page)).toBe(144);
  await handle.focus();
  await page.keyboard.press('Enter');
  await expect.poll(() => width(page)).toBeGreaterThanOrEqual(220);
  expect(await cut(page)).toBe(0);
});
