import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { coachWorld } from '../../fixtures/coach';
import { confirmPlan } from '../../fixtures/deputy';
import { setUpGrids } from '../../fixtures/grids';
import { ANGEBOTE, saveArten } from '../../fixtures/kinds';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { HOLIDAYS, heldWithoutATime } from '../../fixtures/past-offering';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, moduleId, myPlan, offer } from '../../fixtures/warnings';

// UJ-14.E36, E37, E38: a Modulform that takes weekly hours from a confirmed plan, an Art the school renamed while the form was open,
// and the copy of an offering held without a fixed time (feature epochs, boards ModuleEdit, Modules and OfferingEdit; REQ-CUST-ACAD-007, -039, ADR-23).

const catalog = CatalogServiceDefinition;

/** Opens the form of a module from its address. */
async function openModule(page: Page, id: string): Promise<void> {
  await page.goto(`/modules/${id}`);
  await expect(page.getByTestId('moduleEdit.title')).not.toHaveValue('');
}

test.describe('UJ-14 a changed Modulform and a renamed Art', () => {
  test('Holzwerkstatt II becomes an Angebot: held back while a confirmed plan counts it, told with the reason, Epoch 1 stays @UJ-14.E36', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const epoch2 = w.world.epoch;
    const { module, past } = await withRpc(w.office, server, async (admin) => {
      const module = await moduleId(admin, 'Holzwerkstatt II');
      const past = await offer(admin, module, 'Lukas Meier', {
        epochId: (await epochOf(admin, 1)).id,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 5,
      });
      return { module, past };
    });
    expect(await withRpc(w.lukas, server, (rpc) => confirmPlan(rpc, w.studentIds.nora, epoch2))).toBe('ok');
    // The autumn holidays: Epoch 1 is over, Epoch 2 is ahead.
    await server.clock.set(HOLIDAYS);
    await server.quiesce();
    await w.nora.goto('/plan');
    const plan = () => withRpc(w.nora, server, (rpc) => myPlan(rpc, epoch2));
    const before = await plan();
    expect(before.state).toBe(PlanState.PLAN_STATE_CONFIRMED);

    await openModule(w.lukas, module);
    await w.lukas.getByTestId('moduleEdit.kind').selectOption({ label: 'Angebot' });
    await w.lukas.getByTestId('moduleEdit.save').click();
    await expect(w.lukas.getByTestId('moduleEdit.loss.text')).toHaveText(
      'Noch nicht gespeichert: Ein bestätigter Plan verliert die Wochenstunden dieses Moduls. Sie, ihre Eltern und Coachs erhalten eine Mitteilung. Vergangene Epochen bleiben, wie sie waren.',
    );
    await expect(w.lukas.getByTestId('moduleEdit.save')).toHaveText('Trotzdem speichern');
    await expect(w.lukas.getByText('Ohne Begründung wird nicht gespeichert.')).toBeVisible();
    await shot('UJ-14.E36', 'ModuleEdit', w.lukas);
    expect((await plan()).totalTenths).toBe(before.totalTenths);

    await w.lukas.getByTestId('moduleEdit.loss.reason').fill('Das Werken zählt neu als Angebot.');
    await w.lukas.getByTestId('moduleEdit.save').click();
    await expect(w.lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await expect(w.lukas.getByTestId('moduleEdit.loss')).toHaveCount(0);
    await server.quiesce();
    const after = await plan();
    expect([after.state, after.totalTenths]).toEqual([PlanState.PLAN_STATE_CONFIRMED, before.totalTenths - 20]);

    const text =
      '«Holzwerkstatt II» zählt in Epoche 2 keine Wochenstunden mehr (bisher 2 WS). Der bestätigte Plan bleibt gültig.';
    const told = (p: Page) => p.getByTestId('notifications.entry.what').filter({ hasText: 'keine Wochenstunden' });
    for (const p of [w.nora, w.mirjam!]) {
      await p.goto('/notifications');
      await expect(told(p)).toHaveText([text]);
    }
    await shot('UJ-14.E36', 'Notifications', w.nora);
    await w.lukas.goto('/notifications');
    await expect(
      w.lukas.getByTestId('notifications.entry').or(w.lukas.getByTestId('notifications.empty')).first(),
    ).toBeVisible();
    await expect(told(w.lukas)).toHaveCount(0);

    // Epoch 1 stays as it was held.
    const lived = await withRpc(w.lukas, server, (rpc) =>
      firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: past })),
    );
    expect([lived.offering!.moduleKind, lived.offering!.workloadTenths]).toEqual([ModuleKind.MODULE_KIND_GUIDED, 20]);
  });

  test('the Art Kochen is renamed while the form is open: the field says so, the list is new, the text stays @UJ-14.E37', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await useSession(page, 'lukas');
    const world = await withRpc(office, server, async (admin) => {
      const grid = (await setUpGrids(admin))[seed.grids.grids[0]!.name]!;
      return { grid, arten: await saveArten(admin, grid, ANGEBOTE) };
    });
    const tanzen = await withRpc(page, server, (rpc) =>
      createModule(rpc, 'Tanzen', '', ModuleKind.MODULE_KIND_OFFER, 0),
    );
    await openModule(page, tanzen);
    const art = page.getByTestId('moduleEdit.art');
    await art.selectOption({ label: 'Kochen' });
    await withRpc(office, server, (admin) =>
      firstValueFrom(
        admin.transport.request(catalog, catalog.methods.saveOfferingTypes, {
          idempotencyKey: crypto.randomUUID(),
          gridId: world.grid,
          opened: [],
          types: ANGEBOTE.map((t) => ({
            id: world.arten[t.label]!,
            gridId: world.grid,
            label: t.label === 'Kochen' ? 'Küche' : t.label,
            kind: t.kind,
            colour: t.colour,
            uses: 0,
          })),
        }),
      ),
    );
    const description = 'Wir tanzen und kochen.';
    await page.getByTestId('moduleEdit.description').fill(description);
    await page.getByTestId('moduleEdit.save').click();
    await expect(
      page.getByText(
        'Nicht gespeichert: Die Art «Kochen» gibt es für diese Modulform nicht mehr. Wähle eine andere; alles andere bleibt, wie du es eingegeben hast.',
      ),
    ).toBeVisible();
    await expect(page.getByTestId('moduleEdit.failed')).toHaveCount(0);
    await expect(page.getByTestId('moduleEdit.description')).toHaveValue(description);
    await shot('UJ-14.E37', 'ModuleEdit');
    await art.selectOption({ label: 'Küche' });
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await page.reload();
    await expect(page.getByTestId('moduleEdit.description')).toHaveValue(description);
    await expect(art.locator('option:checked')).toHaveText('Küche');
  });

  test('Holzwerkstatt III of Epoch 1 had no fixed time and is an Angebot now: the copy says why, the other way takes a time @UJ-14.E38', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await useSession(page, 'lukas');
    await withRpc(office, server, (admin) => heldWithoutATime(admin, server));
    await page.goto('/modules');
    const card = page
      .getByTestId('modules.card')
      .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt III', { exact: true }) });
    await card.getByTestId('modules.card.copy').click();
    await expect(page.getByTestId('modules.failed')).toHaveText(
      'Nicht übernommen: «Holzwerkstatt III» hatte in Epoche 1 keine feste Zeit, und die Modulform «Angebot» braucht eine. Wähle «Mit anderer Zeit anbieten» und gib ihm eine Zeit.',
    );
    await expect(page.getByTestId('modules.toast')).toHaveCount(0);
    await shot('UJ-14.E38', 'Modules');

    await card.getByTestId('modules.card.copyOther').click();
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 3');
    await expect(page.getByTestId('offeringEdit.noFixedTime')).toHaveCount(0);
    await page.getByTestId('offeringEdit.cell.1.1').click();
    await shot('UJ-14.E38', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveDraft').click();
    await expect(page.getByTestId('offeringEdit.status')).toContainText('Als Entwurf gespeichert.');
    await page.goto('/modules');
    await expect(card.getByTestId('modules.card.time')).toHaveText('Mo 08:30–09:30');
  });
});
