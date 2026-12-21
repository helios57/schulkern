import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { enrolAll } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { createModule, epochIdOf, offer } from '../../fixtures/warnings';

// UJ-15.S48 (slice 2F.9a, feature epochs, boards Planner, MyWeek and CoachPlans; REQ-CUST-ACAD-053): the block
// *Ohne feste Zeit* stands above the week grid in the planner, in *Meine Woche* (also for a guardian) and in the
// coach's plan, with one card per module without a window, a trial marked *Schnuppern*; the sum names the WS
// without a fixed time. Nora holds the 13 picks and Lesetagebuch (1 WS) and takes Vogelhaus (1 WS) as a trial.

const plans = PlanServiceDefinition;

test.describe('UJ-15 the block Ohne feste Zeit', () => {
  test('Planner, Meine Woche, the guardian and the coach see the block above the grid, the trial marked @UJ-15.S48 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true, search: true });
    const admin = await rawRpc(w.office.request, server.url);
    let vogel: string;
    try {
      const epochId = await epochIdOf(w.office, server, 2);
      const mod = await createModule(admin, 'Vogelhaus', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      vogel = await offer(admin, mod, 'Lukas Meier', {
        epochId,
        weekday: 0,
        firstWindow: 0,
        lastWindow: 0,
        noFixedTime: true,
      });
    } finally {
      admin.close();
    }

    const rpc = await rawRpc(w.nora.request, server.url);
    try {
      await firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId: vogel,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: true,
        }),
      );
    } finally {
      rpc.close();
    }
    await enrolAll(w.nora, server, [w.world.offerings['lesetagebuch']!]);

    // The planner: the block stands before the grid and the sum names the WS without a fixed time.
    await w.nora.goto('/plan');
    const block = w.nora.getByTestId('nofixed.block');
    await expect(block.getByTestId('nofixed.title')).toHaveText(['Vogelhaus', 'Lesetagebuch']);
    await expect(w.nora.getByTestId('plan.nofixedWs')).toHaveText('davon 1 WS ohne feste Zeit');
    await expectBefore(w.nora, 'nofixed.block', ['plan.grid', 'plan.day']);
    await expect(block.getByTestId('nofixed.remove')).toHaveCount(2);
    await shot('UJ-15.S48', 'Planner', w.nora);

    // Meine Woche: the same block with cards, the trial marked, the sum.
    await w.nora.goto('/');
    await w.nora.getByTestId('week.epoch.2').click();
    const cards = w.nora.getByTestId('nofixed.item');
    await expect(cards.getByTestId('nofixed.title')).toHaveText(['Vogelhaus', 'Lesetagebuch']);
    await expect(cards.getByTestId('nofixed.ws')).toHaveText(['1 WS', '1 WS']);
    await expect(cards.getByTestId('nofixed.meta')).toHaveText(['Lukas Meier', 'Petra Lang']);
    await expect(cards.getByTestId('nofixed.chip')).toHaveText(['Schnuppern']);
    await expect(w.nora.getByTestId('week.summary')).toContainText('davon 1 WS ohne feste Zeit');
    await expectBefore(w.nora, 'nofixed.block', ['week.grid']);
    await expect(w.nora.getByTestId('nofixed.remove')).toHaveCount(0);
    await shot('UJ-15.S48', 'MyWeek', w.nora);

    // The guardian reads the same block in Nora's week.
    const mirjam = w.mirjam!;
    await mirjam.goto('/');
    await mirjam.getByTestId('week.child').filter({ hasText: 'Norah' }).click();
    await mirjam.getByTestId('week.epoch.2').click();
    await expect(mirjam.getByTestId('nofixed.title')).toHaveText(['Vogelhaus', 'Lesetagebuch']);
    await expect(mirjam.getByTestId('nofixed.chip')).toHaveText(['Schnuppern']);
    await expect(mirjam.getByTestId('nofixed.remove')).toHaveCount(0);

    // The coach sees it in Nora's plan.
    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${await epochIdOf(w.office, server, 2)}`);
    await expect(w.lukas.getByTestId('nofixed.title')).toHaveText(['Vogelhaus', 'Lesetagebuch']);
    await expect(w.lukas.getByTestId('coach.detail.nofixedWs')).toHaveText('davon 1 WS ohne feste Zeit');
    await expect(w.lukas.getByTestId('nofixed.remove')).toHaveCount(0);
    await expectBefore(w.lukas, 'nofixed.block', ['coach.grid', 'coach.day']);
    await shot('UJ-15.S48', 'CoachPlans', w.lukas);
  });

  test('without a module without a fixed time no view shows the block or a davon @UJ-15.E35', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true, search: true });

    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.grid')).toBeVisible();
    await expect(w.nora.getByTestId('nofixed.block')).toHaveCount(0);
    await expect(w.nora.getByTestId('plan.nofixedWs')).toHaveCount(0);
    await shot('UJ-15.E35', 'Planner', w.nora);

    await w.nora.goto('/');
    await w.nora.getByTestId('week.epoch.2').click();
    await expect(w.nora.getByTestId('week.grid')).toBeVisible();
    await expect(w.nora.getByTestId('nofixed.block')).toHaveCount(0);
    await expect(w.nora.getByTestId('week.summary')).not.toContainText('ohne feste Zeit');
    await shot('UJ-15.E35', 'MyWeek', w.nora);

    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${await epochIdOf(w.office, server, 2)}`);
    await expect(w.lukas.getByTestId('coach.detail.ws')).toBeVisible();
    await expect(w.lukas.getByTestId('coach.grid')).toBeVisible();
    await expect(w.lukas.getByTestId('nofixed.block')).toHaveCount(0);
    await expect(w.lukas.getByTestId('coach.detail.nofixedWs')).toHaveCount(0);
    await shot('UJ-15.E35', 'CoachPlans', w.lukas);
  });
});

/** The block stands before each of the given anchors that is on the page (grid, day tabs of a phone). */
async function expectBefore(page: Page, block: string, anchors: string[]): Promise<void> {
  const ok = await page.evaluate(
    ([b, list]) => {
      const el = document.querySelector(`[data-e2e="${b}"]`)!;
      const found = list.flatMap((a) => [...document.querySelectorAll(`[data-e2e="${a}"]`)]);
      return (
        found.length > 0 && found.every((x) => !!(el.compareDocumentPosition(x) & Node.DOCUMENT_POSITION_FOLLOWING))
      );
    },
    [block, anchors] as const,
  );
  expect(ok, `${block} stands before ${anchors.join(', ')}`).toBe(true);
}
