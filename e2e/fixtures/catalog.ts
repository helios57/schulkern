import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../frontend/src/gen/schulkern/epochs/v1/offerings';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';

// The offerings the epoch steps of slice 2A.7 start from (UJ-17.S30, S31, E16): written through the
// school admin's raw client, as the office would with *Angebot erstellen*, each for the teacher who
// wrote the module. The seed has no offerings (backend/internal/seed), so each test makes its own.

const catalog = CatalogServiceDefinition;

/** Runs fn with a raw client of the page's person and closes it. */
export async function withRpc<T>(
  page: Pick<Page, 'request'>,
  server: Server,
  fn: (rpc: RawRpc) => Promise<T>,
): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await fn(rpc);
  } finally {
    rpc.close();
  }
}

/** An offering the office writes: module title, weekday (0 without a fixed time), windows and the rest. */
export interface PlannedOffering {
  title: string;
  weekday: number;
  first?: number;
  last?: number;
  group?: string;
  min?: number;
  max?: number;
  state?: 'draft' | 'released' | 'cancelled';
}

/**
 * Writes the offerings into an epoch (by number) as the school admin, for the module's author, and
 * releases or cancels them as planned, each in the next room of the settings, so no two released
 * offerings share a room at one time (ROOM_BUSY, UJ-02.E7). Returns their IDs in order.
 */
export async function writeOfferings(rpc: RawRpc, epochNumber: number, planned: readonly PlannedOffering[]) {
  const modules = (
    await firstValueFrom(
      rpc.transport.request(ModuleServiceDefinition, ModuleServiceDefinition.methods.listAllModules, {
        archived: false,
        applyScope: false,
      }),
    )
  ).modules;
  const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
  const settings = (
    await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
    )
  ).settings!;
  const epochId = mine.epochs.find((e) => e.number === epochNumber)!.id;
  const ids: string[] = [];
  for (const p of planned) {
    const module = modules.find((m) => m.title === p.title)!;
    const created = await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.createOffering, {
        idempotencyKey: crypto.randomUUID(),
        moduleId: module.id,
        teacherId: module.ownerUserId,
        fields: OfferingFields.fromPartial({
          epochId,
          noFixedTime: p.weekday === 0,
          weekday: p.weekday,
          firstWindow: p.weekday ? (p.first ?? 1) : 0,
          lastWindow: p.weekday ? (p.last ?? p.first ?? 1) : 0,
          groupLabel: p.group ?? '',
          minParticipants: p.min ?? 0,
          maxParticipants: p.max ?? 0,
          roomId: settings.rooms[ids.length % settings.rooms.length]?.id ?? '',
        }),
      }),
    );
    const id = created.offering!.id;
    ids.push(id);
    if ((p.state ?? 'released') === 'draft') continue;
    await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.releaseOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId: id,
        overrideReason: '',
      }),
    );
    if (p.state === 'cancelled')
      await firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.cancelOffering, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: id,
          overrideReason: '',
          message: '',
          preview: false,
          onlyIfEmpty: false,
        }),
      );
  }
  return ids;
}

/**
 * The catalog of Epoch 2 for UJ-17.S30 and S31: 22 offerings, seven on Tuesday (two of the subject
 * Gestalten: Zeichnen with at most 10, Töpfern with at least 6), two without a fixed time, Lukas's
 * draft Holzwerkstatt III on Monday and the cancelled Theater on Thursday. Six are Lukas's.
 */
export const EPOCH2: readonly PlannedOffering[] = [
  { title: 'Mathematik: Prozentrechnen', weekday: 1, first: 1 },
  { title: 'Geschichte: Entdeckungen', weekday: 1, first: 2 },
  { title: 'Englisch A2', weekday: 1, first: 3 },
  { title: 'Geometrie: Dreiecke', weekday: 1, first: 4 },
  { title: 'Holzwerkstatt III', weekday: 1, first: 5, max: 8, state: 'draft' },
  { title: 'Französisch B1', weekday: 2, first: 1 },
  { title: 'Geografie: Alpen', weekday: 2, first: 2, group: 'G1' },
  { title: 'Geografie: Alpen', weekday: 2, first: 3, group: 'G2' },
  { title: 'Zeichnen', weekday: 2, first: 3, max: 10 },
  { title: 'Holzwerkstatt II', weekday: 2, first: 4, last: 5, min: 6, max: 12 },
  { title: 'Töpfern', weekday: 2, first: 4, min: 6 },
  { title: 'Naturlehre: Wasser', weekday: 2, first: 5, group: 'G1' },
  { title: 'Deutsch: Erzählen', weekday: 3, first: 1 },
  { title: 'Deutsch: Rechtschreibung', weekday: 3, first: 2 },
  { title: 'Naturlehre: Wasser', weekday: 4, first: 1, group: 'G2' },
  { title: 'Holzwerkstatt I', weekday: 4, first: 2 },
  { title: 'Englisch A2', weekday: 4, first: 3, group: 'G2' },
  { title: 'Theater', weekday: 4, first: 4, last: 5, state: 'cancelled' },
  { title: 'Mathematik: Prozentrechnen', weekday: 5, first: 1, group: 'G2' },
  { title: 'Geschichte: Entdeckungen', weekday: 5, first: 2, group: 'G2' },
  { title: 'Deutsch: Lesetagebuch', weekday: 0 },
  { title: 'Französisch B1', weekday: 0, group: 'G2' },
];
