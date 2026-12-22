import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Server } from './harness';
import { rawRpc } from './rpc';
import type { RawRpc } from './rpc';

/**
 * Writes for the journeys of milestone 2B.5 (places and the draw), through the domain services as the
 * school admin or as the student herself (AGENTS.md §6.8).
 */
const plans = PlanServiceDefinition;
const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;

/** Sets the workload bands of every level, the first of which a new plan copies: 22–24 WS (UJ-15.S13). */
export async function bandOf22(admin: RawRpc): Promise<void> {
  const levels = (await firstValueFrom(admin.transport.request(catalog, catalog.methods.listLevelWorkloadBands, {})))
    .levels;
  for (const level of levels) {
    await firstValueFrom(
      admin.transport.request(catalog, catalog.methods.saveLevelWorkloadBands, {
        idempotencyKey: crypto.randomUUID(),
        opened: undefined,
        levelId: level.levelId,
        bands: [
          { fromTenths: 220, toTenths: 240 },
          { fromTenths: 260, toTenths: 280 },
          { fromTenths: 300, toTenths: 320 },
        ],
      }),
    );
  }
}

/** The person of the page asks for a place, naming the alternative ('' for none). */
export async function askFor(page: Page, server: Server, offeringId: string, alternative = ''): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: alternative,
        trial: false,
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The enrolments of the plan of the person of the page for an epoch ('' for the one to plan). */
export async function enrolmentsOf(page: Page, server: Server, epochId = '') {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const { plan } = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId }),
    );
    return plan!.enrolments;
  } finally {
    rpc.close();
  }
}

/** The texts a teacher writes on a module and its offering (UJ-14.S20, S21) and the room, by the school admin. */
export async function describeOffering(
  admin: RawRpc,
  offeringId: string,
  moduleTitle: string,
  texts: { criteria: string; goals: string[]; info: string },
  offering: { topic: string; room: string },
): Promise<void> {
  const all = (
    await firstValueFrom(
      admin.transport.request(modules, modules.methods.listAllModules, { archived: false, applyScope: false }),
    )
  ).modules;
  const module = all.find((m) => m.title === moduleTitle)!;
  await firstValueFrom(
    admin.transport.request(modules, modules.methods.updateModule, {
      idempotencyKey: crypto.randomUUID(),
      overrideReason: '',
      moduleId: module.id,
      fields: {
        title: module.title,
        subjectId: module.subjectId,
        kind: module.kind,
        workloadTenths: module.workloadTenths,
        description: module.description,
        completionCriteria: texts.criteria,
        learningGoals: texts.goals,
        additionalInfo: texts.info,
        typeLabel: '',
        typeBuiltin: false,
        code: module.code,
      },
    }),
  );
  const settings = SettingsServiceDefinition;
  const rooms = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
    .settings!.rooms;
  const current = (await firstValueFrom(admin.transport.request(catalog, catalog.methods.getOffering, { offeringId })))
    .offering!;
  await firstValueFrom(
    admin.transport.request(catalog, catalog.methods.updateOffering, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      fields: {
        ...current.fields!,
        topic: offering.topic,
        roomId: rooms.find((r) => r.name === offering.room)!.id,
      },
      message: '',
      overrideReason: '',
      preview: false,
      teacherId: '',
    }),
  );
}
