import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { tuesdayAt } from '../../fixtures/attendance';
import { withRpc } from '../../fixtures/catalog';
import { childId } from '../../fixtures/half-days';
import { useSession } from '../../fixtures/login';
import { twoSites } from '../../fixtures/staff-plan';
import { createModule, epochOf, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';

// UJ-09.S93: a child at the other site (slice 7B.3; REQ-CUST-SAFE-013, board AttendanceList). It needs the features safety and epochs. Leo Keller of
// Spielhausen has a module in the workshop of Lernwil on Tuesday from 13:30 to 15:00.

const svc = SettingsServiceDefinition;

test.describe('UJ-09 a child at the other site', () => {
  test('Leo stands on the list of Lernwil while his module lasts, and in Spielhausen under Unterwegs @UJ-09.S93 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await twoSites(page, server);
    await withRpc(page, server, async (rpc) => {
      const settings = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
      const lernwil = settings.sites.find((s) => s.name === 'Lernwil')!.id;
      const room = settings.rooms.find((r) => r.siteId === lernwil)!.id;
      const module = await createModule(rpc, 'Velowerkstatt', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const offering = await offer(rpc, module, 'Simon Hunziker', {
        epochId: (await epochOf(rpc, 3)).id,
        weekday: 2,
        ownStart: '13:30',
        ownEnd: '15:00',
        roomId: room,
      });
      await enrolFor(rpc, await childId(rpc, 'Leo Keller'), offering);
    });
    await server.clock.set(tuesdayAt('14:00'));
    await page.goto('/attendance');
    const leo = page.getByTestId('attendance.person').filter({ hasText: 'Leo K.' });
    await page.getByTestId('attendance.site').selectOption('Lernwil');
    await expect(leo).toHaveText(/Leo K\.\s*bis 15:00/);
    await shot('UJ-09.S93', 'AttendanceList');
    await page.getByTestId('attendance.site').selectOption('Spielhausen');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Spielhausen, Dienstag, 12.01.2027, Nachmittag');
    await expect(page.getByTestId('attendance.beside.away')).toContainText('Leo K.');
    await expect(page.getByTestId('attendance.beside.away')).toContainText('in Lernwil bis 15:00');
    await expect(leo).toHaveCount(0);
    const away = await page.getByTestId('attendance.person').count();
    await expect(page.getByTestId('attendance.all')).toHaveText(`${away} Personen`);
    await shot('UJ-09.S93', 'AttendanceList');

    await server.clock.set(tuesdayAt('15:05'));
    await page.reload();
    await page.getByTestId('attendance.site').selectOption('Spielhausen');
    await expect(leo).toHaveCount(1);
    await expect(page.getByTestId('attendance.beside.away')).toHaveCount(0);
    await expect(page.getByTestId('attendance.all')).toHaveText(`${away + 1} Personen`);
  });
});
