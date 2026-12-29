import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GrpcStatus } from 'nggorpc';
import { AccountServiceDefinition } from '../../../frontend/src/gen/schulkern/account/v1/account';
import { CompletionServiceDefinition, GoalLevel } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { JONAS, NORA, coachWorld, type CoachWorld } from '../../fixtures/coach';
import { closingWeek } from '../../fixtures/completions';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { goalsAndPass } from '../../fixtures/sheet';
import { enrolFor, studentIds } from '../../fixtures/week';
import { PETRA, codeOf } from '../../fixtures/weekplans';

// UJ-16.S28, E16, E17, E18, E19 (slice 2F.5, feature epochs, boards TeacherModule, SelfReflection and ModuleEdit; REQ-CUST-ACAD-031,
// REQ-CUST-ACAD-020): Lukas Meier replaces the three learning goals of Holzwerkstatt II for Jonas Flury, Jonas sees them live as
// *individuell* with the rating of an unchanged goal kept, the limits stop the editor, a module edit leaves the individual goals alone,
// the school admin resets them, and the coach of another teacher's coachee is told.

const completions = CompletionServiceDefinition;
const GOALS = [
  'Ich kann eine Holzverbindung herstellen.',
  'Ich kann genau messen und anreissen.',
  'Ich kann sicher sägen und feilen.',
];
const REWORDED = 'Ich kann mit einer Schablone anreissen.';
const level = (l: GoalLevel) => `rf.level.${l}`;

interface World extends CoachWorld {
  offering: string;
  enrolments: { jonas: string; nora: string; yara: string };
  /** Jonas' and Yara's guardians and Yara's coach, signed in when asked for. */
  yaraId: string;
}

/** The ID of the enrolment of a student in the offering, read from the completion sheets by the page of a teacher. */
async function enrolmentOf(page: Page, server: Server, offering: string, studentId: string): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const { rows } = await firstValueFrom(
      rpc.transport.request(completions, completions.methods.getCompletions, { offeringId: offering }),
    );
    return rows.find((r) => r.studentId === studentId)!.enrolmentId;
  } finally {
    rpc.close();
  }
}

/** The world of the story on Monday 2026-12-07: the three goals, Nora, Jonas and Yara Sommer (a coachee of Petra Lang) in the module. */
async function world(server: Server, mail: Mail, newPage: () => Promise<Page>): Promise<World> {
  const w = await coachWorld(server, mail, newPage);
  const offering = w.world.offerings['holz']!;
  const admin = await rawRpc(w.office.request, server.url);
  let yaraId: string;
  try {
    yaraId = (await studentIds(admin)).get('Yara Sommer')!;
    await enrolFor(admin, yaraId, offering);
  } finally {
    admin.close();
  }
  await goalsAndPass(server, w.office, offering, 'Holzwerkstatt II', GOALS, 60);
  await closingWeek(server, w.office);
  await server.clock.set('2026-12-07T09:00:00+01:00');
  await server.quiesce();
  const enrolments = {
    jonas: await enrolmentOf(w.lukas, server, offering, w.studentIds.jonas),
    nora: await enrolmentOf(w.lukas, server, offering, w.studentIds.nora),
    yara: await enrolmentOf(w.lukas, server, offering, yaraId),
  };
  // The sessions of the students ended while the clock jumped: they sign in again.
  const [jonas, nora] = await Promise.all([newPage(), newPage()]);
  await Promise.all([
    signInByLink(jonas, server, mail, JONAS.email),
    signInByLink(nora, server, mail, seed.people.nora.email),
  ]);
  return { ...w, jonas, nora, offering, enrolments, yaraId };
}

/** The notices of the person of the page, newest first. */
async function notices(page: Page, server: Server): Promise<string[]> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const list = await firstValueFrom(
      rpc.transport.request(AccountServiceDefinition, AccountServiceDefinition.methods.listNotifications, {
        limit: 200,
        locale: '',
      }),
    );
    return list.notifications.map((n) => n.what);
  } finally {
    rpc.close();
  }
}

/** The page of one person who signs in after the clock moved. */
async function guardian(newPage: () => Promise<Page>, server: Server, mail: Mail, email: string): Promise<Page> {
  const page = await newPage();
  await signInByLink(page, server, mail, email);
  return page;
}

/** The notices that are in `after` and not in `before`. */
function fresh(after: string[], before: string[]): string[] {
  const rest = [...before];
  return after.filter((n) => {
    const at = rest.indexOf(n);
    if (at < 0) return true;
    rest.splice(at, 1);
    return false;
  });
}

/** A person rates the goals of her self-reflection, one level per goal (UNSPECIFIED leaves it), each saved as she clicks. */
async function rate(page: Page, enrolment: string, levels: readonly GoalLevel[]): Promise<void> {
  await page.goto(`/plan/reflection/${enrolment}`);
  for (const [i, l] of levels.entries()) {
    if (l === GoalLevel.GOAL_LEVEL_UNSPECIFIED) continue;
    await page.getByTestId('rf.goal').nth(i).getByTestId(level(l)).click();
    await expect(page.getByTestId('rf.status')).toHaveText('Gespeichert.');
  }
}

/** A teacher or the school admin sets (or takes back) the goals of an enrolment through the raw RPC, the way a setup does. */
async function setGoals(
  page: Page,
  server: Server,
  enrolment: string,
  goals: string[],
  toModule = false,
): Promise<number> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await codeOf(
      firstValueFrom(
        rpc.transport.request(completions, completions.methods.setIndividualGoals, {
          idempotencyKey: crypto.randomUUID(),
          enrolmentId: enrolment,
          goals,
          toModule,
        }),
      ),
    );
  } finally {
    rpc.close();
  }
}

/** The sheet of one participant on the tab *Abschluss* of the offering, opened. */
async function sheetOf(page: Page, offering: string, name: string) {
  await page.goto(`/modules/offering/${offering}?tab=completion`);
  const row = page
    .getByTestId('cmp.row')
    .filter({ has: page.getByTestId('cmp.name').getByText(name, { exact: true }) });
  await row.getByTestId('cmp.sheet').click();
  return row;
}

test.describe('UJ-16 individual learning goals', () => {
  test('Lukas removes one goal and rewords another for Jonas: his sheet and, live, his self-reflection show them as individuell, an unchanged rating is kept, the new goal is unrated, Jonas and his mother are told and Lukas is not @UJ-16.S28 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const cornelia = await guardian(newPage, server, mail, 'cornelia.flury@example.ch');
    await rate(w.jonas, w.enrolments.jonas, [
      GoalLevel.GOAL_LEVEL_PRACTISING,
      GoalLevel.GOAL_LEVEL_GOOD,
      GoalLevel.GOAL_LEVEL_VERY_GOOD,
    ]);
    const [jonasBefore, motherBefore, lukasBefore] = await Promise.all([
      notices(w.jonas, server),
      notices(cornelia, server),
      notices(w.lukas, server),
    ]);

    // The editor starts with the module's three goals; the first goal goes, the second is reworded.
    const row = await sheetOf(w.lukas, w.offering, JONAS.name);
    await row.getByTestId('cmp.goals.edit').click();
    await expect
      .poll(() => row.getByTestId('ge.input').evaluateAll((els) => els.map((e) => (e as HTMLInputElement).value)))
      .toEqual(GOALS);
    await row.getByTestId('ge.remove').first().click();
    // The remaining lines are drawn before the second goal is reworded (fill selects the text that is on the screen).
    await expect(row.getByTestId('ge.input')).toHaveCount(2);
    await expect(row.getByTestId('ge.input').first()).toHaveValue(GOALS[1]!);
    await row.getByTestId('ge.input').first().fill(REWORDED);
    await shot('UJ-16.S28', 'TeacherModule', w.lukas);
    await row.getByTestId('ge.save').click();

    // His sheet shows the two goals, marked individuell; the editor is closed.
    await expect(row.getByTestId('cmp.goals.badge')).toHaveText('individuell');
    await expect(row.getByTestId('ge.editor')).toHaveCount(0);
    await expect(row.getByTestId('cmp.goal.text')).toHaveText([REWORDED, GOALS[2]!]);

    // Live on his open self-reflection: two goals, the unchanged one still rated sehr gut, the reworded one unrated with the hint.
    await expect(w.jonas.getByTestId('rf.individual')).toHaveText('individuell');
    await expect(w.jonas.getByTestId('rf.goal.text')).toHaveText([`1. ${REWORDED}`, `2. ${GOALS[2]}`]);
    const goal = (i: number) => w.jonas.getByTestId('rf.goal').nth(i);
    await expect(goal(1).getByTestId(level(GoalLevel.GOAL_LEVEL_VERY_GOOD))).toHaveAttribute('aria-pressed', 'true');
    await expect(goal(0).locator('[aria-pressed="true"]')).toHaveCount(0);
    await expect(goal(0).getByTestId('rf.goal.rerate')).toHaveText('Neue Lernziele: bitte neu einschätzen.');
    await expect(goal(1).getByTestId('rf.goal.rerate')).toHaveCount(0);
    await shot('UJ-16.S28', 'SelfReflection', w.jonas);

    // Jonas and his mother are told once, Lukas (the caller and Jonas' coach) not; Nora's sheet keeps the module's goals.
    await server.quiesce();

    const jonasNotices = fresh(await notices(w.jonas, server), jonasBefore);
    expect(jonasNotices).toEqual(['Lukas Meier hat deine Lernziele in «Holzwerkstatt II» angepasst.']);
    expect(fresh(await notices(cornelia, server), motherBefore)).toEqual([
      "Lukas Meier hat Jonas' Lernziele in «Holzwerkstatt II» angepasst.",
    ]);
    expect(await notices(w.lukas, server)).toEqual(lukasBefore);
    const nora = await sheetOf(w.lukas, w.offering, NORA.name);
    await expect(nora.getByTestId('cmp.goals.badge')).toHaveCount(0);
    await expect(nora.getByTestId('cmp.goal.text')).toHaveText(GOALS);

    // A reload keeps it.
    await w.jonas.reload();
    await expect(w.jonas.getByTestId('rf.goal.text')).toHaveText([`1. ${REWORDED}`, `2. ${GOALS[2]}`]);
  });

  test('16 goals and a goal of 201 characters are refused in the editor: nothing is saved, the input stays and nobody is told @UJ-16.E16', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const before = await notices(w.jonas, server);
    const row = await sheetOf(w.lukas, w.offering, JONAS.name);
    await row.getByTestId('cmp.goals.edit').click();
    const lines = row.getByTestId('ge.input');
    await expect(lines).toHaveCount(3);

    // 16 goals.
    for (let i = 3; i < 16; i++) {
      await row.getByTestId('ge.add').click();
      await lines.nth(i).fill(`Ziel ${i + 1}`);
    }
    await row.getByTestId('ge.save').click();
    await expect(row.getByTestId('ge.error.count')).toHaveText('Höchstens 15 Lernziele.');
    await expect(lines).toHaveCount(16);
    await expect(lines.nth(15)).toHaveValue('Ziel 16');

    // 15 goals, one of 201 characters.
    await row.getByTestId('ge.remove').nth(15).click();
    const long = 'ä'.repeat(201);
    await lines.nth(7).fill(long);
    await row.getByTestId('ge.save').click();
    await expect(row.getByTestId('ge.error.count')).toHaveCount(0);
    await expect(row.getByTestId('ge.line').nth(7)).toContainText('Höchstens 200 Zeichen.');
    await expect(row.getByTestId('ge.line').nth(6)).not.toContainText('Höchstens 200 Zeichen.');
    await expect(lines.nth(7)).toHaveValue(long);
    await expect(lines).toHaveCount(15);
    await shot('UJ-16.E16', 'TeacherModule', w.lukas);

    // Nothing was saved or told, also after a reload; Jonas sees the module's goals.
    await server.quiesce();
    expect(await notices(w.jonas, server)).toEqual(before);
    const again = await sheetOf(w.lukas, w.offering, JONAS.name);
    await expect(again.getByTestId('cmp.goals.badge')).toHaveCount(0);
    await expect(again.getByTestId('cmp.goal.text')).toHaveText(GOALS);
  });

  test('a module goal reworded in ModuleEdit changes Nora and leaves Jonas, who has individual goals, as he was @UJ-16.E17', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    expect(await setGoals(w.lukas, server, w.enrolments.jonas, [REWORDED, GOALS[2]!])).toBe(0);
    await rate(w.nora, w.enrolments.nora, [
      GoalLevel.GOAL_LEVEL_UNSPECIFIED,
      GoalLevel.GOAL_LEVEL_UNSPECIFIED,
      GoalLevel.GOAL_LEVEL_GOOD,
    ]);

    // Lukas rewords the module goal *Ich kann sicher sägen und feilen.*
    await w.lukas.getByTestId('shell.nav.modules').click();
    await w.lukas
      .getByTestId('modules.card')
      .filter({ has: w.lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) })
      .getByTestId('modules.card.edit')
      .click();
    await expect(w.lukas.getByTestId('moduleEdit.title')).toHaveValue('Holzwerkstatt II');
    await w.lukas.getByTestId('moduleEdit.about').click();
    await w.lukas.getByTestId('moduleEdit.goal.text').nth(2).fill('Ich kann sicher sägen.');
    await w.lukas.getByTestId('moduleEdit.save').click();
    await expect(w.lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await shot('UJ-16.E17', 'ModuleEdit', w.lukas);

    // Nora's self-reflection shows the reworded goal with her rating gut; Jonas' goals did not move.
    await w.nora.reload();
    await expect(w.nora.getByTestId('rf.goal.text')).toHaveText(
      [GOALS[0]!, GOALS[1]!, 'Ich kann sicher sägen.'].map((t, i) => `${i + 1}. ${t}`),
    );
    await expect(w.nora.getByTestId('rf.goal').nth(2).getByTestId(level(GoalLevel.GOAL_LEVEL_GOOD))).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    const nora = await sheetOf(w.lukas, w.offering, NORA.name);
    await expect(nora.getByTestId('cmp.goal.text')).toHaveText([GOALS[0]!, GOALS[1]!, 'Ich kann sicher sägen.']);
    await expect(nora.getByTestId('cmp.goal.self')).toHaveText(['Selbsteinschätzung: gut']);
    await shot('UJ-16.E17', 'TeacherModule', w.lukas);
    const jonas = await sheetOf(w.lukas, w.offering, JONAS.name);
    await expect(jonas.getByTestId('cmp.goal.text')).toHaveText([REWORDED, GOALS[2]!]);
    await expect(jonas.getByTestId('cmp.goals.badge')).toHaveText('individuell');
    await w.jonas.goto(`/plan/reflection/${w.enrolments.jonas}`);
    await expect(w.jonas.getByTestId('rf.goal.text')).toHaveText([`1. ${REWORDED}`, `2. ${GOALS[2]}`]);
    await shot('UJ-16.E17', 'SelfReflection', w.jonas);
  });

  test('the school admin resets Jonas to the module goals: no individuell, the rating of the goal worded the same is kept, Jonas, his mother and his coach are told @UJ-16.E18', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const cornelia = await guardian(newPage, server, mail, 'cornelia.flury@example.ch');
    await rate(w.jonas, w.enrolments.jonas, [
      GoalLevel.GOAL_LEVEL_PRACTISING,
      GoalLevel.GOAL_LEVEL_GOOD,
      GoalLevel.GOAL_LEVEL_VERY_GOOD,
    ]);
    expect(await setGoals(w.lukas, server, w.enrolments.jonas, [REWORDED, GOALS[2]!])).toBe(0);
    await server.quiesce();
    const [jonasBefore, motherBefore, lukasBefore, karinBefore] = await Promise.all([
      notices(w.jonas, server),
      notices(cornelia, server),
      notices(w.lukas, server),
      notices(w.office, server),
    ]);
    await expect(w.jonas.getByTestId('rf.individual')).toBeVisible();

    const row = await sheetOf(w.office, w.offering, JONAS.name);
    await row.getByTestId('cmp.goals.edit').click();
    await shot('UJ-16.E18', 'TeacherModule', w.office);
    await row.getByTestId('ge.reset').click();
    await expect(row.getByTestId('cmp.goals.badge')).toHaveCount(0);
    await expect(row.getByTestId('cmp.goal.text')).toHaveText(GOALS);

    // Live: the three module goals, no marker; the rating of *sägen und feilen* is kept, the two others are unrated.
    await expect(w.jonas.getByTestId('rf.individual')).toHaveCount(0);
    await expect(w.jonas.getByTestId('rf.goal.text')).toHaveText(GOALS.map((t, i) => `${i + 1}. ${t}`));
    const goal = (i: number) => w.jonas.getByTestId('rf.goal').nth(i);
    await expect(goal(2).getByTestId(level(GoalLevel.GOAL_LEVEL_VERY_GOOD))).toHaveAttribute('aria-pressed', 'true');
    await expect(goal(0).locator('[aria-pressed="true"]')).toHaveCount(0);
    await expect(goal(1).locator('[aria-pressed="true"]')).toHaveCount(0);
    await shot('UJ-16.E18', 'SelfReflection', w.jonas);

    // Told once each: Jonas, his mother and his coach Lukas; the school admin, who reset them, is not.
    await server.quiesce();

    expect(fresh(await notices(w.jonas, server), jonasBefore)).toEqual([
      'Karin Tobler hat deine Lernziele in «Holzwerkstatt II» auf die Modulziele zurückgesetzt.',
    ]);
    expect(fresh(await notices(cornelia, server), motherBefore)).toEqual([
      "Karin Tobler hat Jonas' Lernziele in «Holzwerkstatt II» auf die Modulziele zurückgesetzt.",
    ]);
    expect(fresh(await notices(w.lukas, server), lukasBefore)).toEqual([
      "Karin Tobler hat Jonas' Lernziele in «Holzwerkstatt II» auf die Modulziele zurückgesetzt.",
    ]);
    expect(await notices(w.office, server)).toEqual(karinBefore);
  });

  test('Lukas sets goals for Yara, a coachee of Petra Lang: Yara, her mother and Petra Lang are told, and Petra Lang, who does not teach it, is refused @UJ-16.E19', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await world(server, mail, newPage);
    const yara = await guardian(
      newPage,
      server,
      mail,
      seed.roster.students.find((s) => s.name === 'Yara Sommer')!.email,
    );
    const jasmin = await guardian(newPage, server, mail, 'jasmin.sommer@example.ch');
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    const [yaraBefore, jasminBefore, petraBefore, lukasBefore] = await Promise.all([
      notices(yara, server),
      notices(jasmin, server),
      notices(petra, server),
      notices(w.lukas, server),
    ]);

    const row = await sheetOf(w.lukas, w.offering, 'Yara Sommer');
    await row.getByTestId('cmp.goals.edit').click();
    await row.getByTestId('ge.remove').first().click();
    // The remaining lines are drawn before the second goal is reworded (fill selects the text that is on the screen).
    await expect(row.getByTestId('ge.input')).toHaveCount(2);
    await expect(row.getByTestId('ge.input').first()).toHaveValue(GOALS[1]!);
    await row.getByTestId('ge.input').first().fill(REWORDED);
    await row.getByTestId('ge.save').click();
    await expect(row.getByTestId('cmp.goals.badge')).toHaveText('individuell');
    await shot('UJ-16.E19', 'TeacherModule', w.lukas);

    await server.quiesce();

    expect(fresh(await notices(yara, server), yaraBefore)).toEqual([
      'Lukas Meier hat deine Lernziele in «Holzwerkstatt II» angepasst.',
    ]);
    expect(fresh(await notices(jasmin, server), jasminBefore)).toEqual([
      'Lukas Meier hat Yaras Lernziele in «Holzwerkstatt II» angepasst.',
    ]);
    expect(fresh(await notices(petra, server), petraBefore)).toEqual([
      'Lukas Meier hat Yaras Lernziele in «Holzwerkstatt II» angepasst.',
    ]);
    expect(await notices(w.lukas, server)).toEqual(lukasBefore);

    // Petra Lang is a teacher but not of this offering, and Yara's coach is no more than that: PERMISSION_DENIED, nothing changes.
    const petraAfter = await notices(petra, server);
    expect(await setGoals(petra, server, w.enrolments.yara, ['Fremdes Ziel.'])).toBe(GrpcStatus.PERMISSION_DENIED);
    await server.quiesce();
    expect(await notices(petra, server)).toEqual(petraAfter);
    const again = await sheetOf(w.lukas, w.offering, 'Yara Sommer');
    await expect(again.getByTestId('cmp.goal.text')).toHaveText([REWORDED, GOALS[2]!]);
  });
});
