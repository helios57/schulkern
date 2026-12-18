import { firstValueFrom } from 'rxjs';
import type { Page } from '@playwright/test';
import { GoalLevel, YesNo } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { CompletionServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import type { CoachWorld } from '../../fixtures/coach';
import { closingWeek, enrolmentOf } from '../../fixtures/completions';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { goalsAndPass } from '../../fixtures/sheet';

// UJ-16.S23 and S21 from the student's side (slice 2F.7, feature epochs, board Completions; REQ-CUST-ACAD-018): Lukas Meier rates
// the learning goals of Holzwerkstatt II and fills Nora's sheet in the closing week; Nora and her mother open it read-only from
// *Meine Abschlüsse* and see his entries live next to Nora's own ratings.

const completions = CompletionServiceDefinition;
const GOALS = [
  'Ich kann eine Holzverbindung herstellen.',
  'Ich kann genau messen und anreissen.',
  'Ich kann sicher sägen und feilen.',
];

/** The closing week of Epoch 2 with Nora's and her mother's pages on *Meine Abschlüsse* and Lukas on the tab *Abschluss*. */
async function world(
  server: Server,
  mail: Parameters<typeof signIn>[2],
  newPage: () => Promise<Page>,
  goals: string[],
) {
  const w: CoachWorld = await coachWorld(server, mail, newPage, { mirjam: true });
  await goalsAndPass(server, w.office, w.world.offerings['holz']!, 'Holzwerkstatt II', goals, 60);
  await closingWeek(server, w.office);
  const [nora, mirjam, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
  await signIn(nora, server, mail, seed.people.nora.email);
  await signIn(mirjam, server, mail, seed.people.mirjam.email);
  await useSession(lukas, 'lukas');
  await lukas.goto(`/modules/offering/${w.world.offerings['holz']}?tab=completion`);
  await nora.goto('/plan/completions');
  await mirjam.goto('/plan/completions');
  await mirjam.getByTestId('cp.child').filter({ hasText: 'Nora' }).click();
  return { w, nora, mirjam, lukas };
}

const holz = (page: Page) => page.getByTestId('cp.row').filter({ hasText: 'Holzwerkstatt II' });

test.describe('UJ-16 the completion sheet seen by the student', () => {
  test("the three goals rated in the module order, one left open, next to Nora's own rating, live for her and her mother; a module without goals shows no grid @UJ-16.S23", async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { nora, mirjam, lukas } = await world(server, mail, newPage, GOALS);

    // Nora rated two goals herself in her self-reflection; the third stays empty.
    const enrolment = await enrolmentOf(nora, server, 'Holzwerkstatt II');
    const rpc = await rawRpc(nora.request, server.url);
    try {
      await firstValueFrom(
        rpc.transport.request(completions, completions.methods.saveSelfReflection, {
          idempotencyKey: crypto.randomUUID(),
          enrolmentId: enrolment,
          goalLevels: [GoalLevel.GOAL_LEVEL_GOOD, GoalLevel.GOAL_LEVEL_VERY_GOOD],
          answers: [],
          review: { estimateRight: YesNo.YES_NO_UNSPECIFIED, preparationGood: YesNo.YES_NO_UNSPECIFIED, next: '' },
        }),
      );
    } finally {
      rpc.close();
    }

    // Both open the sheet before Lukas rates: the goals in the module's order, his column empty, Nora's own rating next to it.
    for (const page of [nora, mirjam]) {
      await holz(page).getByTestId('cp.row.open').click();
      await expect(page.getByTestId('cp.sheet.title')).toHaveText('Holzwerkstatt II');
      await expect(page.getByTestId('cp.sheet.goal')).toHaveCount(3);
      await expect(page.getByTestId('cp.sheet.goal.text')).toHaveText(GOALS);
      await expect(page.getByTestId('cp.sheet.goal.teacher')).toHaveText(['–', '–', '–']);
      await expect(page.getByTestId('cp.sheet.goal.self')).toHaveText(['gut', 'sehr gut', '–']);
    }

    // Lukas rates the first two goals and leaves the third unrated.
    const row = lukas.getByTestId('cmp.row').filter({ hasText: 'Nora' });
    await row.getByTestId('cmp.yes').click();
    await row.getByTestId('cmp.sheet').click();
    const goals = row.getByTestId('cmp.goal');
    await expect(goals).toHaveCount(3);
    await goals.nth(0).getByRole('button', { name: 'sehr gut' }).click();
    await goals.nth(1).getByRole('button', { name: 'gut', exact: true }).click();
    await lukas.getByTestId('cmp.save').click();
    await expect(lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');

    // Nora and her mother see the ratings without a reload; she reads her own as "Du", her mother as "Norah".
    for (const page of [nora, mirjam]) {
      await expect(page.getByTestId('cp.sheet.goal.teacher')).toHaveText(['sehr gut', 'gut', '–']);
      await expect(page.getByTestId('cp.sheet.goal.self')).toHaveText(['gut', 'sehr gut', '–']);
    }
    await expect(nora.getByTestId('cp.sheet.goal').first()).toContainText('Du:');
    await expect(mirjam.getByTestId('cp.sheet.goal').first()).toContainText('Norah:');
    await shot('UJ-16.S23', 'Completions', nora);
    await shot('UJ-16.S23', 'Completions', mirjam);

    // A module without learning goals shows its sheet without a grid.
    await nora.getByTestId('cp.row').filter({ hasText: 'Deutsch: Rechtschreibung' }).getByTestId('cp.row.open').click();
    await expect(nora.getByTestId('cp.sheet.title')).toHaveText('Deutsch: Rechtschreibung');
    await expect(nora.getByTestId('cp.sheet.goals')).toHaveCount(0);
  });

  test('the assessment date, 85 % of the pre-filled 60 % and 90 % in the assignments, changed to 70 % for her, read-only for Nora and her mother @UJ-16.S21 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { nora, mirjam, lukas } = await world(server, mail, newPage, GOALS);

    const row = lukas.getByTestId('cmp.row').filter({ hasText: 'Nora' });
    await row.getByTestId('cmp.yes').click();
    await row.getByTestId('cmp.sheet').click();
    await expect(row.getByTestId('cmp.required')).toHaveValue('60');
    await row.getByTestId('cmp.assessed').fill('2026-12-15');
    await row.getByTestId('cmp.tests').fill('85');
    await row.getByTestId('cmp.tasks').fill('90');
    await row.getByTestId('cmp.comment').fill('Saubere Zapfenverbindung.');
    await lukas.getByTestId('cmp.save').click();
    await expect(lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');

    // Read-only: values only, no field and no save.
    for (const page of [nora, mirjam]) {
      await holz(page).getByTestId('cp.row.open').click();
      await expect(page.getByTestId('cp.sheet.assessed')).toHaveText('15.12.2026');
      await expect(page.getByTestId('cp.sheet.tests')).toHaveText('85 % von verlangten 60 %');
      await expect(page.getByTestId('cp.sheet.tasks')).toHaveText('90 %');
      await expect(page.getByTestId('cp.sheet.comment')).toHaveText('Saubere Zapfenverbindung.');
      await expect(page.getByTestId('cp.sheet.teacher')).toHaveText('Lukas Meier');
      await expect(page.getByTestId('cp.sheet').locator('input, textarea')).toHaveCount(0);
      // The sheet opens directly below its module row, in view, and a second click closes it.
      const below = holz(page).locator('xpath=following-sibling::*[1]');
      await expect(below.getByTestId('cp.sheet')).toBeVisible();
      await expect(below.getByTestId('cp.sheet')).toBeInViewport();
      const open = holz(page).getByTestId('cp.row.open');
      await expect(open).toHaveAttribute('aria-expanded', 'true');
      await expect(open).toHaveAttribute('aria-controls', 'cp-sheet-region');
      await expect(below.getByTestId('cp.sheet.comment')).toHaveCSS('font-weight', '400');
      await below.getByTestId('cp.sheet.close').click();
      await expect(open).toBeFocused();
      await open.click();
      await open.click();
      await expect(page.getByTestId('cp.sheet')).toHaveCount(0);
      await expect(open).toHaveAttribute('aria-expanded', 'false');
      await expect(open).not.toHaveAttribute('aria-controls');
      await open.click();
      await expect(below.getByTestId('cp.sheet.title')).toHaveText('Holzwerkstatt II');
    }
    await shot('UJ-16.S21', 'Completions', nora);

    // The pass mark is changeable for this student: 70 % required, and the open sheets follow.
    await row.getByTestId('cmp.required').fill('70');
    await lukas.getByTestId('cmp.save').click();
    await expect(lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');
    for (const page of [nora, mirjam]) {
      await expect(page.getByTestId('cp.sheet.tests')).toHaveText('85 % von verlangten 70 %');
    }
    await shot('UJ-16.S21', 'Completions', mirjam);
  });
});
