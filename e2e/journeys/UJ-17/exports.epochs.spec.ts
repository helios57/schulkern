import { expect, test } from '../../fixtures';
import { bytesOf, csvRows, downloadOf, handAdded, holzWorld } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';

// UJ-17.S42, E19: *Exporte* of the office (slice 2E.1, feature epochs, board Exports): the participant lists of the
// offerings as CSV and A4 PDF with the history of the downloads, and the warning before the enrolments leave
// although people lack an external ID (UJ-13.S3 has the enrolments CSV itself).

test.describe('UJ-17 exports', () => {
  test('Teilnehmerlisten: the line under the choice, CSV and PDF equal the teacher’s, two rows in the Verlauf @UJ-17.S42 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 10);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.getByTestId('shell.nav.exports').click();
    await expect(andrea.getByTestId('exports.title')).toHaveText('Exporte');
    await expect(andrea.getByTestId('exports.history.none')).toBeVisible();

    await andrea.getByTestId('exports.offering').selectOption({ label: 'Holzwerkstatt II' });
    await expect(andrea.getByTestId('exports.offering.meta')).toHaveText(
      'Di 13:30–15:45 · Lukas Meier · 10 Teilnehmende · WER-002',
    );
    await shot('UJ-17.S42', 'Exports', andrea);
    const csv = await bytesOf(await downloadOf(andrea, () => andrea.getByTestId('exports.list.csv').click()));
    await expect(andrea.getByTestId('exports.note')).toContainText('teilnehmende-WER-002.csv');
    const pdf = await bytesOf(await downloadOf(andrea, () => andrea.getByTestId('exports.list.pdf').click()));
    expect(csvRows(csv)).toHaveLength(11);

    // Verlauf: two rows, newest first, with the person, the target, the state and the number.
    const rows = andrea.getByTestId('exports.history.row');
    await expect(rows).toHaveCount(2);
    await expect(rows.nth(0).getByTestId('exports.history.what')).toHaveText('Teilnehmerliste PDF · Holzwerkstatt II');
    await expect(rows.nth(1).getByTestId('exports.history.what')).toHaveText('Teilnehmerliste CSV · Holzwerkstatt II');
    for (const i of [0, 1]) {
      await expect(rows.nth(i).getByTestId('exports.history.by')).toHaveText('Andrea Brunner');
      await expect(rows.nth(i).getByTestId('exports.history.target')).toHaveText('Download');
      await expect(rows.nth(i).getByTestId('exports.history.status')).toHaveText('Heruntergeladen');
      await expect(rows.nth(i).getByTestId('exports.history.detail')).toHaveText('10 Teilnehmende');
      await expect(rows.nth(i).getByTestId('exports.history.override')).toHaveCount(0);
      await expect(rows.nth(i).getByTestId('exports.history.time')).toHaveText(/12\.10\.2026, 09:\d\d/);
    }
    await shot('UJ-17.S42', 'Exports', andrea);

    // The files equal the teacher's own (UJ-16.S9, S10).
    await w.lukas.goto(`/modules/offering/${w.offering}`);
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(10);
    const teachersCsv = await bytesOf(await downloadOf(w.lukas, () => w.lukas.getByTestId('list.csv').click()));
    const teachersPdf = await bytesOf(await downloadOf(w.lukas, () => w.lukas.getByTestId('list.pdf').click()));
    expect(csv.equals(teachersCsv)).toBe(true);
    expect(pdf.equals(teachersPdf)).toBe(true);
    // Her downloads are in the history as well, under her name.
    await andrea.reload();
    await expect(andrea.getByTestId('exports.history.row')).toHaveCount(4);
    await expect(andrea.getByTestId('exports.history.by').first()).toHaveText('Lukas Meier');
  });

  test('Fehlende externe ID: the warning, the button Trotzdem exportieren, the reason, Override in the Verlauf and one audit row @UJ-17.E19', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 0);
    const added = await handAdded(server, w);
    expect(added).toHaveLength(2);
    await page.getByTestId('shell.nav.exports').click();
    await expect(page.getByTestId('exports.enrolments.rows')).toHaveText('2 Zeilen');

    // The warning names the people, with the way to them; the button changes its name.
    await expect(page.getByTestId('exports.missing.title')).toHaveText('2 Personen haben keine externe ID.');
    await expect(page.getByTestId('exports.missing.people')).toHaveText('Personen ansehen');
    await expect(page.getByTestId('exports.missing.people')).toHaveAttribute('href', '/people');
    await expect(page.getByTestId('exports.enrolments.download')).toHaveText('Trotzdem exportieren');

    // Without a reason nothing leaves.
    await page.getByTestId('exports.enrolments.download').click();
    await expect(page.getByTestId('exports.reason.required')).toHaveText('Bitte eine Begründung angeben.');
    await expect(page.getByTestId('exports.history.none')).toBeVisible();
    await shot('UJ-17.E19', 'Exports');

    // With one the CSV is downloaded, their ID fields are empty, the history says Override.
    await page.getByTestId('exports.reason').fill('Die Schulverwaltung erfasst sie am Montag nach');
    const download = await downloadOf(page, () => page.getByTestId('exports.enrolments.download').click());
    expect(download.suggestedFilename()).toBe('einschreibungen-epoche-2.csv');
    const rows = csvRows(await bytesOf(download));
    expect(rows[0]).toEqual(['external_id', 'module_code', 'group', 'weekday', 'time_window', 'status', 'trial']);
    expect(rows.slice(1).map((r) => r[0])).toEqual(['', '']);
    const row = page.getByTestId('exports.history.row');
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('exports.history.what')).toHaveText('Einschreibungen CSV · Epoche 2');
    await expect(row.getByTestId('exports.history.override')).toHaveText('Override');
    await expect(row.getByTestId('exports.history.detail')).toHaveText('2 Zeilen');
    await shot('UJ-17.E19', 'Exports');

    // One audit row with the reason and the Override mark.
    await page.goto('/audit');
    const audit = page.getByTestId('audit.row').filter({ hasText: 'Einschreibungen Epoche 2 exportiert' });
    await expect(audit).toHaveCount(1);
    await expect(audit.getByTestId('audit.reason')).toHaveText('Die Schulverwaltung erfasst sie am Montag nach');
    await expect(audit.getByTestId('audit.action.chip')).toHaveText('Ausnahme');
  });
});
