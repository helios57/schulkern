import type { Page } from '@playwright/test';
import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { LEO, at, childId, day, key, mealCall } from '../../fixtures/meals';
import { loadedAhead } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';
import { lostConnection } from '../../fixtures/slow-answers';
import { currentCode } from '../../fixtures/totp';

// UJ-11.S6, E26, E27, E28 and E51 (slice 3A.5): the school admin pairs the kitchen tablet with the code it shows; the tablet has its one view, its
// own look and no person. The tests play in January: the codes of the second factor lie after the one of the fixtures. Boards DevicePairing, Devices and Kitchen. E6 (what the tablet may not call) is a Go test.

const NAME = 'Küchentablet';
const IPAD =
  'Mozilla/5.0 (iPad; CPU OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/604.1';
const WRONG = 'Dieser Code gilt nicht oder ist abgelaufen. Bitte den Code eingeben, den das Gerät jetzt zeigt.';
const ENDED = 'Dieses Gerät ist nicht mehr gekoppelt.';

/** Karin on the page of the devices. */
async function devices(page: Page): Promise<void> {
  await page.goto('/settings');
  await page.getByTestId('settings.devices').click();
  await expect(page.getByTestId('devices.pair')).toBeVisible();
}

/** The code the tablet shows. */
async function shown(tablet: Page): Promise<string> {
  await expect(tablet.getByTestId('device.code')).toHaveText(/^[A-HJ-NP-Z2-9]{3}-[A-HJ-NP-Z2-9]{4}$/);
  return (await tablet.getByTestId('device.code').textContent())!;
}

/**
 * Karin enters a code. The server asks for her second factor when the last one is older than ten minutes: `factor` says whether it does.
 * Nothing on the page tells right after the click whether the question will come, so the test says it.
 */
async function enter(page: Page, server: Server, code: string, factor: 'asked' | 'fresh' = 'asked'): Promise<void> {
  if (await page.getByTestId('devices.pair').isVisible()) await page.getByTestId('devices.pair').click();
  await page.getByTestId('devices.form.code').fill(code);
  await page.getByTestId('devices.form.save').click();
  if (factor === 'fresh') return;
  const prompt = page.getByTestId('shell.stepUp.code');
  await expect(prompt).toBeVisible();
  const { secret } = storedFactor(server, 'karin', seed.people.karin.email);
  await prompt.fill(await currentCode(server, secret));
  await page.getByTestId('shell.stepUp.submit').click();
  await expect(prompt).toHaveCount(0);
}

test.describe('UJ-11 the kitchen tablet', () => {
  test('paired, live, with its own look, and revoked @UJ-11.S6 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2027-01-11T10:00');
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await useSession(page, 'karin');
    await devices(page);
    await expect(page.getByTestId('devices.none')).toHaveText('Noch kein Gerät gekoppelt.');
    const tablet = await newPage({ userAgent: IPAD });
    await tablet.goto('/device');
    const code = await shown(tablet);
    await expect(tablet.getByTestId('device.until')).toHaveText('gültig bis 10:10');
    await shot('UJ-11.S6', 'DevicePairing', tablet);
    await enter(page, server, code);
    await expect(page.getByTestId('devices.note')).toHaveText(`${NAME} ist gekoppelt.`);
    await expect(page.getByTestId('devices.row')).toContainText(
      `Ansicht Küche · iPad, Safari · gekoppelt am 11.01.2027 von ${seed.people.karin.name}`,
    );
    await shot('UJ-11.S6', 'Devices');

    // The tablet opens the kitchen list by itself: no person, no navigation; the list is live and there again after a restart.
    await expect(tablet.getByTestId('kitchen.day')).toHaveText('Montag, 11.01.2027');
    await expect(tablet.getByTestId('device.name')).toHaveText(NAME);
    await expect(tablet.getByRole('navigation')).toHaveCount(0);
    // Its bar stands on top, across the whole width, and the page below it.
    const [bar, main] = [tablet.locator('.sk-dv-bar'), tablet.getByTestId('shell.main')];
    const [top, below] = [(await bar.boundingBox())!, (await main.boundingBox())!];
    expect(top.y).toBe(0);
    expect(below.y).toBeGreaterThanOrEqual(top.y + top.height);
    expect(Math.round(top.width)).toBe(tablet.viewportSize()!.width);
    await tablet.reload();
    await expect(tablet.getByTestId('kitchen.day')).toBeVisible();
    // Opening its pairing page again (Back, a bookmark) unpairs nothing.
    await tablet.goto('/device');
    await expect(tablet.getByTestId('kitchen.day')).toHaveText('Montag, 11.01.2027');
    await tablet.getByTestId('kitchen.after').click();
    await expect(tablet.getByTestId('kitchen.total')).toHaveText('0');
    await mealCall(mirjam, server, 'subscribeMeals', {
      idempotencyKey: key(),
      studentId: await childId(mirjam, server, LEO.firstName),
      plan: {
        weekdays: [2],
        menu: MealMenu.MEAL_MENU_VEGETARIAN,
        period: MealPeriod.MEAL_PERIOD_YEAR,
        firstDay: day(2027, 1, 12),
      },
    });
    await expect(tablet.getByTestId('kitchen.guest')).toContainText(LEO.name);
    await shot('UJ-11.S6', 'Kitchen', tablet);

    // Its appearance is its own: Mirjam's change does not reach it, and its own does not reach her (UJ-11.S8).
    await mirjam.goto('/account/appearance');
    await mirjam.getByTestId('account.appearance.mode.dark').click();
    await expect(mirjam.locator('html')).toHaveAttribute('data-scheme', 'dark');
    await tablet.getByTestId('device.appearance').click();
    await expect(tablet.getByTestId('account.appearance.mode.dark')).toHaveAttribute('aria-pressed', 'false');
    await tablet.getByTestId('account.appearance.text.125').click();
    await expect(tablet.locator('html')).toHaveAttribute('data-text', '125');
    // Hers after the tablet's was saved, read from the server again.
    await expect(tablet.locator('html')).not.toHaveAttribute('data-scheme', 'dark');
    await mirjam.reload();
    await expect(mirjam.locator('html')).toHaveAttribute('data-scheme', 'dark');
    await expect(mirjam.locator('html')).not.toHaveAttribute('data-text', '125');

    // Signing in personally is the login page of every person.
    await tablet.getByTestId('device.login').click();
    await expect(tablet).toHaveURL(/\/login$/);
    // Mirjam signs in there and walks away: after 15 minutes the next tap shows the kitchen, and nothing of hers.
    await signInByLink(tablet, server, mail, seed.people.mirjam.email);
    await tablet.goto('/');
    await expect(tablet.getByRole('navigation').first()).toBeVisible();
    await at(server, '2027-01-11T10:16');
    await tablet.getByTestId('shell.main').click();
    await expect(tablet.getByTestId('kitchen.day')).toBeVisible();
    await expect(tablet.locator('body')).not.toContainText(seed.people.mirjam.name);

    // Revoked: the tablet shows a new code live, and the trail names both.
    await page.getByTestId('devices.revoke').click();
    await page.getByTestId('devices.revoke.yes').click();
    await expect(page.getByTestId('devices.none')).toBeVisible();
    await expect(tablet.getByTestId('device.ended')).toHaveText(ENDED);
    expect(await shown(tablet)).not.toBe(code);
    await page.goto('/audit');
    for (const text of [`${NAME} gekoppelt`, `${NAME} widerrufen`])
      await expect(page.getByText(text, { exact: true })).toBeVisible();
  });

  test('without a connection the tablet keeps its list, also after a look at Darstellung, and goes on when it is back @UJ-11.E51', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await at(server, '2027-01-11T10:00');
    await useSession(page, 'karin');
    await devices(page);
    const tablet = await newPage({ userAgent: IPAD });
    const socket = await lostConnection(tablet);
    await tablet.goto('/device');
    // *Darstellung* is loaded ahead: its code arrives although nobody has opened it.
    const ahead = loadedAhead(tablet, 'account.appearance.title');
    await enter(page, server, await shown(tablet));
    await expect(tablet.getByTestId('kitchen.day')).toHaveText('Montag, 11.01.2027');
    const total = (await tablet.getByTestId('kitchen.total').textContent())!;
    await ahead;

    await tablet.context().setOffline(true);
    await socket.drop();
    await expect(tablet.getByTestId('device.lost')).toBeVisible();
    await tablet.getByTestId('device.appearance').click();
    await expect(tablet.getByTestId('account.appearance.title')).toBeVisible();
    await tablet.getByTestId('device.view').click();
    await expect(tablet.getByTestId('kitchen.day')).toHaveText('Montag, 11.01.2027');
    await expect(tablet.getByTestId('kitchen.total')).toHaveText(total);
    await expect(tablet.getByTestId('kitchen.asOf')).toHaveText(
      /^Stand \d\d:\d\d\. Was seither geändert wurde, fehlt hier noch\.$/,
    );
    // Tomorrow was never looked at: today's list stays, and the page says why.
    await tablet.getByTestId('kitchen.after').click();
    await expect(tablet.getByTestId('kitchen.notKept')).toContainText('Diese Liste ist nicht auf dem Gerät.');
    await expect(tablet.getByTestId('kitchen.day')).toHaveText('Montag, 11.01.2027');
    await shot('UJ-11.E51', 'Kitchen', tablet);

    socket.restore();
    await tablet.context().setOffline(false);
    await expect(tablet.getByTestId('device.lost')).toHaveCount(0);
    await expect(tablet.getByTestId('kitchen.asOf')).toHaveCount(0);
    await tablet.getByTestId('kitchen.after').click();
    await expect(tablet.getByTestId('kitchen.day')).toHaveText('Dienstag, 12.01.2027');
  });

  test('a wrong code, and one that has expired @UJ-11.E26', async ({ page, server, newPage, shot }) => {
    await at(server, '2027-01-11T10:00');
    await useSession(page, 'karin');
    await devices(page);
    const tablet = await newPage({ userAgent: IPAD });
    await tablet.goto('/device');
    const code = await shown(tablet);
    const other = code.slice(0, -1) + (code.endsWith('B') ? 'C' : 'B');
    await enter(page, server, other);
    await expect(page.getByTestId('devices.form')).toContainText(WRONG);
    await expect(page.getByTestId('devices.form.name')).toHaveValue(NAME);
    await expect(page.getByTestId('devices.none')).toBeVisible();
    await shot('UJ-11.E26', 'Devices');
    await at(server, '2027-01-11T10:11');
    await expect(tablet.getByTestId('device.expired')).toHaveText('Der Code ist abgelaufen.');
    await shot('UJ-11.E26', 'DevicePairing', tablet);
    await enter(page, server, code);
    await expect(page.getByTestId('devices.form')).toContainText(WRONG);
    await expect(page.getByTestId('devices.none')).toBeVisible();
    await tablet.getByTestId('device.renew').click();
    await enter(page, server, await shown(tablet), 'fresh');
    await expect(page.getByTestId('devices.row')).toContainText(NAME);
    await expect(tablet.getByTestId('kitchen.day')).toBeVisible();
  });

  test('a tablet that stays off too long @UJ-11.E27', async ({ page, server, newPage, shot }) => {
    await at(server, '2027-01-11T10:00');
    await useSession(page, 'karin');
    await devices(page);
    const tablet = await newPage({ userAgent: IPAD });
    await tablet.goto('/device');
    await enter(page, server, await shown(tablet));
    await expect(tablet.getByTestId('kitchen.day')).toBeVisible();
    await expect(page.getByTestId('devices.days')).toHaveValue('90');
    await page.getByTestId('devices.days').fill('30');
    await page.getByTestId('devices.days.save').click();
    await expect(page.getByTestId('devices.days.note')).toHaveText('Gespeichert.');
    await shot('UJ-11.E27', 'Devices');
    await page.goto('/audit');
    await expect(page.getByText('Kopplung läuft ohne Nutzung ab: 90 → 30 Tage')).toBeVisible();
    await tablet.goto('about:blank');
    await at(server, '2027-02-11T10:01');
    await tablet.goto('/');
    await expect(tablet.getByTestId('device.ended')).toHaveText(ENDED);
    await shot('UJ-11.E27', 'DevicePairing', tablet);
  });

  test('beside a person who is signed in the page asks her to sign out first @UJ-11.E28', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2027-01-11T10:00');
    const tablet = await newPage({ userAgent: IPAD });
    await signInByLink(tablet, server, mail, seed.people.mirjam.email);
    await tablet.goto('/device');
    await expect(tablet.getByTestId('device.signedIn')).toHaveText(
      `Auf diesem Gerät ist ${seed.people.mirjam.name} angemeldet. Zum Koppeln zuerst abmelden.`,
    );
    await expect(tablet.getByTestId('device.code')).toHaveCount(0);
    await shot('UJ-11.E28', 'DevicePairing', tablet);
    await tablet.getByTestId('device.signOut').click();
    await shown(tablet);
    await expect(tablet.getByTestId('device.signedIn')).toHaveCount(0);
    await tablet.goto('/');
    await expect(tablet).toHaveURL(/\/(login|device)/);
  });
});
