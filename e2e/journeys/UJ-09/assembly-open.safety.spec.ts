import { expect, test } from '../../fixtures';
import {
  beside,
  isMissing,
  isThere,
  plannedAtLernwil,
  startAlarm,
  startByRpc,
  tickTheRest,
  tapsAt,
} from '../../fixtures/alarm';
import { PETRA } from '../../fixtures/lists';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { losesNetwork } from '../../fixtures/offline';
import { seed } from '../../fixtures/seed';

// UJ-09.E87, E88: an alarm that nobody ends, and alarms outside the school day (slice 7B.4; REQ-CUST-SAFE-008, -013, boards AssemblyPoint, AttendanceList,
// Notifications, Home, Dashboard). It needs the feature safety.

test.describe('UJ-09 alarms at other times', () => {
  test('nobody ends the drill: reminded every half hour, no tick any more, closed by the next start and answered by the school admin @UJ-09.E87', async ({
    page: claudia,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, petra] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('14:05'));
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(claudia, server, mail, seed.people.claudia.email);
    const id = await startByRpc(claudia, server, 'drill');
    await server.clock.set(tapsAt('14:10'));
    await tickTheRest(claudia, server, id, ['Julia Widmer', 'Kevin Imhof']);
    for (const at of ['14:40', '15:10']) {
      await server.clock.set(tapsAt(at));
      await server.quiesce();
    }
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await signIn(karin, server, mail, seed.people.karin.email);

    // The server is away for a moment while her page loads the bar: it comes with the connection.
    const hers = await losesNetwork(claudia);
    let lost = 0;
    await claudia.route('**/*.js', async (route) => {
      const response = await route.fetch();
      if (!(await response.text()).includes('alarm.bar')) return route.fulfill({ response });
      lost++;
      return route.abort();
    });
    await claudia.goto('/');
    await expect.poll(() => lost).toBeGreaterThan(0);
    await expect(claudia.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(claudia.getByTestId('alarm.bar')).toHaveCount(0);
    await claudia.unrouteAll({ behavior: 'wait' }); // an answer still on its way arrives first
    await hers.breakSocket();
    await expect(claudia.getByTestId('alarm.bar')).toHaveText('Übung in Lernwil ist nicht beendet');

    // Nor does a sheet that cannot come take the bar away: the page stays in reach until the feedback is there.
    await claudia.route('**/*.js', (route) => route.abort());
    await claudia.getByTestId('shell.feedback.open').click();
    await expect(claudia.getByTestId('shell.feedback.open')).toContainText('Feedback lädt');
    await expect(claudia.getByRole('link', { name: /Übung in Lernwil/ })).toBeVisible(); // not inert
    await claudia.unrouteAll({ behavior: 'wait' }); // an answer still on its way arrives first
    await hers.breakSocket();
    await expect(claudia.getByTestId('feedback.note')).toBeVisible();
    await expect(claudia.getByTestId('shell.app')).toHaveAttribute('inert', '');
    await claudia.keyboard.press('Escape');
    await expect(claudia.getByTestId('shell.app')).not.toHaveAttribute('inert');

    // The start page and the notices say so, with the way to end it.
    for (const p of [claudia, karin]) {
      await p.goto('/');
      await expect(p.getByTestId('alarm.bar')).toHaveText('Übung in Lernwil ist nicht beendet');
    }
    await shot('UJ-09.E87', 'Home', claudia);
    await shot('UJ-09.E87', 'Dashboard', karin);
    await claudia.goto('/notifications');
    await expect(claudia.getByText('Übung in Lernwil ist nicht beendet, seit 14:05. Bitte beenden.')).toHaveCount(2);
    await shot('UJ-09.E87', 'Notifications', claudia);
    await claudia.getByTestId('alarm.bar').click();
    await expect(claudia.getByTestId('alarm.quiet')).toContainText('Seit 14:10 hat niemand abgehakt.');
    await expect(isMissing(claudia, 'Julia W.').getByTestId('alarm.tick')).toBeDisabled();
    await expect(claudia.getByTestId('alarm.quiet.end')).toBeVisible();
    await shot('UJ-09.E87', 'AssemblyPoint', claudia);

    // On Wednesday Petra starts an emergency: a new list, on which nobody of Tuesday is ticked.
    await server.clock.set('2027-01-13T09:00:30+01:00');
    await signIn(petra, server, mail, PETRA.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await startAlarm(petra, 'emergency');
    await expect(petra.getByTestId('alarm.there.person')).toHaveCount(0);
    await karin.goto('/overview');
    const bars = karin.getByTestId('alarm.bar');
    await expect(bars.filter({ hasText: 'Ernstfall in Lernwil seit 09:00' })).toHaveCount(1);
    await bars.filter({ hasText: 'Übung in Lernwil nicht beendet: 2 sind noch offen' }).click();
    await expect(karin.getByTestId('alarm.ended.nobody')).toContainText('Niemand hat diese Liste beendet.');
    const still = karin.getByTestId('alarm.still');
    await expect(still).toHaveText([/Julia Widmer, 5\.\/6\. Klasse/, /Kevin Imhof, /]);
    await shot('UJ-09.E87', 'AssemblyPoint', karin);
    await still.filter({ hasText: 'Kevin Imhof' }).getByTestId('alarm.found').click();
    await expect(still).toHaveCount(1);
    await still.getByTestId('alarm.case').click();
    await expect(still).toHaveCount(0);
    await expect(bars).toHaveCount(1);
    await expect(karin.getByTestId('missing.card.title')).toHaveText('Julia Widmer, 5./6. Klasse, fehlt');
    await karin.goto(`/attendance/alarms/${id}`);
    await expect(karin.getByTestId('alarm.log.ended')).toHaveText('nicht beendet');
    await expect(karin.getByTestId('alarm.log.missed')).toContainText('Kevin Imhof');
    await expect(karin.getByTestId('alarm.log.missed')).toContainText('gefunden');
  });

  test('after the end of the school day and on a Saturday nobody is counted as there, and never all of them @UJ-09.E88', async ({
    page: claudia,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('17:10'));
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await claudia.goto('/attendance');
    await expect(claudia.getByTestId('attendance.after')).toContainText(
      'Der Schultag ist seit 16:00 zu Ende. Schulkern weiss nicht, wer im Haus ist.',
    );
    await expect(claudia.getByTestId('attendance.all')).toHaveCount(0);
    await shot('UJ-09.E88', 'AttendanceList', claudia);
    const id = await startAlarm(claudia, 'drill');
    await expect(claudia.getByTestId('alarm.unknown')).toContainText('Der Schultag ist seit 16:00 zu Ende.');
    await expect(claudia.getByTestId('alarm.open')).toHaveText('0');
    await beside(claudia, 'left', 'Mia R.').getByTestId('alarm.tick').click();
    await expect(isThere(claudia, 'Mia R.')).toHaveCount(1);
    await beside(claudia, 'left', 'Kevin I.').getByTestId('alarm.lost').click();
    await expect(isMissing(claudia, 'Kevin I.')).toHaveCount(1);
    await expect(claudia.getByTestId('alarm.open')).toHaveText('1');
    await shot('UJ-09.E88', 'AssemblyPoint', claudia);
    await tickTheRest(claudia, server, id, [], true);
    await expect(claudia.getByTestId('alarm.open')).toHaveText('0');
    await expect(claudia.getByTestId('alarm.unsettled')).toHaveCount(0);
    await expect(claudia.getByTestId('alarm.allThere')).toHaveCount(0);
    await claudia.getByTestId('alarm.end').click();
    await claudia.getByTestId('alarm.end.yes').click();
    await expect(claudia.getByTestId('alarm.ended')).toHaveText('Übung in Lernwil beendet');
    await expect(claudia.getByTestId('alarm.ended.allThere')).toHaveCount(0);

    await server.clock.set('2027-01-16T10:00:30+01:00');
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await startAlarm(claudia, 'drill');
    await expect(claudia.getByTestId('alarm.unknown')).toContainText('An diesem Tag ist keine Schule.');
    await expect(claudia.getByTestId('alarm.missing.person')).toHaveCount(0);
    await claudia.getByTestId('alarm.add').click();
    await claudia.getByTestId('alarm.add.first').fill('Ruth');
    await claudia.getByTestId('alarm.add.last').fill('Keller');
    await claudia.getByTestId('alarm.add.guest').click();
    await expect(isThere(claudia, 'Ruth K.')).toContainText('Besuch');
    await expect(claudia.getByTestId('alarm.allThere')).toHaveCount(0);
  });
});
