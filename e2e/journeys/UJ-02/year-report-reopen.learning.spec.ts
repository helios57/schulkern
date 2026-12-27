import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import {
  FINISH_DAY,
  KARIN,
  PETRA,
  RYSER,
  closeReading,
  enter,
  finishReport,
  handOn,
  namePeople,
  noteOn,
  notices,
  onDay,
  openReport,
  reportWorld,
  saveField,
  setReader,
  setTimeline,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.S122, S123, S124 (slice 9B.51, #549, #550, #553; feature learning, boards YearReport, YearReportTodo, YearReportTemplate and Notifications; REQ-CUST-ACAD-069,
// -073, -074): the reading asks before it ends and goes on until the coach does, its notes stay readable, and the open fields say the day and the class clearly.

const LAST = 'Persönlicher Schlusssatz';

async function world(server: Server, mail: Mail, office: Page, day = '2027-06-14T09:00:00+02:00') {
  await onDay(server, day);
  await enter(office, server, mail, KARIN);
  const w = await reportWorld(server, office);
  await withRpc(office, server, async (rpc) => {
    await setTimeline(rpc, w.template);
    await setReader(rpc, w.template, 'Daniel Ryser', 'Petra Lang');
    await writeAll(rpc, w.julia);
  });
  return w;
}

test('UJ-02 the second reading asks before it ends, and goes on until the coach writes again @UJ-02.S122 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const w = await world(server, mail, await newPage());
  const daniel = await enter(await newPage(), server, mail, RYSER);
  await withRpc(daniel, server, (rpc) => handOn(rpc, w.julia));
  await enter(page, server, mail, PETRA);
  await openReport(page, w.julia, 'Julia Widmer');
  await page.getByTestId('yr.note.text').fill('Hier fehlt mir ein Beispiel.');
  await page.getByTestId('yr.reading.done').click();
  const ask = page.getByTestId('yr.reading.ask');
  await expect(ask).toContainText('Gegenlesen abschliessen?');
  await expect(page.getByTestId('yr.reading.ask.title')).toBeFocused();
  await expect(page.getByTestId('yr.reading.ask.told')).toHaveText('Daniel Ryser wird informiert.');
  await expect(page.getByTestId('yr.reading.ask.unsaved')).toContainText('nicht gespeichert');
  await shot('UJ-02.S122', 'YearReport');
  await page.getByTestId('yr.reading.ask.cancel').click();
  await expect(page.getByTestId('yr.note.text')).toHaveValue('Hier fehlt mir ein Beispiel.');
  await page.getByTestId('yr.note.save').click();
  await expect(page.getByTestId('yr.note.text')).toHaveValue('');
  await page.getByTestId('yr.reading.done').click();
  await expect(page.getByTestId('yr.reading.ask.unsaved')).toHaveCount(0);
  await page.getByTestId('yr.reading.ask.go').click();
  await expect(page.getByTestId('yr.reading.byMe')).toHaveText('Du hast am 14.06.2027 gegengelesen. 1 Bemerkung.');
  await shot('UJ-02.S122', 'YearReport');

  await page.getByTestId('yr.reading.reopen').click();
  await expect(page.getByTestId('yr.note.text')).toBeVisible();
  await expect(page.getByTestId('yr.report.stage')).toHaveText('Beim Gegenlesen: Petra Lang');
  const list = await notices(daniel);
  await expect(list.first()).toContainText('Petra Lang');
  await expect(list.first()).toContainText('weiter');
  await expect(list.first()).not.toContainText('Julia');
  await shot('UJ-02.S122', 'Notifications', daniel);

  await page.getByTestId('yr.reading.done').click();
  await page.getByTestId('yr.reading.ask.go').click();
  await expect(page.getByTestId('yr.reading.reopen')).toBeVisible();
  await withRpc(daniel, server, (rpc) => saveField(rpc, w.julia, LAST, { $case: 'text', text: 'Weiter so!' }));
  await expect(page.getByTestId('yr.reading.over')).toContainText('nochmals zum Gegenlesen geben');
  await expect(page.getByTestId('yr.reading.reopen')).toHaveCount(0);
  await shot('UJ-02.S122', 'YearReport');
});

test('UJ-02 the coach and the school leadership read the notes of the reading beside the finished report, no other teacher does @UJ-02.S123 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await world(server, mail, karin, FINISH_DAY);
  await enter(page, server, mail, RYSER);
  await withRpc(page, server, (rpc) => handOn(rpc, w.julia));
  const petra = await enter(await newPage(), server, mail, PETRA);
  await withRpc(petra, server, async (rpc) => {
    await noteOn(rpc, w.julia, 'Entwicklung im Schulalltag', 'Hier fehlt mir ein Beispiel.');
    await closeReading(rpc, w.julia);
  });
  await withRpc(page, server, (rpc) => finishReport(rpc, w.julia));
  for (const who of [page, karin]) {
    await openReport(who, w.julia, 'Julia Widmer');
    await expect(who.getByTestId('yr.finished.note')).toHaveText(
      /Bemerkung von Petra Lang · Entwicklung im Schulalltag\s*Hier fehlt mir ein Beispiel\./,
    );
    await expect(who.getByTestId('yr.note.done')).toHaveCount(0);
  }
  await shot('UJ-02.S123', 'YearReport');
  await openReport(petra, w.julia, 'Julia Widmer');
  await expect(petra.getByTestId('yr.article')).toBeVisible();
  await expect(petra.getByTestId('yr.finished.notes')).toHaveCount(0);
  await expect(petra.getByText('Hier fehlt mir ein Beispiel.')).toHaveCount(0);
});

test('UJ-02 the open fields show the day and the class clearly, her coachees first; the school sees who coaches and has ready words @UJ-02.S124 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  await onDay(server, '2027-05-24T09:10:00+02:00');
  await enter(karin, server, mail, KARIN);
  const w = await reportWorld(server, karin);
  await withRpc(karin, server, async (rpc) => {
    await setTimeline(rpc, w.template);
    await namePeople(rpc, w.template, 'Beobachtungen aus dem Schulalltag', ['Daniel Ryser']);
  });
  await enter(page, server, mail, RYSER);
  await page.goto('/year-reports/open');
  await expect(page.getByTestId('yo.due')).toHaveText('Deine Felder bis 14.06.2027');
  const child = page.locator('[data-e2e="yo.child"][data-name="Julia Widmer"]');
  // #549: the name and the class ran together.
  await expect(child.getByRole('heading').first()).toHaveText('Julia Widmer · 5./6. Klasse');
  const top = async (id: string) => (await page.getByTestId(id).first().boundingBox())!.y;
  expect(await top('yo.coachees')).toBeLessThan(await top('yo.child'));
  await shot('UJ-02.S124', 'YearReportTodo');

  await karin.goto(`/year-reports/templates/${w.template}?tab=people`);
  await expect(karin.getByText('Lehrperson · Coach').first()).toBeVisible();
  await shot('UJ-02.S124', 'YearReportTemplate', karin);
  await karin.getByTestId('yr.tab.structure').click();
  await karin.getByTestId('yr.block').filter({ hasText: 'Interesse' }).first().click();
  await karin.getByTestId('yr.sentence').first().getByTestId('yr.sentence.open').click();
  const text = karin.getByTestId('yr.sentence.edit');
  await text.fill('plante  Woche.');
  await text.evaluate((t: HTMLTextAreaElement) => t.setSelectionRange(7, 7));
  await karin.getByTestId('yr.placeholder.ready').getByText('ihre/seine/die', { exact: true }).click();
  await expect(text).toHaveValue('plante {ihre/seine/die} Woche.');
  await shot('UJ-02.S124', 'YearReportTemplate', karin);
});
