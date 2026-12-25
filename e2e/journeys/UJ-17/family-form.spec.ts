import { expect, test } from '../../fixtures';
import { blocks, change, codes, confirmWith, field, idOf, openForm, words } from '../../fixtures/family-form';
import { confirmFactor } from '../../fixtures/health';
import { MAEL, SANDRA, SANDRA_EMAIL } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S160 to S163: the form of the families (slice 9B.18, core; REQ-CUST-GOV-074 to -076; boards FormSettings, FamilyForms, FamilyForm, FormChanges,
// FormReview, PersonDetail). The rights of each field, two who save at once and what a block refuses: Go tests of core/familyform and core/childdata. The
// blocks of the features: family-form.all.spec.ts.

const { andrea } = seed.people;
// Both parents of Noel have an account.
const [MONIKA, URS] = ['Monika Christen', 'Urs Christen'].map((n) => seed.roster.guardians.find((g) => g.name === n)!);

test('the school admin puts the form of a level together, with a block of her own @UJ-17.S160 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  await openForm(mother, 'Mael');
  expect(await blocks(mother)).toEqual([
    'Personalien',
    'Deine Adresse und Nummern',
    'Kontakte für den Notfall',
    'GA oder Halbtax',
    'Kenntnisse und Hobbies der Eltern',
  ]);

  await useSession(page, 'karin');
  await page.goto('/settings');
  await page.getByTestId('settings.familyForm').click();
  await page.getByTestId('form.settings.own.add').click();
  await page.getByTestId('form.block.save').click();
  await expect(page.getByTestId('form.settings.own.problem')).toHaveText('Der Baustein braucht einen Titel.');
  await page.getByTestId('form.block.name').fill('Ausflüge');
  await page.getByTestId('form.block.note').fill('Damit wir ohne Rückfragen planen können.');
  await page.getByTestId('form.block.readers').selectOption({ label: 'Auch Coach und Lehrpersonen des Kindes' });
  await page.getByTestId('form.block.field.name').fill('Kann schwimmen');
  await page.getByTestId('form.block.field.kind').selectOption({ label: 'Ja oder Nein' });
  await page.getByTestId('form.block.field.add').click();
  const second = page.getByTestId('form.block.field').nth(1);
  await second.getByTestId('form.block.field.name').fill('Unterwegs');
  await second.getByTestId('form.block.field.kind').selectOption({ label: 'Auswahl' });
  await second.getByTestId('form.block.option').first().fill('zu Fuss');
  await second.getByTestId('form.block.option').nth(1).fill('mit dem Velo');
  await shot('UJ-17.S160', 'FormSettings');
  await page.getByTestId('form.block.save').click();
  await expect(page.getByTestId('form.settings.own.done')).toHaveText('Gespeichert.');
  await expect(page.getByTestId('form.settings.ownBlock')).toContainText('Kann schwimmen');

  // The form of Mael's level shows the block first and no skills.
  const level = page.getByTestId('form.settings.level.choose');
  await level.selectOption({ label: 'Primarschule' });
  const row = (name: string) => page.getByTestId('form.settings.block').filter({ hasText: name });
  await row('Kenntnisse und Hobbies').getByTestId('form.settings.block.shown').uncheck();
  await expect(row('Kenntnisse und Hobbies').getByTestId('form.settings.block.up')).toHaveCount(0);
  const names = await page.getByTestId('form.settings.block.name').allInnerTexts();
  for (let place = names.indexOf('Ausflüge'); place > 0; place--)
    await row('Ausflüge').getByTestId('form.settings.block.up').click();
  await expect(page.getByTestId('form.settings.block.name').first()).toHaveText('Ausflüge');
  await page.getByTestId('form.settings.save').click();
  await expect(page.getByTestId('form.settings.saved')).toHaveText('Gespeichert.');
  await shot('UJ-17.S160', 'FormSettings');

  // Her open form follows.
  await expect(mother.getByTestId('form.block.title').first()).toHaveText('Ausflüge');
  expect(await blocks(mother)).toEqual([
    'Ausflüge',
    'Personalien',
    'Deine Adresse und Nummern',
    'Kontakte für den Notfall',
    'GA oder Halbtax',
  ]);
  await expect(mother.getByTestId('form.block.hint').first()).toHaveText('Damit wir ohne Rückfragen planen können.');
});

test('a mother corrects what is wrong, goes on later and confirms; the father reads what changes @UJ-17.S161 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await signIn(page, server, mail, MONIKA!.email);
  await openForm(page, 'Noel');
  await expect(page.getByTestId('form.confirmed')).toHaveText('Noch nicht bestätigt');
  await expect(page.getByTestId('form.block.readers').first()).toContainText(
    'Die AHV-Nummer und die Nationalität lesen nur Sekretariat und Schulleitung.',
  );
  await expect(page.getByTestId('form.confirm.summary')).toHaveText('Du hast nichts geändert.');

  const languages = field(page, 'core.languages');
  await languages.getByTestId('form.field.edit').click();
  await languages.getByTestId('form.edit.code').last().selectOption({ label: 'Deutsch' });
  await languages.getByTestId('form.edit.code').last().selectOption({ label: 'Italienisch' });
  // What is typed and not kept is asked for before she leaves, and the form is not confirmed over it.
  await page.getByTestId('form.confirm.send').click();
  await expect(page.getByTestId('form.confirm.problem')).toContainText('Eine Angabe ist noch offen');
  await languages.getByTestId('form.field.keep').click();
  await expect(languages.getByTestId('form.field.answer')).toContainText('Neu, noch nicht bestätigt');
  const card = field(page, 'form.travelcard');
  await card.getByTestId('form.field.edit').click();
  await card.getByTestId('form.edit.choice').selectOption({ label: 'Halbtax' });
  await card.getByTestId('form.field.keep').click();
  await expect(card.getByTestId('form.field.answer')).toContainText('Halbtax');
  const own = field(page, 'core.own_contact');
  await own.getByTestId('form.field.edit').click();
  await own.getByTestId('form.edit.street').fill('Seeweg');
  await own.getByTestId('form.edit.postalCode').fill('9998');
  await own.getByTestId('form.edit.town').fill('Lernwil');
  await own.getByTestId('form.edit.ownPhone').first().fill('079 000 43 99');
  await shot('UJ-17.S161', 'FamilyForm');
  await own.getByTestId('form.field.keep').click();
  await expect(own.getByTestId('form.field.answer')).toContainText('Seeweg');

  // Later she finds everything again.
  await page.goto('/family-form');
  await expect(page.getByTestId('forms.child')).toContainText('3 Angaben noch nicht bestätigt');
  await shot('UJ-17.S161', 'FamilyForms');
  await page.getByTestId('forms.child').click();
  await expect(page.getByTestId('form.confirm.summary')).toHaveText('3 Änderungen gehen an das Sekretariat.');
  await expect(languages.getByTestId('form.field.answer')).toContainText('Italienisch');

  const father = await newPage();
  await signIn(father, server, mail, URS!.email);
  await openForm(father, 'Noel');
  await expect(father.getByTestId('form.field.answer')).toHaveCount(0);

  await page.getByTestId('form.confirm.send').click();
  await expect(page.getByTestId('form.confirm.done')).toHaveText(
    'Danke. Das Sekretariat prüft deine Änderungen. Informiert: Urs Christen.',
  );
  await expect(card.getByTestId('form.field.waiting')).toContainText('Halbtax');
  await expect(card.getByTestId('form.field.value')).toHaveText('keine Angabe');
  await shot('UJ-17.S161', 'FamilyForm');

  // The father reads what changes, never her address.
  await expect(father.getByTestId('form.confirmed')).toHaveText(
    `Zuletzt bestätigt von ${MONIKA!.name} am ${await today(server)}`,
  );
  await expect(field(father, 'form.travelcard').getByTestId('form.field.waiting')).toContainText('Halbtax');
  await expect(father.getByRole('main')).not.toContainText('Seeweg');
  await father.goto('/notifications');
  await expect(father.getByTestId('notifications.entry.what').first()).toContainText('Noel');
  await expect(father.getByRole('main')).not.toContainText('Halbtax');

  // The mail to the office names neither the child nor a value.
  await server.quiesce();
  const [email] = await mail.to(andrea.email);
  for (const word of ['Noel', 'Halbtax', 'Seeweg']) expect(email!.text).not.toContain(word);
});

test('the office takes one answer over and declines another with a reason @UJ-17.S162 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  await useSession(page, 'andrea');
  const mael = await idOf(page, server, MAEL.name);
  await confirmWith(mother, server, mael, { 'core.languages': codes('de', 'it'), 'form.skills': words('Backen') });
  await openForm(mother, 'Mael');

  await page.goto('/people');
  await page.getByTestId('people.tab.forms').click();
  await expect(page.getByTestId('changes.child')).toContainText('Mael Wyss');
  await expect(page.getByTestId('changes.child')).toContainText('2 Änderungen');
  await page.getByTestId('search').fill('hofer');
  await expect(page.getByTestId('search.none')).toContainText('Niemand gefunden.');
  await page.getByTestId('search').fill('wyss');
  await expect(page.getByTestId('search.found')).toHaveText('1 von 1');
  await shot('UJ-17.S162', 'FormChanges');
  // The values open with her second factor alone, and it has become too old.
  await server.clock.advance('11m');
  await page.getByTestId('changes.child').click();
  await confirmFactor(page, server, andrea.email, 'andrea');
  const languages = change(page, 'Personalien: Muttersprache');
  await expect(languages.getByTestId('changes.before')).toContainText('keine Angabe');
  await expect(languages.getByTestId('changes.after')).toContainText('Italienisch');
  await expect(languages.getByTestId('changes.by')).toContainText(SANDRA);
  const skills = change(page, 'Kenntnisse und Hobbies der Eltern');
  await skills.getByTestId('changes.decline').click();
  await skills.getByTestId('changes.send').click();
  await expect(skills).toContainText('Bitte begründe kurz.');
  await skills.getByTestId('changes.reason').fill('Bitte zuerst mit der Klasse absprechen.');
  await shot('UJ-17.S162', 'FormReview');
  await skills.getByTestId('changes.send').click();
  await expect(page.getByTestId('changes.done')).toContainText('Abgelehnt. Die Familie ist informiert.');
  await expect(field(mother, 'form.skills').getByTestId('form.field.declined')).toContainText(
    'Begründung: Bitte zuerst mit der Klasse absprechen.',
  );
  await expect(field(mother, 'core.languages').getByTestId('form.field.waiting')).toBeVisible();
  await languages.getByTestId('changes.take').click();
  await expect(page.getByTestId('changes.done')).toContainText('Alles ist entschieden.');
  await expect(page.getByTestId('changes.change')).toHaveCount(0);

  // It holds from now on, and the family sees it at once.
  await expect(field(mother, 'core.languages').getByTestId('form.field.value')).toContainText('Italienisch');
  await expect(field(mother, 'core.languages').getByTestId('form.field.waiting')).toHaveCount(0);
  await mother.goto('/notifications');
  await expect(mother.getByTestId('notifications.entry.what').first()).toContainText('Mael');
});

test('on the page of a child everybody reads what is theirs to read @UJ-17.S163 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const mother = await newPage();
  await signIn(mother, server, mail, seed.people.mirjam.email);
  await useSession(page, 'karin');
  const leo = await idOf(page, server, 'Leo Keller');
  await confirmWith(mother, server, leo, {
    'core.languages': codes('de', 'fr'),
    'core.nationalities': codes('CH', 'IT'),
  });
  // His coach has the page of Leo open: what is taken over stands there at once.
  const coach = await newPage();
  await useSession(coach, 'lukas');
  await coach.goto(`/student/${leo}`);
  await expect(coach.getByTestId('childData.value').first()).toHaveText('keine Angabe');
  await page.goto(`/family-form/changes/${leo}`);
  await change(page, 'Personalien: Muttersprache').getByTestId('changes.take').click();
  await expect(page.getByTestId('changes.change')).toHaveCount(1);
  await change(page, 'Personalien: Nationalität').getByTestId('changes.take').click();
  await expect(page.getByTestId('changes.done')).toContainText('Alles ist entschieden.');

  await page.goto(`/people/${leo}`);
  const data = page.getByTestId('childData');
  await expect(data.getByTestId('childData.name')).toContainText(['Nationalität', 'Muttersprache']);
  await expect(data).toContainText('Italien');
  await shot('UJ-17.S163', 'PersonDetail');

  // His coach reads the first language and nothing of the rest.
  await expect(coach.getByTestId('childData.name')).toHaveText([
    'Muttersprache',
    'GA oder Halbtax',
    'Kenntnisse und Hobbies der Eltern',
  ]);
  await expect(coach.getByTestId('childData.value').first()).toContainText('Französisch');
  await expect(coach.getByTestId('childData.value').nth(1)).toHaveText('keine Angabe');
  await expect(coach.getByRole('main')).not.toContainText('Nationalität');
  await shot('UJ-17.S163', 'PersonDetail', coach);
});

async function today(server: { clock: { now(): Promise<Date> } }): Promise<string> {
  return (await server.clock.now()).toLocaleDateString('de-CH', {
    timeZone: 'Europe/Zurich',
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
  });
}
