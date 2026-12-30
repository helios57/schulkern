import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import {
  KARIN,
  PETRA,
  RUTH,
  RYSER,
  enter,
  fieldOf,
  handOn,
  notices,
  onDay,
  openReport,
  reportWorld,
  saveField,
  setReader,
  setTimeline,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.S91 and E85 (slice 6B.8, feature learning, boards YearReport, YearReportTemplate, Notifications; REQ-CUST-ACAD-074): a second person reads the report,
// corrects small things in the text and writes the larger ones as a note; when somebody else becomes the reader, all of it goes to her.

const SECTION = 'Entwicklung im Schulalltag';

async function world(server: Server, mail: Mail, office: Page) {
  await onDay(server, '2027-06-14T09:00:00+02:00');
  await enter(office, server, mail, KARIN);
  const w = await reportWorld(server, office);
  await withRpc(office, server, async (rpc) => {
    await setTimeline(rpc, w.template);
    await setReader(rpc, w.template, 'Daniel Ryser', 'Petra Lang');
    await writeAll(rpc, w.julia);
    await saveField(rpc, w.julia, 'Persönlicher Schlusssatz', { $case: 'text', text: 'Julia war sehr intressiert.' });
  });
  return w;
}

/** Writes a note at the section, as the reader. */
async function writeNote(page: Page, text: string): Promise<void> {
  await page.getByTestId('yr.note.section').selectOption({ label: SECTION });
  await page.getByTestId('yr.note.text').fill(text);
  await page.getByTestId('yr.note.save').click();
  await expect(page.getByTestId('yr.note.text')).toHaveValue('');
}

/** The one note with its section: it stands in the box of the reading, before the text of the report and in another colour than its sections (#596). */
async function noteAt(page: Page) {
  const box = page.getByTestId('yr.reading');
  const note = box.getByTestId('yr.note');
  await expect(note).toBeVisible();
  await expect(note).toContainText(`Bemerkung von Petra Lang · ${SECTION}`);
  await expect(page.getByTestId('yr.note')).toHaveCount(1);
  await firstOf(page);
  return note;
}

async function firstOf(page: Page): Promise<void> {
  const [box, fields] = [page.getByTestId('yr.reading'), page.getByTestId('yr.fields')];
  const [above, below] = [(await box.boundingBox())!, (await fields.boundingBox())!];
  expect(above.y + above.height).toBeLessThanOrEqual(below.y);
  const colour = (e: Element) => getComputedStyle(e).backgroundColor;
  expect(await box.evaluate(colour)).not.toBe(await page.getByTestId('yr.chapter').first().evaluate(colour));
}

test('UJ-02 a second person reads the report: corrected in the text, a note beside it, and the coach decides @UJ-02.S91 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const w = await world(server, mail, await newPage());
  const petra = await enter(await newPage(), server, mail, PETRA);
  await enter(page, server, mail, RYSER);
  await openReport(page, w.julia, 'Julia Widmer');
  await expect(page.getByTestId('yr.reading.next')).toContainText('Petra Lang liest deine Berichte, bis 21.06.2027.');
  await page.getByTestId('yr.reading.give').click();
  await expect(page.getByTestId('yr.report.stage')).toHaveText('Beim Gegenlesen: Petra Lang');
  await shot('UJ-02.S91', 'YearReport');

  const list = await notices(petra);
  await expect(list.first()).toContainText('Daniel Ryser gibt dir einen Jahresbericht zum Gegenlesen, bis 21.06.2027.');
  await shot('UJ-02.S91', 'Notifications', petra);
  await list.first().getByRole('link').first().click();
  await petra.getByTestId('notice.go').click();
  await expect(petra.getByTestId('yr.report.title')).toHaveText('Julia Widmer');
  await expect(petra.getByTestId('yr.reading')).toContainText('Du liest gegen');
  await firstOf(petra);
  const last = await fieldOf(petra, 'Persönlicher Schlusssatz');
  await last.getByTestId('yr.field.text').fill('Julia war sehr interessiert.');
  await last.getByTestId('yr.field.text').blur();
  await expect(last.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 09:00');
  await writeNote(petra, 'Hier fehlt mir ein Beispiel.');
  await expect(await noteAt(petra)).toContainText('Hier fehlt mir ein Beispiel.');
  await shot('UJ-02.S91', 'YearReport', petra);
  await petra.getByTestId('yr.reading.done').click();
  await petra.getByTestId('yr.reading.ask.go').click();
  await expect(petra.getByTestId('yr.reading.byMe')).toContainText('Du hast am 14.06.2027 gegengelesen.');

  await expect(page.getByTestId('yr.reading.read')).toContainText('1 Bemerkung');
  await expect(await fieldOf(page, 'Persönlicher Schlusssatz')).toContainText('zuletzt von Petra Lang');
  const note = await noteAt(page);
  await note.getByTestId('yr.note.done').check();
  await noteAt(petra);
  await expect(petra.getByTestId('yr.note.done')).toBeChecked();
  await expect(petra.getByTestId('yr.note.done')).toBeDisabled();
  const told = await notices(page);
  await expect(told.first()).toContainText('Petra Lang hat einen Jahresbericht gegengelesen: 1 Bemerkung.');
  await expect(told.first()).not.toContainText('Julia');
});

test('UJ-02 another person becomes the reader: the report, its corrections and its notes go to her @UJ-02.E85', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await world(server, mail, karin);
  const ruth = await enter(await newPage(), server, mail, RUTH);
  const petra = await enter(await newPage(), server, mail, PETRA);
  await enter(page, server, mail, RYSER);
  await withRpc(page, server, (rpc) => handOn(rpc, w.julia));
  await openReport(petra, w.julia, 'Julia Widmer');
  await writeNote(petra, 'Hier fehlt mir ein Beispiel.');
  await withRpc(petra, server, (rpc) =>
    saveField(rpc, w.julia, 'Persönlicher Schlusssatz', { $case: 'text', text: 'Julia war sehr interessiert.' }),
  );

  await karin.goto(`/year-reports/templates/${w.template}?tab=people`);
  const reader = karin.locator('[data-coach="Daniel Ryser"]').getByTestId('yr.pair.reader');
  await reader.selectOption({ label: 'Ruth Ammann' });
  await expect(reader.locator('option:checked')).toHaveText('Ruth Ammann');
  await shot('UJ-02.E85', 'YearReportTemplate', karin);
  await expect(petra.getByTestId('yr.report.stage')).toHaveText('Beim Gegenlesen: Ruth Ammann');
  const list = await notices(ruth);
  await expect(list.first()).toContainText('Daniel Ryser gibt dir einen Jahresbericht zum Gegenlesen');
  await shot('UJ-02.E85', 'Notifications', ruth);
  await openReport(ruth, w.julia, 'Julia Widmer');
  await expect(ruth.getByTestId('yr.reading')).toContainText('Du liest gegen');
  await expect(ruth.getByTestId('yr.note')).toContainText('Hier fehlt mir ein Beispiel.');
  await expect(ruth.getByTestId('yr.note.remove')).toHaveCount(0);
  await expect((await fieldOf(ruth, 'Persönlicher Schlusssatz')).getByTestId('yr.field.text')).toHaveValue(
    'Julia war sehr interessiert.',
  );
  await shot('UJ-02.E85', 'YearReport', ruth);
});
