import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-14.S11: a parallel group (slice 2B.1, feature epochs, boards OfferingEdit and Planner). Lukas
// (UP-04) released Holzwerkstatt I for Epoch 2 on Thu W4–W5; he offers a second group on Mon W2, the
// students find both in their windows. The day is the journey's, 2026-10-06.

const catalog = CatalogServiceDefinition;

test.describe('UJ-14 parallel groups', () => {
  test('Weitere Gruppe anbieten: the first group becomes G1, the new one G2; students see both in their windows @UJ-14.S11', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'lukas');
    const own = await rawRpc(page.request, server.url);
    try {
      const modules = await firstValueFrom(
        own.transport.request(ModuleServiceDefinition, ModuleServiceDefinition.methods.listMyModules, {
          archived: false,
        }),
      );
      const mine = await firstValueFrom(own.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const created = await firstValueFrom(
        own.transport.request(catalog, catalog.methods.createOffering, {
          idempotencyKey: crypto.randomUUID(),
          moduleId: modules.modules.find((m) => m.title === 'Holzwerkstatt I')!.id,
          teacherId: '',
          fields: OfferingFields.fromPartial({
            epochId: mine.epochs.find((e) => e.number === 2)!.id,
            weekday: 4,
            firstWindow: 4,
            lastWindow: 5,
          }),
        }),
      );
      await firstValueFrom(
        own.transport.request(catalog, catalog.methods.releaseOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: created.offering!.id,
          overrideReason: '',
        }),
      );
    } finally {
      own.close();
    }

    await page.getByTestId('shell.nav.modules').click();
    const holz = page
      .getByTestId('modules.card')
      .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt I', { exact: true }) });
    await expect(holz.getByTestId('modules.card.group')).toHaveText('Weitere Gruppe anbieten (G2)');
    await holz.getByTestId('modules.card.group').click();

    // The first group's windows are grey in the grid; Mon W2 is the new group's.
    await page.getByTestId('offeringEdit.more').click();
    await expect(page.getByTestId('offeringEdit.group')).toHaveValue('G2');
    await expect(page.getByTestId('offeringEdit.cell.4.4')).toHaveText('WER-001');
    await expect(page.getByTestId('offeringEdit.cell.4.4')).toHaveClass(/sk-slot--study/);
    await expect(page.getByTestId('offeringEdit.cell.4.5')).toHaveClass(/sk-slot--study/);
    await page.getByTestId('offeringEdit.cell.1.2').click();
    await shot('UJ-14.S11', 'OfferingEdit');
    await page.getByTestId('offeringEdit.release').click();
    await expect(page.getByTestId('offeringEdit.released')).toBeVisible();

    // Two offerings of one module: the first is now G1, the new one G2.
    await page.getByTestId('offeringEdit.back').click();
    await expect(holz.getByTestId('modules.card.time')).toHaveText(['G1 · Do 13:30–15:45', 'G2 · Mo 09:45–10:45']);

    // *Alle Module der Schule* names each offering of the epoch by weekday, time and group, one link per line.
    await page.getByTestId('modules.view.all').click();
    await chooseEpoch(page, 2);
    const row = page
      .getByTestId('modules.row')
      .filter({ has: page.getByTestId('modules.row.title').getByText('Holzwerkstatt I', { exact: true }) });
    const links = row.getByTestId('modules.row.people');
    await expect(links).toContainText(['Teilnehmende · Do 13:30 · Gruppe G1', 'Teilnehmende · Mo 09:45 · Gruppe G2']);
    const lines = await links.evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
    expect(new Set(lines).size).toBe(lines.length);
    await shot('UJ-14.S11', 'Modules');

    // Students see both groups in their windows.
    const student = await newPage();
    const office = await newPage();
    await useSession(office, 'karin');
    await noraAccepts(office, student, server, mail);
    await student.getByTestId('shell.nav.plan').click();
    const cellOf = (weekday: number, position: number) =>
      student.locator(`[data-e2e="plan.cell"][data-day="${weekday}"][data-window="${position}"]`);
    const tab = (weekday: number) => student.getByTestId('plan.day').nth(weekday - 1);
    await clickIfNarrow(tab(1));
    await expect(cellOf(1, 2).getByTestId('plan.option.title')).toHaveText(['Holzwerkstatt I · G2']);
    await clickIfNarrow(tab(4));
    await expect(cellOf(4, 4).getByTestId('plan.option.title')).toHaveText(['Holzwerkstatt I · G1']);
    await shot('UJ-14.S11', 'Planner', student);
  });
});
