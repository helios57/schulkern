import type { Locator } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { LATE_GRID, LEO, extraCell, extraWorld, framed, leosPlanner, unlockFor } from '../../fixtures/extra-windows';
import { rawRpc } from '../../fixtures/rpc';
import { createModule, offer } from '../../fixtures/warnings';
import { enrolFor, weekCell } from '../../fixtures/week';

// UJ-15.S62, E62 (#214, feature epochs, boards Planner, Browse, OfferingInfo and MyWeek; REQ-CUST-ACAD-065): an offering of another time
// grid than the student's carries a frame in the accent colour of the theme and the name of its grid; one of her own grid neither.

test.describe('UJ-15 offerings of another grid', () => {
  test('Kochen and Fotografie of Oberstufe Spielhausen are framed and named in the planner, the search list, the page and Meine Woche; Werken is not @UJ-15.S62 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const page = w.mirjam;
    await leosPlanner(page, w);
    const kochen = extraCell(page, 'plan.cell', 2).getByTestId('plan.option');
    const werken = page.locator('[data-e2e="plan.cell"][data-day="2"][data-window="1"]').getByTestId('plan.option');
    await expect(kochen.getByTestId('plan.option.grid')).toHaveText(LATE_GRID.name);
    await framed(kochen, true);
    await expect(werken.getByTestId('plan.option.title')).toHaveText('Werken');
    await expect(werken.getByTestId('plan.option.grid')).toHaveCount(0);
    await framed(werken, false);

    // Chosen, it keeps the frame.
    await kochen.click();
    await expect(kochen).toHaveAttribute('aria-checked', 'true');
    await framed(kochen, true);
    await shot('UJ-15.S62', 'Planner', page);

    // The search list, in which she also enrols him in Fotografie.
    await page.getByTestId('plan.nav.search').click();
    await page.getByTestId('browse.chip.free').click(); // also what he holds
    const card = (title: string): Locator =>
      page
        .getByTestId('browse.card')
        .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });
    for (const title of ['Kochen', 'Fotografie']) {
      await expect(card(title).getByTestId('browse.card.grid')).toHaveText(LATE_GRID.name);
      await framed(card(title), true);
    }
    await expect(card('Werken')).toBeVisible();
    await expect(card('Werken').getByTestId('browse.card.grid')).toHaveCount(0);
    await framed(card('Werken'), false);
    await shot('UJ-15.S62', 'Browse', page);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await enrolFor(admin, w.leo, w.offerings.Fotografie);
    } finally {
      admin.close();
    }

    // The page of Kochen.
    await card('Kochen').getByTestId('browse.card.info').click();
    await expect(page.getByTestId('info.title')).toHaveText('Kochen');
    await expect(page.getByTestId('info.grid')).toHaveText(LATE_GRID.name);
    await framed(page.locator('.sk-oi-head'), true);
    await shot('UJ-15.S62', 'OfferingInfo', page);
    await page.goto(`/plan/offerings/${w.offerings.Werken}`);
    await expect(page.getByTestId('info.title')).toHaveText('Werken');
    await expect(page.getByTestId('info.grid')).toHaveCount(0);

    // Meine Woche of Epoch 3: Kochen in its window, Fotografie in Ohne feste Zeit.
    await page.goto('/');
    await page.getByTestId('week.child').filter({ hasText: LEO.firstName }).click();
    await page.getByTestId('week.epoch.3').click();
    const slot = extraCell(page, 'week.cell', 2).getByTestId('week.cell.slot');
    await expect(slot.getByTestId('week.cell.grid')).toHaveText(LATE_GRID.name);
    await framed(slot, true);
    const block = page.getByTestId('nofixed.item');
    await expect(block.getByTestId('nofixed.title')).toHaveText(['Fotografie']);
    await expect(block.getByTestId('nofixed.grid')).toHaveText(LATE_GRID.name);
    await framed(block, true);
    await expect(weekCell(page, 2, 1).getByTestId('week.cell.free')).toHaveText('Frei');
    await shot('UJ-15.S62', 'MyWeek', page);
  });

  test('an enrolment keeps its frame after the unlock is taken back; an own time of his own grid has an extra window without one @UJ-15.E62', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await enrolFor(admin, w.leo, w.offerings.Kochen);
      await unlockFor(admin, w, false);
      const chess = await createModule(admin, 'Schach', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, chess, 'Simon Hunziker', {
        epochId: w.epochId,
        weekday: 2,
        ownStart: '15:30',
        ownEnd: '16:15',
        gridId: w.ownGrid,
      });
    } finally {
      admin.close();
    }
    const page = w.mirjam;
    await leosPlanner(page, w);
    const extra = extraCell(page, 'plan.cell', 2);
    await expect(extra.getByTestId('plan.option.title')).toHaveText(['Kochen', 'Schach']);
    await expect(extra.locator('.sk-pl-time')).toHaveText(['12:00–13:15', '15:30–16:15']);
    const [kochen, schach] = [0, 1].map((i) => extra.nth(i).getByTestId('plan.option'));
    await expect(kochen!).toHaveAttribute('aria-checked', 'true');
    await expect(kochen!.getByTestId('plan.option.grid')).toHaveText(LATE_GRID.name);
    await framed(kochen!, true);
    await expect(schach!.getByTestId('plan.option.grid')).toHaveCount(0);
    await framed(schach!, false);
    await shot('UJ-15.E62', 'Planner', page);
  });
});
