import { expect, test } from '../../fixtures';
import { CERTIFICATE, fileIt, kindOf, openOwn } from '../../fixtures/documents';
import { pdfText } from '../../fixtures/exports';
import { download } from '../../fixtures/lists';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S204 to S206: the documents of the team (slice 9B.48, core; REQ-CUST-GOV-089; boards SchoolDocuments, ChildDocuments, DocumentList,
// DocumentListPdf, DocumentSettings, Notifications). Who sees what, the retention after an exit and the scopes: Go tests of core/papers.

const { karin, lukas } = seed.people;
const FIRST_AID = 'Erste-Hilfe-Diplom';
const RECORD = 'Strafregisterauszug';

test('Lukas sends his diploma, and the leadership alone checks it @UJ-17.S204 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'lukas');
  const own = await openOwn(page);
  await expect(own.getByTestId('documents.kind.name')).toHaveText(['Arbeitsvertrag', 'Diplome', FIRST_AID, RECORD]);
  const card = kindOf(own, FIRST_AID);
  await expect(card.getByTestId('documents.status')).toHaveText('fehlt noch');
  await expect(kindOf(own, 'Diplome').getByTestId('documents.status')).toHaveText('nichts abgelegt');
  await card.getByTestId('documents.upload').setInputFiles(CERTIFICATE);
  await expect(card.getByTestId('documents.status')).toHaveText('wartet auf Prüfung');
  await shot('UJ-17.S204', 'SchoolDocuments');

  // The leadership hears of it, without a word about whose or what it is.
  await server.quiesce();
  const [email] = await mail.to(karin.email);
  for (const word of ['Lukas', 'Meier', 'Hilfe']) expect(email!.text).not.toContain(word);
  const admin = await newPage();
  await useSession(admin, 'karin');
  await admin.goto('/notifications');
  await expect(admin.getByRole('main')).not.toContainText('Hilfe');
  await admin.getByTestId('notifications.entry.open').first().click();
  await admin.getByTestId('notice.go').click();
  await expect(admin.getByTestId('documents.row.mark')).toHaveCount(1);
  await admin.getByTestId('documents.row.name').filter({ hasText: 'Meier Lukas' }).click();
  const theirs = kindOf(admin, FIRST_AID);
  expect((await download(admin, 'documents.open')).data.equals(CERTIFICATE.buffer)).toBe(true);
  await theirs.getByTestId('documents.return').click();
  await theirs.getByTestId('documents.text').fill('Bitte beide Seiten');
  await shot('UJ-17.S204', 'ChildDocuments', admin);
  await theirs.getByTestId('documents.save').click();
  await expect(theirs.getByTestId('documents.done')).toHaveText('Zurückgegeben. Die Person ist informiert.');

  // His open page follows; the second one is in order.
  await expect(card.getByTestId('documents.remark')).toHaveText('Zurückgegeben: Bitte beide Seiten');
  await card.getByTestId('documents.upload').setInputFiles({ ...CERTIFICATE, name: 'Beide Seiten.pdf' });
  await expect(theirs.getByTestId('documents.file.name')).toHaveText('Beide Seiten.pdf');
  await theirs.getByTestId('documents.check').click();
  await expect(card.getByTestId('documents.status')).toHaveText('abgegeben');
  await expect(card.getByTestId('documents.delete')).toHaveCount(0);
});

test('the leadership sees what is missing in the team, writes to them, and a diploma runs out @UJ-17.S205 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await page.goto('/settings/documents');
  await page.getByRole('button', { name: `Ändern: ${RECORD}` }).click();
  await page.getByTestId('documents.set.text').fill('Bitte bestellt den Auszug beim Bund.');
  await page.getByTestId('documents.set.sendOn').fill('11.01.2027');
  await page.getByTestId('documents.set.dueOn').fill('29.01.2027');
  await page.getByTestId('documents.set.save').click();
  await expect(page.getByTestId('documents.set.saved')).toHaveText('Gespeichert.');

  // Five years after the day of the diploma it runs out.
  await page.goto('/papers/list');
  await page.getByTestId('documents.of.team').click();
  const row = page.getByTestId('documents.row').filter({ hasText: 'Meier Lukas' });
  await expect(row.getByTestId('documents.row.mark')).toHaveCount(3);
  await row.getByTestId('documents.row.name').click();
  await fileIt(page, FIRST_AID, '20.01.2022');
  await expect(kindOf(page, FIRST_AID).getByTestId('documents.ending')).toHaveText('läuft ab am 19.01.2027');

  await page.goto('/papers/team');
  await expect(row.getByTestId('documents.row.mark')).toHaveCount(2);
  await page.getByTestId('documents.filter.status').selectOption({ label: 'Alle' });
  await page.getByTestId('documents.filter.role').selectOption({ label: 'Lehrperson' });
  await expect(row.getByTestId('documents.row.mark').filter({ hasText: FIRST_AID })).toContainText(
    'läuft ab am 19.01.2027',
  );
  await expect(page.getByTestId('documents.row').filter({ hasText: 'Brunner' })).toHaveCount(0);
  await shot('UJ-17.S205', 'DocumentList');
  const text = pdfText((await download(page, 'documents.pdf')).data);
  expect(text).toContain('Meier Lukas');
  expect(text).not.toContain('Brunner');
  await page.getByTestId('documents.letter.send').click();
  await page.getByTestId('documents.letter.yes').click();
  await expect(page.getByTestId('documents.done')).toContainText('Mitteilung gesendet');

  // Lukas reads it, and after the night that his diploma runs out.
  const teacher = await newPage();
  await useSession(teacher, 'lukas');
  const own = await openOwn(teacher);
  await expect(kindOf(own, RECORD).getByTestId('documents.letter')).toContainText(
    'Bitte bestellt den Auszug beim Bund.',
  );
  await expect(kindOf(own, RECORD).getByTestId('documents.due')).toHaveText('Bitte bis 29.01.2027 abgeben');
  await server.clock.advance('24h');
  await server.quiesce();
  await teacher.goto('/notifications');
  await expect(teacher.getByRole('main')).toContainText('Ein Dokument von dir läuft bald ab.');
  await shot('UJ-17.S205', 'Notifications', teacher);
  for (const email of await mail.to(lukas.email))
    for (const word of ['Hilfe', 'Strafregister', 'Auszug']) expect(email.text).not.toContain(word);
});

test('the leadership adds a kind for the teachers and opens it to the secretariat @UJ-17.S206 @phone', async ({
  page,
  newPage,
  shot,
}) => {
  const teacher = await newPage();
  await useSession(teacher, 'lukas');
  const own = await openOwn(teacher);
  await expect(own.getByTestId('documents.kind')).toHaveCount(4);
  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto('/papers/team');
  await expect(office.getByTestId('documents.list.none')).toBeVisible();

  await useSession(page, 'karin');
  await page.goto('/settings/documents');
  await page.getByTestId('documents.set.add').click();
  await page.getByTestId('documents.set.about').selectOption({ label: 'Team' });
  await expect(page.getByTestId('documents.set.office')).toHaveValue('1');
  await page.getByTestId('documents.set.name').fill('Fahrausweis');
  await page.getByLabel('Lehrperson', { exact: true }).check();
  await page.getByTestId('documents.set.office').selectOption({ label: 'sieht, prüft und legt ab' });
  await shot('UJ-17.S206', 'DocumentSettings');
  await page.getByTestId('documents.set.save').click();
  await expect(page.getByTestId('documents.set.saved')).toHaveText('Gespeichert.');
  await page.getByTestId('documents.set.close').click();
  await expect(page.getByTestId('documents.set.kinds.team').getByRole('listitem')).toHaveCount(5);

  // Lukas has it at once; the secretary sees this kind alone, and it is none of hers.
  await expect(kindOf(own, 'Fahrausweis')).toHaveCount(1);
  await office.goto('/papers/team');
  await office.getByTestId('documents.row.name').filter({ hasText: 'Meier Lukas' }).click();
  await expect(office.getByTestId('documents.kind.name')).toHaveText(['Fahrausweis']);
  await fileIt(office, 'Fahrausweis');
  await expect(kindOf(own, 'Fahrausweis').getByTestId('documents.status')).toHaveText('abgegeben');
  await expect(kindOf(await openOwn(office), 'Fahrausweis')).toHaveCount(0);
});
