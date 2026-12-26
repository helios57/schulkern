import type { Locator, Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { field, openForm } from '../../fixtures/family-form';
import { confirmFactor } from '../../fixtures/health';
import { MAEL, SANDRA, SANDRA_EMAIL, download } from '../../fixtures/lists';
import { signIn, useSession, storedFactor } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-17.S190 to S193: the yearly check of the form of the families (slice 9B.42, core; REQ-CUST-GOV-081, -082; boards FormCheck, FamilyForm, FamilyForms). The
// reminders exactly once, a child who comes or leaves, the rights and the siblings: Go tests of core/familyform.

const { andrea } = seed.people;
const row = (page: Page, name: string): Locator =>
  page
    .getByTestId('check.child')
    .filter({ has: page.getByTestId('check.child.name').getByText(name, { exact: true }) });

/** The school admin starts the check until 29 January 2027. */
async function start(page: Page): Promise<void> {
  await page.goto('/family-form/check');
  await page.getByTestId('check.edit').click();
  await page.getByTestId('check.deadline').fill('29.01.2027');
  await page.getByTestId('check.save').click();
  await expect(page.getByTestId('check.done')).toContainText('Gestartet. Informiert:');
}

test('the school admin starts the yearly check, and every family reads until when @UJ-17.S190 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  await openForm(mother, 'Mael');
  await expect(mother.getByTestId('form.deadline')).toHaveCount(0);

  await useSession(page, 'karin');
  await page.goto('/people');
  await page.getByTestId('people.tab.forms').click();
  await page.getByTestId('changes.check').click();
  await expect(page.getByTestId('check.line')).toContainText('Noch nie gestartet.');
  await page.getByTestId('check.edit').click();
  await expect(page.getByTestId('check.remind')).toHaveValue('7, 0');
  await page.getByTestId('check.deadline').fill('11.01.2027');
  await page.getByTestId('check.remind').fill('bald');
  await page.getByTestId('check.save').click();
  await expect(page.getByTestId('check')).toContainText('Höchstens fünf Zahlen von 0 bis 60');
  await page.getByTestId('check.remind').fill('7, 0');
  await page.getByTestId('check.save').click();
  await expect(page.getByTestId('check.problem')).toHaveText('Wähle einen Tag nach heute, höchstens ein Jahr voraus.');
  await page.getByTestId('check.deadline').fill('29.01.2027');
  await shot('UJ-17.S190', 'FormCheck');
  await page.getByTestId('check.save').click();
  await expect(page.getByTestId('check.done')).toContainText('Gestartet. Informiert:');
  await expect(page.getByTestId('check.head').first()).toHaveText('Frist: 29.01.2027');
  await expect(page.getByTestId('check.head').nth(1)).toHaveText(/^0 von \d+ bestätigt$/);
  await expect(row(page, MAEL.name)).toContainText(SANDRA);
  await shot('UJ-17.S190', 'FormCheck');

  // Her open form follows, and she confirms: she is gone from the list at once.
  await expect(mother.getByTestId('form.deadline')).toHaveText('Bitte bis am 29.01.2027 bestätigen');
  await shot('UJ-17.S190', 'FamilyForm', mother);
  await mother.goto('/family-form');
  await expect(mother.getByTestId('forms.deadline')).toHaveText('Bitte bis am 29.01.2027 bestätigen');
  await shot('UJ-17.S190', 'FamilyForms', mother);
  await mother.getByTestId('forms.child').click();
  await mother.getByTestId('form.confirm.send').click();
  await expect(mother.getByTestId('form.confirm.done')).toContainText('Danke. Die Angaben sind bestätigt.');
  await expect(mother.getByTestId('form.deadline')).toHaveCount(0);
  await expect(row(page, MAEL.name)).toHaveCount(0);
  await expect(page.getByTestId('check.head').nth(1)).toHaveText(/^1 von \d+ bestätigt$/);

  await server.quiesce();
  // The email names the topic and no child, the notice in the portal the day.
  const mails = (await mail.to(SANDRA_EMAIL)).filter((m) => m.text.includes('Formular «Organisatorisches»'));
  expect(mails).toHaveLength(1);
  expect(mails[0]!.text).not.toContain(MAEL.firstName);
  expect((await noticeList(mother)).join()).toContain('29.01.2027');

  // It ends when the school admin says so.
  await page.getByTestId('check.end').click();
  await expect(page.getByTestId('check.end.ask')).toContainText('es gelten die bisherigen Angaben');
  await page.getByTestId('check.end.yes').click();
  await expect(page.getByTestId('check.done')).toHaveText('Beendet.');
  await expect(page.getByTestId('check.none')).toBeVisible();
});

test('whoever has not confirmed is reminded by itself a week before, and by hand from the list @UJ-17.S191 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await start(page);
  await server.clock.set('2027-01-21T09:00:00+01:00');
  await server.quiesce();
  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  const reminders = async () =>
    (await noticeList(mother)).filter((what) => what.includes('ist noch nicht bestätigt')).length;
  expect(await reminders()).toBe(0);
  await server.clock.set('2027-01-22T09:00:00+01:00');
  await server.quiesce();
  expect(await reminders()).toBe(1);

  // Her session of the first day is over: she signs in again with her second factor.
  const office = await newPage();
  storedFactor(server, 'andrea', andrea.email);
  await signIn(office, server, mail, andrea.email);
  await office.goto('/family-form/check');
  await expect(row(office, MAEL.name).getByTestId('check.child.meta')).toContainText('zuletzt erinnert am 22.01.2027');
  // Starting and ending is the school admin's.
  await expect(office.getByTestId('check.edit')).toHaveCount(0);
  await office.getByTestId('lists.filter.level').selectOption({ label: 'Primarschule' });
  await office.getByTestId('search').fill('wyss');
  await expect(office.getByTestId('check.child')).toHaveCount(1);
  await expect(office.getByTestId('check.remindAll')).toHaveText('Alle erinnern (1)');
  await server.clock.set('2027-01-25T09:00:00+01:00');
  await row(office, MAEL.name).getByTestId('check.child.remind').click();
  await expect(office.getByTestId('check.told')).toHaveText('Erinnert für ein Kind.');
  await expect(row(office, MAEL.name).getByTestId('check.child.meta')).toContainText('zuletzt erinnert am 25.01.2027');
  await shot('UJ-17.S191', 'FormCheck', office);
  await server.quiesce();
  expect(await reminders()).toBe(2);
});

test('what is the same for brothers and sisters is entered once @UJ-17.S193 @phone', async ({
  page,
  server,
  mail,
  shot,
}) => {
  await signIn(page, server, mail, seed.people.mirjam.email);
  await openForm(page, 'Leo');
  const languages = field(page, 'core.languages');
  await languages.getByTestId('form.field.edit').click();
  await expect(languages.getByTestId('form.field.forAll')).toBeChecked();
  await expect(languages).toContainText('Gilt auch für Norah');
  await languages.getByTestId('form.edit.code').last().selectOption({ label: 'Italienisch' });
  await shot('UJ-17.S193', 'FamilyForm');
  await languages.getByTestId('form.field.keep').click();
  await expect(languages.getByTestId('form.field.answer')).toContainText('Italienisch');
  // What is about one child alone has no such choice, and what she takes away from it is Leo's alone.
  const card = field(page, 'form.travelcard');
  await card.getByTestId('form.field.edit').click();
  await expect(card.getByTestId('form.field.forAll')).toHaveCount(0);
  await card.getByTestId('form.field.cancel').click();
  const country = field(page, 'core.nationalities');
  await country.getByTestId('form.field.edit').click();
  await country.getByTestId('form.edit.code').last().selectOption({ label: 'Frankreich' });
  await country.getByTestId('form.field.forAll').uncheck();
  await country.getByTestId('form.field.keep').click();
  await expect(country.getByTestId('form.field.answer')).toContainText('Frankreich');

  await openForm(page, 'Norah');
  await expect(field(page, 'core.languages').getByTestId('form.field.answer')).toContainText('Italienisch');
  await expect(field(page, 'core.nationalities').getByTestId('form.field.answer')).toHaveCount(0);
  await expect(page.getByTestId('form.confirm.summary')).toHaveText('Eine Änderung geht an das Sekretariat.');
});

test('the office prints the form and enters what came back on paper @UJ-17.S192 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await start(page);
  const mother = await newPage();
  await signIn(mother, server, mail, SANDRA_EMAIL);
  await openForm(mother, 'Mael');
  const own = await download(mother, 'form.print');
  expect(own.name).toMatch(/^formular-.*\.pdf$/);
  expect(own.data.subarray(0, 5).toString()).toBe('%PDF-');

  await useSession(page, 'andrea');
  await page.goto('/family-form/check');
  // The form opens with her second factor alone, and it has become too old.
  await server.clock.advance('11m');
  const parent = row(page, MAEL.name)
    .getByTestId('check.guardian')
    .filter({ has: page.getByTestId('check.guardian.name').getByText(SANDRA, { exact: true }) });
  await parent.getByTestId('check.guardian.enter').click();
  await confirmFactor(page, server, andrea.email, 'andrea');
  await expect(page.getByTestId('form.paper')).toContainText(`was ${SANDRA} auf Papier geschrieben hat`);
  const skills = field(page, 'form.skills');
  await skills.getByTestId('form.field.edit').click();
  await skills.getByTestId('form.edit.text').fill('Backen mit der Klasse');
  await skills.getByTestId('form.field.keep').click();
  await expect(skills.getByTestId('form.field.answer')).toContainText('Backen mit der Klasse');
  await shot('UJ-17.S192', 'FamilyForm');
  // The mother sees nothing of it before it is entered.
  await expect(field(mother, 'form.skills').getByTestId('form.field.waiting')).toHaveCount(0);
  expect((await download(page, 'form.print')).data.length).toBeGreaterThan(1000);
  await page.getByTestId('form.confirm.send').click();
  await expect(page.getByTestId('form.confirm.done')).toContainText('Eingetragen.');
  await expect(field(mother, 'form.skills').getByTestId('form.field.waiting')).toContainText('Backen mit der Klasse');
  await expect(mother.getByTestId('form.confirmed')).toContainText(`eingetragen von ${andrea.name}`);
  await page.goto('/family-form/check');
  await expect(page.getByTestId('check.head').nth(1)).toHaveText(/^1 von \d+ bestätigt$/);
  await expect(row(page, MAEL.name)).toHaveCount(0);
  await mother.goto('/notifications');
  await expect(mother.getByTestId('notifications.entry.what').first()).toContainText('auf Papier gekommen');
});
