import { expect, test } from '../../fixtures';
import { DONE, NOT_DONE, chooseStatus, enter } from '../../fixtures/completions';
import { holzWorld } from '../../fixtures/exports';
import { goalsAndPass } from '../../fixtures/sheet';

// UJ-16.E11: the completion sheet (slices 2F.2 and 2F.9, feature epochs, board TeacherModule; REQ-CUST-ACAD-018). Lukas Meier records
// the completions of Holzwerkstatt II on 2026-12-15, in the closing week: the sheet holds the assessment date, *Verlangt* (pre-filled
// with the pass mark of the offering, shown and never enforced), any number of upgrades and a rating of each learning goal; each value
// is saved as he enters it. An upgrade before the assessment and one outside 0-100 are field errors and are not saved; the upgrade with
// neither date nor percent is saved, and the other values and rows stay saved.

test.describe('UJ-16 the completion sheet', () => {
  test('an upgrade before the assessment and one with 120 % are field errors, one with neither is saved, the other values and rows are saved @UJ-16.E11', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 3);
    await goalsAndPass(server, w.office, w.offering, 'Holzwerkstatt II', ['Sägen', 'Schleifen', 'Planen'], 60);
    await server.clock.set('2026-12-15T09:00:00+01:00');
    await server.quiesce();
    await w.lukas.goto(`/modules/offering/${w.offering}?tab=completion`);
    const rows = w.lukas.getByTestId('cmp.row');
    await expect(rows).toHaveCount(3);

    // The sheet of the first row: Verlangt starts at the pass mark, which is shown and not enforced (45 % of 60 % is saved as Abgeschlossen).
    const first = rows.nth(0);
    await chooseStatus(first, DONE);
    await first.getByTestId('cmp.sheet').click();
    await expect(first.getByTestId('cmp.required')).toHaveValue('60');
    await expect(first.getByTestId('cmp.pass')).toHaveText(
      'Bestehensgrenze des Angebots: 60 %. Sie wird angezeigt, nicht erzwungen.',
    );
    await enter(first.getByTestId('cmp.assessed'), '2026-12-15');
    await enter(first.getByTestId('cmp.tests'), '45');
    await expect(first.getByTestId('cmp.row.saved')).toBeVisible();

    // An upgrade dated before the assessment, then one with 120 %, then one with neither: the first two are field errors, the third
    // is saved (both parts are optional).
    const upgrades = first.getByTestId('cmp.upgrade');
    await first.getByTestId('cmp.upgrade.add').click();
    await expect(upgrades).toHaveCount(1);
    await expect(first.getByTestId('cmp.row.saved')).toBeVisible();
    await enter(upgrades.nth(0).getByTestId('cmp.upgrade.on'), '2026-12-10');
    await expect(first.getByText('Das Upgrade liegt vor der Lernkontrolle.')).toBeVisible();
    await first.getByTestId('cmp.upgrade.add').click();
    await enter(upgrades.nth(1).getByTestId('cmp.upgrade.pct'), '120');
    await expect(first.getByText('Zwischen 0 und 100 %.')).toBeVisible();
    await first.getByTestId('cmp.upgrade.add').click();
    await expect(upgrades).toHaveCount(3);
    await shot('UJ-16.E11', 'TeacherModule', w.lukas);

    // The other rows stay saved, the second with a rating of two of the three goals.
    await chooseStatus(rows.nth(1), DONE);
    await chooseStatus(rows.nth(2), NOT_DONE);
    await rows.nth(1).getByTestId('cmp.sheet').click();
    const goals = rows.nth(1).getByTestId('cmp.goal');
    await expect(goals).toHaveCount(3);
    await goals.nth(0).getByRole('button', { name: 'sehr gut' }).click();
    await goals.nth(1).getByRole('button', { name: 'noch am Üben' }).click();
    await expect(rows.nth(1).getByTestId('cmp.row.saved')).toBeVisible();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('3 von 3 eingetragen');

    // The sheet is kept: the dates, the percents, the ratings, the goals as they were copied; the upgrade values with an error are not.
    await w.lukas.reload();
    await expect(rows).toHaveCount(3);
    await first.getByTestId('cmp.sheet').click();
    await expect(first.getByTestId('cmp.assessed')).toHaveValue('2026-12-15');
    await expect(first.getByTestId('cmp.tests')).toHaveValue('45');
    await expect(first.getByTestId('cmp.required')).toHaveValue('60');
    await expect(upgrades).toHaveCount(3);
    for (let i = 0; i < 3; i++) {
      await expect(upgrades.nth(i).getByTestId('cmp.upgrade.on')).toHaveValue('');
      await expect(upgrades.nth(i).getByTestId('cmp.upgrade.pct')).toHaveValue('');
    }
    await rows.nth(1).getByTestId('cmp.sheet').click();
    await expect(rows.nth(1).getByTestId('cmp.goal.text')).toHaveText(['Sägen', 'Schleifen', 'Planen']);
    await expect(rows.nth(1).getByTestId('cmp.goal').nth(0).getByRole('button', { name: 'sehr gut' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await expect(rows.nth(1).getByTestId('cmp.goal').nth(2).locator('[aria-pressed="true"]')).toHaveCount(0);
    await expect(rows.nth(2).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
  });
});
