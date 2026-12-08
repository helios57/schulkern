import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation, switchProvidersOn } from '../../fixtures/invite';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-01: sign-in with Google and Microsoft (slice 1C.4). The server's local providers
// (internal/testfx/oidctest) stand in for Google and for Microsoft with two tenants: the school's
// tid-school and a foreign tid-other; server.oauth.identity() sets who signs in there. The school
// admin switches both on with her stored session (useSession); the invited person accepts her link in
// a browser context of her own and connects the provider on step 2 of the invitation.

const roster = seed.roster;
const guardian = (name: string) => roster.guardians.find((g) => g.name === name)!;
const nora = seed.people.nora;
const noraOnRoster = roster.students.find((s) => s.email === nora.email)!;

/** The parameters of the browser's request to the provider's authorization endpoint. */
function authorizeRequests(page: Page): URLSearchParams[] {
  const seen: URLSearchParams[] = [];
  page.context().on('request', (request) => {
    const url = new URL(request.url());
    if (url.pathname.endsWith('/authorize')) seen.push(url.searchParams);
  });
  return seen;
}

/** The session cookie of a page's context, if any. */
async function sessionCookie(page: Page): Promise<string | undefined> {
  return (await page.context().cookies()).find((c) => c.name === '__Host-session')?.value;
}

test.describe('UJ-01 Google and Microsoft', () => {
  test('Reto connects his Google account on the invitation and signs in with it the next day @UJ-01.S2', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const reto = guardian('Reto Wyss');
    expect(reto.status).toBe('INVITED');

    // While the school has the providers switched off, the login page offers neither.
    const before = await newPage();
    await before.goto('/login');
    await expect(before.getByTestId('auth.login.usePassword')).toBeVisible();
    await expect(before.getByTestId('auth.login.google')).toHaveCount(0);
    await expect(before.getByTestId('auth.login.microsoft')).toHaveCount(0);

    await useSession(page, 'karin');

    // With the providers still off, step 2 of another invitation (Carla's) offers neither.
    const carla = guardian('Carla Bianchi');
    await sendInvitation(page, carla.name, 'Eingeladen');
    const early = await newPage();
    await early.goto(inviteLinkIn(await newestInvitation(server, mail, carla.email, 1)));
    await early.getByTestId('auth.invite.accept').click();
    await expect(early.getByTestId('auth.invite.method.LINK')).toBeVisible();
    await expect(early.getByTestId('auth.invite.method.GOOGLE')).toHaveCount(0);
    await expect(early.getByTestId('auth.invite.method.MICROSOFT')).toHaveCount(0);

    // The school switches them on and invites Reto.
    await switchProvidersOn(page);
    await sendInvitation(page, reto.name, 'Eingeladen');
    const link = inviteLinkIn(await newestInvitation(server, mail, reto.email, 1));

    // Step 2 offers the sign-in link (chosen) and the Google account, then the password.
    const visitor = await newPage();
    const authorize = authorizeRequests(visitor);
    await visitor.goto(link);
    await visitor.getByTestId('auth.invite.accept').click();
    await expect(visitor.getByTestId('auth.invite.method.title')).toHaveText([
      'Anmeldelink per E-Mail',
      'Google-Konto',
      'Passwort',
    ]);
    await expect(visitor.getByTestId('auth.invite.method.LINK')).toHaveAttribute('aria-pressed', 'true');
    await visitor.getByTestId('auth.invite.method.GOOGLE').click();
    await expect(visitor.getByTestId('auth.invite.finish')).toHaveText('Mit Google verbinden');
    await shot('UJ-01.S2', 'Invite', visitor);

    // Google signs Reto in with his verified address: connected, his session open, Mael visible.
    await server.oauth.identity('GOOGLE', { sub: 'google-reto', email: reto.email, email_verified: true });
    await visitor.getByTestId('auth.invite.finish').click();
    await expect(visitor).toHaveURL('/');
    await expect(visitor.getByTestId('shell.child.name')).toHaveText(['Mael Wyss']);
    // The browser went to Google with state, nonce and the PKCE S256 challenge; the verifier never.
    expect(authorize).toHaveLength(1);
    const asked = authorize[0]!;
    expect(asked.get('code_challenge_method')).toBe('S256');
    expect(asked.get('code_challenge')).toMatch(/^[\w-]{43}$/);
    expect(asked.get('state')).toMatch(/^[\w-]{43}$/);
    expect(asked.get('nonce')).toMatch(/^[\w-]{43}$/);
    expect(asked.has('code_verifier')).toBe(false);
    // He is told by email about the new sign-in method.
    await server.quiesce();
    const notice = (await mail.to(reto.email))[0]!;
    expect(notice.subject).toBe('Neue Anmeldemethode: Google-Konto');
    const mails = (await mail.to(reto.email)).length;

    // The next day, on another device: Mit Google anmelden opens his session, no email needed.
    await server.clock.advance('24h');
    const later = await newPage();
    await later.goto('/login');
    await expect(later.getByTestId('auth.login.google')).toHaveText('Mit Google anmelden');
    await shot('UJ-01.S2', 'Login', later);
    await later.getByTestId('auth.login.google').click();
    await expect(later).toHaveURL('/');
    await expect(later.getByTestId('shell.child.name')).toHaveText(['Mael Wyss']);
    expect(await sessionCookie(later)).toBeDefined();
    await server.quiesce();
    expect(await mail.to(reto.email)).toHaveLength(mails);
  });

  test('Nora connects her school account and signs in with it; the account page lists it @UJ-01.S7', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    expect(noraOnRoster.status).toBe('INVITED');
    await useSession(page, 'karin');
    await switchProvidersOn(page);
    await sendInvitation(page, noraOnRoster.name, 'Eingeladen', 'students');
    const link = inviteLinkIn(await newestInvitation(server, mail, nora.email, 1));

    // A student gets her school account first, already chosen.
    const visitor = await newPage();
    await visitor.goto(link);
    await visitor.getByTestId('auth.invite.accept').click();
    await expect(visitor.getByTestId('auth.invite.method.title')).toHaveText([
      'Schulkonto (Microsoft)',
      'Anmeldelink per E-Mail',
      'Passwort',
    ]);
    await expect(visitor.getByTestId('auth.invite.method.MICROSOFT')).toHaveAttribute('aria-pressed', 'true');
    await expect(visitor.getByTestId('auth.invite.finish')).toHaveText('Mit Microsoft verbinden');
    await shot('UJ-01.S7', 'Invite', visitor);

    // Microsoft signs her in with the school's tenant: she lands on her start page.
    await server.oauth.identity('MICROSOFT', { sub: 'microsoft-nora', email: nora.email });
    await visitor.getByTestId('auth.invite.finish').click();
    await expect(visitor).toHaveURL('/');
    await expect(visitor.getByTestId('shell.start.title')).toContainText(nora.firstName);
    // Her account page lists the school account as a sign-in method.
    await visitor.goto('/account');
    await expect(
      visitor.getByTestId('account.signin.microsoft').getByTestId('account.signin.provider.name'),
    ).toHaveText('Schulkonto (Microsoft)');
    await expect(visitor.getByTestId('account.signin.microsoft')).toContainText('Aktiv');
    await shot('UJ-01.S7', 'Account', visitor);
    await server.quiesce();
    const mails = (await mail.to(nora.email)).length;

    // The next day: Mit Schulkonto anmelden (Microsoft) on the login page, no email needed.
    await server.clock.advance('24h');
    const later = await newPage();
    await later.goto('/login');
    await expect(later.getByTestId('auth.login.microsoft')).toHaveText('Mit Schulkonto anmelden (Microsoft)');
    await shot('UJ-01.S7', 'Login', later);
    await later.getByTestId('auth.login.microsoft').click();
    await expect(later).toHaveURL('/');
    await expect(later.getByTestId('shell.start.title')).toContainText(nora.firstName);
    await server.quiesce();
    expect(await mail.to(nora.email)).toHaveLength(mails);
  });

  test('an uninvited Google account gets one generic answer; probing the sign-in form tells nothing @UJ-01.E1', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await switchProvidersOn(page);

    const stranger = await newPage();
    await server.oauth.identity('GOOGLE', {
      sub: 'google-stranger',
      email: 'stranger@gmail.com',
      email_verified: true,
    });
    await stranger.goto('/login');
    await stranger.getByTestId('auth.login.google').click();
    await expect(stranger).toHaveURL('/login?oauth=not_invited');
    await expect(stranger.getByTestId('auth.login.oauth.problem')).toHaveText(
      'Dieses Konto ist nicht eingeladen. Melde dich bei der Schule.',
    );
    await shot('UJ-01.E1', 'Login', stranger);
    expect(await sessionCookie(stranger)).toBeUndefined();
    // No account was made for the address.
    await page.goto('/people?kind=guardians');
    await page.getByTestId('people.list.search').fill('stranger@gmail.com');
    await expect(page.getByTestId('people.list.empty')).toBeVisible();

    // The sign-in form answers alike for a known and an unknown address.
    const answers: { status: number; lead: string }[] = [];
    for (const email of [seed.people.mirjam.email, seed.unknownEmail]) {
      const probe = await newPage();
      await probe.goto('/login');
      await probe.getByTestId('auth.login.email').fill(email);
      const sent = probe.waitForResponse((r) => new URL(r.url()).pathname === '/auth/magic-link');
      await probe.getByTestId('auth.login.send').click();
      const response = await sent;
      await expect(probe).toHaveURL('/login/sent');
      const lead = (await probe.getByTestId('auth.sent.lead').textContent())!
        .replace(email, '…')
        .replace(/\s+/g, ' ')
        .trim();
      answers.push({ status: response.status(), lead });
      if (email === seed.unknownEmail) await shot('UJ-01.E1', 'LoginSent', probe);
    }
    expect(answers[0]).toEqual(answers[1]);
    expect(answers[0]!.lead).toBe('Wenn es zu … ein Konto gibt, ist ein Anmeldelink unterwegs.');
    await server.quiesce();
    expect(await mail.to(seed.unknownEmail)).toEqual([]);
  });

  test('a Microsoft account of another tenant with a linked subject gets the generic answer and no session @UJ-01.E10', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await switchProvidersOn(page);

    // Nora links her school account in the school's tenant.
    await sendInvitation(page, noraOnRoster.name, 'Eingeladen', 'students');
    const link = inviteLinkIn(await newestInvitation(server, mail, nora.email, 1));
    const visitor = await newPage();
    await visitor.goto(link);
    await visitor.getByTestId('auth.invite.accept').click();
    await server.oauth.identity('MICROSOFT', { sub: 'microsoft-nora', email: nora.email });
    await visitor.getByTestId('auth.invite.finish').click();
    await expect(visitor).toHaveURL('/');

    // The same subject and address, but from tenant tid-other: refused, no session.
    await server.oauth.identity('MICROSOFT', { sub: 'microsoft-nora', email: nora.email, tenant: 'tid-other' });
    const other = await newPage();
    await other.goto('/login');
    await other.getByTestId('auth.login.microsoft').click();
    await expect(other).toHaveURL('/login?oauth=not_invited');
    await expect(other.getByTestId('auth.login.oauth.problem')).toHaveText(
      'Dieses Konto ist nicht eingeladen. Melde dich bei der Schule.',
    );
    await shot('UJ-01.E10', 'Login', other);
    expect(await sessionCookie(other)).toBeUndefined();

    // Only the tenant differed: the school's tenant signs her in.
    await server.oauth.identity('MICROSOFT', { sub: 'microsoft-nora', email: nora.email });
    await other.getByTestId('auth.login.microsoft').click();
    await expect(other).toHaveURL('/');
    expect(await sessionCookie(other)).toBeDefined();
  });
});
