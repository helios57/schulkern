import { expect, test } from '../../fixtures';
import { blocks, change, field, idOf } from '../../fixtures/family-form';
import { MAEL, SANDRA_EMAIL } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S164: what the form of the families asks for the features (slice 9B.18; REQ-CUST-GOV-074 to -076; boards FamilyForm, FormReview): each value stands
// where its feature keeps it, and the half-days and the lunch begin on a day. The blocks without a feature: family-form.spec.ts.

const { andrea } = seed.people;

test('half-days, lunch and allergies go through the form to where they stand @UJ-17.S164 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await signIn(page, server, mail, SANDRA_EMAIL);
  await page.goto('/');
  await page.getByTestId('week.form').click();
  await expect(page.getByTestId('form.child')).toHaveText('Mael: Organisatorisches');
  await expect(page.getByTestId('form.block').first()).toBeVisible();
  const titles = await blocks(page);
  for (const title of ['Belegung', 'Mittagessen', 'Allergien und wichtige Infos', 'Diagnosen'])
    expect(titles).toContain(title);

  const week = field(page, 'schedules.week');
  await week.getByTestId('form.field.edit').click();
  const wednesday = week.getByRole('checkbox', { name: 'Mittwoch, Nachmittag' });
  await expect(wednesday).not.toBeChecked();
  await wednesday.check();
  await shot('UJ-17.S164', 'FamilyForm');
  await week.getByTestId('form.field.keep').click();
  await expect(week.getByTestId('form.field.answer')).toBeVisible();
  const lunch = field(page, 'meals.lunch');
  await lunch.getByTestId('form.field.edit').click();
  await lunch.getByTestId('form.edit.lunch.day').first().check();
  await lunch.getByTestId('form.edit.lunch.menu').selectOption({ label: 'Vegetarisch' });
  await lunch.getByTestId('form.field.keep').click();
  await expect(lunch.getByTestId('form.field.answer')).toContainText('Vegetarisch');
  const important = field(page, 'health.important');
  await important.getByTestId('form.field.edit').click();
  await important.getByTestId('form.edit.text').fill('Nussallergie, EpiPen im Rucksack');
  await important.getByTestId('form.field.keep').click();
  await expect(important.getByTestId('form.field.answer')).toContainText('Nussallergie');
  await page.getByTestId('form.confirm.send').click();
  await expect(page.getByTestId('form.confirm.done')).toContainText('Das Sekretariat prüft deine Änderungen.');

  // Nothing about it leaves in an email.
  await server.quiesce();
  const [email] = await mail.to(andrea.email);
  for (const word of ['Mael', 'Nussallergie', 'Vegetarisch']) expect(email!.text).not.toContain(word);

  const office = await newPage();
  await useSession(office, 'andrea');
  const mael = await idOf(office, server, MAEL.name);
  await office.goto(`/family-form/changes/${mael}`);
  const allergies = change(office, 'Allergien und wichtige Infos');
  await expect(allergies.getByTestId('changes.after')).toContainText('EpiPen im Rucksack');
  await allergies.getByTestId('changes.take').click();
  await expect(important.getByTestId('form.field.value')).toContainText('Nussallergie');
  await expect(important.getByTestId('form.field.waiting')).toHaveCount(0);

  for (const name of ['Belegung', 'Mittagessen']) {
    const c = change(office, name);
    await c.getByTestId('changes.take').click();
    await c.getByTestId('changes.day').fill('31.02.2027');
    await c.getByTestId('changes.send').click();
    await expect(c).toContainText('Dieses Datum geht nicht.');
    await c.getByTestId('changes.day').fill('01.02.2027');
    if (name === 'Belegung') await shot('UJ-17.S164', 'FormReview', office);
    await c.getByTestId('changes.send').click();
    await expect(c).toHaveCount(0);
  }
  await expect(office.getByTestId('changes.done')).toContainText('Alles ist entschieden.');

  // The timetable has the new week from the day on.
  await page.goto('/');
  await page.getByTestId('week.halfDays').click();
  await expect(page.getByTestId('schedule.meta')).toContainText('Mael');
  await expect(page.getByRole('main')).toContainText('01.02.2027');
});
