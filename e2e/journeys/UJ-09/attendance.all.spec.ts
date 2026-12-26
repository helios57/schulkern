import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import { DayPart } from '../../../frontend/src/gen/schulkern/core/v1/staff_plan';
import { AbsenceHalf } from '../../../frontend/src/gen/schulkern/absences/v1/absences';
import { changeWeek, tuesdayAt } from '../../fixtures/attendance';
import { withRpc } from '../../fixtures/catalog';
import { childId } from '../../fixtures/half-days';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { away, planned, twoSites } from '../../fixtures/staff-plan';

// UJ-09.S82: who is here now (slice 7B.3; REQ-CUST-SAFE-013, board AttendanceList). It needs the features safety, schedules and absences. The day is
// Tuesday 2027-01-12; Claudia Schmid of the care is planned at Lernwil, and touches nothing.

const TUESDAY = { year: 2027, month: 1, day: 12 };
const LEVEL = 'Orientierungsschule';

test.describe('UJ-09 who is here', () => {
  test('Claudia sees at once who is at her site now, and Laura and Petra go live with every number @UJ-09.S82 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, family] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await planned(karin, server, [
      { name: 'Claudia Schmid', site: 'Lernwil', level: '' },
      { name: 'Petra Lang', site: 'Lernwil', level: LEVEL },
    ]);
    // Emma Vogel comes on Tuesday for the afternoon alone.
    await changeWeek({ guardian: family, admin: karin }, server, mail, 'silvia.vogel@example.ch', {
      studentId: await withRpc(karin, server, (rpc) => childId(rpc, 'Emma Vogel')),
      halfDays: '1011111111',
      middays: '00000',
      from: TUESDAY,
    });
    const dario = await withRpc(karin, server, (rpc) => childId(rpc, 'Dario Zaugg'));
    await changeWeek({ guardian: family, admin: karin }, server, mail, 'simone.zaugg@example.ch', {
      studentId: dario,
      halfDays: '1111110111',
      middays: '01000',
      from: TUESDAY,
    });
    await signInByLink(family, server, mail, 'katrin.widmer@example.ch');
    await reportAbsent(family, server, { firstName: 'Julia', first: TUESDAY });

    await signIn(page, server, mail, seed.people.claudia.email);
    await server.clock.set(tuesdayAt('14:00'));
    await signIn(page, server, mail, seed.people.claudia.email);
    await page.getByTestId('shell.nav.daily').click();
    await expect(page).toHaveURL('/attendance');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Lernwil, Dienstag, 12.01.2027, Nachmittag');
    await expect(page.getByTestId('attendance.part')).toHaveValue('0');
    const persons = page.getByTestId('attendance.person');
    await expect(persons.filter({ hasText: 'Laura D.' })).toHaveCount(1);
    for (const gone of ['Julia W.', 'Dario Z.', 'Leo K.'])
      await expect(persons.filter({ hasText: gone })).toHaveCount(0);
    // The adults of a level stand first, with a symbol and the word.
    const os = page.getByTestId('attendance.group').filter({ hasText: LEVEL });
    await expect(os.locator('li').first()).toContainText('Petra L.');
    await expect(os.locator('li').first()).toContainText('Erwachsen');
    const all = await persons.count();
    await expect(page.getByTestId('attendance.all')).toHaveText(`${all} Personen`);
    await expect(page.getByTestId('attendance.split')).toHaveText(`${all - 2} Kinder und 2 Erwachsene`);
    const primary = page.getByTestId('attendance.group').filter({ hasText: 'Primarschule' });
    const n = await primary.getByTestId('attendance.person').count();
    // Whoever is reported absent has an *e* in place of the box, and is in no number.
    await expect(
      primary.getByTestId('roll.other').filter({ hasText: 'Julia W.' }).getByTestId('roll.excused'),
    ).toHaveText('e');
    await expect(primary.getByTestId('attendance.group.head')).toHaveText(`Primarschule: ${n} Personen`);
    await expect(primary.getByTestId('attendance.group.split')).toHaveText(`davon ${n} Kinder`);
    await shot('UJ-09.S82', 'AttendanceList');

    await signInByLink(family, server, mail, 'gabriela.dubach@example.ch');
    await reportAbsent(family, server, {
      firstName: 'Laura',
      first: TUESDAY,
      half: AbsenceHalf.ABSENCE_HALF_AFTERNOON,
      sendRequest: true,
    });
    await expect(persons.filter({ hasText: 'Laura D.' })).toHaveCount(0);
    await expect(page.getByTestId('attendance.all')).toHaveText(`${all - 1} Personen`);
    await expect(primary.getByTestId('attendance.group.head')).toHaveText(`Primarschule: ${n - 1} Personen`);

    // The office enters that Petra is away in the afternoon: she goes from the open list of the care as well.
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await away(karin, server, 'Petra Lang', TUESDAY, DayPart.DAY_PART_AFTERNOON);
    await expect(persons.filter({ hasText: 'Petra L.' })).toHaveCount(0);
    await expect(page.getByTestId('attendance.all')).toHaveText(`${all - 2} Personen`);
    await expect(page.getByTestId('attendance.split')).toHaveText(`${all - 3} Kinder und 1 erwachsene Person`);

    // Around noon whoever has just left and who is about to come stand apart, in no number; after school nobody is counted.
    await server.clock.set(tuesdayAt('13:20'));
    await page.reload();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Lernwil, Dienstag, 12.01.2027, Mittag');
    await expect(persons.filter({ hasText: 'Dario Z.' })).toHaveCount(1);
    const coming = page.getByTestId('attendance.beside.coming');
    await expect(coming).toContainText('Kommen gleich');
    await expect(coming).toContainText('Ab 13:30. In keiner Zahl.');
    await expect(coming).toContainText('Emma V.');
    await expect(persons.filter({ hasText: 'Emma V.' })).toHaveCount(0);
    await expect(page.getByTestId('attendance.all')).toHaveText(`${await persons.count()} Personen`);
    await server.clock.set(tuesdayAt('13:40'));
    await page.reload();
    await expect(page.getByTestId('attendance.beside.left')).toContainText('Dario Z.');
    await expect(persons.filter({ hasText: 'Dario Z.' })).toHaveCount(0);
    await shot('UJ-09.S82', 'AttendanceList');
    await server.clock.set(tuesdayAt('17:10'));
    await signIn(page, server, mail, seed.people.claudia.email);
    await page.goto('/attendance');
    await expect(page.getByTestId('attendance.after')).toContainText('Der Schultag ist seit 16:00 zu Ende.');
    await expect(page.getByTestId('attendance.all')).toHaveCount(0);
    await expect(page.getByTestId('attendance.beside.left')).toContainText('Claudia S.');
    await shot('UJ-09.S82', 'AttendanceList');

    // On a Saturday the page says so, and that Schulkern does not know who is in the house.
    await server.clock.set('2027-01-16T10:00:00+01:00');
    await signIn(page, server, mail, seed.people.claudia.email);
    await page.goto('/attendance');
    await expect(page.getByTestId('attendance.noSchool')).toHaveText(
      'An diesem Tag ist keine Schule. Schulkern weiss nicht, wer im Haus ist. Zählt vor Ort.',
    );
    await expect(persons).toHaveCount(0);
  });
});
