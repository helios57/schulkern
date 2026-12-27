import { expect, test } from '../../fixtures';
import { addField, enter, onlyClass, openList, openLists, ownList, rowOf } from '../../fixtures/child-lists';
import { CLASS } from '../../fixtures/comm';
import { pdfText } from '../../fixtures/exports';
import { PETRA, download } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';

// UJ-17.S212 and S214: own fields of a list, filled in by the team and shared with single people (slice 9B.22, core; REQ-CUST-GOV-093; boards ChildListRequest,
// ChildListsPdf). Households, both parents at once and the rights: UJ-17.E213 and E216, Go tests.

const OPEN = 'noch nicht beantwortet';

test('Lukas makes own fields for his class and fills them in for a child and a family @UJ-17.S212 @phone', async ({
  page,
  shot,
}) => {
  await useSession(page, 'lukas');
  await ownList(page, 'Waldtag', async () => {
    await page.getByTestId('childlists.note').fill('Wer Stiefel braucht und wer fährt.');
    await addField(page, 'Stiefelgrösse', 'Zahl', 'pro Kind');
    await addField(page, 'Helfen beim Fahren', 'Auswahl', 'pro Familie', ['Hinfahrt', 'Rückfahrt', 'Nein']);
    await onlyClass(page, CLASS);
    await page.getByTestId('childlists.shows').selectOption({ label: 'Liste mit Auswertung' });
  });
  const leo = rowOf(page, 'Leo Keller').getByTestId('childlists.cell');
  await expect(leo).toHaveCount(2);
  await expect(leo.nth(0)).toContainText(OPEN);
  await expect(leo.nth(1)).toContainText(OPEN);

  await enter(page, 'Leo Keller', 0, (form) => form.getByTestId('form.edit.number').fill('34'));
  await expect(leo.nth(0)).toContainText('34');
  await enter(page, 'Leo Keller', 1, (form) =>
    form.getByTestId('form.edit.choice').selectOption({ label: 'Hinfahrt' }),
  );
  await expect(leo.nth(1)).toContainText('Hinfahrt');
  await expect(page.getByTestId('childlists.count').last()).toContainText('Summe: 34');
  await expect(page.getByTestId('childlists.count').last()).toContainText('Hinfahrt: 1');

  // A field with an answer keeps its question.
  const field = page.getByTestId('childlists.field').filter({ hasText: 'Helfen beim Fahren' });
  await field.getByTestId('childlists.field.edit').click();
  await page.getByTestId('childlists.field.options').fill('Ja\nNein');
  await page.getByTestId('childlists.field.keep').click();
  await page.getByTestId('childlists.save').click();
  await expect(page.getByTestId('childlists.problem')).toContainText(
    'Zu diesem Feld gibt es schon Antworten. Lass es, wie es ist, oder mach ein neues Feld.',
  );
  await shot('UJ-17.S212', 'ChildListRequest');

  // Opened again, the list is as it was saved.
  await openLists(page);
  await openList(page, 'Waldtag');
  await expect(leo.nth(1)).toContainText('Hinfahrt');
  const paper = pdfText((await download(page, 'childlists.pdf')).data);
  for (const word of ['Waldtag', 'Keller Leo', 'Hinfahrt', '34']) expect(paper).toContain(word);
});

test('Lukas shares a list with Petra, who fills it in, and takes her off again @UJ-17.S214 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'lukas');
  await ownList(page, 'Waldtag', async () => {
    await addField(page, 'Stiefelgrösse', 'Zahl', 'pro Kind');
    await onlyClass(page, CLASS);
  });
  const share = page.getByTestId('childlists.share');
  await share.locator('summary').click();
  await share.getByLabel(PETRA.name, { exact: true }).click();
  await page.getByTestId('childlists.share.save').click();
  await expect(share.locator('summary')).toContainText('(1)');
  await shot('UJ-17.S214', 'ChildListRequest');

  const petra = await newPage();
  await signIn(petra, server, mail, PETRA.email);
  await openLists(petra);
  await openList(petra, 'Waldtag (von Lukas Meier)');
  // Her lists open with her own level, where nobody of his class is.
  await petra.getByTestId('childlists.none.all').click();
  await enter(petra, 'Mael Wyss', 0, (form) => form.getByTestId('form.edit.number').fill('33'));
  await expect(rowOf(page, 'Mael Wyss').getByTestId('childlists.cell').first()).toContainText('33');
  expect(pdfText((await download(petra, 'childlists.pdf')).data)).toContain('33');
  await petra.getByTestId('childlists.edit').click();
  await expect(petra.getByTestId('childlists.save.own')).toBeVisible();
  for (const id of ['childlists.save', 'childlists.delete', 'childlists.share'])
    await expect(petra.getByTestId(id)).toHaveCount(0);

  const choice = (on: typeof page) => on.getByTestId('childlists.choose').locator('option', { hasText: 'Waldtag' });
  const andrea = await newPage();
  await useSession(andrea, 'andrea');
  await openLists(andrea);
  await expect(choice(andrea)).toHaveCount(0);
  await share.getByLabel(PETRA.name, { exact: true }).click();
  await page.getByTestId('childlists.share.save').click();
  await expect(share.locator('summary')).not.toContainText('(1)');
  await expect(choice(petra)).toHaveCount(0);
});
