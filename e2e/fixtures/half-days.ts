import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PersonStatus } from '../../frontend/src/gen/schulkern/core/v1/people';
import { ScheduleServiceDefinition } from '../../frontend/src/gen/schulkern/schedules/v1/schedules';
import type { Server } from './harness';
import type { RawRpc } from './rpc';
import { seed } from './seed';

/**
 * The half-days of UJ-02 (feature schedules, milestone 5B) as the pages show them. The day is the journey's, Monday 2026-10-05,
 * 19:40; Leo attends six half-days, Mael seven, Nora eight, and their enrollments end with the last school day of the seed.
 */
export const EVENING = '2026-10-05T19:40:00+02:00';

/** Sets the clock to the journey's evening. */
export async function journeyEvening(server: Server): Promise<void> {
  await server.clock.set(EVENING);
  await server.quiesce();
}

/** The half-days by their place in the week: 0–4 Monday to Friday morning, 5–9 Monday to Friday afternoon. */
export const HALF = { monMorning: 0, friMorning: 4, tueAfternoon: 6, wedAfternoon: 7, thuAfternoon: 8 } as const;

/** The week of a child of the seed ("1111001010"). */
export const weekOf = (name: string): string => seed.halfDays.find((h) => h.name === name)!.week;

/** "02.07.2027": the last day of every enrollment of the seed. */
export const LAST_DAY = seed.calendar.lastDay.split('-').reverse().join('.');

/** The week a part of a page shows: the cells that are attended, as ten characters 0 or 1. */
export async function shownWeek(page: Page, part: string): Promise<string> {
  const states = await page
    .getByTestId(part)
    .first()
    .getByTestId('halfdays.cell')
    .evaluateAll((cells) => cells.map((c) => (c as HTMLElement).dataset['state']));
  return states.map((s) => (s === 'on' || s === 'new' ? '1' : '0')).join('');
}

/** The middays a part of a page shows, Monday to Friday, as five characters 0 or 1; empty when it has no such row. */
export async function shownMiddays(page: Page, part: string): Promise<string> {
  const states = await page
    .getByTestId(part)
    .first()
    .getByTestId('halfdays.noon')
    .evaluateAll((cells) => cells.map((c) => (c as HTMLElement).dataset['state']));
  return states.map((s) => (s === 'on' || s === 'new' ? '1' : '0')).join('');
}

/** Opens the *Stundenplan* of a child from her entry on *Start*. */
export async function openSchedule(page: Page, firstName: string): Promise<void> {
  await page.goto('/');
  await page.getByTestId('shell.child').filter({ hasText: firstName }).getByTestId('shell.child.halfDays').click();
  await expect(page.getByTestId('schedule.title')).toHaveText('Stundenplan');
  await expect(page.getByTestId('schedule.meta')).toContainText(firstName);
}

/** Opens the form, switches half-days, and fills the first day and the reason. */
export async function fillChange(
  page: Page,
  change: { flip: readonly number[]; from: string; reason: string },
): Promise<void> {
  await page.getByTestId('schedule.ask').click();
  for (const index of change.flip) await flip(page, index);
  await page.getByTestId('schedule.form.from').fill(change.from);
  await page.getByTestId('schedule.form.reason').fill(change.reason);
}

/** Switches one half-day of the form. */
export const flip = (page: Page, index: number) =>
  page.getByTestId('schedule.form').locator(`[data-e2e="halfdays.toggle"][data-index="${index}"]`).click();

/** The ID of a student of the roster as the office's client finds her. */
export async function childId(admin: RawRpc, name: string): Promise<string> {
  const people = MasterDataServiceDefinition;
  const list = await firstValueFrom(
    admin.transport.request(people, people.methods.listPeople, {
      kind: PersonKind.PERSON_KIND_STUDENT,
      query: name.split(' ')[1]!,
      classId: '',
      status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
      limit: 100,
      siteId: '',
    }),
  );
  return list.rows.find((r) => `${r.firstName} ${r.lastName}` === name)!.id;
}

/** The open requests as the school admin's client reads them. */
export async function openRequests(admin: RawRpc) {
  const service = ScheduleServiceDefinition;
  return (await firstValueFrom(admin.transport.request(service, service.methods.listScheduleRequests, {}))).open;
}
