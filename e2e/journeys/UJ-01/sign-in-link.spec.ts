import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import type { Message } from '../../fixtures/mail';
import { signInByLink } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { lostConnection } from '../../fixtures/slow-answers';

// An auth journey: its staff have no second factor yet and sign in inside the test, so its server
// clones the fixture template, not the run's session template (AGENTS.md §6.8 Sessions).
test.use({ sessions: false });

// UJ-01: the sign-in link (slice K2). Every test signs in for real: the address is typed into the
// login page, the mail is read from Mailpit, the link is opened in a browser.

/** The sign-in link of a mail: the app's confirm page with the token as the fragment. */
function linkIn(message: Message): string {
  const link = /https?:\/\/[^\s/]+\/login\/confirm#[\w-]{43}(?=\s|$)/.exec(message.text);
  expect(link, `the mail holds a sign-in link:\n${message.text}`).not.toBeNull();
  return link![0];
}

/** A time of day as the pages show it: 24 hours, Europe/Zurich. */
const zurichTime = (instant: Date) =>
  new Intl.DateTimeFormat('de-CH', {
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZone: 'Europe/Zurich',
  }).format(instant);

/** Types an address into the login page and asks for the link. */
async function askForLink(page: Page, email: string): Promise<void> {
  await page.goto('/login');
  await page.getByTestId('auth.login.email').fill(email);
  await page.getByTestId('auth.login.send').click();
  await expect(page).toHaveURL('/login/sent');
}

/** The session cookies the page's browser holds. */
const sessionCookies = async (page: Page) =>
  (await page.context().cookies()).filter((cookie) => cookie.name.startsWith('__Host-'));

/** What the server answers this browser when it asks who is signed in: 200 or 401. */
const sessionStatus = (page: Page) =>
  page.evaluate(async () => (await fetch('/auth/session', { cache: 'no-store' })).status);

test.describe('UJ-01 sign-in link', () => {
  test('a sign-in link is sent, confirmed with a click and signs in the device that opened it @UJ-01.S6 @phone', async ({
    page,
    newPage,
    newTab,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;

    // The login page: the school, the form.
    await page.goto('/login');
    await expect(page.getByTestId('auth.login.school')).toHaveText(seed.school.name);
    await expect(page.getByTestId('auth.login.send')).toHaveText('Anmeldelink senden');
    await expect(page.getByTestId('auth.login.hint')).toHaveText(
      'Du erhältst einen Link per E-Mail. Er ist 10 Minuten gültig.',
    );
    await shot('UJ-01.S6', 'Login');

    await page.getByTestId('auth.login.email').fill(mirjam.email);
    await page.getByTestId('auth.login.send').click();

    // "Schau in dein Postfach" names the address, the 10 minutes and the single use.
    await expect(page).toHaveURL('/login/sent');
    await expect(page.getByTestId('auth.sent.title')).toHaveText('Schau in dein Postfach');
    await expect(page.getByTestId('auth.sent.lead')).toHaveText(
      `Wenn es zu ${mirjam.email} ein Konto gibt, ist ein Anmeldelink unterwegs.`,
    );
    await expect(page.getByTestId('auth.sent.email')).toHaveText(mirjam.email);
    await expect(page.getByTestId('auth.sent.valid')).toHaveText(
      'Der Link ist 10 Minuten gültig und funktioniert einmal.',
    );
    await expect(page.getByTestId('auth.sent.device')).toHaveText(
      'Angemeldet wird das Gerät, auf dem du den Link öffnest.',
    );
    await expect(page.getByTestId('auth.sent.help')).toHaveText(
      'Prüfe den Spam-Ordner und die Schreibweise der Adresse. Pro Stunde kannst du 3 Links anfordern.',
    );
    await expect(page.getByTestId('auth.sent.status')).toHaveText('');

    await server.quiesce();
    const firstMail = await mail.to(mirjam.email);
    expect(firstMail.map((m) => m.subject)).toEqual([`Dein Anmeldelink für ${seed.school.name}`]);
    expect(firstMail[0]!.text).toContain(`Hallo ${mirjam.firstName}`);
    const link = linkIn(firstMail[0]!);
    expect(new URL(link).origin).toBe(server.url);

    // "Link erneut senden" sends a second email and says how many links are left.
    await page.getByTestId('auth.sent.resend').click();
    await expect(page.getByTestId('auth.sent.status')).toHaveText(
      `Neuer Link gesendet um ${zurichTime(server.start)}. Noch 1 Link in dieser Stunde.`,
    );
    await shot('UJ-01.S6', 'LoginSent');
    await server.quiesce();
    expect(await mail.to(mirjam.email)).toHaveLength(2);

    // "Andere E-Mail-Adresse verwenden" returns to the login page.
    await page.getByTestId('auth.sent.other').click();
    await expect(page).toHaveURL('/login');
    await expect(page.getByTestId('auth.login.email')).toHaveValue('');

    // The link is opened on another device. Opening it (as a mail scanner does) signs nobody in:
    // the confirm page says who would be signed in, and that is all.
    const device = await newPage();
    await device.goto(link);
    await expect(device.getByTestId('auth.confirm.title')).toHaveText(`Anmelden als ${mirjam.name}`);
    await expect(device.getByTestId('auth.confirm.email')).toHaveText(mirjam.email);
    await expect(device.getByTestId('auth.confirm.school')).toHaveText(seed.school.name);
    await expect(device.getByTestId('auth.confirm.submit')).toHaveText('Anmelden');
    expect(await sessionCookies(device)).toEqual([]);
    expect(await sessionStatus(device)).toBe(401);
    // Reloading the page does not use the link up either.
    await device.reload();
    await expect(device.getByTestId('auth.confirm.title')).toHaveText(`Anmelden als ${mirjam.name}`);
    await shot('UJ-01.S6', 'LoginSent-confirm', device);

    // Only the click creates the session, on the device that opened the link.
    await device.getByTestId('auth.confirm.submit').click();
    await expect(device).toHaveURL('/');
    await expect(device.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);
    await expect(device.getByTestId('shell.start.email')).toHaveText(mirjam.email);
    const cookies = await sessionCookies(device);
    expect(cookies.map((cookie) => cookie.name).sort()).toEqual(['__Host-refresh', '__Host-session']);
    for (const cookie of cookies) {
      expect(cookie, cookie.name).toMatchObject({ httpOnly: true, secure: true, sameSite: 'Strict', path: '/' });
    }
    expect(await sessionStatus(device)).toBe(200);
    // The session outlives a reload.
    await device.reload();
    await expect(device.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);

    // The device that asked for the link is not signed in.
    expect(await sessionCookies(page)).toEqual([]);
    expect(await sessionStatus(page)).toBe(401);
    await page.goto('/');
    await expect(page).toHaveURL('/login');

    // Signing out (account menu of the signed-in shell) ends the session and returns to the login page.
    await device.getByTestId('shell.account.open').click();
    await device.getByTestId('shell.account.signout').click();
    await expect(device).toHaveURL('/login');
    expect(await sessionCookies(device)).toEqual([]);
    expect(await sessionStatus(device)).toBe(401);

    // Mirjam signs in again in a second tab: her first one goes on with what she has typed. (An hour later: she has had her links.)
    await server.clock.advance('61m');
    await page.goto(await signInByLink(page, server, mail, mirjam.email));
    await page.goto('/account');
    await page.getByTestId('account.signin.password.open').click();
    await page.getByTestId('account.password.input').fill('Halb getippt');
    const second = await newTab();
    await second.goto(await signInByLink(second, server, mail, mirjam.email));
    await expect(second.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);
    await expect(page.getByTestId('account.password.input')).toHaveValue('Halb getippt');
    await expect(page.getByTestId('shell.connection.lost')).toHaveCount(0);

    // Two people on one computer: Sandra signs in there. The tab shows her own start page, and nothing of Mirjam stays in the other one.
    const sandra = seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!;
    await second.goto(await signInByLink(second, server, mail, sandra.email));
    await second.getByTestId('shell.account.open').click();
    await expect(second.getByTestId('shell.account.name')).toHaveText(sandra.name);
    await expect(page.locator('body')).not.toContainText(mirjam.name);
  });

  // Beside UJ-01.S6: one browser has one session. Mirjam signs in again in a second tab: her first one goes on with what she has typed, over
  // the same connection. After Sandra signed in, no tab shows Mirjam.
  test('signing in again keeps the other tab working; after somebody else no tab shows her', async ({
    page,
    newTab,
    server,
    mail,
  }) => {
    const mirjam = seed.people.mirjam;
    const sandra = seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!;
    await page.goto(await signInByLink(page, server, mail, mirjam.email));
    await page.goto('/account');
    await page.getByTestId('account.signin.password.open').click();
    await page.getByTestId('account.password.input').fill('Halb getippt');
    const second = await newTab();
    await second.goto(await signInByLink(second, server, mail, mirjam.email));
    await expect(second.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);
    expect((await server.stats()).connections).toBe(1);
    await expect(page.getByTestId('account.password.input')).toHaveValue('Halb getippt');
    // What she sends from there is hers: the password is saved.
    await page.getByTestId('account.password.input').fill('Vierzehn-Zeichen-2027');
    await page.getByTestId('account.password.save').click();
    await expect(page.getByTestId('account.signin.status')).not.toHaveText('');

    const third = await newTab();
    await third.goto(await signInByLink(third, server, mail, sandra.email));
    await third.getByTestId('shell.account.open').click();
    await expect(third.getByTestId('shell.account.name')).toHaveText(sandra.name);
    for (const tab of [page, second]) await expect(tab.locator('body')).not.toContainText(mirjam.name);
  });

  // The case only the page itself can see: it was without a connection while Sandra signed in, so nothing told it that its session ended.
  test('a tab whose connection comes back after somebody else signed in never goes on as that person', async ({
    page,
    newTab,
    server,
    mail,
  }) => {
    const mirjam = seed.people.mirjam;
    const sandra = seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!;
    const line = await lostConnection(page);
    await page.goto(await signInByLink(page, server, mail, mirjam.email));
    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.name')).toHaveText(mirjam.name);
    await line.drop();
    const second = await newTab();
    await second.goto(await signInByLink(second, server, mail, sandra.email));
    await second.getByTestId('shell.account.open').click();
    await expect(second.getByTestId('shell.account.name')).toHaveText(sandra.name);
    line.restore();
    await expect(page.locator('body')).not.toContainText(mirjam.name);
    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.name')).toHaveText(sandra.name);
  });

  test('signing out closes every tab of the person in this browser, also after she signed in twice', async ({
    page,
    newTab,
    server,
    mail,
  }) => {
    const mirjam = seed.people.mirjam;
    await page.goto(await signInByLink(page, server, mail, mirjam.email));
    await expect(page.getByTestId('shell.app')).toBeVisible();
    const second = await newTab();
    await second.goto(await signInByLink(second, server, mail, mirjam.email));
    await second.getByTestId('shell.account.open').click();
    await expect(second.getByTestId('shell.account.name')).toHaveText(mirjam.name);
    await second.getByTestId('shell.account.signout').click();
    for (const tab of [second, page]) {
      await expect(tab).toHaveURL(/\/login/);
      await expect(tab.locator('body')).not.toContainText(mirjam.name);
    }
  });

  test('a sign-in link opened after 11 minutes, or a second time, is no longer valid @UJ-01.E6', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    await askForLink(page, mirjam.email);
    await server.quiesce();
    const old = linkIn((await mail.to(mirjam.email))[0]!);

    // Opened 11 minutes after sending.
    await server.clock.advance('11m');
    await server.quiesce();
    await page.goto(old);
    await expect(page.getByTestId('auth.expired.title')).toHaveText('Dieser Link gilt nicht mehr');
    await expect(page.getByTestId('auth.expired.text')).toHaveText(
      'Anmeldelinks sind 10 Minuten gültig und funktionieren einmal. Fordere einen neuen an, das dauert nur einen Moment.',
    );
    await expect(page.getByTestId('auth.expired.again')).toHaveText('Neuen Link anfordern');
    await expect(page.getByTestId('auth.confirm.submit')).toHaveCount(0);
    expect(await sessionCookies(page)).toEqual([]);
    expect(await sessionStatus(page)).toBe(401);
    await shot('UJ-01.E6', 'LoginSent');

    // "Neuen Link anfordern" leads to the login page; the new link works.
    await page.getByTestId('auth.expired.again').click();
    await expect(page).toHaveURL('/login');
    await page.getByTestId('auth.login.email').fill(mirjam.email);
    await page.getByTestId('auth.login.send').click();
    await expect(page).toHaveURL('/login/sent');
    await server.quiesce();
    const mails = await mail.to(mirjam.email);
    expect(mails).toHaveLength(2);
    const fresh = mails.map(linkIn).find((link) => link !== old)!;
    await page.goto(fresh);
    await page.getByTestId('auth.confirm.submit').click();
    await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);

    // The same link a second time, on another device: no longer valid, no session.
    const other = await newPage();
    await other.goto(fresh);
    await expect(other.getByTestId('auth.expired.title')).toHaveText('Dieser Link gilt nicht mehr');
    await expect(other.getByTestId('auth.expired.again')).toHaveText('Neuen Link anfordern');
    await expect(other.getByTestId('auth.confirm.submit')).toHaveCount(0);
    expect(await sessionCookies(other)).toEqual([]);
    expect(await sessionStatus(other)).toBe(401);

    // And on the device that used it: the page says the same; the session it opened is untouched.
    await page.goto(fresh);
    await expect(page.getByTestId('auth.expired.title')).toHaveText('Dieser Link gilt nicht mehr');
    expect(await sessionStatus(page)).toBe(200);
  });

  test('the page after the sign-in does not load: it says so, and Nochmals öffnen leads there without a new link @UJ-01.E12', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    await askForLink(page, mirjam.email);
    await server.quiesce();
    const [message] = await mail.to(mirjam.email);
    await page.goto(linkIn(message!));
    await expect(page.getByTestId('auth.confirm.submit')).toBeVisible();
    await page.route('**/*.js', (route) => route.abort());
    await page.getByTestId('auth.confirm.submit').click();
    await expect(page.getByTestId('shell.notOpened.why')).toHaveText(
      'Die Seite hat sich nicht geöffnet. Du bleibst hier. Versuch es noch einmal.',
    );
    await expect(page.getByTestId('auth.confirm.status')).toHaveText('');
    await expect(page.getByTestId('auth.confirm.submit')).toBeDisabled();
    await shot('UJ-01.E12', 'LoginSent');

    // The link is spent, the session is there.
    await page.unroute('**/*.js');
    await page.getByTestId('shell.notOpened.again').click();
    await expect(page.getByTestId('shell.account.name')).toHaveText(mirjam.name);
    expect(await sessionStatus(page)).toBe(200);
  });

  test('a fourth sign-in link within an hour is not sent; the page says from when there are links again @UJ-01.E7', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    // Two people ask side by side: one has an account, the other's address is unknown. Both pages
    // must say the same at every step.
    const stranger = await newPage();
    const pages = [page, stranger];
    const everyStatus = async (text: string) => {
      for (const p of pages) await expect(p.getByTestId('auth.sent.status')).toHaveText(text);
    };
    const resend = async () => {
      for (const p of pages) await p.getByTestId('auth.sent.resend').click();
    };

    // 08:00: the first link.
    const first = await server.clock.now();
    await askForLink(page, mirjam.email);
    await askForLink(stranger, seed.unknownEmail);
    await expect(stranger.getByTestId('auth.sent.lead')).toHaveText(
      `Wenn es zu ${seed.unknownEmail} ein Konto gibt, ist ein Anmeldelink unterwegs.`,
    );
    await everyStatus('');

    // 08:02: the second.
    const second = await server.clock.advance('2m');
    await server.quiesce();
    await resend();
    await everyStatus(`Neuer Link gesendet um ${zurichTime(second)}. Noch 1 Link in dieser Stunde.`);

    // 08:05: the third and last of this hour. More links from one hour after the first.
    const third = await server.clock.advance('3m');
    await server.quiesce();
    const again = zurichTime(new Date(first.getTime() + 60 * 60 * 1000));
    await resend();
    await everyStatus(`Neuer Link gesendet um ${zurichTime(third)}. Weitere Links gibt es wieder ab ${again}.`);

    // 08:06: a fourth is asked for. No email; the page says from when links are available again.
    await server.clock.advance('1m');
    await server.quiesce();
    await resend();
    await everyStatus(`Weitere Links gibt es wieder ab ${again}.`);
    await shot('UJ-01.E7', 'LoginSent');
    await server.quiesce();
    expect(await mail.to(mirjam.email)).toHaveLength(3);
    expect(await mail.to(seed.unknownEmail)).toEqual([]);

    // Asking through the login form instead changes nothing: still no fourth email.
    await askForLink(page, mirjam.email);
    await askForLink(stranger, seed.unknownEmail);
    await everyStatus(`Weitere Links gibt es wieder ab ${again}.`);
    await server.quiesce();
    expect(await mail.to(mirjam.email)).toHaveLength(3);

    // At the time the page named, there is a link again.
    const later = await server.clock.set(new Date(first.getTime() + 60 * 60 * 1000));
    await server.quiesce();
    await resend();
    const afterSecond = zurichTime(new Date(second.getTime() + 60 * 60 * 1000));
    await everyStatus(`Neuer Link gesendet um ${zurichTime(later)}. Weitere Links gibt es wieder ab ${afterSecond}.`);
    await server.quiesce();
    expect(await mail.to(mirjam.email)).toHaveLength(4);
    expect(await mail.to(seed.unknownEmail)).toEqual([]);
  });
});
