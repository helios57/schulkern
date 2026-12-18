import type { WebSocketRoute } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import {
  CompletionServiceDefinition,
  GoalLevel,
  YesNo,
} from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { DONE, closingWeek, entry, enrolmentOf, record } from '../../fixtures/completions';
import { signIn } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { goalsAndPass } from '../../fixtures/sheet';
import { codeOf } from '../../fixtures/weekplans';

// UJ-15.S27, E12, E15 (slice 2F.3, feature epochs, boards SelfReflection, TeacherModule and Completions; REQ-CUST-ACAD-020): Nora rates
// the learning goals of Holzwerkstatt II and answers three questions, every change saved as she goes; the teacher sees her rating next
// to his own; once the completion is recorded the first part is read-only and the review opens; her mother reads it.

const completions = CompletionServiceDefinition;
const GOALS = [
  'Ich kann eine Holzverbindung herstellen.',
  'Ich kann genau messen und anreissen.',
  'Ich kann sicher sägen und feilen.',
];

test.describe('UJ-15 the self-reflection', () => {
  test('Nora rates three goals and answers three questions, Lukas sees them next to his rating, after the completion she writes the review and Mirjam reads it @UJ-15.S27 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    await goalsAndPass(server, w.office, w.world.offerings['holz']!, 'Holzwerkstatt II', GOALS, 60);
    await closingWeek(server, w.office);
    const nora = await newPage();
    const mirjam = await newPage();
    await signIn(nora, server, mail, seed.people.nora.email);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);

    // Her connection can be cut and given back (the network of a phone): the sockets of her page pass through this route.
    let cut = false;
    const open: WebSocketRoute[] = [];
    await nora.routeWebSocket(/\/rpc$/, (ws) => {
      if (cut) {
        void ws.close({ code: 1011 });
        return;
      }
      const upstream = ws.connectToServer();
      ws.onMessage((m) => upstream.send(m));
      upstream.onMessage((m) => ws.send(m));
      ws.onClose(() => void upstream.close());
      upstream.onClose(() => void ws.close());
      open.push(ws);
    });

    // From *Meine Abschlüsse* to the self-reflection of Holzwerkstatt II.
    await nora.goto('/plan/completions');
    await nora.getByTestId('cp.row').filter({ hasText: 'Holzwerkstatt II' }).getByTestId('cp.row.reflect').click();
    await expect(nora.getByTestId('rf.title')).toHaveText('Holzwerkstatt II');
    await expect(nora.getByTestId('rf.chip')).toHaveText('Vor der Lernkontrolle');
    await expect(nora.getByTestId('rf.goal')).toHaveCount(3);
    await expect(nora.getByTestId('rf.status')).toHaveText('Jede Änderung wird sofort gespeichert.');

    // Gut, sehr gut, noch am Üben; every change is saved (status *Gespeichert.*).
    const goal = (i: number) => nora.getByTestId('rf.goal').nth(i);
    await goal(0).getByTestId(`rf.level.${GoalLevel.GOAL_LEVEL_GOOD}`).click();
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await goal(1).getByTestId(`rf.level.${GoalLevel.GOAL_LEVEL_VERY_GOOD}`).click();
    await goal(2).getByTestId(`rf.level.${GoalLevel.GOAL_LEVEL_PRACTISING}`).click();
    await nora.getByTestId('rf.answer.1').fill('Das Anreissen mit dem Streichmass.');
    await nora.getByTestId('rf.answer.2').fill('Gerade sägen, ohne dass die Säge verläuft.');
    await nora.getByTestId('rf.answer.3').fill('Feilen und die Regeln an der Bandsäge.');
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.S27', 'SelfReflection', nora);

    // Saved for this enrolment: a reload shows it.
    await nora.reload();
    await expect(goal(0).getByTestId(`rf.level.${GoalLevel.GOAL_LEVEL_GOOD}`)).toHaveAttribute('aria-pressed', 'true');
    await expect(goal(1).getByTestId(`rf.level.${GoalLevel.GOAL_LEVEL_VERY_GOOD}`)).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await expect(goal(2).getByTestId(`rf.level.${GoalLevel.GOAL_LEVEL_PRACTISING}`)).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await expect(nora.getByTestId('rf.answer.3')).toHaveValue('Feilen und die Regeln an der Bandsäge.');

    // Her connection is cut and she keeps typing: the client holds the call while it reconnects, so the text stays on the screen and is
    // saved once the connection is back. (A save that is refused is judged in my-reflection.page.spec.ts.)
    const longer = 'Das Anreissen mit dem Streichmass und dem Winkel.';
    cut = true;
    await Promise.all(open.splice(0).map((ws) => ws.close({ code: 1011 })));
    await nora.getByTestId('rf.answer.1').fill(longer);
    await expect(nora.getByTestId('rf.status')).not.toHaveText('Gespeichert.');
    await expect(nora.getByTestId('rf.answer.1')).toHaveValue(longer);
    cut = false;
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await expect(nora.getByTestId('rf.answer.1')).toHaveValue(longer);
    await nora.reload();
    await expect(nora.getByTestId('rf.answer.1')).toHaveValue(longer);

    // Lukas Meier sees her rating next to his own on the completion sheet, rates the goals himself and records the completion.
    await w.lukas.goto(`/modules/offering/${w.world.offerings['holz']}?tab=completion`);
    const row = w.lukas.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await row.getByTestId('cmp.yes').click();
    await row.getByTestId('cmp.sheet').click();
    await expect(row.getByTestId('cmp.goal.self')).toHaveText([
      'Selbsteinschätzung: gut',
      'Selbsteinschätzung: sehr gut',
      'Selbsteinschätzung: noch am Üben',
    ]);
    const mine = [GoalLevel.GOAL_LEVEL_VERY_GOOD, GoalLevel.GOAL_LEVEL_GOOD, GoalLevel.GOAL_LEVEL_PRACTISING];
    for (const [i, level] of mine.entries())
      await row.getByTestId('cmp.goal').nth(i).getByTestId(`cmp.level.${level}`).click();
    await shot('UJ-15.S27', 'TeacherModule', w.lukas);
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');

    // Without a reload the first part of Nora's page is read-only, with both ratings, and the review is open.
    await expect(nora.getByTestId('rf.chip')).toHaveText('Abschluss eingetragen');
    await expect(nora.getByTestId('rf.intro')).toContainText('Der erste Teil lässt sich nicht mehr ändern');
    await expect(nora.getByTestId('rf.goal.mine')).toHaveText(['gut', 'sehr gut', 'noch am Üben']);
    await expect(nora.getByTestId('rf.goal.teacher')).toHaveText(['sehr gut', 'gut', 'noch am Üben']);
    await expect(nora.getByTestId('rf.answer.1')).toHaveText(longer);
    await nora.getByTestId('rf.estimate.yes').click();
    await nora.getByTestId('rf.prepared.no').click();
    await nora.getByTestId('rf.next').fill('Früher mit dem Üben anfangen.');
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await expect(nora.getByTestId('rf.answer.2')).toHaveText('Gerade sägen, ohne dass die Säge verläuft.');
    await shot('UJ-15.S27', 'SelfReflection', nora);

    // Her mother reads it, read-only: the answers, the ratings and the review.
    const enrolment = await enrolmentOf(nora, server, 'Holzwerkstatt II');
    await mirjam.goto(`/plan/reflection/${enrolment}?student=${w.studentIds.nora}`);
    await expect(mirjam.getByTestId('rf.status')).toHaveText('Nur lesen.');
    await expect(mirjam.getByTestId('rf.goal.teacher')).toHaveText(['sehr gut', 'gut', 'noch am Üben']);
    await expect(mirjam.getByTestId('rf.answer.2')).toHaveText('Gerade sägen, ohne dass die Säge verläuft.');
    await expect(mirjam.getByTestId('rf.estimate.shown')).toHaveText('Ja');
    await expect(mirjam.getByTestId('rf.prepared.shown')).toHaveText('Nein');
    await expect(mirjam.getByTestId('rf.next')).toHaveText('Früher mit dem Üben anfangen.');
    await expect(mirjam.locator('textarea')).toHaveCount(0);
    await shot('UJ-15.S27', 'SelfReflection', mirjam);
  });

  test('Chor has no learning goals: only the questions are shown and an empty self-reflection is saved without an error @UJ-15.E12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await closingWeek(server, w.office);
    const nora = await newPage();
    await signIn(nora, server, mail, seed.people.nora.email);

    await nora.goto('/plan/completions');
    await nora.getByTestId('cp.row').filter({ hasText: 'Chor' }).getByTestId('cp.row.reflect').click();
    await expect(nora.getByTestId('rf.title')).toHaveText('Chor');
    await expect(nora.getByTestId('rf.goals')).toHaveCount(0);
    await expect(nora.getByTestId('rf.goal')).toHaveCount(0);
    await expect(nora.getByTestId('rf.before')).toBeVisible();
    // Something is typed and taken away again: the empty self-reflection is saved.
    await nora.getByTestId('rf.answer.1').fill('x');
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await nora.getByTestId('rf.answer.1').fill('');
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await expect(nora.getByTestId('rf.failed')).toHaveCount(0);
    await nora.reload();
    await expect(nora.getByTestId('rf.answer.1')).toHaveValue('');
    await expect(nora.getByTestId('rf.status')).toHaveText('Jede Änderung wird sofort gespeichert.');
    await shot('UJ-15.E12', 'SelfReflection', nora);
  });

  test('after the completion is recorded Nora cannot change the ratings and answers, a raw save is refused, and the review stays open @UJ-15.E15', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await goalsAndPass(server, w.office, w.world.offerings['holz']!, 'Holzwerkstatt II', GOALS, 60);
    await closingWeek(server, w.office);
    const nora = await newPage();
    await signIn(nora, server, mail, seed.people.nora.email);
    const enrolment = await enrolmentOf(nora, server, 'Holzwerkstatt II');
    const save = (levels: GoalLevel[], answers: string[], next: string) =>
      rawRpc(nora.request, server.url).then(async (rpc) => {
        try {
          return await codeOf(
            firstValueFrom(
              rpc.transport.request(completions, completions.methods.saveSelfReflection, {
                idempotencyKey: crypto.randomUUID(),
                enrolmentId: enrolment,
                goalLevels: levels,
                answers,
                review: { estimateRight: YesNo.YES_NO_UNSPECIFIED, preparationGood: YesNo.YES_NO_UNSPECIFIED, next },
              }),
            ),
          );
        } finally {
          rpc.close();
        }
      });
    const levels = [GoalLevel.GOAL_LEVEL_GOOD, GoalLevel.GOAL_LEVEL_VERY_GOOD, GoalLevel.GOAL_LEVEL_GOOD];
    expect(await save(levels, ['Anreissen.', '', ''], '')).toBe(0);

    await record(w.office, server, w.world.offerings['holz']!, [entry(w.studentIds.nora, DONE)]);
    await nora.goto(`/plan/reflection/${enrolment}`);
    await expect(nora.getByTestId('rf.intro')).toContainText('Der erste Teil lässt sich nicht mehr ändern');
    await expect(nora.getByTestId('rf.goal.mine')).toHaveText(['gut', 'sehr gut', 'gut']);
    // No rating buttons and no field for the first part; only the review has fields.
    await expect(nora.locator('[data-e2e^="rf.level."]')).toHaveCount(0);
    await expect(nora.getByTestId('rf.before').locator('textarea')).toHaveCount(0);
    await expect(nora.getByTestId('rf.answer.1')).toHaveText('Anreissen.');
    await shot('UJ-15.E15', 'SelfReflection', nora);

    // A raw call that changes the first part is refused (integrity); one that keeps it and writes the review is saved.
    expect(await save([GoalLevel.GOAL_LEVEL_PRACTISING], ['Anreissen.', '', ''], '')).toBe(
      GrpcStatus.FAILED_PRECONDITION,
    );
    expect(await save(levels, ['Etwas anderes.', '', ''], '')).toBe(GrpcStatus.FAILED_PRECONDITION);
    await nora.getByTestId('rf.next').fill('Mehr üben.');
    await expect(nora.getByTestId('rf.status')).toHaveText('Gespeichert.');
    await nora.reload();
    await expect(nora.getByTestId('rf.next')).toHaveValue('Mehr üben.');
    await expect(nora.getByTestId('rf.answer.1')).toHaveText('Anreissen.');
  });
});
