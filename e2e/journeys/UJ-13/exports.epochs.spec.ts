import { expect, test } from '../../fixtures';
import { signInByLink } from '../../fixtures/login';
import { type HolzWorld, bytesOf, csvRows, downloadOf, holzWorld, trialIn } from '../../fixtures/exports';

// UJ-13.S3: the enrolments of an epoch go back to the existing system (slice 2E.1, feature epochs, board Exports):
// *Exporte* in the office's menu, the CSV with one row per enrolment, the download in the Verlauf.

test.describe('UJ-13 enrolments back to the existing system', () => {
  test('Exporte, Epoche 2, CSV herunterladen: einschreibungen-epoche-2.csv with a trial row, listed under Verlauf @UJ-13.S3', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    // A student with a login picks it on trial herself (Schnuppern: staff cannot enrol on trial), while the window is open.
    let trial!: HolzWorld['rest'][number];
    const w = await holzWorld(server, page, newPage, 9, async (offering, rest) => {
      trial = rest.find((s) => s.email && !s.persona && s.status === 'ACTIVE')!;
      const student = await newPage();
      await signInByLink(student, server, mail, trial.email);
      await trialIn(server, student, offering);
    });
    await server.quiesce();

    // The office's menu has Exporte, Tagblatt, Epochenpläne and Termine between Module and Einstellungen.
    await expect(page.getByTestId('shell.nav.modules')).toBeVisible();
    await expect(page.locator('nav.sk-menu a')).toHaveText([
      /^\s*Übersicht/,
      /^\s*Personen/,
      /^\s*Module/,
      /^\s*Exporte/,
      /^\s*Tagblatt/,
      /^\s*Epochenpläne/,
      /^\s*Termine/,
      /^\s*Einstellungen/,
    ]);
    await page.getByTestId('shell.nav.exports').click();
    await page.getByTestId('exports.epoch').selectOption({ label: 'Epoche 2' });
    await expect(page.getByTestId('exports.enrolments.title')).toHaveText('Einschreibungen Epoche 2');
    await expect(page.getByTestId('exports.enrolments.rows')).toHaveText('10 Zeilen');
    await expect(page.getByTestId('exports.missing')).toHaveCount(0);
    await expect(page.getByTestId('exports.enrolments.download')).toHaveText('CSV herunterladen');
    await shot('UJ-13.S3', 'Exports');

    const download = await downloadOf(page, () => page.getByTestId('exports.enrolments.download').click());
    expect(download.suggestedFilename()).toBe('einschreibungen-epoche-2.csv');
    const rows = csvRows(await bytesOf(download));
    expect(rows[0]).toEqual(['external_id', 'module_code', 'group', 'weekday', 'time_window', 'status', 'trial']);
    expect(rows).toHaveLength(11);
    // One row per enrolment with the student's external ID, the module code, weekday and window, the state and the trial flag.
    expect(
      rows
        .slice(1)
        .map((r) => r[0])
        .sort(),
    ).toEqual([...w.enrolled, trial].map((s) => s.externalId).sort());
    for (const r of rows.slice(1)) {
      expect(r.slice(1, 5)).toEqual(['WER-002', '', 'Tue', '13:30-15:45']);
    }
    const byId = (s: { externalId: string }) => rows.find((r) => r[0] === s.externalId)!;
    expect(byId(trial).slice(5)).toEqual(['CONFIRMED', 'true']);
    expect(w.enrolled.map((s) => byId(s).slice(5))).toEqual(w.enrolled.map(() => ['CONFIRMED', 'false']));

    // The download is under Verlauf: time, export, by whom, Heruntergeladen, row count.
    const row = page.getByTestId('exports.history.row');
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('exports.history.what')).toHaveText('Einschreibungen CSV · Epoche 2');
    await expect(row.getByTestId('exports.history.by')).toHaveText('Karin Tobler');
    await expect(row.getByTestId('exports.history.status')).toHaveText('Heruntergeladen');
    await expect(row.getByTestId('exports.history.detail')).toHaveText('10 Zeilen');
    await expect(row.getByTestId('exports.history.override')).toHaveCount(0);
    await shot('UJ-13.S3', 'Exports');
  });
});
