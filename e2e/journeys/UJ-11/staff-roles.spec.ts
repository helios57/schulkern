import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/health';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { openEntry } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-11.S60, S61, E60, E62: the names of the roles, several roles from and until a day, what the secretary cannot give, and two people at one form
// (slice 9B.9; REQ-CUST-GOV-066; boards SettingsSchool, PersonDetail). The days and their limits, the job and the doors: Go tests of core/people and
// core/staff (UJ-11.E61).

const { karin, andrea, claudia } = seed.people;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const roles = (page: Page, id: string) => page.getByTestId(`people.roles.${id}`);
const held = (page: Page) => page.getByTestId('people.person.role.name');

async function openStaff(page: Page, name: string): Promise<void> {
  await page.goto('/people?kind=staff');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** The views in the account menu; it closes the menu again. */
async function views(page: Page): Promise<string[]> {
  await page.getByTestId('shell.account.open').click();
  await expect(page.getByTestId('shell.account.signout')).toBeVisible();
  const names = await page.locator('[data-e2e^="shell.account.role-"]').allTextContents();
  await page.keyboard.press('Escape');
  return names.map((n) => n.trim());
}

/** She is signed in on the eve of a day; at midnight her roles change, so her page shows the login page, and she signs in again. */
async function midnight(page: Page, server: Server, mail: Mail, day: string): Promise<void> {
  await server.clock.set(new Date(new Date(day).getTime() - 5 * 60 * 1000));
  await server.quiesce();
  await signIn(page, server, mail, petra.email);
  await expect(page.getByTestId('shell.account.open')).toBeVisible();
  await server.clock.set(day);
  await server.quiesce();
  await expect(page).toHaveURL('/login');
  await expect(page.getByTestId('auth.login.email')).toBeVisible();
  await signIn(page, server, mail, petra.email);
}

test.describe('UJ-11 the roles of the staff', () => {
  test("the school's own name of a role stands wherever the role is named, in every language @UJ-11.S60 @phone", async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const care = await newPage();
    await signIn(care, server, mail, claudia.email);
    await care.goto('/account/appearance');
    await care.getByTestId('account.appearance.lang.fr-CH').click();
    await expect(care.locator('html')).toHaveAttribute('lang', 'fr-CH');

    await useSession(page, 'karin');
    await openEntry(page, 'settings');
    const card = page.getByTestId('settings.roles');
    await expect(card.getByRole('listitem')).toHaveCount(8);
    await card.getByTestId('settings.roles.edit').click();
    await card.getByTestId('settings.roles.name.CARE_STAFF').fill('Lehrperson');
    await card.getByTestId('settings.roles.save').click();
    await expect(card.getByTestId('settings.roles.refused')).toHaveText('So heisst schon eine andere Rolle.');
    await card.getByTestId('settings.roles.name.CARE_STAFF').fill('Ein Name für eine Rolle, der viel zu lang ist');
    await card.getByTestId('settings.roles.save').click();
    await expect(card.getByTestId('settings.roles.refused')).toHaveText('Höchstens 40 Zeichen.');
    await card.getByTestId('settings.roles.name.CARE_STAFF').fill('Hort-Team');
    await shot('UJ-11.S60', 'SettingsSchool');
    await card.getByTestId('settings.roles.save').click();
    await expect(card.getByTestId('settings.roles.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.roles.row.CARE_STAFF')).toContainText('Hort-Team');
    await expect(card.getByTestId('settings.roles.row.CARE_STAFF')).toContainText('üblich: Betreuung');

    // Live, in French too; nobody is told.
    await care.getByTestId('shell.account.open').click();
    await expect(care.getByTestId('shell.account.role')).toHaveText('Hort-Team');
    await care.keyboard.press('Escape');
    expect(await noticeList(care)).toEqual([]);

    await openStaff(page, claudia.name);
    await expect(held(page)).toHaveText(['Hort-Team']);
    await shot('UJ-11.S60', 'PersonDetail');
    await openEntry(page, 'overview');
    await expect(page.getByTestId('people.dashboard.audit.what')).toHaveText([
      'Namen der Rollen: keine → Betreuung: Hort-Team',
    ]);

    // An empty field brings the built-in name back.
    await openEntry(page, 'settings');
    await card.getByTestId('settings.roles.edit').click();
    await card.getByTestId('settings.roles.name.CARE_STAFF').fill('');
    await card.getByTestId('settings.roles.save').click();
    await expect(card.getByTestId('settings.roles.row.CARE_STAFF')).toHaveText('Betreuung');
  });

  test('a second role from a day until another, given by the secretary @UJ-11.S61 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const office = await newPage();
    await signIn(page, server, mail, petra.email);
    await useSession(office, 'andrea');
    await openStaff(office, petra.name);
    await office.getByTestId('people.person.roles.edit').click();
    await roles(office, `role-${Role.ROLE_CARE_STAFF}`).check();
    await roles(office, `from-${Role.ROLE_CARE_STAFF}`).fill('01.02.2027');
    await roles(office, `until-${Role.ROLE_CARE_STAFF}`).fill('31.03.2027');
    await expect(office.getByRole('group', { name: 'Tage der Rolle Betreuung' }).getByRole('textbox')).toHaveCount(2);
    // With a last day for every role the form says what it means.
    await expect(roles(office, 'ends')).toHaveCount(0);
    await roles(office, `until-${Role.ROLE_TEACHER}`).fill('28.02.2027');
    await expect(roles(office, 'ends')).toHaveText(
      'Jede Rolle hat einen letzten Tag. Danach endet der Zugang: Die Person wird abgemeldet und das Konto gesperrt.',
    );
    await roles(office, `until-${Role.ROLE_TEACHER}`).fill('');
    await expect(roles(office, 'ends')).toHaveCount(0);
    await shot('UJ-11.S61', 'PersonDetail', office);
    await roles(office, 'save').click();
    await expect(held(office)).toHaveText(['Lehrperson', 'Betreuung']);
    await expect(office.getByTestId('people.person.role.days')).toHaveText(['ab 01.02.2027 bis 31.03.2027']);
    await expect(office.getByTestId('people.person.role.state')).toHaveText(['Zugewiesen', 'Beginnt später']);

    // Nothing changes for her today, and she is told.
    await server.quiesce();
    const planned = 'Deine Rollen: Lehrperson → Lehrperson, Betreuung (ab 01.02.2027 bis 31.03.2027)';
    expect(await noticeList(page)).toEqual([planned]);
    await expect(page.getByTestId('notifications.entry.by')).toHaveText(`${andrea.name} (Sekretariat)`);
    await shot('UJ-11.S61', 'Notifications');
    expect(await views(page)).toEqual([]);
    const [first] = await mail.to(petra.email);
    expect(first!.subject).toBe('Rollen geändert');
    expect(first!.text).toContain('Betreuung (ab 01.02.2027 bis 31.03.2027)');
    expect(first!.text).toContain('Heute ändert sich für dich nichts.');

    // The first day: her open page shows the login page at midnight; signed in again she has both views.
    await midnight(page, server, mail, '2027-02-01T00:00:00+01:00');
    expect(await views(page)).toEqual(['Lehrperson', 'Betreuung']);

    // The day after the last one she is a teacher alone again.
    await midnight(page, server, mail, '2027-04-01T00:00:00+02:00');
    expect(await views(page)).toEqual([]);
    expect(await noticeList(page)).toEqual([
      'Deine Rollen: Lehrperson, Betreuung (bis 31.03.2027) → Lehrperson',
      'Deine Rollen: Lehrperson, Betreuung (ab 01.02.2027 bis 31.03.2027) → Lehrperson, Betreuung (bis 31.03.2027)',
      planned,
    ]);
  });

  test('what only the school leadership gives, and who changes nothing @UJ-11.E60', async ({ page, server, shot }) => {
    await useSession(page, 'andrea');
    await openStaff(page, petra.name);
    await page.getByTestId('people.person.roles.edit').click();
    const locked = [Role.ROLE_SCHOOL_ADMIN, Role.ROLE_FINANCE_ADMIN, Role.ROLE_DPO_AUDITOR];
    for (const role of locked) {
      await expect(roles(page, `role-${role}`)).toBeDisabled();
      await expect(roles(page, `adminOnly-${role}`)).toHaveText('Vergibt nur, wer diese Rolle hat: Schulleitung.');
    }
    await expect(roles(page, `role-${Role.ROLE_CARE_STAFF}`)).toBeEnabled();
    await shot('UJ-11.E60', 'PersonDetail');
    const petraId = page.url().split('/').at(-1)!;

    // On the page of the school admin her role stays as it is, and another one is saved beside it.
    await openStaff(page, karin.name);
    await page.getByTestId('people.person.roles.edit').click();
    await expect(roles(page, `role-${Role.ROLE_SCHOOL_ADMIN}`)).toBeChecked();
    await expect(roles(page, `role-${Role.ROLE_SCHOOL_ADMIN}`)).toBeDisabled();
    await roles(page, 'cancel').click();

    // Nobody changes her own roles.
    await openStaff(page, andrea.name);
    await expect(held(page)).toHaveText(['Sekretariat']);
    await expect(page.getByTestId('people.person.roles.edit')).toHaveCount(0);

    // Past the page the server says the same.
    await withRpc(page, server, async (rpc) => {
      const refusal = await firstValueFrom(
        rpc.transport.request(master, master.methods.setRoles, {
          idempotencyKey: crypto.randomUUID(),
          id: petraId,
          roles: [Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN],
          terms: [],
          seen: 'TEACHER',
        }),
      ).then(
        () => 'answered',
        (e: { code: GrpcStatus; message: string }) => `${GrpcStatus[e.code]} ${e.message}`,
      );
      expect(refusal).toBe('PERMISSION_DENIED admin_role');
    });
    await openStaff(page, petra.name);
    await expect(held(page)).toHaveText(['Lehrperson']);
  });

  test('two people change the roles of one person @UJ-11.E62', async ({ page, newPage, shot }) => {
    const office = await newPage();
    await useSession(page, 'karin');
    await useSession(office, 'andrea');
    for (const p of [page, office]) {
      await openStaff(p, petra.name);
      await p.getByTestId('people.person.roles.edit').click();
    }
    await roles(office, `role-${Role.ROLE_CARE_STAFF}`).check();
    await roles(office, 'save').click();
    await expect(held(office)).toHaveText(['Lehrperson', 'Betreuung']);

    await roles(page, `role-${Role.ROLE_SECRETARY}`).check();
    await roles(page, 'save').click();
    await expect(roles(page, 'stale')).toContainText('Jemand anderes hat die Rollen inzwischen geändert.');
    await expect(roles(page, `role-${Role.ROLE_SECRETARY}`)).toBeChecked();
    await expect(roles(page, 'save')).toBeDisabled();
    await shot('UJ-11.E62', 'PersonDetail');
    await roles(page, 'loadNew').click();
    await expect(roles(page, `role-${Role.ROLE_CARE_STAFF}`)).toBeChecked();
    await expect(roles(page, `role-${Role.ROLE_SECRETARY}`)).not.toBeChecked();
    await roles(page, `role-${Role.ROLE_SECRETARY}`).check();
    await roles(page, 'save').click();
    await expect(held(page)).toHaveText(['Lehrperson', 'Sekretariat', 'Betreuung']);
  });
});
