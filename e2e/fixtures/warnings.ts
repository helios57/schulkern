import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition, RuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import type { Page } from '@playwright/test';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';

/**
 * Writes for the journeys of milestone 2B.4 (warnings wait for a decision), as the school admin through
 * the domain services (AGENTS.md §6.8): epochs, modules with their rules, offerings, the person picker.
 */
const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;

/** The epoch of the school year by its number. */
export async function epochOf(rpc: RawRpc, number: number) {
  const epochs = (await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listEpochs, { yearId: '' })))
    .epochs;
  return epochs.find((e) => e.number === number)!;
}

const day = (iso: string) => {
  const [year, month, d] = iso.split('-').map(Number);
  return { year: year!, month: month!, day: d! };
};

/** Moves the enrolment window of an epoch (the dates of the seed stay otherwise). */
export async function moveWindow(rpc: RawRpc, number: number, first: string, last: string): Promise<string> {
  const e = await epochOf(rpc, number);
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.saveEpoch, {
      idempotencyKey: crypto.randomUUID(),
      id: e.id,
      yearId: '',
      dates: { ...e.dates!, enrolmentFirstDay: day(first), enrolmentLastDay: day(last) },
      overrideReason: '',
      message: '',
    }),
  );
  return e.id;
}

/** The ID of a module by its title. */
export async function moduleId(rpc: RawRpc, title: string): Promise<string> {
  const all = (
    await firstValueFrom(
      rpc.transport.request(modules, modules.methods.listAllModules, { archived: false, applyScope: false }),
    )
  ).modules;
  return all.find((m) => m.title === title)!.id;
}

/** Creates a module (the subject by name, "" for none) and returns its ID. */
export async function createModule(
  rpc: RawRpc,
  title: string,
  subject: string,
  kind: ModuleKind,
  workloadTenths: number,
): Promise<string> {
  const settings = (
    await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
    )
  ).settings!;
  const made = await firstValueFrom(
    rpc.transport.request(modules, modules.methods.createModule, {
      idempotencyKey: crypto.randomUUID(),
      fields: {
        title,
        subjectId: settings.subjects.find((s) => s.name === subject)?.id ?? '',
        kind,
        workloadTenths,
        description: `${title}: der Inhalt des Moduls.`,
        completionCriteria: '',
        learningGoals: [],
        additionalInfo: '',
        typeLabel: '',
        typeBuiltin: false,
        code: '',
      },
    }),
  );
  return made.module!.id;
}

/** Replaces the rules of a module: a grade range (HarmoS numbers), a required module, or the agreement. */
export async function setRules(
  rpc: RawRpc,
  module: string,
  rules: readonly { grade?: [number, number]; requires?: string; agreement?: boolean }[],
): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(modules, modules.methods.setModuleRules, {
      idempotencyKey: crypto.randomUUID(),
      moduleId: module,
      rules: rules.map((r) => ({
        kind: r.grade
          ? RuleKind.RULE_KIND_GRADE_RANGE
          : r.requires
            ? RuleKind.RULE_KIND_PREREQUISITE
            : RuleKind.RULE_KIND_AGREEMENT,
        gradeFrom: r.grade?.[0] ?? 0,
        gradeTo: r.grade?.[1] ?? 0,
        requiredModuleId: r.requires ?? '',
        requiredModuleTitle: '',
        requiredModuleCode: '',
      })),
    }),
  );
}

/** Creates and releases an offering of a module for the teacher by name; returns its ID. */
export async function offer(
  rpc: RawRpc,
  module: string,
  teacher: string,
  fields: Partial<OfferingFields> & { epochId: string },
  release = true,
): Promise<string> {
  const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
  const made = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.createOffering, {
      idempotencyKey: crypto.randomUUID(),
      moduleId: module,
      teacherId: mine.teachers.find((t) => t.name === teacher)!.userId,
      fields: OfferingFields.fromPartial(fields),
    }),
  );
  if (release) {
    await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.releaseOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId: made.offering!.id,
        overrideReason: '',
      }),
    );
  }
  return made.offering!.id;
}

/** The ID of a student found by the person picker. */
export async function studentId(rpc: RawRpc, name: string): Promise<string> {
  const found = (await firstValueFrom(rpc.transport.request(catalog, catalog.methods.searchStudents, { query: name })))
    .students;
  return found.find((s) => s.name === name)!.studentId;
}

/** The plan of the person of the page's session. */
export async function myPlan(rpc: RawRpc, epochId = '') {
  const plans = PlanServiceDefinition;
  return (await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId }))).plan!;
}

/** The ID of the epoch with this number, read by the person of the page. */
export async function epochIdOf(page: Page, server: Server, number: number): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (await epochOf(rpc, number)).id;
  } finally {
    rpc.close();
  }
}
