import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ChoreServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/chores';
import { expect, test } from '../../fixtures';
import { signIn } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { codeOf, noticeCount } from '../../fixtures/weekplans';

// UJ-19.S21: every teacher reads the chore lists of every class, read-only (slice 1D.15, core; ADR-27, *Every
// teacher reads every student's school data*). The class teacher keeps the chores; a teacher without that class reads
// them and every change she tries is refused at the server, so nothing is stored and nobody is told. There is no
// chore screen yet (board ChoreList), so the step runs over the raw RPC client and checks the page after sign-in.

const chores = ChoreServiceDefinition;
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const DANIEL = staff('Daniel Ryser');
const RUTH = staff('Ruth Ammann');
const CLASS = '5./6. Klasse';
const STUDENT = seed.roster.students.find((s) => s.name === 'Simon Eggenberger')!;
const TAFEL = 'Tafel putzen';
const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const WEEK_39 = day(2026, 9, 21);
const WEEK_40 = day(2026, 9, 28);

type Methods = typeof chores.methods;

/** A raw call of ChoreService over the socket of a person; unset fields are empty. */
function call<M extends keyof Methods>(
  rpc: RawRpc,
  method: M,
  request: Parameters<Methods[M]['requestType']['fromPartial']>[0],
): Promise<ReturnType<Methods[M]['responseType']['fromPartial']>> {
  const m = chores.methods[method];
  return firstValueFrom(
    rpc.transport.request(chores, m, (m.requestType.fromPartial as (o: typeof request) => object)(request) as never),
  ) as never;
}

const key = () => crypto.randomUUID();

test.describe('UJ-19 every teacher reads the chore lists', () => {
  test('Ruth Ammann reads the chores of 5./6. Klasse and every change is refused @UJ-19.S21', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-10-06T08:00:00+02:00');
    const [daniel, ruth] = await Promise.all([newPage(), newPage()]);
    await Promise.all([signIn(daniel, server, mail, DANIEL.email), signIn(ruth, server, mail, RUTH.email)]);

    // Daniel Ryser keeps Tafel putzen, assigns Simon for weeks 39 and 40 and checks week 39 nicht erledigt.
    const own = await rawRpc(daniel.request, server.url);
    let classId: string;
    try {
      const mine = (await call(own, 'listChoreClasses', {})).classes.find((c) => c.name === CLASS)!;
      expect(mine.editable).toBe(true);
      classId = mine.classId;
      const added = await call(own, 'addChore', { idempotencyKey: key(), classId, name: TAFEL });
      const simon = (await call(own, 'getClassChores', { classId })).students.find(
        (s) => `${s.firstName} ${s.lastName}` === STUDENT.name,
      )!;
      const assigned = await call(own, 'assignChore', {
        idempotencyKey: key(),
        choreId: added.chore!.id,
        studentId: simon.studentId,
        firstWeek: WEEK_39,
        lastWeek: WEEK_40,
      });
      await call(own, 'setChoreCheck', {
        idempotencyKey: key(),
        assignmentId: assigned.assignmentId,
        weekStart: WEEK_39,
        done: false,
      });
    } finally {
      own.close();
    }
    await server.quiesce();
    const before = { daniel: await noticeCount(daniel, server), ruth: await noticeCount(ruth, server) };

    const rpc = await rawRpc(ruth.request, server.url);
    try {
      // Every class of the school year, none of them editable for her.
      const classes = (await call(rpc, 'listChoreClasses', {})).classes;
      expect(classes.map((c) => c.name)).toContain(CLASS);
      expect(classes.length).toBeGreaterThan(1);
      expect(classes.filter((c) => c.editable)).toEqual([]);

      const view = await call(rpc, 'getClassChores', { classId });
      expect(view.editable).toBe(false);
      expect(view.chores.map((c) => c.name)).toEqual([TAFEL]);
      const simon = view.students.find((s) => `${s.firstName} ${s.lastName}` === STUDENT.name)!;
      expect(simon.notDone).toBe(1);
      expect(simon.assignments).toHaveLength(1);
      expect(simon.assignments[0]!.choreName).toBe(TAFEL);
      expect(simon.assignments[0]!.checks.map((c) => c.done)).toEqual([false]);
      expect(view.students.filter((s) => s.assignments.length > 0)).toHaveLength(1);

      const pdf = await call(rpc, 'exportChoreGrid', { classId, firstWeek: WEEK_39, lastWeek: WEEK_40 });
      expect(new TextDecoder().decode(pdf.pdf.slice(0, 5))).toBe('%PDF-');

      // Every change stays with the class teacher and the school admin.
      const denied = GrpcStatus.PERMISSION_DENIED;
      expect(await codeOf(call(rpc, 'addChore', { idempotencyKey: key(), classId, name: 'Pflanzen giessen' }))).toBe(
        denied,
      );
      expect(
        await codeOf(
          call(rpc, 'assignChore', {
            idempotencyKey: key(),
            choreId: view.chores[0]!.id,
            studentId: simon.studentId,
            firstWeek: WEEK_39,
            lastWeek: WEEK_39,
          }),
        ),
      ).toBe(denied);
      expect(
        await codeOf(
          call(rpc, 'setChoreCheck', {
            idempotencyKey: key(),
            assignmentId: simon.assignments[0]!.id,
            weekStart: WEEK_39,
            done: true,
          }),
        ),
      ).toBe(denied);
      expect(await codeOf(call(rpc, 'removeChore', { idempotencyKey: key(), choreId: view.chores[0]!.id }))).toBe(
        denied,
      );

      // Nothing was stored.
      const after = await call(rpc, 'getClassChores', { classId });
      expect(after.chores.map((c) => c.name)).toEqual([TAFEL]);
      expect(after.students.find((s) => s.studentId === simon.studentId)!.notDone).toBe(1);
    } finally {
      rpc.close();
    }

    // Nobody is told.
    await server.quiesce();
    expect({ daniel: await noticeCount(daniel, server), ruth: await noticeCount(ruth, server) }).toEqual(before);
    await shot('UJ-19.S21', 'Home', ruth);
  });
});
