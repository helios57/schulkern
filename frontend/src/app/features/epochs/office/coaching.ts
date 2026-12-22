import { CoachingSettings } from '../../../../gen/schulkern/epochs/v1/catalog';
import { TimeWindow, TimeWindowKind } from '../../../../gen/schulkern/core/v1/settings';

/** The most appointments per student and week a grid may allow. */
export const MAX_PER_WEEK = 10;

/** The settings as the form edits them: the maximum is the text of the field. */
export interface CoachingDraft {
  enabled: boolean;
  windowIds: ReadonlySet<string>;
  max: string;
  notify: boolean;
}

/** The form for stored settings. */
export function draftOf(c: CoachingSettings | undefined): CoachingDraft {
  return {
    enabled: c?.enabled ?? false,
    windowIds: new Set(c?.windowIds ?? []),
    max: c && c.maxPerWeek > 0 ? String(c.maxPerWeek) : '',
    notify: c?.notifyGuardians ?? true,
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

/** The settings to send, or null while the maximum is not valid. */
export function toSettings(gridId: string, d: CoachingDraft): CoachingSettings | null {
  const max = parseMax(d.max);
  if (max === null) return null;
  return { gridId, enabled: d.enabled, windowIds: [...d.windowIds].sort(), maxPerWeek: max, notifyGuardians: d.notify };
}

/** The form switched on or off: switched off it hides the maximum, so a text that is not valid goes back to the stored one. */
export function switched(d: CoachingDraft, enabled: boolean, saved: CoachingDraft): CoachingDraft {
  return { ...d, enabled, max: !enabled && parseMax(d.max) === null ? saved.max : d.max };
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
