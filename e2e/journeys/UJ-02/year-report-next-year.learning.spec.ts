import { firstValueFrom } from 'rxjs';
import { YearReportStart } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import {
  KARIN,
  PETRA,
  RYSER,
  enter,
  finishReport,
  namePeople,
  onDay,
  reportWorld,
  setReader,
  templates,
} from '../../fixtures/year-report';

// UJ-02.E89 (slice 6B.9, feature learning, boards YearReportTemplate and PersonDetail; REQ-CUST-ACAD-069, -075): in the next school year the template comes along
// with everything but its days, its texts wait for a look, and the finished report of last year is read from the child's page.

test('UJ-02 the template of last year is taken over, its texts are checked, and last year’s report stays readable @UJ-02.E89', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, '2027-06-28T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await withRpc(page, server, async (rpc) => {
    await namePeople(rpc, w.template, 'Beobachtungen aus dem Schulalltag', ['Claudia Schmid']);
  });
  const daniel = await enter(await newPage(), server, mail, RYSER);
  await withRpc(daniel, server, (rpc) => finishReport(rpc, w.julia));
  await withRpc(page, server, (rpc) => setReader(rpc, w.template, 'Daniel Ryser', 'Petra Lang'));
  await createNextYear(page, server);
  await onDay(server, '2027-08-17T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  await importRoster(page);

  await page.goto('/year-reports/templates');
  await page.getByTestId('yr.templates.new').click();
  await page.getByTestId('yr.new.copy').filter({ hasText: 'Übernehmen: Mittelstufe · Lernwil, 2026/27' }).click();
  await expect(page.getByTestId('yr.new.level').locator('option:checked')).toHaveText('Mittelstufe');
  await expect(page.getByTestId('yr.new.language')).toHaveCount(0);
  await shot('UJ-02.E89', 'YearReportTemplate');
  await page.getByTestId('yr.new.create').click();
  await expect(page.getByTestId('yr.template.title')).toHaveText('Mittelstufe · Lernwil');
  await expect(page.getByTestId('yr.template.copied')).toContainText('Übernommen aus 2026/27, ohne die Fristen.');
  await expect(page.getByTestId('yr.template.copied')).toContainText('Standardtexte stehen erst in Berichten');
  const waiting = page.getByTestId('yr.block.check');
  const before = await waiting.count();
  await page.getByTestId('yr.block').filter({ hasText: 'Bitte prüfen' }).last().click();
  await expect(page.getByTestId('yr.panel.check')).toContainText('Aus 2026/27, bitte prüfen.');
  await shot('UJ-02.E89', 'YearReportTemplate');
  await page.getByTestId('yr.panel.confirm').click();
  await expect(page.getByTestId('yr.panel.check')).toHaveCount(0);
  await expect(waiting).toHaveCount(before - 1);
  await page.getByTestId('yr.tab.people').click();
  await expect(page.getByTestId('yr.named')).toContainText('Claudia Schmid');
  await expect(
    page.locator('[data-coach="Daniel Ryser"]').getByTestId('yr.pair.reader').locator('option:checked'),
  ).toHaveText('Petra Lang');
  await page.getByTestId('yr.tab.timeline').click();
  await expect(page.getByTestId('yr.timeline.due').first()).toHaveValue('');

  await page.goto(`/year-reports/templates/${w.template}`);
  await expect(page.getByTestId('yr.template.past')).toBeVisible();
  const all = await withRpc(page, server, (rpc) =>
    firstValueFrom(rpc.transport.request(templates, templates.methods.listYearReportTemplates, {})),
  );
  expect(all.templates.map((t) => t.past)).toEqual([false, true]);
  expect(all.starts).toContain(YearReportStart.YEAR_REPORT_START_SENTENCES);

  // Every teacher finds the finished report on the child's page.
  const petra = await enter(await newPage(), server, mail, PETRA);
  await petra.goto(`/student/${w.julia}`);
  const link = petra.getByTestId('person.yearReport');
  await expect(link).toContainText('Jahresbericht 2026/27');
  await link.scrollIntoViewIfNeeded();
  await shot('UJ-02.E89', 'PersonDetail', petra);
  await link.click();
  await expect(petra.getByTestId('yr.report.title')).toHaveText('Julia Widmer');
  await expect(petra.getByText('Text zu Gruppencoaching.')).toBeVisible();
  await expect(petra.getByTestId('yr.reading')).toHaveCount(0);
});
