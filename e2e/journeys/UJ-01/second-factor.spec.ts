import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { confirmLink, factorOf, signIn } from '../../fixtures/login';
import { ticketFor } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { currentCode } from '../../fixtures/totp';

// An auth journey: its staff have no second factor yet and sign in inside the test, so its server
// clones the fixture template, not the run's session template (AGENTS.md §6.8 Sessions).
test.use({ sessions: false });

// UJ-01: the second factor of staff (slice K5). Lukas signs in for real with a sign-in link; the
// codes of his authenticator app are computed from the server's clock (fixtures/totp.ts).

/** What GET /auth/session says about this browser's session. */
const sessionState = (page: Page) =>
  page.evaluate(async () => {
    const response = await fetch('/auth/session', { cache: 'no-store' });
    return response.ok ? ((await response.json()) as { state: string }).state : String(response.status);
  });

/** The status of POST /auth/ws-ticket for this browser: 200 only for a full session. */
const ticketStatus = (page: Page) =>
  page.evaluate(async () => (await fetch('/auth/ws-ticket', { method: 'POST', cache: 'no-store' })).status);

/**
 * Submits a recovery code and returns the status of the answer. Checking a code verifies it against the
 * unused ones with Argon2id (up to 10, in at most 4 slots; seconds under the race detector of the test
 * build on a busy machine): that is the time of an answer, not of a live update, so the answer is
 * awaited, as for the set-up (UJ-01.S8), and then the page is judged.
 */
async function submitRecovery(page: Page): Promise<number> {
  const answered = page.waitForResponse((r) => new URL(r.url()).pathname === '/auth/recovery/verify');
  await page.getByTestId('auth.totp.submit').click();
  return (await answered).status();
}

/**
 * Records the text the element with the test ID shows at any moment, also when the page moves on
 * right after it (the confirmation before the start page opens).
 */
async function recordText(page: Page, testId: string): Promise<() => Promise<string[]>> {
  await page.evaluate((id) => {
    const seen: string[] = [];
    (window as unknown as { __seen: string[] }).__seen = seen;
    const look = () => {
      const text = document.querySelector(`[data-e2e="${id}"]`)?.textContent?.trim();
      if (text && !seen.includes(text)) seen.push(text);
    };
    new MutationObserver(look).observe(document, { subtree: true, childList: true, characterData: true });
  }, testId);
  return () => page.evaluate(() => (window as unknown as { __seen: string[] }).__seen);
}

test.describe('UJ-01 second factor of staff', () => {
  test('a staff session after the sign-in link reaches only the set-up of the second factor @UJ-01.S3', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const lukas = seed.people.lukas;
    await confirmLink(page, server, mail, lukas.email);

    await expect(page).toHaveURL('/account/second-factor');
    await expect(page.getByTestId('auth.setup.title')).toHaveText('Zweiten Faktor einrichten');
    await expect(page.getByTestId('auth.setup.who')).toHaveText(`Angemeldet als ${lukas.name}`);
    await expect(page.getByTestId('auth.setup.lead')).toHaveText(
      'Für Mitarbeitende ist ein zweiter Faktor Pflicht. Bis er aktiv ist, bleibt das Portal gesperrt. Du brauchst eine Authenticator-App auf deinem Telefon.',
    );
    await shot('UJ-01.S3', 'Totp');
    expect(await sessionState(page)).toBe('MFA_SETUP_REQUIRED');

    // No socket and so no RPC until a second factor is active.
    expect(await ticketStatus(page)).toBe(403);
    await expect(ticketFor(page.request)).rejects.toThrow('POST /auth/ws-ticket: 403');

    // Every other page of the app leads back to the set-up.
    for (const path of ['/', '/login/totp', '/module']) {
      await page.goto(path);
      await expect(page).toHaveURL('/account/second-factor');
      await expect(page.getByTestId('auth.setup.title')).toHaveText('Zweiten Faktor einrichten');
    }
    expect(await sessionState(page)).toBe('MFA_SETUP_REQUIRED');
  });

  test('the second factor is set up with the QR code or the key, and 10 recovery codes are shown once @UJ-01.S8 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const lukas = seed.people.lukas;
    await confirmLink(page, server, mail, lukas.email);
    await expect(page).toHaveURL('/account/second-factor');

    // The QR code: an image the server renders (an SVG), shown next to the same secret as text.
    const qr = page.getByTestId('auth.setup.qr');
    await expect(qr).toHaveAttribute('alt', 'QR-Code für die Authenticator-App');
    await expect.poll(() => qr.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0)).toBe(true);
    const image = await page.request.get('/auth/totp/qr.svg');
    expect(image.status()).toBe(200);
    expect(image.headers()['content-type']).toBe('image/svg+xml');
    expect(await image.text()).toMatch(/^<svg xmlns="http:\/\/www\.w3\.org\/2000\/svg" viewBox="0 0 \d+ \d+"/);

    await expect(page.getByText('Oder den Schlüssel von Hand eingeben')).toBeVisible();
    const secret = page.getByTestId('auth.setup.secret');
    await expect(secret).toHaveText(/^\s*[A-Z2-7]{4}( [A-Z2-7]{4}){7}\s*$/);
    await expect(page.getByTestId('auth.setup.account')).toHaveText(
      `Konto: ${seed.school.name} (${lukas.email}) · 6 Ziffern · 30 Sekunden`,
    );
    await expect(page.getByTestId('auth.setup.note')).toHaveText(
      'Wiederherstellungscodes: Nach dem Aktivieren erhältst du 10 Codes für den Fall, dass dein Telefon fehlt. Jeder gilt einmal. Bewahre sie getrennt vom Telefon auf, zum Beispiel ausgedruckt.',
    );
    await expect(page.getByTestId('auth.setup.submit')).toHaveText('Code prüfen und aktivieren');
    await shot('UJ-01.S8', 'Totp');

    // A reload shows the same secret: the app may already have scanned it.
    const typed = (await secret.textContent())!.trim();
    await page.reload();
    await expect(secret).toHaveText(typed);

    // The current code of the app activates the factor.
    await page.getByTestId('auth.setup.code').fill(await currentCode(server, typed));
    // Activating hashes the 10 recovery codes with Argon2id: the answer is awaited, then the page is judged.
    const activated = page.waitForResponse((r) => new URL(r.url()).pathname === '/auth/totp/activate');
    await page.getByTestId('auth.setup.submit').click();
    expect((await activated).status()).toBe(200);
    await expect(page.getByTestId('auth.setup.done')).toHaveText(
      'Zweiter Faktor aktiv. Als Nächstes zeigen wir dir deine 10 Wiederherstellungscodes. Bewahre sie getrennt vom Telefon auf.',
    );
    const codes = page.getByTestId('auth.codes.code');
    await expect(codes).toHaveCount(10);
    const shown = await codes.allTextContents();
    for (const code of shown) expect(code).toMatch(/^[0-9A-Z]{4}-[0-9A-Z]{4}$/);
    expect(new Set(shown).size).toBe(10);
    await shot('UJ-01.S8', 'Totp');

    // The session is full: a ticket, then the start page with his name and role in the header.
    expect(await sessionState(page)).toBe('FULL');
    expect(await ticketStatus(page)).toBe(200);
    await page.getByTestId('auth.codes.continue').click();
    await expect(page).toHaveURL('/');
    await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${lukas.name}`);
    await expect(page.getByTestId('shell.account.name')).toHaveText(lukas.name);
    await expect(page.getByTestId('shell.account.role')).toHaveText('Lehrperson');

    // The codes are shown this one time: the set-up page is gone.
    await page.goto('/account/second-factor');
    await expect(page).toHaveURL('/');
    await expect(page.getByTestId('auth.codes.code')).toHaveCount(0);
  });

  test('the next sign-in asks for the code of the app before a socket opens @UJ-01.S9 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const lukas = seed.people.lukas;
    await signIn(page, server, mail, lukas.email);
    const { secret } = factorOf(server, lukas.email)!;

    // Half a minute later, on another device.
    await server.clock.advance('30s');
    await server.quiesce();
    const device = await newPage();
    await confirmLink(device, server, mail, lukas.email);
    await expect(device).toHaveURL('/login/totp');
    await expect(device.getByTestId('auth.totp.title')).toHaveText('Code eingeben');
    await expect(device.getByTestId('auth.totp.who')).toHaveText(`Angemeldet als ${lukas.name}`);
    await expect(device.getByTestId('auth.totp.lead')).toHaveText(
      `Öffne deine Authenticator-App und gib den Code für «${seed.school.name}» ein.`,
    );
    await expect(device.getByText('Der Code wechselt alle 30 Sekunden und gilt einmal.')).toBeVisible();
    await shot('UJ-01.S9', 'Totp', device);

    // Without the code no socket opens.
    expect(await sessionState(device)).toBe('MFA_REQUIRED');
    expect(await ticketStatus(device)).toBe(403);
    await device.goto('/');
    await expect(device).toHaveURL('/login/totp');

    await device.getByTestId('auth.totp.code').fill(await currentCode(server, secret));
    const seen = await recordText(device, 'auth.totp.done');
    await device.getByTestId('auth.totp.submit').click();
    await expect(device).toHaveURL('/');
    expect(await seen()).toEqual(['Bestätigt. Du wirst angemeldet.']);
    await expect(device.getByTestId('shell.start.title')).toHaveText(`Hallo ${lukas.name}`);
    expect(await sessionState(device)).toBe('FULL');
    expect(await ticketStatus(device)).toBe(200);
  });

  test('a recovery code signs in once, and another of the remaining 9 works @UJ-01.S10', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const lukas = seed.people.lukas;
    await signIn(page, server, mail, lukas.email);
    const { recoveryCodes } = factorOf(server, lukas.email)!;
    const used = recoveryCodes[2]!;

    // His phone is missing: he uses a recovery code.
    const laptop = await newPage();
    await confirmLink(laptop, server, mail, lukas.email);
    await expect(laptop).toHaveURL('/login/totp');
    await laptop.getByTestId('auth.totp.toggle').click();
    await expect(laptop.getByTestId('auth.totp.toggle')).toHaveText('Code aus der App verwenden');
    const field = laptop.getByTestId('auth.totp.recovery');
    await expect(laptop.getByLabel('Wiederherstellungscode')).toBeVisible();
    await expect(field).toHaveAttribute('placeholder', 'XXXX-XXXX');
    await expect(
      laptop.getByText('Einer deiner 10 Codes. Jeder gilt einmal; danach richtest du am besten neue ein.'),
    ).toBeVisible();
    await shot('UJ-01.S10', 'Totp', laptop);
    await field.fill(used);
    expect(await submitRecovery(laptop)).toBe(200);
    await expect(laptop).toHaveURL('/');
    await expect(laptop.getByTestId('shell.start.title')).toHaveText(`Hallo ${lukas.name}`);

    // The next sign-in: the same code is used up; another of the remaining 9 works.
    const tablet = await newPage();
    await confirmLink(tablet, server, mail, lukas.email);
    await tablet.getByTestId('auth.totp.toggle').click();
    await tablet.getByTestId('auth.totp.recovery').fill(used);
    expect(await submitRecovery(tablet)).toBe(422);
    await expect(tablet.getByRole('alert')).toHaveText('Dieser Code stimmt nicht oder wurde schon benutzt.');
    await expect(tablet).toHaveURL('/login/totp');
    expect(await ticketStatus(tablet)).toBe(403);
    await shot('UJ-01.S10', 'Totp', tablet);
    await tablet.getByTestId('auth.totp.recovery').fill(recoveryCodes[7]!);
    expect(await submitRecovery(tablet)).toBe(200);
    await expect(tablet).toHaveURL('/');
    expect(await ticketStatus(tablet)).toBe(200);
  });

  test('a wrong code signs nobody in and counts against the account @UJ-01.E9', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const lukas = seed.people.lukas;
    await signIn(page, server, mail, lukas.email); // the set-up's code is the first attempt
    const { secret } = factorOf(server, lukas.email)!;
    await server.clock.advance('30s');
    await server.quiesce();

    const device = await newPage();
    await confirmLink(device, server, mail, lukas.email);
    const right = await currentCode(server, secret);
    const wrong = String((Number(right) + 1) % 1_000_000).padStart(6, '0');
    const code = device.getByTestId('auth.totp.code');
    await code.fill(wrong);
    await device.getByTestId('auth.totp.submit').click();
    await expect(device.getByRole('alert')).toHaveText(
      'Dieser Code stimmt nicht oder wurde schon benutzt. Warte auf den nächsten Code in der App.',
    );
    await expect(code).toHaveAttribute('aria-invalid', 'true');
    await expect(device).toHaveURL('/login/totp');
    expect(await sessionState(device)).toBe('MFA_REQUIRED');
    expect(await ticketStatus(device)).toBe(403);
    await shot('UJ-01.E9', 'Totp', device);

    // The per-account limit counts every attempt: with the set-up and this one, 8 more wrong
    // codes reach the 10 of 15 minutes, and then even the right code waits until 08:15.
    for (let attempt = 3; attempt <= 10; attempt++) {
      await code.fill(wrong);
      const [answer] = await Promise.all([
        device.waitForResponse('**/auth/totp/verify'),
        device.getByTestId('auth.totp.submit').click(),
      ]);
      expect(answer.status(), `attempt ${attempt}`).toBe(422);
    }
    await code.fill(right);
    await device.getByTestId('auth.totp.submit').click();
    await expect(device.getByRole('alert')).toHaveText('Zu viele Versuche. Versuche es ab 08:15 wieder.');
    expect(await sessionState(device)).toBe('MFA_REQUIRED');
  });
});
