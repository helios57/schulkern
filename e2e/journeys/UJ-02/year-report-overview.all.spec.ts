import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { NOT_DONE, entry, recordWith } from '../../fixtures/completions';
import { bytesOf, downloadOf, pdfPageLines } from '../../fixtures/exports';
import { seed } from '../../fixtures/seed';
import { NORA_NAME, SOLAR, subjectsWorld } from '../../fixtures/subjects-world';
import { YearReportStart } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import {
  FINISH_DAY,
  KARIN,
  LUKAS,
  MIRIAM,
  createTemplate,
  enter,
  onDay,
  openReport,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.S98 (slice 6B.6, features learning and epochs, boards YearReport, YearReportTemplate, YearReportPdf and YearReportFamily; REQ-CUST-ACAD-078): the
// table of the yearly evaluation is the last page of the report and keeps the numbers of the day it was finished.

const MIRJAM = seed.people.mirjam.email;

test('UJ-02 the last page of Nora’s report is the table of her evaluation; a completion that changes later does not reach it @UJ-02.S98 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await subjectsWorld(server, karin, mail, FINISH_DAY);
  const nora = w.ids.get(NORA_NAME)!;
  await enter(page, server, mail, LUKAS);
  await withRpc(page, server, (rpc) => writeAll(rpc, nora));
  await openReport(page, nora, NORA_NAME);
  const enclosure = page.getByTestId('yr.enclosure');
  await expect(enclosure).toContainText('Beilage: Modulübersicht 2026/27');
  await enclosure.locator('summary').click();
  const rows = enclosure.getByTestId('yr.overview.row');
  await expect(rows).toHaveCount(6);
  await expect(rows.filter({ hasText: 'Geometrie' }).locator('td')).toHaveText(['', '1', '', '']);
  await expect(rows.filter({ hasText: 'Conversation' }).locator('td')).toHaveText(['', '', '1', '']);
  // Her self module has no completion yet.
  await expect(rows.filter({ hasText: SOLAR }).locator('td')).toHaveText(['', '', '', '1,5']);
  await expect(enclosure).not.toContainText('Klassenrat');
  await expect(enclosure).not.toContainText('Lernzeit');
  await expect(enclosure.getByTestId('yr.overview.share').nth(1)).toHaveText(
    '57 % der WS abgeschlossen (2 von 3,5 WS)',
  );
  await shot('UJ-02.S98', 'YearReport');

  await page.getByTestId('yr.finish.open').click();
  await page.getByTestId('yr.finish.reason').fill('Die Entwürfe stimmen.');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finished')).toContainText('Version 1');
  const pages = pdfPageLines(await bytesOf(await downloadOf(page, () => page.getByTestId('yr.finished.pdf').click())));
  const last = pages.at(-1)!;
  expect(last).toContain('Modulübersicht 2026/27');
  expect(last).toContain('Algebra · Mathematik');
  expect(last).toContain('57 % der WS abgeschlossen (2 von 3,5 WS)');
  expect(last.join('\n')).not.toMatch(/Klassenrat|Lernzeit/);
  expect(pages[0]).toContain(`Ausbildungsbericht ${NORA_NAME}`);

  // The evaluation goes on, the finished report does not.
  await onDay(server, '2027-06-28T09:00:00+02:00');
  await enter(karin, server, mail, KARIN);
  await withRpc(karin, server, (admin) =>
    recordWith(admin, w.offerings.get('Geometrie 2')!, [entry(nora, NOT_DONE, { comment: 'Der Test fehlt.' })]),
  );
  const mirjam = await enter(await newPage(), server, mail, MIRJAM);
  await mirjam.goto('/documents');
  await mirjam.getByTestId('docs.child.choose').filter({ hasText: NORA.firstName }).click();
  await mirjam.getByTestId('docs.row').filter({ hasText: 'Ausbildungsbericht' }).getByTestId('docs.row.read').click();
  await expect(mirjam.getByTestId('yr.article.overview')).toHaveText('Modulübersicht 2026/27');
  await expect(mirjam.getByTestId('yr.overview.row').filter({ hasText: 'Geometrie' }).locator('td')).toHaveText([
    '',
    '1',
    '',
    '',
  ]);
  await shot('UJ-02.S98', 'YearReportFamily', mirjam);

  // A level without completion sheets has none, and the template says why.
  const id = await withRpc(karin, server, (admin) =>
    createTemplate(admin, 'Kindergarten', 'Spielhausen', YearReportStart.YEAR_REPORT_START_SUBJECTS),
  );
  await karin.goto(`/year-reports/templates/${id}`);
  await expect(karin.getByTestId('yr.template.encloses').locator('option:checked')).toHaveText(
    'Nur die Modulübersicht',
  );
  await expect(karin.getByTestId('yr.template.encloses.help')).toContainText('nur auf Stufen mit Abschlussblättern');
  await shot('UJ-02.S98', 'YearReportTemplate', karin);
  const miriam = await enter(await newPage(), server, mail, MIRIAM);
  await openReport(miriam, w.ids.get('Ben Aeschlimann')!, 'Ben Aeschlimann');
  await expect(miriam.getByTestId('yr.fields')).toBeVisible();
  await expect(miriam.getByTestId('yr.enclosure')).toHaveCount(0);
});
