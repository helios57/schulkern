import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/governance';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { withRpc } from './catalog';
import type { Server } from './harness';
import type { RawRpc } from './rpc';
import { createModule, epochOf, offer } from './warnings';

/**
 * The preconditions of the series (slice 2D.22; UJ-14.S28, E26, UJ-15.S41), written through the domain services as the school
 * admin: *Schulgarten* (Simon Hunziker, Thu W4, 1 WS, no maximum) released in each of Epochs 2–5 of 2026/27, its second
 * offering of Epoch 4 (group G2, Tue W4) and *Mathematik: Gleichungen* (Simon Hunziker, Epoch 3, Mon W5).
 */
const catalog = CatalogServiceDefinition;

export interface SeriesWorld {
  /** The epoch IDs by number. */
  epochs: Record<number, string>;
  /** The module ID of *Schulgarten*. */
  module: string;
  /** The offerings of *Schulgarten* by epoch number 2–5. */
  garten: Record<number, string>;
  /** The second offering of *Schulgarten* in Epoch 4 (group G2). */
  second: string;
  /** *Mathematik: Gleichungen* of Epoch 3. */
  equations: string;
}

export async function seriesWorld(admin: RawRpc): Promise<SeriesWorld> {
  const epochs: Record<number, string> = {};
  for (const n of [1, 2, 3, 4, 5]) epochs[n] = (await epochOf(admin, n)).id;
  const module = await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
  const maths = await createModule(
    admin,
    'Mathematik: Gleichungen',
    'Mathematik',
    ModuleKind.MODULE_KIND_GUIDED_TASKS,
    15,
  );
  const garten: Record<number, string> = {};
  for (const n of [2, 3, 4, 5]) {
    garten[n] = await offer(admin, module, 'Simon Hunziker', {
      epochId: epochs[n]!,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 4,
    });
  }
  return {
    epochs,
    module,
    garten,
    second: await offer(admin, module, 'Simon Hunziker', {
      epochId: epochs[4]!,
      weekday: 2,
      firstWindow: 4,
      lastWindow: 4,
      groupLabel: 'G2',
    }),
    equations: await offer(admin, maths, 'Simon Hunziker', {
      epochId: epochs[3]!,
      weekday: 1,
      firstWindow: 5,
      lastWindow: 5,
    }),
  };
}

/** Links the offerings as a series as the school admin of `rpc`. */
export async function linkSeries(
  rpc: RawRpc,
  offeringId: string,
  linkedOfferingIds: string[],
  wholeYear = false,
): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.saveOfferingSeries, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      linkedOfferingIds,
      wholeYear,
    }),
  );
}

/** The series of an offering as its epochs, "2–5", and whether it is *Nur für alle Epochen*; "" for none. */
export async function seriesOf(rpc: RawRpc, offeringId: string): Promise<string> {
  const got = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }));
  const s = got.offering?.series;
  return s ? `${s.firstEpoch}–${s.lastEpoch}${s.wholeYear ? ' ganzjährig' : ''}` : '';
}

/** The audit rows of the series as "before → after", oldest first (the page of the school admin). */
export async function seriesAudit(office: Page, server: Server): Promise<string[]> {
  return withRpc(office, server, async (rpc) => {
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
      .filter((e) => e.field === 'offering_series')
      .map((e) => `${e.before} → ${e.after}`)
      .reverse();
  });
}
