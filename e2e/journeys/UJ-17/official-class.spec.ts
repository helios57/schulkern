import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { localDate } from '../../fixtures/dates';
import { withRpc } from '../../fixtures/health';
import { childId } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S140, S141, E140: the official class of the canton (REQ-CUST-GOV-068, boards PersonDetail, SettingsSchool). It follows from the day of birth, the cut-off
// day and the age (the table: Go test UJ-17.E141).

const LEO = 'Leo Keller'; // born on 15 March 2017: 1H in August 2021, 6H in 2026/27; the school has him in 5H
const { mirjam } = seed.people;

const grade = (page: Page) => page.getByTestId('people.person.grade');

test.describe('UJ-17 the official class of the canton', () => {
  test('stands beside the class of the school for the school admin; of a child of the playgroup the year she enters 1H @UJ-17.S140 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    const [leo, lina] = await withRpc(page, server, async (rpc) => {
      const { classes } = await firstValueFrom(rpc.transport.request(master, master.methods.listClasses, {}));
      const { createStudent } = master.methods;
      const made = await firstValueFrom(
        rpc.transport.request(
          master,
          createStudent,
          createStudent.requestType.fromPartial({
            idempotencyKey: crypto.randomUUID(),
            firstName: 'Lina',
            lastName: 'Muster',
            birthDate: localDate('2023-08-01'),
            locale: 'de-CH',
            grade: 0,
            classId: classes.find((c) => c.name === 'Basisstufe')!.id,
          }),
        ),
      );
      return [await childId(rpc, LEO), made.id];
    });
    await page.goto(`/people/${leo}`);
    await expect(page.getByTestId('people.person.birthDate')).toHaveText('15.03.2017');
    await expect(grade(page)).toHaveText('3. Klasse, 5H (offiziell 6H)');
    // A hint, not a warning, and the class stays what the school decided.
    await expect(page.getByTestId('people.person.class')).toContainText('3./4. Klasse');
    await expect(page.getByTestId('people.person.master').getByRole('alert')).toHaveCount(0);
    await shot('UJ-17.S140', 'PersonDetail');
    await page.goto(`/people/${lina}`);
    await expect(grade(page)).toHaveText('Spielgruppe (offiziell 1H ab August 2028)');
    // The class list does not have it.
    await page.goto('/lists/classes');
    await expect(page.getByTestId('lists.classes.total')).toBeVisible();
    await expect(page.locator('main')).not.toContainText('offiziell');
  });

  test('the cut-off day and the age are settings; the next look at a child follows them @UJ-17.S141 @phone', async ({
    page,
    server,
    newTab,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.goto('/settings');
    const card = page.getByTestId('settings.start');
    await expect(card.getByTestId('settings.start.rule')).toHaveText(
      'Wer am 31.07. 4 Jahre alt ist, kommt im August in die 1H.',
    );
    await card.getByTestId('settings.start.edit').click();
    await card.getByTestId('settings.start.cutoff').fill('29.02.');
    await card.getByTestId('settings.start.save').click();
    await expect(card.getByRole('alert')).toHaveText('Bitte als TT.MM. eingeben, zum Beispiel 31.07.');
    await card.getByTestId('settings.start.cutoff').fill('28.02.');
    await shot('UJ-17.S141', 'SettingsSchool');
    await card.getByTestId('settings.start.save').click();
    await expect(card.getByTestId('settings.start.saved')).toContainText('Gespeichert um');
    await expect(card.getByTestId('settings.start.rule')).toContainText('Wer am 28.02. 4 Jahre alt ist');
    // Leo was born after the new day, so he entered a year later.
    const leo = await withRpc(page, server, (rpc) => childId(rpc, LEO));
    const other = await newTab();
    await other.goto(`/people/${leo}`);
    await expect(grade(other)).toHaveText('3. Klasse, 5H (offiziell 5H)');
    await other.goto('/audit');
    await expect(other.getByTestId('audit.change').first()).toHaveText(
      'Einschulung laut Kanton: 4 Jahre am 31.07. → 4 Jahre am 28.02.',
    );
  });

  test('nobody else gets it: not the secretary, a teacher or the parents @UJ-17.E140', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const leo = await withRpc(page, server, (rpc) => childId(rpc, LEO));
    await page.goto(`/people/${leo}`);
    await expect(grade(page)).toHaveText('3. Klasse, 5H');
    await shot('UJ-17.E140', 'PersonDetail');
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await coach.goto(`/student/${leo}`);
    await expect(coach.getByTestId('people.read.grade')).toHaveText('3. Klasse, 5H');
    // The server does not send it: not even to the coach's or the secretary's own call; a guardian has no such call at all.
    for (const who of [page, coach])
      await withRpc(who, server, async (rpc) => {
        const { person } = await firstValueFrom(rpc.transport.request(master, master.methods.getPerson, { id: leo }));
        expect(person!.grade).toBe(5);
        expect(person!.officialGrade).toBeUndefined();
      });
    const mother = await newPage();
    await signIn(mother, server, mail, mirjam.email);
    await withRpc(mother, server, async (rpc) => {
      const refused = firstValueFrom(rpc.transport.request(master, master.methods.getPerson, { id: leo }));
      await expect(refused).rejects.toMatchObject({ code: 7 });
    });
  });
});
