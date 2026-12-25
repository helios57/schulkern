import { firstValueFrom } from 'rxjs';
import { CompletionServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { studentId, withRpc } from '../../fixtures/health';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { asAdmin, formOf, levelsOn, openWeekPlans, row } from '../../fixtures/week-tasks';

// UJ-16.S106: the goal a child set herself for the epoch becomes a task of the week plan (wish #518, features epochs and weekplans, project `all`; board
// WeekTaskForm). Leo has no login, so his mother keeps his goal. Today is Monday, 11 January 2027, in Epoch 3.

const GOAL = 'Mein Werkstück fertig bauen';

test('UJ-16 the goal of the coaching becomes a task of the week plan @UJ-16.S106', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const office = await newPage();
  await useSession(office, 'karin');
  const leo = await asAdmin(office, server, async (rpc) => {
    await levelsOn(rpc, ['Primarschule']);
    return studentId(rpc, 'Leo Keller');
  });
  const mother = await newPage();
  await signIn(mother, server, mail, seed.people.mirjam.email);
  await withRpc(mother, server, async ({ transport }) => {
    const rpc = CompletionServiceDefinition;
    const { reflections } = await firstValueFrom(
      transport.request(rpc, rpc.methods.getPlanReflections, { studentId: leo, epochId: '' }),
    );
    const goal = { idempotencyKey: crypto.randomUUID(), studentId: leo, epochId: reflections!.epochId, goal: GOAL };
    await firstValueFrom(transport.request(rpc, rpc.methods.saveMyGoal, goal));
  });
  await useSession(page, 'lukas');
  await page.goto('/');
  await openWeekPlans(page);
  await row(page, 'Leo K.').getByTestId('weekplans.row.new').click();
  await expect(page.getByTestId('planform.goal')).toContainText(`Ziel aus dem Coaching: «${GOAL}»`);
  await shot('UJ-16.S106', 'WeekTaskForm');
  await page.getByTestId('planform.goal.take').click();
  await expect(page.getByTestId('planform.goal')).toHaveCount(0);
  await expect.poll(async () => (await formOf(page))[0]).toBe(`Lesen: ${GOAL}`);
});
