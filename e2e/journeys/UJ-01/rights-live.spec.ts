import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { totpCode, totpStep } from '../../fixtures/totp';
import { seed } from '../../fixtures/seed';

// UJ-01: rights take effect live (slice 1A.3). A lock or a role change ends every open session of
// the person at once: the server deletes the sessions with their WebSocket tickets and closes the
// sockets with 1008, and every tab, the leader and its followers, goes to auth_failed and the login
// page without trying to reconnect. The notice of S11 in the notification list arrives with the
// list itself (slices 1A.8, 1A.9); here the email carries it.

const karin = seed.people.karin;
const lukas = seed.people.lukas;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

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

/** The newest entries of the dashboard's audit trail. */
async function auditTrail(page: Page) {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  return page.getByTestId('people.dashboard.audit.what');
}

/** Counts the ticket requests of a browser context: every connection attempt asks for one. */
function ticketRequests(page: Page): { count: () => number } {
  let n = 0;
  page.context().on('request', (request) => {
    if (new URL(request.url()).pathname === '/auth/ws-ticket') n++;
  });
  return { count: () => n };
}

test.describe('UJ-01 rights take effect live', () => {
  test('a locked account is signed out in all three tabs (1008) @UJ-01.S4', async ({
    page,
    newTab,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // Lukas has three tabs open: one holds the socket, the other two follow over the channel.
    await useSession(page, 'lukas');
    const tabs = [page, await newTab(), await newTab()];
    for (const tab of tabs.slice(1)) await tab.goto('/');
    for (const tab of tabs) await expect(tab.getByTestId('shell.account.open')).toBeVisible();
    const tickets = ticketRequests(page);

    const admin = await newPage();
    await useSession(admin, 'karin');
    await openStaff(admin, lukas.name);
    await expect(admin.getByTestId('people.person.account.status')).toHaveText('Aktiv');
    await shot('UJ-01.S4', 'PersonDetail', admin);
    await admin.getByTestId('people.person.lock').click();
    await expect(admin.getByTestId('people.person.account.status')).toHaveText('Gesperrt');

    // Live, every tab leaves the shell for the login page; its stores are gone.
    for (const tab of tabs) {
      await expect(tab).toHaveURL('/login');
      await expect(tab.getByTestId('shell.app')).toHaveCount(0);
      await expect(tab.getByTestId('auth.login.email')).toBeVisible();
    }
    // The socket was closed with 1008: no tab asked for a ticket to reconnect.
    await server.quiesce();
    expect(tickets.count()).toBe(0);
    // His sessions are gone: the session cookie no longer gets a ticket.
    expect((await page.request.post('/auth/ws-ticket')).status()).toBe(401);
    await shot('UJ-01.S4', 'Login');

    // His status reads Gesperrt in the list; one audit row.
    await admin.getByTestId('shell.nav.people').click();
    await admin.getByTestId('people.list.group.staff').click();
    await admin.getByTestId('people.list.search').fill(lukas.name);
    await expect(admin.getByTestId('people.list.status.chip')).toHaveText(['Gesperrt']);
    await expect(await auditTrail(admin)).toHaveText([`Konto von ${lukas.name} gesperrt`]);

    // The neutral email: no reason, nobody named, whom to contact.
    const mails = await mail.to(lukas.email);
    expect(mails).toHaveLength(1);
    expect(mails[0]!.subject).toBe('Konto gesperrt');
    expect(mails[0]!.text).toContain(`Hallo ${lukas.firstName}`);
    expect(mails[0]!.text).toContain(`Fragen dazu beantwortet das Schulbüro von ${seed.school.name}.`);
    expect(mails[0]!.text).not.toContain(karin.lastName);
  });

  test('a role change ends both open tabs; after signing in again the role switcher @UJ-01.S11', async ({
    page,
    newTab,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // Petra Lang, teacher, has two tabs open.
    await signIn(page, server, mail, petra.email);
    const second = await newTab();
    await second.goto('/');
    for (const tab of [page, second]) await expect(tab.getByTestId('shell.account.open')).toBeVisible();
    const tickets = ticketRequests(page);

    // The school admin adds the role Sekretariat to her.
    const admin = await newPage();
    const factor = storedFactor(server, 'karin', karin.email);
    await useSession(admin, 'karin');
    await openStaff(admin, petra.name);
    const roles = admin.getByTestId('people.person.role');
    await expect(roles.getByTestId('people.person.role.state')).toHaveText([
      'Zugewiesen',
      'Nicht zugewiesen',
      'Nicht zugewiesen',
    ]);
    await admin.getByTestId('people.person.roles.edit').click();
    // Role 4 is ROLE_SECRETARY of schulkern.core.v1.Role.
    await admin.getByTestId('people.roles.role-4').check();
    await expect(admin.getByTestId('people.roles.effect')).toHaveText(
      'Ändern sich die Rollen, enden die offenen Sitzungen der Person, und sie wird per E-Mail informiert.',
    );
    await shot('UJ-01.S11', 'PersonDetail', admin);
    // Her second factor is 25 minutes old: the role grant asks for it again in place (step-up,
    // UJ-11.S2), and the same command commits after the code.
    await server.clock.advance('25m');
    await server.quiesce();
    await admin.getByTestId('people.roles.save').click();
    await expect(admin.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
    let now = await server.clock.now();
    if (totpStep(now) <= factor.lastStep) now = await server.clock.advance('30s');
    await admin.getByTestId('shell.stepUp.code').fill(totpCode(factor.secret, now));
    await admin.getByTestId('shell.stepUp.submit').click();
    await expect(admin.getByTestId('shell.stepUp')).toHaveCount(0);
    await expect(roles.getByTestId('people.person.role.state')).toHaveText([
      'Zugewiesen',
      'Zugewiesen',
      'Nicht zugewiesen',
    ]);

    // Live, both tabs show the login page; no tab tried to reconnect, and her tickets are gone.
    for (const tab of [page, second]) {
      await expect(tab).toHaveURL('/login');
      await expect(tab.getByTestId('shell.app')).toHaveCount(0);
    }
    await server.quiesce();
    expect(tickets.count()).toBe(0);
    expect((await page.request.post('/auth/ws-ticket')).status()).toBe(401);

    // The email in any case: before → after and who changed them.
    const mails = await mail.to(petra.email);
    expect(mails[0]!.subject).toBe('Rollen geändert');
    expect(mails[0]!.text).toContain('Rollen: Lehrperson → Lehrperson, Sekretariat');
    expect(mails[0]!.text).toContain(`Geändert von ${karin.name}.`);

    // Signed in again, she has the role switcher Lehrperson / Sekretariat.
    await signIn(page, server, mail, petra.email);
    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.view')).toBeVisible();
    // Roles 3 and 4 are ROLE_TEACHER and ROLE_SECRETARY.
    await expect(page.getByTestId('shell.account.role-3')).toHaveText('Lehrperson');
    await expect(page.getByTestId('shell.account.role-4')).toHaveText('Sekretariat');
    await shot('UJ-01.S11', 'Home');
    await page.getByTestId('shell.account.role-4').click();
    await expect(page.getByTestId('shell.account.role')).toHaveText('Sekretariat');
    await expect(page.getByTestId('shell.nav.people')).toBeVisible();

    // One audit row with before and after.
    await expect(await auditTrail(admin)).toHaveText([
      `Rollen von ${petra.name}: Lehrperson → Lehrperson, Sekretariat`,
    ]);
  });
});
