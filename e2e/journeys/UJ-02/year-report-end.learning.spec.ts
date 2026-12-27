import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { YearReportSigner } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { KATRIN } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import { sign, signerOf } from '../../fixtures/signature';
import {
  FAMILY_DAY,
  FINISH_DAY,
  KARIN,
  RYSER,
  enter,
  finishReport,
  getTemplate,
  onDay,
  openReport,
  reportWorld,
  setSigner,
  setTimeline,
  setVisible,
  templates,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.S120, S121, S126 (slice 9B.51, #548, #553; feature learning, boards YearReportTemplate, YearReport, YearReportPdf and YearReportFamily; REQ-CUST-ACAD-069,
// -101): the place, the date, the line of the school, the signature and the name at the end of a report. That a finished report keeps its end (E109) and what is
// missing before finishing (E110): Go tests.

const JULY = { day: { year: 2027, month: 7, day: 1 }, monthOnly: true };
const LINE = 'für das Team der Spiel-Schule';

const finishedPdf = async (page: Page) =>
  pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('yr.finished.pdf').click()))).join('\n');

test('UJ-02 the school leadership signs the reports: place, date, line, picture and name, on the page, in the PDF and at home @UJ-02.S120 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, FINISH_DAY);
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await withRpc(page, server, async (rpc) => {
    await signerOf(rpc, 'Lernwil', 'Karin Tobler');
    await sign(rpc, page);
    await setVisible(rpc, w.template, { year: 2027, month: 6, day: 30 });
  });
  await page.goto(`/year-reports/templates/${w.template}`);
  const signer = page.getByTestId('yr.ending.signer');
  await expect(signer.locator('option:checked')).toHaveText('Niemand');
  await expect(page.getByTestId('yr.ending.line')).toHaveCount(0);
  await signer.selectOption({ label: 'Schulleitung' });
  await expect(page.getByTestId('yr.ending.date')).toHaveText('Noch kein Datum. Du setzt es im Fahrplan.');
  await page.getByTestId('yr.ending.line').fill(LINE);
  await page.getByTestId('yr.ending.line').blur();
  await expect(page.getByTestId('yr.ending.line.status')).toHaveText('Gespeichert um 14:05');
  await page.getByTestId('yr.tab.timeline').click();
  const dated = page.getByTestId('yr.timeline.dated');
  await dated.fill('im Sommer');
  await dated.blur();
  await expect(page.getByTestId('yr.timeline.dated.error')).toContainText('einen Monat wie 07.2027');
  await dated.fill('Juli 2027');
  await dated.blur();
  await expect(page.getByTestId('yr.timeline.dated.error')).toHaveCount(0);
  await expect(page.getByTestId('yr.timeline.stages.status')).toHaveText('Gespeichert');
  await shot('UJ-02.S120', 'YearReportTemplate');
  await page.reload();
  await expect(dated).toHaveValue('Juli 2027');
  await page.getByTestId('yr.tab.structure').click();
  await expect(page.getByTestId('yr.ending.date')).toHaveText('Datum: Juli 2027. Du änderst es im Fahrplan.');
  await shot('UJ-02.S120', 'YearReportTemplate');

  const daniel = await enter(await newPage(), server, mail, RYSER);
  await withRpc(daniel, server, (rpc) => writeAll(rpc, w.julia));
  await openReport(daniel, w.julia, 'Julia Widmer');
  const draft = await downloadOf(daniel, () => daniel.getByTestId('yr.finish.preview').click());
  const drafted = pdfLines(await bytesOf(draft)).join('\n');
  await daniel.getByTestId('yr.finish.open').click();
  await expect(daniel.getByTestId('yr.finish.complete')).toBeVisible();
  await expect(daniel.getByTestId('yr.finish.noSignature')).toHaveCount(0);
  await daniel.getByTestId('yr.finish.go').click();
  const ends = async (on: Page) => {
    await expect(on.getByTestId('yr.end.date')).toHaveText('Lernwil, Juli 2027');
    await expect(on.getByTestId('yr.end.line')).toHaveText(LINE);
    await expect(on.getByTestId('yr.end.signature')).toBeVisible();
    await expect(on.getByTestId('yr.end.name')).toHaveText('Karin Tobler');
  };
  await ends(daniel);
  await shot('UJ-02.S120', 'YearReport', daniel);
  for (const text of [drafted, await finishedPdf(daniel)])
    expect(text).toMatch(new RegExp(`Lernwil, Juli 2027\\n${LINE}\\nKarin Tobler`));

  await onDay(server, FAMILY_DAY);
  const katrin = await enter(await newPage(), server, mail, KATRIN.email);
  await katrin.goto('/documents');
  await katrin.getByTestId('docs.row').first().getByRole('link').first().click();
  await ends(katrin);
  await shot('UJ-02.S120', 'YearReportFamily', katrin);
});

test('UJ-02 the coach of the child signs: without a picture there is room by hand, with one it stands there @UJ-02.S121 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, FINISH_DAY);
  const karin = await enter(await newPage(), server, mail, KARIN);
  const w = await reportWorld(server, karin);
  await withRpc(karin, server, async (rpc) => {
    await setTimeline(rpc, w.template, { due: [undefined, undefined, undefined, undefined], dated: JULY });
    await setSigner(rpc, w.template, YearReportSigner.YEAR_REPORT_SIGNER_COACH);
  });
  await enter(page, server, mail, RYSER);
  await withRpc(page, server, (rpc) => writeAll(rpc, w.julia));
  await openReport(page, w.julia, 'Julia Widmer');
  await page.getByTestId('yr.finish.open').click();
  await expect(page.getByTestId('yr.finish.noSignature')).toContainText('Platz für die Unterschrift von Hand');
  await shot('UJ-02.S121', 'YearReport');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.end.date')).toHaveText('Lernwil, Juli 2027');
  await expect(page.getByTestId('yr.end.line')).toHaveCount(0);
  await expect(page.getByTestId('yr.end.room')).toBeAttached();
  await expect(page.getByTestId('yr.end.name')).toHaveText('Daniel Ryser');
  expect(await finishedPdf(page)).toContain('Lernwil, Juli 2027\nDaniel Ryser');

  await withRpc(page, server, async (rpc) => {
    await sign(rpc, page);
    await finishReport(rpc, w.levin);
  });
  await openReport(page, w.levin, 'Levin Kaufmann');
  await expect(page.getByTestId('yr.end.signature')).toBeVisible();
  await expect(page.getByTestId('yr.end.name')).toHaveText('Daniel Ryser');
  await shot('UJ-02.S121', 'YearReport');
  // What is finished stays as it was.
  await openReport(page, w.julia, 'Julia Widmer');
  await expect(page.getByTestId('yr.end.name')).toHaveText('Daniel Ryser');
  await expect(page.getByTestId('yr.end.signature')).toHaveCount(0);
});

test('UJ-02 the template of last year comes along with its days, on the same weekday of the new school year @UJ-02.S126 @phone', async ({
  page,
  server,
  mail,
  shot,
}) => {
  await onDay(server, '2027-06-28T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await withRpc(page, server, async (rpc) => {
    await setTimeline(rpc, w.template, { dated: JULY });
    await setSigner(rpc, w.template, YearReportSigner.YEAR_REPORT_SIGNER_LEADERSHIP, LINE);
  });
  await createNextYear(page, server);
  await onDay(server, '2027-08-17T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  await importRoster(page);
  await page.goto('/year-reports/templates');
  await page.getByTestId('yr.templates.new').click();
  const copy = page.getByTestId('yr.new.copy').filter({ hasText: 'Übernehmen: Mittelstufe · Lernwil, 2026/27' });
  await expect(copy).toContainText('auf denselben Wochentag im neuen Schuljahr');
  await copy.click();
  await page.getByTestId('yr.new.create').click();
  await expect(page.getByTestId('yr.template.copied')).toContainText('Die Fristen stehen auf demselben Wochentag');
  await expect(page.getByTestId('yr.ending.signer').locator('option:checked')).toHaveText('Schulleitung');
  await expect(page.getByTestId('yr.ending.line')).toHaveValue(LINE);
  await page.getByTestId('yr.tab.timeline').click();
  // Monday 31.05.2027 becomes Monday 29.05.2028.
  await expect(page.getByTestId('yr.timeline.open')).toHaveValue('01.05.2028');
  const due = page.getByTestId('yr.timeline.due');
  for (const [i, day] of ['29.05.2028', '12.06.2028', '19.06.2028', '26.06.2028'].entries())
    await expect(due.nth(i)).toHaveValue(day);
  await expect(page.getByTestId('yr.timeline.dated')).toHaveValue('Juli 2028');
  await shot('UJ-02.S126', 'YearReportTemplate');
  // The template of last year keeps its own.
  const days = await withRpc(page, server, async (rpc) => {
    const all = await firstValueFrom(rpc.transport.request(templates, templates.methods.listYearReportTemplates, {}));
    return (await getTemplate(rpc, all.templates.find((t) => t.past)!.templateId)).stages.map((s) => s.dueOn?.day);
  });
  expect(days).toEqual([31, 14, 21, 28]);
});
