import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Server } from './harness';
import { signIn, signInByLink, useSession } from './login';
import type { Mail } from './mail';
import {
  JOURNEY_DAY,
  NORA_PICKS,
  type PlannerWorld,
  enrolAll,
  noraAccepts,
  plannerWorld,
  searchWorld,
} from './planner';
import { type RawRpc, rawRpc } from './rpc';
import { moduleId, setRules } from './warnings';
import { seed } from './seed';

/**
 * The preconditions of UJ-16 (milestone 2C.1) as a test writes them through the domain services: the
 * planner's world (UJ-15), Nora's submitted plan of 13 modules (19 WS) in the band 22–24 and Jonas Flury's
 * submitted plan, both coachees of Lukas Meier. The day is the journey's, 2026-10-06.
 */
const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;

export const NORA = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;
export const JONAS = seed.roster.students.find((s) => s.name === 'Jonas Flury')!;

export interface CoachWorld {
  world: PlannerWorld;
  /** The school admin, signed in. */
  office: Page;
  /** Nora, signed in, and Jonas. */
  nora: Page;
  jonas: Page;
  /** Lukas Meier, signed in: the coach of both. */
  lukas: Page;
  /** Nora's mother, signed in before anything was told her (only with the option mirjam). */
  mirjam: Page | undefined;
  studentIds: { nora: string; jonas: string };
}

/** Submits the draft plan of the person of the page. */
export async function submit(page: Page, server: Server): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.submitPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        epochId: '',
      }),
    );
  } finally {
    rpc.close();
  }
}

/**
 * Picks offerings one after the other and takes back the one that would put the plan above `target`
 * (tenths of a WS), until the plan is at it exactly.
 */
export async function enrolUpTo(
  page: Page,
  server: Server,
  offeringIds: readonly string[],
  target: number,
): Promise<number> {
  const rpc = await rawRpc(page.request, server.url);
  let total = 0;
  try {
    for (const offeringId of offeringIds) {
      const picked = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: false,
        }),
      );
      total = picked.plan!.totalTenths;
      if (total > target) {
        const back = await firstValueFrom(
          rpc.transport.request(plans, plans.methods.withdraw, {
            idempotencyKey: crypto.randomUUID(),
            studentId: '',
            enrolmentId: picked.enrolment!.id,
            sendRequest: false,
            requestReason: '',
            overrideReason: '',
          }),
        );
        total = back.plan!.totalTenths;
      }
      if (total === target) break;
    }
  } finally {
    rpc.close();
  }
  return total;
}

/** The ID of a coachee of the person of the page, by name. */
export async function coacheeId(rpc: RawRpc, name: string): Promise<string> {
  const list = await firstValueFrom(rpc.transport.request(coach, coach.methods.listCoachees, { epochId: '' }));
  return list.coachees.find((c) => c.name === name)!.studentId;
}

/**
 * The world of the coach's plans: Nora (19 WS) and Jonas (`jonasTenths`, 14.5 WS by default) have
 * submitted, Nora's band is 22–24, and Lukas is signed in on `lukas`.
 */
export async function coachWorld(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  options: { jonasTenths?: number; mirjam?: boolean; search?: boolean } = {},
): Promise<CoachWorld> {
  const jonasTenths = options.jonasTenths ?? 145;
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const world = await (async () => {
    try {
      if (!options.search) return await plannerWorld(admin);
      // UJ-15 precondition 2: Mathematik: Gleichungen carries the rule *Nur nach Absprache*.
      const found = await searchWorld(admin);
      await setRules(admin, await moduleId(admin, 'Mathematik: Gleichungen'), [{ agreement: true }]);
      return found;
    } finally {
      admin.close();
    }
  })();
  const [nora, jonas, lukas, mirjam] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
  await Promise.all([
    (async () => {
      await noraAccepts(office, nora, server, mail);
      await enrolAll(
        nora,
        server,
        NORA_PICKS.map((key) => world.offerings[key]!),
      );
      await submit(nora, server);
    })(),
    (async () => {
      await signInByLink(jonas, server, mail, JONAS.email);
      const total = await enrolUpTo(
        jonas,
        server,
        NORA_PICKS.map((key) => world.offerings[key]!),
        jonasTenths,
      );
      if (total !== jonasTenths) throw new Error(`Jonas holds ${total} tenths, not ${jonasTenths}`);
      await submit(jonas, server);
    })(),
    useSession(lukas, 'lukas'),
    options.mirjam ? signIn(mirjam, server, mail, seed.people.mirjam.email) : Promise.resolve(),
  ]);
  const rpc = await rawRpc(lukas.request, server.url);
  try {
    const studentIds = { nora: await coacheeId(rpc, NORA.name), jonas: await coacheeId(rpc, JONAS.name) };
    // Nora's band is 22–24 (the school's second).
    await firstValueFrom(
      rpc.transport.request(coach, coach.methods.setTargetBand, {
        idempotencyKey: crypto.randomUUID(),
        target: undefined,
        studentId: studentIds.nora,
        epochId: '',
        band: 2,
      }),
    );
    return { world, office, nora, jonas, lukas, mirjam: options.mirjam ? mirjam : undefined, studentIds };
  } finally {
    rpc.close();
  }
}
