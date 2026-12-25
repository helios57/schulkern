import { AbsenceHalf } from '../../../frontend/src/gen/schulkern/absences/v1/absences';
import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import {
  alarmId,
  beside,
  endByRpc,
  isMissing,
  isThere,
  openStart,
  plannedAtLernwil,
  startAlarm,
  tickTheRest,
  tapsAt,
} from '../../fixtures/alarm';
import { changeWeek } from '../../fixtures/attendance';
import { withRpc } from '../../fixtures/catalog';
import { childId } from '../../fixtures/half-days';
import { PETRA } from '../../fixtures/lists';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-09.S92: fire at ten to twelve, at five past twelve and at twenty past one (slice 7B.4; REQ-CUST-SAFE-008, -013, boards AssemblyPoint, AttendanceList).
// It needs the features safety, schedules and absences. The day is Tuesday 2027-01-12.

const TUESDAY = { year: 2027, month: 1, day: 12 };

test.describe('UJ-09 the assembly point around noon', () => {
  test('a count goes on over noon, and whoever has just left or comes soon is asked about @UJ-09.S92 @phone', async ({
    page: claudia,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, family, petra] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    // Dario comes on Tuesday for the morning alone, Marco for the afternoon alone; Laura is reported absent for the morning.
    const child = (name: string) => withRpc(karin, server, (rpc) => childId(rpc, name));
    const people = { guardian: family, admin: karin };
    await changeWeek(people, server, mail, 'simone.zaugg@example.ch', {
      studentId: await child('Dario Zaugg'),
      halfDays: '1111110111',
      middays: '00000',
      from: TUESDAY,
    });
    await changeWeek(people, server, mail, 'doris.bieri@example.ch', {
      studentId: await child('Marco Bieri'),
      halfDays: '1011111111',
      middays: '00000',
      from: TUESDAY,
    });
    await signInByLink(family, server, mail, 'gabriela.dubach@example.ch');
    await reportAbsent(family, server, { firstName: 'Laura', first: TUESDAY, half: AbsenceHalf.ABSENCE_HALF_MORNING });

    await server.clock.set(tapsAt('11:40'));
    await signIn(claudia, server, mail, seed.people.claudia.email);
    const first = await startAlarm(claudia, 'drill');
    await expect(isMissing(claudia, 'Dario Z.')).toHaveCount(1);
    await expect(beside(claudia, 'coming', 'Laura D.')).toHaveCount(1);
    await server.clock.set(tapsAt('11:50'));
    await signIn(petra, server, mail, PETRA.email);
    await openStart(petra);
    await expect(petra.getByTestId('alarm.here')).toContainText('Übung in Lernwil seit 11:40');
    await petra.getByTestId('alarm.start.drill').click();
    await expect(petra.getByTestId('alarm.since')).toHaveText('Übung in Lernwil seit 11:40');
    expect(alarmId(petra)).toBe(first);
    await expect(isMissing(petra, 'Dario Z.')).toHaveCount(1);
    await server.clock.set(tapsAt('11:58'));
    await endByRpc(petra, server, first);

    // Five past twelve: the people of the midday, and Dario only just left.
    await server.clock.set(tapsAt('12:05'));
    await signIn(claudia, server, mail, seed.people.claudia.email);
    const second = await startAlarm(claudia, 'drill');
    await expect(isMissing(claudia, 'Laura D.')).toContainText('am Vormittag abgemeldet');
    await expect(isMissing(claudia, 'Dario Z.')).toHaveCount(0);
    await expect(beside(claudia, 'left', 'Dario Z.')).toHaveCount(1);
    await tickTheRest(claudia, server, second);
    await expect(claudia.getByTestId('alarm.open')).toHaveText('0');
    await expect(claudia.getByTestId('alarm.unsettled')).toContainText('1 ungeklärt');
    await expect(claudia.getByTestId('alarm.allThere')).toHaveCount(0);
    await shot('UJ-09.S92', 'AssemblyPoint', claudia);
    await beside(claudia, 'left', 'Dario Z.').getByTestId('alarm.lost').click();
    await expect(claudia.getByTestId('alarm.open')).toHaveText('1');
    await expect(isMissing(claudia, 'Dario Z.')).toHaveCount(1);
    await isMissing(claudia, 'Dario Z.').getByTestId('alarm.back').click();
    await expect(claudia.getByTestId('alarm.open')).toHaveText('0');
    await claudia.getByTestId('alarm.end').click();
    await expect(claudia.getByTestId('alarm.end.unsettled')).toContainText(
      '1 Person war eben noch da: Ist sie heimgegangen? Dario Z.',
    );
    await expect(claudia.getByTestId('alarm.end.yes')).toHaveCount(0);
    await shot('UJ-09.S92', 'AssemblyPoint', claudia);
    await claudia.getByTestId('alarm.end.settle').click();
    await claudia.getByTestId('alarm.end.yes').click();
    await expect(claudia.getByTestId('alarm.ended.allThere')).toBeVisible();

    // Twenty past one: Marco comes soon and can be ticked; the end asks whether he was there already.
    await server.clock.set(tapsAt('13:20'));
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await claudia.goto('/attendance');
    await expect(claudia.getByTestId('attendance.beside.coming')).toContainText('Marco B.');
    await shot('UJ-09.S92', 'AttendanceList', claudia);
    const third = await startAlarm(claudia, 'drill');
    await tickTheRest(claudia, server, third);
    await claudia.getByTestId('alarm.end').click();
    await expect(claudia.getByTestId('alarm.end.unsettled')).toContainText(
      '1 Person kommt gleich: War sie schon da? Marco B.',
    );
    await claudia.getByTestId('alarm.end.look').click();
    await beside(claudia, 'coming', 'Marco B.').getByTestId('alarm.tick').click();
    await expect(isThere(claudia, 'Marco B.')).toHaveCount(1);
    await expect(claudia.getByTestId('alarm.allThere')).toBeVisible();

    // The answer about Dario stands in the log.
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await karin.goto(`/attendance/alarms/${second}`);
    await expect(karin.getByTestId('alarm.log.asked')).toHaveText('Dario Z., heimgegangen');
  });
});
