import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation } from '../../fixtures/invite';
import { START, confirmLink, signIn } from '../../fixtures/login';
import { addAuthenticator } from '../../fixtures/passkey';
import { seed } from '../../fixtures/seed';

// UJ-11.S18, E5: passkeys (slice 5C.1) with the browser's virtual authenticator. The person adds one on the
// account page, signs in with it, and removes it; a staff member uses hers in place of the code; an invited
// person chooses it as her way to sign in. A device that does not check its person stores nothing.

test.use({ host: 'localhost', sessions: false });

const mirjam = seed.people.mirjam;
const karin = seed.people.karin;
const helene = seed.roster.guardians.find((g) => g.name === 'Hélène Favre')!;

async function openAccount(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.page').click();
  await expect(page).toHaveURL('/account');
  await expect(page.getByTestId('account.session').first()).toBeVisible();
}

async function signOut(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.signout').click();
  await expect(page).toHaveURL('/login');
}

test.describe('UJ-11 passkeys', () => {
  test('a passkey is added, signs in, confirms the second factor and is removed @UJ-11.S18 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const device = await addAuthenticator(page);
    await signIn(page, server, mail, mirjam.email);
    await openAccount(page);
    const card = page.getByTestId('account.passkey');
    await expect(card.getByTestId('account.passkey.active')).toHaveCount(0);
    await card.getByTestId('account.passkey.add').click();
    // The device and whose it is are offered as the name; she may type her own.
    await expect(card.getByTestId('account.passkey.label')).toHaveValue(new RegExp(` von ${mirjam.firstName}$`));
    await card.getByTestId('account.passkey.label').fill('');
    await card.getByTestId('account.passkey.save').click();
    await expect(card.getByRole('alert')).toContainText('Gib eine Bezeichnung');
    await card.getByTestId('account.passkey.label').fill('iPhone von Mirjam');
    await card.getByTestId('account.passkey.save').click();
    await expect(card.getByTestId('account.passkey.note')).toHaveText(
      'Passkey gespeichert. Du erhältst eine E-Mail zur Bestätigung.',
    );
    await expect(card.getByTestId('account.passkey.active')).toHaveText('Aktiv');
    await expect(card.getByTestId('account.passkey.name')).toHaveText('iPhone von Mirjam');
    await expect(card.getByTestId('account.passkey.since')).toHaveText('seit 11.01.2027');
    expect(await device.count()).toBe(1);
    await shot('UJ-11.S18', 'Account');
    await server.quiesce();
    expect((await mail.to(mirjam.email))[0]!.subject).toBe('Neue Anmeldemethode: Passkey');

    // The login page: one click, no address, no code.
    await device.answers(false);
    await signOut(page);
    await expect(page.getByTestId('auth.login.passkey')).toHaveText('Mit Passkey anmelden');
    await shot('UJ-11.S18', 'Login');
    await device.answers(true);
    await page.getByTestId('auth.login.passkey').click();
    await expect(page).toHaveURL(START);
    await expect(page.getByTestId('shell.app')).toBeVisible();

    // She removes it: the confirmation names what is left, an email tells her.
    await openAccount(page);
    await card.getByTestId('account.passkey.remove').click();
    await expect(card.getByTestId('account.passkey.confirm')).toContainText('«iPhone von Mirjam» entfernen?');
    await expect(card.getByTestId('account.passkey.confirm.text')).toContainText('Der Anmeldelink per E-Mail bleibt.');
    await card.getByTestId('account.passkey.confirm.remove').click();
    await expect(card.getByTestId('account.passkey.note')).toHaveText(
      'Passkey entfernt. Du erhältst eine E-Mail zur Bestätigung.',
    );
    await expect(card.getByTestId('account.passkey.row')).toHaveCount(0);
    await server.quiesce();
    expect((await mail.to(mirjam.email))[0]!.subject).toBe('Anmeldemethode entfernt: Passkey');
    // The device still has it; the school does not take it any more.
    await device.answers(false);
    await signOut(page);
    await expect(page.getByTestId('auth.login.passkey')).toBeVisible();
    await device.answers(true);
    await page.getByTestId('auth.login.passkey').click();
    await expect(page.getByTestId('auth.login.passkey.wrong')).toHaveText(/Dieser Passkey gilt hier nicht/);
    await expect(page).toHaveURL('/login');

    // Staff: the passkey in place of the code after a sign-in link.
    const office = await newPage();
    const laptop = await addAuthenticator(office);
    await signIn(office, server, mail, karin.email);
    await openAccount(office);
    await office.getByTestId('account.passkey.add').click();
    await office.getByTestId('account.passkey.save').click();
    await expect(office.getByTestId('account.passkey.active')).toBeVisible();
    // Meanwhile the invitation for the last part leaves.
    await sendInvitation(office, helene.name, 'Noch nicht eingeladen');
    await office.context().clearCookies();
    // She takes the link this time, not the passkey the browser offers under the address field.
    await laptop.answers(false);
    await confirmLink(office, server, mail, karin.email);
    await expect(office).toHaveURL('/login/totp');
    await office.getByTestId('auth.totp.usePasskey').click();
    await expect(office.getByTestId('auth.totp.title')).toHaveText('Mit Passkey bestätigen');
    await expect(office.getByTestId('auth.totp.useApp')).toHaveText('Code aus der App verwenden');
    await shot('UJ-11.S18', 'Totp', office);
    await laptop.answers(true);
    await office.getByTestId('auth.totp.passkey').click();
    await expect(office).toHaveURL('/overview');

    // The invitation's method step offers it too.
    const guest = await newPage();
    await addAuthenticator(guest);
    await guest.goto(inviteLinkIn(await newestInvitation(server, mail, helene.email, 1)));
    await guest.getByTestId('auth.invite.accept').click();
    await guest.getByTestId('auth.invite.method.PASSKEY').click();
    await shot('UJ-11.S18', 'Invite', guest);
    await guest.getByTestId('auth.invite.finish').click();
    await guest.getByTestId('auth.passkey.label').fill('Téléphone');
    await guest.getByTestId('auth.passkey.save').click();
    await expect(guest).toHaveURL(START);
    await openAccount(guest);
    await expect(guest.getByTestId('account.passkey.name')).toHaveText('Téléphone');

    // The office reads it beside the second factor, which is not set up: the link by email still opens her account alone.
    await office.goto('/people?kind=guardians');
    await office.getByTestId('people.list.search').fill(helene.name);
    await expect(office.getByTestId('people.list.row')).toHaveCount(1);
    await office.getByTestId('people.list.name').click();
    await expect(office.getByTestId('people.person.account.secondFactor')).toHaveText(
      'Freiwillig · nicht eingerichtet',
    );
    await expect(office.getByTestId('people.person.account.passkey')).toHaveText('Eingerichtet');
  });

  test('a device that does not check the person stores no passkey @UJ-11.E5', async ({ page, server, mail, shot }) => {
    const device = await addAuthenticator(page);
    await device.verifies(false);
    await signIn(page, server, mail, mirjam.email);
    const before = (await mail.to(mirjam.email)).length;
    await openAccount(page);
    const card = page.getByTestId('account.passkey');
    await card.getByTestId('account.passkey.add').click();
    await card.getByTestId('account.passkey.label').fill('iPad von Mirjam');
    await card.getByTestId('account.passkey.save').click();
    const refused = card.getByTestId('account.passkey.refused');
    await expect(refused).toContainText(
      /Der Passkey wurde nicht gespeichert\.\s+Dein Gerät hat nicht geprüft, dass du es bist\./,
    );
    await expect(refused.getByTestId('account.passkey.retry')).toHaveText('Nochmals versuchen');
    await expect(card.getByTestId('account.passkey.active')).toHaveCount(0);
    await shot('UJ-11.E5', 'Account');
    await server.quiesce();
    expect(await mail.to(mirjam.email), 'no email about nothing').toHaveLength(before);

    // The way forward: once more with the name she typed, or the authenticator app.
    await refused.getByTestId('account.passkey.retry').click();
    await expect(card.getByTestId('account.passkey.label')).toHaveValue('iPad von Mirjam');
    await card.getByTestId('account.passkey.save').click();
    await refused.getByTestId('account.passkey.app').click();
    await expect(page).toHaveURL('/account/factor');
    await expect(page.getByTestId('auth.setup.secret')).toBeVisible();
    expect(await device.count()).toBe(0);
  });
});
