import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { TimetableServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/timetable';
import { expect, test } from '../../fixtures';
import { PETRA, lukasHasMia } from '../../fixtures/exit';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-11.E50: a link belongs to one of the views of a person with two roles (slice 5C.4, with epochs: each view has its own start page
// and menu). Lukas Meier teaches, and his daughter Mia is in the Basisstufe.

const { lukas } = seed.people;

test.describe('UJ-11 a link and the view it belongs to', () => {
  test('a notice about the own child opens as a father, the coachees as a teacher; the header says it @UJ-11.E50', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await lukasHasMia(office, server);
    await useSession(page, 'lukas');
    const view = page.getByTestId('shell.brand.view');
    await expect(view).toHaveText('Ansicht: Lehrperson');
    await expect(page.getByTestId('week.title')).toBeVisible();
    await expect(page.getByTestId('shell.nav.coachees')).toBeVisible();
    await expect(page.getByTestId('shell.nav.plan')).toHaveCount(0);

    // Mia gets another coach: he hears of it as her father, while he works as a teacher.
    const people = MasterDataServiceDefinition;
    const rpc = await rawRpc(office.request, server.url);
    try {
      const coaching = await firstValueFrom(rpc.transport.request(people, people.methods.getCoaching, { siteId: '' }));
      await firstValueFrom(
        rpc.transport.request(people, people.methods.moveCoachees, {
          idempotencyKey: crypto.randomUUID(),
          studentIds: [
            coaching.coachees.find((c) => c.firstName === 'Mia' && c.lastName === lukas.lastName)!.studentId,
          ],
          coachUserId: coaching.coaches.find((c) => c.name === PETRA.name)!.userId,
          message: '',
          undoable: false,
        }),
      );
    } finally {
      rpc.close();
    }
    await page.goto('/notifications');
    await expect(view).toHaveText('Ansicht: Lehrperson');
    await page
      .getByTestId('notifications.entry.open')
      .filter({ hasText: `Coach von Mia: Miriam Hofer → ${PETRA.name}` })
      .click();
    await expect(page.getByTestId('notice.go')).toHaveText('Zur Woche von Mia');
    await page.getByTestId('notice.go').click();
    await expect(page).toHaveURL(/\/\?student=/);
    await expect(view).toHaveText('Ansicht: Elternteil');
    await expect(page.getByTestId('shell.viewNote')).toHaveText('Ansicht Elternteil');
    await expect(page.getByTestId('week.kid')).toContainText('Mia Meier');
    await expect(page.getByTestId('week.kid.coach')).toHaveText(PETRA.name);
    await expect(page.getByTestId('shell.nav.plan')).toBeVisible();
    await expect(page.getByTestId('shell.nav.coachees')).toHaveCount(0);
    await shot('UJ-11.E50', 'MyWeek');

    // An address from an email: the coachees are the teacher's, the module week is the father's, and the people are nobody's here.
    await page.goto('/coachees');
    await expect(page).toHaveURL('/coachees');
    await expect(view).toHaveText('Ansicht: Lehrperson');
    await shot('UJ-11.E50', 'CoachPlans');
    await page.goto('/plan');
    await expect(page).toHaveURL('/plan');
    await expect(view).toHaveText('Ansicht: Elternteil');
    await page.goto('/people');
    await expect(page).toHaveURL('/');
    await expect(view).toHaveText('Ansicht: Elternteil');

    // The server takes the view of a request: with the participants as a teacher, none without a child as a guardian.
    const his = await rawRpc(page.request, server.url);
    try {
      const table = TimetableServiceDefinition;
      const ask = (role: Role) =>
        firstValueFrom(
          his.transport.request(table, table.methods.getTimetable, {
            epochId: '',
            gridId: '',
            studentId: '',
            view: role,
          }),
        ).then(
          (answer) => answer.participants,
          (error: { code?: number }) => error.code,
        );
      expect(await ask(Role.ROLE_TEACHER)).toBe(true);
      expect(await ask(Role.ROLE_GUARDIAN), 'PERMISSION_DENIED').toBe(7);
    } finally {
      his.close();
    }

    // Mia leaves his account: the empty view ends, and he is on his start page as a teacher.
    const again = await rawRpc(office.request, server.url);
    try {
      const coaching = await firstValueFrom(
        again.transport.request(people, people.methods.getCoaching, { siteId: '' }),
      );
      const studentId = coaching.coachees.find(
        (c) => c.firstName === 'Mia' && c.lastName === lukas.lastName,
      )!.studentId;
      const mia = await firstValueFrom(again.transport.request(people, people.methods.getPerson, { id: studentId }));
      await firstValueFrom(
        again.transport.request(people, people.methods.unlinkGuardian, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          guardianId: mia.person!.guardians[0]!.guardianId,
        }),
      );
    } finally {
      again.close();
    }
    await expect(view).toHaveCount(0);
    await expect(page.getByTestId('shell.nav.coachees')).toBeVisible();
    await expect(page.getByTestId('week.kid')).toHaveCount(0);
  });
});
