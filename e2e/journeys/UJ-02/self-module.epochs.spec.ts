import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';

// UJ-02.S3: a self module is proposed, sent back with a comment, revised and approved (slice 2D.1, feature
// epochs, boards SelfModule, SelfModuleReview, Planner and TeacherWeek). Norah Keller (UP-03, 19 WS, band 22–24,
// plan submitted) and her coach Lukas Meier (UP-04) have a page each ("live"), her mother Mirjam (UP-01) has
// hers. The day is the journey's, 2026-10-06.

const TITLE = 'Solar-Wetterstation';
const GOALS = 'Ich baue eine Wetterstation, die mit einer Solarzelle läuft.';
const FIRST = 'Check-ins im Coaching am 04.11. und 25.11.';
const SECOND = 'Check-ins im Coaching am 04.11., 18.11. und 02.12. Abgabe in der Abschlusswoche: die Station.';
const COMMENT = 'Schreib bitte genauer, was du in der Abschlusswoche abgibst, und plane drei Check-ins statt zwei.';

test.describe('UJ-02 a self module with the coach', () => {
  test('Solar-Wetterstation: proposed, sent back with a comment, resubmitted and approved; every state live, the notices, 20,5 WS @UJ-02.S3 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const lukas = w.lukas;
    const selfTodo = lukas.getByTestId('week.todo.self');
    await lukas.goto('/');
    await expect(lukas.getByTestId('week.todo.plans')).toBeVisible();
    await expect(selfTodo).toHaveCount(0);

    // Norah proposes the self module: 1,5 WS, no fixed time. Until the coach decides the plan stays at 19 WS.
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('19');
    await expect(w.nora.getByTestId('plan.self.propose')).toHaveAttribute('href', '/plan/self-module');
    await w.nora.goto('/plan/self-module');
    await expect(w.nora.getByTestId('self.title')).toHaveText('Selbstmodul vorschlagen');
    await expect(w.nora.getByTestId('self.chip.state')).toHaveText('Entwurf');
    await w.nora.getByTestId('self.field.title').fill(TITLE);
    await w.nora.getByTestId('self.field.goals').fill(GOALS);
    await w.nora.getByTestId('self.field.commit').fill(FIRST);
    await w.nora.locator('[data-e2e="self.ws.option"][data-ws="15"]').click();
    await expect(w.nora.getByTestId('self.chip.ws')).toHaveText('1,5 WS');
    await expect(w.nora.getByTestId('self.hours.hint')).toHaveText(
      'Mit dem Selbstmodul wären es 20,5 WS. Es zählt, sobald es angenommen ist.',
    );
    await w.nora.getByTestId('self.submit').click();
    await expect(w.nora).toHaveURL(/\/plan\/self-module\/[0-9a-f-]{36}$/);
    await expect(w.nora.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
    await expect(w.nora.getByTestId('self.status')).toHaveText('Eingereicht. Lukas Meier sieht den Vorschlag sofort.');
    await expect(w.nora.getByTestId('self.row.proposed')).toContainText('Lukas Meier prüft den Vorschlag');
    await expect(w.nora.getByTestId('self.hours.total')).toHaveText('19');
    await expect(w.nora.locator('[data-e2e="self.step"][aria-current="step"]')).toHaveText('Coach prüft');

    // His start lists the proposal under Zu erledigen, live (+1), and he has the notice.
    await expect(selfTodo).toHaveCount(1);
    await expect(selfTodo.getByTestId('week.todo.title')).toHaveText('Selbstmodul-Vorschlag prüfen');
    await expect(selfTodo.getByTestId('week.todo.sub')).toHaveText(`${NORA.name} · ${TITLE} · 1,5 WS`);
    await shot('UJ-02.S3', 'TeacherWeek', lukas);
    await selfTodo.click();
    await expect(lukas.getByTestId('review.title')).toHaveText(TITLE);
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Vorgeschlagen');
    await expect(lukas.getByTestId('review.card.title')).toHaveText(`Vorschlag von ${NORA.name}`);
    await expect(lukas.getByTestId('review.field.goals')).toHaveText(GOALS);
    await expect(lukas.getByTestId('review.field.commit')).toHaveText(FIRST);
    await expect(lukas.getByTestId('review.field.window')).toHaveText('Ohne feste Zeit');
    await expect(lukas.getByTestId('review.effect.today')).toHaveText('19 WS');
    await expect(lukas.getByTestId('review.effect.with')).toHaveText('20,5 WS');
    await expect(lukas.getByTestId('review.effect.note')).toContainText(
      'Ziel 22–24 WS: mit dem Selbstmodul noch 1,5 WS darunter.',
    );
    await expect(lukas.getByTestId('review.effect.note')).toContainText('Das Minimum der Schule (16 WS) ist erfüllt.');
    await shot('UJ-02.S3', 'SelfModuleReview', lukas);

    // He sends it back with a comment: Norah sees the state and the comment live, her plan stays at 19 WS.
    await lukas.getByTestId('review.comment').fill(COMMENT);
    await lukas.getByTestId('review.revise').click();
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Überarbeitung verlangt');
    await expect(lukas.getByTestId('review.status')).toContainText(
      `Überarbeitung verlangt. ${NORA.firstName} kann den Vorschlag anpassen und neu einreichen; der Plan bleibt bei 19 WS.`,
    );
    await expect(w.nora.getByTestId('self.chip.state')).toHaveText('Überarbeitung verlangt');
    await expect(w.nora.getByTestId('self.banner.revision')).toContainText('Lukas Meier bittet um eine Überarbeitung.');
    await expect(w.nora.getByTestId('self.banner.comment')).toHaveText(`«${COMMENT}»`);
    await expect(w.nora.getByTestId('self.hours.total')).toHaveText('19');
    await shot('UJ-02.S3', 'SelfModule', w.nora);

    // Norah revises the commitments and resubmits; his start gets the proposal again (+1), the review follows.
    await lukas.goto('/');
    await expect(lukas.getByTestId('week.todo.plans')).toBeVisible();
    await expect(selfTodo).toHaveCount(0);
    await expect(w.nora.getByTestId('self.field.commit')).toHaveValue(FIRST);
    await w.nora.getByTestId('self.field.commit').fill(SECOND);
    await w.nora.getByTestId('self.submit').click();
    await expect(w.nora.getByTestId('self.chip.state')).toHaveText('Vorgeschlagen');
    await expect(w.nora.getByTestId('self.read.commit')).toHaveText(SECOND);
    await expect(selfTodo).toHaveCount(1);
    await selfTodo.click();
    await expect(lukas.getByTestId('review.field.commit')).toHaveText(SECOND);
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Vorgeschlagen');

    // Annehmen: the state is live on both sides; the self module is part of Norah's plan.
    await lukas.getByTestId('review.approve').click();
    await expect(lukas.getByTestId('review.chip.state')).toHaveText('Angenommen');
    await expect(lukas.getByTestId('review.status')).toHaveText(
      `Angenommen. Das Selbstmodul steht im Plan von ${NORA.firstName} und zählt mit 1,5 WS: 20,5 WS.`,
    );
    await expect(w.nora.getByTestId('self.chip.state')).toHaveText('Angenommen von Lukas Meier');
    await expect(w.nora.getByTestId('self.row.approved')).toContainText('unter «Ohne feste Zeit»');
    await expect(w.nora.getByTestId('self.hours.total')).toHaveText('20,5');
    await expect(w.nora.getByTestId('self.hours.hint')).toHaveText(
      'Das Selbstmodul zählt mit 1,5 WS. Noch 1,5 WS bis zu deinem Ziel.',
    );
    await w.nora.goto('/plan');
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('20,5');
    await expect(w.nora.getByTestId('plan.target')).toHaveText('Ziel 22–24 · 14 Module');
    await expect(w.nora.getByTestId('plan.hint')).toContainText('Noch 1,5 WS bis zu deinem Ziel.');
    await expect(w.nora.getByTestId('plan.self.nofixed.title')).toHaveText([TITLE]);
    await expect(w.nora.getByTestId('plan.self.nofixed.chip')).toHaveText(['Angenommen']);
    await shot('UJ-02.S3', 'Planner', w.nora);

    // The notices: the coach got one for the proposal and one for the resubmission, Norah and her mother one for
    // each decision of the coach.
    const coachNotes = await noticeTexts(lukas);
    expect(coachNotes.filter((t) => t === `${NORA.name} schlägt das Selbstmodul «${TITLE}» vor.`)).toHaveLength(1);
    expect(
      coachNotes.filter((t) => t === `${NORA.name} hat das Selbstmodul «${TITLE}» überarbeitet und neu eingereicht.`),
    ).toHaveLength(1);
    const revision = `Überarbeitung verlangt: ${NORA.firstName}, Selbstmodul «${TITLE}». «${COMMENT}»`;
    const approval = `Selbstmodul angenommen: ${NORA.firstName}, «${TITLE}».`;
    for (const page of [w.nora, w.mirjam!]) {
      const notes = await noticeTexts(page);
      expect(notes.filter((t) => t === revision)).toHaveLength(1);
      expect(notes.filter((t) => t === approval)).toHaveLength(1);
    }
    expect(coachNotes.filter((t) => t === approval)).toHaveLength(0);
  });
});
