import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { CompletionServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Page } from '@playwright/test';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import { expect, test } from '../../fixtures';
import { JONAS, coachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { pdfLines } from '../../fixtures/exports';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { rawRpc } from '../../fixtures/rpc';
import { epochIdOf, epochOf } from '../../fixtures/warnings';
import { PETRA, codeOf } from '../../fixtures/weekplans';

// UJ-15.S35, E19 (slice 2F.4, feature epochs, boards MyWeek, SelfReflection and CoachPlans; REQ-CUST-ACAD-037): Nora writes her goal in
// *Meine Woche*, saved as she types; Lukas sees it live in her plan, her mother and a teacher read it, nobody gets a notice, the week plan
// PDF does not print it, and after the epoch it is read-only; 201 characters are refused and the earlier goal stays.

const completions = CompletionServiceDefinition;
const plans = PlanServiceDefinition;
/** The ID of Epoch 2, read by the person of the page. */
async function epoch2(page: Page, server: Server): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (await epochOf(rpc, 2)).id;
  } finally {
    rpc.close();
  }
}

/** A person signs in again after the clock jumped by weeks. */
async function back(page: () => Promise<Page>, server: Server, mail: Mail, email: string): Promise<Page> {
  const fresh = await page();
  await signIn(fresh, server, mail, email);
  return fresh;
}

const GOAL = 'Bis Ende der Epoche mein Werkstück fertig bauen.';

test.describe('UJ-15 my goal', () => {
  test('Nora writes her goal in Meine Woche, Lukas sees it live, Mirjam reads it, the PDF does not print it, after the epoch it is read-only @UJ-15.S35 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const noticesBefore = await noticeTexts(w.lukas);
    await server.clock.set('2026-11-02T08:00:00+01:00');
    await server.quiesce();
    const nora = await back(newPage, server, mail, seed.people.nora.email);
    const mirjam = await back(newPage, server, mail, seed.people.mirjam.email);
    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${await epochIdOf(w.office, server, 2)}`);
    await expect(w.lukas.getByTestId('coach.notes.goal')).toHaveText('Noch kein Ziel.');

    // Epoch 2 is running: *Meine Woche* opens on it, and the field *Mein Ziel* saves as she types.
    await nora.goto('/');
    await expect(nora.getByTestId('week.over')).toContainText('Epoche 2');
    await expect(nora.getByTestId('goal.status')).toHaveText('Jede Änderung wird sofort gespeichert.');
    await nora.getByTestId('goal.input').fill(GOAL);
    await expect(nora.getByTestId('goal.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.S35', 'MyWeek', nora);
    await nora.reload();
    await expect(nora.getByTestId('goal.input')).toHaveValue(GOAL);

    // Lukas sees it live, without a reload, read-only, in her plan under *Coachees*.
    await expect(w.lukas.getByTestId('coach.notes.goal')).toHaveText(GOAL);
    await shot('UJ-15.S35', 'CoachPlans', w.lukas);

    // Mirjam reads it in Nora's week, read-only (Nora has her own login); nobody can type there.
    await mirjam.goto('/');
    await mirjam.getByTestId('week.child').filter({ hasText: 'Norah' }).click();
    await expect(mirjam.getByTestId('goal.text')).toHaveText(GOAL);
    await expect(mirjam.getByTestId('goal.status')).toHaveText('Nur lesen.');
    await expect(mirjam.getByTestId('goal.input')).toHaveCount(0);

    // The week plan PDF has no goal box and does not print the goal.
    const rpc = await rawRpc(nora.request, server.url);
    try {
      const epoch = await epoch2(w.office, server);
      const pdf = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.getWeekPlanPdf, { studentId: '', epochId: epoch, week: undefined }),
      );
      const lines = pdfLines(Buffer.from(pdf.file!.data));
      expect(lines.join('|')).not.toContain('Werkstück');
      expect(lines.join('|')).not.toContain('Mein Ziel');
    } finally {
      rpc.close();
    }

    // After the epoch, in *Selbstreflexion* of Epoch 2, the goal is read-only.
    await server.clock.set('2027-01-04T09:00:00+01:00');
    await server.quiesce();
    const later = await back(newPage, server, mail, seed.people.nora.email);
    await later.goto('/plan/reflections');
    await later.getByTestId('nt.epoch.2').click();
    await expect(later.getByTestId('goal.text')).toHaveText(GOAL);
    await expect(later.getByTestId('goal.status')).toHaveText('Die Epoche ist zu Ende: nur lesen.');
    await expect(later.getByTestId('goal.input')).toHaveCount(0);

    expect(await noticeTexts(w.lukas)).toEqual(noticesBefore);
  });

  test('a goal of 201 characters is refused and the earlier goal stays; a teacher reads it, another student is denied @UJ-15.E19', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    await server.clock.set('2026-11-02T08:00:00+01:00');
    await server.quiesce();
    const nora = await back(newPage, server, mail, seed.people.nora.email);
    await nora.goto('/');
    await nora.getByTestId('goal.input').fill(GOAL);
    await expect(nora.getByTestId('goal.status')).toHaveText('Gespeichert.');

    await nora.getByTestId('goal.input').fill('ä'.repeat(201));
    await expect(nora.getByTestId('goal')).toContainText('Höchstens 200 Zeichen.');
    await shot('UJ-15.E19', 'MyWeek', w.nora);
    // Nothing was sent: the earlier goal is what a reload shows.
    await nora.reload();
    await expect(nora.getByTestId('goal.input')).toHaveValue(GOAL);

    // Petra Lang (a teacher, not her coach) reads the goal, read-only; Jonas Flury (another student) is denied by the student's ID.
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    const epoch = await epoch2(w.office, server);
    const read = async (page: typeof petra) => {
      const rpc = await rawRpc(page.request, server.url);
      try {
        return await firstValueFrom(
          rpc.transport.request(completions, completions.methods.getMyGoal, {
            studentId: w.studentIds.nora,
            epochId: epoch,
          }),
        );
      } finally {
        rpc.close();
      }
    };
    const seen = await read(petra);
    expect(seen.goal?.goal).toBe(GOAL);
    expect(seen.goal?.canEdit).toBe(false);
    const jonas = await back(newPage, server, mail, JONAS.email);
    const rpc = await rawRpc(jonas.request, server.url);
    try {
      expect(
        await codeOf(
          firstValueFrom(
            rpc.transport.request(completions, completions.methods.getMyGoal, {
              studentId: w.studentIds.nora,
              epochId: epoch,
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      rpc.close();
    }
  });
});
