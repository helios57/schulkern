import { expect, test } from '../../fixtures';
import {
  endByRpc,
  isMissing,
  isThere,
  openAlarm,
  plannedAtLernwil,
  startByRpc,
  tick,
  tickTheRest,
  tapsAt,
} from '../../fixtures/alarm';
import { simonEmail, signIn, storedFactor, useSession } from '../../fixtures/login';
import { PETRA } from '../../fixtures/lists';
import { losesNetwork } from '../../fixtures/offline';
import { seed } from '../../fixtures/seed';

// UJ-09.S85, E83: the assembly point without a network (slice 7B.4; REQ-CUST-SAFE-008, REQ-TECH-RPC-010, boards AssemblyPoint, AttendanceList). It needs
// the feature safety. The day is Tuesday 2027-01-12.

test.describe('UJ-09 the assembly point without a network', () => {
  test('four ticks, one taken back and one who had left go out once when the network is back, with the time of each tap @UJ-09.S85 @phone', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, petra] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('14:05'));
    storedFactor(server, 'lukas', seed.people.lukas.email);
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(petra, server, mail, PETRA.email);
    const id = await startByRpc(petra, server, 'drill');
    await openAlarm(petra, id);
    await lukas.clock.install();
    const network = await losesNetwork(lukas);
    await signIn(lukas, server, mail, seed.people.lukas.email);
    await openAlarm(lukas, id);
    const everybody = Number(await lukas.getByTestId('alarm.open').textContent());

    // A double tap is one, also while a colleague ticks somebody else.
    await Promise.all([isMissing(lukas, 'Ben K.').getByTestId('alarm.tick').dblclick(), tick(petra, 'Dario Z.')]);
    for (const p of [lukas, petra]) {
      await expect(p.getByTestId('alarm.open')).toHaveText(String(everybody - 2));
      await expect(p.getByTestId('alarm.there.person')).toHaveCount(2);
    }
    const all = everybody - 2;

    await network.lose();
    await expect(lukas.getByTestId('alarm.end')).toBeDisabled();
    await expect(lukas.getByTestId('alarm.end.off')).toHaveText('Beenden geht erst wieder mit Netz.');
    await expect(lukas.getByTestId('alarm.offline')).toContainText(
      'Kein Netz: Deine Haken bleiben auf diesem Gerät und gehen hinaus, sobald das Netz zurück ist.',
    );
    for (const name of ['Mia R.', 'Kevin I.', 'Emma V.', 'Julia W.']) await tick(lukas, name);
    await isThere(lukas, 'Kevin I.').getByTestId('alarm.untick').click();
    await isMissing(lukas, 'Levin K.').getByTestId('alarm.notHere').click();
    await expect(lukas.getByTestId('alarm.open')).toHaveText(String(all - 4));
    await expect(lukas.getByTestId('alarm.waiting')).toHaveText('6 Einträge warten.');
    await shot('UJ-09.S85', 'AssemblyPoint', lukas);
    // Petra ticks two of the four meanwhile, Kevin among them; she sees nothing of his.
    await tick(petra, 'Mia R.');
    await tick(petra, 'Kevin I.');
    await expect(petra.getByTestId('alarm.open')).toHaveText(String(all - 2));

    // Two minutes later he is back: both see the same, and Kevin is there, because Petra ticked him unseen.
    await lukas.clock.fastForward('01:45');
    await server.clock.set(tapsAt('14:07'));
    await network.find();
    for (const p of [lukas, petra]) {
      await expect(p.getByTestId('alarm.open')).toHaveText(String(all - 5));
      await expect(isThere(p, 'Kevin I.')).toContainText('Petra Lang');
      await expect(isThere(p, 'Emma V.')).toContainText('Lukas Meier, 14:05');
      await expect(p.getByTestId('alarm.gone')).toContainText('Levin K.');
    }
    await expect(lukas.getByTestId('alarm.offline')).toHaveCount(0);

    // The log holds the times of his taps, each once.
    await signIn(karin, server, mail, seed.people.karin.email);
    await karin.goto(`/attendance/alarms/${id}`);
    const lines = karin.getByTestId('alarm.log.line');
    await expect(lines).toHaveCount(10);
    await expect(lines.filter({ hasText: 'von Lukas Meier, übertragen 14:07' })).toHaveCount(6);
    await expect(lines.filter({ hasText: 'Emma V. da, von Lukas Meier' })).toContainText('14:05');
  });

  test('he starts without a network, ticks, and everything goes out once; a page opened then says what to do @UJ-09.E83', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, simon] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    // His plan puts him at Lernwil, so his list opens there.
    await plannedAtLernwil(karin, server, ['Lukas Meier']);
    await server.clock.set(tapsAt('14:00'));
    storedFactor(server, 'lukas', seed.people.lukas.email);
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await lukas.clock.install();
    const his = await losesNetwork(lukas);
    const hers = await losesNetwork(simon);
    await signIn(lukas, server, mail, seed.people.lukas.email);
    await signIn(simon, server, mail, simonEmail());
    // The network goes right after the lists of the day have come, which alone hold whole names.
    const gone = his.loseAfter('Leo Keller');
    await lukas.goto('/attendance');
    await gone;
    await expect(lukas.getByRole('heading', { level: 1 })).toContainText('Lernwil');
    const expected = await lukas.getByTestId('attendance.person').count();
    await hers.lose();

    // Simon has not opened the list before: the paper is what remains.
    await simon.getByTestId('shell.nav.daily').click();
    await expect(simon.getByTestId('attendance.failed')).toContainText('Kein Netz');
    await expect(simon.getByTestId('attendance.failed')).toContainText(
      'Nimm im Notfall die Wochenübersicht aus dem Notfallordner.',
    );
    await expect(simon.getByTestId('attendance.failed')).toContainText('118 anrufen');
    await shot('UJ-09.E83', 'AttendanceList', simon);

    await lukas.getByTestId('attendance.alarm').click();
    await expect(lukas.getByTestId('alarm.start.offline')).toContainText('Kein Netz: Niemand wird informiert');
    await lukas.getByTestId('alarm.start.emergency').click();
    await expect(lukas.getByTestId('alarm.nobodyTold')).toContainText('Niemand ist informiert.');
    await expect(lukas.getByTestId('alarm.head')).toContainText('Stand 14:00.');
    await expect(lukas.getByTestId('alarm.call.118')).toBeVisible();
    await expect(lukas.getByTestId('alarm.open')).toHaveText(String(expected));
    await tick(lukas, 'Mia R.');
    await tick(lukas, 'Emma V.');
    await expect(lukas.getByTestId('alarm.waiting')).toHaveText('3 Einträge warten.');
    // He looks at something else, and the red bar leads back.
    await lukas.getByTestId('shell.nav.daily').click();
    await lukas.getByTestId('alarm.bar').click();
    await expect(isThere(lukas, 'Mia R.')).toHaveCount(1);
    await expect(lukas.getByTestId('alarm.waiting')).toHaveText('3 Einträge warten.');
    await shot('UJ-09.E83', 'AssemblyPoint', lukas);
    await expect(karin.getByTestId('alarm.bar')).toHaveCount(0);

    // Karin has started meanwhile, so his start and his ticks join hers.
    await lukas.clock.fastForward('02:45');
    await server.clock.set(tapsAt('14:03'));
    const id = await startByRpc(karin, server, 'drill');
    await his.find();
    await expect(lukas.getByTestId('alarm.nobodyTold')).toHaveCount(0);
    await expect(lukas).toHaveURL(`/attendance/assembly/${id}`);
    await expect(karin.getByTestId('alarm.bar')).toHaveText('Ernstfall in Lernwil seit 14:00');
    await expect(isThere(lukas, 'Mia R.')).toContainText('Lukas Meier, 14:00');
    await expect(lukas.getByTestId('alarm.open')).toHaveText(String(expected - 2));
    await karin.goto(`/attendance/alarms/${id}`);
    await expect(karin.getByTestId('alarm.log.started')).toContainText('Lukas Meier, 14:00, als Ernstfall');
    await expect(karin.getByTestId('alarm.log.started')).toContainText('Karin Tobler, 14:03, als Übung');
    await expect(karin.getByTestId('alarm.log.line')).toHaveCount(2);
    // It ends while he looks at something else: nothing of the start on his device keeps the red bar there.
    await lukas.getByTestId('shell.nav.daily').click();
    await expect(lukas.getByTestId('alarm.bar')).toHaveCount(1);
    await tickTheRest(karin, server, id);
    await endByRpc(karin, server, id);
    await expect(lukas.getByTestId('alarm.bar')).toHaveCount(0);
  });
});
