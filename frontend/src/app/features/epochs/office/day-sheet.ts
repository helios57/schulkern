import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { DaySheetStudent, DaySheetWindow } from '../../../../gen/schulkern/epochs/v1/daysheet';

import type { I18nKey } from '../../../core/i18n/i18n';

/** The pure parts of *Blockzeiten* (slice 2E.6; REQ-CUST-ACAD-034, -035; UJ-17.S64, S65, E33). */

const pad = (n: number) => String(n).padStart(2, '0');

/** "2026-11-02" for a calendar day; empty for none. */
export function isoOf(day: LocalDate | undefined): string {
  return day && day.year > 0 ? `${day.year}-${pad(day.month)}-${pad(day.day)}` : '';
}

/** The calendar day of "2026-11-02"; undefined for anything else. */
export function localDateOf(iso: string): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso);
  return m ? { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) } : undefined;
}

/** 1 Monday … 7 Sunday for "2026-11-02". */
export function weekdayOfIso(iso: string): number {
  const day = new Date(`${iso}T00:00:00Z`).getUTCDay();
  return day === 0 ? 7 : day;
}

/** The key of a mark: the student and the window. */
export const markKey = (student: string, window: string): string => `${student}|${window}`;

/** The text key of a refusal of the server, or the general one. */
export function refusalKey(message: string): I18nKey {
  switch (message) {
    case 'fixed_block':
      return 'epochs.ds.error.fixed_block';
    case 'outside_epoch':
      return 'epochs.ds.error.outside_epoch';
    case 'other_epoch':
      return 'epochs.ds.error.other_epoch';
    case 'weekend':
      return 'epochs.ds.error.weekend';
    case 'window_day':
      return 'epochs.ds.error.window_day';
    case 'student':
      return 'epochs.ds.error.student';
    default:
      return 'epochs.ds.error.failed';
  }
}

/** "W1 08:30–09:30", or the label of a fixed block. */
export function windowLabel(w: DaySheetWindow): string {
  return w.fixed ? w.label : `W${w.position}`;
}

/** The classes of the students, in the order they appear. */
export function classesOf(students: readonly DaySheetStudent[]): string[] {
  return [...new Set(students.map((s) => s.className))];
}

/** The students of a class (all for none), of a window the offerings of which are named in `titles`. */
export function inClass(students: readonly DaySheetStudent[], className: string): DaySheetStudent[] {
  return className ? students.filter((s) => s.className === className) : [...students];
}

/** The offerings of a student in a window, "Title" or "Title (08:00–09:15)" for one with its own times. */
export function cellTexts(student: DaySheetStudent, windowId: string): string[] {
  return student.cells
    .filter((c) => c.windowId === windowId)
    .map((c) => (c.times ? `${c.title} (${c.times})` : c.title));
}
