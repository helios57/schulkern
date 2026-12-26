import { expect, test } from '../../fixtures';
import { bytesOf, downloadOf } from '../../fixtures/exports';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { excuse, finishWithout } from '../../fixtures/roll-call';
import { seed } from '../../fixtures/seed';

// UJ-09.S10: how often a child was away or late (slice 7A.3; REQ-CUST-SAFE-006, board AttendanceOverview). It needs the feature safety. From Monday
// 2027-01-11 to Monday 2027-01-18 Tobias Suter comes late six times, and Leo Keller is missing once.

test.describe('UJ-09 the attendance overview', () => {
  test('Lukas sees the numbers of his class and whom to offer a talk, without a reason; the file of the year names nobody @UJ-09.S10 @phone', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { email } = seed.people.lukas;
    storedFactor(server, 'lukas', email);
    await useSession(lukas, 'lukas');
    for (const day of [11, 12, 13, 14, 15, 18]) {
      await server.clock.set(`2027-01-${day}T08:40:30+01:00`);
      await signIn(lukas, server, mail, email);
      const missing = day === 12 ? ['Leo K.'] : [];
      await finishWithout(lukas, server, 'Primarschule', missing, { name: 'Tobias S.', at: '08:35' });
      // His parents say that he is ill; a case that stays open would make him missing on the next day too.
      if (day === 12) await excuse(lukas, server, 'krank');
    }
    await lukas.goto('/attendance');
    await lukas.getByTestId('attendance.overview').click();
    await expect(lukas).toHaveURL('/attendance/overview');
    const rows = lukas.getByTestId('counts.row');
    const his = seed.roster.students.filter((s) => s.class === '3./4. Klasse' || s.coach === 'Lukas Meier');
    await expect(rows).toHaveCount(his.length);
    const tobias = rows.filter({ hasText: 'Tobias Suter' });
    await expect(tobias.getByTestId('counts.late')).toHaveText('6');
    await expect(tobias.getByTestId('counts.often')).toHaveText('Gespräch anbieten');
    await expect(lukas.getByTestId('counts.often')).toHaveCount(1);
    const leo = rows.filter({ hasText: 'Leo Keller' });
    await expect(leo.getByTestId('counts.unreported')).toHaveText('1');
    await expect(leo.getByTestId('counts.reported')).toHaveText('0');
    await expect(leo.getByTestId('counts.leave')).toHaveText('0');
    await expect(lukas.getByTestId('counts.export')).toHaveCount(0);
    await shot('UJ-09.S10', 'AttendanceOverview', lukas);

    // The office sees every class and takes the numbers of the year without a name.
    const andrea = await newPage();
    storedFactor(server, 'andrea', seed.people.andrea.email);
    await signIn(andrea, server, mail, seed.people.andrea.email);
    await andrea.goto('/attendance/overview');
    await andrea.getByTestId('counts.class').selectOption({ label: '3./4. Klasse' });
    await expect(andrea.getByTestId('counts.row')).toHaveCount(9);
    const file = await downloadOf(andrea, () => andrea.getByTestId('counts.export').click());
    const text = (await bytesOf(file)).toString('utf8');
    expect(text).toContain('Klasse,Kinder,Halbtage,Gemeldet,Ohne Meldung,Verspätet');
    expect(text).toMatch(/3\.\/4\. Klasse,9,54,0,1,6/);
    for (const name of ['Tobias', 'Suter', 'Leo']) expect(text).not.toContain(name);
    await shot('UJ-09.S10', 'AttendanceOverview', andrea);
  });
});
