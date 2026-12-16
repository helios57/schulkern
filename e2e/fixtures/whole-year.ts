import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { withRpc } from './catalog';
import type { Server } from './harness';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { linkSeries } from './series';
import { epochOf, moduleId, offer } from './warnings';

/**
 * The preconditions of the whole-year series (slice 2D.23; UJ-14.S29, E29, UJ-15.S42, E30, UJ-16.S38, E31), written through the
 * domain services as the school admin: *Theater* (`THE-001`, Daniel Ryser, Thu W4–W5, 2 WS, no maximum) released in each of
 * Epochs 1–5 of 2026/27, linked as a series marked *Nur für alle Epochen* unless the test does it in the form.
 */
const plans = PlanServiceDefinition;

export interface WholeYearWorld {
  /** The epoch IDs by number. */
  epochs: Record<number, string>;
  /** The module ID of *Theater*. */
  module: string;
  /** The offerings of *Theater* by epoch number 1–5. */
  theater: Record<number, string>;
}

/** What differs between the worlds of the whole-year journeys (slice 2D.24). */
export interface WholeYearOptions {
  /** The first epoch that has an offering of *Theater* (default 1). */
  from?: number;
  /** The last epoch that is linked into the series; later ones are released on their own (default 5). */
  linkTo?: number;
  /** The maximum of every offering (default none). */
  max?: number;
}

export async function wholeYearWorld(
  admin: RawRpc,
  whole = true,
  options: WholeYearOptions = {},
): Promise<WholeYearWorld> {
  const from = options.from ?? 1;
  const linkTo = options.linkTo ?? 5;
  const epochs: Record<number, string> = {};
  for (const n of [1, 2, 3, 4, 5]) epochs[n] = (await epochOf(admin, n)).id;
  const module = await moduleId(admin, 'Theater');
  const theater: Record<number, string> = {};
  for (let n = from; n <= 5; n++) {
    theater[n] = await offer(admin, module, 'Daniel Ryser', {
      epochId: epochs[n]!,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 5,
      maxParticipants: options.max ?? 0,
    });
  }
  const linked = [];
  for (let n = from + 1; n <= linkTo; n++) linked.push(theater[n]!);
  if (whole) await linkSeries(admin, theater[from]!, linked, true);
  return { epochs, module, theater };
}

/** Daniel Ryser's address (the teacher of *Theater*). */
export const danielEmail = (): string => seed.roster.staff.find((s) => s.name === 'Daniel Ryser')!.email;
/** Petra Lang's address (a teacher who teaches none of it). */
export const petraEmail = (): string => seed.roster.staff.find((s) => s.name === 'Petra Lang')!.email;

/** The first guardian with an account of Nora (UP-01). */
export const noraGuardian = () =>
  seed.roster.guardians.find((g) => g.status === 'ACTIVE' && g.children.split(', ').includes('Norah Keller'))!;

/** The person of the page enrols in the offering with one raw `Enrol`; a whole-year series answers with every epoch. */
export async function enrolOnce(page: Page, server: Server, offeringId: string): Promise<void> {
  await withRpc(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: false,
      }),
    ),
  );
}

/** The enrolments of a plan as "status warnings", by offering. */
export async function heldIn(
  page: Page,
  server: Server,
  epochId: string,
  studentId = '',
): Promise<{ offeringId: string; id: string; status: number; warnings: string[]; enteredBy: string }[]> {
  return withRpc(page, server, async (rpc) => {
    const got = await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId, epochId }));
    return got.plan!.enrolments.map((e) => ({
      offeringId: e.offeringId,
      id: e.id,
      status: e.status,
      warnings: e.warnings,
      enteredBy: e.enteredByName,
    }));
  });
}

/** The pending enrolments the person of the page may decide, as their enrolment IDs. */
export async function waitingFor(page: Page, server: Server): Promise<string[]> {
  return withRpc(page, server, async (rpc) => {
    const got = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.listPendingEnrolments, { offeringId: '', studentId: '', epochId: '' }),
    );
    return got.items.map((i) => i.enrolmentId);
  });
}

/** The person of the page accepts a pending enrolment. */
export async function accept(page: Page, server: Server, enrolmentId: string): Promise<void> {
  await withRpc(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.decideEnrolment, {
        idempotencyKey: crypto.randomUUID(),
        enrolmentId,
        accept: true,
        comment: '',
      }),
    ),
  );
}

/** The person of the page enrols a student in the offering with one raw `Enrol` (staff on her behalf; a whole-year series answers with every epoch). */
export async function enrolFor(page: Page, server: Server, offeringId: string, studentId: string): Promise<void> {
  await withRpc(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: false,
      }),
    ),
  );
}

/** The person of the page ends the student's enrolment in one epoch of the series, or from it on (slice 2D.24). */
export async function removeFromSeries(
  page: Page,
  server: Server,
  studentId: string,
  offeringId: string,
  epochNumber: number,
  onlyThisEpoch: boolean,
  reason: string,
): Promise<number[]> {
  return withRpc(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(plans, plans.methods.removeFromSeries, {
            idempotencyKey: crypto.randomUUID(),
            studentId,
            offeringId,
            fromEpochNumber: epochNumber,
            onlyThisEpoch,
            reason,
          }),
        )
      ).epochNumbers,
  );
}

/** The person of the page enrols a student in the series of the offering from an epoch on with one raw `EnrolSeries` (a guardian for her child). */
export async function enrolSeriesFor(
  page: Page,
  server: Server,
  offeringId: string,
  studentId: string,
  fromEpochNumber: number,
): Promise<number[]> {
  return withRpc(
    page,
    server,
    async (rpc) =>
      (
        await firstValueFrom(
          rpc.transport.request(plans, plans.methods.enrolSeries, {
            idempotencyKey: crypto.randomUUID(),
            studentId,
            offeringId,
            fromEpochNumber,
          }),
        )
      ).epochNumbers,
  );
}

/** The first guardian with an account of Mia Roth. */
export const miasGuardian = () =>
  seed.roster.guardians.find((g) => g.status === 'ACTIVE' && g.children.split(', ').includes('Mia Roth'))!;
