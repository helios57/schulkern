import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { cell, option as choice } from '../../fixtures/behalf';
import { bytesOf, downloadOf, pdfLines, pdfPlaces } from '../../fixtures/exports';
import { LEO, extraCell, extraWorld, gridWindows, leosPlanner, timesOf, unlockFor } from '../../fixtures/extra-windows';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { linkSeries } from '../../fixtures/series';
import { createModule, epochIdOf, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';
import { setYearPlanning } from '../../fixtures/year-planning';

// UJ-15.S61, S63, E61, E63, E64 (#215, feature epochs, boards Planner, MyWeek and WeekPlanPdf; REQ-CUST-ACAD-064): an offering that overlaps no window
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

    // Frei lassen removes both and says so; Rückgängig brings both back.
    await evening.getByTestId('plan.free').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Schach, Jonglieren entfernt');
    await expect(evening.getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);
    await expect(option('Schach')).toHaveAttribute('aria-checked', 'true');
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');

    // A tap on one removes it alone; the one left is what Zirkus replaces in one step, and back again.
    await option('Schach').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Schach entfernt');
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');
    await option('Zirkus').click();
    await expect(option('Zirkus')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.sheet.warning')).toHaveCount(0);
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'false');
    // The swap is undone like a removal: Jonglieren is back and Zirkus gone.
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Jonglieren entfernt');
    await page.getByTestId('plan.undo.act').click();
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');
    await expect(option('Zirkus')).toHaveAttribute('aria-checked', 'false');
    await option('Zirkus').click();
    await expect(option('Zirkus')).toHaveAttribute('aria-checked', 'true');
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

  test('a whole-year series in a shared extra window stays with Frei lassen and with a pick over it, and the planner says why @UJ-15.E63', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      // The series holds Epoch 4 too, whose window opens later: the year planning takes its enrolments already.
      await setYearPlanning(admin, '2026-12-08');
      const epoch4 = await epochIdOf(w.office, server, 4);
      const drums = await createModule(admin, 'Trommeln', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const at = (epochId: string, ownStart: string, ownEnd: string) => ({
        epochId,
        weekday: 2,
        ownStart,
        ownEnd,
        gridId: w.ownGrid,
      });
      const first = await offer(admin, drums, 'Daniel Ryser', at(w.epochId, '15:15', '16:00'));
      await linkSeries(admin, first, [await offer(admin, drums, 'Daniel Ryser', at(epoch4, '15:15', '16:00'))], true);
      const juggling = await createModule(admin, 'Jonglieren', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const later = await offer(admin, juggling, 'Ruth Ammann', at(w.epochId, '16:00', '16:45'));
      const circus = await createModule(admin, 'Zirkus', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, circus, 'Miriam Hofer', at(w.epochId, '15:15', '16:45'));
      for (const id of [first, later]) await enrolFor(admin, w.leo, id);
    } finally {
      admin.close();
    }
    const page = w.mirjam;
    await leosPlanner(page, w);
    const evening = extraCell(page, 'plan.cell', 2).filter({ hasText: '15:15–16:45' });
    const option = (title: string) =>
      evening
        .getByTestId('plan.option')
        .filter({ has: page.getByTestId('plan.option.title').getByText(title, { exact: true }) });
    await expect(option('Trommeln')).toHaveAttribute('aria-checked', 'true');
    await evening.getByTestId('plan.free').click();
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'false');
    await expect(option('Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.kept')).toContainText(
      'Bleibt gewählt, weil es für alle Epochen gilt: Trommeln.',
    );
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Jonglieren entfernt');
    await shot('UJ-15.E63', 'Planner', page);
    await page.getByTestId('plan.undo.act').click();
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.kept')).toHaveCount(0);

    // A tap on the series itself says the same; a pick over it never ends it.
    await option('Trommeln').click();
    await expect(page.getByTestId('plan.kept')).toContainText('Trommeln');
    await option('Jonglieren').click();
    await expect(option('Jonglieren')).toHaveAttribute('aria-checked', 'false');
    await option('Zirkus').click();
    await expect(page.getByTestId('plan.sheet.warning')).toHaveText([
      'Zeitfenster schon belegt: Trommeln (Di 15:15–16:00)',
    ]);
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(option('Zirkus')).toHaveAttribute('aria-checked', 'true');
    await expect(option('Zirkus').getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await expect(option('Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.error')).toHaveCount(0);
    await expect(page.getByTestId('plan.refused')).toHaveCount(0);
  });

  test('a pick over two windows names the module of the second one before it goes, keeps the whole-year series, and Rückgängig brings the module back @UJ-15.E64', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    let theater: string;
    const admin = await rawRpc(w.office.request, server.url);
    try {
      // The series holds Epoch 4 too, whose window opens later: the year planning takes its enrolments already.
      await setYearPlanning(admin, '2026-12-08');
      const epoch4 = await epochIdOf(w.office, server, 4);
      const drums = await createModule(admin, 'Trommeln', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const at = (epochId: string, firstWindow: number, lastWindow: number) => ({
        epochId,
        weekday: 2,
        firstWindow,
        lastWindow,
        gridId: w.ownGrid,
      });
      const first = await offer(admin, drums, 'Daniel Ryser', at(w.epochId, 1, 1));
      await linkSeries(admin, first, [await offer(admin, drums, 'Daniel Ryser', at(epoch4, 1, 1))], true);
      const painting = await createModule(admin, 'Malen', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const second = await offer(admin, painting, 'Ruth Ammann', at(w.epochId, 2, 2));
      const orchestra = await createModule(admin, 'Orchester', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const both = await offer(admin, orchestra, 'Miriam Hofer', at(w.epochId, 1, 2));
      await linkSeries(admin, both, [await offer(admin, orchestra, 'Miriam Hofer', at(epoch4, 1, 2))]);
      const theatre = await createModule(admin, 'Theater', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      theater = await offer(admin, theatre, 'Petra Lang', at(w.epochId, 2, 2));
      for (const id of [first, second]) await enrolFor(admin, w.leo, id);
    } finally {
      admin.close();
    }
    const page = w.mirjam;
    await leosPlanner(page, w);
    await expect(choice(page, 2, 1, 'Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(choice(page, 2, 2, 'Malen')).toHaveAttribute('aria-checked', 'true');

    // For all epochs nothing is taken out: the offering page says so before the tap.
    await cell(page, 2, 1)
      .locator('.sk-pl-optrow')
      .filter({ has: page.getByTestId('plan.option.title').getByText('Orchester', { exact: true }) })
      .getByTestId('plan.option.info')
      .click();
    await expect(page.getByTestId('info.series.clash')).toHaveText(
      'Bleibt im Plan: Malen. Die Einschreibung wartet in dieser Epoche auf Entscheid.',
    );
    await shot('UJ-15.E64', 'OfferingInfo', page);
    await leosPlanner(page, w);

    // The sheet names what stays and what goes, and says why the series is not replaced. Cancelled, nothing changed.
    await choice(page, 2, 1, 'Orchester').click();
    await expect(page.getByTestId('plan.sheet.warning')).toHaveText([
      'Zeitfenster schon belegt: Trommeln (Di 08:15–09:45)',
    ]);
    await expect(page.getByTestId('plan.sheet.goes')).toHaveText('Wird dafür entfernt: Malen');
    await expect(page.getByTestId('plan.sheet.series')).toContainText('gilt, wird nie ersetzt');
    await shot('UJ-15.E64', 'Planner', page);
    await page.getByTestId('plan.sheet.cancel').click();
    await expect(choice(page, 2, 2, 'Malen')).toHaveAttribute('aria-checked', 'true');

    await choice(page, 2, 1, 'Orchester').click();
    await page.getByTestId('plan.sheet.confirm').click();
    const orchester = choice(page, 2, 1, 'Orchester');
    await expect(orchester).toHaveAttribute('aria-checked', 'true');
    await expect(orchester.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await expect(choice(page, 2, 1, 'Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(cell(page, 2, 2)).not.toContainText('Malen');
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Malen entfernt');

    await page.getByTestId('plan.undo.act').click();
    await expect(choice(page, 2, 2, 'Malen')).toHaveAttribute('aria-checked', 'true');
    await expect(orchester).toHaveAttribute('aria-checked', 'false');
    await expect(choice(page, 2, 1, 'Trommeln')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('plan.undo')).toHaveCount(0);

    // The same again, and meanwhile the office enrols him in Theater at Malen's time: Malen comes back, but it waits, and the toast says why.
    await orchester.click();
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Malen entfernt');
    const later = await rawRpc(w.office.request, server.url);
    await enrolFor(later, w.leo, theater).finally(() => later.close());
    await page.getByTestId('plan.undo.act').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText(
      'Malen wartet jetzt auf Entscheid: das Zeitfenster ist neu belegt.',
    );
    await expect(page.getByTestId('plan.undo.act')).toHaveCount(0);
    await expect(choice(page, 2, 2, 'Malen').getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await expect(choice(page, 2, 2, 'Theater')).toHaveAttribute('aria-checked', 'true');
    await expect(orchester).toHaveAttribute('aria-checked', 'false');
    await expect(page.getByTestId('plan.error')).toHaveCount(0);
    await expect(page.getByTestId('plan.refused')).toHaveCount(0);
  });
});
