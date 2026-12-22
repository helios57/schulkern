import { expect, test } from '../../fixtures';
import { JONAS, coachWorld } from '../../fixtures/coach';
import { NOT_DONE, UPGRADED, chooseStatus, closingWeek, enter, entry, record } from '../../fixtures/completions';
import { onTheDay, signedIn } from '../../fixtures/evaluation';
import { reportRow, tileOf } from '../../fixtures/reports';
import { noticeCount } from '../../fixtures/weekplans';

// UJ-16.S22 (slice 2G.1, feature epochs, boards TeacherModule, Completions and Reports; REQ-CUST-ACAD-018, -019): Jonas Flury did not
// complete Holzwerkstatt II (2 WS) on 2026-12-15; the upgrade of 2026-12-17 makes its hours count, live in his list and his report.

test.describe('UJ-16 an upgrade after Nicht abgeschlossen', () => {
  test('Upgrade 1 with 70 %: Jonas’ list and his report read Abgeschlossen mit Upgrade live, the 2 WS count, nobody is told @UJ-16.S22', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const holz = w.world.offerings['holz']!;
    await closingWeek(server, w.office);
    await onTheDay(server, '2026-12-15T09:00:00+01:00');
    await record(w.lukas, server, holz, [
      entry(w.studentIds.jonas, NOT_DONE, {
        testsPercent: 45,
        requiredPercent: 60,
        assessedOn: { year: 2026, month: 12, day: 15 },
      }),
    ]);
    await onTheDay(server, '2026-12-17T10:00:00+01:00');
    const jonas = await signedIn(newPage, server, mail, JONAS.email);
    const list = await signedIn(newPage, server, mail, JONAS.email);
    await list.goto('/plan/completions');
    const inList = list.getByTestId('cp.row').filter({ hasText: 'Holzwerkstatt II' });
    await expect(inList.getByTestId('cp.row.state')).toHaveText('Nicht abgeschlossen');
    await jonas.goto('/plan/report');
    const row = reportRow(jonas, 'Holzwerkstatt II');
    await expect(row.getByTestId('rp.row.status')).toHaveText('Nicht abgeschlossen');
    await expect(tileOf(jonas, 'completed').getByTestId('rp.tile.value')).toHaveText('0');
    const before = { jonas: await noticeCount(jonas, server), lukas: await noticeCount(w.lukas, server) };

    await w.lukas.goto(`/modules/offering/${holz}?tab=completion`);
    const sheet = w.lukas.getByTestId('cmp.row').filter({ hasText: JONAS.name });
    await sheet.getByTestId('cmp.sheet').click();
    await sheet.getByTestId('cmp.upgrade.add').click();
    await enter(sheet.getByTestId('cmp.upgrade.on'), '2026-12-17');
    await enter(sheet.getByTestId('cmp.upgrade.pct'), '70');
    await chooseStatus(sheet, UPGRADED);
    await expect(sheet.getByTestId('cmp.row.saved')).toBeVisible();
    await expect(sheet.getByTestId('cmp.state')).toHaveText('Abgeschlossen mit Upgrade');
    await shot('UJ-16.S22', 'TeacherModule', w.lukas);

    // Without a reload.
    await expect(inList.getByTestId('cp.row.state')).toHaveText('Abgeschlossen mit Upgrade');
    await inList.getByTestId('cp.row.open').click();
    await expect(list.getByTestId('cp.sheet.upgrade-1')).toHaveText('17.12.2026 · 70 %');
    await shot('UJ-16.S22', 'Completions', list);
    await expect(row.getByTestId('rp.row.status')).toHaveText('Abgeschlossen mit Upgrade');
    await expect(tileOf(jonas, 'completed').getByTestId('rp.tile.value')).toHaveText('2');
    await shot('UJ-16.S22', 'Reports', jonas);

    await server.quiesce();
    expect(await noticeCount(jonas, server)).toBe(before.jonas);
    expect(await noticeCount(w.lukas, server)).toBe(before.lukas);
  });
});
