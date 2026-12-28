import { readFileSync } from 'node:fs';
import { inflateSync } from 'node:zlib';
import { type Download, type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { EnrolmentStatus, PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Server } from './harness';
import { useSession } from './login';
import { JOURNEY_DAY } from './planner';
import { type RawRpc, rawRpc } from './rpc';
import { type RosterStudent, seed } from './seed';
import { enrolFor, studentIds } from './week';
import { epochOf, moduleId, moveWindow, offer } from './warnings';

/**
 * The preconditions of the exports (slice 2E.1; UJ-16.S9, S10, UJ-17.S42, E19, UJ-13.S3) as a test writes them through
 * the domain services: *Holzwerkstatt II* (Lukas Meier, Tue W4-W5, Werkraum, at most 12) of Epoch 2 with students the
 * school admin enrolled on their behalf, on the journey's day 2026-10-06. The students come from the roster, so their
 * external IDs, classes and coaches are the seed's.
 */
/** The day of the journey after the draw (a Monday). */
export const AFTER_DRAW = '2026-10-12T09:00:00+02:00';

export interface HolzWorld {
  /** The school admin's page (the session of Karin Tobler). */
  office: Page;
  /** Lukas Meier's page (UP-04), who teaches it. */
  lukas: Page;
  offering: string;
  epoch: string;
  /** The students not yet enrolled, in roster order. */
  rest: RosterStudent[];
  /** The ones enrolled, in roster order. */
  enrolled: RosterStudent[];
  ids: Map<string, string>;
}

/** The ID of a room by its name. */
async function roomId(rpc: RawRpc, name: string): Promise<string> {
  const settings = SettingsServiceDefinition;
  const rooms = (await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {})))
    .settings!.rooms;
  return rooms.find((r) => r.name === name)!.id;
}

/** The roster's students that are active, in roster order. */
const roster = () => seed.roster.students.filter((s) => s.status !== 'LOCKED');

/** `count` students are confirmed in Holzwerkstatt II; the office page and Lukas' page are signed in. */
export async function holzWorld(
  server: Server,
  office: Page,
  newPage: () => Promise<Page>,
  count: number,
  beforeClose: (offering: string, rest: HolzWorld['rest']) => Promise<void> = async () => undefined,
): Promise<HolzWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  let world: Omit<HolzWorld, 'office' | 'lukas'>;
  try {
    const epoch = (await epochOf(admin, 2)).id;
    const offering = await offer(admin, await moduleId(admin, 'Holzwerkstatt II'), 'Lukas Meier', {
      epochId: epoch,
      weekday: 2,
      firstWindow: 4,
      lastWindow: 5,
      maxParticipants: 12,
      roomId: await roomId(admin, 'Werkraum'),
    });
    const ids = await studentIds(admin);
    const all = roster();
    const enrolled = all.slice(0, count);
    // Saving the epoch queues the draw for the close of the window (Fri 09.10., 18:00).
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    for (const s of enrolled) await enrolFor(admin, ids.get(s.name)!, offering);
    world = { offering, epoch, rest: all.slice(count), enrolled, ids };
  } finally {
    admin.close();
  }
  // What a family enters itself it enters before the window closes (UJ-02.E6).
  await beforeClose(world.offering, world.rest);
  // The window closes, the draw confirms everyone (all fit); the journey goes on after it.
  await server.clock.set('2026-10-09T18:00:00+02:00');
  await server.quiesce();
  await server.clock.set(AFTER_DRAW);
  await server.quiesce();
  await office.goto('/');
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  return { office, lukas, ...world };
}

/** The school admin confirms one more student in Holzwerkstatt II. */
export async function confirmAnother(server: Server, w: HolzWorld): Promise<RosterStudent> {
  const next = w.rest.shift()!;
  const admin = await rawRpc(w.office.request, server.url);
  try {
    expect(await enrolFor(admin, w.ids.get(next.name)!, w.offering)).toBe(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED);
  } finally {
    admin.close();
  }
  w.enrolled.push(next);
  return next;
}

/** Two students added by hand (no external ID) hold a place in Holzwerkstatt II: their names. */
export async function handAdded(server: Server, w: HolzWorld): Promise<string[]> {
  const people = MasterDataServiceDefinition;
  const catalog = CatalogServiceDefinition;
  const admin = await rawRpc(w.office.request, server.url);
  try {
    const classes = await firstValueFrom(admin.transport.request(people, people.methods.listClasses, {}));
    const mine = await firstValueFrom(admin.transport.request(catalog, catalog.methods.listMyOfferings, {}));
    const names: string[] = [];
    for (const [first, last] of [
      ['Timo', 'Brun'],
      ['Lena', 'Frei'],
    ] as const) {
      const made = await firstValueFrom(
        admin.transport.request(people, people.methods.createStudent, {
          idempotencyKey: crypto.randomUUID(),
          firstName: first,
          lastName: last,
          birthDate: undefined,
          enteredOn: undefined,
          locale: 'de-CH',
          email: '',
          grade: 6,
          classId: classes.classes.find((c) => c.name === 'Basisstufe')!.id,
          coachUserId: mine.teachers.find((t) => t.name === 'Lukas Meier')!.userId,
          guardians: [],
        }),
      );
      await enrolFor(admin, made.id, w.offering);
      names.push(`${first} ${last}`);
    }
    return names;
  } finally {
    admin.close();
  }
}

/** A *Schnuppern* enrolment (the trial flag) in the offering, written by the student of the signed-in page herself: staff cannot enrol on trial. */
export async function trialIn(server: Server, student: Page, offering: string): Promise<void> {
  const plans = PlanServiceDefinition;
  const rpc = await rawRpc(student.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId: offering,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: true,
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The bytes of a download. */
export async function bytesOf(download: Download): Promise<Buffer> {
  return readFileSync(await download.path());
}

/** The rows of a CSV the server wrote (comma, line feed; no quoted line breaks in these files). */
export function csvRows(file: Buffer): string[][] {
  // Every CSV opens with a UTF-8 byte order mark, so a spreadsheet reads the umlauts right.
  expect([...file.subarray(0, 3)]).toEqual([0xef, 0xbb, 0xbf]);
  return file
    .subarray(3)
    .toString('utf8')
    .split('\n')
    .filter((l) => l !== '')
    .map((l) => l.split(','));
}

/** A PDF of the in-house writer as text (latin1), its compressed pages written out. */
export function pdfText(file: Buffer): string {
  const text = file.toString('latin1');
  let out = '';
  let read = 0;
  for (const m of text.matchAll(/<< \/Length (\d+) \/Filter \/FlateDecode >>\nstream\n/g)) {
    const from = m.index + m[0].length;
    const to = from + Number(m[1]);
    out += text.slice(read, from) + inflateSync(file.subarray(from, to)).toString('latin1');
    read = to;
  }
  return out + text.slice(read);
}

/** The lines a PDF of the in-house writer sets (each `(…) Tj`), decoded from WinAnsi. */
export function pdfLines(file: Buffer): string[] {
  const text = pdfText(file);
  return [...text.matchAll(/\(((?:\\.|[^\\)])*)\) Tj/g)].map((m) => winAnsi(m[1]!.replace(/\\(.)/g, '$1')));
}

/** The number of pages of a PDF of the in-house writer. */
export const pdfPages = (file: Buffer): number => file.toString('latin1').split('/Type /Page ').length - 1;

/** Waits for the page's own download after `click`. */
export async function downloadOf(page: Page, click: () => Promise<void>): Promise<Download> {
  const [download] = await Promise.all([page.waitForEvent('download'), click()]);
  expect(download.suggestedFilename()).not.toBe('');
  return download;
}

/** The characters of Windows-1252 between 0x80 and 0x9F that the writer sets, as text (the rest is Latin-1). */
const WIN_ANSI: Record<string, string> = {
  '\x80': '€',
  '\x85': '…',
  '\x91': '‘',
  '\x92': '’',
  '\x93': '“',
  '\x94': '”',
  '\x95': '•',
  '\x96': '–',
  '\x97': '—',
};

function winAnsi(s: string): string {
  return s.replace(/[\x80-\x9f]/g, (c) => WIN_ANSI[c] ?? c);
}

/** The lines each page of a PDF of the in-house writer sets (each page is one content stream), decoded from WinAnsi. */
export function pdfPageLines(file: Buffer): string[][] {
  const text = pdfText(file);
  return [...text.matchAll(/stream\n([\s\S]*?)endstream/g)].map((page) => pdfLines(Buffer.from(page[1]!, 'latin1')));
}

/** One line of a printout: its text, the place of its baseline in points and the colour painted under it ("" for none). */
export interface PdfPlace {
  text: string;
  x: number;
  y: number;
  size: number;
  fill: string;
}

/** The lines of a one-page PDF of the in-house writer with their places, as a reader sees them. */
export function pdfPlaces(file: Buffer): PdfPlace[] {
  const fills: { colour: string; x: number; y: number; w: number; h: number }[] = [];
  const out: PdfPlace[] = [];
  const op =
    /([\d.]+ [\d.]+ [\d.]+) rg ([\d.]+) ([\d.]+) ([\d.]+) ([\d.]+) re f|BT \/F[12] ([\d.]+) Tf ([\d.]+) ([\d.]+) Td \(((?:\\.|[^\\)])*)\) Tj/g;
  for (const m of pdfText(file).matchAll(op)) {
    if (m[1]) {
      fills.push({ colour: m[1], x: Number(m[2]), y: Number(m[3]), w: Number(m[4]), h: Number(m[5]) });
      continue;
    }
    const [size, x, y] = [Number(m[6]), Number(m[7]), Number(m[8])];
    const under = fills.filter((f) => f.x <= x && x < f.x + f.w && f.y <= y && y < f.y + f.h).at(-1);
    out.push({ text: winAnsi(m[9]!.replace(/\\(.)/g, '$1')), x, y, size, fill: under?.colour ?? '' });
  }
  return out;
}
