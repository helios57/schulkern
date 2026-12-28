import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { BERGWIL, TALWIL, TIMO, enterTimo, group, setUpCommunes } from '../../fixtures/communes';
import { openNotices } from '../../fixtures/decide';
import { bytesOf, downloadOf, pdfText } from '../../fixtures/exports';
import { change, field, idOf, openForm } from '../../fixtures/family-form';
import { MAEL, SANDRA_EMAIL, enterParents, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import { seed } from '../../fixtures/seed';
import { KARIN, enter, onDay } from '../../fixtures/year-report';

// UJ-19.S54 to S57: the communes of the children and the confirmations of school and of leaving for them (slice 9B.50, core; REQ-CUST-COMM-035 to -039; boards Communes,
// Confirmations, PersonDetail, FamilyForm, Dashboard, LetterList, MyLetters). Who may do what, what the office notes as sent, and the end of the last grade: Go tests (UJ-19.E53 to E55).

const LEO = 'Leo Keller';
const WITHOUT = 'Ohne Schulgemeinde';
/** Two days after the start: the day the school sets for its confirmations. */
const PREPARED = { month: 1, day: 13 };
const ON_THE_DAY = '2027-01-13T09:00:00+01:00';

/** The notices of the person of the page about confirmations. */
async function readyNotices(page: Page) {
  await openNotices(page);
  return page.getByTestId('notifications.entry.what').filter({ hasText: 'Bestätigungen für die Schulgemeinden' });
}

test('the office keeps the communes, and what a mother names holds once the office took it over @UJ-19.S54 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await page.goto('/settings');
  await page.getByTestId('settings.communes').click();
  await expect(page.getByTestId('communes.none')).toBeVisible();
  await expect(page.getByTestId('communes.mail')).toContainText('schickt den Gemeinden keine E-Mails');
  await page.getByTestId('communes.month').selectOption({ label: 'September' });
  await page.getByTestId('communes.day').selectOption('1');
  await expect(page.getByTestId('communes.template.school')).toContainText('Schulbestätigung');
  await page.getByTestId('communes.rules.save').click();
  await expect(page.getByTestId('communes.rules.saved')).toContainText('Gespeichert.');

  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto('/letters');
  await office.getByTestId('letters.toConfirmations').click();
  await office.getByTestId('confirmations.toCommunes').click();
  await expect(office.getByTestId('communes.rules.save')).toHaveCount(0);
  await office.getByTestId('communes.add').click();
  await office.getByTestId('communes.name').fill(TALWIL.name);
  await office.getByTestId('communes.email').fill('schule');
  await office.getByTestId('communes.save').click();
  await expect(office.getByTestId('communes.failed')).toContainText('Bitte prüfe die E-Mail-Adresse.');
  await office.getByTestId('communes.email').fill(TALWIL.email);
  await office.getByTestId('communes.street').fill('Dorfplatz');
  await office.getByTestId('communes.number').fill('1');
  await office.getByTestId('communes.postalCode').fill('9998');
  await office.getByTestId('communes.town').fill('Talwil');
  await office.getByTestId('communes.save').click();
  await office.getByTestId('communes.add').click();
  await office.getByTestId('communes.name').fill(BERGWIL.name);
  await office.getByTestId('communes.save').click();
  await expect(office.getByTestId('communes.commune')).toHaveCount(2);

  await office.goto(`/people/${await idOf(office, server, LEO)}`);
  await expect(office.getByTestId('communeCard.name')).toHaveText('Keine Schulgemeinde');
  await office.getByTestId('communeCard.edit').click();
  await office.getByTestId('communeCard.pick').selectOption({ label: TALWIL.name });
  await office.getByTestId('communeCard.save').click();
  await expect(office.getByTestId('communeCard.name')).toHaveText(TALWIL.name);
  await shot('UJ-19.S54', 'PersonDetail', office);

  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  await openForm(mother, 'Mael');
  const commune = field(mother, 'core.commune');
  await expect(commune.getByTestId('form.field.note')).toHaveText(
    'Die Schule schickt der Schulgemeinde jedes Jahr eine Schulbestätigung für Ihr Kind. Sie bekommen eine Kopie davon.',
  );
  await commune.getByTestId('form.field.edit').click();
  await commune.getByTestId('form.edit.choice').selectOption({ label: BERGWIL.name });
  await commune.getByTestId('form.field.keep').click();
  await expect(commune.getByTestId('form.field.answer')).toContainText(BERGWIL.name);
  await shot('UJ-19.S54', 'FamilyForm', mother);
  await mother.getByTestId('form.confirm.send').click();

  const mael = await idOf(office, server, MAEL.name);
  await office.goto(`/people/${mael}`);
  await expect(office.getByTestId('communeCard.name')).toHaveText('Keine Schulgemeinde');
  await office.goto('/family-form/changes');
  await office.getByTestId('changes.child').click();
  const asked = change(office, 'Personalien: Schulgemeinde');
  await expect(asked.getByTestId('changes.after')).toContainText(BERGWIL.name);
  await asked.getByTestId('changes.take').click();
  await expect(office.getByTestId('changes.done')).toContainText('Alles ist entschieden.');
  await office.goto(`/people/${mael}`);
  await expect(office.getByTestId('communeCard.name')).toHaveText(BERGWIL.name);

  // The leadership removes the commune: the question names the child, and afterwards he has none.
  await page.getByRole('button', { name: `Entfernen: ${BERGWIL.name}` }).click();
  await expect(page.getByTestId('communes.remove.ask')).toContainText('1 Kind gehört zu dieser Gemeinde');
  await shot('UJ-19.S54', 'Communes');
  await page.getByTestId('communes.remove.yes').click();
  await expect(page.getByTestId('communes.commune')).toHaveCount(1);
  await expect(office.getByTestId('communeCard.name')).toHaveText('Keine Schulgemeinde');
});

test('on the day the school set the confirmations are ready, and the office finishes them and sends the PDF itself @UJ-19.S55 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await setUpPlaces(admin, server);
  await setUpCommunes(admin, server, PREPARED, { [TALWIL.name]: [LEO], [BERGWIL.name]: [MAEL.name] });
  await enterTimo(admin, server);
  await useSession(page, 'andrea');
  await page.goto('/letters/confirmations');
  await expect(page.getByTestId('confirmations.next')).toContainText('am 13.01.2027 bereit');
  await expect(page.getByTestId('confirmations.none')).toBeVisible();

  await server.clock.set(ON_THE_DAY);
  await server.quiesce();
  await expect(await readyNotices(page)).toHaveCount(1);
  await page.goto('/overview');
  await expect(page.getByTestId('people.dashboard.confirmations.due')).toContainText('Schulbestätigungen');
  await shot('UJ-19.S55', 'Dashboard');
  await page.getByTestId('people.dashboard.confirmations.due').click();
  await expect(page.getByTestId('confirmations.noMail')).toContainText('schickt den Gemeinden keine E-Mails');
  await expect(group(page, TALWIL.name).getByTestId('confirmations.child')).toHaveText([/Leo Keller/]);

  // Timo has no commune: the office gives him one here, and he stands with it.
  await page.locator('sk-people-search input').fill('timo');
  const timo = group(page, WITHOUT).getByTestId('confirmations.child');
  await expect(timo).toHaveText([/Timo Brunner/]);
  await expect(timo.getByTestId('confirmations.review')).toHaveCount(0);
  await timo.getByTestId('confirmations.pick').selectOption({ label: TALWIL.name });
  await timo.getByTestId('confirmations.assign').click();
  await expect(page.getByTestId('confirmations.done')).toContainText(`${TIMO} gehört jetzt zu: ${TALWIL.name}.`);
  await page.locator('sk-people-search input').fill('');
  const talwil = group(page, TALWIL.name);
  await expect(talwil.getByTestId('confirmations.child')).toHaveText([/Timo Brunner/, /Leo Keller/]);
  await talwil.getByTestId('confirmations.finish').click();
  await expect(talwil.getByTestId('confirmations.state')).toHaveText('Geprüft, noch nicht verschickt');
  await expect(talwil.getByTestId('confirmations.child')).toHaveCount(0);

  // One file with a letter for each child of this commune, and nobody else in it.
  const file = await downloadOf(page, () => talwil.getByTestId('confirmations.download').click());
  const text = pdfText(await bytesOf(file));
  for (const word of [LEO, TIMO, '9. Mai 2017', '2026/27', TALWIL.name]) expect(text).toContain(word);
  expect(text).not.toContain('Mael');
  // Leo's went out alone, Timo's later with the rest.
  await talwil.getByTestId('confirmations.children').locator('summary').click();
  const leo = talwil.getByTestId('confirmations.finished').filter({ hasText: LEO });
  await leo.getByTestId('confirmations.markSentOne').click();
  await expect(leo.getByTestId('confirmations.sent')).toHaveText(
    'Verschickt am 13.01.2027, 09:00, festgehalten von Andrea Brunner',
  );
  await expect(talwil.getByTestId('confirmations.state')).toHaveText('1 von 2 verschickt');
  await shot('UJ-19.S55', 'Confirmations');
  await talwil.getByTestId('confirmations.markSent').click();
  await expect(talwil.getByTestId('confirmations.state')).toHaveText('Verschickt');
  await expect(talwil.getByTestId('confirmations.markSent')).toHaveCount(0);
  await server.quiesce();
  expect(await mail.to(TALWIL.email)).toEqual([]);
  // Another night brings nothing twice.
  await server.clock.set('2027-01-14T09:00:00+01:00');
  await server.quiesce();
  await expect(await readyNotices(page)).toHaveCount(1);
});

test('a child who comes or leaves during the year is asked about, once @UJ-19.S56 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  // The day of this school year is over: only who comes from now on is asked about.
  await setUpCommunes(page, server, { month: 1, day: 5 }, { [TALWIL.name]: [LEO] });
  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto('/overview');
  await expect(
    office.getByTestId('people.dashboard.quick').or(office.getByTestId('people.dashboard.add')),
  ).toBeVisible();
  await expect(office.getByTestId('people.dashboard.confirmations.hint')).toHaveCount(0);
  await enterTimo(page, server, { year: 2027, month: 1, day: 11 });
  const hint = office.getByTestId('people.dashboard.confirmations.hint');
  await expect(hint).toHaveText(`Schulbestätigung für ${TIMO}: Die Schulgemeinde fehlt.`);
  await hint.click();
  const open = office.getByTestId('confirmations.hint');
  await open.getByTestId('confirmations.pick').selectOption({ label: TALWIL.name });
  await open.getByTestId('confirmations.assign').click();
  await expect(open.getByTestId('confirmations.hint.text')).toHaveText(
    `Schulbestätigung für ${TIMO} an die ${TALWIL.name} schicken?`,
  );
  await shot('UJ-19.S56', 'Confirmations', office);
  const file = await downloadOf(office, () => open.getByTestId('confirmations.review').click());
  expect(pdfText(await bytesOf(file))).toContain(TIMO);
  await open.getByTestId('confirmations.finishOne').click();
  await expect(open).toHaveCount(0);
  await expect(group(office, TALWIL.name).getByTestId('confirmations.sending')).toContainText('1 Bestätigung');

  // Timo moves before it is sent: the old confirmation is in no PDF any more, and the new commune is asked about.
  await office.goto(`/people/${await idOf(office, server, TIMO)}`);
  await office.getByTestId('communeCard.edit').click();
  await office.getByTestId('communeCard.pick').selectOption({ label: BERGWIL.name });
  await office.getByTestId('communeCard.save').click();
  await expect(office.getByTestId('communeCard.name')).toHaveText(BERGWIL.name);
  await office.goto('/letters/confirmations');
  await expect(open.getByTestId('confirmations.hint.text')).toHaveText(
    `Schulbestätigung für ${TIMO} an die ${BERGWIL.name} schicken?`,
  );
  const old = group(office, TALWIL.name);
  await expect(old.getByTestId('confirmations.state')).toHaveText('Gilt nicht mehr');
  await expect(old.getByTestId('confirmations.download')).toHaveCount(0);
  await expect(old.getByTestId('confirmations.markSent')).toHaveCount(0);
  await old.getByTestId('confirmations.children').locator('summary').click();
  await expect(old.getByTestId('confirmations.outdated')).toContainText('Bitte nicht verschicken.');
  await shot('UJ-19.S56', 'Confirmations', office);
  await old.getByTestId('confirmations.restore').click();
  await expect(old).toHaveCount(0);
  await open.getByTestId('confirmations.finishOne').click();
  await expect(group(office, BERGWIL.name).getByTestId('confirmations.sending')).toHaveCount(1);

  // Leo is missing on the list of the next school year: he has left with its beginning.
  await createNextYear(page, server);
  await onDay(server, '2027-08-17T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  await importRoster(page, [LEO]);
  // Who is missing has left once the new year is settled, a month later (REQ-CUST-GOV-072).
  await onDay(server, '2027-09-17T09:00:00+02:00');
  await enter(office, server, mail, seed.people.andrea.email);
  await office.goto('/overview');
  // Timo is on no list of the school either, and somebody else has gone too.
  await expect(hint).toHaveText('Eintritte und Austritte: 3 Bestätigungen für die Gemeinden prüfen');
  await shot('UJ-19.S56', 'Dashboard', office);
  await hint.click();
  const leaves = open.filter({ hasText: LEO });
  await expect(leaves.getByTestId('confirmations.hint.text')).toHaveText(
    `Austrittsbestätigung für ${LEO} an die ${TALWIL.name} schicken?`,
  );
  await expect(leaves.getByTestId('confirmations.what')).toHaveText('Austritt, letzter Schultag 02.07.2027');
  await leaves.getByTestId('confirmations.discard').click();
  await expect(open).toHaveCount(2);
  // Discarded by mistake: it comes back.
  const discarded = office.getByTestId('confirmations.discarded');
  await discarded.locator('summary').click();
  await discarded.getByTestId('confirmations.restore').click();
  await expect(leaves).toHaveCount(1);
  const paper = await downloadOf(office, () => leaves.getByTestId('confirmations.review').click());
  const text = pdfText(await bytesOf(paper));
  for (const word of [LEO, '2. Juli 2027']) expect(text).toContain(word);
});

test('the parents get their copy once the office notes that the confirmation is sent @UJ-19.S57 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await enterParents(admin, server);
  await setUpCommunes(admin, server, PREPARED, { [TALWIL.name]: [LEO], [BERGWIL.name]: [MAEL.name] });
  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  const seen = (await mail.to(SANDRA_EMAIL)).map((m) => m.id);
  const news = async () => (await mail.to(SANDRA_EMAIL)).filter((m) => !seen.includes(m.id));
  await server.clock.set(ON_THE_DAY);
  await server.quiesce();
  await useSession(page, 'andrea');
  await page.goto('/letters/confirmations');
  const bergwil = group(page, BERGWIL.name);
  await bergwil.getByTestId('confirmations.finish').dblclick();
  await expect(bergwil.getByTestId('confirmations.sending')).toHaveCount(1);
  await server.quiesce();
  expect(await news()).toEqual([]);
  // Until then it is the letter of the commune alone: nobody can send or delete it.
  const mael = await idOf(page, server, MAEL.name);
  const list = await newPage();
  await useSession(list, 'andrea');
  await list.goto(`/letters/of/${mael}`);
  await expect(list.getByTestId('letters.forCommune')).toHaveCount(1);
  await expect(list.getByTestId('letters.letter')).toHaveCount(1);
  await expect(list.getByTestId('letters.recipient')).toHaveCount(0);
  await expect(list.getByTestId('letters.send').or(list.getByTestId('letters.remove'))).toHaveCount(0);
  await shot('UJ-19.S57', 'Confirmations');
  await bergwil.getByTestId('confirmations.markSent').click();
  await expect(page.getByTestId('confirmations.done')).toContainText('Die Eltern bekommen jetzt ihre Kopie.');
  await expect(bergwil.getByTestId('confirmations.state')).toHaveText('Verschickt');
  await server.quiesce();

  // The copy is a letter like every other one: a neutral email, and it opens after the sign-in. The commune gets no email.
  const [email, ...more] = await news();
  expect(more).toEqual([]);
  for (const word of ['Mael', 'Wyss', 'Bergwil', 'bestätig'])
    expect(`${email!.subject} ${email!.text}`).not.toContain(word);
  for (const { email: address } of [TALWIL, BERGWIL]) expect(await mail.to(address)).toEqual([]);
  await mother.goto('/letters/mine');
  await expect(mother.getByTestId('letters.mine.letter')).toContainText('Schulbestätigung für Mael Wyss');
  await shot('UJ-19.S57', 'MyLetters', mother);
  const copy = await downloadOf(mother, () => mother.getByTestId('letters.open').click());
  // It is the letter that the commune got, and says nothing about a parent.
  const text = pdfText(await bytesOf(copy));
  for (const word of [MAEL.name, BERGWIL.name]) expect(text).toContain(word);
  for (const word of ['Sandra', 'Reto']) expect(text).not.toContain(word);

  // Among his letters the office sees that one letter with whoever has it, and does not delete it here.
  await page.goto(`/letters/of/${await idOf(page, server, MAEL.name)}`);
  await expect(page.getByTestId('letters.forCommune')).toHaveCount(1);
  await expect(page.getByTestId('letters.letter')).toHaveCount(1);
  await expect(page.getByTestId('letters.remove')).toHaveCount(0);
  await expect(page.getByTestId('letters.recipient').filter({ hasText: 'Sandra Wyss' })).toContainText('Gesendet');
  await expect(page.getByTestId('letters.recipient').filter({ hasText: 'Reto Wyss' })).toContainText('Nur per Post');
  await shot('UJ-19.S57', 'LetterList');
});
