import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  CompletionServiceDefinition,
  type PlanReflections,
} from '../../frontend/src/gen/schulkern/epochs/v1/completions';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import de from '../../frontend/src/i18n/de-CH/reflection.json' with { type: 'json' };
import { withRpc } from './catalog';
import { type CoachWorld, NORA } from './coach';
import type { Server } from './harness';
import { useSession } from './login';
import type { Mail } from './mail';
import { JOURNEY_DAY, noraWithHerPlan, plannerWorld } from './planner';
import { decideSelf, proposeSelf } from './self';
import { createModule, epochOf, myPlan, offer, studentId } from './warnings';

/**
 * The weekly and epoch reflection of slice 2F.11 (UJ-15.S32, S47, E24, E33, UJ-17.S94): the texts of the partner school as the app holds
 * them, and the rows of the page.
 */
const plans = PlanServiceDefinition;

/** The person of the page accepts a pending enrolment. */
async function accept(page: Page, server: Server, enrolmentId: string): Promise<void> {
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

export const LEVELS = ['sehr zufrieden', 'zufrieden', 'wenig zufrieden', 'gar nicht zufrieden'];
export const SCALE = ['Immer', 'Meistens', 'Selten', 'Nie'];
const list = (prefix: 'statement' | 'question', n: number) =>
  Array.from({ length: n }, (_, i) => (de as Record<string, string>)[`${prefix}.${i + 1}`]!);
export const STATEMENTS = list('statement', 16);
export const QUESTIONS = list('question', 6);

/** "1. Ich weiss, …": a list as the page numbers it. */
export const numbered = (texts: readonly string[]): string[] => texts.map((t, i) => `${i + 1}. ${t}`);

/** The reflections of a student in the epoch that runs, as the person of the page reads them. */
export const reflectionsOf = (page: Page, server: Server, studentId: string): Promise<PlanReflections> =>
  withRpc(page, server, async (rpc) => {
    const service = CompletionServiceDefinition;
    const got = await firstValueFrom(
      rpc.transport.request(service, service.methods.getPlanReflections, { studentId, epochId: '' }),
    );
    return got.reflections!;
  });

/** Nora with her 13 picks of Epoch 2 on the day of the journey, the school admin and her coach Lukas Meier, signed in. */
export async function noraWorld(server: Server, mail: Mail, newPage: () => Promise<Page>) {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const [office, nora, lukas] = [await newPage(), await newPage(), await newPage()];
  await useSession(office, 'karin');
  const world = await withRpc(office, server, plannerWorld);
  await Promise.all([noraWithHerPlan(office, nora, server, mail, world), useSession(lukas, 'lukas')]);
  const id = await withRpc(office, server, (rpc) => studentId(rpc, NORA.name));
  return { world, office, nora, lukas, studentIds: { nora: id } };
}

/** The row of a module in part 1, by its whole title. */
export const moduleRow = (scope: Page | Locator, page: Page, title: string): Locator =>
  scope.getByTestId('rw.module').filter({ has: page.getByTestId('rw.module.title').getByText(title, { exact: true }) });

/** One of the answers of part 1 or 2 as a button. */
export const pick = (row: Locator, name: string): Locator => row.getByRole('button', { name, exact: true });

/** Schulband (1 WS, Thu W1) released, asked for by Nora and accepted by Lukas although the window is taken (UJ-15.E11), and withdrawn by him. */
export async function schulband(w: CoachWorld, server: Server): Promise<{ withdraw: () => Promise<void> }> {
  const offeringId = await withRpc(w.office, server, async (rpc) =>
    offer(rpc, await createModule(rpc, 'Schulband', 'Musik', ModuleKind.MODULE_KIND_GUIDED, 10), 'Miriam Hofer', {
      epochId: (await epochOf(rpc, 2)).id,
      weekday: 4,
      firstWindow: 1,
      lastWindow: 1,
    }),
  );
  const enrolmentId = await withRpc(w.nora, server, async (rpc) => {
    await firstValueFrom(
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
    return (await myPlan(rpc)).enrolments.find((e) => e.offeringId === offeringId)!.id;
  });
  await accept(w.lukas, server, enrolmentId);
  return {
    withdraw: () =>
      withRpc(w.lukas, server, async (rpc) => {
        await firstValueFrom(
          rpc.transport.request(plans, plans.methods.withdraw, {
            idempotencyKey: crypto.randomUUID(),
            studentId: w.studentIds.nora,
            enrolmentId,
            sendRequest: false,
            requestReason: '',
            overrideReason: 'Sie schafft beides nicht.',
          }),
        );
      }),
  };
}

/** Nora's self module *Solar-Wetterstation* (1.5 WS, no fixed time), approved by her coach. */
export async function solar(w: CoachWorld, server: Server): Promise<void> {
  const id = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
  await decideSelf(w.lukas, server, id, true);
}
