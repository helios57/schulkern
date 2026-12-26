import type { Page } from '@playwright/test';
import { firstValueFrom, takeWhile, toArray } from 'rxjs';
import { SchoolDatesServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/dates';
import { EventServiceDefinition } from '../../frontend/src/gen/schulkern/events/v1/events';
import { expect } from '../fixtures';
import type { Server } from './harness';
import { withRpc } from './health';
import { openEntry } from './nav';
import type { RawRpc } from './rpc';
import { seed } from './seed';

// The dates of the school year (UJ-17.S142 to S148, E144): written through the calls of the school admin, in the school with two sites (lists.ts, setUpPlaces).

export const dates = SchoolDatesServiceDefinition;
export const [LERNWIL, SPIELHAUSEN] = seed.grids.sites.map((s) => s.name) as [string, string];

/** An ISO day as the calls take it. */
export function localDate(iso: string): { year: number; month: number; day: number } {
  const [year, month, day] = iso.split('-').map(Number) as [number, number, number];
  return { year, month, day };
}

/** A date by names: "Lernwil · Oberstufe", "Spielhausen" or "· Mittelstufe"; no place is the whole school. */
export interface Written {
  readonly kind: string;
  readonly title: string;
  readonly on: string;
  readonly to?: string;
  readonly time?: readonly [string, string];
  readonly place?: string;
  readonly where?: readonly string[];
  readonly team?: boolean;
  readonly draft?: boolean;
}

export const listDates = (rpc: RawRpc, yearId = '') =>
  firstValueFrom(rpc.transport.request(dates, dates.methods.listSchoolDates, { yearId }));

/** Writes dates of the running school year, or of another one, as the school admin; returns their IDs in the same order. */
export async function writeDates(
  admin: Page,
  server: Server,
  list: readonly Written[],
  ofYear = '',
): Promise<string[]> {
  return withRpc(admin, server, async (rpc) => {
    const { kinds, sites, levels, yearId } = await listDates(rpc, ofYear);
    const id = (of: readonly { id: string; name: string }[], name: string) => {
      const found = of.find((x) => x.name === name);
      expect(found, name).toBeDefined();
      return found!.id;
    };
    const made: string[] = [];
    for (const d of list) {
      const answer = await firstValueFrom(
        rpc.transport.request(dates, dates.methods.saveSchoolDate, {
          idempotencyKey: crypto.randomUUID(),
          yearId,
          date: {
            id: '',
            rowVersion: 0n,
            kindId: id(kinds, d.kind),
            title: d.title,
            firstDay: localDate(d.on),
            lastDay: localDate(d.to ?? d.on),
            startsAt: d.time?.[0] ?? '',
            endsAt: d.time?.[1] ?? '',
            place: d.place ?? '',
            note: '',
            places: (d.where ?? []).map((text) => {
              const [site = '', level = ''] = text.split(' · ');
              return { siteId: site ? id(sites, site) : '', levelId: level ? id(levels, level) : '' };
            }),
            teamOnly: d.team ?? false,
            draft: d.draft ?? false,
            dayOff: false,
            children: [],
            movedFrom: undefined,
            movedFromLast: undefined,
            replaces: '',
            outdated: false,
            together: false,
            team: [],
          },
          correction: false,
        }),
      );
      made.push(answer.id);
    }
    return made;
  });
}

/** Enters members of the team on a date by their names, as somebody of the office. */
export async function enterTeam(office: Page, server: Server, dateId: string, names: readonly string[]): Promise<void> {
  await withRpc(office, server, async (rpc) => {
    const { staff } = await listDates(rpc);
    const addUserIds = names.map((name) => staff.find((s) => s.name === name)!.userId);
    await firstValueFrom(
      rpc.transport.request(dates, dates.methods.changeDateTeam, {
        idempotencyKey: crypto.randomUUID(),
        dateId,
        addUserIds,
        removeUserIds: [],
      }),
    );
  });
}

/**
 * What the stream of live updates brings somebody while `run` runs: the types of the events, and everything as text. Her stream resumes where it stood
 * before, so nothing is missed and nothing waited for.
 */
export async function eventsDuring(
  page: Page,
  server: Server,
  run: () => Promise<void>,
): Promise<{ types: string[]; text: string }> {
  return withRpc(page, server, async (rpc) => {
    const from = (lastSeenPubSeq: bigint) =>
      rpc.transport.request(EventServiceDefinition, EventServiceDefinition.methods.subscribe, { lastSeenPubSeq });
    const { head } = await firstValueFrom(from(0n));
    await run();
    await server.quiesce();
    const last = (await firstValueFrom(from(0n))).head;
    if (last === head) return { types: [], text: '' };
    let seen = head;
    const batches = await firstValueFrom(
      from(head).pipe(
        takeWhile((b) => (seen = b.head) < last, true),
        toArray(),
      ),
    );
    expect(seen).toBe(last);
    const events = batches.flatMap((b) => b.events);
    return {
      types: events.map((e) => e.type),
      text: events.map((e) => `${e.entityId} ${Buffer.from(e.payload).toString('utf8')}`).join('\n'),
    };
  });
}

/** Opens *Termine* in the menu. */
export async function openDates(page: Page): Promise<void> {
  await openEntry(page, 'dates');
  await expect(page).toHaveURL('/dates');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Termine');
}

/** The card of a date by its title. */
export const dateCard = (page: Page, title: string) =>
  page.getByTestId('date').filter({ has: page.getByTestId('date.title').getByText(title, { exact: true }) });

/** The titles of the dates on the page that are no holidays. */
export const titles = (page: Page) =>
  page
    .getByTestId('date')
    .filter({ hasNot: page.getByTestId('date.kind').getByText(/^(Ferien|schulfreier Tag)$/) })
    .getByTestId('date.title');
