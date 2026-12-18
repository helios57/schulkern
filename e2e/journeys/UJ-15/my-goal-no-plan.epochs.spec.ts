import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CompletionServiceDefinition,
  type MyGoal,
  type PlanReflections,
  type TimeLog,
} from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { seed } from '../../fixtures/seed';
import { epochIdOf } from '../../fixtures/warnings';
import { guardianAccepts, studentIds } from '../../fixtures/week';
import { PETRA, codeOf, noticeCount } from '../../fixtures/weekplans';

// UJ-15.E21, E24, E25 (slice 2F.6, feature epochs, boards MyWeek, SelfReflection and SelfModule; REQ-CUST-ACAD-037, -024, -025): a
// guardian writes the goal, the answers of a week and the time of a self module for a child without a login. The goal makes the draft
// plan of a child who has none; the coach, the school admin and (read-only) every teacher see all three; every guardian writes, and nobody gets a notice.

const completions = CompletionServiceDefinition;
const plans = PlanServiceDefinition;
const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const GOAL = 'Jeden Tag ein Buch anschauen.';

/** One raw call of the person of a page. */
async function call<T>(
  page: Page,
  server: Server,
  run: (rpc: Awaited<ReturnType<typeof rawRpc>>) => Promise<T>,
): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await run(rpc);
  } finally {
    rpc.close();
  }
}

const goalOf = (page: Page, server: Server, student: string, epoch: string): Promise<MyGoal> =>
  call(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(completions, completions.methods.getMyGoal, { studentId: student, epochId: epoch }),
        )
      ).goal!,
  );

const reflectionsOf = (page: Page, server: Server, student: string): Promise<PlanReflections> =>
  call(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(completions, completions.methods.getPlanReflections, {
            studentId: student,
            epochId: '',
          }),
        )
      ).reflections!,
  );

const logOf = (page: Page, server: Server, selfModule: string): Promise<TimeLog> =>
  call(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(completions, completions.methods.getTimeLog, { selfModuleId: selfModule }),
        )
      ).log!,
  );

/** The ID of a student of the roster, read by the school admin. */
const idOf = (office: Page, server: Server, name: string): Promise<string> =>
  call(office, server, async (rpc) => (await studentIds(rpc)).get(name)!);

/** A person signs in on a new page. */
async function signedIn(
  newPage: () => Promise<Page>,
  server: Server,
  mail: Mail,
  email: string,
  staffMember = false,
): Promise<Page> {
  const page = await newPage();
  if (staffMember) await signIn(page, server, mail, email);
  else await signInByLink(page, server, mail, email);
  return page;
}

test.describe('UJ-15 the goal, the reflections and the time log of a child without a login', () => {
  test('Daniela writes Ben’s goal: a draft plan with only the goal is made, Marco, Miriam Hofer and the office see it, Nora is denied, nobody is told @UJ-15.E21 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-11-02T08:00:00+01:00');
    await server.quiesce();
    await useSession(page, 'karin');
    const daniela = await signedIn(newPage, server, mail, guardian('Daniela Aeschlimann').email);
    const marco = await signedIn(newPage, server, mail, guardian('Marco Aeschlimann').email);
    const miriam = await signedIn(newPage, server, mail, staff('Miriam Hofer').email, true);
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    const ben = await idOf(page, server, 'Ben Aeschlimann');
    const epoch = await epochIdOf(page, server, 2);
    const people = [daniela, marco, miriam, page];
    const before = await Promise.all(people.map((p) => noticeCount(p, server)));

    // Ben has no plan: Miriam Hofer's view of him has no goal yet.
    await miriam.goto(`/coachees?student=${ben}&epoch=${epoch}`);
    await expect(miriam.getByTestId('coach.notes.goal')).toHaveText('Noch kein Ziel.');

    // Daniela opens Ben's week and the field saves as she types.
    await daniela.goto('/');
    await expect(daniela.getByTestId('week.title')).toHaveText('Woche von Ben');
    await expect(daniela.getByTestId('goal.status')).toHaveText('Jede Änderung wird sofort gespeichert.');
    await daniela.getByTestId('goal.input').fill(GOAL);
    await expect(daniela.getByTestId('goal.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.E21', 'MyWeek', daniela);
    await daniela.reload();
    await expect(daniela.getByTestId('goal.input')).toHaveValue(GOAL);

    // Miriam Hofer sees it live, Marco, the other guardian, has the same goal.
    await expect(miriam.getByTestId('coach.notes.goal')).toHaveText(GOAL);
    await marco.goto('/');
    await expect(marco.getByTestId('goal.input')).toHaveValue(GOAL);

    // The plan is a draft that holds only the goal; the school admin reads both.
    const plan = await call(
      page,
      server,
      async (rpc) =>
        (await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId: ben, epochId: epoch })))
          .plan!,
    );
    expect(plan.state).toBe(PlanState.PLAN_STATE_DRAFT);
    expect(plan.enrolments).toHaveLength(0);
    const seen = await goalOf(page, server, ben, epoch);
    expect(seen.goal).toBe(GOAL);
    expect(seen.canEdit).toBe(false);
    expect((await goalOf(miriam, server, ben, epoch)).goal).toBe(GOAL);

    // Nora is not Ben's family: PERMISSION_DENIED, and no data.
    expect(
      await call(nora, server, (rpc) =>
        codeOf(
          firstValueFrom(
            rpc.transport.request(completions, completions.methods.getMyGoal, { studentId: ben, epochId: epoch }),
          ),
        ),
      ),
    ).toBe(GrpcStatus.PERMISSION_DENIED);

    // Nobody got a notice: neither the guardians, nor the coach, nor the office.
    await server.quiesce();
    expect(await Promise.all(people.map((p) => noticeCount(p, server)))).toEqual(before);
  });

  test('Reto answers the three questions of the week for Mael: saved as he types, Sandra writes one too and Reto sees it live, the office reads them, nobody is told @UJ-15.E24', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-11-13T09:00:00+01:00');
    await server.quiesce();
    await useSession(page, 'karin');
    const retoPage = await newPage();
    await guardianAccepts(page, retoPage, server, mail, guardian('Reto Wyss'));
    const [sandra, petra] = await Promise.all([
      signedIn(newPage, server, mail, guardian('Sandra Wyss').email),
      signedIn(newPage, server, mail, PETRA.email, true),
    ]);
    const mael = await idOf(page, server, 'Mael Wyss');
    const people = [retoPage, sandra, page];
    const before = await Promise.all(people.map((p) => noticeCount(p, server)));

    await sandra.goto(`/plan/reflections?student=${mael}`);
    await expect(sandra.getByTestId('nt.week.card')).toContainText('09.–13.11.');
    await expect(sandra.getByTestId('nt.answer.1')).toHaveValue('');

    // Reto's page is Mael's: the three answers are saved as he types.
    await retoPage.goto(`/plan/reflections?student=${mael}`);
    await expect(retoPage.getByTestId('nt.status')).toHaveText('Jede Änderung wird sofort gespeichert.');
    await expect(retoPage.getByTestId('nt.week.card')).toContainText('09.–13.11.');
    await retoPage.getByTestId('nt.answer.1').fill('Das Vogelhaus ausgemessen.');
    await expect(retoPage.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await retoPage.getByTestId('nt.answer.2').fill('Das Sägen.');
    await retoPage.getByTestId('nt.answer.3').fill('Die Teile verleimen.');
    await expect(retoPage.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.E24', 'SelfReflection', retoPage);

    // Sandra, a guardian of the child in the other household, sees the answers live and rewrites the second one; Reto sees it live.
    await expect(sandra.getByTestId('nt.answer.1')).toHaveValue('Das Vogelhaus ausgemessen.');
    await expect(sandra.getByTestId('nt.answer.3')).toHaveValue('Die Teile verleimen.');
    await expect(sandra.getByTestId('nt.status')).toHaveText('Jede Änderung wird sofort gespeichert.');
    await sandra.getByTestId('nt.answer.2').fill('Das Sägen und Schleifen.');
    await expect(sandra.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.E24', 'SelfReflection', sandra);
    await expect(retoPage.getByTestId('nt.answer.2')).toHaveValue('Das Sägen und Schleifen.');

    // The school admin and Petra Lang (a teacher) read the answers without being able to write.
    for (const reader of [page, petra]) {
      const read = await reflectionsOf(reader, server, mael);
      expect(read.canEdit).toBe(false);
      const week = read.weeks.find((w) => w.filled)!;
      expect(week.answers).toEqual(['Das Vogelhaus ausgemessen.', 'Das Sägen und Schleifen.', 'Die Teile verleimen.']);
    }

    await server.quiesce();
    expect(await Promise.all(people.map((p) => noticeCount(p, server)))).toEqual(before);
  });

  test('Reto logs 30 minutes for Mael’s approved Vogelhaus bauen: Sandra logs time too and Reto sees it live, the office and Petra Lang read it, nobody is told @UJ-15.E25', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const first = await newPage();
    await guardianAccepts(page, first, server, mail, guardian('Reto Wyss'));
    const mael = await idOf(page, server, 'Mael Wyss');
    const id = await proposeSelf(first, server, { title: 'Vogelhaus bauen', tenths: 10 }, mael);
    await decideSelf(lukas, server, id, true);

    // Friday 2026-11-13: everybody signs in again.
    await server.clock.set('2026-11-13T09:00:00+01:00');
    await server.quiesce();
    const retoPage = await signedIn(newPage, server, mail, guardian('Reto Wyss').email);
    const [sandra, petra] = await Promise.all([
      signedIn(newPage, server, mail, guardian('Sandra Wyss').email),
      signedIn(newPage, server, mail, PETRA.email, true),
    ]);
    const people = [retoPage, sandra, lukas, page];
    const before = await Promise.all(people.map((p) => noticeCount(p, server)));

    await sandra.goto(`/plan/self-module/${id}`);
    await expect(sandra.getByTestId('tl.empty')).toHaveText('Noch keine Einträge.');
    await retoPage.goto(`/plan/self-module/${id}`);
    await retoPage.getByTestId('tl.day').fill('2026-11-13');
    await retoPage.getByTestId('tl.minutes').fill('30');
    await retoPage.getByTestId('tl.note').fill('Nistkasten gesägt');
    await retoPage.getByTestId('tl.save').click();
    await expect(retoPage.getByTestId('tl.entry')).toHaveCount(1);
    await expect(retoPage.getByTestId('tl.summary')).toContainText('Diese Woche 30 min');
    await shot('UJ-15.E25', 'SelfModule', retoPage);

    // Sandra sees the entry live and logs 20 minutes herself; Reto sees hers live.
    await expect(sandra.getByTestId('tl.entry.note')).toHaveText(['Nistkasten gesägt']);
    await expect(sandra.getByTestId('tl.summary')).toContainText('Diese Woche 30 min');
    await sandra.getByTestId('tl.day').fill('2026-11-12');
    await sandra.getByTestId('tl.minutes').fill('20');
    await sandra.getByTestId('tl.note').fill('Dach gedeckt');
    await sandra.getByTestId('tl.save').click();
    await expect(sandra.getByTestId('tl.entry')).toHaveCount(2);
    await shot('UJ-15.E25', 'SelfModule', sandra);
    await expect(retoPage.getByTestId('tl.entry')).toHaveCount(2);
    await expect(retoPage.getByTestId('tl.summary')).toContainText('Diese Woche 50 min');

    // The office, Mael's coach and Petra Lang (not his coach) read the log, read-only.
    for (const reader of [page, lukas, petra]) {
      const log = await logOf(reader, server, id);
      expect(log.entries.map((e) => `${e.minutes}:${e.note}`)).toEqual(['30:Nistkasten gesägt', '20:Dach gedeckt']);
      expect(log.canEdit).toBe(false);
    }

    await server.quiesce();
    expect(await Promise.all(people.map((p) => noticeCount(p, server)))).toEqual(before);
  });
});
