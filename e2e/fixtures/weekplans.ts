import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition } from '../../frontend/src/gen/schulkern/account/v1/account';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import { CoachServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/coach';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { TeacherServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/teacher';
import { type CoachWorld, coachWorld, coacheeId, submit } from './coach';
import { enrolWithNote } from './decide';
import type { Server } from './harness';
import { signIn, signInByLink, simonEmail } from './login';
import type { Mail } from './mail';
import { enrolAll } from './planner';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';
import { proposeSelf } from './self';
import { enrolFor, studentIds } from './week';
import { createModule, epochOf, moduleId, moveWindow, offer } from './warnings';
import { clickIfNarrow } from './viewport';

/**
 * The preconditions of the week plans of slice 2D.9 (UJ-16.S30, S31, E21, E22) as a test writes them through the
 * domain services: Yara Sommer's Epoch 1 plan that Petra Lang confirmed before the office moved Yara to Lukas
 * Meier, Sofia Berisha's submitted Epoch 2 plan (coach Simon Hunziker) and Ben Kaufmann's confirmed one (coach
 * Daniel Ryser).
 */
const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;
const teacher = TeacherServiceDefinition;

export const YARA = seed.roster.students.find((s) => s.name === 'Yara Sommer')!;
export const SOFIA = seed.roster.students.find((s) => s.name === 'Sofia Berisha')!;
export const BEN_NAME = 'Ben Kaufmann';
export const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

/** The day of UJ-16.S30: Epoch 1 is over, Epoch 2 starts on 2026-10-26. */
export const MOVE_DAY = '2026-10-12T09:00:00+02:00';
/** A day of the Epoch 1 window (2026-07-20 to 2026-07-31). */
const EPOCH1_WINDOW = '2026-07-24T10:00:00+02:00';
/** A day of the first week of Epoch 1 (from 2026-08-17). */
const EPOCH1_RUNS = '2026-08-20T10:00:00+02:00';
/** Just after the Epoch 2 window closed (2026-10-09 18:00): the draw has run. */
const AFTER_DRAW = '2026-10-09T18:01:00+02:00';
/** The day UJ-16.S31 reads on: the Monday after the Epoch 2 draw (the clock never goes back). */
const DRAWN_DAY = '2026-10-12T08:00:00+02:00';

/** The ID of an epoch by number. */
export async function epochId(rpc: RawRpc, number: number): Promise<string> {
  return (await epochOf(rpc, number)).id;
}

/** How many entries the notification list of the person of the page holds. */
export async function noticeCount(page: Page, server: Server): Promise<number> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const list = await firstValueFrom(
      rpc.transport.request(AccountServiceDefinition, AccountServiceDefinition.methods.listNotifications, {
        limit: 200,
        locale: '',
      }),
    );
    return list.notifications.length;
  } finally {
    rpc.close();
  }
}

/** The newest row of the admin audit trail as the office's page shows it ('' for none). */
export async function newestAudit(office: Page): Promise<string> {
  await office.goto('/audit');
  const rows = office.getByTestId('audit.row');
  await expect(rows.first().or(office.getByTestId('audit.empty'))).toBeVisible();
  return (await rows.count()) > 0 ? ((await rows.first().textContent()) ?? '') : '';
}

/** The status code a raw call answers with (0 for success). */
export async function codeOf(call: Promise<unknown>): Promise<number> {
  return call.then(
    () => 0,
    (error: { code: number }) => error.code,
  );
}

export interface YaraWorld extends CoachWorld {
  yara: Page;
  petra: Page;
  yaraId: string;
  epoch1: string;
}

/**
 * UJ-16.S30's setup: in the Epoch 1 window Yara picks *Kochen* (Mon W2) and *Geografie: Alpen · G1* (Tue W2) and
 * submits, and in the first week of the school year Petra Lang, her coach then, confirms; on 2026-10-12 the office moves Yara to Lukas Meier. The
 * coach's world (UJ-16.S2) is written first, on the journey's day.
 */
export async function yaraWorld(server: Server, mail: Mail, newPage: () => Promise<Page>): Promise<YaraWorld> {
  const w = await coachWorld(server, mail, newPage, { search: true });
  await server.clock.set(EPOCH1_WINDOW);
  await server.quiesce();
  const admin = await rawRpc(w.office.request, server.url);
  let epoch1: string;
  let picks: string[];
  try {
    epoch1 = await epochId(admin, 1);
    picks = [
      await offer(admin, await moduleId(admin, 'Kochen'), 'Ruth Ammann', {
        epochId: epoch1,
        weekday: 1,
        firstWindow: 2,
        lastWindow: 2,
      }),
      await offer(admin, await moduleId(admin, 'Geografie: Alpen'), 'Petra Lang', {
        epochId: epoch1,
        weekday: 2,
        firstWindow: 2,
        lastWindow: 2,
        groupLabel: 'G1',
      }),
    ];
  } finally {
    admin.close();
  }
  // The notices of the new offerings are out before the sign-ins count their mail.
  await server.quiesce();
  const [yara, petra] = await Promise.all([newPage(), newPage()]);
  await signInByLink(yara, server, mail, YARA.email);
  await enrolAll(yara, server, picks);
  await submit(yara, server);
  // In the first week of the school year (a coach's list holds the students enrolled today) Petra confirms.
  await server.clock.set(EPOCH1_RUNS);
  await server.quiesce();
  await signIn(petra, server, mail, PETRA.email);
  const own = await rawRpc(petra.request, server.url);
  let yaraId: string;
  try {
    yaraId = await coacheeId(own, YARA.name);
    await firstValueFrom(
      own.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId: yaraId,
        epochId: epoch1,
        overrideReason: 'Im Coaching besprochen',
        note: '',
      }),
    );
  } finally {
    own.close();
  }
  // 2026-10-12: the sessions of July have ended, so Petra and Yara sign in again; the pages of the office and
  // Lukas renew theirs. Then the office moves Yara to Lukas Meier (as the page of Klassen und Coaches does).
  await server.clock.set(MOVE_DAY);
  await server.quiesce();
  await signIn(petra, server, mail, PETRA.email);
  await signInByLink(yara, server, mail, YARA.email);
  await Promise.all([w.office.goto('/'), w.lukas.goto('/')]);
  const office = await rawRpc(w.office.request, server.url);
  try {
    const people = MasterDataServiceDefinition;
    const coaching = await firstValueFrom(office.transport.request(people, people.methods.getCoaching, { siteId: '' }));
    await firstValueFrom(
      office.transport.request(people, people.methods.moveCoachees, {
        idempotencyKey: crypto.randomUUID(),
        studentIds: [yaraId],
        coachUserId: coaching.coaches.find((c) => c.name === 'Lukas Meier')!.userId,
        message: '',
        undoable: false,
      }),
    );
  } finally {
    office.close();
  }
  await server.quiesce();
  return { ...w, yara, petra, yaraId, epoch1 };
}

export interface SofiaWorld extends CoachWorld {
  sofia: Page;
  simon: Page;
  sofiaId: string;
}

/**
 * Sofia Berisha (coach Simon Hunziker) picks *Holzwerkstatt II* (Tue W4–W5, at most 12) and *Geschichte:
 * Entdeckungen* (Mon W2) and submits. With `drawn` the Epoch 2 draw runs just after the window closed and the
 * clock moves on to the Monday after, so her place in *Holzwerkstatt II* is confirmed.
 */
export async function sofiaWorld(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  options: { drawn?: boolean; mirjam?: boolean; beforeDraw?: (w: CoachWorld) => Promise<void> } = {},
): Promise<SofiaWorld> {
  const w = await coachWorld(server, mail, newPage, { search: true, mirjam: options.mirjam });
  const [sofia, simon] = await Promise.all([newPage(), newPage()]);
  await Promise.all([signInByLink(sofia, server, mail, SOFIA.email), signIn(simon, server, mail, simonEmail())]);
  await enrolAll(sofia, server, [w.world.offerings['holz']!, w.world.offerings['geschichte']!]);
  await submit(sofia, server);
  await options.beforeDraw?.(w);
  if (options.drawn) {
    // Saving the epoch queues the draw for the closing of its window (Fri 09.10., 18:00).
    await withAdmin(w, server, (admin) => moveWindow(admin, 2, '2026-09-28', '2026-10-09'));
    await server.clock.set(AFTER_DRAW);
    await server.quiesce();
    await server.clock.set(DRAWN_DAY);
    await server.quiesce();
    // The sessions of the pages renew themselves on the new time (the raw calls use their cookies).
    await Promise.all([w.office.goto('/'), w.lukas.goto('/'), sofia.goto('/'), simon.goto('/')]);
  }
  const ids = await withAdmin(w, server, (admin) => studentIds(admin));
  return { ...w, sofia, simon, sofiaId: ids.get(SOFIA.name)! };
}

/** Runs fn with a raw client of the office. */
async function withAdmin<T>(w: CoachWorld, server: Server, fn: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(w.office.request, server.url);
  try {
    return await fn(rpc);
  } finally {
    rpc.close();
  }
}

/**
 * Ben Kaufmann's confirmed Epoch 2 plan, written by the office on his behalf: *Chor* (Wed W2, Miriam Hofer) and the
 * approved self module *Modellflug* (Tue W3, 1 WS). Returns his ID.
 */
export async function bensPlan(w: CoachWorld, server: Server): Promise<string> {
  const ben = await withAdmin(w, server, async (admin) => {
    const id = (await studentIds(admin)).get(BEN_NAME)!;
    await enrolFor(admin, id, w.world.offerings['chor']!);
    return id;
  });
  // After the window the school admin records it, approved at once.
  await proposeSelf(w.office, server, { title: 'Modellflug', tenths: 10, window: '2-3' }, ben);
  await withAdmin(w, server, async (admin) => {
    await firstValueFrom(
      admin.transport.request(plans, plans.methods.submitPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId: ben,
        epochId: '',
      }),
    );
    await firstValueFrom(
      admin.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId: ben,
        epochId: '',
        overrideReason: 'Im Coaching besprochen',
        note: '',
      }),
    );
  });
  return ben;
}

/**
 * UJ-16.E22's setup on top of Sofia's plan: her pending *Kochen* (Mon W2, a CLASH with *Geschichte*) with the note
 * «Ich koche gern.», the self-module proposal *Gitarre* (Thu W3) and the personal offering *Lesebegleitung* (Ruth
 * Ammann, Fri W1, only for Sofia), which she takes. Returns the ID of *Lesebegleitung*.
 */
export async function sofiasExtras(w: SofiaWorld, server: Server): Promise<string> {
  const personal = await withAdmin(w, server, async (admin) => {
    const module = await createModule(admin, 'Lesebegleitung', 'Deutsch', ModuleKind.MODULE_KIND_GUIDED, 10);
    return offer(admin, module, 'Ruth Ammann', {
      epochId: w.world.epoch,
      weekday: 5,
      firstWindow: 1,
      lastWindow: 1,
      personalForStudentId: w.sofiaId,
    });
  });
  await enrolWithNote(w.sofia, server, w.world.offerings['kochen']!, 'Ich koche gern.');
  await enrolAll(w.sofia, server, [personal]);
  await proposeSelf(w.sofia, server, { title: 'Gitarre', tenths: 10, window: '4-3' });
  return personal;
}

/** The read-only plan of a student as the person of the page reads it (TeacherService.GetStudentWeekPlan). */
export function readPlan(rpc: RawRpc, studentId: string, epochId = '') {
  return firstValueFrom(rpc.transport.request(teacher, teacher.methods.getStudentWeekPlan, { studentId, epochId }));
}

/** Shows a weekday of the read-only plan: below 900 px through its day tab. */
export async function showDay(page: Page, weekday: number): Promise<void> {
  // The tabs belong to the read-only view (another school year); an editable plan lists every day with its
  // name on the time row. The grid renders in the same block as the tabs, so once it shows, the tabs are there or not.
  await expect(page.getByTestId('coach.grid')).toBeVisible();
  const tabs = page.getByTestId('coach.day');
  if ((await tabs.count()) > 0) await clickIfNarrow(tabs.nth(weekday - 1));
}

/** A cell of the coach's week by weekday (1 Monday) and window. */
export const coachCell = (page: Page, weekday: number, position: number) =>
  page.locator(`[data-e2e="coach.cell"][data-day="${weekday}"][data-window="${position}"]`);
