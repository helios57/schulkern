import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { offerAll, option, showDay } from '../../fixtures/behalf';
import { NORA, coachWorld, coacheeId } from '../../fixtures/coach';
import type { CoachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { openOffering } from '../../fixtures/planner';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, offer } from '../../fixtures/warnings';
import { guardianAccepts } from '../../fixtures/week';

// UJ-15.S37, E26: a plan the coach confirmed is binding (slice 2D.6, feature epochs, boards Planner, Browse,
// OfferingInfo, SelfModule and CoachPlans; owner, 2026-12-10). Nora (UP-03) has submitted her plan of 13 picks (19 WS) to
// Lukas Meier (UP-04); *Schulgarten* (Thu W4) is offered in place of *Theater* (Thu W4–W5). On Thursday
// 2026-10-08 the enrolment window is still open.

const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;
const THURSDAY = '2026-10-08T09:00:00+02:00';
const HINT = 'Dein Plan ist von deinem Coach bestätigt. Für eine Änderung wende dich an deinen Coach.';

/** Offers *Schulgarten* on Thursday in W4; returns the offering. */
async function schulgarten(w: CoachWorld, server: { url: string }): Promise<string> {
  const admin = await rawRpc(w.office.request, server.url);
  try {
    const module = await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
    return await offer(admin, module, 'Petra Lang', {
      epochId: w.world.epoch,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 4,
    });
  } finally {
    admin.close();
  }
}

/** The row of a coachee in the coach's list. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** Confirms a coachee's plan as the person of the page (with a reason, for a plan below the minimum). */
async function confirm(page: Page, server: { url: string }, studentId: string): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const done = await firstValueFrom(
      rpc.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId: '',
        overrideReason: 'Im Coaching besprochen.',
        note: '',
      }),
    );
    expect(done.plan!.state).toBe(PlanState.PLAN_STATE_CONFIRMED);
  } finally {
    rpc.close();
  }
}

/** The status and the reason of a call: OK, or what the server refused it with. */
const outcome = (call: Promise<unknown>) =>
  call.then(
    () => 'OK',
    (error: { code?: number; message?: string }) => `${error.code}:${error.message}`,
  );

/** Enrol and Withdraw through a raw client, for the caller's own plan (studentId '') or a child's. */
function calls(rpc: RawRpc, studentId: string) {
  return {
    enrol: (offeringId: string) =>
      outcome(
        firstValueFrom(
          rpc.transport.request(plans, plans.methods.enrol, {
            idempotencyKey: crypto.randomUUID(),
            studentId,
            offeringId,
            replaceEnrolmentId: '',
            studentNote: '',
            alternativeOfferingId: '',
            trial: false,
          }),
        ),
      ),
    withdraw: (enrolmentId: string) =>
      outcome(
        firstValueFrom(
          rpc.transport.request(plans, plans.methods.withdraw, {
            idempotencyKey: crypto.randomUUID(),
            studentId,
            enrolmentId,
            sendRequest: false,
            requestReason: '',
            overrideReason: '',
          }),
        ),
      ),
    plan: async () =>
      (await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId, epochId: '' }))).plan!,
  };
}

test.describe('UJ-15 a confirmed plan is binding', () => {
  test('Nora sees her confirmed plan read-only in the planner, the search list and the offering page with the hint; once Lukas sends it back she changes it @UJ-15.S37 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const garden = await schulgarten(w, server);
    await server.clock.set(THURSDAY);
    await server.quiesce();

    // Lukas confirms the plan Nora submitted.
    await w.lukas.goto('/coachees');
    await row(w.lukas, NORA.name).click();
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');

    // The planner: the plan in full with the hint; every choice is disabled, no submit, no self module.
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Bestätigt');
    await expect(w.nora.getByTestId('plan.confirmed.hint')).toHaveText(HINT);
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('19');
    await expect(w.nora.getByTestId('plan.submit')).toHaveCount(0);
    await expect(w.nora.getByTestId('plan.self.propose')).toHaveCount(0);
    const choices = w.nora.getByTestId('plan.option');
    expect(await choices.count()).toBeGreaterThan(0);
    for (const choice of await choices.all()) await expect(choice).toHaveAttribute('aria-disabled', 'true');
    for (const free of await w.nora.getByTestId('plan.free').all())
      await expect(free).toHaveAttribute('aria-disabled', 'true');
    // A tap on a choice changes nothing.
    await showDay(w.nora, 4);
    await option(w.nora, 4, 4, 'Schulgarten').click({ force: true });
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'true');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Bestätigt');
    await shot('UJ-15.S37', 'Planner', w.nora);

    // The search list: every offering, her enrolments marked, no action, the hint.
    await w.nora.getByTestId('plan.nav.search').click();
    await expect(w.nora.getByTestId('browse.confirmed.hint')).toHaveText(HINT);
    await expect(w.nora.getByTestId('browse.card').first()).toBeVisible();
    await expect(w.nora.getByTestId('browse.card.act')).toHaveCount(0);
    await expect(w.nora.getByTestId('browse.card.remove')).toHaveCount(0);
    await shot('UJ-15.S37', 'Browse', w.nora);

    // The offering page of Schulgarten: its texts, no Einschreiben, no Schnuppern, the hint.
    await openOffering(w.nora, garden);
    await expect(w.nora.getByTestId('info.confirmed.hint')).toHaveText(HINT);
    await expect(w.nora.getByTestId('info.act')).toHaveCount(0);
    await expect(w.nora.getByTestId('info.trial')).toHaveCount(0);
    await expect(w.nora.getByTestId('info.warnings')).toHaveCount(0);
    await shot('UJ-15.S37', 'OfferingInfo', w.nora);

    // The self-module page by its link: the hint and no form.
    await w.nora.goto('/plan/self-module');
    await expect(w.nora.getByTestId('self.confirmed.hint')).toHaveText(HINT);
    await expect(w.nora.getByTestId('self.form')).toHaveCount(0);
    await shot('UJ-15.S37', 'SelfModule', w.nora);

    // Lukas sends the plan back; it reaches her open planner live.
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.confirmed.hint')).toBeVisible();
    const note = 'Wie besprochen: Schulgarten statt Theater.';
    await w.lukas.goto('/coachees');
    await row(w.lukas, NORA.name).click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await w.lukas.getByTestId('coach.note').fill(note);
    await expect(w.lukas.getByTestId('coach.note')).toHaveValue(note);
    await w.lukas.getByTestId('coach.send').click();
    await expect(w.lukas.getByTestId('coach.status')).toHaveText('Plan zurückgegeben.');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Zurückgegeben');
    await shot('UJ-15.S37', 'CoachPlans', w.lukas);
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Entwurf · gespeichert');
    await expect(w.nora.getByTestId('plan.returned.text')).toHaveText(
      `Lukas Meier hat den Plan zurückgegeben: «${note}»`,
    );
    await expect(w.nora.getByTestId('plan.confirmed.hint')).toHaveCount(0);
    await showDay(w.nora, 4);
    const pick = option(w.nora, 4, 4, 'Schulgarten');
    await expect(pick).not.toHaveAttribute('aria-disabled', 'true');
    await pick.click();
    await expect(pick).toHaveAttribute('aria-checked', 'true');
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
  });

  test('raw Enrol and Withdraw of Nora and of Reto for Mael on their confirmed plans answer FAILED_PRECONDITION plan_confirmed; nothing changes, nobody is told @UJ-15.E26', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const garden = await schulgarten(w, server);
    const admin = await rawRpc(w.office.request, server.url);
    let werken: string;
    try {
      werken = (
        await offerAll(admin, [{ title: 'Werken', teacher: 'Lukas Meier', weekday: 4, window: 4, tenths: 10 }])
      )['Werken']!;
    } finally {
      admin.close();
    }

    // Reto builds Mael's plan (Werken) and submits it.
    const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
    const retoPage = await newPage();
    await guardianAccepts(w.office, retoPage, server, mail, reto);
    const lukasRpc = await rawRpc(w.lukas.request, server.url);
    const mael = await coacheeId(lukasRpc, 'Mael Wyss').finally(() => lukasRpc.close());
    const forMael = await rawRpc(retoPage.request, server.url);
    const own = await rawRpc(w.nora.request, server.url);
    try {
      expect(await calls(forMael, mael).enrol(werken)).toBe('OK');
      await firstValueFrom(
        forMael.transport.request(plans, plans.methods.submitPlan, {
          idempotencyKey: crypto.randomUUID(),
          studentId: mael,
          epochId: '',
        }),
      );

      // Thursday: Lukas confirms both plans.
      await server.clock.set(THURSDAY);
      await server.quiesce();
      await confirm(w.lukas, server, w.studentIds.nora);
      await confirm(w.lukas, server, mael);
      await server.quiesce();
      const told = await noticeTexts(w.lukas);
      const nora = calls(own, '');
      const child = calls(forMael, mael);
      const [noraBefore, maelBefore] = [await nora.plan(), await child.plan()];
      const theater = noraBefore.enrolments.find((e) => e.offeringId === w.world.offerings['theater'])!;
      const maelWerken = maelBefore.enrolments.find((e) => e.offeringId === werken)!;

      // Every change is refused with the reason.
      const refused = `${GrpcStatus.FAILED_PRECONDITION}:plan_confirmed`;
      expect(await nora.enrol(garden)).toBe(refused);
      expect(await nora.withdraw(theater.id)).toBe(refused);
      expect(await child.enrol(garden)).toBe(refused);
      expect(await child.withdraw(maelWerken.id)).toBe(refused);

      // Nothing changed, and nobody was told.
      await server.quiesce();
      for (const [before, after] of [
        [noraBefore, await nora.plan()],
        [maelBefore, await child.plan()],
      ] as const) {
        expect(after.state).toBe(PlanState.PLAN_STATE_CONFIRMED);
        expect(after.enrolments.map((e) => `${e.id}:${e.status}`)).toEqual(
          before.enrolments.map((e) => `${e.id}:${e.status}`),
        );
      }
      await w.nora.goto('/plan');
      await expect(w.nora.getByTestId('plan.state')).toHaveText('Bestätigt');
      await expect(w.nora.getByTestId('plan.confirmed.hint')).toHaveText(HINT);
      await shot('UJ-15.E26', 'Planner', w.nora);
      // Reto sees Mael's plan read-only with the hint for a guardian.
      await retoPage.goto('/plan');
      await expect(retoPage.getByTestId('plan.child')).toHaveText(['Mael']);
      await expect(retoPage.getByTestId('plan.state')).toHaveText('Bestätigt');
      await expect(retoPage.getByTestId('plan.confirmed.hint')).toHaveText(
        'Der Plan von Mael ist vom Coach bestätigt. Für eine Änderung wende dich an den Coach.',
      );
      await expect(retoPage.getByTestId('plan.submit')).toHaveCount(0);
      await shot('UJ-15.E26', 'Planner', retoPage);
      expect(await noticeTexts(w.lukas)).toEqual(told);
    } finally {
      own.close();
      forMael.close();
    }
  });
});
