import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition, TimeWindowKind } from '../../frontend/src/gen/schulkern/core/v1/settings';
import type { RawRpc } from './rpc';
import { seed } from './seed';

/**
 * The preconditions of the time grids of slice 2D.10 (UJ-17.S69), written through the school admin's own
 * raw client as the setup of a step: the sites of UJ-17.S62 with their classes, the levels of UJ-17.S71 and
 * the two grids with their windows. The names and times are the seed's (backend/internal/seed/grids.go).
 */
const svc = SettingsServiceDefinition;
const people = MasterDataServiceDefinition;
const names = seed.grids;

const opened = async (rpc: RawRpc) =>
  (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;

/** UJ-17.S62: the two sites; *Basisstufe* and *3./4. Klasse* at the second, the other classes at the first. */
export async function setUpSites(rpc: RawRpc): Promise<void> {
  const first = await opened(rpc);
  const saved = await firstValueFrom(
    rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: first.version,
      section: {
        $case: 'sites',
        sites: {
          sites: names.sites.map((s) => ({ id: '', name: s.name, inUse: false })),
          classes: [],
          rooms: [],
          travel: [],
        },
      },
    }),
  );
  const second = saved.settings!.sites.find((s) => s.name === names.sites[1]!.name)!;
  const classes = (await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}))).classes;
  const rooms = (await opened(rpc)).rooms.filter((r) => names.secondSiteRooms.some((p) => p.name === r.name));
  await firstValueFrom(
    rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: saved.settings!.version,
      section: {
        $case: 'sites',
        sites: {
          sites: saved.settings!.sites,
          classes: classes
            .filter((c) => names.secondSiteClasses.some((p) => p.name === c.name))
            .map((c) => ({ id: c.id, siteId: second.id, fromSiteId: '' })),
          rooms: rooms.map((r) => ({ id: r.id, siteId: second.id, fromSiteId: '' })),
          travel: [],
        },
      },
    }),
  );
}

/** UJ-17.S71: *Unterstufe*, *Mittelstufe* and *Oberstufe* in place of *Primarschule* and *Orientierungsschule*. */
export async function setUpLevels(rpc: RawRpc): Promise<void> {
  const now = await opened(rpc);
  const keep = now.levels.filter((l) => l.gradeTo <= 2);
  await firstValueFrom(
    rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: now.version,
      section: {
        $case: 'levels',
        levels: {
          levels: [
            ...keep.map((l) => ({ id: l.id, name: l.name, gradeFrom: l.gradeFrom, gradeTo: l.gradeTo })),
            ...names.levels.map((l) => ({ id: '', name: l.name, gradeFrom: l.from, gradeTo: l.to })),
          ],
          gradeLabels: now.gradeLabels,
        },
      },
    }),
  );
}

/** One grid of the seed, by index, with its windows Monday to Friday; returns its ID. */
export async function addGrid(rpc: RawRpc, index: number): Promise<string> {
  return addGridOf(rpc, names.grids[index]!);
}

/** A grid by its definition (the seed's), with its windows Monday to Friday; returns its ID. */
export async function addGridOf(rpc: RawRpc, def: (typeof names.grids)[number]): Promise<string> {
  const now = await opened(rpc);
  const saved = await firstValueFrom(
    rpc.transport.request(svc, svc.methods.saveTimeGrid, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: now.version,
      gridId: '',
      name: def.name,
      siteId: def.site && now.sites.find((s) => s.name === def.site)!.id,
      levelId: def.level && now.levels.find((l) => l.name === def.level)!.id,
    }),
  );
  await firstValueFrom(
    rpc.transport.request(svc, svc.methods.saveTimeWindows, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: saved.settings!.version,
      gridId: saved.gridId,
      overrideReason: '',
      timeWindows: [1, 2, 3, 4, 5].flatMap((weekday) =>
        def.windows.map((w) => ({
          id: '',
          weekday,
          position: 0,
          startsAt: w.start,
          endsAt: w.end,
          kind: TimeWindowKind.TIME_WINDOW_KIND_MODULE,
          label: '',
          inUse: false,
          uses: 0,
          enrolments: 0,
          openUses: 0,
          gridId: saved.gridId,
        })),
      ),
    }),
  );
  return saved.gridId;
}

/** The whole set-up of UJ-17.S69's result: sites, levels and both grids; the IDs of the grids by name. */
export async function setUpGrids(rpc: RawRpc): Promise<Record<string, string>> {
  await setUpSites(rpc);
  await setUpLevels(rpc);
  const ids: Record<string, string> = {};
  for (const [i, g] of names.grids.entries()) ids[g.name] = await addGrid(rpc, i);
  return ids;
}

/** The ID of a grid by name, from the settings as the caller reads them. */
export async function gridId(rpc: RawRpc, name: string): Promise<string> {
  return (await opened(rpc)).timeGrids.find((g) => g.name === name)!.id;
}
