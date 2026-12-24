import { CoachingSettings, OwnCoachingWindow } from '../../../../gen/schulkern/epochs/v1/catalog';
import { TimeWindow, TimeWindowKind } from '../../../../gen/schulkern/core/v1/settings';

/** The most appointments per student and week a grid may allow. */
export const MAX_PER_WEEK = 10;

/** The settings as the form edits them: the maximum is the text of the field. */
export interface CoachingDraft {
  enabled: boolean;
  windowIds: ReadonlySet<string>;
  max: string;
  notify: boolean;
  /** The coaching windows beside the grid's (wish #465), as typed. */
  own: readonly OwnCoachingWindow[];
  /** The colour of the cards, 0 for none (wish #467). */
  colour: number;
}

/** The most windows of their own a grid has. */
export const MAX_OWN = 20;

/** The form for stored settings. */
export function draftOf(c: CoachingSettings | undefined): CoachingDraft {
  return {
    enabled: c?.enabled ?? false,
    windowIds: new Set(c?.windowIds ?? []),
    max: c && c.maxPerWeek > 0 ? String(c.maxPerWeek) : '',
    notify: c?.notifyGuardians ?? true,
    own: c?.ownWindows ?? [],
    colour: c?.colour ?? 0,
  };
}

/** The maximum of a field text: 0 for none (empty), null for anything but a whole number from 1 to 10. */
export function parseMax(text: string): number | null {
  const t = text.trim();
  if (t === '') return 0;
  if (!/^\d{1,2}$/.test(t)) return null;
  const n = Number(t);
  return n >= 1 && n <= MAX_PER_WEEK ? n : null;
}

const ownKey = (w: OwnCoachingWindow): string => `${w.weekday} ${w.startsAt}-${w.endsAt}`;

const byDay = (a: OwnCoachingWindow, b: OwnCoachingWindow): number =>
  a.weekday - b.weekday || a.startsAt.localeCompare(b.startsAt) || a.endsAt.localeCompare(b.endsAt);

/** Whether every own window has a time from–to, and none stands there twice. */
export function ownValid(list: readonly OwnCoachingWindow[]): boolean {
  return (
    list.every((w) => w.startsAt !== '' && w.endsAt !== '' && w.startsAt < w.endsAt) &&
    new Set(list.map(ownKey)).size === list.length
  );
}

/** The settings to send, or null while the maximum or an own window is not valid. */
export function toSettings(gridId: string, d: CoachingDraft): CoachingSettings | null {
  const max = parseMax(d.max);
  if (max === null || !ownValid(d.own)) return null;
  return {
    gridId,
    enabled: d.enabled,
    windowIds: [...d.windowIds].sort(),
    maxPerWeek: max,
    notifyGuardians: d.notify,
    ownWindows: [...d.own].sort(byDay),
    colour: d.colour,
  };
}

/** The form switched on or off: switched off it hides its fields, so what is not valid in them goes back to what is stored. */
export function switched(d: CoachingDraft, enabled: boolean, saved: CoachingDraft): CoachingDraft {
  if (enabled) return { ...d, enabled };
  return {
    ...d,
    enabled,
    max: parseMax(d.max) === null ? saved.max : d.max,
    own: ownValid(d.own) ? d.own : saved.own,
  };
}

/** The key of "n windows selectable" for a number from 1 on. */
export function windowsKey(n: number): 'epochs.coaching.windowsOne' | 'epochs.coaching.windowsN' {
  return n === 1 ? 'epochs.coaching.windowsOne' : 'epochs.coaching.windowsN';
}

/** Whether the form differs from the stored settings. */
export function isDirty(d: CoachingDraft, saved: CoachingDraft): boolean {
  return (
    d.enabled !== saved.enabled ||
    d.notify !== saved.notify ||
    d.max.trim() !== saved.max ||
    d.colour !== saved.colour ||
    d.own.map(ownKey).sort().join() !== saved.own.map(ownKey).sort().join() ||
    d.windowIds.size !== saved.windowIds.size ||
    [...d.windowIds].some((id) => !saved.windowIds.has(id))
  );
}

/** One window of the grid in the list *Coaching wählbar*: its day, its number among the day's windows (null for a fixed block). */
export interface WindowRow {
  id: string;
  weekday: number;
  n: number | null;
  start: string;
  end: string;
  label: string;
}

/** The saved windows of a grid by weekday and position; windows that take offerings count 1, 2, … per day, a fixed block has no number. */
export function windowRows(windows: readonly TimeWindow[]): WindowRow[] {
  const counted = new Map<number, number>();
  return [...windows]
    .filter((w) => w.id !== '')
    .sort((a, b) => a.weekday - b.weekday || a.position - b.position)
    .map((w) => {
      const fixed = w.kind === TimeWindowKind.TIME_WINDOW_KIND_FIXED;
      const n = fixed ? null : (counted.get(w.weekday) ?? 0) + 1;
      if (n !== null) counted.set(w.weekday, n);
      return { id: w.id, weekday: w.weekday, n, start: w.startsAt, end: w.endsAt, label: w.label };
    });
}
