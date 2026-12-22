import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import type { Server } from './harness';
import { rawRpc } from './rpc';

/**
 * The preconditions of the completion sheet (slice 2F.2; UJ-16.E11) as a test writes them through the domain services: the learning
 * goals of a module and the pass mark of its offering, by the school admin.
 */
const modules = ModuleServiceDefinition;
const catalog = CatalogServiceDefinition;

export async function goalsAndPass(
  server: Server,
  office: Page,
  offeringId: string,
  moduleTitle: string,
  goals: string[],
  pass: number,
): Promise<void> {
  const admin = await rawRpc(office.request, server.url);
  try {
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
          completionCriteria: module.completionCriteria,
          learningGoals: goals,
          additionalInfo: module.additionalInfo,
          typeLabel: module.typeLabel,
          typeBuiltin: module.typeBuiltin,
          code: module.code,
        },
      }),
    );
    const current = (
      await firstValueFrom(admin.transport.request(catalog, catalog.methods.getOffering, { offeringId }))
    ).offering!;
    await firstValueFrom(
      admin.transport.request(catalog, catalog.methods.updateOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        fields: { ...current.fields!, passPercent: pass },
        message: '',
        overrideReason: '',
        preview: false,
        teacherId: '',
      }),
    );
  } finally {
    admin.close();
  }
}
