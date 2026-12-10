import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NORA, coacheeId } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { proposeSelf } from '../../fixtures/self';

// UJ-17.E41 and E42: the school admin and a self module (slice 2D.8, feature epochs, boards Planner, SelfModule,
// SelfModuleReview and Notifications). Karin Tobler (UP-09) decides Nora's proposal like her coach, from Nora's
// plan; and she proposes one on Nora's behalf, which names her in the notices. The day is the journey's,
// 2026-10-06.

/** The office opens a student's person page from the people list. */
async function openStudent(page: Page, name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

test.describe('UJ-17 the school admin and a self module', () => {
  test('the school admin opens Nora’s proposal from her plan, decides it like the coach and goes back to the plan @UJ-17.E41', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    const world = await plannerWorld(admin).finally(() => admin.close());
    const [nora, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([noraWithHerPlan(page, nora, server, mail, world), useSession(lukas, 'lukas')]);
    const id = await proposeSelf(nora, server, { title: 'Kurzfilm', goals: 'Ein Kurzfilm.', tenths: 20 });

    // From Nora's person page to her plan, where the proposal waits under the choices without a fixed time.
    await page.goto('/');
    await openStudent(page, NORA.name);
    await page.getByTestId('people.person.plan.open').click();
    await expect(page.getByTestId('plan.behalf')).toBeVisible();
    const row = page.getByTestId('plan.self.nofixed');
    await expect(row.getByTestId('plan.self.nofixed.title')).toHaveText(['Kurzfilm']);
    await expect(row.getByTestId('plan.self.nofixed.chip')).toHaveText(['Vorgeschlagen']);
    await shot('UJ-17.E41', 'Planner');

    // The proposal offers the decision.
    await row.getByTestId('plan.self.nofixed.title').click();
    await expect(page.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
    await expect(page.getByTestId('self.decide')).toHaveText('Vorschlag entscheiden');
    await shot('UJ-17.E41', 'SelfModule');
    await page.getByTestId('self.decide').click();

    // The coach's review: both decisions, the way back to Nora's plan.
    await expect(page).toHaveURL(`/coachees/self-modules/${id}`);
    await expect(page.getByTestId('review.title')).toHaveText('Kurzfilm');
    await expect(page.getByTestId('review.revise')).toHaveText('Zurückweisen zur Überarbeitung');
    await expect(page.getByTestId('review.approve')).toHaveText('Annehmen');
    await expect(page.getByTestId('review.back')).toHaveText(`Zum Plan von ${NORA.firstName}`);
    await page.getByTestId('review.approve').click();
    await expect(page.getByTestId('review.chip.state')).toHaveText('Angenommen');
    await expect(page.getByTestId('review.status')).toHaveText(
      `Angenommen. Das Selbstmodul steht im Plan von ${NORA.firstName} und zählt mit 2 WS: 21 WS.`,
    );
    await expect(page.getByTestId('review.decided.at')).toContainText('Karin Tobler');
    await shot('UJ-17.E41', 'SelfModuleReview');

    // Nora and her coach are told, the school admin who decided is not.
    expect(await noticeTexts(nora)).toContain(`Selbstmodul angenommen: ${NORA.firstName}, «Kurzfilm».`);
    expect(await noticeTexts(lukas)).toContain(`Selbstmodul angenommen: ${NORA.name}, «Kurzfilm».`);

    // Back to Nora's plan: Kurzfilm counts.
    await page.getByTestId('review.list').click();
    await expect(page.getByTestId('plan.behalf')).toBeVisible();
    await expect(row.getByTestId('plan.self.nofixed.chip')).toHaveText(['Angenommen']);
    await page.goto('/notifications');
    await expect(
      page.getByTestId('notifications.entry').or(page.getByTestId('notifications.empty')).first(),
    ).toBeVisible();
    await expect(page.getByTestId('notifications.entry.what').filter({ hasText: 'Kurzfilm' })).toHaveCount(0);
  });

  test('the school admin proposes a self module on Nora’s behalf: Nora, her mother and her coach are told who proposed it @UJ-17.E42', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [nora, mirjam, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      noraAccepts(page, nora, server, mail),
      signIn(mirjam, server, mail, seed.people.mirjam.email),
      useSession(lukas, 'lukas'),
    ]);
    const rpc = await rawRpc(lukas.request, server.url);
    const noraId = await coacheeId(rpc, NORA.name).finally(() => rpc.close());
    const id = await proposeSelf(page, server, { title: 'Kurzfilm', goals: 'Ein Kurzfilm.', tenths: 20 }, noraId);

    const family = `Karin Tobler hat für ${NORA.firstName} das Selbstmodul «Kurzfilm» vorgeschlagen.`;
    const about = (texts: string[]) => texts.filter((t) => t.includes('Kurzfilm'));
    expect(about(await noticeTexts(nora))).toEqual([family]);
    expect(about(await noticeTexts(mirjam))).toEqual([family]);
    expect(about(await noticeTexts(lukas))).toEqual([
      `Karin Tobler hat für ${NORA.name} das Selbstmodul «Kurzfilm» vorgeschlagen.`,
    ]);
    await shot('UJ-17.E42', 'Notifications', lukas);
    await page.goto('/notifications');
    await expect(
      page.getByTestId('notifications.entry').or(page.getByTestId('notifications.empty')).first(),
    ).toBeVisible();
    await expect(page.getByTestId('notifications.entry.what').filter({ hasText: 'Kurzfilm' })).toHaveCount(0);

    // The proposal waits for Lukas.
    await lukas.goto(`/coachees/self-modules/${id}`);
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Vorgeschlagen');
    await expect(lukas.getByTestId('review.approve')).toBeVisible();
  });
});
