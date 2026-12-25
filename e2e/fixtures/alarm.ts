import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { AttendanceServiceDefinition } from '../../frontend/src/gen/schulkern/safety/v1/attendance';
import {
  EvacuationGroup,
  EvacuationKind,
  EvacuationState,
  type GetEvacuationResponse,
} from '../../frontend/src/gen/schulkern/safety/v1/evacuation';
import { withRpc } from './catalog';
import type { Server } from './harness';
import { planned, twoSites } from './staff-plan';

/** The assembly point of UJ-09 (slice 7B.4). Claudia Schmid of the care and Petra Lang are planned at Lernwil, on Tuesday 2027-01-12 for all of the day. */
const service = AttendanceServiceDefinition;
const [PRESENT, MISSING, OPEN] = [
  EvacuationState.EVACUATION_STATE_PRESENT,
  EvacuationState.EVACUATION_STATE_MISSING,
  EvacuationState.EVACUATION_STATE_OPEN,
];

/** Tuesday 12 January 2027: half a minute past "HH:MM", because a tap is counted back from when it arrives and the clock of the server stands still. */
export const tapsAt = (time: string) => `2027-01-12T${time}:30+01:00`;

export async function plannedAtLernwil(admin: Page, server: Server, more: readonly string[] = []): Promise<void> {
  await twoSites(admin, server);
  await planned(admin, server, [
    { name: 'Claudia Schmid', site: 'Lernwil', level: '' },
    { name: 'Petra Lang', site: 'Lernwil', level: 'Orientierungsschule' },
    ...more.map((name) => ({ name, site: 'Lernwil', level: '' })),
  ]);
}

/** Opens the start of an alarm at a site from *Wer ist da*, as in an emergency: two taps. */
export async function openStart(page: Page, site = ''): Promise<void> {
  await page.goto('/attendance');
  if (site) await page.getByTestId('attendance.site').selectOption(site);
  await page.getByTestId('attendance.alarm').click();
  await expect(page.getByTestId('alarm.start.title')).toHaveText(`Sammelplatz ${site || 'Lernwil'}`);
}

/** Starts one there; the answer is its ID. */
export async function startAlarm(page: Page, what: 'emergency' | 'drill', site = ''): Promise<string> {
  await openStart(page, site);
  await page.getByTestId(`alarm.start.${what}`).click();
  await expect(page.getByTestId('alarm.since')).toBeVisible();
  return alarmId(page);
}

/** Starts one by RPC, where the start is not what the test is about. */
export async function startByRpc(
  page: Page,
  server: Server,
  what: 'emergency' | 'drill',
  site = 'Lernwil',
): Promise<string> {
  return withRpc(page, server, async ({ transport }) => {
    const { sites } = await firstValueFrom(
      transport.request(service, service.methods.getAttendance, { day: undefined, part: 0, siteId: '' }),
    );
    const kind = what === 'drill' ? EvacuationKind.EVACUATION_KIND_DRILL : EvacuationKind.EVACUATION_KIND_EMERGENCY;
    const siteId = sites.find((s) => s.name === site)!.id;
    const request = { idempotencyKey: crypto.randomUUID(), kind, siteId, agoMs: 0n };
    return (await firstValueFrom(transport.request(service, service.methods.startEvacuation, request))).evacuationId;
  });
}

export const alarmId = (page: Page): string => new URL(page.url()).pathname.split('/').at(-1)!;

export const openAlarm = async (page: Page, id: string): Promise<void> => {
  await page.goto(`/attendance/assembly/${id}`);
  await expect(page.getByTestId('alarm.since')).toBeVisible();
};

export async function readAlarm(page: Page, server: Server, evacuationId: string): Promise<GetEvacuationResponse> {
  return withRpc(page, server, ({ transport }) =>
    firstValueFrom(transport.request(service, service.methods.getEvacuation, { evacuationId })),
  );
}

/** Ticks everybody who is expected but these, and with `beside` also those who have just left or are about to come, as one of the colleagues does. */
export async function tickTheRest(
  page: Page,
  server: Server,
  evacuationId: string,
  but: readonly string[] = [],
  beside = false,
): Promise<void> {
  await withRpc(page, server, async ({ transport }) => {
    const { people } = await firstValueFrom(
      transport.request(service, service.methods.getEvacuation, { evacuationId }),
    );
    const groups = [
      EvacuationGroup.EVACUATION_GROUP_EXPECTED,
      ...(beside ? [EvacuationGroup.EVACUATION_GROUP_JUST_LEFT, EvacuationGroup.EVACUATION_GROUP_ABOUT_TO_COME] : []),
    ];
    const marks = people
      .filter((p) => (p.state === OPEN && groups.includes(p.group)) || p.state === MISSING)
      .filter((p) => !but.includes(p.fullName))
      .map((p) => ({
        id: crypto.randomUUID(),
        personId: p.id,
        state: PRESENT,
        replaces: p.ticks.map((t) => t.id),
        agoMs: 0n,
        firstName: '',
        lastName: '',
      }));
    await firstValueFrom(transport.request(service, service.methods.markEvacuation, { evacuationId, marks }));
  });
}

/** Ends an alarm by RPC, as the page would: with whoever is missing and whoever nobody has asked about. */
export async function endByRpc(page: Page, server: Server, evacuationId: string, told = 'Karin Tobler'): Promise<void> {
  const { people } = await readAlarm(page, server, evacuationId);
  const G = EvacuationGroup;
  const missing = people.filter(
    (p) => p.state === MISSING || (p.state === OPEN && p.group === G.EVACUATION_GROUP_EXPECTED),
  );
  const asked = people.filter(
    (p) => p.state === OPEN && [G.EVACUATION_GROUP_JUST_LEFT, G.EVACUATION_GROUP_ABOUT_TO_COME].includes(p.group),
  );
  await withRpc(page, server, ({ transport }) =>
    firstValueFrom(
      transport.request(service, service.methods.endEvacuation, {
        idempotencyKey: crypto.randomUUID(),
        evacuationId,
        told,
        missingIds: missing.map((p) => p.id),
        unsettledIds: asked.map((p) => p.id),
      }),
    ),
  );
}

/** Somebody among the missing, by the name on the list ("Mia R."). */
export const isMissing = (page: Page, name: string) =>
  page.getByTestId('alarm.missing.person').filter({ hasText: name });
export const isThere = (page: Page, name: string) => page.getByTestId('alarm.there.person').filter({ hasText: name });
export const beside = (page: Page, group: 'left' | 'coming' | 'away', name: string) =>
  page.getByTestId(`alarm.beside.${group}`).getByTestId('alarm.beside.person').filter({ hasText: name });

export const tick = (page: Page, name: string) => isMissing(page, name).getByTestId('alarm.tick').click();
