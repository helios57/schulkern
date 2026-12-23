import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  KARIN,
  RYSER,
  TEMPLATE_DAY,
  enter,
  getTemplate,
  notices,
  onDay,
  reportWorld,
} from '../../fixtures/year-report';

// UJ-02.S90 (slice 6B.8, feature learning, boards YearReportTemplate, Notifications; REQ-CUST-ACAD-073, -074): the school admin sets the days of the year,
// who reads whose reports, and the guide; on the day the reports open each person with something open is told once.

test('UJ-02 the days of the stages, the reading pairs and the guide, and one notice when the reports open @UJ-02.S90 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, TEMPLATE_DAY);
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await page.goto(`/year-reports/templates/${w.template}?tab=timeline`);
  // Filled in: 60 days before the school year ends, because no epoch says when.
  await expect(page.getByTestId('yr.timeline.open')).toHaveValue('03.05.2027');
  const set = async (id: string, text: string, nth = 0) => {
    const field = page.getByTestId(id).nth(nth);
    await field.fill(text);
    await field.blur();
  };
  const saved = page.getByTestId('yr.timeline.stages.status');
  await set('yr.timeline.due', '31.05.2027', 0);
  await expect(saved).toHaveText('Gespeichert');
  await set('yr.timeline.due', '20.05.2027', 1);
  await expect(page.getByTestId('yr.timeline.due.error')).toHaveText('«Verfassen» endet nicht vor «Rückmeldungen».');
  await expect(page.getByTestId('yr.timeline.due').nth(1)).toHaveValue('20.05.2027');
  await shot('UJ-02.S90', 'YearReportTemplate');
  for (const [i, day] of ['14.06.2027', '21.06.2027', '28.06.2027'].entries()) {
    await set('yr.timeline.due', day, i + 1);
    await expect(page.getByTestId('yr.timeline.due.error')).toHaveCount(0);
    await expect(saved).toHaveText('Gespeichert');
  }
  await expect(page.getByTestId('yr.timeline.days')).toHaveValue('7');
  await set('yr.timeline.visible', '30.06.2027');
  await expect(page.getByTestId('yr.timeline.status')).toHaveText('Gespeichert');
  await page.reload();
  await expect(page.getByTestId('yr.timeline.due').nth(3)).toHaveValue('28.06.2027');

  await page.getByTestId('yr.tab.people').click();
  await expect(page.getByTestId('yr.pairs.missing')).toHaveText('Ohne Gegenlesen: Daniel Ryser und Petra Lang');
  const reader = (coach: string) => page.locator(`[data-coach="${coach}"]`).getByTestId('yr.pair.reader');
  await reader('Daniel Ryser').selectOption({ label: 'Petra Lang' });
  await expect(reader('Petra Lang').locator('option:checked')).toHaveText('Daniel Ryser');
  await expect(page.getByTestId('yr.pairs.missing')).toHaveCount(0);
  await shot('UJ-02.S90', 'YearReportTemplate');

  await page.getByTestId('yr.tab.guide').click();
  const guide = page.getByTestId('yr.guide.text');
  await guide.fill('Schreibe in der Vergangenheit und so, dass das Kind es selbst lesen kann.');
  await guide.blur();
  await expect(page.getByTestId('yr.guide.text.status')).toHaveText('Gespeichert um 09:12');
  const t = await withRpc(page, server, (rpc) => getTemplate(rpc, w.template));
  expect(t.stages.map((s) => s.dueOn?.day)).toEqual([31, 14, 21, 28]);

  // Nobody hears of it before the day.
  const daniel = await enter(await newPage(), server, mail, RYSER);
  await expect(await notices(daniel)).toHaveCount(0);
  await onDay(server, '2027-05-03T07:05:00+02:00');
  await enter(daniel, server, mail, RYSER);
  const list = await notices(daniel);
  await expect(list).toHaveCount(1);
  await expect(list).toContainText(/Die Jahresberichte sind offen. Du hast \d+ Felder, bis 14.06.2027./);
  await expect(list).not.toContainText('Julia');
  await shot('UJ-02.S90', 'Notifications', daniel);
});
