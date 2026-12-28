import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/health';
import {
  MAEL,
  PETRA,
  SANDRA,
  VERENA,
  addRole,
  childId,
  childrenOf,
  names,
  openPhones,
  setRoles,
  setUpPlaces,
  writeFamily,
} from '../../fixtures/lists';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S124, E123, E124: the school's own roles of the contact persons, and whether a teacher finds every child or those of her sites (slice 9B.5;
// REQ-CUST-GOV-050, -051, boards ContactRoles, ContactList).

const roleNames = (page: Page) =>
  page.getByTestId('lists.role.name').evaluateAll((inputs) => inputs.map((i) => (i as HTMLInputElement).value));
const row = (page: Page, n: number) => page.getByTestId('lists.role').nth(n);
const staffEmail = (name: string) => seed.roster.staff.find((s) => s.name === name)!.email;

/** Opens the roles from the telephone list. */
async function openRoles(page: Page): Promise<void> {
  await openPhones(page);
  await page.getByTestId('lists.phones.roles').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Rollen der Bezugspersonen');
  await expect(page.getByTestId('lists.role').first()).toBeVisible();
}

test.describe('UJ-17 the roles of the contact persons', () => {
  test('the office adds, renames, moves and removes roles @UJ-17.S124 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setRoles(admin, server);
    await openRoles(page);
    expect(await roleNames(page)).toEqual(['Mutter', 'Vater', 'Partner:in', 'Grosseltern', 'Beistand']);
    await expect(page.getByTestId('lists.role.people')).toHaveText([
      '1 Person',
      '1 Person',
      '0 Personen',
      '0 Personen',
      '0 Personen',
    ]);
    await expect(page.getByTestId('lists.children.form')).toHaveCount(0);

    await page.getByTestId('lists.roles.add').click();
    await row(page, 5).getByTestId('lists.role.name').fill('Grossmutter');
    await page.getByRole('button', { name: 'Grossmutter nach oben' }).click();
    await page.getByRole('button', { name: 'Grossmutter nach oben' }).click();
    await row(page, 5).getByTestId('lists.role.name').fill('Beistandsperson');
    await page.getByRole('button', { name: 'Partner:in entfernen' }).click();
    await page.getByTestId('lists.roles.save').click();
    await expect(page.getByTestId('lists.roles.saved')).toHaveText('Gespeichert');
    const now = ['Mutter', 'Vater', 'Grossmutter', 'Grosseltern', 'Beistandsperson'];
    expect(await roleNames(page)).toEqual(now);
    await shot('UJ-17.S124', 'ContactRoles');

    // In this order wherever a role is chosen.
    const mael = await withRpc(admin, server, (rpc) => childId(rpc, MAEL.name));
    await page.goto(`/people/${mael}`);
    const select = page.getByTestId('people.person').filter({ hasText: SANDRA }).getByTestId('people.persons.role');
    await expect(select.locator('option')).toHaveText(['keine Rolle', ...now]);
    await admin.goto('/audit');
    const trail = admin.getByTestId('audit.row').filter({ hasText: seed.people.andrea.name });
    await expect(trail).toHaveCount(3);
    for (const text of ['Partner:in entfernt', 'Grossmutter hinzugefügt', 'Beistand → Beistandsperson'])
      await expect(trail.filter({ hasText: text })).toHaveCount(1);
    // The school admin has the setting who sees which children, from two sites on.
    await openRoles(admin);
    await expect(admin.getByTestId('lists.children.form')).toHaveCount(0);
    await setUpPlaces(admin, server);
    await admin.reload();
    await expect(admin.getByTestId('lists.children.all')).toBeChecked();
  });

  test('a school that shows a teacher only the children of her sites @UJ-17.E123', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    await openRoles(page);
    await page.getByTestId('lists.children.own').check();
    await page.getByTestId('lists.children.save').click();
    await expect(page.getByTestId('lists.children.saved')).toHaveText('Gespeichert');
    await shot('UJ-17.E123', 'ContactRoles');

    for (const [email, place] of [
      [simonEmail(), 'Lernwil'],
      [staffEmail('Miriam Hofer'), 'Spielhausen'],
    ] as const) {
      const teacher = await newPage();
      await signIn(teacher, server, mail, email);
      await openPhones(teacher);
      const level = teacher.getByTestId('lists.filter.level');
      await level.selectOption({ label: 'Alle Stufen' });
      await expect(names(teacher), place).toHaveText(childrenOf(place, ''));
      await expect(teacher.getByTestId('lists.filter.site')).toHaveCount(0);
      await expect(teacher.getByTestId('lists.phones.ownSites')).toHaveText(
        'Deine Schule zeigt dir die Kinder deiner Standorte.',
      );
    }

    // Ruth Ammann without her coachees.
    const master = MasterDataServiceDefinition;
    await withRpc(page, server, async (rpc) => {
      const coaching = await firstValueFrom(rpc.transport.request(master, master.methods.getCoaching, { siteId: '' }));
      const ids = seed.roster.students.filter((s) => s.coach === 'Ruth Ammann').map((s) => s.name);
      const students = await Promise.all(ids.map((name) => childId(rpc, name)));
      await firstValueFrom(
        rpc.transport.request(master, master.methods.moveCoachees, {
          idempotencyKey: crypto.randomUUID(),
          studentIds: students,
          coachUserId: coaching.coaches.find((c) => c.name === 'Simon Hunziker')!.userId,
          message: '',
          undoable: false,
        }),
      );
    });
    const ruth = await newPage();
    await signIn(ruth, server, mail, staffEmail('Ruth Ammann'));
    await openPhones(ruth);
    await expect(ruth.getByTestId('lists.phones.none')).toContainText(
      'Du hast keine Klasse und keine Coachees. Deine Schule zeigt dir nur die Kinder deiner Standorte; das Sekretariat hilft weiter.',
    );
    await shot('UJ-17.E123', 'ContactList', ruth);
    await openPhones(page);
    await expect(page.getByTestId('lists.phones.count')).toHaveText('55 Kinder');
    await page.goto('/audit');
    await expect(
      page.getByTestId('audit.row').filter({ hasText: 'Lehrpersonen sehen nur die Kinder ihrer Standorte' }),
    ).toHaveCount(1);
  });

  test('a role in use, a wrong name, and somebody else who saved meanwhile @UJ-17.E124', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [admin, sandra, petra] = [await newPage(), await newPage(), await newPage()];
    await useSession(admin, 'karin');
    await writeFamily(admin, sandra, server, mail);
    await useSession(page, 'andrea');
    await openRoles(page);
    const failed = page.getByTestId('lists.roles.failed');
    await page.getByRole('button', { name: 'Vater entfernen' }).click();
    await page.getByTestId('lists.roles.save').click();
    await expect(failed).toContainText('1 Person hat die Rolle «Vater». Gib ihr zuerst eine andere.');
    const all = ['Mutter', 'Vater', 'Partner:in', 'Grosseltern', 'Beistand', 'Grossmutter'];
    expect(await roleNames(page)).toEqual(all);
    const holder = page.getByTestId('lists.roles.holder');
    await expect(holder).toHaveText(['Reto Wyss, bei Mael Wyss']);

    // The role of an emergency contact is the parents': the office takes it away, and they hear of it. Whoever has the list open sees it at once.
    await signIn(petra, server, mail, PETRA.email);
    await openPhones(petra);
    await petra.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
    const onList = petra.getByTestId('lists.person').filter({ hasText: VERENA }).getByTestId('lists.person.role');
    await expect(onList).toHaveText('Grossmutter');
    await page.getByRole('button', { name: 'Grossmutter entfernen' }).click();
    await page.getByTestId('lists.roles.save').click();
    await expect(holder).toHaveText([`${VERENA}, bei Mael Wyss`]);
    await holder.click();
    const verena = page.getByTestId('people.person').filter({ hasText: VERENA });
    await verena.getByTestId('people.persons.clear').click();
    await expect(verena.getByTestId('people.persons.words')).toHaveText('keine Rolle');
    await expect(onList).toHaveText('');
    await sandra.goto('/notifications');
    await expect(sandra.getByTestId('notifications.entry').first()).toContainText(
      'Bei einem Notfallkontakt von Mael steht keine Rolle mehr: Das Sekretariat hat «Grossmutter» entfernt. Bitte wähle eine andere.',
    );
    await openRoles(page);
    await page.getByRole('button', { name: 'Grossmutter entfernen' }).click();
    await page.getByTestId('lists.roles.save').click();
    await expect(page.getByTestId('lists.roles.saved')).toHaveText('Gespeichert');
    expect(await roleNames(page)).toEqual(all.slice(0, 5));

    await row(page, 4).getByTestId('lists.role.name').fill('');
    await row(page, 3).getByTestId('lists.role.name').fill('Mutter');
    await page.getByTestId('lists.roles.save').click();
    await expect(row(page, 4).getByTestId('lists.role.error')).toHaveText('Der Name fehlt.');
    await expect(row(page, 3).getByTestId('lists.role.error')).toHaveText('Diese Rolle steht schon in der Liste.');
    await shot('UJ-17.E124', 'ContactRoles');

    await withRpc(admin, server, (rpc) => addRole(rpc, 'Gotte'));
    await row(page, 4).getByTestId('lists.role.name').fill('Beiständin');
    await row(page, 3).getByTestId('lists.role.name').fill('Grossvater');
    for (let i = 0; i < 2; i++) {
      await page.getByTestId('lists.roles.save').click();
      await expect(failed).toContainText('Inzwischen hat jemand anderes hier gespeichert');
    }
    expect(await roleNames(page)).toEqual(['Mutter', 'Vater', 'Partner:in', 'Grossvater', 'Beiständin']);
    await page.getByTestId('lists.roles.failed.reload').click();
    await expect(page.getByTestId('lists.role')).toHaveCount(6);
    expect(await roleNames(page)).toEqual(['Mutter', 'Vater', 'Partner:in', 'Grosseltern', 'Beistand', 'Gotte']);
  });
});
