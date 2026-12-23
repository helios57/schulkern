import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { PlacePriority, PriorityRule } from '../../frontend/src/gen/schulkern/epochs/v1/offerings';
import type { RawRpc } from './rpc';

const settings = SettingsServiceDefinition;
const catalog = CatalogServiceDefinition;

/** The grade 11 is called 11H at this school (wish 441). */
export async function call11H(admin: RawRpc): Promise<void> {
  const now = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
    .settings!;
  await firstValueFrom(
    admin.transport.request(settings, settings.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: now.version,
      section: {
        $case: 'levels',
        levels: {
          levels: now.levels.map((l) => ({ id: l.id, name: l.name, gradeFrom: l.gradeFrom, gradeTo: l.gradeTo })),
          gradeLabels: [{ grade: 11, label: '11H' }],
        },
      },
    }),
  );
}

export const byGrades = (...grades: number[]): PlacePriority => ({ rule: PriorityRule.PRIORITY_RULE_GRADES, grades });

/** Saves the form of an offering with another priority or maximum. */
export async function changePlaces(
  rpc: RawRpc,
  offeringId: string,
  change: { priority?: PlacePriority; maxParticipants?: number },
): Promise<void> {
  const { offering } = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }),
  );
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.updateOffering, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      fields: { ...offering!.fields!, ...change },
      preview: false,
      message: '',
      overrideReason: '',
      teacherId: '',
    }),
  );
}
