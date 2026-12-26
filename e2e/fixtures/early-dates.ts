import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  YearPart,
  YearPartAudience,
  YearPartServiceDefinition,
} from '../../frontend/src/gen/schulkern/core/v1/year_parts';
import { type Written, dates, listDates, localDate, writeDates } from './dates';
import type { Server } from './harness';
import { withRpc } from './health';
import { setUpPlaces } from './lists';
import { type StoredSession, signIn, storedFactor } from './login';
import type { Mail } from './mail';
import { inPreparation } from './school-year';
import { seed } from './seed';

// The dates of 2027/28 while it is in preparation (UJ-07.S37 to S40, E39): the day is Monday 10.05.2027.

export const parts = YearPartServiceDefinition;
export const DATES = YearPart.YEAR_PART_DATES;
export const TODAY = '2027-05-10';

/** The dates the steps start from: one for everybody, one of a level and a draft. */
export const NEXT: readonly Written[] = [
  { kind: 'Schulanfang', title: 'Schulanfang', on: '2027-08-16', time: ['08:15', '11:45'] },
  { kind: 'Elternabend', title: 'Elternabend', on: '2027-09-14', time: ['19:00', '21:00'] },
  { kind: 'Aufführung', title: 'Theater', on: '2028-03-17', draft: true },
];

/** The school admin is signed in on the page and has prepared 2027/28 with these dates; returns the ID of the year and those of the dates. */
export async function prepareDates(
  page: Page,
  server: Server,
  mail: Mail,
  list: readonly Written[] = NEXT,
): Promise<{ year: string; ids: string[] }> {
  await inPreparation(page, server, mail, TODAY);
  await setUpPlaces(page, server);
  const year = await nextYear(page, server);
  return { year, ids: await writeDates(page, server, list, year) };
}

/** The ID of the year in preparation. */
export function nextYear(page: Page, server: Server): Promise<string> {
  return withRpc(page, server, async (rpc) => (await listDates(rpc)).years.find((y) => y.name === '2027/28')!.id);
}

/** A holiday from a calendar file, which is a draft until its release. */
export async function draftHoliday(admin: Page, server: Server, yearId: string): Promise<void> {
  const day = (name: string, on: string) => `${name};VALUE=DATE:${on}`;
  const event = ['UID:h', 'SUMMARY:Skiferien', day('DTSTART', '20280214'), day('DTEND', '20280226')];
  const file = Buffer.from(
    ['BEGIN:VCALENDAR', 'VERSION:2.0', 'BEGIN:VEVENT', ...event, 'END:VEVENT', 'END:VCALENDAR', ''].join('\r\n'),
  );
  await withRpc(admin, server, async (rpc) => {
    const { entries } = await firstValueFrom(
      rpc.transport.request(dates, dates.methods.previewHolidayFile, { yearId, file }),
    );
    const idempotencyKey = crypto.randomUUID();
    const choices = entries.map(({ key, state, rowVersion }) => ({ key, state, rowVersion }));
    await firstValueFrom(
      rpc.transport.request(dates, dates.methods.importHolidayFile, { idempotencyKey, yearId, file, choices }),
    );
  });
}

/** Signs in a persona of the staff on this day, whose stored session is over by now. */
export async function asStaff(page: Page, server: Server, mail: Mail, who: StoredSession & keyof typeof seed.people) {
  storedFactor(server, who, seed.people[who].email);
  await signIn(page, server, mail, seed.people[who].email);
}

/** The school admin gives the dates to the whole team, to be confirmed by a day. */
export async function releaseDates(admin: Page, server: Server, yearId: string, deadline?: string): Promise<void> {
  await withRpc(admin, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(parts, parts.methods.saveYearPart, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        part: DATES,
        rowVersion: 0n,
        audience: YearPartAudience.YEAR_PART_AUDIENCE_TEAM,
        places: [],
        userIds: [],
        deadline: deadline ? localDate(deadline) : undefined,
        finishDrafts: false,
      }),
    ),
  );
}

/** Opens the dates of the year in preparation. */
export async function openNext(page: Page, year: string): Promise<void> {
  await page.goto(`/dates?year=${year}`);
}
