import { type Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { option, offerAll, showDay } from '../../fixtures/behalf';
import { NORA, coachWorld, submit } from '../../fixtures/coach';
import type { CoachWorld } from '../../fixtures/coach';
import { card, enrolWithNote, noticeTexts } from '../../fixtures/decide';
import { rawRpc } from '../../fixtures/rpc';
import { createModule, offer } from '../../fixtures/warnings';
import { studentIds } from '../../fixtures/week';

// UJ-15.S14, S30: a change by the student returns a submitted plan to a draft, and a confirmed plan changes only
// through the coach (slices 2C.5 and 2D.6, feature
// epochs, boards Planner and CoachPlans). Nora (UP-03) has submitted her plan of 13 picks (19 WS) to Lukas Meier
// (UP-04); *Schulgarten* (Thu W4) is offered in place of *Theater* (Thu W4–W5). Everyone has a page ("live").

const plans = PlanServiceDefinition;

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

/** Nora picks Schulgarten in Thu W4 in place of Theater. */
async function swap(page: Page): Promise<void> {
  const pick = option(page, 4, 4, 'Schulgarten');
  await pick.click();
  await expect(pick).toHaveAttribute('aria-checked', 'true');
  await expect(option(page, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
}

/** The row of Nora in the coach's list. */
const noraRow = (page: Page) =>
  page
    .getByTestId('coach.row')
    .filter({ has: page.getByTestId('coach.row.name').getByText(NORA.name, { exact: true }) });

test.describe('UJ-15 a change returns the plan to a draft', () => {
  test('Schulgarten instead of Theater: the submitted plan is a draft, Lukas sees it live and is told; resubmitting stamps the new time @UJ-15.S14', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await schulgarten(w, server);
    await w.nora.goto('/plan');
    await w.lukas.goto('/coachees');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Eingereicht');
    await expect(noraRow(w.lukas).getByTestId('coach.row.state')).toHaveText('Eingereicht');
    const first = await w.nora.getByTestId('plan.submitted').innerText();
    expect(first).toContain('09:0');

    // The change is saved at once; the plan is a draft, on Lukas' list live, and he is told.
    await swap(w.nora);
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Entwurf · gespeichert');
    await expect(w.nora.getByTestId('plan.submit')).toBeVisible();
    await shot('UJ-15.S14', 'Planner', w.nora);
    await expect(noraRow(w.lukas).getByTestId('coach.row.state')).toHaveText('Entwurf');
    await shot('UJ-15.S14', 'CoachPlans', w.lukas);
    expect((await noticeTexts(w.lukas))[0]).toBe(
      `Der Plan von ${NORA.name} für Epoche 2 ist wieder ein Entwurf, weil er geändert wurde.`,
    );

    // Five minutes later she submits again: the new time stamp, and Lukas' list follows.
    await server.clock.advance('5m');
    await server.quiesce();
    await w.nora.getByTestId('plan.submit').click();
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Eingereicht');
    await expect(w.nora.getByTestId('plan.submitted')).toContainText('09:05');
    expect(await w.nora.getByTestId('plan.submitted').innerText()).not.toBe(first);
    await w.lukas.goto('/coachees');
    await expect(noraRow(w.lukas).getByTestId('coach.row.state')).toHaveText('Eingereicht');
  });

  test('a confirmed plan changes through the coach: his swap on her behalf, an accepted entry and the office’s entry leave it confirmed @UJ-15.S30', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await schulgarten(w, server);
    const admin = await rawRpc(w.office.request, server.url);
    let nora: string;
    let extra: Record<string, string>;
    try {
      // Werken (Mon W1, grades 1–6) will wait for a decision for Nora; Zeichnen (Mon W5) and Lernzeit (Tue W3) are free of rules.
      extra = await offerAll(admin, [
        { title: 'Werken', teacher: 'Lukas Meier', weekday: 1, window: 1, grade: [1, 6] },
        { title: 'Zeichnen', teacher: 'Petra Lang', weekday: 1, window: 5 },
      ]);
      nora = (await studentIds(admin)).get(NORA.name)!;
    } finally {
      admin.close();
    }

    // Nora enters Werken, which waits for a decision, and submits again; on Thursday 08.10. Lukas confirms.
    await enrolWithNote(w.nora, server, extra['Werken']!, 'Ich möchte gern Holz bearbeiten.');
    await submit(w.nora, server);
    await server.clock.set('2026-10-08T09:00:00+02:00');
    await server.quiesce();
    await w.lukas.goto('/coachees');
    await noraRow(w.lukas).click();
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    const drafts = (await noticeTexts(w.lukas)).filter((t) => t.includes('wieder ein Entwurf')).length;
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Bestätigt');
    await expect(w.nora.getByTestId('plan.confirmedState')).toContainText(
      'Der Coach hat den Plan bestätigt; er ist verbindlich.',
    );
    await shot('UJ-15.S30', 'Planner', w.nora);

    // She asks Lukas: he opens her planner on her behalf and picks Schulgarten instead of Theater.
    await w.lukas.goto('/coachees');
    await noraRow(w.lukas).click();
    await w.lukas.getByTestId('coach.enrol').click();
    await expect(w.lukas.getByTestId('plan.behalf')).toBeVisible();
    await showDay(w.lukas, 4);
    await option(w.lukas, 4, 4, 'Schulgarten').click();
    // The entry replaces Theater in one step: no sheet, no warning, and Theater is no longer chosen.
    await expect(option(w.lukas, 4, 4, 'Schulgarten')).toHaveAttribute('aria-checked', 'true');
    await expect(w.lukas.getByTestId('plan.sheet.warning')).toHaveCount(0);
    await expect(option(w.lukas, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
    await expect(w.lukas.getByTestId('plan.state')).toHaveText('Bestätigt');

    // Nora's planner follows live: Schulgarten, marked as his entry; the plan stays confirmed and she is told.
    await showDay(w.nora, 4);
    const garden = option(w.nora, 4, 4, 'Schulgarten');
    await expect(garden).toHaveAttribute('aria-checked', 'true');
    await expect(garden.getByTestId('plan.option.entered')).toHaveText('eingetragen von Lukas Meier');
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Bestätigt');
    expect(await noticeTexts(w.nora)).toContain('Lukas Meier hat dich in «Schulgarten» eingeschrieben.');

    // He accepts Werken: the plan stays confirmed.
    await w.lukas.goto('/coachees');
    await noraRow(w.lukas).click();
    const waiting = card(w.lukas, NORA.name);
    await expect(waiting).toHaveCount(1);
    await waiting.getByTestId('decide.accept').click();
    await expect(waiting.getByTestId('decide.state')).toHaveText('Angenommen');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await shot('UJ-15.S30', 'CoachPlans', w.lukas);

    // The office (Lernzeit, Tue W3) and her coach (Zeichnen, Mon W5) enrol her on her behalf: the plan stays confirmed.
    for (const [page, offeringId] of [
      [w.office, w.world.offerings['lernzeit']!],
      [w.lukas, extra['Zeichnen']!],
    ] as const) {
      const rpc = await rawRpc(page.request, server.url);
      try {
        await firstValueFrom(
          rpc.transport.request(plans, plans.methods.enrol, {
            idempotencyKey: crypto.randomUUID(),
            studentId: nora,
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
    await server.quiesce();
    const own = await rawRpc(w.nora.request, server.url);
    try {
      const got = await firstValueFrom(
        own.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }),
      );
      expect(got.plan!.state).toBe(PlanState.PLAN_STATE_CONFIRMED);
    } finally {
      own.close();
    }
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.state')).toHaveText('Bestätigt');
    await w.lukas.goto('/coachees');
    await expect(noraRow(w.lukas).getByTestId('coach.row.state')).toHaveText('Bestätigt');
    // Nobody was told that the plan is a draft again.
    expect((await noticeTexts(w.lukas)).filter((t) => t.includes('wieder ein Entwurf')).length).toBe(drafts);
  });
});
