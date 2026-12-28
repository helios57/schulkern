import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import {
  KARIN,
  PETRA,
  RYSER,
  enter,
  onDay,
  reportWorld,
  reports,
  setTimeline,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.E92 (slice 6B.9, feature learning, boards YearReportTodo and YearReport; REQ-CUST-ACAD-071, -075): over the summer the coach of the last day of the school
// year writes and finishes; the new coach reads what is finished.

test('UJ-02 last year’s report is finished in the new school year by the coach of its last day @UJ-02.E92', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  await onDay(server, '2027-06-28T09:00:00+02:00');
  await enter(karin, server, mail, KARIN);
  const w = await reportWorld(server, karin);
  await withRpc(karin, server, (rpc) => setTimeline(rpc, w.template));
  await enter(page, server, mail, PETRA);
  await withRpc(page, server, (rpc) => writeAll(rpc, w.emma));
  await createNextYear(karin, server);
  await onDay(server, '2027-08-16T09:00:00+02:00');
  await enter(karin, server, mail, KARIN);
  await importRoster(karin);

  const daniel = await enter(await newPage(), server, mail, RYSER);
  const years = await withRpc(karin, server, (rpc) =>
    firstValueFrom(rpc.transport.request(reports, reports.methods.listYearReports, { academicYearId: '', view: 0 })),
  );
  const academicYearId = years.years.find((y) => y.name === '2026/27')!.id;
  expect(
    await answerOf(daniel, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(reports, reports.methods.finishYearReport, {
          idempotencyKey: crypto.randomUUID(),
          studentId: w.emma,
          academicYearId,
          contentSha256: '',
          visibleFrom: undefined,
          overrideReason: 'Ich.',
          withdrawsEarlier: false,
        }),
      ),
    ),
  ).toBe(`${PERMISSION_DENIED}:year_report`);

  await enter(page, server, mail, PETRA);
  await page.goto('/year-reports/open');
  const late = page.getByTestId('yo.earlier');
  await expect(late).toContainText('Aus 2026/27: 1 Bericht ist nicht fertig.');
  await expect(late.getByTestId('yo.mine.name')).toHaveText('Emma Vogel');
  await shot('UJ-02.E92', 'YearReportTodo');
  await late.locator('summary').click();
  await late.getByTestId('yo.mine.open').click();
  await expect(page.getByTestId('yr.report.title')).toHaveText('Emma Vogel');
  await page.getByTestId('yr.finish.open').click();
  await expect(page.getByTestId('yr.finish.notRead')).toBeVisible();
  await page.getByTestId('yr.finish.reason').fill('Im Sommer fertig geschrieben.');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finish')).toHaveCount(0);
  await shot('UJ-02.E92', 'YearReport');
  await page.goto('/year-reports/open');
  await expect(page.getByTestId('yo.earlier')).toHaveCount(0);

  await daniel.goto(`/year-reports/${w.emma}?year=${academicYearId}`);
  await expect(daniel.getByTestId('yr.report.title')).toHaveText('Emma Vogel');
  await expect(daniel.getByText('Text zu Gruppencoaching.')).toBeVisible();
});
