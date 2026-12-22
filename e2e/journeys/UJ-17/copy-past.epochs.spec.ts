import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import { setUpArten } from '../../fixtures/kinds';
import { useSession } from '../../fixtures/login';
import { changeModule, heldWithoutATime } from '../../fixtures/past-offering';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';

// UJ-17.E97: copying the offerings of an epoch when one of them was held without a fixed time and its module has become an Angebot
// since (feature epochs, board Epochs; REQ-CUST-ACAD-007), and the Art a copy takes over (REQ-CUST-ACAD-039). The school admin Karin (UP-09) uses the session of the setup project.

test('Epoch 1 copied into Epoch 3: two drafts, Holzwerkstatt III is left out and named with the reason @UJ-17.E97', async ({
  page,
  server,
  shot,
}) => {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const { source, target } = await withRpc(page, server, async (admin) => {
    const epochId = (await epochOf(admin, 1)).id;
    await setUpArten(admin, await setUpGrids(admin));
    const toepfern = await moduleId(admin, 'Töpfern');
    await changeModule(admin, toepfern, { typeLabel: 'Werkstatt' });
    const slot = (weekday: number) => ({ epochId, weekday, firstWindow: 1, lastWindow: 1 });
    await offer(admin, toepfern, 'Ruth Ammann', slot(2));
    await offer(admin, await moduleId(admin, 'Theater'), 'Daniel Ryser', slot(4));
    await heldWithoutATime(admin, server);
    await changeModule(admin, toepfern, { typeLabel: 'Input' });
    return { source: epochId, target: (await epochOf(admin, 3)).id };
  });
  await page.goto(`/modules/epochs?epoch=${target}`);
  await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 3 bearbeiten');
  await expect(page.getByTestId('epochs.copy.source').locator('option')).toHaveText(['Epoche 1 · 3 Angebote']);
  await page.getByTestId('epochs.copy.go').click();
  await expect(page.getByTestId('epochs.copy.status')).toHaveText(
    '2 Angebote aus Epoche 1 als Entwürfe nach Epoche 3 kopiert.',
  );
  await expect(page.getByTestId('epochs.copy.left')).toContainText(
    'Nicht kopiert, weil sie keine feste Zeit hatten und ein Modul der Modulform «Angebot» eine braucht. Biete sie in der neuen Epoche mit einer Zeit an:',
  );
  await expect(page.getByTestId('epochs.copy.left.row')).toHaveText(['Holzwerkstatt III (Lukas Meier)']);
  await expect(page.getByTestId('epochs.row').nth(2).getByTestId('epochs.row.offerings')).toHaveText('2');
  await shot('UJ-17.E97', 'Epochs');

  // The copy takes the module's Art of today; the offering of the ended epoch keeps the one it was held with.
  const artOfToepfern = (epochId: string) =>
    withRpc(page, server, async (rpc) => {
      const catalog = CatalogServiceDefinition;
      const list = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.listEpochOfferings, { epochId, applyScope: false }),
      );
      return list.offerings.find((o) => o.moduleTitle === 'Töpfern')!.typeLabel;
    });
  expect([await artOfToepfern(source), await artOfToepfern(target)]).toEqual(['Werkstatt', 'Input']);
});
