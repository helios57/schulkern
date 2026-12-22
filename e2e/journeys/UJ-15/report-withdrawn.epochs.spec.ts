import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { onTheDay } from '../../fixtures/evaluation';
import { useSession } from '../../fixtures/login';
import { noraNow, reportRow, reportWorld, tileOf } from '../../fixtures/reports';
import { askToRemove, enrolmentIn } from '../../fixtures/requests';
import { createModule, offer } from '../../fixtures/warnings';
import { enrolFor, weekCell } from '../../fixtures/week';

// UJ-15.E11 (slice 2G.1, feature epochs, boards MyWeek, CoachPlans and Reports; REQ-CUST-ACAD-012, -019): Nora also holds Schulband (1
// WS, Thu W1, in the window of Naturlehre: Wasser · G1), asks to be removed on 2026-11-10 while Epoch 2 runs, and her coach approves it:
// the report lists it as withdrawn and counts it nowhere.

const plans = PlanServiceDefinition;

test.describe('UJ-15 a module withdrawn while the epoch runs', () => {
  test('Schulband stays in the plan until Lukas approves; the report reads Abgebrochen · 1 WS and 20,5 WS enrolled @UJ-15.E11', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    let schulband = '';
    await reportWorld(server, mail, newPage, {
      before: (w) =>
        withRpc(w.office, server, async (admin) => {
          const module = await createModule(admin, 'Schulband', 'Musik', ModuleKind.MODULE_KIND_GUIDED, 10);
          schulband = await offer(admin, module, 'Miriam Hofer', {
            epochId: w.world.epoch,
            weekday: 4,
            firstWindow: 1,
            lastWindow: 1,
          });
          await enrolFor(admin, w.studentIds.nora, schulband);
          const plan = await firstValueFrom(
            admin.transport.request(plans, plans.methods.getPlan, {
              studentId: w.studentIds.nora,
              epochId: w.world.epoch,
            }),
          );
          expect(plan.plan!.totalTenths).toBe(215);
        }),
      running: async (w) => {
        await onTheDay(server, '2026-11-10T09:00:00+01:00');
        const nora = await noraNow(newPage, server, mail);
        await nora.goto('/');
        const slot = weekCell(nora, 4, 1);
        const both = slot.getByTestId('week.cell.doubled');
        await expect(slot.getByTestId('week.cell.title')).toHaveText(['Naturlehre: Wasser · G1', 'Schulband']);
        await expect(both).toHaveText([
          'Zeitfenster doppelt belegt: Schulband',
          'Zeitfenster doppelt belegt: Naturlehre: Wasser · G1',
        ]);

        // Her request removes nothing.
        const enrolment = await enrolmentIn(nora, server, '', schulband, w.world.epoch);
        await askToRemove(nora, server, '', enrolment!.id, 'Die Proben passen nicht.');
        await expect(both).toHaveCount(2);

        const lukas = await newPage();
        await useSession(lukas, 'lukas');
        await lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${w.world.epoch}`);
        const asked = lukas.getByTestId('request.card').filter({ hasText: 'Schulband' });
        await expect(asked).toHaveCount(1);
        await asked.getByTestId('request.reason').fill('Im Coaching besprochen.');
        await asked.getByTestId('request.approve').click();
        await expect(asked).toHaveCount(0);
        await shot('UJ-15.E11', 'CoachPlans', lukas);

        // Live in her week: only Naturlehre, without the mark of two modules at once; she is told who decided and why.
        await expect(slot.getByTestId('week.cell.title')).toHaveText(['Naturlehre: Wasser · G1']);
        await expect(both).toHaveCount(0);
        await shot('UJ-15.E11', 'MyWeek', nora);
        expect((await noticeTexts(nora)).some((t) => t.includes('«Schulband»') && t.includes('Im Coaching'))).toBe(
          true,
        );
      },
    });
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await expect(tileOf(nora, 'enrolled').getByTestId('rp.tile.value')).toHaveText('20,5');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.value')).toHaveText('19');
    await expect(tileOf(nora, 'modules').getByTestId('rp.tile.unit')).toHaveText('von 14');
    await expect(reportRow(nora, 'Schulband')).toHaveCount(0);
    const gone = nora.getByTestId('rp.uncounted.row').filter({ hasText: 'Schulband' });
    await expect(gone.getByTestId('rp.uncounted.chip')).toHaveText('Abgebrochen · 1 WS');
    await expect(gone.getByTestId('rp.uncounted.text')).toHaveText(
      'Am 10.11.2026 abgemeldet, angenommen von Lukas Meier. Ohne Abschlussblatt.',
    );
    await shot('UJ-15.E11', 'Reports', nora);
    await nora.goto('/plan/completions');
    await expect(nora.getByTestId('cp.row')).toHaveCount(14);
    await expect(nora.getByTestId('cp.row').filter({ hasText: 'Schulband' })).toHaveCount(0);
  });
});
