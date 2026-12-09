import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { idOf, offerAll, option, planFor } from '../../fixtures/behalf';
import { noticeTexts } from '../../fixtures/decide';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { showEpoch2, weekCell } from '../../fixtures/week';

// UJ-16.S5: the coach enrols a child without a login on its behalf (slice 2C.10, feature epochs, boards
// CoachPlans, Planner and MyWeek). Leo Keller (no login, coach Lukas Meier) has a confirmed plan of four
// modules (16 WS); his mother Mirjam has his week open. The day is the journey's, 2026-10-06.

const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;

test.describe('UJ-16 the coach enrols a child without a login', () => {
  test('Werken on Thu W4: the confirmed plan stays confirmed, marked by Lukas Meier, the mother sees it live and is told, one audit row @UJ-16.S5', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let leoId: string;
    let werken: string;
    let four: string[];
    try {
      const made = await offerAll(admin, [
        { title: 'Zeichnen', teacher: 'Petra Lang', weekday: 1, window: 1 },
        { title: 'Kochen', teacher: 'Petra Lang', weekday: 2, window: 1 },
        { title: 'Schulgarten', teacher: 'Petra Lang', weekday: 3, window: 1 },
        { title: 'Fotografie', teacher: 'Petra Lang', weekday: 5, window: 1 },
        { title: 'Werken', teacher: 'Lukas Meier', weekday: 4, window: 4, tenths: 10, grade: [1, 6] },
      ]);
      werken = made['Werken']!;
      four = ['Zeichnen', 'Kochen', 'Schulgarten', 'Fotografie'].map((t) => made[t]!);
      leoId = await idOf(admin, 'Leo Keller');
    } finally {
      admin.close();
    }
    const [lukas, mirjam] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(lukas, 'lukas'), signInByLink(mirjam, server, mail, seed.people.mirjam.email)]);

    // Precondition: Leo's plan of four modules is submitted and confirmed by his coach.
    const own = await rawRpc(lukas.request, server.url);
    try {
      for (const offeringId of four) {
        await firstValueFrom(
          own.transport.request(plans, plans.methods.enrol, {
            idempotencyKey: crypto.randomUUID(),
            studentId: leoId,
            offeringId,
            replaceEnrolmentId: '',
            studentNote: '',
            alternativeOfferingId: '',
            trial: false,
          }),
        );
      }
      await firstValueFrom(
        own.transport.request(plans, plans.methods.submitPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: leoId,
          epochId: '',
        }),
      );
      await firstValueFrom(
        own.transport.request(coach, coach.methods.confirmPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: leoId,
          epochId: '',
          overrideReason: '',
          note: '',
        }),
      );
    } finally {
      own.close();
    }
    await mirjam.goto('/');
    await expect(mirjam.getByTestId('week.title')).toHaveText('Woche von Leo');
    await showEpoch2(mirjam);
    await expect(mirjam.getByTestId('week.state')).toHaveText('Bestätigt von Lukas Meier');
    await expect(weekCell(mirjam, 4, 4).getByTestId('week.cell.free')).toHaveText('Frei');

    // The coach opens Leo's plan and enrols him in Werken.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Leo Keller' }).click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await shot('UJ-16.S5', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.enrol').click();
    await expect(lukas.getByTestId('plan.behalf')).toContainText('Plan von Leo Keller, bearbeitet durch Lukas Meier');
    const pick = option(lukas, 4, 4, 'Werken');
    await pick.click();
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(pick.getByTestId('plan.option.chip')).toHaveCount(0);
    await expect(pick.getByTestId('plan.option.entered')).toHaveText('eingetragen von Lukas Meier');
    await expect(lukas.getByTestId('plan.state')).toHaveText('Bestätigt');
    await shot('UJ-16.S5', 'Planner', lukas);
    const plan = await planFor(lukas, server, leoId);
    expect(plan.state).toBe(3);
    expect(plan.enrolments.find((e) => e.offeringId === werken)).toMatchObject({
      status: 3,
      enteredByName: 'Lukas Meier',
    });

    // His mother sees it live in Leo's week, the plan stays confirmed, and she has the notice.
    await expect(weekCell(mirjam, 4, 4).getByTestId('week.cell.title')).toHaveText('Werken');
    await expect(weekCell(mirjam, 4, 4).getByTestId('week.cell.state')).toHaveCount(0);
    await expect(mirjam.getByTestId('week.state')).toHaveText('Bestätigt von Lukas Meier');
    await shot('UJ-16.S5', 'MyWeek', mirjam);
    expect(await noticeTexts(mirjam)).toContain('Lukas Meier hat Leo in «Werken» eingeschrieben.');

    // One audit row for the enrolment on his behalf.
    await office.goto('/audit');
    const row = office
      .getByTestId('audit.row')
      .filter({ has: office.getByTestId('audit.action.chip').getByText('Einschreibung im Namen') })
      .filter({ hasText: 'Werken' });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.actor')).toHaveText('Lukas Meier');
  });
});
