import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { cell, option as choice } from '../../fixtures/behalf';
import { bytesOf, downloadOf, pdfLines, pdfPlaces } from '../../fixtures/exports';
import { LEO, extraCell, extraWorld, gridWindows, leosPlanner, timesOf, unlockFor } from '../../fixtures/extra-windows';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { createModule, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';

// UJ-15.S61, S63, E61, E64 (#215, feature epochs, boards Planner, MyWeek and WeekPlanPdf; REQ-CUST-ACAD-064): an offering that overlaps no window
// of the student's grid stands in an extra window with its real time, before she chooses it; the grid of the settings stays as it is.

const LEOS_WINDOWS = ['08:15–09:45', '10:15–11:45', '13:30–15:00'];
const WITH_EXTRA = ['08:15–09:45', '10:15–11:45', '12:00–13:15', '13:30–15:00'];

test.describe('UJ-15 extra windows', () => {
  test('Kochen of the unlocked grid stands in an extra window of Leo’s Tuesday, in the planner, Meine Woche and the PDF @UJ-15.S61 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const page = w.mirjam;
    await leosPlanner(page, w);

    // Before she picks: the window between the second and the third one, with Kochen and Frei lassen; no other weekday has one.
    await expect(timesOf(page, 'plan.cell', 2)).toContainText(WITH_EXTRA);
    await expect(page.locator('[data-e2e="plan.cell"][data-window="extra"]')).toHaveCount(1);
    const extra = extraCell(page, 'plan.cell', 2);
    await expect(extra.getByTestId('plan.option.title')).toHaveText(['Kochen']);
    await expect(extra.getByTestId('plan.option.when')).toHaveText('Di 12:00–13:15');
    await expect(extra.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await expect(extra.getByRole('radiogroup')).toHaveAttribute('aria-label', 'Dienstag 12:00');
    await shot('UJ-15.S61', 'Planner', page);

    await extra.getByTestId('plan.option').click();
    await expect(extra.getByTestId('plan.option')).toHaveAttribute('aria-checked', 'true');
    await expect(extra.getByTestId('plan.option.chip')).toHaveCount(0);
    await expect(page.getByTestId('plan.day.count').nth(1)).toHaveText('0/3');
    await shot('UJ-15.S61', 'Planner', page);

    // Meine Woche of Epoch 3.
    await page.goto('/');
    await page.getByTestId('week.child').filter({ hasText: LEO.firstName }).click();
    await page.getByTestId('week.epoch.3').click();
    await expect(timesOf(page, 'week.cell', 2)).toContainText(WITH_EXTRA);
    await expect(extraCell(page, 'week.cell', 2).getByTestId('week.cell.title')).toHaveText('Kochen');
    await expect(timesOf(page, 'week.cell', 3)).toContainText(LEOS_WINDOWS);
    await shot('UJ-15.S61', 'MyWeek', page);

    // The PDF prints it in a line of its own between the windows, not under the grid.
    const file = await bytesOf(await downloadOf(page, () => page.getByTestId('week.pdf').click()));
    const places = pdfPlaces(file);
    const y = (size: number, text: string) => places.find((p) => p.size === size && p.text === text)!.y;
    expect(y(7, 'W2')).toBeGreaterThan(y(6, '12:00–13:15'));
    expect(y(6, '12:00–13:15')).toBeGreaterThan(y(7, 'Kochen'));
    expect(y(7, 'Kochen')).toBeGreaterThan(y(7, 'W3'));
    expect(pdfLines(file)).not.toContain('Ohne feste Zeit');
  });

  test('the extra window goes live with the unlock, never shows empty in Meine Woche and is no window of the grid @UJ-15.E61', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage, page);
    await leosPlanner(page, w);
    await expect(extraCell(page, 'plan.cell', 2)).toHaveCount(1);
    const week = await newTab();
    await week.goto('/');
    await week.getByTestId('week.child').filter({ hasText: LEO.firstName }).click();
    await week.getByTestId('week.epoch.3').click();
    await expect(timesOf(week, 'week.cell', 2)).toContainText(LEOS_WINDOWS);
    await expect(week.locator('[data-e2e="week.cell"][data-window="extra"]')).toHaveCount(0);
    await shot('UJ-15.E61', 'MyWeek', week);

    // The form of a self module offers the windows of his grid only, while the planner shows the extra one.
    await week.goto('/plan/self-module');
    await week.getByTestId('self.window.option').first().waitFor();
    await expect(week.locator('main')).not.toContainText('12:00');

    // The school admin takes the unlock back: the planner loses the window without a reload.
    const admin = await rawRpc(w.office.request, server.url);
    try {
      // The grid of the settings has its three windows a day.
      expect(await gridWindows(admin, w.ownGrid)).toEqual(
        [1, 2, 3, 4, 5].flatMap((day) => LEOS_WINDOWS.map((t) => `${day} ${t}`)),
      );
      await unlockFor(admin, w, false);
    } finally {
      admin.close();
    }
    await expect(extraCell(page, 'plan.cell', 2)).toHaveCount(0);
    await expect(timesOf(page, 'plan.cell', 2)).toContainText(LEOS_WINDOWS);
    await shot('UJ-15.E61', 'Planner', page);
  });

  test('times that follow each other share an extra window without a clash: each shows its own time, nothing is swapped or doubled @UJ-15.S63 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      // After Leo's last window (13:30–15:00): two that follow each other and one over both.
      for (const [title, teacher, ownStart, ownEnd] of [
        ['Schach', 'Simon Hunziker', '15:15', '16:00'],
        ['Jonglieren', 'Ruth Ammann', '16:00', '16:45'],
        ['Zirkus', 'Miriam Hofer', '15:15', '16:45'],
      ] as const)
        await offer(admin, await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10), teacher, {
          epochId: w.epochId,
          weekday: 2,
          ownStart,
          ownEnd,
          gridId: w.ownGrid,
        });
    } finally {
      admin.close();
    }
    const page = w.mirjam;
    await leosPlanner(page, w);
    const evening = extraCell(page, 'plan.cell', 2).filter({ hasText: '15:15–16:45' }).first();
    const option = (title: string) =>
      evening
        .getByTestId('plan.option')
        .filter({ has: page.getByTestId('plan.option.title').getByText(title, { exact: true }) });
    await option('Schach').click();
    await expect(option('Schach')).toHaveAttribute('aria-checked', 'true');
    await option('Jonglieren').click();
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');
    await expect(option('Schach')).toHaveAttribute('aria-checked', 'true');
    await expect(evening.getByTestId('plan.option.doubled')).toHaveCount(0);
    await expect(evening.getByTestId('plan.option.chip')).toHaveCount(0);
    // The one over both clashes with both: the sheet asks before anything is saved.
    await option('Zirkus').click();
    await expect(page.getByTestId('plan.sheet.warning')).toHaveText([
      'Zeitfenster schon belegt: Schach (Di 15:15–16:00), Jonglieren (Di 16:00–16:45)',
    ]);
    await page.getByTestId('plan.sheet.cancel').click();
    await shot('UJ-15.S63', 'Planner', page);

    // Frei lassen removes both and says so; both are picked again.
    await evening.getByTestId('plan.free').click();
    await expect(page.getByTestId('plan.removed')).toHaveText('Schach, Jonglieren entfernt');
    await expect(evening.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    for (const title of ['Schach', 'Jonglieren']) {
      await option(title).click();
      await expect(option(title)).toHaveAttribute('aria-checked', 'true');
    }
    await expect(option('Schach')).toHaveAttribute('aria-checked', 'true');

    // A tap on one removes it alone; the one left is what Zirkus replaces in one step.
    await option('Schach').click();
    await expect(page.getByTestId('plan.removed')).toHaveText('Schach entfernt');
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');
    await option('Zirkus').click();
    await expect(option('Zirkus')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.sheet.warning')).toHaveCount(0);
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'false');
    await expect(page.getByTestId('plan.removed')).toHaveText('Jonglieren entfernt');
    // Picked in the other order now: the later one first.
    await option('Jonglieren').click();
    await expect(option('Zirkus')).toHaveAttribute('aria-checked', 'false');
    await option('Schach').click();
    await expect(option('Schach')).toHaveAttribute('aria-checked', 'true');
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');

    await page.goto('/');
    await page.getByTestId('week.child').filter({ hasText: LEO.firstName }).click();
    await page.getByTestId('week.epoch.3').click();
    const week = extraCell(page, 'week.cell', 2);
    await expect(week.getByTestId('week.cell.title')).toHaveText(['Schach', 'Jonglieren']);
    await expect(week.getByTestId('week.cell.when')).toHaveText(['15:15–16:00', '16:00–16:45']);
    await expect(week.getByTestId('week.cell.doubled')).toHaveCount(0);
    await shot('UJ-15.S63', 'MyWeek', page);

    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/coachees?student=${w.leo}&epoch=${w.epochId}`);
    const plan = extraCell(lukas, 'coach.cell', 2);
    await expect(plan.getByTestId('coach.cell.title')).toHaveText(['Schach', 'Jonglieren']);
    await expect(plan.getByTestId('coach.cell.when')).toHaveText(['15:15–16:00', '16:00–16:45']);
    await expect(plan.getByTestId('coach.cell.doubled')).toHaveCount(0);
    await shot('UJ-15.S63', 'CoachPlans', lukas);
  });

  test('a pick over two windows names what goes in both before it goes @UJ-15.E64', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      const at = (firstWindow: number, lastWindow: number) => ({
        epochId: w.epochId,
        weekday: 2,
        firstWindow,
        lastWindow,
        gridId: w.ownGrid,
      });
      const drums = await createModule(admin, 'Trommeln', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const first = await offer(admin, drums, 'Daniel Ryser', at(1, 1));
      const painting = await createModule(admin, 'Malen', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const second = await offer(admin, painting, 'Ruth Ammann', at(2, 2));
      const orchestra = await createModule(admin, 'Orchester', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, orchestra, 'Miriam Hofer', at(1, 2));
      for (const id of [first, second]) await enrolFor(admin, w.leo, id);
    } finally {
      admin.close();
    }
    const page = w.mirjam;
    await leosPlanner(page, w);
    await expect(choice(page, 2, 1, 'Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(choice(page, 2, 2, 'Malen')).toHaveAttribute('aria-checked', 'true');

    // The sheet names both modules that go. Cancelled, nothing changed.
    await choice(page, 2, 1, 'Orchester').click();
    await expect(page.getByTestId('plan.sheet.goes')).toHaveText('Wird dafür entfernt: Trommeln, Malen');
    await expect(page.getByTestId('plan.sheet.warning')).toHaveCount(0);
    await shot('UJ-15.E64', 'Planner', page);
    await page.getByTestId('plan.sheet.cancel').click();
    await expect(choice(page, 2, 1, 'Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(choice(page, 2, 2, 'Malen')).toHaveAttribute('aria-checked', 'true');

    await choice(page, 2, 1, 'Orchester').click();
    await page.getByTestId('plan.sheet.confirm').click();
    const orchester = choice(page, 2, 1, 'Orchester');
    await expect(orchester).toHaveAttribute('aria-checked', 'true');
    await expect(orchester).not.toContainText('Wartet auf Entscheid');
    await expect(choice(page, 2, 1, 'Trommeln')).toHaveAttribute('aria-checked', 'false');
    await expect(cell(page, 2, 2)).not.toContainText('Malen');
    await expect(page.getByTestId('plan.removed')).toHaveText('Trommeln, Malen entfernt');
    await expect(page.getByTestId('plan.error')).toHaveCount(0);
    await expect(page.getByTestId('plan.refused')).toHaveCount(0);
  });
});
