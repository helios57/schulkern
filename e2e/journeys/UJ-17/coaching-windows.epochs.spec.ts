import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { coachingOf } from '../../fixtures/coaching';
import { gridId, setUpGrids } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-17.S150 (slice 2F.30, wishes #465 and #467, feature epochs, board TimeWindows; REQ-CUST-ACAD-054): windows only for coaching beside
// those of the grid, and the colour of the coaching cards.

test('a window over noon and a colour for the Standardraster: a wrong time is named, both are there after a reload, other grids have none @UJ-17.S150 @phone', async ({
  page,
  server,
  shot,
}) => {
  await server.clock.set('2026-10-05T09:00:00+02:00');
  await server.quiesce();
  await useSession(page, 'karin');
  await withRpc(page, server, setUpGrids);
  await server.quiesce();
  const pick = async (name: string) => {
    await page.goto('/settings/time-windows');
    await page.getByTestId('tw.grid.select').selectOption({ label: name });
  };
  await pick(seed.grids.defaultName);
  await page.getByTestId('coaching.enabled').check();
  await page
    .locator('[data-e2e="coaching.day"][aria-label="Dienstag"]')
    .getByTestId('coaching.window')
    .filter({ hasText: 'Zeitfenster 3' })
    .getByRole('checkbox')
    .check();
  const row = page.getByTestId('coaching.own.row');
  const fill = async (n: number, day: string, from: string, to: string) => {
    await page.getByTestId('coaching.own.add').click();
    await expect(row).toHaveCount(n + 1);
    await row.nth(n).getByTestId('coaching.own.day').selectOption({ label: day });
    await row.nth(n).getByTestId('coaching.own.from').fill(from);
    await row.nth(n).getByTestId('coaching.own.to').fill(to);
  };
  await fill(0, 'Dienstag', '12:15', '12:45');
  await fill(1, 'Donnerstag', '13:00', '12:30');
  await page.getByTestId('coaching.colour').nth(9).click();
  await expect(page.getByTestId('coaching.colour.name')).not.toHaveText('Keine Farbe');
  const colour = await page.getByTestId('coaching.colour.name').textContent();
  await page.getByTestId('coaching.save').click();
  await expect(page.getByTestId('coaching.own.error')).toHaveText(
    'Jedes Fenster braucht eine Zeit von–bis, Beginn vor Ende, und jede Zeit nur einmal.',
  );
  await withRpc(page, server, async (rpc) => {
    expect((await coachingOf(rpc, await gridId(rpc, seed.grids.defaultName))).ownWindows).toEqual([]);
  });
  await shot('UJ-17.S150', 'TimeWindows');
  await row.nth(1).getByTestId('coaching.own.remove').click();
  await page.getByTestId('coaching.save').click();
  await expect(page.getByTestId('coaching.note')).toHaveText('Gespeichert um 09:00');

  await pick(seed.grids.defaultName);
  await expect(row).toHaveCount(1);
  await expect(row.getByTestId('coaching.own.day')).toHaveValue('2');
  await expect(row.getByTestId('coaching.own.from')).toHaveValue('12:15');
  await expect(row.getByTestId('coaching.own.to')).toHaveValue('12:45');
  await expect(page.getByTestId('coaching.colour').nth(9)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('coaching.colour.name')).toHaveText(colour!);
  await shot('UJ-17.S150', 'TimeWindows');
  expect(await newestAudit(page)).toContain('12:15');
  await pick(seed.grids.grids[0]!.name);
  await page.getByTestId('coaching.enabled').check();
  await expect(row).toHaveCount(0);
  await expect(page.getByTestId('coaching.colour').first()).toHaveAttribute('aria-pressed', 'true');
});
