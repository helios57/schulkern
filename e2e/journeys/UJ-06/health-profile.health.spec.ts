import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { HealthServiceDefinition } from '../../../frontend/src/gen/schulkern/health/v1/health';
import { expect, test } from '../../fixtures';
import {
  HEALTH,
  PEANUTS,
  accessRows,
  codeOf,
  fillLeo,
  filterChild,
  openHealth,
  studentId,
  withRpc,
} from '../../fixtures/health';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-06.S20, S21, E20, E21: the health data of a child with the consent of the family, the emergency card and the access log (slice 6A.1, feature
// health, boards HealthProfile, EmergencyCard, HealthAccessLog, PersonDetail). S1 and E5, where the kitchen reads too, stand in
// health-profile.all.spec.ts. Mirjam Keller, Marc Bühler and Thomas Frei sign in for real; the others use the sessions of the setup project.

const health = HealthServiceDefinition;
const { mirjam, marc, thomas } = seed.people;

test.describe('UJ-06 health data', () => {
  test('Ruth moves up and is removed: the open card follows live, a parent stays, no consent is needed @UJ-06.S20', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    await openHealth(page, 'Leo');
    await expect(page.getByTestId('health.consent.state')).toHaveText('Nicht erteilt');
    await expect(page.getByTestId('health.contact')).toHaveCount(1);
    await expect(page.getByTestId('health.contact.remove')).toHaveCount(0);
    await page.getByTestId('health.contacts.add').click();
    await page.getByTestId('health.contacts.form.name').fill(HEALTH.ruthName);
    await page.getByTestId('health.contacts.form.role').selectOption({ label: 'Grosseltern' });
    await page.getByTestId('health.contacts.form.phone').fill('abends');
    await page.getByTestId('health.contacts.form.save').click();
    await expect(page.getByTestId('health.contacts.form')).toContainText('Bitte eine gültige Telefonnummer eingeben');
    await page.getByTestId('health.contacts.form.phone').fill(HEALTH.ruthPhone);
    await page.getByTestId('health.contacts.form.save').click();
    await expect(page.getByTestId('health.contact.name')).toHaveText(['Mirjam Keller', 'Ruth Keller']);

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/health/cards');
    await teacher.getByTestId('cards.row').filter({ hasText: 'Leo Keller' }).click();
    await expect(teacher.getByTestId('card.contact.name')).toHaveText(['Mirjam Keller', 'Ruth Keller']);
    await expect(teacher.getByTestId('card.nothing')).toHaveText('Es sind keine Gesundheitsangaben da.');

    await page.getByRole('button', { name: 'Ruth Keller nach oben' }).click();
    await expect(teacher.getByTestId('card.contact.name')).toHaveText(['Ruth Keller', 'Mirjam Keller']);
    await expect(page.getByTestId('health.contact.name')).toHaveText(['Ruth Keller', 'Mirjam Keller']);
    await shot('UJ-06.S20', 'EmergencyCard', teacher);
    // A parent with custody is always on the list: only Ruth can go.
    await expect(page.getByTestId('health.contact.remove')).toHaveCount(1);
    await shot('UJ-06.S20', 'HealthProfile');
    await page.getByRole('button', { name: 'Ruth Keller entfernen' }).click();
    await expect(teacher.getByTestId('card.contact.name')).toHaveText(['Mirjam Keller']);
    await expect(page.getByTestId('health.contact.remove')).toHaveCount(0);
  });

  test('what Mirjam typed and did not save is asked for before she leaves @UJ-06.E64', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    const office = await newPage();
    await useSession(office, 'karin');
    await fillLeo(page, server, await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller')));
    await openHealth(page, 'Leo');
    await page.getByTestId('health.data.edit').click();
    await page.getByTestId('health.child').filter({ hasText: 'Norah' }).click();
    await expect(page.getByTestId('health.child.line')).toContainText('Norah'); // nothing typed, nothing asked
    await page.getByTestId('health.child').filter({ hasText: 'Leo' }).click();
    await page.getByTestId('health.data.edit').click();
    await page.getByTestId('health.form.note').fill('Neue Notiz');
    await page.getByTestId('health.child').filter({ hasText: 'Norah' }).click();
    const ask = page.getByTestId('health.leave');
    await expect(ask).toContainText('Du hast etwas eingetippt, das noch nicht gespeichert ist.');
    await shot('UJ-06.E64', 'HealthProfile');
    await page.getByTestId('health.leave.stay').click();
    await expect(page.getByTestId('health.form.note')).toHaveValue('Neue Notiz');
    // Life-threatening, and not which allergy: the form asks, and nothing is saved.
    await page.getByTestId('health.form.add').click();
    await expect(page.getByTestId('health.form.life')).toHaveCount(2);
    await page.getByTestId('health.form.life').last().check();
    await page.getByTestId('health.form.save').click();
    await expect(page.getByTestId('health.form.which')).toContainText(
      'Wähl aus, welche Allergie lebensbedrohlich ist.',
    );
    await expect(page.getByTestId('health.saved')).toHaveText('');
    await page.getByTestId('health.back').click();
    await page.getByTestId('health.leave.drop').click();
    await expect(page.getByTestId('shell.start.title')).toBeVisible();

    // A contact too, and what was dropped is not there any more.
    await openHealth(page, 'Leo');
    await expect(page.getByTestId('health.data.note')).toContainText(HEALTH.note);
    await page.getByTestId('health.contacts.add').click();
    await page.getByTestId('health.contacts.form.name').fill(HEALTH.ruthName);
    await page.getByTestId('shell.nav.start').click();
    // She is far down the page: the question comes into view.
    await expect(ask).toBeInViewport();
    await expect(page.getByTestId('health.leave.stay')).toBeFocused();
    await page.getByTestId('health.leave.stay').click();
    await expect(page.getByTestId('health.contacts.form.name')).toHaveValue(HEALTH.ruthName);
  });

  test('from Leo’s page Lukas opens the card and reads the note, an access of its own @UJ-06.S21', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const leo = await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await fillLeo(page, server, leo);

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto(`/student/${leo}`);
    await expect(teacher.getByTestId('summary.tag')).toHaveText(PEANUTS);
    await expect(teacher.getByTestId('summary.case')).toHaveCount(0);
    await shot('UJ-06.S21', 'PersonDetail', teacher);
    await teacher.getByTestId('summary.card').click();
    await expect(teacher.getByTestId('card.hint.text')).toHaveText(HEALTH.hint);
    await expect(teacher.getByTestId('card.logged.note')).toHaveCount(0);
    await teacher.getByTestId('card.note.read').click();
    await expect(teacher.getByTestId('card.note.text')).toHaveText(`«${HEALTH.note}»`);
    await expect(teacher.getByTestId('card.logged.note')).toContainText('Notiz gelesen');
    await shot('UJ-06.S21', 'EmergencyCard', teacher);

    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/health/access');
    await dpo.getByTestId('access.action').selectOption({ label: 'Gelesen' });
    await expect(dpo.getByTestId('access.row')).toHaveCount(3);
    await filterChild(dpo, 'Leo Keller');
    expect(await accessRows(dpo)).toEqual([
      'Lukas Meier | Gelesen | Leo Keller | Notiz | Notiz der Eltern',
      'Lukas Meier | Gelesen | Leo Keller | Notfallkarte, Notfallhinweis | Notfallkarte',
    ]);
    await shot('UJ-06.S21', 'HealthAccessLog', dpo);
  });

  test('finance and the secretary are refused, and the log says so @UJ-06.E20', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const leo = await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await fillLeo(page, server, leo);
    const finance = await newPage();
    await signIn(finance, server, mail, thomas.email);
    const secretary = await newPage();
    await useSession(secretary, 'andrea');
    for (const who of [finance, secretary]) {
      const code = await withRpc(who, server, (rpc) =>
        codeOf(firstValueFrom(rpc.transport.request(health, health.methods.getHealthProfile, { studentId: leo }))),
      );
      expect(code).toBe(GrpcStatus.PERMISSION_DENIED);
    }

    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/health/access');
    await expect(dpo.getByTestId('access.row')).toHaveCount(4);
    await dpo.getByTestId('access.action').selectOption({ label: 'Abgelehnt' });
    await expect(dpo.getByTestId('access.row')).toHaveCount(2);
    expect(await accessRows(dpo)).toEqual([
      'Andrea Brunner | Abgelehnt | Leo Keller | Gesundheitsprofil | kein Recht',
      'Thomas Frei | Abgelehnt | Leo Keller | Gesundheitsprofil | kein Recht',
    ]);
    await expect(dpo.getByTestId('access.row.role')).toHaveText(['Sekretariat', 'Finanzen']);
    await shot('UJ-06.E20', 'HealthAccessLog', dpo);
    await dpo.getByTestId('access.child').fill('Lia');
    await dpo.getByTestId('access.child').press('Enter');
    await expect(dpo.getByTestId('access.empty')).toHaveText('Kein Zugriff passt zu diesen Filtern.');
  });

  test('Ben is neither in Lukas’ class nor his coachee: not found, and refused through the raw call @UJ-06.E21', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const ben = await withRpc(office, server, (rpc) => studentId(rpc, 'Ben Aeschlimann'));
    await useSession(page, 'lukas');
    await page.goto('/health/cards');
    await expect(page.getByTestId('cards.row').first()).toBeVisible();
    await page.getByTestId('cards.search').fill('Aeschlimann');
    await expect(page.getByTestId('cards.noHit')).toHaveText(
      'Kein Kind mit diesem Namen in deiner Klasse oder unter deinen Coachees.',
    );
    await shot('UJ-06.E21', 'EmergencyCard');
    await page.goto(`/health/cards/${ben}`);
    await expect(page.getByTestId('card.denied')).toContainText('Diese Notfallkarte darfst du nicht öffnen.');
    const code = await withRpc(page, server, (rpc) =>
      codeOf(firstValueFrom(rpc.transport.request(health, health.methods.openEmergencyCard, { studentId: ben }))),
    );
    expect(code).toBe(GrpcStatus.PERMISSION_DENIED);
    const dpo = await newPage();
    await signIn(dpo, server, mail, marc.email);
    await dpo.goto('/health/access');
    // The page and the raw call within one minute: one entry, and the second as its number once the minute is over.
    await expect(dpo.getByTestId('access.row')).toHaveCount(1);
    await server.clock.advance('1m');
    await dpo.reload();
    await dpo.getByTestId('access.action').selectOption({ label: 'Abgelehnt' });
    await expect(dpo.getByTestId('access.row')).toHaveCount(2);
    const entry = 'Lukas Meier | Abgelehnt | Ben Aeschlimann | Notfallkarte | kein Recht';
    expect(await accessRows(dpo)).toEqual([`${entry}, nochmals 1 Mal in derselben Minute`, entry]);
  });
});
