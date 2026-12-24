import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { ScheduleServiceDefinition } from '../../frontend/src/gen/schulkern/schedules/v1/schedules';
import { withRpc } from './catalog';
import { openRequests } from './half-days';
import type { Server } from './harness';
import { signInByLink } from './login';
import type { Mail } from './mail';

// The preconditions of *Wer ist da* (UJ-09, slice 7B.3): the week of a child, asked by a guardian and approved by the school admin.

/** Tuesday 12 January 2027, "HH:MM" in Zurich. */
export const tuesdayAt = (time: string) => `2027-01-12T${time}:00+01:00`;

/** The guardian asks for the week of her only child ("1111100000" with the added middays "00000") from a day on, and the school admin approves it. */
export async function changeWeek(
  people: { guardian: Page; admin: Page },
  server: Server,
  mail: Mail,
  guardian: string,
  week: { studentId: string; halfDays: string; middays: string; from: LocalDate },
): Promise<void> {
  const service = ScheduleServiceDefinition;
  await signInByLink(people.guardian, server, mail, guardian);
  await withRpc(people.guardian, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(service, service.methods.requestScheduleChange, {
        idempotencyKey: crypto.randomUUID(),
        studentId: week.studentId,
        halfDays: week.halfDays,
        addedMiddays: week.middays,
        effectiveFrom: week.from,
        reason: 'Neue Belegung',
      }),
    ),
  );
  await withRpc(people.admin, server, async (rpc) => {
    const [open] = await openRequests(rpc);
    await firstValueFrom(
      rpc.transport.request(service, service.methods.approveScheduleChange, {
        idempotencyKey: crypto.randomUUID(),
        requestId: open!.id,
        scheduleVersion: open!.preview!.scheduleVersion,
        overrideReason: 'So vereinbart',
      }),
    );
  });
}

/** The names on the list, or in one of the groups below it. */
export const names = (page: Page, where = 'attendance.group') => page.getByTestId(where).locator('li');
