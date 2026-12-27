import { expect, test } from '../../fixtures';
import { openNotices } from '../../fixtures/decide';
import { CERTIFICATE, childOf, fileIt, kindOf, openPapers } from '../../fixtures/documents';
import { pdfText } from '../../fixtures/exports';
import { idOf } from '../../fixtures/family-form';
import { download } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S200 to S203: the documents of the children with kinds of the school (slice 9B.47, core; REQ-CUST-GOV-086 to -088; boards SchoolDocuments,
// ChildDocuments, DocumentList, DocumentListPdf, DocumentSettings, PersonDetail, Notifications). Who sees what, the retention, the deadlines and the
// uploads that are refused: Go tests of core/papers and core/documents.

const { mirjam, andrea } = seed.people;
const DENTIST = 'Zahnarztbestätigung';
const CONTRACT = 'Vertrag';

test('Mirjam sends the certificate, the office gives it back once and then checks it @UJ-17.S200 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await signIn(page, server, mail, mirjam.email);
  await openPapers(page, 'Leo');
  const leo = childOf(page, 'Leo Keller');
  const card = kindOf(leo, DENTIST);
  await expect(card.getByTestId('documents.status')).toHaveText('fehlt noch');
  await expect(kindOf(leo, CONTRACT).getByTestId('documents.status')).toHaveText('fehlt noch');
  await card
    .getByTestId('documents.upload')
    .setInputFiles({ ...CERTIFICATE, name: 'Notiz.docx', buffer: Buffer.from('PK Word') });
  await expect(card.getByTestId('documents.problem')).toHaveText('Es gehen nur PDF, JPEG und PNG.');
  await card.getByTestId('documents.upload').setInputFiles(CERTIFICATE);
  await expect(card.getByTestId('documents.done')).toHaveText('Gesendet. Die Schule prüft das Dokument.');
  await expect(card.getByTestId('documents.status')).toHaveText('wartet auf Prüfung');
  await expect(card.getByTestId('documents.file.name')).toHaveText(CERTIFICATE.name);
  await shot('UJ-17.S200', 'SchoolDocuments');

  // The office hears of it, without a word about what it is.
  await server.quiesce();
  const [email] = await mail.to(andrea.email);
  for (const word of ['Leo', 'Zahn']) expect(email!.text).not.toContain(word);
  const office = await newPage();
  await useSession(office, 'andrea');
  await openNotices(office);
  await expect(office.getByRole('main')).not.toContainText('Zahn');
  await office.getByTestId('notifications.entry.open').first().click();
  await office.getByTestId('notice.go').click();
  const theirs = kindOf(office, DENTIST);
  await expect(theirs.getByTestId('documents.status')).toHaveText('wartet auf Prüfung');
  expect((await download(office, 'documents.open')).data.equals(CERTIFICATE.buffer)).toBe(true);
  await theirs.getByTestId('documents.return').click();
  await theirs.getByTestId('documents.save').click();
  await expect(theirs.getByTestId('documents.problem')).toHaveText('Bitte schreib kurz, warum.');
  await theirs.getByTestId('documents.text').fill('Die Unterschrift fehlt');
  await shot('UJ-17.S200', 'ChildDocuments', office);
  await theirs.getByTestId('documents.save').click();
  await expect(theirs.getByTestId('documents.done')).toHaveText('Zurückgegeben. Die Familie ist informiert.');

  // Her open page follows; the second one is in order.
  await expect(card.getByTestId('documents.remark')).toHaveText('Zurückgegeben: Die Unterschrift fehlt');
  await card.getByTestId('documents.upload').setInputFiles({ ...CERTIFICATE, name: 'Mit Unterschrift.pdf' });
  await expect(theirs.getByTestId('documents.file.name')).toHaveText('Mit Unterschrift.pdf');
  await theirs.getByTestId('documents.check').click();
  await expect(card.getByTestId('documents.status')).toHaveText('abgegeben');
  await expect(card.getByTestId('documents.remark')).toHaveCount(0);
  await expect(card.getByTestId('documents.delete')).toHaveCount(0);
});

test('the office files and excuses, the leadership gets a document back and puts it to the right child @UJ-17.S201 @phone', async ({
  page,
  server,
  newPage,
  shot,
}) => {
  await useSession(page, 'andrea');
  const leo = await idOf(page, server, 'Leo Keller');
  await page.goto(`/people/${leo}`);
  await expect(page.getByTestId('documentsCard.kind')).toHaveCount(2);
  await shot('UJ-17.S201', 'PersonDetail');
  await page.getByTestId('documentsCard.open').click();
  await fileIt(page, DENTIST);
  const card = kindOf(page, DENTIST);
  await expect(card.getByTestId('documents.status')).toHaveText('abgegeben');
  await card.getByTestId('documents.delete').click();
  await expect(card.getByTestId('documents.sure')).toContainText('für 30 Tage in den Papierkorb');
  await card.getByTestId('documents.delete.yes').click();
  await expect(card.getByTestId('documents.status')).toHaveText('fehlt noch');
  await expect(card.getByTestId('documents.file')).toHaveCount(0);

  // Not needed for him; typed and not saved is asked for.
  const contract = kindOf(page, CONTRACT);
  await contract.getByTestId('documents.unneeded').click();
  await contract.getByTestId('documents.text').fill('Vertrag mit der Gemeinde');
  await page.getByRole('link', { name: 'Leo Keller' }).click();
  await page.getByTestId('shell.leave.stay').click();
  await contract.getByTestId('documents.save').click();
  await expect(contract.getByTestId('documents.status')).toHaveText('nicht nötig');
  await expect(contract.getByTestId('documents.reason')).toHaveText('Nicht nötig: Vertrag mit der Gemeinde');

  const admin = await newPage();
  await useSession(admin, 'karin');
  await admin.goto(`/papers/of/${leo}`);
  const hers = kindOf(admin, DENTIST);
  await hers.getByTestId('documents.earlier').locator('summary').click();
  await expect(hers.getByTestId('documents.file.meta')).toContainText('im Papierkorb bis 10.02.2027');
  await hers.getByTestId('documents.restore').click();
  await expect(card.getByTestId('documents.status')).toHaveText('abgegeben');
  const norah = await idOf(admin, server, 'Norah Keller');
  await hers.getByTestId('documents.correct').click();
  await hers.getByTestId('documents.to').selectOption(norah);
  await hers.getByTestId('documents.text').fill('Gehört der Schwester');
  await shot('UJ-17.S201', 'ChildDocuments', admin);
  await hers.getByTestId('documents.save').click();
  await expect(card.getByTestId('documents.status')).toHaveText('fehlt noch');
  await admin.goto(`/papers/of/${norah}`);
  await expect(kindOf(admin, DENTIST).getByTestId('documents.status')).toHaveText('abgegeben');
});

test('the office sees what is missing, prints it and sends the letter @UJ-17.S202 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await admin.goto('/settings/documents');
  await admin.getByRole('button', { name: `Ändern: ${DENTIST}` }).click();
  await admin.getByTestId('documents.set.text').fill('Bitte schickt uns die Bestätigung.');
  await admin.getByTestId('documents.set.sendOn').fill('11.01.2027');
  await admin.getByTestId('documents.set.dueOn').fill('29.01.2027');
  await admin.getByTestId('documents.set.remindDays').fill('7');
  await admin.getByTestId('documents.set.save').click();
  await expect(admin.getByTestId('documents.set.saved')).toHaveText('Gespeichert.');

  await useSession(page, 'andrea');
  await page.goto(`/papers/of/${await idOf(page, server, 'Leo Keller')}`);
  await fileIt(page, CONTRACT);
  await page.goto('/papers/list');
  const leo = page.getByTestId('documents.row').filter({ hasText: 'Keller Leo' });
  await expect(leo.getByTestId('documents.row.mark')).toHaveCount(1);
  await expect(leo.getByTestId('documents.row.mark')).toContainText(DENTIST);
  await page.getByTestId('documents.filter.status').selectOption({ label: 'Alle' });
  await expect(leo.getByTestId('documents.row.mark')).toHaveCount(2);
  await page.getByTestId('documents.filter.kind').selectOption({ label: CONTRACT });
  await expect(leo.getByTestId('documents.row.mark')).toContainText('abgegeben');
  await page.getByTestId('documents.filter.class').selectOption({ label: '3./4. Klasse' });
  await shot('UJ-17.S202', 'DocumentList');
  const text = pdfText((await download(page, 'documents.pdf')).data);
  expect(text).toContain('Keller Leo');
  expect(text).not.toContain('Norah');

  // One click sends it to everybody from whom it is missing.
  await page.getByTestId('documents.letter.send').click();
  await page.getByTestId('documents.letter.yes').click();
  await expect(page.getByTestId('documents.done')).toContainText('Mitteilung für');
  await expect(page.getByTestId('documents.letter')).toHaveCount(0);
  await server.quiesce();
  const [email] = await mail.to(mirjam.email);
  for (const word of ['Leo', 'Zahn', 'Bestätigung']) expect(email!.text).not.toContain(word);
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await openPapers(parent, 'Leo');
  const card = kindOf(childOf(parent, 'Leo Keller'), DENTIST);
  await expect(card.getByTestId('documents.letter')).toContainText('Bitte schickt uns die Bestätigung.');
  await expect(card.getByTestId('documents.due')).toHaveText('Bitte bis 29.01.2027 abgeben');
});

test('the school admin adds a kind for one class that the coach may read @UJ-17.S203 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await openPapers(parent, 'Leo');
  await expect(parent.getByTestId('documents.kind')).toHaveCount(4);

  await useSession(page, 'karin');
  await page.goto('/settings');
  await page.getByTestId('settings.documents').click();
  await expect(page.getByTestId('documents.set.kinds.children').getByRole('listitem')).toHaveCount(2);
  await page.getByTestId('documents.set.add').click();
  await page.getByTestId('documents.set.save').click();
  await expect(page.getByTestId('documents.set.failed')).toHaveText('Bitte gib einen Namen ein.');
  await page.getByTestId('documents.set.name').fill('Lernvereinbarung');
  await page.getByTestId('documents.set.often').selectOption({ label: 'alle paar Jahre' });
  await page.getByTestId('documents.set.everyYears').fill('2');
  await page.getByTestId('documents.set.paper').check();
  await page.getByText('Klassen einzeln wählen').click();
  await page.getByLabel('3./4. Klasse', { exact: true }).check();
  await page.getByTestId('documents.set.coach').check();
  await page.getByTestId('documents.set.keptYears').fill('3');
  await shot('UJ-17.S203', 'DocumentSettings');
  await page.getByTestId('documents.set.save').click();
  await expect(page.getByTestId('documents.set.saved')).toHaveText('Gespeichert.');
  await page.getByTestId('documents.set.close').click();
  await expect(page.getByTestId('documents.set.kinds.children').getByRole('listitem')).toHaveCount(3);

  // Leo's family sees it at once, his sister in another class has none, and his coach reads this kind alone.
  await expect(kindOf(childOf(parent, 'Leo Keller'), 'Lernvereinbarung')).toHaveCount(1);
  await expect(kindOf(childOf(parent, 'Norah Keller'), 'Lernvereinbarung')).toHaveCount(0);
  const coach = await newPage();
  await useSession(coach, 'lukas');
  await coach.goto(`/papers/of/${await idOf(page, server, 'Leo Keller')}`);
  await expect(coach.getByTestId('documents.kind.name')).toHaveText(['Lernvereinbarung']);
  await expect(coach.getByTestId('documents.send')).toHaveCount(0);
});
