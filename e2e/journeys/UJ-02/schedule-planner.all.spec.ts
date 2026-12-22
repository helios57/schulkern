import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { idOf, option, showDay } from '../../fixtures/behalf';
import { HALF, fillChange, flip } from '../../fixtures/half-days';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, offer } from '../../fixtures/warnings';

// UJ-02.E19, S38, E37: the half-days and the epoch plan together (slice 5B.3; both features on, project `all`; boards CoachPlans,
// Planner, MyWeek, Schedule, SettingsSchool; REQ-CUST-ACAD-005, -008, REQ-CUST-GOV-040). Leo Keller attends Monday to Thursday morning,
// Tuesday and Thursday afternoon. The day is the journey's, 2026-10-06; the window of Epoch 2 (from 26.10.) is open.

const plans = PlanServiceDefinition;

/** An offering of Epoch 2 on a weekday from one window to another; returns its ID. */
async function offered(admin: RawRpc, title: string, weekday: number, first: number, last: number): Promise<string> {
  const module = await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 20);
  return offer(admin, module, 'Petra Lang', {
    epochId: (await epochOf(admin, 2)).id,
    weekday,
    firstWindow: first,
    lastWindow: last,
    maxParticipants: 0,
  });
}

/** Lukas Meier enrols a coachee of his through the raw client. */
async function enrolled(lukas: Page, server: Server, studentId: string, offeringId: string): Promise<void> {
  const rpc = await rawRpc(lukas.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: false,
      }),
    );
  } finally {
    rpc.close();
  }
}

test.describe('UJ-02 the half-days and the epoch plan', () => {
  test('Lukas enrols Leo on Monday afternoon, when he has no school: saved, the hint in the planner and the plan, confirmed all the same @UJ-02.E19', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    try {
      await offered(admin, 'Sport: Ballspiele', 1, 4, 5);
      await offered(admin, 'Werken', 2, 4, 5);
    } finally {
      admin.close();
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Leo Keller' }).click();
    await lukas.getByTestId('coach.enrol').click();
    await expect(lukas.getByTestId('plan.behalf')).toContainText('Plan von Leo Keller');
    // Tuesday afternoon is one of his half-days: no hint. Monday afternoon is not.
    await showDay(lukas, 2);
    await option(lukas, 2, 4, 'Werken').click();
    await expect(option(lukas, 2, 4, 'Werken')).toHaveAttribute('aria-checked', 'true');
    await expect(lukas.getByTestId('plan.halfDays')).toHaveCount(0);
    await showDay(lukas, 1);
    const ball = option(lukas, 1, 4, 'Sport: Ballspiele');
    await ball.click();
    await expect(ball).toHaveAttribute('aria-checked', 'true');
    await expect(ball.getByTestId('plan.option.chip')).toHaveCount(0);
    const hint = lukas.getByTestId('plan.halfDays');
    await expect(hint.getByTestId('plan.halfDays.title')).toHaveText(
      'Mo Nachmittag liegt ausserhalb der Halbtage von Leo.',
    );
    await expect(hint).toContainText('Sport: Ballspiele (Mo 13:30–15:45)');
    await shot('UJ-02.E19', 'Planner', lukas);
    await lukas.getByTestId('plan.submit').click();
    await expect(lukas.getByTestId('plan.state')).toHaveText('Eingereicht');

    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Leo Keller' }).click();
    const inPlan = lukas.getByTestId('plan.halfDays');
    await expect(inPlan.getByTestId('plan.halfDays.title')).toHaveText(
      'Mo Nachmittag liegt ausserhalb der Halbtage von Leo.',
    );
    await expect(inPlan).toContainText('Bestätigen geht mit diesem Hinweis.');
    await shot('UJ-02.E19', 'CoachPlans', lukas);
    // The plan is below the school's minimum workload, which has its own reason; the half-days ask for none.
    await lukas.getByTestId('coach.reason').fill('Leo ist neu an der Schule.');
    await lukas.getByTestId('coach.confirm').click();
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(inPlan).toBeVisible();
  });

  test('changes start with an epoch: a day in between warns with the next start, that day does not @UJ-02.S38', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.halfDays');
    await expect(card.getByTestId('settings.halfDays.epoch.value')).toHaveText('jeder Tag');
    await card.getByTestId('settings.halfDays.edit').click();
    await card.getByTestId('settings.halfDays.epoch').check();
    await shot('UJ-02.S38', 'SettingsSchool', karin);
    await card.getByTestId('settings.halfDays.save').click();
    await expect(card.getByTestId('settings.halfDays.epoch.value')).toHaveText('mit einer Epoche');

    // With both features on, a guardian's start is the week of her child, with the way to the half-days.
    await signIn(page, server, mail, seed.people.mirjam.email);
    await page.goto('/');
    await page.getByTestId('week.child').filter({ hasText: 'Leo' }).click();
    await shot('UJ-02.S38', 'MyWeek');
    await page.getByTestId('week.halfDays').click();
    await expect(page.getByTestId('schedule.meta')).toContainText('Leo Keller');
    await fillChange(page, { flip: [HALF.friMorning], from: '2026-10-19', reason: 'Ich arbeite neu am Freitag.' });
    await expect(page.getByTestId('schedule.form.warning.text')).toHaveText(
      'Eine Änderung beginnt mit einer Epoche. Die nächste beginnt am 26.10.2026.',
    );
    await expect(page.getByTestId('schedule.form.send')).toHaveText('Trotzdem einreichen');
    await shot('UJ-02.S38', 'Schedule');
    await page.getByTestId('schedule.form.from').fill('2026-10-26');
    await expect(page.getByTestId('schedule.form.warning')).toHaveCount(0);
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
  });

  test('dropping Thursday afternoon names the module that then lies outside, for Mirjam and for Karin @UJ-02.E37', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const [karin, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(karin, 'karin'), useSession(lukas, 'lukas')]);
    const admin = await rawRpc(karin.request, server.url);
    try {
      const werken = await offered(admin, 'Werken', 4, 4, 4);
      await enrolled(lukas, server, await idOf(admin, 'Leo Keller'), werken);
    } finally {
      admin.close();
    }
    // The email about the enrolment is out before Mirjam asks for her sign-in link.
    await server.quiesce();
    await signIn(page, server, mail, seed.people.mirjam.email);
    await page.goto('/');
    await page.getByTestId('week.child').filter({ hasText: 'Leo' }).click();
    await page.getByTestId('week.halfDays').click();
    await fillChange(page, {
      flip: [HALF.friMorning],
      from: '2026-10-26',
      reason: 'Leo hat am Donnerstag Musikschule.',
    });
    const line = page.locator('[data-e2e="schedule.preview.line"][data-kind="modules"]');
    await expect(line).toContainText('Kein Modul liegt ausserhalb der Halbtage.');
    await flip(page, HALF.thuAfternoon);
    await expect(line).toContainText('Werken (Do 13:30–14:30) liegt danach ausserhalb der Halbtage.');
    await shot('UJ-02.E37', 'Schedule');
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.effect')).toHaveText(
      'Werken (Do 13:30–14:30) liegt danach ausserhalb der Halbtage.',
    );
    await shot('UJ-02.E37', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.approve').click();

    // From the approval on, Leo's plan has the hint: nothing of it was cancelled.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Leo Keller' }).click();
    await expect(lukas.getByTestId('plan.halfDays.title')).toHaveText(
      'Do Nachmittag liegt ausserhalb der Halbtage von Leo.',
    );
    await expect(lukas.getByTestId('plan.halfDays')).toContainText('Werken (Do 13:30–14:30)');
  });
});
