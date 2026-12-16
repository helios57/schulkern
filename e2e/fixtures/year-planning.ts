import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/governance';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';
import { createModule, epochOf, offer } from './warnings';

/**
 * The preconditions of the year planning (slice 2D.21; UJ-17.S82, E63, UJ-15.S40, E29), written through the domain
 * services as the school admin: *Holzwerkstatt III* (Lukas Meier, Epoch 3, Tue W4–W5, max. 12), *Freies Schreiben*
 * (Petra Lang, Epoch 4, Tue W2, 1 WS, no maximum) and *Schulgarten* (Petra Lang, Epoch 1, Thu W4). The days are those of
 * the journeys, 2026-08-10 to 2026-08-20.
 */
const catalog = CatalogServiceDefinition;
const plans = PlanServiceDefinition;

/** A morning of a day in Zurich (summer time until 25.10.2026). */
export const morning = (iso: string): string => `${iso}T09:00:00+02:00`;

/** Sets the server's clock to a morning and lets the due jobs run. */
export async function setDay(server: Pick<Server, 'clock' | 'quiesce'>, iso: string, time = '09:00'): Promise<void> {
  await server.clock.set(`${iso}T${time}:00+02:00`);
  await server.quiesce();
}

const day = (iso: string) => {
  const [year, month, d] = iso.split('-').map(Number);
  return { year: year!, month: month!, day: d! };
};

/** Sets (or, without a date, clears) the date of the year planning as the school admin of `rpc`. */
export async function setYearPlanning(rpc: RawRpc, iso?: string): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.setYearPlanningDate, {
      idempotencyKey: crypto.randomUUID(),
      yearId: '',
      date: iso ? day(iso) : undefined,
    }),
  );
}

export interface YearWorld {
  /** The epoch IDs by number. */
  epochs: Record<number, string>;
  holzwerkstatt: string;
  schreiben: string;
  schulgarten: string;
}

/** The offerings of the journeys, released. */
export async function yearWorld(admin: RawRpc): Promise<YearWorld> {
  const epochs: Record<number, string> = {};
  for (const n of [1, 2, 3, 4, 5]) epochs[n] = (await epochOf(admin, n)).id;
  const holz = await createModule(admin, 'Holzwerkstatt III', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 40);
  const schreiben = await createModule(admin, 'Freies Schreiben', 'Deutsch', ModuleKind.MODULE_KIND_GUIDED, 10);
  const garten = await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
  return {
    epochs,
    holzwerkstatt: await offer(admin, holz, 'Lukas Meier', {
      epochId: epochs[3]!,
      weekday: 2,
      firstWindow: 4,
      lastWindow: 5,
      maxParticipants: 12,
    }),
    schreiben: await offer(admin, schreiben, 'Petra Lang', {
      epochId: epochs[4]!,
      weekday: 2,
      firstWindow: 2,
      lastWindow: 2,
    }),
    schulgarten: await offer(admin, garten, 'Petra Lang', {
      epochId: epochs[1]!,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 4,
    }),
  };
}

/** The plan of the person of the page in an epoch. */
export async function planOf(page: Page, server: Server, epochId: string) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId })))
      .plan!;
  } finally {
    rpc.close();
  }
}

/** The status and the reason a call ends with: OK, or `<code>:<message>`. */
export const outcome = (call: Promise<unknown>): Promise<string> =>
  call.then(
    () => 'OK',
    (error: { code?: number; message?: string }) => `${error.code}:${error.message}`,
  );

/** The year planning of the school year, as the office's list reads it. */
export async function yearPlanningOf(rpc: RawRpc): Promise<string> {
  const list = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listEpochs, { yearId: '' }));
  const d = list.yearPlanningFrom;
  return d ? `${d.year}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}` : '';
}

/** The audit rows of the year planning as "before → after", oldest first. */
export async function yearAudit(rpc: RawRpc): Promise<string[]> {
  const trail = await firstValueFrom(
    rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
      from: undefined,
      to: undefined,
      actorUserId: '',
      actions: ['SETTINGS_CHANGED'],
      overridesOnly: false,
      pageToken: '',
      limit: 0,
    }),
  );
  return trail.entries
    .filter((e) => e.field === 'year_planning')
    .map((e) => `${e.before} → ${e.after}`)
    .reverse();
}
