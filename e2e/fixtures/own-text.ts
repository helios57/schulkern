import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/coach';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { withRpc } from './catalog';
import { type EnrolWorld, enrolWorld } from './enrol-rules';
import type { Server } from './harness';
import type { Mail } from './mail';
import { noraAccepts } from './planner';
import { createModule, offer } from './warnings';
import { enrolFor } from './week';

export interface TextWorld extends EnrolWorld {
  /** Nora on her own page, enrolled in the study time (Thu W2, Simon Hunziker) and in *Werken* (Tue W1). */
  norasPage: Page;
  /** The enrolments. */
  enrolments: { study: string; werken: string };
  study: string;
}

/** The world of the own text (UJ-02.S104 to S106, E104): Nora has her study time on Thursday, as the example of issue #426. */
export async function textWorld(
  server: Server,
  mail: Mail,
  page: Page,
  newPage: () => Promise<Page>,
): Promise<TextWorld> {
  const w = await enrolWorld(server, mail, newPage);
  await noraAccepts(w.office, page, server, mail);
  const study = await withRpc(w.office, server, async (rpc) =>
    offer(rpc, await createModule(rpc, 'Lernzeit', '', ModuleKind.MODULE_KIND_STUDY_TIME, 0), 'Simon Hunziker', {
      epochId: w.epochId,
      weekday: 4,
      firstWindow: 2,
      lastWindow: 2,
    }),
  );
  const ids = await withRpc(w.office, server, async (rpc) => {
    await enrolFor(rpc, w.nora, study);
    await enrolFor(rpc, w.nora, w.offerings.Werken);
    const { plan } = await firstValueFrom(
      rpc.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.getPlan, {
        studentId: w.nora,
        epochId: w.epochId,
      }),
    );
    const of = (offering: string) => plan!.enrolments.find((e) => e.offeringId === offering)!.id;
    return { study: of(study), werken: of(w.offerings.Werken) };
  });
  return { ...w, norasPage: page, enrolments: ids, study };
}

/** Her coach submits and confirms Nora's plan, which is below the minimum, with a reason. */
export async function confirmed(lukas: Page, server: Server, w: TextWorld): Promise<void> {
  const [plans, coach] = [PlanServiceDefinition, CoachServiceDefinition];
  await withRpc(lukas, server, async (rpc) => {
    const of = () => ({ idempotencyKey: crypto.randomUUID(), studentId: w.nora, epochId: w.epochId });
    await firstValueFrom(rpc.transport.request(plans, plans.methods.submitPlan, of()));
    await firstValueFrom(
      rpc.transport.request(coach, coach.methods.confirmPlan, { ...of(), overrideReason: 'so abgemacht', note: '' }),
    );
  });
}
