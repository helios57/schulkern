import { expect, test } from '../../fixtures';
import {
  isMissing,
  isThere,
  openAlarm,
  openStart,
  plannedAtLernwil,
  startAlarm,
  startByRpc,
  tick,
  tickTheRest,
  tapsAt,
} from '../../fixtures/alarm';
import { PETRA } from '../../fixtures/lists';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-09.S86, E82: from a drill to an emergency, two starts and two sites (slice 7B.4; REQ-CUST-SAFE-008, board AssemblyPoint). It needs the feature
// safety. The day is Tuesday 2027-01-12.

test.describe('UJ-09 drills and emergencies', () => {
  test('a drill becomes an emergency and the ticks stay; everybody is there, and the log says so @UJ-09.S86 @phone', async ({
    page: petra,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, lukas] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('14:05'));
    storedFactor(server, 'karin', seed.people.karin.email);
    storedFactor(server, 'lukas', seed.people.lukas.email);
    await signIn(petra, server, mail, PETRA.email);
    await signIn(lukas, server, mail, seed.people.lukas.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    const id = await startAlarm(petra, 'drill');
    await expect(petra.getByTestId('alarm.since')).toHaveText('Übung in Lernwil seit 14:05');
    await openAlarm(lukas, id);
    await tick(lukas, 'Mia R.');
    await expect(isThere(petra, 'Mia R.')).toHaveCount(1);
    await server.clock.set(tapsAt('14:08'));

    await lukas.getByTestId('alarm.turn').click();
    await expect(lukas.getByTestId('alarm.turn.question')).toContainText('Alle werden informiert. Die Haken bleiben.');
    await shot('UJ-09.S86', 'AssemblyPoint', lukas);
    await lukas.getByTestId('alarm.turn.yes').click();
    for (const p of [lukas, petra]) {
      await expect(p.getByTestId('alarm.since')).toHaveText('Ernstfall in Lernwil seit 14:05');
      await expect(isThere(p, 'Mia R.')).toHaveCount(1);
      await expect(p.getByTestId('alarm.call.118')).toBeVisible();
    }
    await expect(karin.getByTestId('alarm.bar')).toHaveText('Ernstfall in Lernwil seit 14:05');
    await karin.goto('/notifications');
    await expect(karin.getByTestId('shell.main')).toContainText(
      'Ernstfall in Lernwil: Aus der Übung ist ein Ernstfall geworden.',
    );

    // With everybody there the end asks nothing.
    await tickTheRest(petra, server, id);
    await expect(petra.getByTestId('alarm.allThere')).toHaveText('Auf deiner Liste sind alle da');
    await shot('UJ-09.S86', 'AssemblyPoint', petra);
    await server.clock.set(tapsAt('14:12'));
    await petra.getByTestId('alarm.end').click();
    await expect(petra.getByTestId('alarm.end.told')).toHaveCount(0);
    await petra.getByTestId('alarm.end.yes').click();
    await expect(petra.getByTestId('alarm.ended.allThere')).toHaveText('Auf deiner Liste sind alle da');
    await expect(petra.getByTestId('alarm.toLog')).toHaveCount(0);

    // The log is the office's.
    await karin.goto('/attendance');
    await karin.getByTestId('attendance.alarms').click();
    await expect(karin.getByTestId('alarm.logs.row')).toHaveText(
      /Ernstfall in Lernwil.*14:05 bis 14:12.*Auf deiner Liste sind alle da/,
    );
    await shot('UJ-09.S86', 'AssemblyPoint', karin);
    await karin.getByTestId('alarm.logs.open').click();
    await expect(karin.getByTestId('alarm.log.over')).toHaveText('12.01.2027, 14:05 bis 14:12, 7 Minuten');
    await expect(karin.getByTestId('alarm.log.started')).toContainText('Petra Lang, 14:05, als Übung');
    await expect(karin.getByTestId('alarm.log.started')).toContainText('Lukas Meier, 14:08, es ist ein Ernstfall');
    await expect(karin.getByTestId('alarm.log.missed')).toHaveText('Auf deiner Liste sind alle da');
    await shot('UJ-09.S86', 'AssemblyPoint', karin);
    await petra.goto(`/attendance/alarms/${id}`);
    await expect(petra).toHaveURL('/');
    await petra.goto('/attendance');
    await expect(petra.getByTestId('attendance.alarm')).toBeVisible();
    await expect(petra.getByTestId('attendance.alarms')).toHaveCount(0);
  });

  test('two starts at once are one emergency, and the drill at the other site goes on @UJ-09.E82', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, petra] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('13:58'));
    storedFactor(server, 'karin', seed.people.karin.email);
    storedFactor(server, 'lukas', seed.people.lukas.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    const other = await startByRpc(karin, server, 'drill', 'Spielhausen');
    await server.clock.set(tapsAt('14:05'));
    await signIn(petra, server, mail, PETRA.email);
    await signIn(lukas, server, mail, seed.people.lukas.email);

    // Another site has an alarm: she is asked first whether she is there.
    await openStart(lukas, 'Lernwil');
    await expect(lukas.getByTestId('alarm.elsewhere')).toContainText('In Spielhausen läuft eine Übung, seit 13:58.');
    await expect(lukas.getByTestId('alarm.start.drill')).toHaveCount(0);
    await shot('UJ-09.E82', 'AssemblyPoint', lukas);
    await lukas.getByTestId('alarm.start.here').click();
    await openStart(petra, 'Lernwil');
    await petra.getByTestId('alarm.start.here').click();
    await Promise.all([
      lukas.getByTestId('alarm.start.drill').click(),
      petra.getByTestId('alarm.start.emergency').click(),
    ]);
    await expect(petra.getByTestId('alarm.since')).toHaveText('Ernstfall in Lernwil seit 14:05');
    // Whoever came second as a drill reads that an emergency runs already, with the way to it.
    const runs = lukas.getByTestId('alarm.runs.open');
    const list = lukas.getByTestId('alarm.since');
    await expect(runs.or(list)).toBeVisible();
    if (await runs.isVisible()) await runs.click();
    await expect(list).toHaveText('Ernstfall in Lernwil seit 14:05');
    const id = new URL(petra.url()).pathname;
    await expect(lukas).toHaveURL(id);

    // A drill during the emergency opens nothing.
    await karin.getByTestId('alarm.bar').first().waitFor();
    await openStart(karin, 'Lernwil');
    await karin.getByTestId('alarm.start.here').click();
    await karin.getByTestId('alarm.start.drill').click();
    await expect(karin.getByTestId('alarm.runs')).toContainText('In Lernwil läuft schon ein Ernstfall');
    await expect(karin.getByTestId('alarm.runs')).toContainText('Deine Übung wurde nicht gestartet.');
    await shot('UJ-09.E82', 'AssemblyPoint', karin);
    await karin.getByTestId('alarm.runs.open').click();
    await expect(karin).toHaveURL(id);
    await openAlarm(karin, other);
    await expect(karin.getByTestId('alarm.since')).toHaveText('Übung in Spielhausen seit 13:58');
    await expect(isMissing(karin, 'Leo K.')).toHaveCount(1);
    await karin.goto(id.replace('assembly', 'alarms'));
    const started = karin.getByTestId('alarm.log.started');
    await expect(started).toContainText('Lukas Meier, 14:05, als Übung');
    await expect(started).toContainText('Petra Lang, 14:05, als Ernstfall');
  });
});
