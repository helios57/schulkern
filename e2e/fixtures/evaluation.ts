import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { EvaluationServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { withRpc } from './catalog';
import type { Server } from './harness';
import { signIn, useSession } from './login';
import type { Mail } from './mail';
import { JOURNEY_DAY } from './planner';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { createModule, epochOf, moduleId, moveWindow, offer } from './warnings';
import { enrolAllFor, studentIds } from './week';

/**
 * What follows the completions of an epoch (slice 2F.10; UJ-16.S52, S55, E45, UJ-15.S46, E32): Lukas Meier's coachees Finn Gerber and Tim
 * Aebi in *Holzwerkstatt II*, *Lernzeit* and *Klassenrat* (his) and *Deutsch: Rechtschreibung* (Petra Lang). Saving Epoch 2 on the
 * day of the journey queues the reminders and the notice of its days, as in slice 2F.8.
 */
const evaluation = EvaluationServiceDefinition;

const student = (name: string) => seed.roster.students.find((s) => s.name === name)!;
export const FINN = student('Finn Gerber');
export const TIM = student('Tim Aebi');

/** The days of the jobs after Epoch 2 with the school's defaults: the closing week ends on 2026-12-18, Epoch 3 starts on 2027-01-04. */
export const FIRST_REMINDER = '2026-12-25T06:00:00+01:00';
export const THIRD_REMINDER = '2026-12-28T06:00:00+01:00';
export const EPOCH3_FIRST_DAY = '2027-01-04T06:00:00+01:00';
export const SECOND_REMINDER = '2027-01-08T06:00:00+01:00';

export interface FinnsWorld {
  epoch: string;
  holz: string;
  rat: string;
  recht: string;
  ids: Map<string, string>;
}

/** The world on the day of the journey: the page is the school admin's. */
export async function finnsWorld(server: Server, office: Page): Promise<FinnsWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  return withRpc(office, server, async (admin) => {
    const epochId = (await epochOf(admin, 2)).id;
    const at = (weekday: number, first: number, last: number) => ({
      epochId,
      weekday,
      firstWindow: first,
      lastWindow: last,
    });
    const holz = await offer(admin, await moduleId(admin, 'Holzwerkstatt II'), 'Lukas Meier', at(2, 4, 5));
    const recht = await offer(admin, await moduleId(admin, 'Deutsch: Rechtschreibung'), 'Petra Lang', at(5, 1, 1));
    const study = await createModule(admin, 'Lernzeit', '', ModuleKind.MODULE_KIND_STUDY_TIME, 0);
    const time = await offer(admin, study, 'Lukas Meier', at(2, 3, 3));
    const council = await createModule(admin, 'Klassenrat', '', ModuleKind.MODULE_KIND_GUIDED, 10);
    const rat = await offer(admin, council, 'Lukas Meier', at(5, 2, 2));
    const ids = await studentIds(admin);
    const both = [ids.get(FINN.name)!, ids.get(TIM.name)!];
    await enrolAllFor(
      admin,
      [holz, recht, time, rat].flatMap((o) => both.map((s) => [s, o] as const)),
    );
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    return { epoch: epochId, holz, rat, recht, ids };
  });
}

/** Sets the clock and lets the due jobs run and the outbox drain. */
export async function onTheDay(server: Server, instant: string): Promise<void> {
  await server.clock.set(instant);
  await server.quiesce();
}

/** A page of a person who signs in on the day of the clock (a session of an earlier month is over). */
export async function signedIn(newPage: () => Promise<Page>, server: Server, mail: Mail, email: string): Promise<Page> {
  const page = await newPage();
  await signIn(page, server, mail, email);
  return page;
}

/** What a raw call answers the person of the page: `<code>:<message>` of a refusal, undefined when it went through. */
export function answerOf(
  page: Page,
  server: Server,
  call: (rpc: RawRpc) => Promise<unknown>,
): Promise<string | undefined> {
  return withRpc(page, server, async (rpc) => {
    try {
      await call(rpc);
      return undefined;
    } catch (e) {
      const { code, message } = e as { code: number; message: string };
      return `${code}:${message}`;
    }
  });
}

export const INVALID_ARGUMENT = 3;
export const PERMISSION_DENIED = 7;
export const FAILED_PRECONDITION = 9;

/** NotifyParents as the person of the page. */
export const notifyParents = (page: Page, server: Server, studentId: string, epochId: string) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(evaluation, evaluation.methods.notifyParents, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId,
      }),
    ),
  );

/** SaveCompletionReminders as the person of the page. */
export const saveReminders = (
  page: Page,
  server: Server,
  reminders: { count: number; firstDays: number; secondDays: number; thirdDays: number },
) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(evaluation, evaluation.methods.saveCompletionReminders, {
        idempotencyKey: crypto.randomUUID(),
        reminders,
      }),
    ),
  );
