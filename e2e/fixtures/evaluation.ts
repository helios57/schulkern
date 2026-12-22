import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import {
  EvaluationServiceDefinition,
  LevelEvaluationMode,
} from '../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { withRpc } from './catalog';
import { setUpLevels } from './grids';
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
export const ABORTED = 10;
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

/** SaveCompletionReminders as the person of the page, for a school that set none (version 0). */
export const saveReminders = (
  page: Page,
  server: Server,
  reminders: { count: number; firstDays: number; secondDays: number; thirdDays: number },
) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(evaluation, evaluation.methods.saveCompletionReminders, {
        idempotencyKey: crypto.randomUUID(),
        reminders: { ...reminders, rowVersion: 0n },
      }),
    ),
  );

/** The evaluations of UJ-17.S89, by the name of the level (slice 2F.12). */
export const EVALUATIONS = {
  Spielgruppe: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK,
  Kindergarten: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK,
  Unterstufe: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK,
  Mittelstufe: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT,
} as const;

/** Sets the evaluation of levels by name as the school admin; the others stay. */
export async function setEvaluations(rpc: RawRpc, modes: Record<string, LevelEvaluationMode>): Promise<void> {
  const all = await firstValueFrom(rpc.transport.request(evaluation, evaluation.methods.listLevelEvaluations, {}));
  await firstValueFrom(
    rpc.transport.request(evaluation, evaluation.methods.saveLevelEvaluation, {
      idempotencyKey: crypto.randomUUID(),
      levels: all.levels.filter((l) => l.name in modes).map((l) => ({ ...l, mode: modes[l.name]! })),
      opened: [],
    }),
  );
}

/** SaveLevelEvaluation of one level as the person of the page. */
export const saveLevel = (page: Page, server: Server, levelId: string, mode: LevelEvaluationMode) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(evaluation, evaluation.methods.saveLevelEvaluation, {
        idempotencyKey: crypto.randomUUID(),
        levels: [{ levelId, name: '', mode }],
        opened: [],
      }),
    ),
  );

/** SaveOfferingFeedback as the person of the page, for texts nobody wrote yet (version 0). */
export const saveFeedback = (
  page: Page,
  server: Server,
  offeringId: string,
  generalText: string | undefined,
  entries: { studentId: string; text: string }[] = [],
) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(evaluation, evaluation.methods.saveOfferingFeedback, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        generalText,
        generalVersion: 0n,
        entries: entries.map((e) => ({ ...e, rowVersion: 0n })),
      }),
    ),
  );

/** GetOfferingFeedback and GetStudentFeedback as the person of the page. */
export const readFeedback = (page: Page, server: Server, offeringId: string) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(rpc.transport.request(evaluation, evaluation.methods.getOfferingFeedback, { offeringId })),
  );
export const readStudentFeedback = (page: Page, server: Server, studentId: string, epochId: string) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(rpc.transport.request(evaluation, evaluation.methods.getStudentFeedback, { studentId, epochId })),
  );

const staffMail = (name: string) => seed.roster.staff.find((s) => s.name === name)!.email;
export const RUTH = staffMail('Ruth Ammann');
export const RYSER = staffMail('Daniel Ryser');
export const MIRIAM = staffMail('Miriam Hofer');
export const JULIA = student('Julia Widmer');
export const KATRIN = seed.roster.guardians.find((g) => g.name === 'Katrin Widmer')!;
export const THEATER = 'Theater Mittelstufe';

export interface TheaterWorld {
  /** Epoch 2, the module and its offering by Ruth Ammann (Thu W4–W5) with Julia Widmer, Levin and Ben Kaufmann (*Mittelstufe*). */
  epoch: string;
  module: string;
  offering: string;
  ids: Map<string, string>;
}

/** The levels and evaluations of UJ-17.S89 and Ruth Ammann's *Theater Mittelstufe*, on the day of the journey as the school admin. */
export async function theaterWorld(
  server: Server,
  office: Page,
  more?: (admin: RawRpc, w: TheaterWorld) => Promise<void>,
): Promise<TheaterWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  return withRpc(office, server, async (admin) => {
    await setUpLevels(admin);
    await setEvaluations(admin, EVALUATIONS);
    const epoch = (await epochOf(admin, 2)).id;
    const module = await createModule(admin, THEATER, 'Theater', ModuleKind.MODULE_KIND_GUIDED, 20);
    const offering = await offer(admin, module, 'Ruth Ammann', {
      epochId: epoch,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 5,
    });
    const ids = await studentIds(admin);
    await enrolAllFor(
      admin,
      [JULIA.name, 'Levin Kaufmann', 'Ben Kaufmann'].map((n) => [ids.get(n)!, offering] as const),
    );
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    const w = { epoch, module, offering, ids };
    await more?.(admin, w);
    return w;
  });
}

/** The ID of the running school year, as the epochs name it. */
export async function schoolYearOf(rpc: RawRpc): Promise<string> {
  const svc = CatalogServiceDefinition;
  return (await firstValueFrom(rpc.transport.request(svc, svc.methods.listEpochs, { yearId: '' }))).yearId;
}

/** SaveYearSummary as the person of the page (slice 2F.13), for a summary nobody wrote yet (version 0). */
export const saveSummary = (
  page: Page,
  server: Server,
  summary: { studentId: string; moduleId: string; academicYearId: string; text: string },
) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(evaluation, evaluation.methods.saveYearSummary, {
        idempotencyKey: crypto.randomUUID(),
        rowVersion: 0n,
        ...summary,
      }),
    ),
  );
