import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { DayPart, StaffPlanServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/staff_plan';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { StaffMealServiceDefinition } from '../../frontend/src/gen/schulkern/meals/v1/staff';
import type { Server } from './harness';
import { key } from './meals';
import { rawRpc } from './rpc';

// What the journeys of the flat rate and of the lunch of the staff need beside the lunch (UJ-03.S87, S90, E88).

/** The school admin has entered the phone number of the office. */
export async function officePhone(admin: Page, server: Server, phone: string): Promise<void> {
  const rpc = await rawRpc(admin.request, server.url);
  const { methods } = SettingsServiceDefinition;
  try {
    const { settings } = await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, methods.getSchoolSettings, {}),
    );
    await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, methods.saveSchoolSettings, {
        idempotencyKey: key(),
        expectedVersion: settings!.version,
        section: { $case: 'school', school: { ...settings!.school!, phone } },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The office enters that a member of the staff is away for whole days; the answer is her ID. */
export async function awayFor(
  office: Page,
  server: Server,
  personId: string,
  firstDay: LocalDate,
  lastDay: LocalDate,
): Promise<void> {
  const rpc = await rawRpc(office.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(StaffPlanServiceDefinition, StaffPlanServiceDefinition.methods.saveStaffAbsence, {
        idempotencyKey: key(),
        absenceId: '',
        expectedVersion: 0n,
        personId,
        firstDay,
        lastDay,
        parts: [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON],
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The ID of the signed-in person of a page. */
export async function ownId(page: Page): Promise<string> {
  const person = (await (await page.request.get('/auth/session')).json()) as { id: string };
  return person.id;
}

/** The office takes a day out of the weekly lunch of somebody. */
export async function dayWithout(office: Page, server: Server, personId: string, day: LocalDate): Promise<void> {
  const rpc = await rawRpc(office.request, server.url);
  const { cancelStaffMeal: cancel } = StaffMealServiceDefinition.methods;
  try {
    const request = cancel.requestType.fromPartial({ idempotencyKey: key(), personId, day });
    await firstValueFrom(rpc.transport.request(StaffMealServiceDefinition, cancel, request));
  } finally {
    rpc.close();
  }
}
