import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';

// UJ-06.S61: the school sets from which grade a student decides about her health data herself (slice 6A.1, feature health, boards SettingsSchool,
// HealthProfile). Nora (OS 8) accepts her invitation and Mirjam signs in for real; Karin uses the session of the setup project.

const { mirjam } = seed.people;
const PARENTS =
  'Über die Gesundheitsangaben von Norah Keller entscheiden jetzt nur noch die Eltern. Norah kann sie weiterhin lesen';

test('Karin sets the grade to OS 9: Nora reads her details and changes nothing any more, Mirjam still does @UJ-06.S61 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  const student = await newPage();
  await noraAccepts(page, student, server, mail);
  await student.goto('/');
  await expect(student.getByTestId('shell.start.health')).toBeVisible();
  await shot('UJ-06.S61', 'Home', student);
  await student.getByTestId('shell.start.health').click();
  await expect(student.getByTestId('health.consent.state')).toHaveText('Erteilt');
  await expect(student.getByTestId('health.data.note')).toContainText(seed.health.noraNote);
  await expect(student.getByTestId('health.data.edit')).toBeVisible();

  await page.goto('/settings');
  const card = page.getByTestId('settings.health');
  await expect(card.getByTestId('settings.health.grade.value')).toHaveText('OS 7');
  await expect(card).toContainText('Die Eltern dürfen es weiterhin auch');
  await card.getByTestId('settings.health.edit').click();
  await card.getByTestId('settings.health.grade').selectOption({ label: 'OS 9' });
  await shot('UJ-06.S61', 'SettingsSchool');
  await card.getByTestId('settings.health.save').click();
  await expect(card.getByTestId('settings.health.grade.value')).toHaveText('OS 9');
  await expect(card.getByTestId('settings.health.saved')).toContainText('08:00');

  // Nora and Mirjam learn who decides now.
  await expect(student.getByTestId('shell.bell.count')).toHaveText('1');
  await student.goto('/notifications');
  await expect(student.getByTestId('notifications.entry.what')).toHaveText(PARENTS);
  await student.getByTestId('notifications.entry.open').click();
  await student.getByTestId('notice.go').click();
  await expect(student.getByTestId('health.consent.decides')).toHaveText(
    'Du kannst die Angaben lesen. Ab OS 9 darfst du die Einwilligung auch selbst geben und zurückziehen; bis dahin tun es deine Eltern.',
  );
  await expect(student.getByTestId('health.data.note')).toContainText(seed.health.noraNote);
  await expect(student.getByTestId('health.data.edit')).toHaveCount(0);
  await expect(student.getByTestId('health.consent.revoke')).toHaveCount(0);
  await shot('UJ-06.S61', 'HealthProfile', student);

  // The neutral email about the notice is out before she asks for a sign-in link.
  await server.quiesce();
  const [note] = await mail.to(mirjam.email);
  expect(note!.subject).toBe('Neue Mitteilung von Spiel-Schule');
  for (const word of ['Norah', 'Gesundheit']) expect(note!.text).not.toContain(word);
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await parent.getByTestId('shell.child').filter({ hasText: 'Norah' }).getByTestId('shell.child.health').click();
  await expect(parent.getByTestId('health.consent.decides')).toContainText(
    'Ab OS 9 darf Norah die Einwilligung auch selbst geben',
  );
  await expect(parent.getByTestId('health.data.edit')).toBeVisible();
  await parent.goto('/notifications');
  await expect(parent.getByTestId('notifications.entry.what').first()).toHaveText(PARENTS);

  // One row of the trail, in words.
  await page.goto('/audit');
  await expect(page.getByTestId('audit.row').first()).toContainText(
    'Kinder entscheiden selbst über ihre Gesundheitsangaben: ab OS 7 → ab OS 9',
  );
});

test('what Nora withdrew herself only Nora gives again: Mirjam asks her, and Nora is told of what Mirjam does @UJ-06.E61', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const office = await newPage();
  await useSession(office, 'karin');
  const student = await newPage();
  await noraAccepts(office, student, server, mail);
  await signIn(page, server, mail, mirjam.email);
  await student.goto('/');
  await student.getByTestId('shell.start.health').click();
  await student.getByTestId('health.consent.revoke').click();
  await student.getByTestId('health.revoke.confirm').click();
  await expect(student.getByTestId('health.consent.state')).toHaveText('Zurückgezogen');

  await expect(page.getByTestId('shell.child.health')).toHaveCount(2);
  await shot('UJ-06.E61', 'Home');
  await page.getByTestId('shell.child').filter({ hasText: 'Norah' }).getByTestId('shell.child.health').click();
  await expect(page.getByTestId('health.consent.decides')).toHaveText(
    'Norah hat die Einwilligung selbst zurückgezogen. Nur Norah kann sie wieder geben.',
  );
  await expect(page.getByTestId('health.consent.give')).toHaveCount(0);
  await page.getByTestId('health.consent.ask').click();
  await expect(page.getByTestId('health.consent.asked')).toHaveText('Norah hat eine Mitteilung bekommen.');
  await shot('UJ-06.E61', 'HealthProfile');

  // Nora reads it, gives the consent again, and Mirjam's page follows.
  await expect(student.getByTestId('shell.bell.count')).toHaveText('1');
  await student.goto('/notifications');
  await expect(student.getByTestId('notifications.entry.what')).toHaveText(
    'Bitte gib die Einwilligung für deine Gesundheitsangaben wieder',
  );
  await student.getByTestId('notifications.entry.open').click();
  await student.getByTestId('notice.go').click();
  await student.getByTestId('health.consent.give').click();
  await expect(student.getByTestId('health.consent.state')).toHaveText('Erteilt');
  await expect(page.getByTestId('health.consent.state')).toHaveText('Erteilt');

  // Mirjam withdraws it; Nora is told and gives it again herself.
  await page.getByTestId('health.consent.revoke').click();
  await page.getByTestId('health.revoke.confirm').click();
  await expect(page.getByTestId('health.consent.state')).toHaveText('Zurückgezogen');
  await expect(page.getByTestId('health.consent.give')).toBeVisible();
  await student.goto('/notifications');
  await expect(student.getByTestId('notifications.entry.what').first()).toHaveText(
    'Die Einwilligung für deine Gesundheitsangaben ist zurückgezogen',
  );
  await shot('UJ-06.E61', 'Notifications', student);
});
