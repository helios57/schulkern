import { SchoolSettings, TimeGrid, TimeWindow, TimeWindowKind } from '../../../gen/schulkern/core/v1/settings';
import type { I18nKey } from '../i18n/i18n';

/** The short and long names of the weekdays 1–5. */
export const DAY_SHORT: Readonly<Record<number, I18nKey>> = {
  1: 'settings.day.short.1',
  2: 'settings.day.short.2',
  3: 'settings.day.short.3',
  4: 'settings.day.short.4',
  5: 'settings.day.short.5',
};
export const DAY_LONG: Readonly<Record<number, I18nKey>> = {
  1: 'settings.day.long.1',
  2: 'settings.day.long.2',
  3: 'settings.day.long.3',
  4: 'settings.day.long.4',
  5: 'settings.day.long.5',
};

/** The school days of the grid: 1 Monday … 5 Friday. */
export const WEEKDAYS: readonly number[] = [1, 2, 3, 4, 5];

/** A window as the form edits it: `key` tells rows apart, `id` is the saved window ('' for a new one). */
export interface WindowDraft {
  key: number;
  id: string;
  start: string;
  end: string;
  fixed: boolean;
  label: string;
  inUse: boolean;
  /** How many offerings take it (slice 2A.8). */
  uses?: number;
  /** The students enrolled in those offerings (slice 2C.4). */
  enrolments?: number;
  /** The offerings a change of its time concerns: not cancelled, epoch not over (slice 2C.4). */
  openUses?: number;
}

/** The grid as the form edits it: the windows of each weekday in the order shown. */
export type GridDraft = Readonly<Record<number, readonly WindowDraft[]>>;

/** What is wrong with a row, for the message at it. */
export type RowProblem =
  | { kind: 'order' }
  | { kind: 'label' }
  | { kind: 'overlapWindow'; n: number }
  | { kind: 'overlapBlock'; label: string };

let nextKey = 1;

/** A fresh key for a new row. */
export function newKey(): number {
  return nextKey++;
}

/**
 * The saved windows as a draft, each day by position. A window that `shown` holds keeps its key, so its row stays the
 * same row (with the focus and the message at it) when a live change brings the grid again.
 */
export function draftOf(windows: readonly TimeWindow[], shown: GridDraft = {}): GridDraft {
  const keys = new Map(
    Object.values(shown)
      .flat()
      .map((w) => [w.id, w.key]),
  );
  keys.delete(''); // new rows are not saved windows
  const grid: Record<number, WindowDraft[]> = {};
  for (const day of WEEKDAYS) grid[day] = [];
  for (const w of [...windows].sort((a, b) => a.weekday - b.weekday || a.position - b.position)) {
    grid[w.weekday]?.push({
      key: keys.get(w.id) ?? newKey(),
      id: w.id,
      start: w.startsAt,
      end: w.endsAt,
      fixed: w.kind === TimeWindowKind.TIME_WINDOW_KIND_FIXED,
      label: w.label,
      inUse: w.inUse,
      uses: w.uses,
      enrolments: w.enrolments,
      openUses: w.openUses,
    });
  }
  return grid;
}

/** "HH:MM" as minutes; null for anything else. */
export function minutesOf(time: string): number | null {
  const m = /^(\d\d):(\d\d)$/.exec(time);
  if (!m) return null;
  const h = Number(m[1]);
  const min = Number(m[2]);
  return h < 24 && min < 60 ? h * 60 + min : null;
}

/** Minutes as "HH:MM" (at most 23:59). */
export function timeOf(minutes: number): string {
  const m = Math.max(0, Math.min(minutes, 23 * 60 + 59));
  return `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
}

function span(w: WindowDraft): [number, number] | null {
  const s = minutesOf(w.start);
  const e = minutesOf(w.end);
  return s === null || e === null || e <= s ? null : [s, e];
}

/** The number a window shows on its day: module windows count 1, 2, …; a fixed block has none. */
export function numbers(day: readonly WindowDraft[]): readonly (number | null)[] {
  let n = 0;
  return day.map((w) => (w.fixed ? null : ++n));
}

/** The problem of each row of a day (null for none): an end before the start, a fixed block without a
 * label, or an overlap with another window of the day (windows may touch). */
export function problems(day: readonly WindowDraft[]): readonly (RowProblem | null)[] {
  const nums = numbers(day);
  return day.map((w, i) => {
    const own = span(w);
    if (!own) return { kind: 'order' };
    if (w.fixed && !w.label.trim()) return { kind: 'label' };
    for (let j = 0; j < day.length; j++) {
      const other = j === i ? null : span(day[j]!);
      if (other && other[0] < own[1] && own[0] < other[1]) {
        const n = nums[j];
        return n === null || n === undefined
          ? { kind: 'overlapBlock', label: day[j]!.label.trim() }
          : { kind: 'overlapWindow', n };
      }
    }
    return null;
  });
}

/** The weekdays that have a row to correct. */
export function invalidDays(grid: GridDraft): readonly number[] {
  return WEEKDAYS.filter((d) => problems(grid[d] ?? []).some((p) => p !== null));
}

/** A new window after the last one of the day: 15 minutes later, 60 minutes long. */
export function appended(day: readonly WindowDraft[], fixed: boolean): WindowDraft {
  const ends = day.map(span).filter((s): s is [number, number] => s !== null);
  const last = ends.length ? Math.max(...ends.map((s) => s[1])) : 8 * 60 + 15;
  return { key: newKey(), id: '', start: timeOf(last + 15), end: timeOf(last + 75), fixed, label: '', inUse: false };
}

/**
 * Copies a day onto others: each target takes the source's rows in order and keeps its own saved
 * windows by place (so their IDs stay); a target's further window stays only when it is in use.
 */
export function copied(grid: GridDraft, from: number, to: readonly number[]): GridDraft {
  const source = grid[from] ?? [];
  const out: Record<number, readonly WindowDraft[]> = { ...grid };
  for (const day of to) {
    if (day === from) continue;
    const old = grid[day] ?? [];
    const next: WindowDraft[] = source.map((w, i) => ({
      ...w,
      key: newKey(),
      id: old[i]?.id ?? '',
      inUse: old[i]?.inUse ?? false,
      uses: old[i]?.uses ?? 0,
      openUses: old[i]?.openUses ?? 0,
    }));
    for (const w of old.slice(source.length)) if (w.inUse) next.push(w);
    out[day] = next;
  }
  return out;
}

/** The comparable content of a grid: each day sorted by start, without the row keys. */
export function signature(grid: GridDraft): string {
  return JSON.stringify(
    WEEKDAYS.map((d) =>
      [...(grid[d] ?? [])]
        .map((w) => [w.id, w.start, w.end, w.fixed, w.fixed ? w.label.trim() : ''])
        .sort((a, b) => String(a[1]).localeCompare(String(b[1]))),
    ),
  );
}

/** The grid as the server takes it. */
export function windowsOf(grid: GridDraft, gridId = ''): TimeWindow[] {
  return WEEKDAYS.flatMap((day) =>
    (grid[day] ?? []).map((w) => ({
      id: w.id,
      weekday: day,
      position: 0,
      startsAt: w.start,
      endsAt: w.end,
      kind: w.fixed ? TimeWindowKind.TIME_WINDOW_KIND_FIXED : TimeWindowKind.TIME_WINDOW_KIND_MODULE,
      label: w.fixed ? w.label.trim() : '',
      inUse: false,
      uses: 0,
      openUses: 0,
      enrolments: 0,
      gridId,
    })),
  );
}

/** How many windows and blocks the week has. */
export function total(grid: GridDraft): number {
  return WEEKDAYS.reduce((n, d) => n + (grid[d]?.length ?? 0), 0);
}

/** A day's first start and last end over its valid rows; null without one. */
export function dayRange(day: readonly WindowDraft[]): { first: string; last: string } | null {
  const spans = day.map(span).filter((s): s is [number, number] => s !== null);
  if (!spans.length) return null;
  return { first: timeOf(Math.min(...spans.map((s) => s[0]))), last: timeOf(Math.max(...spans.map((s) => s[1]))) };
}

/**
 * The grid in one line, days with the same windows together: "Mo, Di, Do: 5 · Mi, Fr: 2 und Coaching".
 * `day` names a weekday shortly; `entry` words a day's module count and its fixed blocks.
 */
export function gridSummary(
  windows: readonly TimeWindow[],
  day: (weekday: number) => string,
  entry: (count: number, blocks: readonly string[]) => string,
): string {
  const groups = new Map<string, number[]>();
  for (const d of WEEKDAYS) {
    const own = windows.filter((w) => w.weekday === d).sort((a, b) => a.position - b.position);
    if (!own.length) continue;
    const count = own.filter((w) => w.kind !== TimeWindowKind.TIME_WINDOW_KIND_FIXED).length;
    const blocks = own.filter((w) => w.kind === TimeWindowKind.TIME_WINDOW_KIND_FIXED).map((w) => w.label);
    const text = entry(count, blocks);
    groups.set(text, [...(groups.get(text) ?? []), d]);
  }
  return [...groups.entries()].map(([text, days]) => `${days.map(day).join(', ')}: ${text}`).join(' · ');
}

/** A window in use whose start or end the draft changes (slice 2C.4; UJ-17.S27). */
export interface ChangedWindow {
  key: number;
  day: number;
  /** The number of the window within its day, as the saved grid counts it. */
  n: number;
  old: string;
  now: string;
  uses: number;
  enrolments: number;
}

/** The windows in use of the saved grid (`base`) whose start or end differ in the draft, in the order of the week. */
export function changedWindows(base: GridDraft, draft: GridDraft): ChangedWindow[] {
  const out: ChangedWindow[] = [];
  for (const day of WEEKDAYS) {
    const list = base[day] ?? [];
    const nums = numbers(list);
    list.forEach((saved, i) => {
      const w = (draft[day] ?? []).find((d) => d.id === saved.id);
      if (!w || !(saved.openUses ?? 0) || (w.start === saved.start && w.end === saved.end)) return;
      out.push({
        key: w.key,
        day,
        n: nums[i] ?? 0,
        old: `${saved.start}–${saved.end}`,
        now: `${w.start || '?'}–${w.end || '?'}`,
        uses: saved.openUses ?? 0,
        enrolments: saved.enrolments ?? 0,
      });
    });
  }
  return out;
}

/** The id of the default grid ('' while the settings hold no grids, as before slice 2D.10). */
export function defaultGridId(grids: readonly TimeGrid[]): string {
  return (grids.find((g) => g.isDefault) ?? grids[0])?.id ?? '';
}

/** The windows of one grid; a settings answer without grids has one implicit grid with all windows. */
export function windowsOfGrid(settings: SchoolSettings, gridId: string): readonly TimeWindow[] {
  return settings.timeGrids.length === 0
    ? settings.timeWindows
    : settings.timeWindows.filter((w) => w.gridId === gridId);
}

/** What the server refused when saving or removing a grid (the gRPC status message). */
export type GridRefusal =
  | { kind: 'overlap'; name: string }
  | { kind: 'duplicate'; name: string }
  | { kind: 'scope' }
  | { kind: 'name' }
  | { kind: 'unknown' }
  | { kind: 'default' }
  | { kind: 'inUse'; n: number };

/** Reads "grid_overlap:<name>", "grid_duplicate:<name>", "grid_scope", "grid_name", "grid_unknown", "grid_default", "grid_in_use:<n>". */
export function gridRefusal(message: string): GridRefusal | null {
  const [what, ...rest] = message.split(':');
  const tail = rest.join(':');
  switch (what) {
    case 'grid_overlap':
      return { kind: 'overlap', name: tail };
    case 'grid_duplicate':
      return { kind: 'duplicate', name: tail };
    case 'grid_in_use':
      return { kind: 'inUse', n: Number(tail) || 0 };
    case 'grid_scope':
    case 'grid_name':
    case 'grid_unknown':
    case 'grid_default':
      return { kind: what.slice('grid_'.length) as 'scope' | 'name' | 'unknown' | 'default' };
    default:
      return null;
  }
}
