import { expect, test } from '../../fixtures';
import { endByRpc, openAlarm, plannedAtLernwil, startByRpc, tapsAt, tick, tickTheRest } from '../../fixtures/alarm';
import { PETRA } from '../../fixtures/lists';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { DANIEL, KATRIN } from '../../fixtures/missing';
import { losesNetwork } from '../../fixtures/offline';
import { seed } from '../../fixtures/seed';

// UJ-09.S91: a tick that comes only after the end (slice 7B.5; REQ-CUST-SAFE-014, -015, boards MissingCase, Notifications, Home). It needs the feature
// safety. The day is Tuesday 2027-01-12.

test('a child was ticked in time on a phone without a network: her open case says so, and everybody who knows of it is told @UJ-09.S91 @phone', async ({
  page: lukas,
  server,
  mail,
  newPage,
  shot,
}) => {
  const [karin, petra, daniel, katrin] = [await newPage(), await newPage(), await newPage(), await newPage()];
  await useSession(karin, 'karin');
  await plannedAtLernwil(karin, server);
  await server.clock.set(tapsAt('14:12'));
  storedFactor(server, 'lukas', seed.people.lukas.email);
  storedFactor(server, 'karin', seed.people.karin.email);
  await signIn(petra, server, mail, PETRA.email);
  await lukas.clock.install();
  const his = await losesNetwork(lukas);
  await signIn(lukas, server, mail, seed.people.lukas.email);
  const id = await startByRpc(petra, server, 'drill');
  await openAlarm(lukas, id);
  await his.lose();
  await tick(lukas, 'Julia W.');
  await expect(lukas.getByTestId('alarm.waiting')).toHaveText('1 Eintrag wartet.');
  await tickTheRest(petra, server, id, ['Julia Widmer']);
  await endByRpc(petra, server, id);

  // With the setting of a new school her parents know at once.
  await server.clock.set(tapsAt('14:31'));
  await signIn(karin, server, mail, seed.people.karin.email);
  await signIn(daniel, server, mail, DANIEL);
  await signIn(katrin, server, mail, KATRIN);
  await expect(katrin.getByTestId('missing.card')).toContainText('Julia fehlt. Ist Julia bei dir?');
  await karin.goto('/overview');
  await karin.getByTestId('missing.open').click();
  await expect(karin.getByTestId('missing.seen')).toHaveCount(0);

  await signIn(petra, server, mail, PETRA.email);
  await lukas.clock.fastForward('18:45');
  await his.find();
  await expect(karin.getByTestId('missing.seen')).toContainText(
    /Gesehen am Sammelplatz um 14:12, von Lukas Meier, erst jetzt übertragen/,
  );
  await shot('UJ-09.S91', 'MissingCase', karin);
  await expect(katrin.getByTestId('missing.card.seen')).toContainText('Gesehen am Sammelplatz um 14:12');
  await shot('UJ-09.S91', 'Home', katrin);
  await katrin.goto('/notifications');
  await expect(katrin.getByTestId('shell.main')).toContainText('Julia Widmer wurde am Sammelplatz gesehen, um 14:12');
  await shot('UJ-09.S91', 'Notifications', katrin);

  // It stays open until Karin has seen for herself.
  await karin.getByTestId('missing.close').click();
  await expect(karin.getByTestId('missing.closing')).toContainText('auch die Eltern');
  await karin.getByTestId('missing.close.yes').click();
  await expect(karin.getByTestId('missing.end')).toContainText('Gefunden um 14:31, von Karin Tobler');
  await expect(katrin.getByTestId('missing.card')).toHaveCount(0);
  await karin.goto(`/attendance/alarms/${id}`);
  await expect(karin.getByTestId('alarm.log.missed')).toContainText('Julia Widmer');
  await expect(karin.getByTestId('alarm.log.line').filter({ hasText: 'von Lukas Meier' })).toContainText('14:12');
});
