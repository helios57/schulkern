import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  BusDirection,
  BusRoute,
  BusRouteServiceDefinition,
  SaveBusRouteRequest,
  SetStudentRidesRequest,
} from '../../frontend/src/gen/schulkern/bus/v1/routes';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { withRpc } from './catalog';
import type { Server } from './harness';

// The bus of the journeys (UJ-03): Route Nord with the stops of Mael's two households, saved over the raw client of the school admin.

export const bus = BusRouteServiceDefinition;
export const OUT = BusDirection.BUS_DIRECTION_OUT;

/** Route Nord: every weekday to the school, home on every weekday but Wednesday. */
export async function routeNord(page: Page, server: Server, seats: number, driverUserId = ''): Promise<BusRoute> {
  let saved: BusRoute | undefined;
  await withRpc(page, server, async (rpc) => {
    const route = BusRoute.fromPartial({
      name: 'Route Nord',
      seats,
      driverUserId,
      timetables: [
        {
          outWeekdays: [1, 2, 3, 4, 5],
          arrivesAt: '07:50',
          homeWeekdays: [1, 2, 4, 5],
          departsAt: '15:50',
          stops: [
            { name: 'Hofmatt Abzweigung', outTime: '07:20', homeTime: '16:10' },
            { name: 'Dorfplatz', outTime: '07:28', homeTime: '15:58' },
            { name: 'Thun Bahnhof', outTime: '07:35', homeTime: '15:55' },
          ],
        },
      ],
    });
    const request = SaveBusRouteRequest.fromPartial({ idempotencyKey: crypto.randomUUID(), route });
    saved = (await firstValueFrom(rpc.transport.request(bus, bus.methods.saveBusRoute, request))).route;
  });
  return saved!;
}

/** The stops of the timetable that holds. */
export const stopsOf = (route: BusRoute) => route.timetables[0]!.stops;

/** Sets the rides of a child from a day on (the start of the fixtures without one), as the office. */
export async function rides(
  page: Page,
  server: Server,
  student: string,
  list: { weekday: number; direction: BusDirection; stopId: string }[],
  fromDay = { year: 2027, month: 1, day: 11 },
): Promise<void> {
  await withRpc(page, server, async (rpc) => {
    const all = (await firstValueFrom(rpc.transport.request(bus, bus.methods.listBusRiders, { routeId: '' }))).riders;
    const child = all.find((r) => r.studentName === student)!;
    await firstValueFrom(
      rpc.transport.request(
        bus,
        bus.methods.setStudentRides,
        SetStudentRidesRequest.fromPartial({
          idempotencyKey: crypto.randomUUID(),
          studentId: child.studentId,
          fromDay,
          rides: list,
          version: child.version,
        }),
      ),
    );
  });
}

/** The school year 2027/28, entered by the school admin while 2026/27 runs, and released. */
export async function saveNextYear(page: Page, server: Server): Promise<void> {
  const settings = SettingsServiceDefinition;
  await withRpc(page, server, async (rpc) => {
    const now = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: now.settings!.version,
        section: {
          $case: 'calendar',
          calendar: {
            yearId: '',
            firstDay: { year: 2027, month: 8, day: 16 },
            lastDay: { year: 2028, month: 7, day: 7 },
            holidays: [],
            released: false,
          },
        },
      }),
    );
  });
  await server.releaseYear();
}
