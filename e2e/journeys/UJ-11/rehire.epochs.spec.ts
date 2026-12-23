import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { StaffServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/staff';
import { expect, test } from '../../fixtures';
import { PETRA, openStaffPage, planExit } from '../../fixtures/exit';
import { factorOf, renewFactor, signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { totpCode } from '../../fixtures/totp';

// UJ-11.S49, E49: after an exit (slice 5C.3, feature epochs like the exit itself): somebody who left is hired again, and a
// handover nobody could take is completed. The last day is Friday, 2026-10-09.

const { karin, lukas } = seed.people;
const FRIDAY = { year: 2026, month: 10, day: 9 };
const END_OF_DAY = '2026-10-09T23:59:00+02:00';
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;

test.describe('UJ-11 after a staff member has left', () => {
  test('somebody who left is found by the old address and hired again on the own page @UJ-11.S49 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await renewFactor(page, server, 'karin', karin.email);
    const rpc = await rawRpc(page.request, server.url);
    try {
      await planExit(rpc, lukas.name, PETRA.name, FRIDAY);
    } finally {
      rpc.close();
    }
    await server.clock.set(END_OF_DAY);
    await server.quiesce();
    await server.clock.set('2026-10-12T09:00:00+02:00');
    await server.quiesce();

    // Adding somebody and giving a role are sensitive actions: a fresh second factor covers both.
    await renewFactor(page, server, 'karin', karin.email, 2);
    await page.goto('/people/new');
    await page.getByTestId('people.new.staff').click();
    await page.getByTestId('people.new.firstName').fill(lukas.firstName);
    await page.getByTestId('people.new.lastName').fill(lukas.lastName);
    await page.getByTestId('people.new.email').fill(lukas.email);
    await page.getByTestId('people.new.role.3').check();
    await page.getByTestId('people.new.save').click();
    await expect(page.getByTestId('people.new.status')).toContainText(
      'Diese E-Mail-Adresse gehört einer Person, die ausgetreten ist. Stelle sie auf ihrer Seite wieder ein.',
    );
    await expect(page.getByTestId('people.new.firstName')).toHaveValue(lukas.firstName);
    await shot('UJ-11.S49', 'PersonEdit');
    await page.getByTestId('people.new.left').click();
    await expect(page.getByTestId('people.person.name')).toHaveText(lukas.name);
    const his = new URL(page.url()).pathname;

    // The list: not among the staff, but under *Ausgetreten*.
    await page.goto('/people?kind=staff');
    await expect(page.getByTestId('people.list.name').filter({ hasText: PETRA.name })).toHaveCount(1);
    await expect(page.getByTestId('people.list.name').filter({ hasText: lukas.name })).toHaveCount(0);
    await page.getByTestId('people.list.status').selectOption({ label: 'Ausgetreten' });
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);
    await expect(page.getByTestId('people.list.row')).toContainText('Ausgetreten');
    await shot('UJ-11.S49', 'People');
    await page.getByTestId('people.list.name').click();
    await expect(page).toHaveURL(his);

    await page.getByTestId('people.rehire').click();
    await page.getByTestId('people.roles.role-3').check();
    await expect(page.getByTestId('people.roles.effect')).toContainText('Das Konto öffnet sich wieder');
    await shot('UJ-11.S49', 'PersonDetail');
    await page.getByTestId('people.roles.save').click();
    await expect(page.getByTestId('people.person.role.state').first()).toHaveText('Zugewiesen');
    await expect(page.getByTestId('people.rehire')).toHaveCount(0);
    await expect(page.getByTestId('people.exit.done')).toHaveCount(0);
    await server.quiesce();
    const told = (await mail.to(lukas.email))[0]!;
    expect(told.subject).toBe('Rollen geändert');
    expect(told.text).toContain('Rollen: keine → Lehrperson');
    await openStaffPage(page, lukas.name);
  });

  test('nobody could take over: the access has ended, and the to-do leads to who does @UJ-11.E49', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const miriam = staff('Miriam Hofer');
    const simon = staff('Simon Hunziker');
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await renewFactor(page, server, 'karin', karin.email);
    const people = MasterDataServiceDefinition;
    const office = await rawRpc(page.request, server.url);
    const petra = await newPage();
    let petraId: string;
    try {
      const ids = await planExit(office, lukas.name, miriam.name, FRIDAY);
      petraId = ids.id(PETRA.name);
      // Miriam stays as a school admin, so the two others may both leave on that day; then her account is locked.
      for (const id of [petraId, ids.id(miriam.name)]) {
        await firstValueFrom(
          office.transport.request(people, people.methods.setRoles, {
            idempotencyKey: crypto.randomUUID(),
            id,
            roles: [Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN],
            terms: [],
            seen: 'TEACHER',
          }),
        );
      }
      // The mail about her new role goes out before she asks for her link.
      await server.quiesce();
      await signIn(petra, server, mail, PETRA.email);
      const second = await rawRpc(petra.request, server.url);
      try {
        await planExit(second, karin.name, simon.name, FRIDAY);
      } finally {
        second.close();
      }
      await planExit(office, PETRA.name, simon.name, FRIDAY);
      await firstValueFrom(
        office.transport.request(people, people.methods.lockAccount, {
          idempotencyKey: crypto.randomUUID(),
          id: ids.id(miriam.name),
        }),
      );
    } finally {
      office.close();
    }
    await server.clock.set(END_OF_DAY);
    await server.quiesce();

    // She starts as a teacher; the to-do is the school administration's.
    await petra.reload();
    await petra.getByTestId('shell.account.open').click();
    await petra.getByTestId(`shell.account.role-${Role.ROLE_SCHOOL_ADMIN}`).click();
    await expect(petra).toHaveURL('/overview');
    await expect(petra.getByTestId('people.dashboard.handover.title')).toHaveText(`Übergabe von ${lukas.name} offen`);
    await expect(petra.getByTestId('people.dashboard.handover.hint')).toContainText(
      'Noch bei niemandem: Klassenleitung 3./4. Klasse · 10 Coachees · ',
    );
    await shot('UJ-11.E49', 'Dashboard', petra);
    await petra.getByTestId('people.dashboard.handover').click();
    await expect(petra.getByTestId('people.person.role.none')).toHaveText('Keine Rolle');
    await expect(petra.getByTestId('people.exit.openHandover.items')).toContainText('Klassenleitung 3./4. Klasse');
    await petra.getByTestId('people.exit.openHandover.save').click();
    await expect(petra.getByTestId('people.exit.openHandover').getByRole('alert')).toContainText(
      'Bitte wählen, wer übernimmt.',
    );
    await petra.getByTestId('people.exit.openHandover.successor').selectOption({ label: `${simon.name} · Lehrperson` });
    await shot('UJ-11.E49', 'PersonDetail', petra);
    await petra.getByTestId('people.exit.openHandover.save').click();
    // Her second factor is days old: the handover goes on after the code, without another click.
    await expect(petra.getByTestId('shell.stepUp.action')).toContainText('Übergabe abschliessen');
    const now = await server.clock.now();
    await petra.getByTestId('shell.stepUp.code').fill(totpCode(factorOf(server, PETRA.email)!.secret, now));
    await petra.getByTestId('shell.stepUp.submit').click();
    await expect(petra.getByTestId('people.exit.done')).toContainText('Ausgetreten am 09.10.2026.');
    await expect(petra.getByTestId('people.exit.handed')).toContainText(
      `Bei ${simon.name}: Klassenleitung 3./4. Klasse · 10 Coachees · `,
    );
    await petra.goto('/overview');
    await expect(petra.getByTestId('people.dashboard.invitations')).toBeVisible();
    await expect(petra.getByTestId('people.dashboard.handover')).toHaveCount(0);
    const list = await rawRpc(petra.request, server.url);
    try {
      const { classes } = await firstValueFrom(list.transport.request(people, people.methods.listClasses, {}));
      expect(classes.find((c) => c.name === '3./4. Klasse')!.classTeacherName).toBe(simon.name);
      const left = StaffServiceDefinition;
      const { exit } = await firstValueFrom(
        list.transport.request(left, left.methods.getStaffStanding, { userId: petraId }),
      );
      expect(exit!.lastDay, 'the only school admin stays a day longer').toEqual({ year: 2026, month: 10, day: 10 });
    } finally {
      list.close();
    }
  });
});
