import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  SpecialDay,
  SpecialDayFields,
  SpecialDayServiceDefinition,
  SpecialOfferingFields,
} from '../../frontend/src/gen/schulkern/epochs/v1/special_days';
import { withRpc } from './catalog';
import { saveCoaching } from './coaching';
import { saveAppointment, weekly } from './coaching-appointments';
import { addGrid, gridId as gridNamed, setUpLevels, setUpSites } from './grids';
import type { Server } from './harness';
import { signIn, useSession } from './login';
import type { Mail } from './mail';
import { LEO } from './enrol-rules';
import { JOURNEY_DAY } from './planner';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { epochOf, moduleId, offer } from './warnings';
import { enrolFor, studentIds } from './week';
import { PETRA } from './weekplans';

/**
 * The special days of UJ-17.S230 to S235 (issue 562): on 2026-10-06 the sites and levels of UJ-17.S62 and S71, and *Holzwerkstatt I* of Petra Lang on
 * Monday of Epoch 2 with Leo Keller (*Mittelstufe* in Spielhausen) and Emma Vogel (*Mittelstufe* in Lernwil).
 */
const svc = SpecialDayServiceDefinition;
const day = (month: number, d: number) => ({ year: 2026, month, day: d });

export const WEEK_NAME = 'Projektwoche Wald';
export const USUAL = 'Holzwerkstatt I';
/** An offering of the *Mittelstufe* in Spielhausen without a child. */
export const EMPTY = 'Töpfern';
export const EMMA = 'Emma Vogel';

export interface SpecialWorld {
  epochId: string;
  leo: string;
  emma: string;
}

/** `office` is signed in as the school admin. */
export async function specialWorld(server: Server, office: Page): Promise<SpecialWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const world = await withRpc(office, server, async (admin) => {
    await setUpSites(admin);
    await setUpLevels(admin);
    const epochId = (await epochOf(admin, 2)).id;
    const holz = await offer(admin, await moduleId(admin, USUAL), PETRA.name, {
      epochId,
      weekday: 1,
      firstWindow: 1,
      lastWindow: 1,
    });
    const ids = await studentIds(admin);
    const [leo, emma] = [ids.get(LEO.name)!, ids.get(EMMA)!];
    for (const id of [leo, emma]) await enrolFor(admin, id, holz);
    return { epochId, leo, emma };
  });
  await server.quiesce();
  return world;
}

/** *Töpfern* of Petra Lang on Wednesday in the grid of the *Mittelstufe* in Spielhausen, with nobody in it. */
export async function emptyOffering(admin: RawRpc, epochId: string): Promise<void> {
  const gridId = await addGrid(admin, 0);
  await offer(admin, await moduleId(admin, EMPTY), PETRA.name, {
    epochId,
    gridId,
    weekday: 3,
    firstWindow: 1,
    lastWindow: 1,
  });
}

/** Coaching-Termine are on in the *Standardraster*. */
export async function coachingOn(admin: RawRpc): Promise<void> {
  const gridId = await gridNamed(admin, seed.grids.defaultName);
  await saveCoaching(admin, {
    gridId,
    enabled: true,
    windowIds: [],
    maxPerWeek: 0,
    notifyGuardians: false,
    ownWindows: [],
    colour: 0,
  });
}

/** Petra Lang agrees with Emma, her coachee, on every Tuesday from 14:00 to 14:30. */
export async function coachingWithEmma(petra: RawRpc, emma: string): Promise<void> {
  const grid = await gridNamed(petra, seed.grids.defaultName);
  const saved = await saveAppointment(petra, {
    ...weekly(emma, grid, 2, '', [2026, 11, 10]),
    startsAt: '14:00',
    endsAt: '14:30',
  });
  if (!saved.appointment) throw new Error(`the appointment was held back: ${JSON.stringify(saved)}`);
}

/** «Projektwoche Wald» from 9 to 13 November for the *Mittelstufe* in Spielhausen, as a draft. */
export async function specialDay(admin: RawRpc, epochId: string): Promise<SpecialDay> {
  const list = await firstValueFrom(admin.transport.request(svc, svc.methods.listSpecialDays, { epochId }));
  const siteId = list.sites.find((s) => s.name === 'Spielhausen')!.id;
  const levelId = list.levels.find((l) => l.name === 'Mittelstufe')!.id;
  const made = await firstValueFrom(
    admin.transport.request(svc, svc.methods.saveSpecialDay, {
      idempotencyKey: crypto.randomUUID(),
      specialDayId: '',
      rowVersion: 0n,
      fields: SpecialDayFields.fromPartial({
        epochId,
        name: WEEK_NAME,
        firstDay: day(11, 9),
        lastDay: day(11, 13),
        places: [{ siteId, levelId }],
        times: [
          { weekday: 0, startsAt: '08:00', endsAt: '12:00', number: 0 },
          { weekday: 0, startsAt: '13:30', endsAt: '15:30', number: 0 },
        ],
        windowOpens: new Date('2026-10-05T08:00:00+02:00'),
        windowCloses: new Date('2026-10-16T18:00:00+02:00'),
        inYearReport: true,
      }),
    }),
  );
  return made.day!;
}

/** The school admin's «Hütte bauen» of Petra Lang on Monday and Tuesday morning, released. */
export async function hut(admin: RawRpc, d: SpecialDay, title = 'Hütte bauen', max = 0): Promise<string> {
  const page = await firstValueFrom(admin.transport.request(svc, svc.methods.getSpecialDay, { specialDayId: d.id }));
  const { offering } = await firstValueFrom(
    admin.transport.request(svc, svc.methods.saveSpecialOffering, {
      idempotencyKey: crypto.randomUUID(),
      specialDayId: d.id,
      offeringId: '',
      rowVersion: 0n,
      fields: SpecialOfferingFields.fromPartial({
        title,
        description: 'Wir bauen eine Hütte aus Ästen.',
        days: [day(11, 9), day(11, 10)],
        startsAt: '08:00',
        endsAt: '12:00',
        maxParticipants: max,
        teacherIds: [page.teachers.find((t) => t.name === PETRA.name)!.id],
      }),
    }),
  );
  await firstValueFrom(
    admin.transport.request(svc, svc.methods.releaseSpecialOffering, {
      idempotencyKey: crypto.randomUUID(),
      offeringId: offering!.id,
      rowVersion: offering!.rowVersion,
    }),
  );
  return offering!.id;
}

/** «Hütte bauen» in the afternoon, on both days. */
export async function hutLater(admin: RawRpc, specialDayId: string): Promise<void> {
  const page = await firstValueFrom(admin.transport.request(svc, svc.methods.getSpecialDay, { specialDayId }));
  const o = page.offerings[0]!;
  await firstValueFrom(
    admin.transport.request(svc, svc.methods.saveSpecialOffering, {
      idempotencyKey: crypto.randomUUID(),
      specialDayId,
      offeringId: o.id,
      rowVersion: o.rowVersion,
      fields: { ...o.fields!, startsAt: '13:30', endsAt: '15:30' },
    }),
  );
}

export async function releaseDay(admin: RawRpc, d: SpecialDay): Promise<void> {
  await firstValueFrom(
    admin.transport.request(svc, svc.methods.releaseSpecialDay, {
      idempotencyKey: crypto.randomUUID(),
      specialDayId: d.id,
      rowVersion: d.rowVersion,
    }),
  );
}

/** Enrols a child as the person of the page. */
export async function enrolSpecial(rpc: RawRpc, offeringId: string, studentId: string): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(svc, svc.methods.setSpecialEnrolment, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      studentId,
      enrolled: true,
    }),
  );
}

/** The special week with «Hütte bauen», released by the school admin; `more` runs before its release. */
export async function releasedWeek(
  server: Server,
  office: Page,
  more?: (admin: RawRpc, offeringId: string, world: SpecialWorld) => Promise<void>,
): Promise<SpecialWorld & { id: string }> {
  const world = await specialWorld(server, office);
  const id = await withRpc(office, server, async (admin) => {
    const d = await specialDay(admin, world.epochId);
    const offeringId = await hut(admin, d);
    await more?.(admin, offeringId, world);
    await releaseDay(admin, d);
    return d.id;
  });
  await server.quiesce();
  return { ...world, id };
}

/** Mirjam Keller, the mother of Leo and Nora. */
export const mirjamIn = (page: Page, server: Server, mail: Mail) =>
  signIn(page, server, mail, seed.people.mirjam.email);

/** Silvia Vogel, the mother of Emma. */
export const silviaIn = (page: Page, server: Server, mail: Mail) =>
  signIn(page, server, mail, seed.roster.guardians.find((g) => g.name === 'Silvia Vogel')!.email);
