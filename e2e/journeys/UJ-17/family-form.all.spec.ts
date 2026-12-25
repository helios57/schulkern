import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { blocks, change, field, form, idOf } from '../../fixtures/family-form';
import { withRpc } from '../../fixtures/health';
import { MAEL, SANDRA_EMAIL } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { createYear } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-17.S164, E163, E164: what the form of the families asks for the features (slice 9B.18; REQ-CUST-GOV-074 to -076; boards FamilyForm, FormReview): each value stands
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

test('a week against the rules of the school is for a school admin: the secretary gives it on @UJ-17.E163', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await signIn(page, server, mail, SANDRA_EMAIL);
  await page.goto('/');
  await page.getByTestId('week.form').click();
  const week = field(page, 'schedules.week');
  await week.getByTestId('form.field.edit').click();
  for (const day of ['Montag', 'Dienstag', 'Mittwoch'])
    await week.getByRole('checkbox', { name: `${day}, Vormittag` }).uncheck();
  await week.getByTestId('form.field.keep').click();
  await expect(week.getByTestId('form.field.answer')).toBeVisible();
  await page.getByTestId('form.confirm.send').click();
  await expect(week.getByTestId('form.field.waiting')).toBeVisible();

  const office = await newPage();
  await useSession(office, 'andrea');
  const mael = await idOf(office, server, MAEL.name);
  await office.goto(`/family-form/changes/${mael}`);
  const c = change(office, 'Belegung');
  await c.getByTestId('changes.take').click();
  await c.getByTestId('changes.day').fill('01.02.2027');
  await c.getByTestId('changes.send').click();
  await expect(c.getByTestId('changes.adminOnly')).toHaveText(
    'Das weicht von den Regeln der Schule ab. Darüber entscheidet die Schulleitung.',
  );
  await shot('UJ-17.E163', 'FormReview', office);
  // Nor does a reason help her past the page.
  await withRpc(office, server, async (rpc) => {
    const { changes } = await firstValueFrom(
      rpc.transport.request(form, form.methods.getFamilyFormChanges, { studentId: mael }),
    );
    const refused = firstValueFrom(
      rpc.transport.request(form, form.methods.decideFamilyFormChange, {
        idempotencyKey: crypto.randomUUID(),
        studentId: mael,
        changeId: changes[0]!.id,
        accept: true,
        passOn: false,
        reason: 'So besprochen',
        fromDay: { year: 2027, month: 2, day: 1 },
        seen: changes[0]!.seen,
      }),
    );
    await expect(refused).rejects.toMatchObject({ code: 9, message: 'admin_only' });
  });
  await c.getByTestId('changes.passOn').click();
  await expect(office.getByTestId('changes.done')).toContainText('Die Schulleitung ist informiert.');
  await expect(c.getByTestId('changes.passedOn')).toHaveText('Bei der Schulleitung');

  const admin = await newPage();
  await useSession(admin, 'karin');
  await admin.goto('/notifications');
  const notice = admin.getByTestId('notifications.entry').filter({ hasText: 'weicht von einer Regel der Schule ab' });
  await expect(notice).toHaveCount(1);
  await notice.getByTestId('notifications.entry.open').click();
  await admin.getByTestId('notice.go').click();
  const hers = change(admin, 'Belegung');
  await hers.getByTestId('changes.take').click();
  await hers.getByTestId('changes.day').fill('01.02.2027');
  await hers.getByTestId('changes.send').click();
  await expect(admin.getByTestId('changes.problem')).toContainText('Begründe, warum es trotzdem geht.');
  await hers.getByTestId('changes.reason').fill('Mit der Familie besprochen');
  await hers.getByTestId('changes.send').click();
  await expect(admin.getByTestId('changes.done')).toContainText('Alles ist entschieden.');
  await expect(week.getByTestId('form.field.waiting')).toHaveCount(0);
});

test('half-days cannot begin with a school year that is still in preparation @UJ-17.E164', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await signIn(page, server, mail, SANDRA_EMAIL);
  await page.goto('/');
  await page.getByTestId('week.form').click();
  const week = field(page, 'schedules.week');
  await week.getByTestId('form.field.edit').click();
  await week.getByRole('checkbox', { name: 'Mittwoch, Nachmittag' }).check();
  await week.getByTestId('form.field.keep').click();
  await expect(week.getByTestId('form.field.answer')).toBeVisible();
  await page.getByTestId('form.confirm.send').click();
  await expect(week.getByTestId('form.field.waiting')).toBeVisible();

  const admin = await newPage();
  await useSession(admin, 'karin');
  await createYear(admin, server);

  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto(`/family-form/changes/${await idOf(office, server, MAEL.name)}`);
  const c = change(office, 'Belegung');
  await c.getByTestId('changes.take').click();
  await expect(c.getByTestId('changes.day')).toHaveValue('');
  await expect(c).toContainText(
    'Das nächste Schuljahr ist noch in Vorbereitung. Soll es erst dann gelten, lass die Änderung bis zur Freigabe stehen.',
  );
  await shot('UJ-17.E164', 'FormReview', office);
  await c.getByTestId('changes.day').fill('16.08.2027');
  await c.getByTestId('changes.send').click();
  await expect(office.getByTestId('changes.problem')).toContainText('noch keiner Klasse zugeteilt');
  await expect(week.getByTestId('form.field.waiting')).toBeVisible();
  // Once the year is released its first day is proposed.
  await server.releaseYear();
  await office.reload();
  await c.getByTestId('changes.take').click();
  await expect(c.getByTestId('changes.day')).toHaveValue('16.08.2027');
});
