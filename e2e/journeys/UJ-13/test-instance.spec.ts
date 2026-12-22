import type { APIRequestContext } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { DEMO_MAIL_DOMAIN as DEMO_DOMAIN, type Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { GRADE_PICKS } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';

// UJ-13 on the test instance and the demo instance (slice K10): a tester's feedback with an image,
// what production does not have, and a visitor who tries the demo without signing in.

/** A 1 × 1 PNG: the photo of a screen, as small as it gets. */
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

/** The open feedback as the AI session reads it (GET /feedback/export with the server's token). */
async function exported(request: APIRequestContext, server: Server): Promise<string> {
  const response = await request.get('/feedback/export', {
    headers: { Authorization: `Bearer ${server.feedbackToken}` },
  });
  expect(response.status()).toBe(200);
  return response.text();
}

test.describe('UJ-13 test instance', () => {
  test('a tester sends feedback with a photo of her screen @UJ-13.S4 @phone', async ({
    page,
    server,
    shot,
    request,
  }) => {
    await useSession(page, 'karin');
    // The test build says what it is.
    await expect(page.getByTestId('shell.test.chip')).toHaveText(/^Testversion · Build \S+$/);
    await page.getByTestId('shell.feedback.open').click();
    const sheet = page.getByTestId('feedback.sheet');
    await expect(sheet.getByRole('heading', { name: 'Feedback zur Testversion' })).toBeVisible();

    // What is sent along.
    const viewport = page.viewportSize()!;
    await expect(page.getByTestId('feedback.context.page')).toHaveText('/overview');
    const build = (await page.getByTestId('feedback.context.build').textContent())!.trim();
    expect(build).not.toBe('');
    await expect(page.getByTestId('feedback.context.locale')).toHaveText('de-CH');
    await expect(page.getByTestId('feedback.context.viewport')).toHaveText(`${viewport.width} × ${viewport.height}`);

    await page.getByTestId('feedback.note').fill('Bitte den Schulnamen grösser anzeigen.');
    await page.getByTestId('feedback.image.input').setInputFiles({
      name: 'bildschirm-start.png',
      mimeType: 'image/png',
      buffer: PNG,
    });
    await expect(page.getByTestId('feedback.image.name')).toHaveText('bildschirm-start.png');
    await shot('UJ-13.S4', 'Feedback');
    await page.getByTestId('feedback.send').click();

    // Danke, with the item's number and time.
    await expect(page.getByTestId('feedback.sent.title')).toHaveText('Danke für dein Feedback');
    await expect(page.getByTestId('feedback.sent.text')).toHaveText(
      'Deine Notiz ist gespeichert, zusammen mit Seite, Build, Sprache und Bildschirmgrösse und deinem Bild.',
    );
    const meta = page.getByTestId('feedback.sent.meta');
    await expect(meta).toHaveText(/^Feedback Nr\. \d+ · gesendet um 08:00$/);
    const number = /Nr\. (\d+)/.exec((await meta.textContent()) ?? '')![1]!;
    await shot('UJ-13.S4', 'Feedback');

    // Stored: note, route, build, locale, viewport and the image.
    const items = await exported(request, server);
    expect(items).toContain(`## Feedback ${number}\n`);
    expect(items).toContain('> Bitte den Schulnamen grösser anzeigen.');
    expect(items).toContain('- Page: `/overview`');
    expect(items).toContain(`- Build: \`${build}\``);
    expect(items).toContain('- Language: de-CH');
    expect(items).toContain(`- Screen: ${viewport.width} × ${viewport.height}`);
    expect(items).toContain(`/feedback/${number}/image (image/png)`);
    const image = await request.get(`/feedback/${number}/image`, {
      headers: { Authorization: `Bearer ${server.feedbackToken}` },
    });
    expect(image.status()).toBe(200);
    expect(Buffer.from(await image.body()).equals(PNG)).toBe(true);

    // Weiteres Feedback opens an empty form; Zurück zur Seite closes the sheet.
    await page.getByTestId('feedback.again').click();
    await expect(page.getByTestId('feedback.note')).toHaveValue('');
    await expect(page.getByTestId('feedback.image.add')).toBeVisible();
    await page.getByTestId('feedback.note').fill('Und das Logo auch.');
    await page.getByTestId('feedback.send').click();
    await expect(page.getByTestId('feedback.sent.title')).toBeVisible();
    await page.getByTestId('feedback.back').click();
    await expect(sheet).toHaveCount(0);
    await expect(page.getByTestId('shell.feedback.open')).toBeVisible();
  });
});

test.describe('UJ-13 production', () => {
  test.use({ env: 'production' });

  test('production has no feedback, no gallery, no demo and no test chip @UJ-13.E4', async ({
    page,
    request,
    server,
    shot,
  }) => {
    await page.goto('/login');
    await expect(page.getByTestId('auth.login.school')).toHaveText(seed.school.name);
    await expect(page.getByTestId('auth.login.test')).toHaveCount(0);
    await expect(page.getByTestId('auth.login.demo')).toHaveCount(0);
    await expect(page.getByTestId('shell.feedback.open')).toHaveCount(0);
    await shot('UJ-13.E4', 'Login');

    const school = (await (await request.get('/school.json')).json()) as Record<string, unknown>;
    expect(school).not.toHaveProperty('testing');
    for (const [method, path] of [
      ['GET', '/feedback/export'],
      ['POST', '/feedback/1/close?ref=3f2a91c'],
      ['GET', '/gallery/3f2a91c/'],
      ['GET', '/gallery/3f2a91c/UJ-13.S9.Feedback.1280.png'],
      ['GET', '/auth/demo/profiles'],
      ['POST', '/auth/demo/sign-in'],
    ] as const) {
      const response = await request.fetch(path, {
        method,
        headers: { Authorization: `Bearer ${server.feedbackToken}`, Origin: server.url },
        data: method === 'POST' ? { persona: 'UP-09' } : undefined,
      });
      expect(response.status(), `${method} ${path}`).toBe(404);
    }
    // The demo start page does not exist: /demo ends on the login page.
    await page.goto('/demo');
    await expect(page).toHaveURL('/login');
    await expect(page.getByTestId('auth.demo.title')).toHaveCount(0);
  });
});

test.describe('UJ-13 demo instance', () => {
  test.use({ demo: true, videosUrl: 'https://videos.example.ch/' });

  test('a visitor tries the demo without signing in @UJ-13.S11 @phone', async ({ page, server, mail, shot }) => {
    // The app opens on the demo start page.
    await page.goto('/');
    await expect(page).toHaveURL('/demo');
    await expect(page.getByTestId('auth.demo.title')).toHaveText('Demo ausprobieren');
    const profiles = page.getByTestId('auth.demo.profiles').getByRole('listitem');
    await expect(profiles).toHaveCount(10);
    const karin = page.getByTestId('auth.demo.pick-UP-09');
    await expect(karin.getByTestId('auth.demo.name')).toHaveText(seed.people.karin.name);
    await expect(karin.getByTestId('auth.demo.role')).toHaveText('Schulleitung');
    await expect(page.getByTestId('auth.demo.pick-UP-01').getByTestId('auth.demo.role')).toHaveText('Elternteil');
    await expect(page.getByTestId('auth.demo.pick-UP-03').getByTestId('auth.demo.role')).toHaveText(
      'Schülerin oder Schüler',
    );
    const videos = page.getByTestId('auth.demo.videos');
    await expect(videos).toHaveText('Wie entstand Schulkern?');
    await expect(videos).toHaveAttribute('href', 'https://videos.example.ch/');
    await expect(videos).not.toHaveAttribute('target', /.*/);
    await expect(page.getByTestId('auth.demo.test')).toHaveText(/^Testversion · Build \S+$/);
    await shot('UJ-13.S11', 'Demo');

    // One click: signed in as Karin, without link, mail or code prompt.
    await karin.click();
    // The school admin starts on her Übersicht (the office's start).
    await expect(page).toHaveURL('/overview');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Übersicht');
    await expect(page.getByTestId('shell.demo.marker')).toHaveText('Demo');
    await expect(page.getByTestId('shell.demo.switch')).toHaveText('Rolle wechseln');
    await expect(page.getByTestId('shell.test.chip')).toHaveText(/^Testversion · Build \S+$/);
    await expect(page.getByTestId('shell.feedback.open')).toBeVisible();
    await server.quiesce();
    expect(await mail.to(seed.people.karin.email)).toHaveLength(0);

    // Rolle wechseln: back to the demo start page, then signed in as the guardian.
    await page.getByTestId('shell.demo.switch').click();
    await expect(page).toHaveURL('/demo');
    await page.getByTestId('auth.demo.pick-UP-01').click();
    await expect(page).toHaveURL('/');
    await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${seed.people.mirjam.name}`);
    await shot('UJ-13.S11', 'Home');
    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.role')).toHaveText('Elternteil');
    await expect(page.getByTestId('shell.account.view')).toHaveCount(0);
    await server.quiesce();
    expect(await mail.to(seed.people.mirjam.email)).toHaveLength(0);
  });
});

test.describe('UJ-13 public demo with its mail domain', () => {
  test.use({ demo: true, mailDomain: DEMO_DOMAIN });

  test('the public demo knows only its own mail domain @UJ-13.S12', async ({ page, shot }) => {
    const karin = seed.people.karin;
    const { milan, jana } = seed.roster.additions;
    // The demo gives Lukas a daughter, so that he has two views (seed/demo_tworoles.go): one student and one guardian more than the roster.
    const [students, guardians] = [seed.roster.students.length + 1, seed.roster.guardians.length + 1];
    const counts = `${students} Schülerinnen und Schüler · ${guardians} Eltern · ${seed.roster.staff.length} Mitarbeitende`;
    await page.goto('/demo');
    await shot('UJ-13.S12', 'Demo');
    await page.getByTestId('auth.demo.pick-UP-09').click();
    await expect(page).toHaveURL('/overview');

    // Her own person page shows her role address on the demo's domain, not her seed address.
    await page.getByTestId('shell.nav.people').click();
    await expect(page.getByTestId('people.list.counts')).toHaveText(counts);
    await page.getByTestId('people.list.group.staff').click();
    await page.getByTestId('people.list.search').fill(karin.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await shot('UJ-13.S12', 'People');
    await page.getByTestId('people.list.name').click();
    await expect(page.getByTestId('people.person.name')).toHaveText(karin.name);
    await expect(page.getByTestId('people.person.email')).toHaveText(`${karin.demoMailbox}@${DEMO_DOMAIN}`);
    await expect(page.getByTestId('people.person.email')).not.toHaveText(karin.email);
    await shot('UJ-13.S12', 'PersonDetail');

    // A guardian @example.ch: refused with the demo's domain, nothing stored.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.add').click();
    await expect(page).toHaveURL('/people/new');
    await page.getByTestId('people.new.firstName').fill(milan.firstName);
    await page.getByTestId('people.new.lastName').fill(milan.lastName);
    // The picker lists all 13 grades with their number, also Kindergarten twice (UJ-17.S71).
    await expect(page.getByTestId('people.new.grade').locator('option')).toHaveText(['Bitte wählen', ...GRADE_PICKS]);
    await page.getByTestId('people.new.grade').selectOption({ label: `${milan.grade!} · OS ${milan.grade! - 2}` });
    await page.getByTestId('people.new.class').selectOption({ label: milan.class! });
    await page.getByTestId('people.new.gFirst').fill(jana.firstName);
    await page.getByTestId('people.new.gLast').fill(jana.lastName);
    await page.getByTestId('people.new.gEmail').fill(jana.email!);
    await page.getByTestId('people.new.gAdd').click();
    await page.getByTestId('people.new.save').click();
    await expect(page.getByTestId('people.new.status')).toHaveText(
      `In der Demo sind nur Adressen @${DEMO_DOMAIN} erlaubt.`,
    );
    await expect(page).toHaveURL('/people/new');
    await expect(page.getByTestId('people.new.firstName')).toHaveValue(milan.firstName);
    await expect(page.getByTestId('people.new.guardian.name')).toHaveText([jana.name]);
    await shot('UJ-13.S12', 'PersonEdit');

    await page.getByTestId('shell.nav.people').click();
    await expect(page.getByTestId('people.list.counts')).toHaveText(counts);
    await page.getByTestId('people.list.search').fill(milan.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(0);
    await page.getByTestId('people.list.group.guardians').click();
    await page.getByTestId('people.list.search').fill(jana.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(0);
  });
});

test.describe('UJ-13 demo instance without videos', () => {
  test.use({ demo: true, videosUrl: '' });

  // The second half of UJ-13.S11: without SCHULKERN_DEMO_VIDEOS_URL the demo start page has no link.
  test('the demo start page has no videos link without its address', async ({ page }) => {
    await page.goto('/demo');
    await expect(page.getByTestId('auth.demo.profiles').getByRole('listitem')).toHaveCount(10);
    await expect(page.getByTestId('auth.demo.videos')).toHaveCount(0);
  });
});
