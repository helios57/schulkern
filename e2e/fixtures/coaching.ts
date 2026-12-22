import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition, TimeWindowKind } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition, type CoachingSettings } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { gridId } from './grids';
import type { RawRpc } from './rpc';
import { seed } from './seed';

/**
 * The coaching settings of UJ-17.S90 and the windows they refer to, read and written through a raw client of the school
 * admin (slice 2F.9c). The windows are those of the seed's *Standardraster*: Tuesday and Thursday `11:00-12:00` are the
 * third window of their day, and Wednesday and Friday `11:00-11:45` are the fixed block *Coaching*.
 */
const catalog = CatalogServiceDefinition;
const settings = SettingsServiceDefinition;

/** The windows of the *Standardraster*, by weekday and start. */
export async function standardWindows(
  rpc: RawRpc,
): Promise<{ id: string; weekday: number; start: string; fixed: boolean }[]> {
  const now = (await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}))).settings!;
  const grid = await gridId(rpc, seed.grids.defaultName);
  return now.timeWindows
    .filter((w) => w.gridId === grid)
    .map((w) => ({
      id: w.id,
      weekday: w.weekday,
      start: w.startsAt,
      fixed: w.kind === TimeWindowKind.TIME_WINDOW_KIND_FIXED,
    }));
}

/** Saves the coaching settings of a grid. */
export async function saveCoaching(rpc: RawRpc, value: CoachingSettings): Promise<CoachingSettings | undefined> {
  const saved = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.saveCoachingSettings, {
      idempotencyKey: crypto.randomUUID(),
      opened: undefined,
      settings: value,
    }),
  );
  return saved.settings;
}

/** The stored coaching settings of a grid. */
export async function coachingOf(rpc: RawRpc, grid: string): Promise<CoachingSettings> {
  const list = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.listCoachingSettings, { gridId: grid }),
  );
  return list.settings[0]!;
}
