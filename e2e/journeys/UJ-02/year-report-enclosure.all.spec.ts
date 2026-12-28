import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { bytesOf, downloadOf, pdfPageLines } from '../../fixtures/exports';
import { saveOverview } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { NORA_NAME, subjectsWorld } from '../../fixtures/subjects-world';
import { FINISH_DAY, LUKAS, enter, openReport, writeAll } from '../../fixtures/year-report';

// UJ-02.S128 (slice 9B.52, #552 and #553; features learning and epochs, boards YearReportTemplate, YearReport, YearReportPdf and YearReportFamily;
// REQ-CUST-ACAD-078, -102): the school encloses the whole evaluation of the year instead of the overview alone; what is finished keeps it, with its words.

test('UJ-02 the report of Nora encloses the whole evaluation; what the school changes afterwards does not reach it @UJ-02.S128 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await subjectsWorld(server, karin, mail, FINISH_DAY);
  const nora = w.ids.get(NORA_NAME)!;
  await karin.goto('/year-reports/templates');
  await karin.getByRole('link', { name: 'Oberstufe · Lernwil' }).first().click();
  const encloses = karin.getByTestId('yr.template.encloses');
  await expect(encloses.locator('option:checked')).toHaveText('Nur die Modulübersicht');
  await encloses.selectOption({ label: 'Die ganze Jahresauswertung' });
  await expect(encloses).toBeEnabled();
  await shot('UJ-02.S128', 'YearReportTemplate', karin);

  await enter(page, server, mail, LUKAS);
  await withRpc(page, server, (rpc) => writeAll(rpc, nora));
  await openReport(page, nora, NORA_NAME);
  const enclosure = page.getByTestId('yr.enclosure');
  await expect(enclosure).toContainText('Beilage: Jahresauswertung');
  await enclosure.locator('summary').click();
  await expect(enclosure.getByTestId('yr.overview.figures')).toContainText('6,5 WS');
  await expect(enclosure.getByTestId('yr.overview.epochs')).toContainText('Epoche 2');
  await expect(enclosure.getByTestId('yr.overview.subjects')).toContainText('Mathematik');
  await expect(enclosure.getByTestId('yr.overview.row')).toHaveCount(6);
  await expect(enclosure.getByTestId('box')).toContainText('sieben bis acht Wochen');
  await shot('UJ-02.S128', 'YearReport');

  await page.getByTestId('yr.finish.open').click();
  await page.getByTestId('yr.finish.reason').fill('Die Entwürfe stimmen.');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finished')).toContainText('Version 1');
  const file = async () => bytesOf(await downloadOf(page, () => page.getByTestId('yr.finished.pdf').click()));
  const finished = await file();
  const words = pdfPageLines(finished).flat().join(' ');
  for (const x of ['Wochenstunden nach Fach', 'Algebra · Mathematik', 'nicht abgeschl.', 'sieben bis acht Wochen'])
    expect(words).toContain(x);

  await withRpc(karin, server, (admin) => saveOverview(admin, { title: 'Neu', body: 'Andere Worte.' }));
  await encloses.selectOption({ label: 'Nur die Modulübersicht' });
  await expect(encloses).toBeEnabled();
  const mirjam = await enter(await newPage(), server, mail, seed.people.mirjam.email);
  await mirjam.goto('/documents');
  await mirjam.getByTestId('docs.child.choose').filter({ hasText: NORA.firstName }).click();
  await mirjam.getByTestId('docs.row').filter({ hasText: 'Ausbildungsbericht' }).getByTestId('docs.row.read').click();
  await expect(mirjam.getByTestId('yr.overview.figures')).toContainText('6,5 WS');
  await expect(mirjam.getByTestId('box')).toContainText('sieben bis acht Wochen');
  await shot('UJ-02.S128', 'YearReportFamily', mirjam);
  expect((await file()).equals(finished)).toBe(true);
});
