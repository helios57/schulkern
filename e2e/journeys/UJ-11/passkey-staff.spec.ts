import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { inviteLinkIn, newestInvitation, sendInvitation } from '../../fixtures/invite';
import { START, confirmLink, signIn } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { type Authenticator, addAuthenticator } from '../../fixtures/passkey';
import { seed } from '../../fixtures/seed';

// UJ-11.S46–S48, E46: a passkey as the second factor of a staff member (slice 5C.1), with the browser's virtual
// authenticator: in place of the app at the set-up and in an invitation, in the step-up prompt, and kept as her last one.

test.use({ host: 'localhost', sessions: false });

const { lukas, karin, petra } = {
  ...seed.people,
  petra: seed.roster.staff.find((s) => s.name === 'Petra Lang')!,
};
const nadia = seed.roster.additions.nadia;

async function openAccount(page: Page): Promise<void> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.page').click();
  await expect(page).toHaveURL('/account');
  await expect(page.getByTestId('account.session').first()).toBeVisible();
}

/** Lukas follows his first sign-in link and sets up a passkey instead of the authenticator app. */
async function setUpPasskey(page: Page, server: Server, mail: Mail): Promise<Authenticator> {
  const device = await addAuthenticator(page);
  await confirmLink(page, server, mail, lukas.email);
  await expect(page).toHaveURL('/account/second-factor');
  await page.getByTestId('auth.setup.passkey.use').click();
  await expect(page.getByTestId('auth.passkey.title')).toHaveText('Passkey einrichten');
  await page.getByTestId('auth.passkey.label').fill('Laptop Schulhaus');
  return device;
}

test.describe('UJ-11 a passkey as the second factor of staff', () => {
  test('a passkey instead of the app at the first sign-in, with its recovery codes @UJ-11.S46 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const device = await setUpPasskey(page, server, mail);
    await shot('UJ-11.S46', 'Totp');
    await page.getByTestId('auth.passkey.save').click();
    await expect(page.getByTestId('auth.codes.code')).toHaveCount(10);
    await page.getByTestId('auth.codes.continue').click();
    await expect(page).toHaveURL(START);
    await expect(page.getByTestId('shell.app')).toBeVisible();

    // The next sign-in link asks for it, or for one of the codes: he has no app.
    await device.answers(false);
    await page.context().clearCookies();
    await confirmLink(page, server, mail, lukas.email);
    await expect(page).toHaveURL('/login/totp');
    await expect(page.getByTestId('auth.totp.title')).toHaveText('Mit Passkey bestätigen');
    await expect(page.getByTestId('auth.totp.useApp')).toHaveCount(0);
    // Another way takes the focus with it.
    await page.getByTestId('auth.totp.toggle').click();
    await expect(page.getByTestId('auth.totp.recovery')).toBeFocused();
    await page.getByTestId('auth.totp.usePasskey').click();
    await expect(page.getByTestId('auth.totp.passkey')).toBeFocused();
    await device.answers(true);
    await page.getByTestId('auth.totp.passkey').click();
    await expect(page).toHaveURL(START);
  });

  test('an invited staff member chooses the passkey and is in with one device @UJ-11.S47', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await signIn(page, server, mail, karin.email);
    await page.goto('/people/new');
    await page.getByTestId('people.new.staff').click();
    await page.getByTestId('people.new.firstName').fill(nadia.firstName);
    await page.getByTestId('people.new.lastName').fill(nadia.lastName);
    await page.getByTestId('people.new.email').fill(nadia.email!);
    // Role 3 is ROLE_TEACHER of schulkern.core.v1.Role.
    await page.getByTestId('people.new.role.3').check();
    await page.getByTestId('people.new.save').click();
    await expect(page.getByTestId('people.person.name')).toHaveText(nadia.name);
    await expect(page.getByTestId('people.person.account.passkey')).toHaveCount(0);
    const herPage = page.url();
    await sendInvitation(page, nadia.name, 'Noch nicht eingeladen', 'staff');

    const guest = await newPage();
    await addAuthenticator(guest);
    await guest.goto(inviteLinkIn(await newestInvitation(server, mail, nadia.email!, 1)));
    await guest.getByTestId('auth.invite.accept').click();
    await guest.getByTestId('auth.invite.method.PASSKEY').click();
    await shot('UJ-11.S47', 'Invite', guest);
    await guest.getByTestId('auth.invite.finish').click();
    await guest.getByTestId('auth.passkey.label').fill('Telefon von Nadia');
    await guest.getByTestId('auth.passkey.save').click();
    await expect(guest.getByTestId('auth.codes.code')).toHaveCount(10);
    await guest.getByTestId('auth.codes.continue').click();
    await expect(guest).toHaveURL(START);
    await expect(guest.getByTestId('shell.app')).toBeVisible();

    // Her page at the office: the second factor is set up, and the passkey stands on its own.
    await page.goto(herPage);
    await expect(page.getByTestId('people.person.account.secondFactor')).toHaveText('Eingerichtet');
    await expect(page.getByTestId('people.person.account.passkey')).toHaveText('Eingerichtet');
    await shot('UJ-11.S47', 'PersonDetail');
  });

  test('the step-up prompt takes the passkey instead of the code @UJ-11.S48 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await addAuthenticator(page);
    await signIn(page, server, mail, karin.email);
    await openAccount(page);
    await page.getByTestId('account.passkey.add').click();
    await page.getByTestId('account.passkey.save').click();
    await expect(page.getByTestId('account.passkey.active')).toBeVisible();
    await server.clock.advance('11m');
    await server.quiesce();

    await page.goto('/people?kind=staff');
    await page.getByTestId('people.list.search').fill(petra.name);
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await page.getByTestId('people.list.name').click();
    await page.getByTestId('people.person.roles.edit').click();
    // Role 4 is ROLE_SECRETARY of schulkern.core.v1.Role.
    await page.getByTestId('people.roles.role-4').check();
    await page.getByTestId('people.roles.save').click();
    await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
    await page.getByTestId('shell.stepUp.usePasskey').click();
    await expect(page.getByTestId('shell.stepUp.passkey')).toBeFocused();
    await shot('UJ-11.S48', 'Totp');

    // Nothing is saved while the prompt waits; with the passkey the same command commits, and the form is not asked again.
    await page.getByTestId('shell.stepUp.passkey').click();
    await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
    await expect(page.getByTestId('people.person.role.state')).toHaveText([
      'Zugewiesen',
      'Zugewiesen',
      'Nicht zugewiesen',
    ]);
  });

  test('a staff member keeps the last second factor @UJ-11.E46', async ({ page, server, mail, shot }) => {
    await setUpPasskey(page, server, mail);
    await page.getByTestId('auth.passkey.save').click();
    await page.getByTestId('auth.codes.continue').click();
    await expect(page).toHaveURL(START);
    await openAccount(page);
    const card = page.getByTestId('account.passkey');
    await card.getByTestId('account.passkey.remove').click();
    await card.getByTestId('account.passkey.confirm.remove').click();
    await expect(card.getByTestId('account.passkey.problem')).toHaveText(
      'Das ist dein einziger zweiter Faktor. Richte zuerst die Authenticator-App oder einen weiteren Passkey ein.',
    );
    await expect(card.getByTestId('account.passkey.name')).toHaveText('Laptop Schulhaus');
    await shot('UJ-11.E46', 'Account');
    await page.reload();
    await expect(card.getByTestId('account.passkey.name')).toHaveText('Laptop Schulhaus');
  });
});
