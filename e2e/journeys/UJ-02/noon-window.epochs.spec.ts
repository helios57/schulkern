import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { become } from '../../fixtures/demo';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { extraCell, framed } from '../../fixtures/extra-windows';
import { gridId } from '../../fixtures/grids';
import { openEntry } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { createModule, offer, setRules } from '../../fixtures/warnings';

// UJ-02.S100 (#215, feature epochs, boards Planner, Browse, MyWeek, TimetablePdf and WeekPlanPdf; REQ-CUST-ACAD-059, REQ-CUST-ACAD-064,
// REQ-CUST-ACAD-065): on the demo, as the school tries it, modules over noon of a grid that was unlocked for Nora.

const { karin, nora } = seed.people;
const MIDDLE = seed.grids.demoGrids.find(
  (g) => g.site === seed.grids.demoUpper.site && g.level === 'Mittelstufe',
)!.name;

test.describe('UJ-02 a module over noon', () => {
  test.use({ demo: true });

  test('Kochen of the unlocked grid, over noon and by arrangement, stands in Nora’s epoch plan, Angebote nach Zeitfenstern, Meine Woche and the PDF @UJ-02.S100 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await page.goto('/demo');
    await become(page, nora.persona);
    const plans = PlanServiceDefinition;
    const week = await withRpc(page, server, (rpc) =>
      firstValueFrom(rpc.transport.request(plans, plans.methods.getWeekGrid, { studentId: '', epochId: '' })),
    );
    const epoch = week.epoch!;
    const office = await newPage();
    await office.goto('/demo');
    await become(office, karin.persona, '/overview');
    // The school admin shows Nora the grid of the Mittelstufe.
    await office.goto(`/plan?student=${week.studentId}`);
    await office.getByTestId('unlock.open').click();
    await office.getByTestId('unlock.form').locator('label').filter({ hasText: MIDDLE }).click();
    await office.getByTestId('unlock.save').click();
    await expect(office.getByTestId('unlock.line')).toContainText(MIDDLE);
    // One ends before Nora's next window (13:35), the other reaches into it.
    await withRpc(office, server, async (rpc) => {
      for (const [title, ownEnd, teacher] of [
        ['Znüni kochen', '13:15', 'Petra Lang'],
        ['Mittagstisch kochen', '14:15', 'Ruth Ammann'],
      ] as const) {
        const module = await createModule(rpc, title, '', ModuleKind.MODULE_KIND_GUIDED, 10);
        await setRules(rpc, module, [{ agreement: true }]);
        const at = { epochId: epoch.id, weekday: 2, ownStart: '12:15', ownEnd, gridId: await gridId(rpc, MIDDLE) };
        await offer(rpc, module, teacher, at);
      }
    });

    await openEntry(page, 'plan');
    await clickIfNarrow(page.getByTestId('plan.day').nth(1));
    const extra = extraCell(page, 'plan.cell', 2).filter({ hasText: 'kochen' });
    await expect(extra.locator('.sk-pl-time')).toHaveText('12:15–13:35');
    await expect(extra.getByTestId('plan.option.title')).toHaveText(['Mittagstisch kochen', 'Znüni kochen']);
    await expect(extra.getByTestId('plan.option.when')).toHaveText(['Di 12:15–14:15', 'Di 12:15–13:15']);
    await expect(extra.getByTestId('plan.option.grid')).toHaveText([MIDDLE, MIDDLE]);
    const long = extra.getByTestId('plan.option').filter({ hasText: 'Mittagstisch' });
    await framed(long, true);
    await shot('UJ-02.S100', 'Planner');

    // Nach Zeitfenstern beside the list holds them too, on her own grid.
    await page.getByTestId('plan.nav.search').click();
    await page.getByTestId('browse.view.timetable').click();
    await clickIfNarrow(page.getByTestId('timetable.day').nth(1));
    const noon = page
      .locator('[data-e2e="timetable.cell"][data-day="2"][data-window="extra"]')
      .filter({ hasText: 'kochen' });
    await expect(noon.locator('.sk-pl-time')).toHaveText('12:15–13:35');
    await expect(noon.getByTestId('timetable.slot.title')).toHaveText(['Mittagstisch kochen', 'Znüni kochen']);
    await expect(noon.getByTestId('timetable.slot.own')).toHaveText(['12:15–14:15', '12:15–13:15']);
    await expect(noon.getByTestId('timetable.slot.grid')).toHaveText([MIDDLE, MIDDLE]);
    await framed(noon.getByTestId('timetable.slot').first(), true);
    await shot('UJ-02.S100', 'Browse');
    const hung = pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('timetable.pdf').click())));
    expect(hung).toEqual(expect.arrayContaining(['12:15–13:35', 'Mittagstisch kochen', MIDDLE]));

    // She picks the long one: by arrangement it waits, and it stands at noon in Meine Woche and on paper.
    await page.getByTestId('browse.nav.week').click();
    await clickIfNarrow(page.getByTestId('plan.day').nth(1));
    await long.click();
    const sheet = page.getByTestId('plan.sheet.confirm');
    await expect(sheet.or(long.getByTestId('plan.option.chip')).first()).toBeVisible();
    if (await sheet.isVisible()) await sheet.click();
    await expect(long.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await openEntry(page, 'start');
    await page.getByTestId(`week.epoch.${epoch.number}`).click();
    const mine = extraCell(page, 'week.cell', 2).filter({ hasText: 'kochen' });
    await expect(mine.getByTestId('week.cell.title')).toHaveText(['Mittagstisch kochen']);
    await expect(mine.getByTestId('week.cell.when')).toHaveText(['12:15–14:15']);
    await framed(mine.getByTestId('week.cell.slot'), true);
    await shot('UJ-02.S100', 'MyWeek');
    const paper = pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('week.pdf').click())));
    expect(paper).toContain('12:15–13:35');
    expect(paper.join(' ')).toContain('Mittagstisch');
  });
});
