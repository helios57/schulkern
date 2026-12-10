import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts, noraWithHerPlan, planOf, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { proposeSelf } from '../../fixtures/self';

// UJ-16.E5: the coach sends a self-module proposal back without a comment (slice 2D.1, feature epochs, board
// SelfModuleReview). Norah Keller (UP-03) has proposed *Solar-Wetterstation*; her coach Lukas Meier (UP-04)
// reviews it. UJ-16.E20: he approves a self module for a window her *Theater* holds (slice 2D.8). The day is the
// journey's, 2026-10-06.

test.describe('UJ-16 the coach decides about a self module', () => {
  test('Zurückweisen zur Überarbeitung without a comment is refused and the proposal stays; Annehmen works without one @UJ-16.E5', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [nora, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([noraAccepts(page, nora, server, mail), useSession(lukas, 'lukas')]);
    const id = await proposeSelf(nora, server, {
      title: 'Solar-Wetterstation',
      goals: 'Eine Wetterstation.',
      tenths: 15,
    });

    await lukas.goto(`/coachees/self-modules/${id}`);
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Vorgeschlagen');
    await lukas.getByTestId('review.revise').click();
    await expect(lukas.getByTestId('review.comment.error')).toHaveText(
      'Für eine Überarbeitung kurz notieren, was fehlt.',
    );
    await expect(lukas.getByTestId('review.comment')).toHaveAttribute('aria-invalid', 'true');
    await shot('UJ-16.E5', 'SelfModuleReview', lukas);

    // A comment of blanks does not count; the proposal stays PROPOSED, for him and for Norah, and nobody is told.
    await lukas.getByTestId('review.comment').fill('   ');
    await lukas.getByTestId('review.revise').click();
    await expect(lukas.getByTestId('review.comment.error')).toBeVisible();
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Vorgeschlagen');
    await nora.goto(`/plan/self-module/${id}`);
    await expect(nora.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
    await nora.goto('/notifications');
    await expect(nora.getByTestId('notifications.empty')).toBeVisible();
    await expect(nora.getByTestId('notifications.entry')).toHaveCount(0);

    // Typing a comment takes the error away; Annehmen needs none.
    await lukas.getByTestId('review.comment').fill('Fast');
    await expect(lukas.getByTestId('review.comment.error')).toHaveCount(0);
    await lukas.getByTestId('review.comment').fill('');
    await lukas.getByTestId('review.approve').click();
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Angenommen');
    await expect(lukas.getByTestId('review.decided.comment')).toHaveCount(0);
    await nora.goto(`/plan/self-module/${id}`);
    await expect(nora.getByTestId('self.chip.state')).toHaveText('Angenommen von Lukas Meier');
    expect(await noticeTexts(nora)).toContain(`Selbstmodul angenommen: ${NORA.firstName}, «Solar-Wetterstation».`);
  });

  test('Annehmen of a self module in a window Theater holds: the warning names Theater, approving still works @UJ-16.E20', async ({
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
    const theater = world.offerings['theater']!;
    expect((await planOf(nora, server)).byOffering.has(theater)).toBe(true);
    const id = await proposeSelf(nora, server, {
      title: 'Kurzfilm',
      goals: 'Ein Kurzfilm.',
      tenths: 20,
      window: '4-4',
    });

    await lukas.goto(`/coachees/self-modules/${id}`);
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Vorgeschlagen');
    const clash = lukas.getByTestId('review.clash');
    await expect(clash).toHaveText('Zeitfenster schon belegt: Theater (Do 13:30–15:45)');
    await shot('UJ-16.E20', 'SelfModuleReview', lukas);

    // A warning, never a block: Annehmen without a comment or a reason.
    await lukas.getByTestId('review.approve').click();
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Angenommen');
    await expect(clash).toHaveText('Zeitfenster schon belegt: Theater (Do 13:30–15:45)');
    expect((await planOf(nora, server)).byOffering.has(theater)).toBe(true);
    expect(await noticeTexts(nora)).toContain(`Selbstmodul angenommen: ${NORA.firstName}, «Kurzfilm».`);
  });
});
