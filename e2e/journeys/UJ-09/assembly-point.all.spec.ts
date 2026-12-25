import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { alarmId, beside, isMissing, isThere, plannedAtLernwil, tick, tickTheRest, tapsAt } from '../../fixtures/alarm';
import { withRpc } from '../../fixtures/catalog';
import { childId } from '../../fixtures/half-days';
import { PETRA } from '../../fixtures/lists';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';

// UJ-09.S84: fire alarm (slice 7B.4; REQ-CUST-SAFE-008, boards AssemblyPoint, Notifications). It needs the features safety and epochs, for the module of
// Elin Bucher at Spielhausen. The day is Tuesday 2027-01-12, 14:05.

const svc = SettingsServiceDefinition;

test.describe('UJ-09 the assembly point', () => {
  test('three people tick, everybody sees the same, and one child is missing at the end @UJ-09.S84 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, petra, lukas] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await withRpc(karin, server, async (rpc) => {
      const settings = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
      const spielhausen = settings.sites.find((s) => s.name === 'Spielhausen')!.id;
      const room = settings.rooms.find((r) => r.siteId === spielhausen)!.id;
      const module = await createModule(rpc, 'Velowerkstatt', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const offering = await offer(rpc, module, 'Simon Hunziker', {
        epochId: (await epochOf(rpc, 3)).id,
        weekday: 2,
        ownStart: '13:30',
        ownEnd: '15:00',
        roomId: room,
      });
      await enrolFor(rpc, await childId(rpc, 'Elin Bucher'), offering);
    });
    await server.clock.set(tapsAt('14:05'));
    storedFactor(server, 'karin', seed.people.karin.email);
    storedFactor(server, 'lukas', seed.people.lukas.email);
    await signIn(page, server, mail, seed.people.claudia.email);
    await signIn(petra, server, mail, PETRA.email);
    await signIn(lukas, server, mail, seed.people.lukas.email);
    await signIn(karin, server, mail, seed.people.karin.email);

    // Two taps from the menu, and 118 stands on top before and after.
    await page.goto('/attendance');
    await page.getByTestId('attendance.alarm').click();
    await expect(page.getByTestId('alarm.start.title')).toHaveText('Sammelplatz Lernwil');
    await expect(page.getByTestId('alarm.call.118')).toBeInViewport();
    await expect(page.getByTestId('alarm.stay')).toContainText('Lass diese Seite offen');
    await shot('UJ-09.S84', 'AssemblyPoint');
    await page.getByTestId('alarm.start.emergency').click();
    await expect(page.getByTestId('alarm.since')).toHaveText('Ernstfall in Lernwil seit 14:05');
    await expect(page.getByTestId('alarm.call.118')).toBeInViewport();
    await expect(page.getByTestId('alarm.stay')).toContainText('Lass diese Seite offen');

    // Everybody concerned has the red bar on the page she is on, at once, and it leads to the list.
    for (const colleague of [petra, lukas, karin]) {
      const bar = colleague.getByTestId('alarm.bar');
      await expect(bar).toHaveText('Ernstfall in Lernwil seit 14:05');
    }
    for (const colleague of [petra, lukas]) {
      await colleague.getByTestId('alarm.bar').click();
      await expect(colleague.getByTestId('alarm.since')).toHaveText('Ernstfall in Lernwil seit 14:05');
      await expect(colleague.getByTestId('alarm.bar')).toHaveCount(0);
    }
    const open = page.getByTestId('alarm.open');
    const all = Number(await open.textContent());
    expect(all).toBe(await page.getByTestId('alarm.missing.person').count());
    await expect(page.getByTestId('alarm.split')).toHaveText(`${all - 2} Kinder und 2 Erwachsene`);
    // Elin is somewhere else, with Fehlt beside her, and in no number.
    await expect(beside(page, 'away', 'Elin B.')).toContainText('in Spielhausen bis 15:00');
    await expect(beside(page, 'away', 'Elin B.').getByTestId('alarm.lost')).toBeVisible();

    // Petra and Lukas tick Mia in the same moment: she counts once.
    await Promise.all([tick(petra, 'Mia R.'), tick(lukas, 'Mia R.')]);
    for (const p of [page, petra, lukas]) await expect(p.getByTestId('alarm.open')).toHaveText(String(all - 1));
    await expect(isThere(page, 'Mia R.')).toContainText('Petra Lang');
    await expect(isThere(page, 'Mia R.')).toContainText('Lukas Meier');
    // Kevin was a mistake.
    await tick(petra, 'Kevin I.');
    await expect(isThere(lukas, 'Kevin I.')).toHaveCount(1);
    await isThere(petra, 'Kevin I.').getByTestId('alarm.untick').click();
    await expect(isMissing(lukas, 'Kevin I.')).toHaveCount(1);
    // Levin was collected at 13:50, Leo came over from Spielhausen.
    await isMissing(page, 'Levin K.').getByTestId('alarm.notHere').click();
    await expect(petra.getByTestId('alarm.gone')).toContainText('Levin K.');
    await page.getByTestId('alarm.add').click();
    await page.getByTestId('alarm.add.search').fill('leo kel');
    await expect(page.getByTestId('alarm.add.row')).toContainText('3./4. Klasse, Spielhausen');
    await shot('UJ-09.S84', 'AssemblyPoint');
    await page.getByTestId('alarm.add.there').click();
    await expect(isThere(petra, 'Leo K.')).toHaveCount(1);
    for (const p of [page, petra, lukas]) await expect(p.getByTestId('alarm.open')).toHaveText(String(all - 2));
    await shot('UJ-09.S84', 'AssemblyPoint');

    // Everybody but Julia.
    await tickTheRest(petra, server, alarmId(page), ['Julia Widmer']);
    for (const p of [page, petra, lukas]) {
      await expect(p.getByTestId('alarm.open')).toHaveText('1');
      await expect(p.getByTestId('alarm.split')).toHaveText('1 Kind');
      await expect(p.getByTestId('alarm.missing.person')).toContainText('Julia W.');
    }

    // Karin ends it: the page names Julia and needs to know who was told.
    await server.clock.set(tapsAt('14:16'));
    await karin.getByTestId('alarm.bar').click();
    await karin.getByTestId('alarm.end').click();
    await expect(karin.getByTestId('alarm.end.title')).toHaveText('Beenden, 1 Kind fehlt');
    await expect(karin.getByTestId('alarm.end.names')).toContainText('Julia Widmer, 5./6. Klasse');
    await karin.getByTestId('alarm.end.yes').click();
    await expect(karin.getByTestId('alarm.end.wrong')).toHaveText('Bitte sag, wem es gemeldet wurde.');
    await karin.getByTestId('alarm.end.told').fill('Einsatzleitung Feuerwehr');
    await shot('UJ-09.S84', 'AssemblyPoint', karin);
    await karin.getByTestId('alarm.end.yes').click();
    await expect(karin.getByTestId('alarm.ended')).toHaveText('Ernstfall in Lernwil beendet');
    await expect(karin.getByTestId('alarm.ended.missing')).toHaveText('1 Kind fehlt');
    await expect(karin.getByTestId('alarm.ended.told')).toHaveText('Gemeldet an: Einsatzleitung Feuerwehr');
    await expect(petra.getByTestId('alarm.ended')).toHaveText('Ernstfall in Lernwil beendet');

    // Who was told of it hears of the end, with how many are missing and no name.
    await petra.goto('/notifications');
    const notices = petra.getByTestId('shell.main');
    await expect(notices).toContainText('Ernstfall in Lernwil beendet: 1 Kind fehlt.');
    await expect(notices).toContainText('Ernstfall in Lernwil seit 14:05.');
    await expect(notices).not.toContainText('Julia');
    await shot('UJ-09.S84', 'Notifications', petra);

    // The log: who started, who ticked whom, who ended, and the numbers.
    await karin.getByTestId('alarm.toLog').click();
    await expect(karin.getByTestId('alarm.log.title')).toHaveText('Ernstfall in Lernwil');
    await expect(karin.getByTestId('alarm.log.over')).toHaveText('12.01.2027, 14:05 bis 14:16, 11 Minuten');
    await expect(karin.getByTestId('alarm.log.started')).toHaveText('Claudia Schmid, 14:05, als Ernstfall');
    await expect(karin.getByTestId('alarm.log.ended')).toHaveText(
      'Karin Tobler, 14:16, Gemeldet an: Einsatzleitung Feuerwehr',
    );
    await expect(karin.getByTestId('alarm.log.expected')).toHaveText(String(all));
    await expect(karin.getByTestId('alarm.log.notHere')).toHaveText('1');
    await expect(karin.getByTestId('alarm.log.added')).toHaveText('1');
    await expect(karin.getByTestId('alarm.log.missed')).toContainText('Julia Widmer, 5./6. Klasse');
    const lines = karin.getByTestId('alarm.log.line');
    await expect(lines.filter({ hasText: 'Mia R. da, von Petra Lang' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'Mia R. da, von Lukas Meier' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'Kevin I. zurückgenommen, von Petra Lang' })).toHaveCount(1);
    await shot('UJ-09.S84', 'AssemblyPoint', karin);
  });
});
