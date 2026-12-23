import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  ANDREA,
  KARIN,
  RYSER,
  enter,
  handOn,
  namePeople,
  onDay,
  reportWorld,
  setReader,
  setTimeline,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.S92 (slice 6B.8, feature learning, boards Dashboard, YearReports, YearReport; REQ-CUST-ACAD-073): how many reports are in which stage, with whom,
// and what is missing.

test('UJ-02 the overview counts the reports by stage and says what is missing from whom @UJ-02.S92 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, '2027-06-15T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await withRpc(page, server, async (rpc) => {
    await setTimeline(rpc, w.template);
    await namePeople(rpc, w.template, 'Gruppencoaching', ['Ruth Ammann']);
    await setReader(rpc, w.template, 'Daniel Ryser', 'Petra Lang');
    await writeAll(rpc, w.julia);
  });
  const daniel = await enter(await newPage(), server, mail, RYSER);
  await withRpc(daniel, server, (rpc) => handOn(rpc, w.julia));

  await page.goto('/overview');
  await page.getByTestId('people.dashboard.yearReports').scrollIntoViewIfNeeded();
  await shot('UJ-02.S92', 'Dashboard');
  await page.getByTestId('people.dashboard.yearReports').click();
  const stage = (n: number) => page.locator(`[data-e2e="yr.stage"][data-stage="${n}"]`);
  await expect(stage(3).getByTestId('yr.stage.count')).toHaveText('1');
  await expect(stage(3).getByTestId('yr.stage.day')).toHaveText('bis 21.06.2027');
  const total = Number(/\d+/.exec((await page.getByTestId('yr.list.count').textContent())!)![0]);
  const counts = await page.getByTestId('yr.stage.count').allTextContents();
  expect(counts.map(Number).reduce((a, b) => a + b)).toBe(total);

  const row = (id: string) => page.locator(`[data-e2e="yr.row"][data-student="${id}"]`);
  await expect(row(w.julia).getByTestId('yr.row.stage')).toHaveText('Gegenlesen');
  await expect(row(w.julia).getByTestId('yr.row.overdue')).toHaveCount(0);
  await expect(row(w.levin).getByTestId('yr.row.stage')).toHaveText('Rückmeldungen');
  await expect(row(w.levin).getByTestId('yr.row.overdue')).toHaveText('Überfällig');
  await expect(row(w.levin).getByTestId('yr.row.missing')).toContainText('Gruppencoaching (Ruth Ammann)');
  await expect(row(w.levin).getByTestId('yr.row.reader')).toHaveText('Petra Lang');
  await expect(page.getByTestId('yr.missing')).toContainText('Levin Kaufmann');
  await shot('UJ-02.S92', 'YearReports');
  await stage(3).click();
  await expect(page.getByTestId('yr.row')).toHaveCount(1);
  await stage(3).click();
  await expect(page.getByTestId('yr.row')).toHaveCount(total);

  await row(w.levin).getByTestId('yr.row.open').click();
  await expect(page.getByTestId('yr.report.stage')).toHaveText('Rückmeldungen · bis 31.05.2027');
  await shot('UJ-02.S92', 'YearReport');

  // The secretary reads the stage, and opens only what is finished.
  const andrea = await enter(await newPage(), server, mail, ANDREA);
  await andrea.goto('/year-reports');
  const his = andrea.locator(`[data-e2e="yr.row"][data-student="${w.levin}"]`);
  await expect(his.getByTestId('yr.row.stage')).toHaveText('Rückmeldungen');
  await expect(his.getByTestId('yr.row.missing')).toHaveCount(0);
  await expect(his.getByTestId('yr.row.open')).toHaveCount(0);
});
