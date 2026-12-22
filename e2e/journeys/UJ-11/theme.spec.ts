import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ThemeCorners, ThemeFont, ThemeScheme } from '../../../frontend/src/gen/schulkern/core/v1/theme';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation } from '../../fixtures/invite';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-11: the school theme by the school admin (slices 5A.1 and 5A.2, board ThemeStudio). "Live" is a second and a third
// person's open app that restyles without a reload; a reload would drop the mark each page is given at the start.

/** A logo drawn as SVG, as a school's designer hands it over. */
const LOGO = {
  name: 'schullogo.svg',
  mimeType: 'image/svg+xml',
  buffer: Buffer.from(
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 60"><circle cx="30" cy="30" r="28" fill="seagreen"/></svg>',
  ),
};

async function openStudio(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await page.getByTestId('settings.theme').click();
  await expect(page).toHaveURL('/settings/theme');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Erscheinungsbild der Schule');
}

/** A value of the theme as the page applies it. */
const themeValue = (page: Page, name: string) =>
  page.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);

/** Marks the page: the mark is gone after a reload. */
const mark = (page: Page) => page.evaluate(() => void document.documentElement.setAttribute('data-marked', 'yes'));
const notReloaded = (page: Page) => expect(page.locator('html')).toHaveAttribute('data-marked', 'yes');

/** The newest entry of the audit trail on the dashboard; `count` rows in all. */
async function auditRows(page: Page, count: number): Promise<void> {
  await page.getByTestId('shell.nav.overview').click();
  const rows = page.getByTestId('people.dashboard.audit.row');
  await expect(page.getByTestId('people.dashboard.audit')).toBeVisible();
  await expect(rows).toHaveCount(count);
  if (count > 0) {
    await expect(rows.first().getByTestId('people.dashboard.audit.what')).toHaveText(
      'Einstellungen geändert: Erscheinungsbild',
    );
  }
}

test.describe('UJ-11 the school theme', () => {
  test('preset, corners and logo: a preview first, then live for everyone, on the login page and in the next email @UJ-11.S7 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = await newPage();
    await mirjam.setViewportSize({ width: 390, height: 844 });
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    for (const other of [mirjam, lukas]) {
      await mark(other);
      expect(await themeValue(other, '--sk-h')).toBe('220');
    }
    const before = (await page.request.get('/theme.css')).headers()['etag'];

    await useSession(page, 'karin');
    await openStudio(page);
    await expect(page.getByTestId('theme.preset.aare')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('theme.corners.soft')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('theme.preset.wald').click();
    await page.getByTestId('theme.corners.round').click();
    await page.getByTestId('theme.logo.file').setInputFiles(LOGO);
    await expect(page.getByTestId('theme.logo.chosen')).toHaveText(/^schullogo\.svg · als PNG, \d+ KB$/);

    // The preview shows it in light and dark; the page itself keeps the saved theme.
    for (const scheme of ['light', 'dark']) {
      const preview = page.getByTestId(`theme.preview.${scheme}`);
      await expect(preview).toHaveAttribute('data-scheme', scheme);
      await expect(preview).toHaveCSS('--sk-h', '155');
      await expect(preview).toHaveCSS('--sk-r', '18px');
      await expect(preview.locator('.sk-logo img')).toBeVisible();
      await expect(page.getByTestId(`theme.contrast.${scheme}`)).toContainText('AA erfüllt');
    }
    // The main colour of the preview in light: the token computed from the chosen hue.
    await expect(page.getByTestId('theme.preview.light').locator('.sk-btn--primary')).toHaveCSS(
      'background-color',
      'oklch(0.5 0.1 155)',
    );
    expect(await themeValue(page, '--sk-h')).toBe('220');
    await expect(page.getByTestId('theme.hint')).toHaveText(/^Nicht gespeichert\./);
    await shot('UJ-11.S7', 'ThemeStudio');

    await page.getByTestId('theme.save').click();
    await expect(page.getByTestId('theme.saved')).toHaveText('Gespeichert · bei allen aktiv');

    // Every open client restyles, with the logo in its header, without a reload.
    for (const other of [mirjam, lukas]) {
      await expect.poll(() => themeValue(other, '--sk-h')).toBe('155');
      await expect.poll(() => themeValue(other, '--sk-r')).toBe('18px');
      await expect(other.locator('.sk-brand .sk-logo img')).toBeVisible();
      await notReloaded(other);
    }
    await shot('UJ-11.S7', 'ThemeStudio');

    const css = await page.request.get('/theme.css');
    expect(css.headers()['etag']).not.toBe(before);
    expect(await css.text()).toContain(':root{--sk-h:155;--sk-c:.10;--sk-ah:60;--sk-r:18px;');
    // Always a PNG, whatever was chosen.
    const logo = await page.request.get('/logo.png');
    expect(logo.headers()['content-type']).toBe('image/png');
    expect((await logo.body()).subarray(1, 4).toString()).toBe('PNG');

    // The login page of a visitor, and the next email.
    const visitor = await newPage();
    await visitor.goto('/login');
    await expect(visitor.locator('.sk-logo--lg img')).toBeVisible();
    expect(await themeValue(visitor, '--sk-h')).toBe('155');
    await shot('UJ-11.S7', 'Login', visitor);
    await visitor.getByTestId('auth.login.email').fill(seed.people.mirjam.email);
    await visitor.getByTestId('auth.login.send').click();
    await expect(visitor).toHaveURL('/login/sent');
    await server.quiesce();
    const newest = (await mail.to(seed.people.mirjam.email))[0]!;
    expect(newest.pictures).toEqual(['image/png']);
    expect(newest.html).toContain('src="cid:');
    // The main colour of Wald as sRGB; Aare is #00708e.
    expect(newest.html).toContain('background:#2a7449');
    expect(newest.html).not.toContain('#00708e');

    await auditRows(page, 1);
  });

  test('a logo of 1 MB is not taken; the old logo and every other choice stay @UJ-11.E7', async ({ page, shot }) => {
    await useSession(page, 'karin');
    await openStudio(page);
    await page.getByTestId('theme.logo.file').setInputFiles(LOGO);
    await page.getByTestId('theme.save').click();
    await expect(page.getByTestId('theme.saved')).toBeVisible();
    const old = await (await page.request.get('/logo.png')).body();

    await page.getByTestId('theme.preset.beere').click();
    await page.getByTestId('theme.font.system').click();
    await page
      .getByTestId('theme.logo.file')
      .setInputFiles({ name: 'plakat.png', mimeType: 'image/png', buffer: Buffer.alloc(1024 * 1024) });
    await expect(page.getByTestId('theme.logo.problem')).toHaveText(
      /Das Logo ist zu gross\.\s+plakat\.png hat 1 MB, erlaubt sind höchstens 200 KB\. Das bisherige Logo bleibt, deine übrigen Änderungen auch\./,
    );
    await shot('UJ-11.E7', 'ThemeStudio');
    await expect(page.getByTestId('theme.preset.beere')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('theme.font.system')).toHaveAttribute('aria-pressed', 'true');
    // A file that only calls itself a picture is refused too.
    await page
      .getByTestId('theme.logo.file')
      .setInputFiles({ name: 'kein-bild.png', mimeType: 'image/png', buffer: Buffer.from('kein Bild') });
    await expect(page.getByTestId('theme.logo.problem')).toContainText(
      'kein-bild.png lässt sich nicht als Bild lesen.',
    );

    // Saving keeps the old logo and takes the other choices.
    await page.getByTestId('theme.save').click();
    await expect(page.getByTestId('theme.saved')).toBeVisible();
    expect(await (await page.request.get('/logo.png')).body()).toEqual(old);
    expect(await (await page.request.get('/theme.css')).text()).toContain('--sk-h:355;');
  });

  test('a teacher cannot set the theme @UJ-11.E17', async ({ page, server, shot }) => {
    await useSession(page, 'lukas');
    const css = await (await page.request.get('/theme.css')).text();
    const rpc = await rawRpc(page.request, server.url);
    try {
      const refused = await firstValueFrom(
        rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.setTheme, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: 0n,
          theme: {
            hue: 155,
            chroma: 10,
            accentHue: 60,
            corners: ThemeCorners.THEME_CORNERS_ROUND,
            font: ThemeFont.THEME_FONT_INTER,
            defaultScheme: ThemeScheme.THEME_SCHEME_DEVICE,
          },
          logoPng: new Uint8Array(),
          removeLogo: false,
        }),
      ).then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
      expect(refused).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      rpc.close();
    }
    expect(await (await page.request.get('/theme.css')).text()).toBe(css);
    // The page of the studio does not open for her either.
    await page.goto('/settings/theme');
    await expect(page).toHaveURL('/');
    await shot('UJ-11.E17', 'Home');
  });

  test('hue, intensity, accent, corners, font and the default scheme: live, one font file, a new account starts dark @UJ-11.S15 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await mark(lukas);
    const fonts: string[] = [];
    lukas.on('request', (request) => {
      if (request.url().endsWith('.woff2')) fonts.push(new URL(request.url()).pathname);
    });

    await useSession(page, 'karin');
    await openStudio(page);
    const preview = page.getByTestId('theme.preview.light');
    // The preview follows every control before anything is saved.
    await page.getByTestId('theme.hue').fill('300');
    await expect(page.getByTestId('theme.hue.value')).toHaveText('300°');
    await expect(preview).toHaveCSS('--sk-h', '300');
    await page.getByTestId('theme.intensity.strong').click();
    await expect(preview).toHaveCSS('--sk-c', '0.16');
    await page.getByTestId('theme.accent.200').click();
    await expect(preview).toHaveCSS('--sk-ah', '200');
    await page.getByTestId('theme.corners.sharp').click();
    await expect(preview).toHaveCSS('--sk-r', '3px');
    await page.getByTestId('theme.font.atkinson').click();
    await expect(preview.locator('.sk-h2')).toHaveCSS('font-family', /^"Atkinson Hyperlegible Next"/);
    await page.getByTestId('theme.scheme.dark').click();
    await expect(page.getByTestId('theme.scheme.dark')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-11.S15', 'ThemeStudio');
    await page.getByTestId('theme.save').click();
    await expect(page.getByTestId('theme.saved')).toHaveText('Gespeichert · bei allen aktiv');

    expect(await (await page.request.get('/theme.css')).text()).toContain(
      ':root{--sk-h:300;--sk-c:.16;--sk-ah:200;--sk-r:3px;--sk-font:"Atkinson Hyperlegible Next",',
    );
    // The open client restyles live and loads the one font file of the theme.
    await expect.poll(() => themeValue(lukas, '--sk-h')).toBe('300');
    await expect(lukas.locator('body')).toHaveCSS('font-family', /^"Atkinson Hyperlegible Next"/);
    await expect.poll(() => fonts.length).toBe(1);
    expect(fonts[0]).toMatch(/atkinson-hyperlegible/);
    await notReloaded(lukas);
    // An existing account keeps its own scheme.
    await expect(lukas.locator('html')).toHaveAttribute('data-scheme', 'light');

    // Whoever accepts an invitation now starts in the dark scheme, at once and on every other device.
    const helene = seed.roster.guardians.find((g) => g.name === 'Hélène Favre')!;
    await sendInvitation(page, helene.name, 'Noch nicht eingeladen');
    const link = inviteLinkIn(await newestInvitation(server, mail, helene.email, 1));
    const invited = await newPage();
    await invited.goto(link);
    await expect(invited.getByTestId('auth.invite.accept')).toBeVisible();
    await expect(invited.locator('html')).toHaveAttribute('data-scheme', 'light');
    await invited.getByTestId('auth.invite.accept').click();
    await expect(invited.getByTestId('auth.invite.accepted')).toBeVisible();
    await expect(invited.locator('html')).toHaveAttribute('data-scheme', 'dark');
    await shot('UJ-11.S15', 'Invite', invited);
    const phone = await newPage();
    await signIn(phone, server, mail, helene.email);
    await expect(phone.locator('html')).toHaveAttribute('data-scheme', 'dark');
  });

  test('a preset that is not saved shows in the preview alone; Zurücksetzen takes it back @UJ-11.E8', async ({
    page,
    newPage,
    newTab,
    server,
    mail,
    shot,
  }) => {
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    const css = await (await page.request.get('/theme.css')).text();
    await useSession(page, 'karin');
    await openStudio(page);
    await page.getByTestId('theme.preset.beere').click();
    await expect(page.getByTestId('theme.hint')).toHaveText(
      'Nicht gespeichert. Die Vorschau zeigt die Auswahl; für alle anderen gilt noch das bisherige Erscheinungsbild.',
    );
    await expect(page.getByTestId('theme.preview.dark')).toHaveCSS('--sk-h', '355');
    await shot('UJ-11.E8', 'ThemeStudio');
    // Nobody else sees it: every event is delivered, and nothing changed.
    await server.quiesce();
    expect(await themeValue(mirjam, '--sk-h')).toBe('220');
    expect(await (await page.request.get('/theme.css')).text()).toBe(css);

    await page.getByTestId('theme.reset').click();
    await expect(page.getByTestId('theme.preset.aare')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('theme.preview.dark')).toHaveCSS('--sk-h', '220');
    await expect(page.getByTestId('theme.hint')).toHaveText('Das Speichern wird im Protokoll vermerkt.');
    await auditRows(page, 0);

    // A second window saves while a choice is open here: the choice stays, but it never takes back what was saved.
    await openStudio(page);
    await page.getByTestId('theme.preset.beere').click();
    const second = await newTab();
    await second.goto('/');
    await openStudio(second);
    await second.getByTestId('theme.preset.wald').click();
    await second.getByTestId('theme.save').click();
    await expect(second.getByTestId('theme.saved')).toBeVisible();
    await expect(page.getByTestId('theme.stale')).toContainText('Inzwischen hat jemand anderes hier gespeichert.');
    await expect(page.getByTestId('theme.preset.beere')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-11.E8', 'ThemeStudio');
    await page.getByTestId('theme.save').click();
    await expect(page.getByTestId('theme.stale')).toBeVisible();
    expect(await (await page.request.get('/theme.css')).text()).toContain('--sk-h:155;');
    await page.getByTestId('theme.loadNew').click();
    await expect(page.getByTestId('theme.stale')).toHaveCount(0);
    await expect(page.getByTestId('theme.preset.wald')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a yellow hue at full intensity is saved and stays readable in both schemes @UJ-11.E16', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openStudio(page);
    await page.getByTestId('theme.hue').fill('95');
    await page.getByTestId('theme.intensity.strong').click();
    for (const scheme of ['light', 'dark']) {
      const row = page.getByTestId(`theme.contrast.${scheme}`);
      await expect(row).toContainText('AA erfüllt');
      expect(parseFloat((await row.getByTestId('theme.contrast.ratio').textContent())!)).toBeGreaterThanOrEqual(4.5);
    }
    await page.getByTestId('theme.save').click();
    await expect(page.getByTestId('theme.saved')).toBeVisible();
    expect(await (await page.request.get('/theme.css')).text()).toContain('--sk-h:95;--sk-c:.16;');
    // The restyled pages pass axe-core (contrast) in both schemes: shot() runs it.
    await shot('UJ-11.E16', 'ThemeStudio');
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
    await shot('UJ-11.E16', 'ThemeStudio');
  });
});
