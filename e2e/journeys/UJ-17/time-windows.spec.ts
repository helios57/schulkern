import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: the weekly grid of time windows (slice 1B.2, board TimeWindows). The school admin uses the
// session the setup project signed in for real (useSession); the grid is seed v3
// (backend/internal/seed/lists.go): Mon/Tue/Thu five windows, Wed/Fri two and the fixed block Coaching.

const grid = seed.lists.timeWindows;
const day = (weekday: number) => grid.filter((w) => w.weekday === weekday);
const monday = day(1);
const LONG = ['', 'Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag'];

/** Shows a weekday's windows: once its title is up, the rows are that day's. */
async function pickDay(page: Page, weekday: number): Promise<void> {
  await page.getByTestId(`tw.day.${weekday}`).click();
  await expect(page.getByTestId('tw.day.title')).toHaveText(LONG[weekday]!);
}

async function openTimeWindows(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  await page.getByTestId('settings.timeWindows').click();
  await expect(page).toHaveURL('/settings/time-windows');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Zeitfenster');
}

test.describe('UJ-17 the time windows', () => {
  test('time windows: add, change, copy a day, a fixed block; discard restores the saved grid @UJ-17.S24 @phone', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await expect(page.getByTestId('settings.timeWindows.summary')).toHaveText('Mo, Di, Do: 5 · Mi, Fr: 2 und Coaching');
    await shot('UJ-17.S24', 'SettingsSchool');
    await page.getByTestId('settings.timeWindows').click();
    await expect(page).toHaveURL('/settings/time-windows');

    const total = page.getByTestId('tw.total');
    const state = page.getByTestId('tw.state');
    const rows = page.getByTestId('tw.row');
    const preview = page.getByTestId('tw.preview').getByTestId('ui.weekgrid.block');
    await expect(total).toHaveText(`${grid.length} Zeitfenster pro Woche`);
    await expect(state).toHaveText('Gespeichert');
    await expect(page.getByTestId('tw.clean')).toHaveText('Keine ungespeicherten Änderungen.');
    await expect(page.getByTestId('tw.day.title')).toHaveText('Montag');
    await expect(page.getByTestId('tw.day.summary')).toHaveText(`5 Zeitfenster, ${monday[0]!.start}–${monday[4]!.end}`);
    await expect(rows).toHaveCount(monday.length);
    await expect(rows.getByTestId('tw.row.number')).toHaveText(['1', '2', '3', '4', '5']);
    await expect(rows.getByTestId('tw.row.use')).toHaveText(monday.map(() => 'Noch nicht genutzt'));
    for (const [i, w] of monday.entries()) {
      await expect(rows.nth(i).getByTestId('tw.row.start')).toHaveValue(w.start);
      await expect(rows.nth(i).getByTestId('tw.row.end')).toHaveValue(w.end);
    }
    await expect(preview).toHaveCount(grid.length);
    await expect(preview.filter({ hasText: 'Coaching' })).toHaveCount(2);
    // When the afternoon begins is a time of its own; lessons that go over it are named before and after saving.
    const noon = page.getByTestId('tw.noon');
    await expect(noon.getByTestId('tw.noon.value')).toHaveText('12:00');
    await noon.getByTestId('tw.noon.edit').click();
    await noon.getByTestId('tw.noon.at').fill('11:30');
    await expect(noon.getByTestId('tw.noon.over')).toContainText('Diese Lektionen gehen über den Mittag:');
    await shot('UJ-17.S24', 'TimeWindows');
    await noon.getByTestId('tw.noon.at').fill('12:15');
    await noon.getByTestId('tw.noon.save').click();
    await expect(noon.getByTestId('tw.noon.saved')).toHaveText('Gespeichert um 08:00');
    await expect(noon.getByTestId('tw.noon.value')).toHaveText('12:15');
    await shot('UJ-17.S24', 'TimeWindows');

    // Änderungen verwerfen restores the saved grid.
    await rows.nth(0).getByTestId('tw.row.start').fill('08:00');
    await expect(state).toHaveText('Nicht gespeichert');
    await page.getByTestId('tw.discard').click();
    await expect(state).toHaveText('Gespeichert');
    await expect(rows.nth(0).getByTestId('tw.row.start')).toHaveValue(monday[0]!.start);
    await expect(page.getByTestId('tw.note')).toHaveText('Änderungen verworfen.');

    // A sixth window on Monday, new and marked so; the fifth changes; the preview follows.
    await page.getByTestId('tw.add').click();
    await expect(rows).toHaveCount(6);
    await rows.nth(5).getByTestId('tw.row.start').fill('16:00');
    await rows.nth(5).getByTestId('tw.row.end').fill('17:00');
    await expect(rows.nth(5).getByTestId('tw.row.new')).toHaveText('Neu');
    await expect(rows.nth(5).getByTestId('tw.row.number')).toHaveText('6');
    await expect(rows.getByTestId('tw.row.new')).toHaveCount(1);
    await rows.nth(4).getByTestId('tw.row.start').fill('14:45');
    await rows.nth(4).getByTestId('tw.row.end').fill('15:50');
    await expect(state).toHaveText('Nicht gespeichert');
    await expect(total).toHaveText(`${grid.length + 1} Zeitfenster pro Woche`);
    await expect(page.getByTestId('tw.day.summary')).toHaveText('6 Zeitfenster, 08:30–17:00');
    await expect(preview).toHaveCount(grid.length + 1);
    await expect(preview.filter({ hasText: '16:00' })).toHaveCount(1);
    await expect(preview.filter({ hasText: '15:50' })).toHaveCount(1);

    // Montag auf andere Tage kopieren: Dienstag and Donnerstag.
    const copyDays = page.getByTestId('tw.copy.day');
    await expect(copyDays).toHaveText(['Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag']);
    await copyDays.filter({ hasText: 'Dienstag' }).click();
    await copyDays.filter({ hasText: 'Donnerstag' }).click();
    await page.getByTestId('tw.copy').click();
    await expect(page.getByTestId('tw.copy.note')).toHaveText('Montag kopiert auf Dienstag, Donnerstag.');
    await expect(total).toHaveText(`${grid.length + 3} Zeitfenster pro Woche`);
    const mondayTimes = [...monday.slice(0, 4).map((w) => [w.start, w.end]), ['14:45', '15:50'], ['16:00', '17:00']];
    for (const weekday of [2, 4]) {
      await pickDay(page, weekday);
      await expect(rows).toHaveCount(6);
      for (const [i, [start, end]] of mondayTimes.entries()) {
        await expect(rows.nth(i).getByTestId('tw.row.start')).toHaveValue(start!);
        await expect(rows.nth(i).getByTestId('tw.row.end')).toHaveValue(end!);
      }
      await expect(rows.getByTestId('tw.row.new')).toHaveCount(1);
    }
    await shot('UJ-17.S24', 'TimeWindows');

    // The fixed block Morgenkreis on Wednesday and Friday: a label instead of a number, no offerings.
    for (const weekday of [3, 5]) {
      await pickDay(page, weekday);
      await expect(rows).toHaveCount(day(weekday).length);
      await page.getByTestId('tw.addFixed').click();
      await expect(rows).toHaveCount(day(weekday).length + 1);
      const block = rows.last();
      await expect(block.getByTestId('tw.row.number')).toHaveCount(0);
      await expect(block.getByTestId('tw.row.error')).toHaveText('Bitte eine Bezeichnung eingeben.');
      await block.getByTestId('tw.row.label').fill('Morgenkreis');
      await block.getByTestId('tw.row.start').fill('08:00');
      await block.getByTestId('tw.row.end').fill('08:30');
      await expect(block.getByTestId('tw.row.use')).toHaveText('Fester Block, nimmt keine Angebote');
      await expect(block.getByTestId('tw.row.error')).toHaveCount(0);
    }
    await expect(total).toHaveText(`${grid.length + 5} Zeitfenster pro Woche`);
    await expect(preview.filter({ hasText: 'Morgenkreis' })).toHaveCount(2);
    await expect(preview.filter({ hasText: 'Coaching' })).toHaveCount(2);
    await shot('UJ-17.S24', 'TimeWindows');

    // Speichern needs no reason; each day is then sorted by start.
    await page.getByTestId('tw.save').click();
    await expect(page.getByTestId('tw.note')).toHaveText('Gespeichert um 08:00.');
    await expect(state).toHaveText('Gespeichert');
    await expect(rows.getByTestId('tw.row.new')).toHaveCount(0);
    await expect(rows.getByTestId('tw.row.label')).toHaveCount(2);
    await expect(rows.getByTestId('tw.row.label').first()).toHaveValue('Morgenkreis');
    await expect(rows.getByTestId('tw.row.label').last()).toHaveValue('Coaching');
    await expect(rows.getByTestId('tw.row.number')).toHaveText(['1', '2']);
    await expect(rows.nth(0).getByTestId('tw.row.start')).toHaveValue('08:00');

    // Saved for everyone: after a reload, the same grid; the settings sum it up.
    await page.reload();
    await expect(total).toHaveText(`${grid.length + 5} Zeitfenster pro Woche`);
    await page.getByTestId('tw.back').click();
    await expect(page.getByTestId('settings.timeWindows.summary')).toHaveText(
      'Mo, Di, Do: 6 · Mi, Fr: 2 und Morgenkreis, Coaching',
    );
  });

  test('time windows: an end before the start and an overlap name the days to correct, nothing is saved @UJ-17.E10', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openTimeWindows(page);
    const rows = page.getByTestId('tw.row');

    // Monday's second window 10:00–09:00.
    await rows.nth(1).getByTestId('tw.row.start').fill('10:00');
    await rows.nth(1).getByTestId('tw.row.end').fill('09:00');
    await expect(rows.nth(1).getByTestId('tw.row.error')).toHaveText('Das Ende muss nach dem Beginn liegen.');
    await expect(rows.getByTestId('tw.row.error')).toHaveCount(1);

    // Tuesday: the third window starts inside the second.
    await pickDay(page, 2);
    await rows.nth(2).getByTestId('tw.row.start').fill('10:30');
    await expect(rows.nth(2).getByTestId('tw.row.error')).toHaveText('Überschneidet sich mit Zeitfenster 2.');
    await expect(rows.nth(1).getByTestId('tw.row.error')).toHaveText('Überschneidet sich mit Zeitfenster 3.');
    await shot('UJ-17.E10', 'TimeWindows');

    await page.getByTestId('tw.save').click();
    await expect(page.getByTestId('tw.error')).toHaveText('Bitte zuerst die markierten Zeiten korrigieren (Mo, Di).');
    await expect(page.getByTestId('tw.state')).toHaveText('Nicht gespeichert');
    await shot('UJ-17.E10', 'TimeWindows');

    // Nothing was saved.
    await page.reload();
    await expect(page.getByTestId('tw.state')).toHaveText('Gespeichert');
    await expect(rows.nth(1).getByTestId('tw.row.start')).toHaveValue(monday[1]!.start);
    await expect(rows.nth(1).getByTestId('tw.row.end')).toHaveValue(monday[1]!.end);
    await pickDay(page, 2);
    await expect(rows.nth(2).getByTestId('tw.row.start')).toHaveValue(day(2)[2]!.start);
  });
});
