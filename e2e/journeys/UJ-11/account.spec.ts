import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { asPageOf, START, confirmLink, signIn, storedFactor, useSession } from '../../fixtures/login';
import { loadedAhead } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';
import { lostConnection } from '../../fixtures/slow-answers';
import { totpCode, totpStep } from '../../fixtures/totp';

// UJ-11: account security (slice 1C.3). The account page (board Account) lists the person's devices
// and sessions; one of them or all of them are signed out, and their sockets close with 1008. A
// sensitive action (a role change, signing out everywhere with a second factor) asks for the second
// factor again when it is older than 10 minutes: the prompt (board Totp, "Step-up") opens in place,
// and the same command runs on after the code. The auth journeys sign in inside the test.

const mirjam = seed.people.mirjam;
const karin = seed.people.karin;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

/** The devices of UJ-11.S1, as their browsers name themselves. */
const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1';
const IPAD =
  'Mozilla/5.0 (iPad; CPU OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1';
const DESKTOP_CHROME =
  'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36';

/** Opens Konto from the account menu. */
async function openAccount(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.page').click();
  await expect(page).toHaveURL('/account');
  await expect(page.getByTestId('account.session').first()).toBeVisible();
}

/** The row of a device in the session list. */
function row(page: Page, device: string) {
  return page
    .getByTestId('account.session')
    .filter({ has: page.getByTestId('account.session.device').getByText(device) });
}

/** Opens a staff member's person page from the people list. */
async function openStaff(page: Page, name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.list.group.staff').click();
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** The step-up code of a stored staff session at the server's clock now (a new step, UJ-01.E5). */
async function stepUpCode(server: Server, secret: string, lastStep: number): Promise<string> {
  let now = await server.clock.now();
  if (totpStep(now) <= lastStep) now = await server.clock.advance('30s');
  return totpCode(secret, now);
}

test.describe('UJ-11 account security', () => {
  test('the device list and signing the iPad out (1008, email) @UJ-11.S1 @phone', async ({
    newPage,
    server,
    mail,
    shot,
  }) => {
    // The iPad was last used 3 days ago; the iPhone (home-screen app) and the desktop Chrome today.
    const ipad = await newPage({ userAgent: IPAD });
    await signIn(ipad, server, mail, mirjam.email);
    await server.clock.advance('72h');
    await server.quiesce();
    const desktop = await newPage({ userAgent: DESKTOP_CHROME });
    await signIn(desktop, server, mail, mirjam.email);
    const iphone = await newPage({ userAgent: IPHONE });
    await signIn(iphone, server, mail, mirjam.email);

    await openAccount(iphone);
    await expect(iphone.getByTestId('account.session.device')).toHaveText([
      /^iPhone\s*Dieses Gerät$/,
      'Windows-Computer',
      'iPad',
    ]);
    await expect(iphone.getByTestId('account.session.browser')).toHaveText(['Safari', 'Chrome', 'Safari']);
    await expect(iphone.getByTestId('account.session.last')).toHaveText(['Jetzt', 'Heute, 08:00', '11.01.2027, 08:00']);
    await expect(iphone.getByTestId('account.session.current')).toHaveCount(1);
    await shot('UJ-11.S1', 'Account', iphone);

    await row(iphone, 'iPad').getByTestId('account.session.signOut').click();
    await expect(iphone.getByTestId('account.sessions.status')).toHaveText(
      'iPad abgemeldet. Du erhältst eine E-Mail zur Bestätigung.',
    );
    await expect(iphone.getByTestId('account.session.device')).toHaveText([/^iPhone/, 'Windows-Computer']);

    // Live, the iPad's socket closed (1008): it shows the login page, and its refresh cookie is dead.
    await expect(ipad).toHaveURL('/login');
    await expect(ipad.getByTestId('auth.login.email')).toBeVisible();
    expect((await ipad.request.post('/auth/refresh')).status()).toBe(401);
    // The other two keep working.
    await desktop.reload();
    await expect(desktop.getByTestId('shell.app')).toBeVisible();
    await expect(iphone.getByTestId('shell.app')).toBeVisible();

    await server.quiesce();
    const mails = await mail.to(mirjam.email);
    expect(mails[0]!.subject).toBe('Ein Gerät wurde abgemeldet');
    expect(mails[0]!.text).toContain(`Hallo ${mirjam.firstName}`);
  });

  test('Überall abmelden ends all three sessions, every tab shows the login page @UJ-11.S9', async ({
    page,
    newTab,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const other = await newPage();
    await signIn(other, server, mail, mirjam.email);
    const third = await newPage();
    await signIn(third, server, mail, mirjam.email);
    await signIn(page, server, mail, mirjam.email);
    const tab = await newTab();
    await tab.goto('/');
    await expect(tab.getByTestId('shell.app')).toBeVisible();

    await openAccount(page);
    await expect(page.getByTestId('account.session')).toHaveCount(3);
    await page.getByTestId('account.sessions.all').click();
    await shot('UJ-11.S9', 'Account');
    await page.getByTestId('account.sessions.all.confirm').click();

    // No second factor: no prompt. Live, every tab of every device leaves for the login page.
    for (const p of [page, tab, other, third]) {
      await expect(p).toHaveURL('/login');
      await expect(p.getByTestId('shell.app')).toHaveCount(0);
    }
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    await shot('UJ-11.S9', 'Login');
    for (const p of [page, other, third]) expect((await p.request.post('/auth/refresh')).status()).toBe(401);
  });

  test('Mirjam signs out without a connection: nothing of hers stays, and nobody is signed in when it is back @UJ-11.E52', async ({
    page,
    newTab,
    server,
    mail,
    shot,
  }) => {
    const socket = await lostConnection(page);
    // The sign-in page is loaded ahead.
    const ahead = loadedAhead(page, 'auth.login.email', 'Anmeldelink senden', '.sk-auth-section');
    await signIn(page, server, mail, mirjam.email);
    await ahead;
    const other = await newTab();
    const second = await lostConnection(other);
    await other.goto('/');
    await expect(other.getByTestId('shell.account.name')).toHaveText(mirjam.name);
    await page.context().setOffline(true);
    await Promise.all([socket.drop(), second.drop()]);
    await expect(page.getByTestId('shell.connection.lost')).toBeVisible();
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.signout').click();
    await expect(page.getByTestId('auth.login.email')).toBeVisible();
    await expect(page.locator('body')).not.toContainText(mirjam.firstName);
    await shot('UJ-11.E52', 'Login');
    // Her other tab is over too: nothing of hers stands there, and it opens no page of hers.
    await expect(other.getByTestId('shell.app')).toHaveCount(0);
    await expect(other.locator('body')).not.toContainText(mirjam.firstName);

    // The network is back: her sign-out goes first, before anything asks who is there.
    const asked: string[] = [];
    page.on('request', (r) => {
      const { pathname } = new URL(r.url());
      if (pathname.startsWith('/auth/')) asked.push(pathname);
    });
    const left = page.waitForResponse((r) => new URL(r.url()).pathname === '/auth/logout');
    socket.restore();
    second.restore();
    await page.context().setOffline(false);
    expect((await left).ok()).toBe(true);
    expect(asked[0]).toBe('/auth/logout');
    await page.goto('/');
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByTestId('auth.login.email')).toBeVisible();
    await expect(other).toHaveURL(/\/login$/);
  });

  test('Mirjam sets up the optional second factor; the next sign-in and Überall abmelden ask for it @UJ-11.S12', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    await openAccount(page);
    await expect(page.getByTestId('account.method.totp.state')).toHaveCount(0);
    await page.getByTestId('account.method.totp.setup').click();
    await expect(page).toHaveURL('/account/factor');
    await expect(page.getByTestId('auth.setup.lead')).toContainText('Freiwillig und empfohlen');
    const secret = (await page.getByTestId('auth.setup.secret').textContent())!.trim();
    await shot('UJ-11.S12', 'Totp');

    // A session older than 10 minutes proves it is her with the current password first: a password
    // she set before this session opened. The page asks for it (a wrong one is told), and the same
    // key is set up afterwards.
    const phrase = 'Lern-Passwort-2027';
    expect(
      (
        await page.request.post('/auth/password', { data: { password: phrase }, headers: await asPageOf(page) })
      ).status(),
    ).toBe(204);
    await server.clock.advance('1m'); // the new session opens after the password was set
    await server.quiesce(); // her notice about the new password leaves before the next sign-in link
    await signIn(page, server, mail, mirjam.email);
    await server.clock.advance('11m');
    await page.goto('/account/factor');
    await expect(page.getByTestId('auth.setup.presence.title')).toHaveText('Bestätige, dass du es bist');
    await expect(page.getByTestId('auth.setup.secret')).toHaveCount(0);
    await page.getByTestId('auth.setup.presence.password').fill('Falsches-Passwort-2027');
    await page.getByTestId('auth.setup.presence.submit').click();
    await expect(page.getByRole('alert')).toHaveText('Das Passwort stimmt nicht.');
    await page.getByTestId('auth.setup.presence.password').fill(phrase);
    await page.getByTestId('auth.setup.presence.submit').click();
    await expect(page.getByTestId('auth.setup.secret')).toHaveText(secret);
    await expect(page.getByTestId('auth.setup.qr')).toHaveCount(0);

    let now = await server.clock.now();
    await page.getByTestId('auth.setup.code').fill(totpCode(secret, now));
    await page.getByTestId('auth.setup.submit').click();
    // 10 recovery codes, shown once; then the account page reads Aktiv.
    await expect(page.getByTestId('auth.codes.code')).toHaveCount(10);
    await page.getByTestId('auth.codes.continue').click();
    await expect(page).toHaveURL('/account');
    await expect(page.getByTestId('account.method.totp.state')).toHaveText('Aktiv');
    await shot('UJ-11.S12', 'Account');
    // An email tells her about the new sign-in method, without the secret.
    await server.quiesce();
    const notice = (await mail.to(mirjam.email))[0]!;
    expect(notice.subject).toBe('Neue Anmeldemethode: zweiter Faktor');
    expect(notice.text).toContain(`Hallo ${mirjam.firstName}`);
    expect(notice.text).not.toContain(secret.replaceAll(' ', ''));

    // Her next sign-in asks for the code.
    const next = await newPage();
    await confirmLink(next, server, mail, mirjam.email);
    await expect(next).toHaveURL('/login/totp');
    now = await server.clock.advance('30s');
    await next.getByTestId('auth.totp.code').fill(totpCode(secret, now));
    await next.getByTestId('auth.totp.submit').click();
    await expect(next).toHaveURL(START);

    // Überall abmelden, 11 minutes later, asks for it first (step-up).
    await server.clock.advance('11m');
    await server.quiesce();
    await page.getByTestId('account.sessions.all').click();
    await page.getByTestId('account.sessions.all.confirm').click();
    await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
    await expect(page.getByTestId('shell.stepUp.action')).toContainText('Überall abmelden');
    await page.getByTestId('shell.stepUp.code').fill(await stepUpCode(server, secret, totpStep(now)));
    await page.getByTestId('shell.stepUp.submit').click();
    for (const p of [page, next]) await expect(p).toHaveURL('/login');
  });

  test('a role change with a second factor 25 minutes old: the step-up in place, the same command commits @UJ-11.S2', async ({
    page,
    server,
    shot,
  }) => {
    const factor = storedFactor(server, 'karin', karin.email);
    await useSession(page, 'karin');
    await server.clock.advance('25m');
    await server.quiesce();
    await openStaff(page, petra.name);
    await page.getByTestId('people.person.roles.edit').click();
    // Role 4 is ROLE_SECRETARY of schulkern.core.v1.Role.
    await page.getByTestId('people.roles.role-4').check();
    await page.getByTestId('people.roles.save').click();

    // STEP_UP_REQUIRED: the prompt opens over the form.
    await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
    await expect(page.getByTestId('shell.stepUp.action')).toContainText('Rollen ändern');
    await expect(page.getByTestId('shell.stepUp.action')).toContainText('Danach 10 Minuten keine weitere Abfrage');
    await shot('UJ-11.S2', 'Totp');
    await page.getByTestId('shell.stepUp.code').fill(await stepUpCode(server, factor.secret, factor.lastStep));
    await page.getByTestId('shell.stepUp.submit').click();

    // The same command committed, without re-entering the form.
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    const roles = page.getByTestId('people.person.role');
    await expect(roles.getByTestId('people.person.role.state')).toHaveText([
      'Zugewiesen',
      'Zugewiesen',
      'Nicht zugewiesen',
    ]);
    await shot('UJ-11.S2', 'PersonDetail');

    // No further prompt for 10 minutes.
    await server.clock.advance('9m');
    await server.quiesce();
    await page.getByTestId('people.person.roles.edit').click();
    await page.getByTestId('people.roles.role-4').uncheck();
    await page.getByTestId('people.roles.save').click();
    await expect(roles.getByTestId('people.person.role.state')).toHaveText([
      'Zugewiesen',
      'Nicht zugewiesen',
      'Nicht zugewiesen',
    ]);
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
  });

  test('a wrong code in the step-up, then Abbrechen: nothing saved, the form keeps its input @UJ-11.E12', async ({
    page,
    server,
    shot,
  }) => {
    const factor = storedFactor(server, 'karin', karin.email);
    await useSession(page, 'karin');
    await server.clock.advance('25m');
    await server.quiesce();
    await openStaff(page, petra.name);
    await page.getByTestId('people.person.roles.edit').click();
    await page.getByTestId('people.roles.role-4').check();
    await page.getByTestId('people.roles.save').click();
    await expect(page.getByTestId('shell.stepUp.title')).toBeVisible();

    // A wrong code: the text of UJ-01.E9.
    const right = await stepUpCode(server, factor.secret, factor.lastStep);
    const wrong = right.slice(0, 5) + String((Number(right[5]) + 1) % 10);
    await page.getByTestId('shell.stepUp.code').fill(wrong);
    await page.getByTestId('shell.stepUp.submit').click();
    await expect(page.getByTestId('shell.stepUp')).toContainText('Dieser Code stimmt nicht oder wurde schon benutzt.');
    await shot('UJ-11.E12', 'Totp');

    await page.getByTestId('shell.stepUp.cancel').click();
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    // The form is still open with her choice; nothing was saved.
    await expect(page.getByTestId('people.roles.role-4')).toBeChecked();
    await expect(page.getByTestId('people.roles.save')).toBeVisible();
    await page.getByTestId('people.roles.cancel').click();
    await expect(page.getByTestId('people.person.role').getByTestId('people.person.role.state')).toHaveText([
      'Zugewiesen',
      'Nicht zugewiesen',
      'Nicht zugewiesen',
    ]);
  });
});
