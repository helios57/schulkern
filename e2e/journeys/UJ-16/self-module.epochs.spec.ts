import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { proposeSelf } from '../../fixtures/self';

// UJ-16.E5: the coach sends a self-module proposal back without a comment (slice 2D.1, feature epochs, board
// SelfModuleReview). Norah Keller (UP-03) has proposed *Solar-Wetterstation*; her coach Lukas Meier (UP-04)
// reviews it. The day is the journey's, 2026-10-06.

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
});
