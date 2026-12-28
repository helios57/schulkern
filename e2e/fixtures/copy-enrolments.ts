import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { EnrolmentRuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/enrolment_rules';
import { EpochCopyServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/epoch_copies';
import { OfferingStatus } from '../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { withRpc } from './catalog';
import { LEO, NORA, PRIMARY } from './enrol-rules';
import type { Server } from './harness';
import { useSession } from './login';
import { JOURNEY_DAY } from './planner';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { epochOf, moduleId, offer } from './warnings';
import { enrolFor, studentIds } from './week';
import { PETRA } from './weekplans';

/** Another child of Leo's class, who takes no part in what the tests copy. */
export const TIMO = seed.roster.students.find(
  (s) => s.class === LEO.class && s.name !== LEO.name && s.coach === LEO.coach,
)!;

/** The levels whose enrolments a copy may take along. */
export async function allowCopy(admin: RawRpc, level = PRIMARY): Promise<void> {
  const service = EnrolmentRuleServiceDefinition;
  const { rules } = await firstValueFrom(admin.transport.request(service, service.methods.listEnrolmentRules, {}));
  await firstValueFrom(
    admin.transport.request(service, service.methods.saveEnrolmentRule, {
      idempotencyKey: crypto.randomUUID(),
      levelId: rules.find((r) => r.name === level)!.levelId,
      copyEnrolments: true,
    }),
  );
}

/** Petra Lang prepares the epochs. */
export async function namePetra(admin: RawRpc): Promise<void> {
  const service = EpochCopyServiceDefinition;
  const { candidates, preparersVersion } = await firstValueFrom(
    admin.transport.request(service, service.methods.listEpochCopies, {}),
  );
  await firstValueFrom(
    admin.transport.request(service, service.methods.saveEpochPreparers, {
      idempotencyKey: crypto.randomUUID(),
      userIds: [candidates.find((c) => c.name === PETRA.name)!.userId],
      rowVersion: preparersVersion,
    }),
  );
}

export interface CopyWorld {
  epoch2: string;
  epoch3: string;
  leo: string;
}

/** 2026-10-06: *Holzwerkstatt I* of Lukas Meier in Epoch 2, on Tuesday, with Leo and Nora. `office` is signed in as the school admin. */
export async function copyWorld(
  server: Server,
  office: Page,
  more?: (admin: RawRpc) => Promise<void>,
): Promise<CopyWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const world = await withRpc(office, server, async (admin) => {
    const epoch2 = (await epochOf(admin, 2)).id;
    const holz = await offer(admin, await moduleId(admin, 'Holzwerkstatt I'), 'Lukas Meier', {
      epochId: epoch2,
      weekday: 2,
      firstWindow: 1,
      lastWindow: 1,
    });
    const ids = await studentIds(admin);
    const leo = ids.get(LEO.name)!;
    for (const id of [leo, ids.get(NORA.name)!]) await enrolFor(admin, id, holz);
    await more?.(admin);
    return { epoch2, epoch3: (await epochOf(admin, 3)).id, leo };
  });
  await server.quiesce();
  return world;
}

/** The school admin copies an epoch with the enrolments of the levels that allow it. */
export async function copyEpoch(admin: RawRpc, sourceEpochId: string, targetEpochId: string): Promise<void> {
  const service = CatalogServiceDefinition;
  await firstValueFrom(
    admin.transport.request(service, service.methods.copyEpochOfferings, {
      idempotencyKey: crypto.randomUUID(),
      sourceEpochId,
      targetEpochId,
      withEnrolments: true,
    }),
  );
}

/** The school admin takes the copy of an epoch back, as it is now. */
export async function undoCopy(admin: RawRpc, epochId: string): Promise<void> {
  const service = EpochCopyServiceDefinition;
  const { copies } = await firstValueFrom(admin.transport.request(service, service.methods.listEpochCopies, {}));
  const { copyId, edited } = copies.find((c) => c.epochId === epochId)!;
  await firstValueFrom(
    admin.transport.request(service, service.methods.undoEpochCopy, {
      idempotencyKey: crypto.randomUUID(),
      epochId,
      copyId,
      edited,
    }),
  );
}

/** How many modules the reader of `page` gets in the plan of a child. */
export async function modulesInPlan(page: Page, server: Server, studentId: string, epochId: string): Promise<number> {
  return withRpc(page, server, async (rpc) => {
    const service = PlanServiceDefinition;
    const { plan } = await firstValueFrom(
      rpc.transport.request(service, service.methods.getPlan, { studentId, epochId }),
    );
    return plan!.enrolments.length;
  });
}

/** The drafts of a module in an epoch, by ID. */
export async function draftsOf(admin: RawRpc, epochId: string, moduleTitle: string): Promise<string[]> {
  const service = CatalogServiceDefinition;
  const { offerings } = await firstValueFrom(
    admin.transport.request(service, service.methods.listEpochOfferings, { epochId, applyScope: false }),
  );
  return offerings
    .filter((o) => o.moduleTitle === moduleTitle && o.status === OfferingStatus.OFFERING_STATUS_DRAFT)
    .map((o) => o.id);
}

/** The school admin releases the drafts of a module in an epoch, with a reason for whatever warns. */
export async function releaseDrafts(admin: RawRpc, epochId: string, moduleTitle: string): Promise<void> {
  const service = CatalogServiceDefinition;
  for (const offeringId of await draftsOf(admin, epochId, moduleTitle))
    await firstValueFrom(
      admin.transport.request(service, service.methods.releaseOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        overrideReason: 'besprochen',
      }),
    );
}
