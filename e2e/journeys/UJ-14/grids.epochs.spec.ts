import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';

// UJ-14.S26: a teacher offers on the time grid of a site and level (slice 2D.10, feature epochs, boards
// OfferingEdit, Modules and TeacherWeek; REQ-CUST-ACAD-038, ADR-27). Lukas uses the session the setup project signed
// in for real (useSession); the grids of UJ-17.S69 and the offering of UJ-14.S25 are written by the school admin.
// The day is 2026-12-01: the Epoch 3 enrolment window is open.

const catalog = CatalogServiceDefinition;
const spielhausen = seed.grids.grids[0]!;
const WERKEN = 'Werken';
const HOLZ = 'Holzwerkstatt III';

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

test.describe('UJ-14 offering on a time grid', () => {
  test('Werken is offered on Mittelstufe Spielhausen in the first window of Thursday; Start draws the Standardraster and switches @UJ-14.S26 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-12-01T09:00:00+01:00');
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await useSession(page, 'lukas');
    const ids = await withRpc(office, server, async (admin) => {
      const grids = await setUpGrids(admin);
      const epoch3 = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      // Holzwerkstatt III of UJ-14.S25: released on the Standardraster with its own time.
      await offer(admin, await moduleId(admin, HOLZ), 'Lukas Meier', {
        epochId: epoch3,
        weekday: 4,
        ownStart: '13:45',
        ownEnd: '15:15',
      });
      return grids;
    });
    await withRpc(page, server, (rpc) => createModule(rpc, WERKEN, 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10));

    // Meine Module, Werken, Anbieten: the three grids, the Standardraster preselected.
    await page.getByTestId('shell.nav.modules').click();
    await card(page, WERKEN).getByTestId('modules.card.offer').click();
    await expect(page.getByTestId('offeringEdit.epoch').locator('option:checked')).toContainText('Epoche 3');
    const grid = page.getByTestId('offeringEdit.timeGrid');
    await expect(grid.locator('option')).toHaveText([
      seed.grids.defaultName,
      seed.grids.grids[1]!.name,
      spielhausen.name,
    ]);
    await expect(grid.locator('option:checked')).toHaveText(seed.grids.defaultName);

    // Mittelstufe Spielhausen: its three windows per day; the first of Thursday, in the Werkraum at Spielhausen.
    await grid.selectOption({ label: spielhausen.name });
    await expect(page.getByTestId('offeringEdit.cell.4.3')).toBeVisible();
    await expect(page.getByTestId('offeringEdit.cell.4.4')).toHaveCount(0);
    await page.getByTestId('offeringEdit.cell.4.1').click();
    await expect(page.getByTestId('offeringEdit.slot')).toHaveText(
      `Do ${spielhausen.windows[0]!.start}–${spielhausen.windows[0]!.end}`,
    );
    await page.getByTestId('offeringEdit.room').selectOption({ label: seed.grids.secondSiteRooms[0]!.name });
    await shot('UJ-14.S26', 'OfferingEdit');
    await page.getByTestId('offeringEdit.release').click();
    const done = page.getByTestId('offeringEdit.released');
    await expect(done).toContainText('Schülerinnen und Schüler können sich einschreiben.');
    await expect(done.getByTestId('offeringEdit.released.time')).toHaveText(
      `Do ${spielhausen.windows[0]!.start}–${spielhausen.windows[0]!.end}`,
    );

    // Meine Module names the grid after the time.
    await page.getByTestId('offeringEdit.toModules').click();
    await expect(card(page, WERKEN).getByTestId('modules.card.time')).toHaveText(
      `Do ${spielhausen.windows[0]!.start}–${spielhausen.windows[0]!.end} · ${spielhausen.name}`,
    );
    await shot('UJ-14.S26', 'Modules');

    // The copy for Epoch 4 keeps the grid and the window.
    const copied = await withRpc(page, server, async (rpc) => {
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const source = mine.offerings.find((o) => o.moduleTitle === WERKEN)!;
      const epoch4 = mine.epochs.find((e) => e.number === 4)!;
      const made = await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.copyOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: source.id,
          epochId: epoch4.id,
        }),
      );
      return made.offering!;
    });
    expect([copied.fields!.gridId, copied.fields!.firstWindow, copied.gridName]).toEqual([
      ids[spielhausen.name],
      1,
      spielhausen.name,
    ]);

    // Start of Epoch 3 (the first day of its weeks): one offering on each grid, so the Standardraster is drawn.
    await server.clock.set(`${seed.epochs[2]!.firstDay}T09:00:00+01:00`);
    await server.quiesce();
    await page.goto('/');
    await expect(page.getByTestId('week.over')).toContainText('Epoche 3');
    const switcher = page.getByTestId('week.grid');
    await expect(switcher.locator('option')).toHaveText([
      seed.grids.defaultName,
      seed.grids.grids[1]!.name,
      spielhausen.name,
    ]);
    await expect(switcher.locator('option:checked')).toHaveText(seed.grids.defaultName);
    await switcher.selectOption({ label: spielhausen.name });
    const cell = (window: number) => page.locator(`[data-e2e="week.cell"][data-day="4"][data-window="${window}"]`);
    await expect(cell(1).getByTestId('week.cell.title')).toHaveText(WERKEN);
    // Holzwerkstatt III (own time, Standardraster) stands in the third window with its real times.
    await expect(cell(3).getByTestId('week.cell.title')).toHaveText(HOLZ);
    await expect(cell(3).getByTestId('week.cell.meta')).toContainText('13:45–15:15');
    await shot('UJ-14.S26', 'TeacherWeek');
  });
});
