import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  CompletionRow,
  CompletionStatus,
  GoalLevel,
  GoalRating,
} from '../../../../gen/schulkern/epochs/v1/completions';

/** What the teacher has typed for one participant: the same fields as the saved sheet, the percents as text, the dates as ISO days. */
export interface Draft {
  status: CompletionStatus;
  comment: string;
  tests: string;
  tasks: string;
  /** *Lernkontrolle am* as `2026-12-15`, empty for none. */
  assessed: string;
  /** *Verlangt* in percent; the offering's pass mark while the sheet is not saved. */
  required: string;
  /** The second attempt: the day and the percent. */
  retakeOn: string;
  retakePct: string;
  /** The rating of each learning goal in the module's order. */
  levels: GoalLevel[];
  /** Typed since the last save: it is sent with the next save. */
  dirty: boolean;
  sheet: boolean;
}

/** `2026-12-15` of a day, empty for none. */
export function isoOf(d: LocalDate | undefined): string {
  return d
    ? `${String(d.year).padStart(4, '0')}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}`
    : '';
}

/** The day of an ISO text; undefined for empty text. */
export function dayOf(text: string): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text.trim());
  return m ? { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) } : undefined;
}

/** The draft of a saved row; a row without a saved sheet takes the offering's pass mark as *Verlangt*. */
export function draftOf(row: CompletionRow, sheet = false, pass?: number): Draft {
  const saved = row.status !== CompletionStatus.COMPLETION_STATUS_UNSPECIFIED;
  const required = row.requiredPercent ?? (saved ? undefined : pass);
  return {
    status: row.status,
    comment: row.comment,
    tests: row.testsPercent === undefined ? '' : String(row.testsPercent),
    tasks: row.assignmentsPercent === undefined ? '' : String(row.assignmentsPercent),
    assessed: isoOf(row.assessedOn),
    required: required === undefined ? '' : String(required),
    retakeOn: isoOf(row.retakeOn),
    retakePct: row.retakePercent === undefined ? '' : String(row.retakePercent),
    levels: row.goals.map((g: GoalRating) => g.level),
    dirty: false,
    sheet,
  };
}

/** A percent as typed: undefined for none, the number for digits, NaN for anything else. */
export function percentOf(text: string): number | undefined {
  const t = text.trim();
  if (t === '') return undefined;
  return /^\d{1,4}$/.test(t) ? Number(t) : NaN;
}

/** How many participants have a saved completion. */
export function recorded(rows: readonly CompletionRow[]): number {
  return rows.filter((r) => r.status !== CompletionStatus.COMPLETION_STATUS_UNSPECIFIED).length;
}

/** The three levels of a goal, best first. */
export const LEVELS: readonly GoalLevel[] = [
  GoalLevel.GOAL_LEVEL_VERY_GOOD,
  GoalLevel.GOAL_LEVEL_GOOD,
  GoalLevel.GOAL_LEVEL_PRACTISING,
];

/** The limits of the individual learning goals of one participant (REQ-CUST-ACAD-031). */
export const MAX_GOALS = 15;
export const MAX_GOAL_CHARS = 200;

/** What is wrong with the lines of the goals editor: too many lines, or one line that is too long (`line` is its index). */
export type GoalsProblem = { code: 'count' } | { code: 'length'; line: number };

/** The first problem of the typed lines, undefined when they can be saved; blank lines do not count (the server drops them). */
export function goalsProblem(lines: readonly string[]): GoalsProblem | undefined {
  if (lines.filter((l) => l.trim() !== '').length > MAX_GOALS) return { code: 'count' };
  const long = lines.findIndex((l) => [...l.trim()].length > MAX_GOAL_CHARS);
  return long < 0 ? undefined : { code: 'length', line: long };
}

/** The ratings typed for the goals `was`, moved to the goals `now`: a goal worded the same keeps its rating, a new one is unrated. */
export function carryLevels(levels: readonly GoalLevel[], was: readonly string[], now: readonly string[]): GoalLevel[] {
  const used = new Set<number>();
  return now.map((text) => {
    const at = was.findIndex((w, i) => w === text && !used.has(i));
    if (at < 0) return GoalLevel.GOAL_LEVEL_UNSPECIFIED;
    used.add(at);
    return levels[at] ?? GoalLevel.GOAL_LEVEL_UNSPECIFIED;
  });
}
