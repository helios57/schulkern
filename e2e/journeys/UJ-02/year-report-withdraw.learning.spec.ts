import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeWhat } from '../../fixtures/deputy';
import { KATRIN, PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import {
  FINISH_DAY,
  KARIN,
  RYSER,
  enter,
  fieldOf,
  finishReport,
  getReport,
  onDay,
  openReport,
  reportWorld,
  reports,
} from '../../fixtures/year-report';

// UJ-02.S129 (slice 9B.52, #554; feature learning, boards YearReport, YearReportFamily, Documents and Notifications; REQ-CUST-ACAD-075): a correction takes
// the earlier version back from the family once it is finished, on every way to it; the school leadership still reads it.

test('UJ-02 Daniel Ryser withdraws the earlier version: the family reads it until the new one is finished, and never after @UJ-02.S129 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, FINISH_DAY);
  const karin = await enter(await newPage(), server, mail, KARIN);
  const w = await reportWorld(server, karin);
  const year = await withRpc(karin, server, async (rpc) => {
    await finishReport(rpc, w.julia);
    return (await getReport(rpc, w.julia)).academicYearId;
  });
  await server.quiesce();
  const katrin = await enter(await newPage(), server, mail, KATRIN.email);
  const version = (n: number) =>
    answerOf(katrin, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(reports, reports.methods.getFinishedYearReport, {
          studentId: w.julia,
          academicYearId: year,
          version: n,
        }),
      ),
    );

  await enter(page, server, mail, RYSER);
  await openReport(page, w.julia, 'Julia Widmer');
  await page.getByTestId('yr.finished.correct').click();
  const goals = await fieldOf(page, 'Ziele');
  const before = await goals.getByTestId('yr.field.text').inputValue();
  await goals.getByTestId('yr.field.text').fill('Sie setzte sich hohe Ziele.');
  await goals.getByTestId('yr.field.text').blur();
  await expect(goals.getByTestId('yr.field.text.status')).toContainText('Gespeichert');
  const withdraw = page.getByTestId('yr.withdraw');
  await expect(withdraw).not.toBeChecked();
  await withdraw.check();
  await withdraw.uncheck();
  await withdraw.check();
  await expect(withdraw).toBeChecked();
  await shot('UJ-02.S129', 'YearReport');

  // Until the new version is finished she reads the one there is.
  await katrin.goto('/documents');
  await katrin.getByTestId('docs.row.read').click();
  await expect(katrin.getByTestId('yr.article')).toContainText(before);
  const old = `${katrin.url().split('?')[0]}?version=1`;
  expect(await version(1)).toBeUndefined();

  await page.getByTestId('yr.finish.open').click();
  await expect(page.getByTestId('yr.finish.withdraws')).toHaveText(
    'Die frühere Version wird zurückgezogen: Die Familie kann sie danach nicht mehr öffnen.',
  );
  await shot('UJ-02.S129', 'YearReport');
  await page.getByTestId('yr.finish.go').click();
  await expect(page.getByTestId('yr.finished')).toContainText('Version 2');
  // The coach sees that there was one, and who took it back.
  await expect(page.getByTestId('yr.withdrawn.version')).toContainText('Version 1 · zurückgezogen von Daniel Ryser');
  await expect(page.getByTestId('yr.withdrawn.pdf')).toHaveCount(0);

  // Her open page follows; the old address and a call of its own lead nowhere.
  await expect(katrin.getByTestId('yr.article')).toContainText('Sie setzte sich hohe Ziele.');
  await expect(katrin.getByTestId('yf.other')).toHaveCount(0);
  await shot('UJ-02.S129', 'YearReportFamily', katrin);
  await katrin.goto(old);
  await expect(katrin.getByTestId('yf.failed')).toBeVisible();
  await expect(katrin.getByTestId('yr.article')).toHaveCount(0);
  expect(await version(1)).toBe(`${PERMISSION_DENIED}:year_report`);
  expect(await version(2)).toBeUndefined();
  await katrin.goto('/documents');
  await expect(katrin.getByTestId('docs.row')).toHaveCount(1);
  await shot('UJ-02.S129', 'Documents', katrin);
  expect(await noticeWhat(katrin)).toEqual([
    'Der Jahresbericht von Julia wurde berichtigt.',
    'Der Jahresbericht von Julia ist da.',
  ]);
  await shot('UJ-02.S129', 'Notifications', katrin);
  await server.quiesce();
  const told = (await mail.to(KATRIN.email)).filter((m) => JSON.stringify(m).includes('Jahresbericht'));
  expect(told).toHaveLength(2);
  expect(JSON.stringify(told)).not.toContain('Julia');

  // The school leadership reads it, as it was.
  await openReport(karin, w.julia, 'Julia Widmer');
  await expect(karin.getByTestId('yr.withdrawn.version')).toContainText('Version 1 · zurückgezogen von Daniel Ryser');
  await shot('UJ-02.S129', 'YearReport', karin);
  const kept = await bytesOf(await downloadOf(karin, () => karin.getByTestId('yr.withdrawn.pdf').click()));
  expect(pdfLines(kept).join(' ')).toContain(before);
});
