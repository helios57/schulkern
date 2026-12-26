import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures';
import { confirmFactor } from '../fixtures/health';
import { useSession } from '../fixtures/login';
import { seed } from '../fixtures/seed';

// REQ-TECH-SEC-010, REQ-TECH-SYS-004: the prompt for the second factor is no part of the first load. It is loaded ahead once the page stands, and an
// action whose prompt does not come ends with a message.

/** From now on the file of the prompt is gone, as after a roll-out; answers with how often it was asked for before and since. */
async function watchSheet(page: Page): Promise<{ gone: boolean; asked: number }> {
  const sheet = { gone: false, asked: 0 };
  await page.route('**/*.js', async (route) => {
    const response = await route.fetch();
    if (!(await response.text()).includes('shell.stepUp.code')) return route.fulfill({ response });
    sheet.asked++;
    return sheet.gone ? route.fulfill({ status: 404, body: 'not found' }) : route.fulfill({ response });
  });
  return sheet;
}

/** *Überall abmelden* asks for the second factor again when the last one is old. */
async function signOutEverywhere(page: Page): Promise<void> {
  await page.getByTestId('account.sessions.all').click();
  await page.getByTestId('account.sessions.all.confirm').click();
}

test.describe('the prompt for the second factor', () => {
  test('whose file is gone: the action ends with a message, the page stays usable, and the next try works @phone', async ({
    page,
    server,
    shot,
  }) => {
    // This device spares its network: nothing is loaded ahead.
    await page.addInitScript(() => Object.defineProperty(navigator, 'connection', { value: { saveData: true } }));
    const sheet = await watchSheet(page);
    sheet.gone = true;
    await useSession(page, 'karin');
    await server.clock.advance('25m');
    await page.goto('/account');
    await signOutEverywhere(page);
    await expect(page.getByTestId('shell.notOpened.why')).toHaveText('Das hat nicht geklappt. Versuch es noch einmal.');
    await expect(page.getByTestId('shell.notOpened.why')).toBeInViewport();
    expect(sheet.asked).toBeGreaterThan(0);
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    await expect(page.getByTestId('shell.app')).not.toHaveAttribute('inert');
    await shot('step-up-smoke', 'Account');

    sheet.gone = false;
    await signOutEverywhere(page);
    await expect(page.getByTestId('shell.notOpened')).toHaveCount(0);
    await confirmFactor(page, server, seed.people.karin.email, 'karin');
    await expect(page).toHaveURL('/login');
  });

  test('is there before anybody needs it, also when its file is gone by then', async ({ page, server }) => {
    await useSession(page, 'karin');
    // What an earlier page still asks for does not count: this one has to have it.
    await page.goto('about:blank');
    const sheet = await watchSheet(page);
    await page.goto('/account');
    await expect.poll(() => sheet.asked).toBe(1);
    sheet.gone = true;
    await server.clock.advance('25m');
    await signOutEverywhere(page);
    await confirmFactor(page, server, seed.people.karin.email, 'karin');
    await expect(page).toHaveURL('/login');
    expect(sheet.asked).toBe(1);
  });
});
