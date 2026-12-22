import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation, switchProvidersOn } from '../../fixtures/invite';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-01.E11: the school switches the sign-in with Google off (slice 5A.3) while Reto uses it. The local Google of the test
// server connects him on his invitation, as in UJ-01.S2.

const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
const carla = seed.roster.guardians.find((g) => g.name === 'Carla Bianchi')!;

test.describe('UJ-01 a sign-in method switched off', () => {
  test('Google off: the button is gone, the start answers 404, Reto is told and signs in with a link @UJ-01.E11', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await switchProvidersOn(page);
    await sendInvitation(page, reto.name, 'Eingeladen');
    const his = await newPage();
    await his.goto(inviteLinkIn(await newestInvitation(server, mail, reto.email, 1)));
    await his.getByTestId('auth.invite.accept').click();
    await his.getByTestId('auth.invite.method.GOOGLE').click();
    await server.oauth.identity('GOOGLE', { sub: 'google-reto', email: reto.email, email_verified: true });
    await his.getByTestId('auth.invite.finish').click();
    await expect(his).toHaveURL('/');
    await server.quiesce();
    const before = (await mail.to(reto.email)).length;

    // Before saving, the form says whom it reaches; the sign-in link has no switch.
    await page.goto('/settings');
    const card = page.getByTestId('settings.signin');
    await card.getByTestId('settings.signin.edit').click();
    await expect(card.getByTestId('settings.signin.link')).toContainText('Aktiv');
    await expect(card.getByTestId('settings.signin.link').getByRole('checkbox')).toHaveCount(0);
    await expect(card.getByTestId('settings.signin.effect')).toHaveCount(0);
    await card.getByTestId('settings.signin.google.switch').click();
    await expect(card.getByTestId('settings.signin.effect')).toHaveText(
      '1 Person hat ihr Google-Konto verknüpft. Sie kommt mit dem Link per E-Mail weiter hinein und wird informiert.',
    );
    await shot('UJ-01.E11', 'SettingsSchool');
    await card.getByTestId('settings.signin.save').click();
    await expect(card.getByTestId('settings.signin.method').getByTestId('settings.signin.method.state')).toHaveText([
      'Aktiv',
      'Aktiv',
      'Aus',
    ]);

    // Gone from the login page and from step 2 of an invitation; the address itself is not found.
    const visitor = await newPage();
    await visitor.goto('/login');
    await expect(visitor.getByTestId('auth.login.microsoft')).toBeVisible();
    await expect(visitor.getByTestId('auth.login.google')).toHaveCount(0);
    await shot('UJ-01.E11', 'Login', visitor);
    expect((await visitor.request.get('/auth/oauth/google/start', { maxRedirects: 0 })).status()).toBe(404);
    await sendInvitation(page, carla.name, 'Eingeladen');
    await visitor.goto(inviteLinkIn(await newestInvitation(server, mail, carla.email, 1)));
    await visitor.getByTestId('auth.invite.accept').click();
    await expect(visitor.getByTestId('auth.invite.method.LINK')).toBeVisible();
    await expect(visitor.getByTestId('auth.invite.method.GOOGLE')).toHaveCount(0);
    await shot('UJ-01.E11', 'Invite', visitor);

    // Reto: a notice, live, and an email that tells him how to get in.
    await expect(his.getByTestId('shell.bell.count')).toHaveText('1');
    await his.getByTestId('shell.bell').click();
    const entry = his.getByTestId('notifications.entry');
    await expect(entry.getByTestId('notifications.entry.topic')).toHaveText('Anmeldung mit Google');
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText(
      'Ist ausgeschaltet. Melde dich mit dem Anmeldelink per E-Mail an.',
    );
    await shot('UJ-01.E11', 'Notifications', his);
    await server.quiesce();
    const mails = await mail.to(reto.email);
    expect(mails).toHaveLength(before + 1);
    expect(mails[0]!.subject).toBe('Die Anmeldung mit Google ist ausgeschaltet');
    expect(mails[0]!.text).toContain('Melde dich ab jetzt mit dem Anmeldelink an');
    // Carla never connected Google: she is not told.
    expect((await mail.to(carla.email)).map((m) => m.subject)).not.toContain(
      'Die Anmeldung mit Google ist ausgeschaltet',
    );

    // The way in that is always there.
    const later = await newPage();
    await signIn(later, server, mail, reto.email);
    await expect(later.getByTestId('shell.child.name')).toHaveText(['Mael Wyss']);
  });
});
