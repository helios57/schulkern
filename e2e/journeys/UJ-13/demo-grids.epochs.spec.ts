import { expect, test } from '../../fixtures';
import { gradePick } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';

// UJ-13.S17: the public demo school has the levels Basisstufe, Mittelstufe and Oberstufe and, at both sites, a time grid of the
// Basisstufe and of the Mittelstufe with their windows of 45 minutes (wish #166, boards SettingsSchool and TimeWindows; REQ-CUST-ACAD-038,
// REQ-TECH-QA-012) and, for the OS classes, the grid of the Oberstufe (wish #217). The visitor picks the school admin on the demo start page; nothing is written. The values come from the seed.

const { demoLevels, demoGrids: blockGrids, demoUpper, defaultName, sites } = seed.grids;
const demoGrids = [...blockGrids, demoUpper];

test.describe('UJ-13 demo school levels and grids', () => {
  test.use({ demo: true });

  test('the demo has its levels and the five grids of its levels @UJ-13.S17', async ({ page, shot }) => {
    await page.goto('/demo');
    await page.getByTestId('auth.demo.pick-UP-09').click();
    await expect(page).toHaveURL('/overview');

    // Stufen: Basisstufe with the playgroup, Mittelstufe, Oberstufe.
    await page.getByTestId('shell.nav.settings').click();
    await expect(page).toHaveURL('/settings');
    const card = page.getByTestId('settings.levels');
    await expect(card.getByTestId('settings.levels.item.name')).toHaveText(demoLevels.map((l) => l.name));
    await expect(card.getByTestId('settings.levels.item.grades')).toHaveText(
      demoLevels.map((l) => (l.from === l.to ? gradePick(l.from) : `${gradePick(l.from)} bis ${gradePick(l.to)}`)),
    );
    await shot('UJ-13.S17', 'SettingsSchool');

    // Zeitfenster: the default grid, the grids of the levels and the second town's grid, each with its scope and windows.
    await page.getByTestId('settings.timeWindows').click();
    await expect(page).toHaveURL('/settings/time-windows');
    const select = page.getByTestId('tw.grid.select');
    await expect(select.locator('option')).toHaveText([defaultName, ...demoGrids.map((g) => g.name), sites[1]!.name]);
    for (const g of demoGrids) {
      await select.selectOption({ label: g.name });
      await expect(page.getByTestId('tw.grid.scope')).toHaveText(
        g === demoUpper ? new RegExp(`^${g.site} · ${g.level} · auch `) : `${g.site} · ${g.level}`,
      );
      await expect(page.getByTestId('tw.total')).toHaveText(
        `${g.monday.length * 3 + g.wednesday.length * 2} Zeitfenster pro Woche`,
      );
      await expect(page.getByTestId('tw.row').nth(0).getByTestId('tw.row.start')).toHaveValue(g.monday[0]!.start);
      await expect(page.getByTestId('tw.row').nth(0).getByTestId('tw.row.end')).toHaveValue(g.monday[0]!.end);
    }
    // Lernwil starts later than Spielhausen, and both have six windows on Monday; the Oberstufe has five every day.
    expect(demoGrids[0]!.monday[0]!.start > demoGrids[1]!.monday[0]!.start).toBe(true);
    expect(demoGrids.map((g) => g.monday.length)).toEqual([6, 6, 6, 6, 5]);
    expect(demoGrids.map((g) => g.wednesday.length)).toEqual([4, 4, 4, 4, 5]);
    await select.selectOption({ label: demoGrids[2]!.name });
    await shot('UJ-13.S17', 'TimeWindows');
  });
});
