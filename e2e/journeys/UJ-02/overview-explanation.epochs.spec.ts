import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { noraNow, reportPdf, reportWorld, saveOverview } from '../../fixtures/reports';

// UJ-02.S127 (slice 9B.52, #552; feature epochs, boards Reports, CoachReports and ReportYearPdf; REQ-CUST-ACAD-102): the explanation of the school stands at
// the modules of the year, on the page and in the PDF, also in the one the coach prints; an empty text leaves no box.

const BODY =
  'Das Schuljahr an der {Schule} hat Epochen von sechs bis sieben Wochen.\n- Verlangt: **{Mindestprozent} %**\n\nwww.spiel-schule.example.ch/' +
  'modulabschluss'.repeat(6);

test('UJ-02 Nora and her coach read the new words of the school at the modules of the year, online and in the PDF @UJ-02.S127 @phone', async ({
  server,
  mail,
  newPage,
  shot,
}) => {
  const { office: karin, lukas } = await reportWorld(server, mail, newPage);
  await withRpc(karin, server, (admin) => saveOverview(admin, { title: 'Erklärungen', body: BODY, passPercent: 70 }));

  const nora = await noraNow(newPage, server, mail);
  await nora.goto('/plan/report');
  await expect(nora.getByTestId('rp.tile.enrolled')).toBeVisible();
  await nora.getByTestId('rp.view.year').click();
  const box = nora.getByTestId('box');
  await expect(box.getByTestId('box.title')).toHaveText('Erklärungen');
  await expect(box).toContainText('Das Schuljahr an der Spiel-Schule hat Epochen von sechs bis sieben Wochen.');
  await expect(box).toContainText('modulabschluss'.repeat(6));
  await expect(box.getByRole('listitem')).toHaveText('Verlangt: 70 %');
  await shot('UJ-02.S127', 'Reports', nora);
  const words = pdfLines(await reportPdf(nora)).join(' ');
  expect(words).toContain('Epochen von sechs bis sieben Wochen.');
  expect(words).toContain('nicht abgeschl.');

  await lukas.goto('/coachees/reports');
  await lukas.getByTestId('cr.view.year').click();
  await lukas.getByTestId('cr.row.name').filter({ hasText: 'Nora' }).click();
  await shot('UJ-02.S127', 'CoachReports', lukas);
  const printed = await bytesOf(await downloadOf(lukas, () => lukas.getByTestId('cr.detail.pdf').click()));
  expect(pdfLines(printed).join(' ')).toContain('Epochen von sechs bis sieben Wochen.');

  // Without a text there is no box; the open page follows.
  await withRpc(karin, server, (admin) => saveOverview(admin, { body: '' }));
  await expect(box).toHaveCount(0);
  await expect(nora.getByTestId('ry.row').first()).toBeVisible();
  expect(pdfLines(await reportPdf(nora)).join(' ')).not.toContain('Erklärungen');
});
