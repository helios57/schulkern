import { expect, test } from '../../fixtures';
import { holzWorld } from '../../fixtures/exports';
import { goalsAndPass } from '../../fixtures/sheet';

// UJ-16.E11: the completion sheet (slice 2F.2, feature epochs, board TeacherModule; REQ-CUST-ACAD-018). Lukas Meier records the
// completions of Holzwerkstatt II on 2026-12-15, in the closing week: the sheet holds the assessment date, *Verlangt* (pre-filled with
// the pass mark of the offering, shown and never enforced), the second attempt and a rating of each learning goal. A second attempt
// before the assessment and a second-attempt percent without a date are field errors; the other rows are saved, these not.

test.describe('UJ-16 the completion sheet', () => {
  test('a second attempt before the assessment and a percent without a date are field errors, the other rows are saved @UJ-16.E11', async ({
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
    await rows.nth(0).getByTestId('cmp.yes').click();
    await rows.nth(0).getByTestId('cmp.sheet').click();
    await expect(rows.nth(0).getByTestId('cmp.required')).toHaveValue('60');
    await expect(rows.nth(0).getByTestId('cmp.pass')).toHaveText(
      'Bestehensgrenze des Angebots: 60 %. Sie wird angezeigt, nicht erzwungen.',
    );
    await rows.nth(0).getByTestId('cmp.assessed').fill('2026-12-15');
    await rows.nth(0).getByTestId('cmp.tests').fill('45');
    await rows.nth(0).getByTestId('cmp.retake.on').fill('2026-12-10');
    await rows.nth(0).getByTestId('cmp.retake.pct').fill('70');
    // The second row has a percent without a date; the third is plain.
    await rows.nth(1).getByTestId('cmp.yes').click();
    await rows.nth(1).getByTestId('cmp.sheet').click();
    await rows.nth(1).getByTestId('cmp.assessed').fill('2026-12-15');
    await rows.nth(1).getByTestId('cmp.retake.pct').fill('70');
    await rows.nth(2).getByTestId('cmp.no').click();
    await w.lukas.getByTestId('cmp.save').click();

    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('1 von 3 eingetragen');
    await expect(rows.nth(0).getByText('Der zweite Versuch liegt vor der Lernkontrolle.')).toBeVisible();
    await expect(rows.nth(1).getByText('Datum des zweiten Versuchs fehlt.')).toBeVisible();
    await expect(rows.nth(0).getByTestId('cmp.state')).toHaveText('Offen');
    await expect(rows.nth(1).getByTestId('cmp.state')).toHaveText('Offen');
    await expect(rows.nth(2).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Änderungen noch nicht gespeichert.');
    await shot('UJ-16.E11', 'TeacherModule', w.lukas);

    // Corrected, and with a rating for each of two goals (the third stays unrated), both rows are saved.
    await rows.nth(0).getByTestId('cmp.retake.on').fill('2026-12-17');
    await rows.nth(1).getByTestId('cmp.retake.on').fill('2026-12-17');
    const goals = rows.nth(0).getByTestId('cmp.goal');
    await expect(goals).toHaveCount(3);
    await goals.nth(0).getByRole('button', { name: 'sehr gut' }).click();
    await goals.nth(1).getByRole('button', { name: 'noch am Üben' }).click();
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('3 von 3 eingetragen');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');

    // The sheet is kept: the dates, the percents, the ratings, the goals as they were copied.
    await w.lukas.reload();
    await expect(rows).toHaveCount(3);
    await rows.nth(0).getByTestId('cmp.sheet').click();
    await expect(rows.nth(0).getByTestId('cmp.assessed')).toHaveValue('2026-12-15');
    await expect(rows.nth(0).getByTestId('cmp.retake.on')).toHaveValue('2026-12-17');
    await expect(rows.nth(0).getByTestId('cmp.retake.pct')).toHaveValue('70');
    await expect(rows.nth(0).getByTestId('cmp.tests')).toHaveValue('45');
    await expect(rows.nth(0).getByTestId('cmp.required')).toHaveValue('60');
    await expect(rows.nth(0).getByTestId('cmp.goal.text')).toHaveText(['Sägen', 'Schleifen', 'Planen']);
    await expect(rows.nth(0).getByTestId('cmp.goal').nth(0).getByRole('button', { name: 'sehr gut' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await expect(rows.nth(0).getByTestId('cmp.goal').nth(2).locator('[aria-pressed="true"]')).toHaveCount(0);
  });
});
