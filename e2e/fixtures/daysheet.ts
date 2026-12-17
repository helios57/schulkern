import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { DaySheetServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/daysheet';
import type { Server } from './harness';
import { useSession } from './login';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';
import { JOURNEY_DAY, plannerWorld, type PlannerWorld } from './planner';
import { pdfLines } from './exports';
import { epochOf, moduleId, offer } from './warnings';
import { enrolFor, studentIds } from './week';

/**
 * The preconditions of the day sheet *Blockzeiten* (slice 2E.6; UJ-17.S64, S65, E32, E33, E34) as a test writes them through the
 * domain services: the planner's world of Epoch 2 (UJ-15: Werken orange, Mathematik blue, the Monday offerings), *Holzwerkstatt I*
 * on Monday W1 for Lara Wenger and Nora Keller, Noah Stucki in *Mathematik: Prozentrechnen* (Mon W4), and the clock on Monday
 * 2026-11-02.
 */
const service = DaySheetServiceDefinition;

/** Monday of Epoch 2 on which the marks of UJ-17.S64 are set (the clock never goes back). */
export const MONDAY = '2026-11-02T08:00:00+01:00';

export const day = (iso: string) => {
  const [year, month, d] = iso.split('-').map(Number);
  return { year: year!, month: month!, day: d! };
};

export interface DayWorld {
  office: Page;
  world: PlannerWorld;
  ids: Map<string, string>;
}

/** The ID of a window of the default grid at a weekday and position, from the sheet of a date. */
export async function windowIds(rpc: RawRpc, date: string): Promise<Map<number, string>> {
  const got = await firstValueFrom(
    rpc.transport.request(service, service.methods.getDaySheet, {
      epochId: '',
      date: day(date),
      weekday: 0,
      gridId: '',
    }),
  );
  return new Map(got.windows.map((w) => [w.position, w.id]));
}

/** The person of the page marks a student *nicht da* (raw call). */
export async function mark(rpc: RawRpc, studentId: string, date: string, windowId: string): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(service, service.methods.setNotThere, {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      date: day(date),
      windowId,
    }),
  );
}

/**
 * Epoch 2 as UJ-17.S64 and S65 start from it: on the journey's day the school admin writes the planner's world and
 * enrols Noah in Mathematik: Prozentrechnen, Lara and Nora in Holzwerkstatt I (Mon W1) and Nora in her three other Monday
 * picks; then the clock goes to Monday 2026-11-02.
 */
export async function dayWorld(server: Server, office: Page): Promise<DayWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  let world: PlannerWorld;
  let ids: Map<string, string>;
  try {
    world = await plannerWorld(admin);
    ids = await studentIds(admin);
    const epoch = (await epochOf(admin, 2)).id;
    const holz = await offer(admin, await moduleId(admin, 'Holzwerkstatt I'), 'Lukas Meier', {
      epochId: epoch,
      weekday: 1,
      firstWindow: 1,
      lastWindow: 1,
    });
    const nora = ids.get('Norah Keller')!;
    for (const [student, offering] of [
      ['Noah Stucki', world.offerings['mathe']!],
      ['Lara Wenger', holz],
      ['Norah Keller', holz],
      ['Norah Keller', world.offerings['geschichte']!],
      ['Norah Keller', world.offerings['englisch']!],
      ['Norah Keller', world.offerings['mathe']!],
    ] as const) {
      await enrolFor(admin, student === 'Norah Keller' ? nora : ids.get(student)!, offering);
    }
  } finally {
    admin.close();
  }
  await server.clock.set(MONDAY);
  await server.quiesce();
  return { office, world, ids };
}

/** The five marks of UJ-17.S64, set by their markers through raw calls (a test of the screen sets them by hand). */
export async function setMarks(
  server: Server,
  w: DayWorld,
  who: { andrea: Page; karin: Page; lukas: Page },
): Promise<void> {
  const date = '2026-11-02';
  const open = (page: Page) => rawRpc(page.request, server.url);
  const [andrea, karin, lukas] = await Promise.all([open(who.andrea), open(who.karin), open(who.lukas)]);
  try {
    const windows = await windowIds(andrea, date);
    for (const position of [1, 2]) await mark(andrea, w.ids.get('Lara Wenger')!, date, windows.get(position)!);
    await mark(karin, w.ids.get('Ben Kaufmann')!, date, windows.get(4)!);
    await mark(lukas, w.ids.get('Tim Aebi')!, date, windows.get(4)!);
    await mark(lukas, w.ids.get('Noah Stucki')!, date, windows.get(4)!);
  } finally {
    andrea.close();
    karin.close();
    lukas.close();
  }
}

/** A staff member of the roster by name: a teacher's last name for ordering. */
export const lastName = (name: string) => name.split(' ').slice(1).join(' ');

/** The classes of the roster in the order of the sheet, and the roster's students of one class. */
export const studentsOf = (className: string) => seed.roster.students.filter((s) => s.class === className);

// What a page of the PDF sets, read from its content stream as a reader of the printed page would see it.

/** A text at its left edge and baseline, in points from the bottom left of the page. */
export interface Item {
  x: number;
  y: number;
  size: number;
  text: string;
}

/** A coloured rectangle: `rgb` as the writer sets it ("0.920 0.054 0.123"). */
export interface Fill {
  rgb: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface SheetPage {
  texts: Item[];
  fills: Fill[];
}

const TEXT = /BT \/F[12] ([0-9.]+) Tf ([0-9.-]+) ([0-9.-]+) Td \(((?:\\.|[^\\)])*)\) Tj ET/g;
const FILL = /([0-9.]+) ([0-9.]+) ([0-9.]+) rg ([0-9.-]+) ([0-9.-]+) ([0-9.-]+) ([0-9.-]+) re f/g;

/** The pages of a PDF of the in-house writer: every text and every fill with its position. */
export function sheetPages(file: Buffer): SheetPage[] {
  return [...file.toString('latin1').matchAll(/stream\n([\s\S]*?)endstream/g)].map((page) => {
    const stream = page[1]!;
    return {
      texts: [...stream.matchAll(TEXT)].map((m) => ({
        x: Number(m[2]),
        y: Number(m[3]),
        size: Number(m[1]),
        text: pdfLines(Buffer.from(`(${m[4]}) Tj`, 'latin1'))[0] ?? '',
      })),
      fills: [...stream.matchAll(FILL)].map((m) => ({
        rgb: `${m[1]} ${m[2]} ${m[3]}`,
        x: Number(m[4]),
        y: Number(m[5]),
        w: Number(m[6]),
        h: Number(m[7]),
      })),
    };
  });
}

// The geometry of the layout (backend/internal/domain/epochs/printouts/daysheet.go).
const LEFT = 40;
const NAME = 104;
const NOTES = 80;
const PAGE_WIDTH = 595.28;

/** The column a text starts in: 0 the names, 1… the windows left to right, the last one the notes. */
export function columnOf(x: number, windows: number): number {
  const width = (PAGE_WIDTH - 2 * LEFT - NAME - NOTES) / windows;
  return x < LEFT + NAME ? 0 : Math.min(Math.floor((x - LEFT - NAME) / width) + 1, windows + 1);
}

/** The people of a page from the top down: the 8 point texts in the column of the names. */
export function names(page: SheetPage): Item[] {
  return page.texts.filter((t) => t.size === 8 && t.x < LEFT + NAME + 1 && t.text !== 'Name' && t.y < 760 && t.y > 40);
}

/** The texts of the row of a person (from the top of her row down to the next one). */
export function rowOf(page: SheetPage, name: string): Item[] {
  const list = names(page);
  const i = list.findIndex((n) => n.text === name);
  if (i < 0) return [];
  const top = list[i]!.y + 10.6;
  const bottom = i + 1 < list.length ? list[i + 1]!.y + 10.6 : 0;
  return page.texts.filter(
    (t) => t.y <= top && t.y > bottom && t.y < 760 && !(t.x < LEFT + NAME && t.size === 6.5 && t.y > list[i]!.y),
  );
}

/** What a row holds in a column, its lines joined with a blank. */
export function cellOf(row: Item[], windows: number, column: number): string {
  return row
    .filter((t) => columnOf(t.x, windows) === column)
    .map((t) => t.text)
    .join(' ');
}

/** The page and the row of a person on the sheet. */
export function find(pages: SheetPage[], name: string): { page: SheetPage; row: Item[] } {
  for (const page of pages) {
    const row = rowOf(page, name);
    if (row.length > 0) return { page, row };
  }
  throw new Error(`${name} is not on the sheet`);
}

/** The hues of the 12 colours of the palette (--sk-subject-1 … -12) and the fill the writer sets for one: "0.920 0.054 0.123". */
const HUES = [25, 55, 95, 125, 155, 190, 225, 255, 295, 325, 350, 70];
export function tint(colour: number): string {
  const [lightness, chroma] = colour === 12 ? [0.84, 0.06] : [0.92, 0.07];
  const hue = (HUES[colour - 1]! * Math.PI) / 180;
  const a = chroma * Math.cos(hue);
  const b = chroma * Math.sin(hue);
  const l = (lightness + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (lightness - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (lightness - 0.0894841775 * a - 1.291485548 * b) ** 3;
  const gamma = (x: number) => {
    const c = Math.max(0, Math.min(1, x));
    return c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
  };
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ]
    .map((c) => gamma(c).toFixed(3))
    .join(' ');
}

/** The grey of a cell marked *nicht da* and of a fixed block. */
export const NOT_THERE_GREY = '0.860 0.860 0.860';
export const FIXED_GREY = '0.880 0.880 0.880';

/** The fills of a page that start in a column (a fill starts at the left edge of the column). */
export function fillsIn(page: SheetPage, windows: number, column: number, rgb: string): Fill[] {
  return page.fills.filter((f) => f.rgb === rgb && columnOf(f.x + 1, windows) === column);
}
