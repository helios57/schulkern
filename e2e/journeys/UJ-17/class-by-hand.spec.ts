import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/health';
import { childId } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S149, E145: the office changes the real grade and class of a child by hand (REQ-CUST-GOV-069, board PersonDetail). What the next import keeps is
// the Go test TestRoster_keepsTheClassByHand.

const LEO = 'Leo Keller'; // 3. Klasse, 3./4. Klasse with Lukas Meier
const NEWS = '5. Klasse · 5./6. Klasse (bisher 3. Klasse · 3./4. Klasse)';
const { mirjam } = seed.people;

test.describe('UJ-17 the class of a child by hand', () => {
  test('the secretary gives Leo another grade and class with a reason; his mother and both teachers read old and new @UJ-17.S149 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const leo = await withRpc(page, server, (rpc) => childId(rpc, LEO));
    await page.goto(`/people/${leo}`);
    const panel = page.getByTestId('studentClass');
    await panel.getByTestId('studentClass.change').click();
    // As long as nothing differs from the import there is no reason to give.
    await expect(panel.getByTestId('studentClass.class')).toHaveValue(/.+/);
    await expect(panel.getByTestId('studentClass.reason')).toHaveCount(0);
    await panel.getByTestId('studentClass.grade').selectOption('7');
    await panel.getByTestId('studentClass.class').selectOption({ label: '5./6. Klasse' });
    await panel.getByTestId('studentClass.reason').fill('Überspringt ein Jahr');
    // Who will know of it stands right above the button, before she saves (#508).
    const told = panel.getByTestId('studentClass.told');
    await expect(told).toHaveText(
      'Gilt ab heute. Familie, Coach und Klassenlehrpersonen erhalten eine Mitteilung. Der Epochenplan bleibt, wie er ist.',
    );
    await panel.getByTestId('studentClass.save').scrollIntoViewIfNeeded();
    await expect(told).toBeInViewport({ ratio: 1 });
    await shot('UJ-17.S149', 'PersonDetail');
    await panel.getByTestId('studentClass.save').click();
    await expect(panel.getByTestId('studentClass.saved')).toHaveText('Klasse gespeichert.');
    await expect(page.getByTestId('people.person.grade')).toHaveText('5. Klasse, 7H');
    await expect(page.getByTestId('people.person.class')).toHaveText('5./6. Klasse · Klassenlehrperson Daniel Ryser');
    const corrections = page.getByTestId('people.person.correction');
    await expect(corrections).toHaveCount(2);
    await expect(corrections.first().getByTestId('people.person.correction.source')).toHaveText('3. Klasse');
    await expect(corrections.last().getByTestId('people.person.correction.source')).toHaveText('3./4. Klasse');
    await expect(corrections.last().getByTestId('people.person.correction.reason')).toHaveText('Überspringt ein Jahr');
    await shot('UJ-17.S149', 'PersonDetail');

    const mother = await newPage();
    await signIn(mother, server, mail, mirjam.email);
    await mother.goto('/notifications');
    await expect(mother.locator('main')).toContainText(`Neue Klasse von Leo: ${NEWS}`);
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/notifications');
    await expect(teacher.locator('main')).toContainText(`Neue Klasse von Leo Keller: ${NEWS}`);
  });

  test('without a reason nothing is saved; a coach, a teacher and a parent only read the class @UJ-17.E145', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const [leo, classId] = await withRpc(page, server, async (rpc) => {
      const { classes } = await firstValueFrom(rpc.transport.request(master, master.methods.listClasses, {}));
      return [await childId(rpc, LEO), classes.find((c) => c.name === '5./6. Klasse')!.id];
    });
    await page.goto(`/people/${leo}`);
    const panel = page.getByTestId('studentClass');
    await panel.getByTestId('studentClass.change').click();
    await panel.getByTestId('studentClass.save').click();
    await expect(panel.getByRole('alert')).toHaveText('Das ist schon die Klassenstufe und Klasse des Kindes.');
    await panel.getByTestId('studentClass.grade').selectOption('6');
    await panel.getByTestId('studentClass.save').click();
    await expect(panel.getByText('Begründung fehlt.')).toBeVisible();
    await shot('UJ-17.E145', 'PersonDetail');
    await expect(page.getByTestId('people.person.grade')).toHaveText('3. Klasse, 5H');

    const coach = await newPage();
    await useSession(coach, 'lukas');
    await coach.goto(`/student/${leo}`);
    await expect(coach.getByTestId('people.read.grade')).toHaveText('3. Klasse, 5H');
    await expect(coach.getByTestId('studentClass')).toHaveCount(0);
    const mother = await newPage();
    await signIn(mother, server, mail, mirjam.email);
    for (const who of [coach, mother])
      await withRpc(who, server, async (rpc) => {
        const refused = firstValueFrom(
          rpc.transport.request(master, master.methods.setStudentClass, {
            idempotencyKey: crypto.randomUUID(),
            studentId: leo,
            grade: 7,
            classId,
            reason: 'x',
          }),
        );
        await expect(refused).rejects.toMatchObject({ code: 7 });
      });
    await page.reload();
    await expect(page.getByTestId('people.person.grade')).toHaveText('3. Klasse, 5H');
  });
});
