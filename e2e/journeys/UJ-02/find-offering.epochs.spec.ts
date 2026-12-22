import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { SCOPE_DAY, offeringRows, picked, scopeWorld } from '../../fixtures/scope';
import { seed } from '../../fixtures/seed';
import { moduleId, offer } from '../../fixtures/warnings';

// UJ-02.S108 (#428, feature epochs, board Catalog; REQ-CUST-ACAD-049): the list of an epoch finds every offering the timetable shows.

const MP = seed.grids.grids[0]!.name;
const DEFAULT = seed.grids.defaultName;

test.describe('UJ-02 finding an offering', () => {
  test('Lukas finds Holzwerkstatt I in another time grid, in the list as in the timetable, and opens it to edit @UJ-02.S108 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(SCOPE_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, async (rpc) => {
      const world = await scopeWorld(rpc);
      await offer(rpc, await moduleId(rpc, 'Holzwerkstatt I'), 'Lukas Meier', {
        epochId: world.epochId,
        weekday: 3,
        firstWindow: 1,
        lastWindow: 1,
        gridId: world.grids[DEFAULT],
      });
    });
    await useSession(page, 'lukas');

    // The list opens on the grid of his class; his own offering stands on another one.
    await page.goto('/modules/catalog');
    await expect(picked(page, 'grid')).toHaveText(MP);
    await expect(offeringRows(page)).toHaveText(['Velo-Werkstatt']);
    await page.getByTestId('catalog.search').fill('holzwerk');
    await expect(offeringRows(page)).toHaveText(['Holzwerkstatt I']);
    await expect(page.getByTestId('catalog.row.grid')).toHaveText(`Zeitraster: ${DEFAULT}`);
    await expect(page.getByTestId('catalog.count')).toHaveText('1 Treffer von 6 Angeboten in Epoche 3');
    await expect(page.getByTestId('catalog.row.edit')).toBeVisible();
    await shot('UJ-02.S108', 'Catalog');

    // Every title the timetable of a grid shows, the list of the same grid shows too: the grid picked in one is the grid of the other.
    await page.getByTestId('catalog.search').fill('');
    await page.getByTestId('catalog.view.timetable').click();
    await page.getByTestId('timetable.grid').selectOption({ label: DEFAULT });
    await expect(page.getByTestId('timetable.grid').locator('option:checked')).toHaveText(DEFAULT);
    await expect(page.getByTestId('timetable.slot.title').filter({ hasText: 'Holzwerkstatt I' })).toHaveCount(1);
    await page.getByTestId('catalog.view.list').click();
    await expect(picked(page, 'grid')).toHaveText(DEFAULT);
    await expect(offeringRows(page)).toHaveText(['Holzwerkstatt I', 'Schulgarten']);
    await page.getByTestId('catalog.row.edit').click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
    await expect(page.getByRole('main')).toContainText('Holzwerkstatt I');
  });
});
