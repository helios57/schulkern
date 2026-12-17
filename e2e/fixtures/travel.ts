import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { setUpSites } from './grids';
import type { RawRpc } from './rpc';
import { createModule, moduleId, moveWindow, offer } from './warnings';

/**
 * The preconditions of the travel time between sites (slice 2E.9; UJ-17.S87, E71, UJ-15.S45, E31, UJ-14.E30; REQ-CUST-ACAD-050),
 * written through the domain services as the school admin: the sites of UJ-17.S62 (the room *Werkraum* at *Spielhausen*, every
 * other room at *Lernwil*), the window of Epoch 3 open on 2026-12-01 and, on Monday, *Schulgarten* (Simon Hunziker, `09:00`–`10:00`,
 * *Zimmer 2* at *Lernwil*), *Zeichnen* (Ruth Ammann, `10:30`–`11:30`, *Werkraum* at *Spielhausen*) and *Lauftreff* (Lukas Meier,
 * `10:30`–`11:30`, *Zimmer 2* at *Lernwil*). *Zeichnen* is 30 minutes after *Schulgarten* at the other site.
 */
export const TRAVEL_DAY = '2026-12-01T09:00:00+01:00';

const svc = SettingsServiceDefinition;

/** Sets the travel time between the two sites (0 removes it) as the school admin. */
export async function setTravel(admin: RawRpc, minutes: number): Promise<void> {
  const settings = (await firstValueFrom(admin.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
  const [a, b] = settings.sites;
  await firstValueFrom(
    admin.transport.request(svc, svc.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: settings.version,
      section: {
        $case: 'sites',
        sites: {
          sites: settings.sites,
          classes: [],
          rooms: [],
          travel: minutes > 0 ? [{ siteA: a!.id, siteB: b!.id, minutes }] : [],
        },
      },
    }),
  );
}

/** The sites and the Monday offerings of Epoch 3; returns the offering IDs by module title. */
export async function travelWorld(admin: RawRpc): Promise<Record<string, string>> {
  await setUpSites(admin);
  const settings = (await firstValueFrom(admin.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
  const room = (name: string) => settings.rooms.find((r) => r.name === name)!.id;
  const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
  const ids: Record<string, string> = {};
  for (const [title, teacher, start, end, where] of [
    ['Schulgarten', 'Simon Hunziker', '09:00', '10:00', 'Zimmer 2'],
    ['Zeichnen', 'Ruth Ammann', '10:30', '11:30', 'Werkraum'],
    ['Lauftreff', 'Lukas Meier', '10:30', '11:30', 'Zimmer 2'],
  ] as const) {
    if (title !== 'Zeichnen') await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10);
    ids[title] = await offer(admin, await moduleId(admin, title), teacher, {
      epochId,
      weekday: 1,
      ownStart: start,
      ownEnd: end,
      roomId: room(where),
    });
  }
  return ids;
}
