import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { StaffPlanServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/staff_plan';
import { expect, test } from '../../fixtures';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { chooseSite, expectWeek, openPlan, planned, press, twoSites } from '../../fixtures/staff-plan';

// UJ-09.S80, S81, S94, E89: the staff plan (slice 7B.2, core, board StaffPlan). The day is Monday, 11 January 2027. Andrea Brunner is the
// secretary, Karin Tobler the school admin, Lukas Meier a teacher.

const LEVEL = 'Orientierungsschule';
const service = StaffPlanServiceDefinition;

test.describe('UJ-09 the staff plan', () => {
  test('Andrea enters Petra, takes her week over for Daniel, and enters another week for Petra from February on; the table follows live @UJ-09.S80 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await useSession(page, 'andrea');
    await page.goto('/people');
    await page.getByTestId('people.tab.staff').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Einsatzplan');
    await expect(page.getByTestId('staff.none')).toHaveText('Für diese Auswahl ist niemand eingetragen.');
    await karin.goto('/people/staff-plan');
    await expect(karin.getByTestId('staff.none')).toBeVisible();
    for (const p of [page, karin]) await chooseSite(p, 'Lernwil');

    await openPlan(page, 'Petra Lang');
    await expect(page.getByTestId('staff.form.from')).toHaveValue('11.01.2027');
    await page.getByTestId('staff.form.site').selectOption('Lernwil');
    await page.getByTestId('staff.form.level').selectOption(LEVEL);
    await press(page, '1 am mid, 2 am mid pm, 3 am mid, 4 am mid pm, 5 am mid');
    await expect(page.getByTestId('staff.form')).toContainText('Petra Lang wird informiert, ab wann dieser Plan gilt.');
    await shot('UJ-09.S80', 'StaffPlan');
    await page.getByTestId('staff.form.save').click();
    const petra = ['V M', 'V M N', 'V M', 'V M N', 'V M'];
    await expectWeek(page, 'Petra Lang', petra);
    await expectWeek(karin, 'Petra Lang', petra);

    // Daniel begins with a copy of her week.
    await openPlan(page, 'Daniel Ryser');
    await page.getByTestId('staff.form.copy').selectOption('Petra Lang');
    await page.getByTestId('staff.form.level').selectOption('Primarschule');
    await press(page, '5 am mid');
    await page.getByTestId('staff.form.save').click();
    const daniel = ['V M', 'V M N', 'V M', 'V M N', 'frei'];
    await expectWeek(page, 'Daniel Ryser', daniel);

    // Another week for Petra from February on: the running one stays until then, and Daniel's is his own.
    await page.getByTestId('staff.row').filter({ hasText: 'Petra Lang' }).getByTestId('staff.row.change').click();
    await page.getByTestId('staff.form.from').fill('01.02.2027');
    await press(page, '1 am mid');
    await page.getByTestId('staff.form.save').click();
    await expectWeek(page, 'Petra Lang', petra);
    await expect(
      page.getByTestId('staff.row').filter({ hasText: 'Petra Lang' }).getByTestId('staff.row.meta'),
    ).toHaveText(`${LEVEL}, ab 01.02.2027 anders`);
    await expect(page.getByTestId('staff.totals.day')).toHaveText([
      'V 2 · M 2 · N 0',
      'V 2 · M 2 · N 2',
      'V 2 · M 2 · N 0',
      'V 2 · M 2 · N 2',
      'V 1 · M 1 · N 0',
    ]);
    await expect(page.getByTestId('staff.without.row').filter({ hasText: 'Ruth Ammann' })).toHaveCount(1);
    await expect(page.getByTestId('staff.without.row').filter({ hasText: 'Petra Lang' })).toHaveCount(0);
    await shot('UJ-09.S80', 'StaffPlan');
    await page.getByTestId('staff.week').fill('03.02.2027');
    await page.getByTestId('staff.week').blur();
    await expectWeek(page, 'Petra Lang', ['frei', ...petra.slice(1)]);
    await expectWeek(page, 'Daniel Ryser', daniel);

    // The filter: nobody is at the other site.
    await page.getByTestId('lists.filter.level').selectOption('Primarschule');
    await expect(page.getByTestId('staff.row.name')).toHaveText(['Daniel Ryser']);
  });

  test('Lukas is away and moves an afternoon, Andrea shortens it and enters Ruth as his substitute @UJ-09.S81 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const [andrea, karin] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await useSession(andrea, 'andrea');
    await planned(andrea, server, [{ name: 'Lukas Meier', site: 'Lernwil', level: LEVEL }]);
    await useSession(page, 'lukas');
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.staffWeek').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Mein Einsatz');
    const days = page.getByTestId('staff.changes.day');
    await expect(days.nth(1)).toContainText(`Vormittag, Mittag, Nachmittag: Lernwil, ${LEVEL}`);

    await page.getByTestId('staff.away.new').click();
    const form = page.getByTestId('staff.away.form');
    await page.getByTestId('staff.away.first').fill('13.01.2027');
    await page.getByTestId('staff.away.last').fill('15.01.2027');
    await expect(form).toContainText('Ein Grund wird nicht erfasst. Bitte schreib ihn nirgends hin.');
    await expect(form.locator('textarea')).toHaveCount(0);
    await expect(form.getByRole('textbox')).toHaveCount(2); // the two days, nothing else to write in
    await shot('UJ-09.S81', 'StaffPlan');
    await page.getByTestId('staff.away.save').click();
    await expect(page.getByTestId('staff.absence.days')).toHaveText('13.01.2027–15.01.2027');
    for (const d of [2, 3, 4]) await expect(days.nth(d)).toContainText('weg');

    await page.getByTestId('staff.day.new').click();
    await page.getByTestId('staff.day.day').fill('12.01.2027');
    await page.getByTestId('staff.day.part').selectOption('Nachmittag');
    await page.getByTestId('staff.day.site').selectOption('Spielhausen');
    await shot('UJ-09.S81', 'StaffPlan');
    await page.getByTestId('staff.day.save').click();
    await expect(days.nth(1)).toContainText(`Vormittag, Mittag: Lernwil, ${LEVEL}`);
    await expect(days.nth(1)).toContainText('Nachmittag: Spielhausen, Ganzer Standort');
    await expect(days.nth(1)).toContainText('Dieser Tag ist anders als im Plan.');
    await shot('UJ-09.S81', 'StaffPlan');

    // The office and the school admin are told, with the days.
    for (const reader of [andrea, karin]) {
      await reader.goto('/notifications');
      await expect(reader.locator('main')).toContainText('Lukas Meier ist weg: 13.01.2027–15.01.2027.');
      await expect(reader.locator('main')).toContainText('Lukas Meier, 12.01.2027, Nachmittag: in Spielhausen.');
    }

    // Andrea shortens it to two days; he sees it live and is told.
    await andrea.goto('/people/staff-plan');
    await chooseSite(andrea, 'Lernwil');
    await expectWeek(andrea, 'Lukas Meier', ['V M', 'V M · N* Spielhausen', 'V M weg', 'V M N weg', 'V M weg']);
    await andrea.getByTestId('staff.row').getByTestId('staff.row.change').click();
    await andrea.getByTestId('staff.absence.change').click();
    await andrea.getByTestId('staff.away.last').fill('14.01.2027');
    await andrea.getByTestId('staff.away.save').click();
    await expect(page.getByTestId('staff.absence.days')).toHaveText('13.01.2027–14.01.2027');
    await expect(days.nth(4)).toContainText(`Vormittag, Mittag: Lernwil, ${LEVEL}`);

    // Ruth has no plan: she counts on Wednesday morning, on no other day.
    await andrea.getByTestId('staff.back').click();
    await openPlan(andrea, 'Ruth Ammann');
    await andrea.getByTestId('staff.day.new').click();
    await andrea.getByTestId('staff.day.day').fill('13.01.2027');
    await andrea.getByTestId('staff.day.site').selectOption('Lernwil');
    await andrea.getByTestId('staff.day.level').selectOption(LEVEL);
    await expect(andrea.getByTestId('staff.day.form')).toContainText('Sie zählt nur an diesem Tag.');
    await andrea.getByTestId('staff.day.save').click();
    await expect(andrea.getByTestId('staff.changes.day').nth(2)).toContainText(`Vormittag: Lernwil, ${LEVEL}`);
    await andrea.getByTestId('staff.back').click();
    await expectWeek(andrea, 'Ruth Ammann', ['frei', 'frei', 'V*', 'frei', 'frei']);
    await expect(andrea.getByTestId('staff.totals.day').nth(2)).toHaveText('V 1 · M 0 · N 0');
    await shot('UJ-09.S81', 'StaffPlan', andrea);
    await page.goto('/notifications');
    await expect(page.locator('main')).toContainText(
      'Du bist als weg eingetragen: 13.01.2027–14.01.2027 (vorher 13.01.2027–15.01.2027).',
    );
  });

  test('Nina Baumgartner is planned without a login until her last day, no list of people knows her, and she is prolonged @UJ-09.S94 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await useSession(page, 'andrea');
    await page.goto('/people/staff-plan');
    await chooseSite(page, 'Lernwil');
    await page.getByTestId('staff.member.new').click();
    await page.getByTestId('staff.member.firstName').fill('Nina');
    await page.getByTestId('staff.member.lastName').fill('Baumgartner');
    await page.getByTestId('staff.member.site').selectOption('Lernwil');
    await page.getByTestId('staff.member.save').click();
    await expect(page.getByTestId('staff.member.form')).toContainText('Bitte einen letzten Tag ab heute eingeben.');
    await page.getByTestId('staff.member.lastDay').fill('29.01.2027');
    await shot('UJ-09.S94', 'StaffPlan');
    await page.getByTestId('staff.member.save').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Nina Baumgartner planen');
    await press(page, '1 am mid, 2 am mid, 3 am mid, 4 am mid');
    await page.getByTestId('staff.form.save').click();
    await expectWeek(page, 'Nina Baumgartner', ['V M', 'V M', 'V M', 'V M', 'frei']);
    await expect(page.getByTestId('staff.row.meta')).toContainText('ohne Login, bis 29.01.2027');
    await expect(page.getByTestId('staff.totals.day').first()).toHaveText('V 1 · M 1 · N 0');
    await shot('UJ-09.S94', 'StaffPlan');

    // The people list does not know her.
    await page.goto('/people');
    await page.getByTestId('people.list.group.staff').click();
    await page.getByTestId('people.list.search').fill('Baum');
    await expect(page.getByTestId('people.list.row')).toHaveCount(0);
    await page.getByTestId('people.list.search').fill('Lang');
    await expect(page.getByTestId('people.list.row')).toHaveCount(1);

    // From February on she is on no list, and can be prolonged.
    await server.clock.set('2027-02-01T08:00:00+01:00');
    await server.quiesce();
    storedFactor(server, 'andrea', seed.people.andrea.email);
    await signIn(page, server, mail, seed.people.andrea.email);
    await page.goto('/people/staff-plan');
    await expect(page.getByTestId('staff.ended.row')).toContainText('Nina Baumgartner');
    await expect(page.getByTestId('staff.row')).toHaveCount(0);
    await page.getByTestId('staff.ended.prolong').click();
    await expect(page.getByTestId('staff.member.firstName')).toHaveValue('Nina');
    await page.getByTestId('staff.member.lastDay').fill('26.02.2027');
    await page.getByTestId('staff.member.save').click();
    await page.getByTestId('staff.back').click();
    await chooseSite(page, 'Lernwil');
    await expectWeek(page, 'Nina Baumgartner', ['V M', 'V M', 'V M', 'V M', 'frei']);
  });

  test('the second of two people who save the same plan loses nothing and reads that somebody was faster @UJ-09.E89', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await useSession(page, 'andrea');
    await planned(page, server, [{ name: 'Petra Lang', site: 'Lernwil', level: LEVEL }]);
    for (const p of [page, karin]) {
      await p.goto('/people/staff-plan');
      await chooseSite(p, 'Lernwil');
      await p.getByTestId('staff.row.change').click();
      await expect(p.getByTestId('staff.form.slot.5.1')).toHaveAttribute('aria-pressed', 'true');
    }
    await press(page, '5 am mid');
    await page.getByTestId('staff.form.save').click();
    await expectWeek(page, 'Petra Lang', ['V M', 'V M N', 'V M', 'V M N', 'frei']);

    await press(karin, '1 am');
    await karin.getByTestId('staff.form.save').click();
    await expect(karin.getByTestId('staff.form.note')).toContainText(
      'Jemand anderes hat diesen Plan gerade gespeichert. Deine Eingaben stehen noch da.',
    );
    await expect(karin.getByTestId('staff.form.slot.1.1')).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-09.E89', 'StaffPlan', karin);
    await karin.getByTestId('staff.form.reload').click();
    await expect(karin.getByTestId('staff.form.slot.5.1')).toHaveAttribute('aria-pressed', 'false');
    await expect(karin.getByTestId('staff.form.slot.1.1')).toHaveAttribute('aria-pressed', 'true');
    await expect(karin.getByTestId('staff.form.note')).toHaveCount(0);
    await press(karin, '1 am');
    await karin.getByTestId('staff.form.save').click();
    await expectWeek(page, 'Petra Lang', ['M', 'V M N', 'V M', 'V M N', 'frei']);

    // A teacher reads no plan of others and keeps none (raw RPC); the full table of rights is UJ-09.E80.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    try {
      await expect(
        firstValueFrom(
          rpc.transport.request(service, service.methods.listStaffPlans, { week: { year: 2027, month: 1, day: 11 } }),
        ),
      ).rejects.toMatchObject({ code: GrpcStatus.PERMISSION_DENIED });
    } finally {
      rpc.close();
    }
  });
});
