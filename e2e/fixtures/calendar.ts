import { type Download, type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CalendarKind, CalendarServiceDefinition } from '../../frontend/src/gen/schulkern/account/v1/calendar';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { type PlannedOffering, withRpc, writeOfferings } from './catalog';
import type { Server } from './harness';
import { signInByLink, useSession } from './login';
import type { Mail } from './mail';
import { JOURNEY_DAY, enrolAll, noraAccepts } from './planner';
import { proposeSelf } from './self';
import { NORA } from './coach';
import { bytesOf, downloadOf } from './exports';
import { enrolFor, studentIds } from './week';

/**
 * The calendar files and subscriptions (slice 2E.2; UJ-15.S18, S19, E9, UJ-16.S14, UJ-11.S11, UJ-17.E39): the preconditions
 * as a test writes them through the domain services, and a small reader of RFC 5545 files. The day is the journey's,
 * 2026-10-06; Epoch 2 runs from Monday 26.10. to Friday 18.12.2026, eight weeks.
 */

/** One entry of a calendar file. */
export interface IcsEvent {
  uid: string;
  summary: string;
  location: string;
  /** "20261027T133000": the wall clock of Zurich; "20261027" for an entry without a time, the end is then the day after. */
  start: string;
  end: string;
}

/** The lines of a file: CRLF everywhere, no line over 75 octets, continuation lines joined. */
export function unfold(text: string): string[] {
  expect(text.endsWith('\r\n')).toBe(true);
  expect(text.replaceAll('\r\n', '')).not.toContain('\n');
  const lines: string[] = [];
  for (const raw of text.slice(0, -2).split('\r\n')) {
    expect(Buffer.byteLength(raw, 'utf8')).toBeLessThanOrEqual(75);
    if (raw.startsWith(' ') && lines.length > 0) lines[lines.length - 1] += raw.slice(1);
    else lines.push(raw);
  }
  return lines;
}

/** Undoes the escaping of a TEXT value. */
const unescape = (s: string) => s.replace(/\\([\\;,nN])/g, (_, c: string) => (c === 'n' || c === 'N' ? '\n' : c));

/** The events of a file, by start; the file is checked to be a calendar of Europe/Zurich. */
export function parseIcs(text: string): { events: IcsEvent[]; lines: string[] } {
  const lines = unfold(text);
  expect(lines[0]).toBe('BEGIN:VCALENDAR');
  expect(lines.at(-1)).toBe('END:VCALENDAR');
  expect(lines).toContain('VERSION:2.0');
  expect(lines).toContain('TZID:Europe/Zurich');
  expect(lines).toContain('BEGIN:VTIMEZONE');
  const events: IcsEvent[] = [];
  let current: Record<string, string> | undefined;
  for (const line of lines) {
    if (line === 'BEGIN:VEVENT') current = {};
    else if (line === 'END:VEVENT') {
      events.push({
        uid: current!['UID']!,
        summary: unescape(current!['SUMMARY']!),
        location: unescape(current!['LOCATION'] ?? ''),
        start: current!['DTSTART']!,
        end: current!['DTEND']!,
      });
      current = undefined;
    } else if (current) {
      const [name, ...rest] = line.split(':');
      current[name!.split(';')[0]!] = rest.join(':');
      if (name!.startsWith('DTSTART') || name!.startsWith('DTEND'))
        expect(name).toMatch(/TZID=Europe\/Zurich$|VALUE=DATE$/);
    }
  }
  return { events: events.sort((a, b) => a.start.localeCompare(b.start) || a.summary.localeCompare(b.summary)), lines };
}

/** The entries with a time: without the holidays, which stand in every calendar of a student. */
export const timed = (events: readonly IcsEvent[]): IcsEvent[] => events.filter((e) => e.start.includes('T'));

/** The dates ("2026-10-27") of the events with a title, in order. */
export const datesOf = (events: readonly IcsEvent[], summary: string): string[] =>
  events
    .filter((e) => e.summary === summary)
    .map((e) => `${e.start.slice(0, 4)}-${e.start.slice(4, 6)}-${e.start.slice(6, 8)}`);

/** The eight dates of a weekday (1 Monday) in Epoch 2. */
export function epoch2Days(weekday: number): string[] {
  return Array.from({ length: 8 }, (_, week) => {
    const d = new Date(Date.UTC(2026, 9, 26 + week * 7 + weekday - 1));
    return d.toISOString().slice(0, 10);
  });
}

/** The times ("13:30") of an event. */
export const timeOf = (stamp: string) => `${stamp.slice(9, 11)}:${stamp.slice(11, 13)}`;

/** The file the page downloads when the person clicks *.ics herunterladen* of the section. */
export async function downloadedFile(page: Page): Promise<string> {
  const download: Download = await downloadOf(page, () => page.getByTestId('cal.download').click());
  expect(download.suggestedFilename()).toBe('kalender.ics');
  return (await bytesOf(download)).toString('utf8');
}

/** A request for a subscription link from a calendar client: no cookies, no session. */
export async function fetchFeed(
  url: string,
): Promise<{ status: number; cache: string | null; type: string | null; body: string }> {
  const res = await fetch(url);
  return {
    status: res.status,
    cache: res.headers.get('cache-control'),
    type: res.headers.get('content-type'),
    body: await res.text(),
  };
}

/** The events of a feed that answered 200. */
export async function feedEvents(url: string): Promise<IcsEvent[]> {
  const got = await fetchFeed(url);
  expect(got.status).toBe(200);
  expect(got.cache).toBe('private, no-store');
  expect(got.type).toContain('text/calendar');
  return parseIcs(got.body).events;
}

/** The link the section shows after *Kalender abonnieren* or *Link erneuern*. */
export async function shownLink(page: Page, server: Server): Promise<string> {
  const link = (await page.getByTestId('cal.link').textContent())!.trim();
  expect(link.startsWith(`${server.url}/ical/v1/`)).toBe(true);
  expect(link.endsWith('.ics')).toBe(true);
  return link;
}

/** Lets the page write to and read from the clipboard (before the click on *Link kopieren*). */
export async function allowClipboard(page: Page): Promise<void> {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
}

/** The text of the system clipboard of the page. */
export async function clipboardOf(page: Page): Promise<string> {
  return page.evaluate(() => navigator.clipboard.readText());
}

/** The offerings of Nora's calendar: Epoch 2, the groups of Geografie as in UJ-17.S37. */
const NORAS_EPOCH: readonly PlannedOffering[] = [
  { title: 'Holzwerkstatt II', weekday: 2, first: 4, last: 5 },
  { title: 'Mathematik: Prozentrechnen', weekday: 1, first: 4 },
  { title: 'Geografie: Alpen', weekday: 2, first: 2, group: 'G1' },
  { title: 'Geografie: Alpen', weekday: 2, first: 3, group: 'G2', max: 8 },
  { title: 'Töpfern', weekday: 3, first: 2, max: 4 },
];

export interface CalendarWorld {
  /** Karin's page (the school admin). */
  office: Page;
  /** Nora's page: signed in, her plan holds three confirmed modules, a request and a proposed self module without a time. */
  nora: Page;
  holz: string;
  math: string;
  geoG1: string;
  geoG2: string;
  toepfern: string;
  /** The room of each offering as the catalog names it. */
  rooms: Record<string, string>;
  ids: Map<string, string>;
}

/**
 * Nora (UP-03) is confirmed in Holzwerkstatt II (Tue W4-W5), Mathematik: Prozentrechnen (Mon W4) and Geografie: Alpen G1
 * (Tue W2); Töpfern (Wed W2, at most 4) waits for the draw; her self module has no fixed time. Epoch 2 is in its enrolment
 * window, the day is 2026-10-06.
 */
export async function calendarWorld(server: Server, office: Page, nora: Page, mail: Mail): Promise<CalendarWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  await noraAccepts(office, nora, server, mail);
  const catalog = CatalogServiceDefinition;
  const { made, rooms, ids } = await withRpc(office, server, async (admin) => {
    const made = await writeOfferings(admin, 2, NORAS_EPOCH);
    const rooms: Record<string, string> = {};
    for (const id of made) {
      rooms[id] = (
        await firstValueFrom(admin.transport.request(catalog, catalog.methods.getOffering, { offeringId: id }))
      ).offering!.roomName;
    }
    const ids = await studentIds(admin);
    expect(await enrolFor(admin, ids.get(NORA.name)!, made[0]!)).toBe(3);
    return { made, rooms, ids };
  });
  const [holz, math, geoG1, geoG2, toepfern] = made as [string, string, string, string, string];
  await enrolAll(nora, server, [math, geoG1, toepfern]);
  await proposeSelf(nora, server, { title: 'Eigenes Projekt' });
  await server.quiesce();
  return { office, nora, holz, math, geoG1, geoG2, toepfern, rooms, ids };
}

/** Nora's own subscription link, created through the service (a calendar client has no screen). */
export async function createLink(page: Page, server: Server, kind: CalendarKind, renew = false): Promise<string> {
  return withRpc(page, server, async (rpc) => {
    const calendar = CalendarServiceDefinition;
    const answer = await firstValueFrom(
      renew
        ? rpc.transport.request(calendar, calendar.methods.renewCalendarFeed, { kind })
        : rpc.transport.request(calendar, calendar.methods.createCalendarFeed, { kind }),
    );
    return `${server.url}${answer.path}`;
  });
}

/** Signs a guardian in by her sign-in link. */
export async function guardianSignsIn(page: Page, server: Server, mail: Mail, email: string): Promise<void> {
  await signInByLink(page, server, mail, email);
}
