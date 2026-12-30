import { expect, test } from '../../fixtures';
import { LEO } from '../../fixtures/comm';
import { idOf } from '../../fixtures/family-form';
import { NORAH, download } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import {
  LEVEL,
  PHOTOS,
  SCHOOL,
  VILLAGE,
  answer,
  childCard,
  childRow,
  choose,
  mayConsent,
  noraSignsIn,
  openPermissions,
  schoolAsks,
  takeOver,
  topic,
} from '../../fixtures/permissions';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-17.S194 to S197: what the families allow (slice 9B.20, core; REQ-CUST-GOV-083, -084; boards PermissionSettings, Permissions, Allowed, PersonDetail). Every
// combination of answers, the rights, a child who leaves: Go tests of core/permissions.

const { mirjam, andrea } = seed.people;

test('the school admin says what the families are asked, and on which level @UJ-17.S194 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await mayConsent(page, server, NORAH.name, LEO.name);
  const mother = await newPage();
  await signIn(mother, server, mail, mirjam.email);
  await openPermissions(mother);
  await expect(mother.getByTestId('permissions.child')).toHaveCount(2);
  await answer(mother, server, NORAH.name, SCHOOL, 1);
  await takeOver(page, server);

  await page.goto('/settings');
  await page.getByTestId('settings.permissions').click();
  await page.getByTestId('permissionSettings.add').click();
  await page.getByTestId('permissionSettings.name').fill(VILLAGE.name);
  await page.getByTestId('permissionSettings.description').fill(VILLAGE.text);
  await page.getByTestId('permissionSettings.option').first().fill(VILLAGE.options[0]!);
  await page.getByTestId('permissionSettings.option').nth(1).fill('');
  await page.getByTestId('permissionSettings.save').click();
  await expect(page.getByTestId('permissionSettings.failed')).toContainText(
    'Es braucht mindestens zwei verschiedene Antworten.',
  );
  await page.getByTestId('permissionSettings.option').nth(1).fill(VILLAGE.options[1]!);
  await page.getByTestId('permissionSettings.option.add').click();
  await page.getByTestId('permissionSettings.option').nth(2).fill(VILLAGE.options[2]!);
  const levels = page.getByTestId('permissionSettings.level');
  for (const level of await levels.all())
    if (!(await level.innerText()).includes(LEVEL)) await level.getByTestId('permissionSettings.level.asked').uncheck();
  await shot('UJ-17.S194', 'PermissionSettings');
  await page.getByTestId('permissionSettings.save').click();
  const row = page.getByTestId('permissionSettings.topic').filter({ hasText: VILLAGE.name });
  await expect(row).toContainText(VILLAGE.options.join(' / '));
  await expect(row.getByTestId('permissionSettings.topic.levels')).toHaveText(LEVEL);

  // Live for Nora, not for her brother.
  const [leo, nora] = [LEO.name, NORAH.name].map((name) =>
    mother.getByTestId('permissions.child').filter({ hasText: name }),
  );
  await expect(nora!.getByTestId('permissions.topic').filter({ hasText: VILLAGE.name })).toBeVisible();
  await expect(leo!.getByTestId('permissions.topic').filter({ hasText: VILLAGE.name })).toHaveCount(0);

  await page.getByTestId('permissionSettings.add').click();
  await page.getByTestId('permissionSettings.name').fill(VILLAGE.name.toLowerCase());
  await page.getByTestId('permissionSettings.option').first().fill('Nein');
  await page.getByTestId('permissionSettings.option').nth(1).fill('Ja');
  await page.getByTestId('permissionSettings.save').click();
  await expect(page.getByTestId('permissionSettings.failed')).toContainText('Diesen Namen gibt es schon.');
  await expect(page.getByTestId('permissionSettings.name')).toHaveValue(VILLAGE.name.toLowerCase());
  await page.getByTestId('permissionSettings.cancel').click();

  const photos = page
    .getByTestId('permissionSettings.topic')
    .filter({ has: page.getByTestId('permissionSettings.topic.name').getByText(SCHOOL, { exact: true }) });
  await photos.getByTestId('permissionSettings.edit').click();
  // What she allowed is open again once Nora is asked too: the school admin reads it before, the mother afterwards.
  await expect(topic(mother, PHOTOS, nora!).getByTestId('permissions.topic.holds')).toHaveText('Erlaubt');
  await expect(page.getByTestId('permissionSettings.level.opens')).toHaveCount(0);
  await levels.filter({ hasText: LEVEL }).getByTestId('permissionSettings.level.child').check();
  await expect(page.getByTestId('permissionSettings.level.opens')).toContainText(
    'Dadurch ist eine Einwilligung wieder',
  );
  await page.getByTestId('permissionSettings.save').click();
  await expect(photos.getByTestId('permissionSettings.topic.levels')).toContainText(`${LEVEL} (auch das Kind)`);
  await expect(topic(mother, PHOTOS, nora!).getByTestId('permissions.topic.holds')).toHaveText(
    'Noch nicht beantwortet',
  );
  expect((await noticeList(mother))[0]).toContain(`neu auch ${NORAH.name} selbst`);
  await shot('UJ-17.S194', 'PermissionSettings');

  // Nora says no. When the children answer no more, her no would fall away: the page says so and asks first.
  const child = await newPage();
  await noraSignsIn(page, child, server, mail);
  await answer(child, server, NORAH.name, SCHOOL, 0);
  await takeOver(page, server);
  await page.reload();
  await photos.getByTestId('permissionSettings.edit').click();
  await levels.filter({ hasText: LEVEL }).getByTestId('permissionSettings.level.child').uncheck();
  await expect(page.getByTestId('permissionSettings.level.falls')).toContainText('das Nein eines Kindes nicht mehr');
  await page.getByTestId('permissionSettings.save').click();
  await expect(page.getByTestId('permissionSettings.failed')).toContainText('Bitte bestätige');
  await shot('UJ-17.S194', 'PermissionSettings');
  await page.getByTestId('permissionSettings.dropNo').check();
  await page.getByTestId('permissionSettings.save').click();
  await expect(photos.getByTestId('permissionSettings.topic.levels')).not.toContainText('auch das Kind');
});

test('a mother and her daughter answer, and the office takes it over @UJ-17.S195 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await mayConsent(admin, server, NORAH.name);
  await schoolAsks(admin, server);
  const nora = await newPage();
  await noraSignsIn(admin, nora, server, mail);
  await signIn(page, server, mail, mirjam.email);
  // The form of the family leads there too.
  await page.goto(`/family-form/${await idOf(admin, server, NORAH.name)}`);
  await page.getByTestId('form.permissions').click();
  await expect(page).toHaveURL('/permissions');
  const photos = topic(page, PHOTOS, childCard(page, NORAH.name));
  await expect(photos.getByTestId('permissions.topic.holds')).toHaveText('Noch nicht beantwortet');
  await choose(photos, 'Erlaubt');
  await expect(photos.getByTestId('permissions.saved')).toHaveText(
    'Gespeichert. Gilt, sobald das Sekretariat es übernommen hat.',
  );
  await expect(photos.getByTestId('permissions.answer.waits')).toBeVisible();
  await openPermissions(nora);
  await expect(nora.getByTestId('permissions.lead')).toContainText('was für dich gilt');
  await expect(page.getByTestId('permissions.lead')).toContainText('was für dein Kind gilt');
  // She is not asked about the village.
  await expect(topic(nora, VILLAGE.name)).toHaveCount(0);
  await choose(topic(nora, PHOTOS), 'Nicht erlaubt');
  await expect(topic(nora, PHOTOS).getByTestId('permissions.saved')).toContainText('Gilt, sobald das Sekretariat');

  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto('/lists/allowed');
  await expect(office.getByTestId('allowed.request')).toHaveCount(2);
  await shot('UJ-17.S195', 'Allowed', office);
  await office.getByTestId('allowed.takeAll').click();
  await expect(office.getByTestId('allowed.note')).toHaveText('2 Antworten übernommen.');
  await expect(office.getByTestId('allowed.request')).toHaveCount(0);

  // The mother reads both, the daughter her own.
  await expect(photos.getByTestId('permissions.topic.holds')).toHaveText('Nicht erlaubt');
  await expect(photos.getByTestId('permissions.answer')).toContainText([
    'Du: Erlaubt',
    `${NORAH.firstName}: Nicht erlaubt`,
  ]);
  await expect(topic(nora, PHOTOS).getByTestId('permissions.answer.waits')).toHaveCount(0);
  await expect(topic(nora, PHOTOS).getByTestId('permissions.answer')).toHaveCount(1);
  await expect(topic(nora, PHOTOS).getByTestId('permissions.topic.holds')).toHaveCount(0);
  await expect(nora.locator('main')).not.toContainText('Mirjam');
  await shot('UJ-17.S195', 'Permissions', nora);

  await choose(topic(nora, PHOTOS), 'Erlaubt');
  await office.getByTestId('allowed.request.take').click();
  await expect(photos.getByTestId('permissions.topic.holds')).toHaveText('Erlaubt');

  // The mother withdraws: until the office has it, it holds on, and everybody reads that a withdrawal is reported.
  await choose(photos, 'Nicht erlaubt');
  await expect(photos.getByTestId('permissions.topic.withdrawn')).toHaveText('Widerruf gemeldet');
  await expect(photos.getByTestId('permissions.topic.holds')).toHaveText('Erlaubt');
  await shot('UJ-17.S195', 'Permissions');
  await expect(childRow(office, NORAH.name).getByTestId('allowed.child.withdrawn')).toBeVisible();
  const coach = await newPage();
  await useSession(coach, 'lukas');
  await coach.goto('/lists/allowed');
  await expect(childRow(coach, NORAH.name).getByTestId('allowed.child.withdrawn')).toBeVisible();
  await expect(coach.getByTestId('allowed.requests')).toHaveCount(0);
  await office.getByTestId('allowed.request.take').click();
  await expect(photos.getByTestId('permissions.topic.holds')).toHaveText('Nicht erlaubt');
  await expect(childRow(coach, NORAH.name).getByTestId('allowed.child.answer').first()).toHaveText('Nicht erlaubt');
  await server.quiesce();
  for (const who of [admin, coach]) {
    const [notice] = await noticeList(who);
    expect(notice).toContain('Bitte nehmt schon veröffentlichte Fotos und Videos mit dem Kind weg.');
    expect(notice).not.toContain('Mirjam');
  }
  expect((await noticeList(page))[0]).toContain('gilt jetzt: nicht erlaubt');
});

test('the team reads what is allowed, and prints it @UJ-17.S196 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const office = await newPage();
  await useSession(office, 'karin');
  await mayConsent(office, server, NORAH.name);
  await schoolAsks(office, server);
  const mother = await newPage();
  await signIn(mother, server, mail, mirjam.email);
  await answer(mother, server, NORAH.name, SCHOOL, 0);
  await takeOver(office, server);

  await useSession(page, 'lukas');
  await page.goto('/lists/phones');
  await page.getByTestId('people.tab.allowed').click();
  const nora = childRow(page, NORAH.name);
  await expect(nora.getByTestId('allowed.child.answer').first()).toHaveText('Nicht erlaubt');
  await expect(page.locator('main')).not.toContainText('Mirjam');
  await expect(page.getByTestId('allowed.requests')).toHaveCount(0);
  await page.getByTestId('lists.filter.level').selectOption({ label: LEVEL });
  await page.getByTestId('allowed.topic').selectOption({ label: VILLAGE.name });
  await page.getByTestId('allowed.answer').selectOption({ label: 'Noch nicht beantwortet' });
  const older = seed.roster.students.filter((s) => s.grade >= 9);
  await expect(page.getByTestId('allowed.child')).toHaveCount(older.length);
  await expect(nora.getByTestId('allowed.child.answer')).toHaveText('Noch nicht beantwortet');
  await page.getByTestId('allowed.answer').selectOption({ label: 'Erlaubt' });
  await expect(page.getByTestId('allowed.noneHere')).toBeVisible();
  await page.getByTestId('allowed.answer').selectOption({ label: 'Noch nicht beantwortet' });
  await page.getByTestId('search').fill(NORAH.name.toLowerCase());
  await expect(page.getByTestId('allowed.child')).toHaveCount(1);
  await shot('UJ-17.S196', 'Allowed');
  const file = await download(page, 'allowed.pdf');
  expect(file.name).toMatch(/\.pdf$/);
  expect(file.data.subarray(0, 5).toString()).toBe('%PDF-');
});

test('the office enters a paper, and a withdrawal that holds at once @UJ-17.S197 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await mayConsent(admin, server, NORAH.name);
  await schoolAsks(admin, server);
  const mother = await newPage();
  await signIn(mother, server, mail, mirjam.email);
  await openPermissions(mother);

  await useSession(page, 'andrea');
  await page.goto('/lists/allowed');
  const id = await idOf(page, server, NORAH.name);
  await page.goto(`/people/${id}`);
  await expect(page.getByTestId('childPermissions.answer').last()).toContainText('Noch nicht beantwortet');
  await page.getByTestId('childPermissions.enter').click();
  await page.getByTestId('permissions.paper.who').selectOption({ label: mirjam.name });
  await choose(topic(page, VILLAGE.name), 'Erlaubt');
  await expect(page.getByTestId('permissions.paper')).toContainText('Schreibe, wo das Blatt liegt.');
  await page.getByTestId('permissions.paper.note').fill('Ordner Einwilligungen');
  await topic(page, VILLAGE.name).getByTestId('permissions.save').click();
  await expect(topic(page, VILLAGE.name).getByTestId('permissions.topic.holds')).toHaveText('Erlaubt');
  await shot('UJ-17.S197', 'Permissions');
  const hers = topic(mother, VILLAGE.name, childCard(mother, NORAH.name));
  await expect(hers.getByTestId('permissions.topic.holds')).toHaveText('Erlaubt');
  await expect(hers.getByTestId('permissions.answer')).toContainText(`eingetragen von ${andrea.name}`);

  await admin.goto('/settings/permissions');
  await admin.getByTestId('permissionSettings.atOnce').check();
  await expect(admin.getByTestId('permissionSettings.rule.saved')).toBeVisible();
  await choose(hers, 'Nicht erlaubt');
  await expect(hers.getByTestId('permissions.saved')).toHaveText('Gespeichert.');
  await expect(hers.getByTestId('permissions.topic.holds')).toHaveText('Nicht erlaubt');
  await page.goto(`/people/${id}`);
  await expect(page.getByTestId('childPermissions.answer').last()).toHaveText('Nicht erlaubt');
  await shot('UJ-17.S197', 'PersonDetail');
  await page.goto('/lists/allowed');
  await expect(childRow(page, NORAH.name)).toBeVisible();
  await expect(page.getByTestId('allowed.request')).toHaveCount(0);
});
