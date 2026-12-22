import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation } from '../../fixtures/invite';
import { asPageOf, START, enterCode, signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-11: the password next to the sign-in link (slice 1C.1, boards Account, Login and Invite). An
// auth journey: every person signs in for real inside the test; staff set up their second factor
// here, so their password is followed by the code of the app.

/** Opens Konto from the account menu of the signed-in shell. */
async function openAccount(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.page').click();
  await expect(page).toHaveURL('/account');
  await expect(page.getByTestId('account.title')).toHaveText('Konto');
}

/** Sets a password under Anmeldung on the account page and waits until it reads Aktiv. */
async function setPassword(page: Page, password: string): Promise<void> {
  await page.getByTestId('account.signin.password.open').click();
  await page.getByTestId('account.password.input').fill(password);
  await page.getByTestId('account.password.save').click();
  await expect(page.getByTestId('account.signin.status')).toHaveText(
    'Passwort gespeichert. Wir haben dir eine E-Mail geschickt.',
  );
  await expect(page.getByTestId('account.signin.password.active')).toHaveText('Aktiv');
}

/** Signs out from the account menu. */
async function signOut(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.signout').click();
  await expect(page).toHaveURL('/login');
}

/** Signs in with Mit Passwort anmelden on the login page. */
async function passwordSignIn(page: Page, email: string, password: string): Promise<void> {
  await page.getByTestId('auth.login.usePassword').click();
  await page.getByTestId('auth.login.email').fill(email);
  await page.getByTestId('auth.login.password').fill(password);
  await page.getByTestId('auth.login.signin').click();
}

test.describe('UJ-11 password', () => {
  test.use({ sessions: false });

  test('Mirjam sets a password of 14 characters, signs out and signs in with it; staff still enter the code @UJ-11.S14', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    const password = 'Sonnenblume-27';
    expect(password).toHaveLength(14);

    // Konto → Anmeldung: the sign-in link is active, no password yet.
    await signIn(page, server, mail, mirjam.email);
    await openAccount(page);
    await expect(page.getByTestId('account.profile.email')).toHaveText(mirjam.email);
    await expect(page.getByTestId('account.signin.link')).toContainText('Aktiv');
    await expect(page.getByTestId('account.signin.password.meta')).toHaveText(
      'Nicht festgelegt · mindestens 12 Zeichen',
    );
    await expect(page.getByTestId('account.signin.password.open')).toHaveText('Festlegen');
    await setPassword(page, password);
    await expect(page.getByTestId('account.signin.password.meta')).toHaveText('Festgelegt am 11.01.2027');
    await expect(page.getByTestId('account.signin.password.open')).toHaveText('Ändern');
    await shot('UJ-11.S14', 'Account');
    // Changing it later asks for the current one (not needed within 10 minutes of signing in).
    await page.getByTestId('account.signin.password.open').click();
    await expect(page.getByTestId('account.password.current')).toBeVisible();
    await page.getByTestId('account.password.cancel').click();

    // An email tells her about the new method; it never holds the password.
    await server.quiesce();
    const notice = (await mail.to(mirjam.email))[0]!;
    expect(notice.subject).toBe('Neue Anmeldemethode: Passwort');
    expect(notice.text).toContain(`Hallo ${mirjam.firstName}`);
    expect(notice.text).toContain('ist jetzt ein Passwort festgelegt');
    expect(notice.text).not.toContain(password);

    // She signs out and back in with her address and the password: her start page.
    await signOut(page);
    await page.getByTestId('auth.login.usePassword').click();
    await expect(page.getByTestId('auth.login.usePassword')).toHaveCount(0);
    await page.getByTestId('auth.login.email').fill(mirjam.email);
    await page.getByTestId('auth.login.password').fill(password);
    await shot('UJ-11.S14', 'Login');
    const before = (await mail.to(mirjam.email)).length;
    await page.getByTestId('auth.login.signin').click();
    await expect(page).toHaveURL('/');
    await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);
    // No sign-in link was needed.
    await server.quiesce();
    expect(await mail.to(mirjam.email)).toHaveLength(before);

    // A staff member: the password first, then the code of her app, as after a sign-in link.
    const elena = seed.people.elena;
    const staff = await newPage();
    await signIn(staff, server, mail, elena.email);
    await openAccount(staff);
    await setPassword(staff, 'Kuechenplan-2027');
    await signOut(staff);
    await passwordSignIn(staff, elena.email, 'Kuechenplan-2027');
    await expect(staff).toHaveURL('/login/totp');
    await expect(staff.getByTestId('shell.connection.lost')).toHaveCount(0);
    await enterCode(staff, server, elena.email);
    await expect(staff).toHaveURL(START);
    await expect(staff.getByTestId('shell.start.title')).toHaveText(`Hallo ${elena.name}`);

    // From this slice, an invitation's method step offers Passwort too: Carla picks it and sets one.
    const carla = seed.roster.guardians.find((g) => g.name === 'Carla Bianchi')!;
    const office = await newPage();
    await signIn(office, server, mail, seed.people.karin.email);
    await sendInvitation(office, carla.name, 'Eingeladen');
    const visitor = await newPage();
    await visitor.goto(inviteLinkIn(await newestInvitation(server, mail, carla.email, 1)));
    await visitor.getByTestId('auth.invite.lang.de-CH').click();
    await visitor.getByTestId('auth.invite.accept').click();
    await expect(visitor.getByTestId('auth.invite.method.title')).toHaveText(['Anmeldelink per E-Mail', 'Passwort']);
    await visitor.getByTestId('auth.invite.method.PASSWORD').click();
    await expect(visitor.getByTestId('auth.invite.finish')).toHaveText('Passwort festlegen');
    await expect(visitor.getByTestId('auth.invite.finishHint')).toHaveText(
      'Im nächsten Schritt wählst du dein Passwort.',
    );
    await shot('UJ-11.S14', 'Invite', visitor);
    await visitor.getByTestId('auth.invite.finish').click();
    await expect(visitor.getByTestId('auth.invite.password.title')).toHaveText('Passwort festlegen');
    await visitor.getByTestId('auth.invite.password.input').fill('Lucas-Mutter-2027');
    await visitor.getByTestId('auth.invite.password.save').click();
    await expect(visitor).toHaveURL('/');
    await signOut(visitor);
    await passwordSignIn(visitor, carla.email, 'Lucas-Mutter-2027');
    await expect(visitor).toHaveURL('/');
    await expect(visitor.getByTestId('shell.start.title')).toHaveText(`Hallo ${carla.name}`);
  });

  test('a password of 11 characters gets a field error naming the minimum of 12; nothing is saved @UJ-11.E11', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    const short = 'Elf-Zeichen';
    expect(short).toHaveLength(11);
    await signIn(page, server, mail, mirjam.email);
    await openAccount(page);
    await page.getByTestId('account.signin.password.open').click();
    await page.getByTestId('account.password.input').fill(short);
    await page.getByTestId('account.password.save').click();

    const form = page.getByTestId('account.password.form');
    await expect(form.locator('.sk-error')).toHaveText('Das Passwort braucht mindestens 12 Zeichen.');
    await expect(page.getByTestId('account.password.input')).toHaveAttribute('aria-invalid', 'true');
    await expect(page.getByTestId('account.signin.status')).toHaveText('');
    await shot('UJ-11.E11', 'Account');

    // The server refuses it too, whatever the page checks.
    const answer = await page.request.post('/auth/password', {
      data: { password: short },
      headers: await asPageOf(page),
    });
    expect(answer.status()).toBe(422);
    expect(await answer.json()).toEqual({ error: 'too_short', min: 12, max: 256 });

    // Nothing was saved: after a reload there is still no password, no email went out, and the
    // short password does not sign in.
    await page.reload();
    await expect(page.getByTestId('account.signin.password.meta')).toHaveText(
      'Nicht festgelegt · mindestens 12 Zeichen',
    );
    await expect(page.getByTestId('account.signin.password.active')).toHaveCount(0);
    await server.quiesce();
    const mails = await mail.to(mirjam.email);
    expect(mails.filter((m) => m.subject === 'Neue Anmeldemethode: Passwort')).toEqual([]);
    const login = await page.request.post('/auth/password/sign-in', { data: { email: mirjam.email, password: short } });
    expect(login.status()).toBe(401);
  });
});
