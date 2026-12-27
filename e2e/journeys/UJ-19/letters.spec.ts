import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { openNotices } from '../../fixtures/decide';
import { bytesOf, downloadOf, pdfText } from '../../fixtures/exports';
import { idOf } from '../../fixtures/family-form';
import { MAEL, SANDRA_EMAIL, enterParents, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-19.S50 to S53: the letters and confirmations of the school (slice 9B.49, core; REQ-CUST-COMM-031 to -034; boards LetterSettings, TrialChildren, LetterWrite,
// LetterPdf, LetterList, MyLetters). Who may do what, that a finished letter never changes, the takeover and the deletion of a trial child: Go tests (UJ-19.E50 to E52).

const { karin, mirjam } = seed.people;
const SITE = seed.grids.sites[0]!.name;
const RETO_EMAIL = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!.email;

/** What the PDF of a letter says, once it is opened from the page. */
async function letterText(page: Page, i = 0): Promise<string> {
  const file = await downloadOf(page, () => page.getByTestId('letters.open').nth(i).click());
  return pdfText(await bytesOf(file));
}

/** A drawn line as the picture of a signature: nobody's real one. */
async function drawnLine(page: Page): Promise<Buffer> {
  const url = await page.evaluate(() => {
    const canvas = document.createElement('canvas');
    [canvas.width, canvas.height] = [400, 120];
    const pen = canvas.getContext('2d')!;
    pen.lineWidth = 5;
    pen.moveTo(10, 90);
    pen.bezierCurveTo(120, 0, 220, 160, 390, 30);
    pen.stroke();
    return canvas.toDataURL('image/png');
  });
  return Buffer.from(url.split(',')[1]!, 'base64');
}

test('the leadership writes the templates and stores her own signature @UJ-19.S50 @phone', async ({
  page,
  server,
  shot,
}) => {
  await useSession(page, 'karin');
  await setUpPlaces(page, server);
  await page.goto('/settings');
  await page.getByTestId('settings.letters').click();
  await expect(page.getByTestId('letters.template.row')).toHaveCount(4);
  await page.getByRole('button', { name: 'Ändern: Schulbestätigung' }).click();
  const body = page.getByTestId('letters.template.body');
  const was = await body.inputValue();
  await body.fill(`${was} {Lehrer}`);
  await page.getByTestId('letters.template.save').click();
  const failed = page.getByTestId('letters.template.failed');
  await expect(failed).toContainText('Den Platzhalter {Lehrer} gibt es nicht. Möglich sind: {Vorname}, {Name}');
  await body.fill(`${was} Klasse: `);
  await page.getByRole('button', { name: 'Klasse', exact: true }).click();
  await expect(body).toHaveValue(`${was} Klasse: {Klasse}`);
  await page.getByTestId('letters.template.language').selectOption('fr-CH');
  await page.getByTestId('letters.template.title').fill('Attestation de scolarité');
  await body.fill('{Vorname} {Name} fréquente l’école.');
  await shot('UJ-19.S50', 'LetterSettings');
  await page.getByTestId('letters.template.save').click();
  await expect(page.getByTestId('letters.template.saved')).toContainText('Gespeichert.');
  await expect(
    page.getByTestId('letters.template.row').filter({ hasText: 'Schulbestätigung' }).getByText('Französisch'),
  ).toBeVisible();

  await page.getByLabel(SITE, { exact: true }).selectOption({ label: karin.name });
  await page.getByTestId('letters.months').fill('3');
  await page.getByTestId('letters.years').fill('2');
  await page.getByTestId('letters.window').selectOption({ label: 'Links' });
  await page.getByTestId('letters.rules.save').click();
  await expect(page.getByTestId('letters.rules.saved')).toContainText('Gespeichert.');

  await expect(page.getByTestId('letters.signature.none')).toBeVisible();
  await page.getByTestId('letters.function').fill('Schulleiterin');
  await page
    .getByTestId('letters.signature.file')
    .setInputFiles({ name: 'unterschrift.png', mimeType: 'image/png', buffer: await drawnLine(page) });
  await expect(page.getByTestId('letters.signature')).toBeVisible();
  await page.getByTestId('letters.signature.save').click();
  await expect(page.getByTestId('letters.signature.saved')).toContainText('Gespeichert.');
  await page.reload();
  await expect(page.getByTestId('letters.signature')).toBeVisible();
  await expect(page.getByTestId('letters.function')).toHaveValue('Schulleiterin');
  await expect(page.getByTestId('letters.months')).toHaveValue('3');
  await expect(page.getByTestId('letters.years')).toHaveValue('2');
  await expect(page.getByTestId('letters.window')).toHaveValue('left');
});

test('the office writes a letter about a child and fills in what is missing @UJ-19.S51 @phone', async ({
  page,
  server,
  shot,
}) => {
  await useSession(page, 'andrea');
  const leo = await idOf(page, server, 'Leo Keller');
  await page.goto(`/people/${leo}`);
  await page.getByTestId('lettersCard.write').click();
  await page.getByTestId('letters.template').selectOption({ label: 'Austrittsbestätigung' });
  const paper = page.getByTestId('letters.preview.body');
  await expect(paper).toContainText('bis zum {Letzter Schultag}');
  await page.getByTestId('letters.place').fill('Spielhausen');
  await page.getByTestId('letters.address').fill(`${mirjam.name}\nLindenweg 3\n9999 Lernwil`);
  await page.getByTestId('letters.create').click();
  await expect(page.getByTestId('letters.failed')).toContainText('Es fehlt noch: fehlende Angaben');
  await page.getByLabel('Letzter Schultag').fill('02.07.2027');
  await page.getByLabel('Letzter Schultag').press('Tab');
  await expect(paper).toContainText('bis zum 02.07.2027');
  await expect(page.getByTestId('letters.year').locator('option')).toHaveCount(1);
  await expect(page.getByTestId('letters.preview.signer')).toContainText(karin.name);
  await expect(page.getByTestId('letters.preview.signer')).toContainText('Platz für die Unterschrift von Hand');
  // The letter as the PDF sets it: the school above, the address where the window of the envelope is, on the right.
  await expect(page.getByTestId('letters.preview.school')).toHaveText('Spiel-Schule');
  await expect(page.getByTestId('letters.preview.address')).not.toHaveCSS('padding-left', '0px');
  await page.getByTestId('letters.text.change').click();
  await page.getByTestId('letters.text.title').fill('Austritt von {Vorname}');
  await page.getByTestId('letters.text.title').press('Tab');
  await expect(page.getByTestId('letters.preview.title')).toHaveText('Austritt von Leo');
  await shot('UJ-19.S51', 'LetterWrite');
  await page.getByTestId('letters.create').click();

  await expect(page.getByTestId('letters.letter.title')).toHaveText('Austritt von Leo');
  await expect(page.getByTestId('letters.recipient').first()).toContainText('Noch nicht gesendet');
  await shot('UJ-19.S51', 'LetterList');
  const text = await letterText(page);
  for (const word of [
    mirjam.name,
    'Lindenweg 3',
    '9999 Lernwil',
    'Spielhausen, 11. Januar 2027',
    'Austritt von Leo',
    '02.07.2027',
    karin.name,
  ])
    expect(text).toContain(word);
  // The template keeps its own title; the documents of the child lead to her letters.
  await page.getByTestId('letters.write').click();
  await page.getByTestId('letters.template').selectOption({ label: 'Austrittsbestätigung' });
  await expect(page.getByTestId('letters.preview.title')).toHaveText('Austrittsbestätigung für Leo Keller');
  await page.goto(`/papers/of/${leo}`);
  await page.getByTestId('documents.elsewhere').filter({ hasText: 'Briefe der Schule' }).click();
  await page.getByTestId('letters.remove').click();
  await page.getByTestId('letters.remove.yes').click();
  await expect(page.getByTestId('letters.none')).toBeVisible();
});

test('a child comes for a trial, gets her confirmation and is enrolled with it @UJ-19.S52 @phone', async ({
  page,
  server,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await setUpPlaces(admin, server);
  await useSession(page, 'andrea');
  await page.goto('/people');
  await page.getByTestId('people.tab.letters').click();
  await expect(page.getByTestId('letters.trial.none')).toBeVisible();
  await page.getByTestId('letters.trial.add').click();
  await page.getByTestId('letters.trial.firstName').fill('Lina');
  await page.getByTestId('letters.trial.lastName').fill('Baumann');
  await page.getByTestId('letters.trial.firstDay').fill('03.03.2027');
  await page.getByTestId('letters.trial.lastDay').fill('05.03.2027');
  await page.getByTestId('letters.trial.site').selectOption({ label: SITE });
  await page.getByTestId('letters.trial.parents').fill('Sandra und Marco Baumann');
  await page.getByTestId('letters.trial.street').fill('Ahornweg');
  await page.getByTestId('letters.trial.number').fill('4');
  await page.getByTestId('letters.trial.postalCode').fill('9998');
  await page.getByTestId('letters.trial.town').fill('Lernwil');
  await page.getByTestId('letters.trial.save').click();
  await expect(page.getByTestId('letters.trial.days')).toContainText('03.03.2027 – 05.03.2027');
  await expect(page.getByTestId('letters.trial.until')).toContainText('Ohne Aufnahme gelöscht am');
  await shot('UJ-19.S52', 'TrialChildren');
  // She is in no list of the children of the school.
  await page.goto('/people?q=Baumann');
  await expect(page.getByTestId('people.list.count')).toContainText('0');
  await expect(page.getByTestId('people.list.row').filter({ hasText: 'Lina' })).toHaveCount(0);

  await page.goto('/letters');
  await page.getByTestId('letters.trial.letters').click();
  await page.getByTestId('letters.write').click();
  await page.getByTestId('letters.template').selectOption({ label: 'Schnupperbestätigung' });
  await expect(page.getByTestId('letters.preview.body')).toContainText('dass Lina Baumann');
  await expect(page.getByTestId('letters.preview.address')).toContainText('Ahornweg 4');
  await expect(page.getByTestId('letters.preview.date')).toHaveText(`${SITE}, 11. Januar 2027`);
  await page.getByTestId('letters.create').click();
  await expect(page.getByTestId('letters.recipient')).toHaveText('Nur per Post');
  const text = await letterText(page);
  for (const word of ['Lina Baumann', '9998 Lernwil', karin.name]) expect(text).toContain(word);

  await page.goto('/letters');
  await page.getByTestId('letters.trial.enrol').click();
  await expect(page.getByTestId('trial.note')).toContainText('Vom Schnuppern übernommen');
  await expect(page.getByTestId('people.new.firstName')).toHaveValue('Lina');
  await page.getByTestId('people.new.grade').selectOption('5');
  await page.getByTestId('people.new.class').selectOption({ index: 1 });
  // She comes in March, whatever the school year of her class says: the page asks.
  await page.getByTestId('people.new.save').click();
  await expect(page.getByText('Bitte gib den ersten Schultag ein.')).toBeVisible();
  await page.getByTestId('people.new.entered').fill('08.03.2027');
  await page.getByTestId('people.new.save').click();
  await expect(page.getByTestId('lettersCard.letter')).toContainText('Bestätigung Schnuppern für Lina Baumann');
  await page.getByTestId('lettersCard.write').click();
  await page.getByTestId('letters.template').selectOption({ label: 'Anmeldebestätigung' });
  await expect(page.getByTestId('letters.preview.body')).toContainText('ab dem 8. März 2027');
  const address = page.getByTestId('letters.preview.address');
  await expect(address).toHaveText('Sandra und Marco Baumann\nAhornweg 4\n9998 Lernwil');

  // The admin links the parents later. They live apart: the address of the trial is the mother's, and the father gets none.
  const child = page.url().match(/letters\/of\/([^/]+)/)![1]!;
  const link = async (first: string, last: string, here: boolean) => {
    await admin.goto(`/people/${child}/guardians/new`);
    await admin.getByTestId('people.rights.firstName').fill(first);
    await admin.getByTestId('people.rights.lastName').fill(last);
    await admin.getByTestId('people.rights.email').fill(`${first}.${last}@example.ch`.toLowerCase());
    await admin.getByTestId('people.rights.flag.custody').check();
    const box = admin.getByLabel('Wohnt hier: Ahornweg 4, 9998 Lernwil');
    await expect(box).not.toBeChecked();
    if (here) {
      await box.check();
      await shot('UJ-19.S52', 'PersonEdit', admin);
    }
    await admin.getByTestId('people.rights.save').click();
    await expect(admin.getByTestId('people.person.guardian').filter({ hasText: `${first} ${last}` })).toBeVisible();
  };
  await link('Marco', 'Baumgartner', false);
  await page.reload();
  await page.getByTestId('letters.template').selectOption({ label: 'Anmeldebestätigung' });
  // Nobody has said whose it is: it stands there with the request to check it.
  await expect(page.getByTestId('letters.trialAddress')).toContainText('ob sie für Marco Baumgartner stimmt');
  await link('Sandra', 'Zimmermann', true);
  await page.reload();
  await page.getByTestId('letters.template').selectOption({ label: 'Anmeldebestätigung' });
  await page.getByLabel('Sandra Zimmermann').check();
  await expect(address).toHaveText('Sandra Zimmermann\nAhornweg 4\n9998 Lernwil');
  await page.getByLabel('Marco Baumgartner').check();
  await expect(address).toHaveText('Marco Baumgartner');
  await expect(page.getByTestId('letters.trialAddress')).toHaveCount(0);
  await page.goto('/letters');
  await expect(page.getByTestId('letters.trial.none')).toBeVisible();
});

test('the parent in the chosen household gets the letter, the other one hears nothing @UJ-19.S53 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await enterParents(admin, server);
  await signIn(page, server, mail, SANDRA_EMAIL);
  const seen = (await mail.to(SANDRA_EMAIL)).map((m) => m.id);
  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto(`/letters/of/${await idOf(office, server, MAEL.name)}/new`);
  await office.getByTestId('letters.template').selectOption({ label: 'Schulbestätigung' });
  // Reto has no access yet: a letter to him goes by post.
  await expect(office.getByTestId('letters.household.post')).toHaveCount(1);
  await office.getByLabel('Reto Wyss').check();
  await expect(office.getByTestId('letters.preview.address')).toContainText('Hofmatt');
  await office.getByLabel('Sandra Wyss').check();
  const address = office.getByTestId('letters.preview.address');
  await expect(address).toContainText('Bernstrasse 8');
  await expect(address).not.toContainText('Hofmatt');
  await office.getByTestId('letters.place').fill('Spielhausen');
  await office.getByTestId('letters.create').click();
  await office.getByTestId('letters.send').click();
  await expect(office.getByTestId('letters.done')).toContainText('Gesendet an 1 Person.');
  await expect(office.getByTestId('letters.recipient')).toContainText('Gesendet 11.01.2027');
  await shot('UJ-19.S53', 'LetterList', office);

  await server.quiesce();
  const [email] = (await mail.to(SANDRA_EMAIL)).filter((m) => !seen.includes(m.id));
  for (const word of ['Mael', 'Wyss', 'bestätig']) expect(`${email!.subject} ${email!.text}`).not.toContain(word);
  expect(await mail.to(RETO_EMAIL)).toHaveLength(0);
  await openNotices(page);
  await page.getByTestId('notifications.entry.open').first().click();
  await page.getByTestId('notice.go').click();
  await expect(page.getByTestId('letters.mine.letter')).toContainText('Schulbestätigung für Mael Wyss');
  await shot('UJ-19.S53', 'MyLetters');
  const text = await letterText(page);
  expect(text).toContain('Mael Wyss');
  expect(text).not.toContain('Hofmatt');

  // What the office deletes is gone for her at once.
  await office.getByTestId('letters.remove').click();
  await office.getByTestId('letters.remove.yes').click();
  await expect(page.getByTestId('letters.mine.none')).toBeVisible();
});
