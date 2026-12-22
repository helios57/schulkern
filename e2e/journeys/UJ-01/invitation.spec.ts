import type { Response } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { inviteLinkIn, newestInvitation, sendInvitation } from '../../fixtures/invite';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-01: the invitation (slice 1A.6). The office sends it from the people list with the session the
// setup project stored (useSession); the invited person signs in inside the test, by accepting the
// link from Mailpit in a browser context of her own. Seed: Hélène Favre is the roster's one guardian
// not yet invited (French), Carla Bianchi and Roger Flury are invited.

const roster = seed.roster;
const guardian = (name: string) => roster.guardians.find((g) => g.name === name)!;
const student = (name: string) => roster.students.find((s) => s.name === name)!;

/** The two session cookies a response sets, by name, with their Max-Age. */
function cookieLifetimes(response: Response): Promise<Record<string, number>> {
  return response
    .headersArray()
    .then((headers) =>
      Object.fromEntries(
        headers
          .filter((h) => h.name.toLowerCase() === 'set-cookie')
          .map((h) => [h.value.split('=')[0]!, Number(/Max-Age=(\d+)/.exec(h.value)?.[1])]),
      ),
    );
}

test.describe('UJ-01 invitation', () => {
  test('an invitation is sent, survives a mail scanner and is accepted while the office watches @UJ-01.S1', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const helene = guardian('Hélène Favre');
    const chloe = student(helene.children);
    expect(helene.status).toBe('NOT_INVITED');

    // The school admin selects Hélène (Noch nicht eingeladen) and sends the invitation.
    await useSession(page, 'karin');
    await page.goto('/people?kind=guardians');
    await page.getByTestId('people.list.search').fill(helene.name);
    // A locator that matches several rows fails at once (strict mode) instead of waiting: wait for the filtered list first.
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await expect(page.getByTestId('people.list.row').getByTestId('people.list.status.chip')).toHaveText(
      'Noch nicht eingeladen',
    );
    await page.getByTestId('people.list.row').getByTestId('people.list.select').check();
    await expect(page.getByTestId('people.list.selection.hint')).toHaveText('1 Einladung geht als neue Welle raus.');
    await shot('UJ-01.S1', 'People');
    await page.getByTestId('people.list.invite').click();
    await expect(page.getByTestId('people.list.sent')).toHaveText('1 Einladung gesendet');
    await expect(page.getByTestId('people.list.row').getByTestId('people.list.status.chip')).toHaveText('Eingeladen');

    // One email in Mailpit, in her language (French, as the school has it for her).
    const message = await newestInvitation(server, mail, helene.email, 1);
    expect(message.subject).toBe(`Invitation à ${seed.school.name}`);
    const link = inviteLinkIn(message);

    // A mail scanner fetches the link: HEAD and GET render the page only, set no cookie.
    const visitor = await newPage();
    for (const method of ['HEAD', 'GET'] as const) {
      const answer = await visitor.request.fetch(link, { method });
      expect(answer.status(), method).toBe(200);
      expect(answer.headers()['content-type'], method).toContain('text/html');
      expect(
        answer.headersArray().filter((h) => h.name.toLowerCase() === 'set-cookie'),
        method,
      ).toEqual([]);
    }
    expect(await visitor.context().cookies()).toEqual([]);

    // The school admin has Übersicht open: the invitation is still open.
    await page.getByTestId('shell.nav.overview').click();
    const open = page.getByTestId('people.dashboard.invitations.title');
    await expect(open).toHaveText(`${roster.invitationsOpen + 1} Einladungen noch nicht angenommen`);

    // Hélène opens the link: her invitation, in French.
    let tickets = 0;
    visitor.context().on('request', (request) => {
      if (new URL(request.url()).pathname === '/auth/ws-ticket') tickets++;
    });
    await visitor.goto(link);
    await expect(visitor.getByTestId('auth.invite.title')).toHaveText('Bienvenue, Hélène');
    await expect(visitor.getByTestId('auth.invite.children')).toHaveText(`${chloe.name} (5e classe)`);
    await expect(visitor.getByTestId('auth.invite.email')).toHaveText(helene.email);
    await shot('UJ-01.S1', 'Invite', visitor);
    expect(await visitor.context().cookies()).toEqual([]);

    // The click (POST, same origin) accepts it and opens her session: 15 minutes and 7 days.
    const accepted = visitor.waitForResponse((r) => new URL(r.url()).pathname === '/auth/invite/accept');
    await visitor.getByTestId('auth.invite.accept').click();
    const answer = await accepted;
    expect(answer.status()).toBe(200);
    expect(await cookieLifetimes(answer)).toEqual({ '__Host-session': 15 * 60, '__Host-refresh': 7 * 24 * 60 * 60 });
    await expect(visitor.getByTestId('auth.invite.accepted')).toHaveText('Invitation acceptée');
    await visitor.getByTestId('auth.invite.finish').click();

    // Her start page connects with one ticket and lists her child.
    await expect(visitor).toHaveURL('/');
    await expect(visitor.getByTestId('shell.child.name')).toHaveText([chloe.name]);
    await expect(visitor.getByTestId('shell.connection.lost')).toHaveCount(0);
    // One 30 s ticket was fetched and consumed by the one socket.
    expect(tickets).toBe(1);

    // Live on the school admin's dashboard: one open invitation less.
    await expect(open).toHaveText(`${roster.invitationsOpen} Einladungen noch nicht angenommen`);
    await shot('UJ-01.S1', 'Dashboard');
    // Her status reads Aktiv.
    await page.goto('/people?kind=guardians');
    await page.getByTestId('people.list.search').fill(helene.name);
    // A locator that matches several rows fails at once (strict mode) instead of waiting: wait for the filtered list first.
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await expect(page.getByTestId('people.list.row').getByTestId('people.list.status.chip')).toHaveText('Aktiv');
  });

  // Beside UJ-01.S1: the mother stops at the password, somebody else signs in in another tab, and she saves. Her password never goes to his
  // account, and the page says what happened.
  test('a password typed after somebody else signed in beside it goes nowhere', async ({
    page,
    newTab,
    newPage,
    server,
    mail,
  }) => {
    const helene = guardian('Hélène Favre');
    const { mirjam, karin } = seed.people;
    const phrase = 'Quatorze-lettres-2027';
    const office = await newPage();
    await useSession(office, 'karin');
    await sendInvitation(office, helene.name, 'Noch nicht eingeladen');
    await page.goto(inviteLinkIn(await newestInvitation(server, mail, helene.email, 1)));
    await page.getByTestId('auth.invite.accept').click();
    await page.getByTestId('auth.invite.method.PASSWORD').click();
    await page.getByTestId('auth.invite.finish').click();
    await page.getByTestId('auth.invite.password.input').fill(phrase);

    const beside = await newTab();
    await beside.goto(await signInByLink(beside, server, mail, mirjam.email));
    await expect(beside.getByTestId('shell.app')).toBeVisible();

    await page.getByTestId('auth.invite.password.save').click();
    await expect(page.getByTestId('shell.otherAccount')).toContainText(
      `In diesem Browser ist jetzt ${mirjam.name} angemeldet. Was auf der Seite davor noch nicht gespeichert war, wurde verworfen.`,
    );
    await page.getByTestId('shell.otherAccount.close').click();
    await expect(page.getByTestId('shell.otherAccount')).toHaveCount(0);
    // Neither account has the password, and nobody got the mail about a new one.
    for (const email of [mirjam.email, helene.email]) {
      const answer = await office.request.post('/auth/password/sign-in', { data: { email, password: phrase } });
      expect(answer.status(), email).toBe(401);
    }
    await expect(office.getByTestId('shell.account.name')).toHaveText(karin.name);
  });

  test('the invitation shows who invites whom and opens the start page in the chosen language @UJ-01.S5 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const carla = guardian('Carla Bianchi');
    const luca = student(carla.children);
    expect(carla.status).toBe('INVITED');

    // The school admin sends Carla her invitation.
    await useSession(page, 'karin');
    await sendInvitation(page, carla.name, 'Eingeladen');
    const link = inviteLinkIn(await newestInvitation(server, mail, carla.email, 1));

    // Step 1: who invited her, her role, her child, her account and until when it is valid.
    const visitor = await newPage();
    await visitor.goto(link);
    await expect(visitor.getByTestId('auth.invite.title')).toHaveText('Willkommen, Carla');
    await expect(visitor.getByTestId('auth.invite.by')).toHaveText(`${seed.people.karin.name}, Schulleitung`);
    await expect(visitor.getByTestId('auth.invite.role')).toHaveText('Elternteil');
    await expect(visitor.getByTestId('auth.invite.children')).toHaveText(`${luca.name} (OS 8)`);
    await expect(visitor.getByTestId('auth.invite.email')).toHaveText(carla.email);
    // Sent Monday 11 January 2027: valid for 7 days.
    await expect(visitor.getByTestId('auth.invite.until')).toHaveText('18.01.2027');
    await expect(visitor.getByTestId('auth.invite.lang.de-CH')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-01.S5', 'Invite', visitor);

    // She switches to FR: the page follows at once, without reload.
    await visitor.getByTestId('auth.invite.lang.fr-CH').click();
    await expect(visitor.getByTestId('auth.invite.title')).toHaveText('Bienvenue, Carla');
    await expect(visitor.getByTestId('auth.invite.by')).toHaveText(`${seed.people.karin.name}, Direction`);
    await expect(visitor.getByTestId('auth.invite.langHelp')).toHaveText(
      'L’application et les e-mails s’affichent en français. Tu peux changer la langue plus tard sous « Compte ».',
    );
    await expect(visitor.locator('html')).toHaveAttribute('lang', 'fr-CH');
    await visitor.getByTestId('auth.invite.accept').click();

    // Step 2: the sign-in link, already chosen, and the password (slice 1C.1); she keeps the link.
    await expect(visitor.getByTestId('auth.invite.methodTitle')).toHaveText(
      'Comment te connecteras-tu la prochaine fois ?',
    );
    await expect(visitor.getByTestId('auth.invite.method.title')).toHaveText([
      'Lien de connexion par e-mail',
      'Mot de passe',
    ]);
    await expect(visitor.getByTestId('auth.invite.method.LINK')).toHaveAttribute('aria-pressed', 'true');
    await expect(visitor.getByTestId('auth.invite.finish')).toHaveText('Terminé');
    await shot('UJ-01.S5', 'Invite', visitor);
    await visitor.getByTestId('auth.invite.finish').click();

    // Her start page in French: the child overview with Luca, his class and his coach.
    await expect(visitor).toHaveURL('/');
    await expect(visitor.getByTestId('shell.start.title')).toHaveText(`Bonjour ${carla.name}`);
    const child = visitor.getByTestId('shell.child');
    await expect(child.getByTestId('shell.child.name')).toHaveText(luca.name);
    await expect(child).toContainText(luca.class);
    await expect(child).toContainText(luca.coach);
    await shot('UJ-01.S5', 'Home', visitor);

    // The next email to her is French.
    expect((await visitor.request.post('/auth/magic-link', { data: { email: carla.email } })).status()).toBe(200);
    const next = await newestInvitation(server, mail, carla.email, 2);
    expect(next.subject).toBe(`Ton lien de connexion pour ${seed.school.shortName}`);
  });

  test.describe('an auth journey of the office', () => {
    // The school admin must sign in again after 8 days on the test clock, with her second factor:
    // the server clones the fixture template, where she sets it up inside the test.
    test.use({ sessions: false });

    test('an expired or used invitation shows one generic page; a resent link works once @UJ-01.E8', async ({
      page,
      newPage,
      server,
      mail,
      shot,
    }) => {
      const roger = guardian('Roger Flury');
      expect(roger.status).toBe('INVITED');
      const karin = seed.people.karin;

      await signIn(page, server, mail, karin.email);
      await sendInvitation(page, roger.name, 'Eingeladen');
      const first = inviteLinkIn(await newestInvitation(server, mail, roger.email, 1));

      // 8 days after sending: the generic page, no account data.
      await server.clock.advance('192h');
      await server.quiesce();
      const visitor = await newPage();
      await visitor.goto(first);
      await expect(visitor.getByTestId('auth.invite.expired.title')).toHaveText('Diese Einladung gilt nicht mehr.');
      await expect(visitor.getByTestId('auth.invite.expired.text')).toHaveText('Melde dich bei der Schule.');
      await expect(visitor.getByTestId('shell.main')).not.toContainText(roger.name.split(' ')[0]!);
      await expect(visitor.getByTestId('shell.main')).not.toContainText(roger.email);
      await shot('UJ-01.E8', 'Invite', visitor);

      // The school admin sends it again (her session ended after 7 days: she signs in anew).
      await signIn(page, server, mail, karin.email);
      await sendInvitation(page, roger.name, 'Eingeladen');
      const second = inviteLinkIn(await newestInvitation(server, mail, roger.email, 2));
      expect(second).not.toBe(first);

      // The old link stays invalid; the new one, opened in the same tab, works once.
      const late = await newPage();
      await late.goto(first);
      await expect(late.getByTestId('auth.invite.expired.title')).toHaveText('Diese Einladung gilt nicht mehr.');
      await visitor.goto(second);
      await expect(visitor.getByTestId('auth.invite.title')).toHaveText('Willkommen, Roger');
      await visitor.getByTestId('auth.invite.accept').click();
      await expect(visitor.getByTestId('auth.invite.accepted')).toHaveText('Einladung angenommen');

      // Opened again after the acceptance: the same generic page.
      const again = await newPage();
      await again.goto(second);
      await expect(again.getByTestId('auth.invite.expired.title')).toHaveText('Diese Einladung gilt nicht mehr.');
      await expect(again.getByTestId('shell.main')).not.toContainText(roger.email);
      expect(await again.context().cookies()).toEqual([]);
    });
  });
});
