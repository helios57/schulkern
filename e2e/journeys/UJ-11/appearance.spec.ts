import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-11: personal appearance and language (slice 1C.2, board Appearance). Every person signs in for
// real; the second device is a browser context of its own.

/** Opens Darstellung from the account menu of the signed-in shell. */
async function openAppearance(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.appearance').click();
  await expect(page).toHaveURL('/account/appearance');
}

/** The three attributes of the personal appearance on the root element. */
async function expectShown(page: Page, scheme: string, contrast: string, text: string): Promise<void> {
  const html = page.locator('html');
  await expect(html).toHaveAttribute('data-scheme', scheme);
  await expect(html).toHaveAttribute('data-contrast', contrast);
  await expect(html).toHaveAttribute('data-text', text);
}

/** The font size of the preview card's title in px. */
const titleSize = (page: Page) =>
  page
    .getByTestId('account.appearance.preview')
    .locator('.sk-h3')
    .evaluate((el) => parseFloat(getComputedStyle(el).fontSize));

test.describe('UJ-11 appearance and language', () => {
  test('dark, high contrast and very large text apply at once and follow Mirjam to every device @UJ-11.S8 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    // Her desktop session is open; Lukas is signed in elsewhere.
    const desktop = await newPage();
    await signIn(desktop, server, mail, mirjam.email);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await expectShown(desktop, 'light', 'normal', '100');
    const theme = await (await page.request.get('/theme.css')).text();

    // On her phone.
    await signIn(page, server, mail, mirjam.email);
    await openAppearance(page);
    await expect(page.getByTestId('account.appearance.title')).toHaveText('Darstellung');
    await expect(page.getByTestId('account.appearance.mode.device')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('account.appearance.text.100')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('account.appearance.contrast')).not.toBeChecked();
    await expect(page.getByTestId('account.appearance.status')).toHaveText('Wird sofort angewendet und gespeichert');
    const before = await titleSize(page);

    await page.getByTestId('account.appearance.mode.dark').click();
    await page.getByTestId('account.appearance.contrast.switch').click();
    await expect(page.getByTestId('account.appearance.contrast')).toBeChecked();
    await page.getByTestId('account.appearance.text.125').click();

    // Applied at once, also in the preview card, and saved.
    await expectShown(page, 'dark', 'high', '125');
    await expect(page.getByTestId('account.appearance.mode.dark')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('account.appearance.text.125')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('account.appearance.status')).toHaveText('Gespeichert und sofort angewendet');
    expect(await titleSize(page)).toBeCloseTo(before * 1.25, 1);

    // Contrast of at least 7:1 (WCAG AAA, axe "color-contrast-enhanced"); shot() adds AA and no
    // sideways scrolling at 320 px with 125 %.
    const enhanced = await new AxeBuilder({ page }).withRules(['color-contrast-enhanced']).analyze();
    expect(enhanced.violations.map((v) => v.nodes.map((n) => n.target.join(' ')).join(', '))).toEqual([]);
    await shot('UJ-11.S8', 'Appearance');

    // Her open desktop session switches live; Lukas and the school's colours stay as they were.
    await expectShown(desktop, 'dark', 'high', '125');
    await expectShown(lukas, 'light', 'normal', '100');
    expect(await (await page.request.get('/theme.css')).text()).toBe(theme);

    // A fresh browser: the defaults until she has signed in, then her appearance.
    const fresh = await newPage();
    await fresh.goto('/login');
    await expectShown(fresh, 'light', 'normal', '100');
    await signIn(fresh, server, mail, mirjam.email);
    await expectShown(fresh, 'dark', 'high', '125');
    await openAppearance(fresh);
    await expect(fresh.getByTestId('account.appearance.mode.dark')).toHaveAttribute('aria-pressed', 'true');
    await expect(fresh.getByTestId('account.appearance.contrast')).toBeChecked();
    await expect(fresh.getByTestId('account.appearance.text.125')).toHaveAttribute('aria-pressed', 'true');
    // Reloaded, the page starts in her appearance (the mirror of this device).
    await fresh.reload();
    await expectShown(fresh, 'dark', 'high', '125');
  });

  test('Italian under Darstellung: the whole app, her other device and her next email follow @UJ-11.S13 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    const other = await newPage();
    await signIn(other, server, mail, mirjam.email);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');

    await signIn(page, server, mail, mirjam.email);
    await openAppearance(page);
    await expect(page.getByTestId('account.appearance.lang.de-CH')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('account.appearance.lang.it-CH').click();

    // At once, the whole UI: the page, the shell, the lang of the document.
    await expect(page.locator('html')).toHaveAttribute('lang', 'it-CH');
    await expect(page.getByTestId('account.appearance.title')).toHaveText('Aspetto');
    await expect(page.getByTestId('account.appearance.lang.it-CH')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('account.appearance.status')).toHaveText('Salvato e applicato subito');
    await expect(page.getByTestId('account.appearance.mode.device')).toHaveText('Come il dispositivo');
    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.appearance')).toHaveText('Aspetto');
    await expect(page.getByTestId('shell.account.signout')).toHaveText('Esci');
    await page.getByTestId('shell.account.open').click();
    await shot('UJ-11.S13', 'Appearance');

    // Her other device follows live, the date included.
    await expect(other.locator('html')).toHaveAttribute('lang', 'it-CH');
    await expect(other.getByTestId('shell.start.title')).toHaveText(`Ciao ${mirjam.name}`);
    await expect(other.getByTestId('shell.start.today')).toContainText('11 gennaio 2027');
    await expect(other.getByTestId('shell.nav.start')).toHaveText('Inizio');

    // Lukas is unaffected.
    await expect(lukas.locator('html')).toHaveAttribute('lang', 'de-CH');
    await expect(lukas.getByTestId('shell.start.title')).toHaveText(`Hallo ${seed.people.lukas.name}`);

    // The next email to her is Italian, asked for on a device that still shows German.
    const device = await newPage();
    await device.goto('/login');
    await expect(device.getByTestId('auth.login.send')).toHaveText('Anmeldelink senden');
    const before = (await mail.to(mirjam.email)).length;
    await device.getByTestId('auth.login.email').fill(mirjam.email);
    await device.getByTestId('auth.login.send').click();
    await expect(device).toHaveURL('/login/sent');
    await server.quiesce();
    const mails = await mail.to(mirjam.email);
    expect(mails).toHaveLength(before + 1);
    expect(mails[0]!.subject).toBe(`Il tuo link di accesso per ${seed.school.name}`);
    expect(mails[0]!.text).toContain(`Ciao ${mirjam.firstName}`);

    // Dates stay dd.MM.yyyy (slice 1C.3): the next day, her session list on Account names the other
    // device's last activity with the date.
    await server.clock.advance('24h');
    await server.quiesce();
    await page.reload();
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.page').click();
    await expect(page.getByTestId('account.title')).toHaveText('Account');
    await expect(page.getByTestId('account.session.last')).toHaveText(['Adesso', /^11\.01\.2027, \d\d:\d\d$/]);
    await shot('UJ-11.S13', 'Account');
  });

  test('"Wie das Gerät" follows the system from light to dark without reload; "Hell" stays light @UJ-11.E9', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await signIn(page, server, mail, seed.people.mirjam.email);
    await openAppearance(page);
    await expect(page.getByTestId('account.appearance.mode.device')).toHaveAttribute('aria-pressed', 'true');
    await expectShown(page, 'light', 'normal', '100');
    await page.evaluate(() => Object.assign(window, { skSameDocument: true }));

    // The system switches to dark: the app follows.
    await page.emulateMedia({ colorScheme: 'dark' });
    await expectShown(page, 'dark', 'normal', '100');
    await shot('UJ-11.E9', 'Appearance');

    // With "Hell" chosen it stays light, whatever the system does.
    await page.getByTestId('account.appearance.mode.light').click();
    await expectShown(page, 'light', 'normal', '100');
    await expect(page.getByTestId('account.appearance.status')).toHaveText('Gespeichert und sofort angewendet');
    await page.emulateMedia({ colorScheme: 'light' });
    await page.emulateMedia({ colorScheme: 'dark' });
    await expectShown(page, 'light', 'normal', '100');
    expect(await page.evaluate(() => 'skSameDocument' in window), 'the page was not reloaded').toBe(true);
  });
});
