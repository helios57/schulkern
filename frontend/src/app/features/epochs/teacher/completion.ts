import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  GetCompletionsResponse,
  CompletionEntry,
  CompletionRow,
  CompletionStatus,
  GoalLevel,
  GoalRating,
  Upgrade,
} from '../../../../gen/schulkern/epochs/v1/completions';
import type { I18nKey } from '../../../core/i18n/keys';

/** The six statuses of a completion sheet in the order of the choice (slice 2F.9), each with the key of its word. */
export const STATUS_CHOICES: readonly { status: CompletionStatus; key: I18nKey }[] = [
  { status: CompletionStatus.COMPLETION_STATUS_COMPLETED, key: 'epochs.cmp.state.done' },
  { status: CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE, key: 'epochs.cmp.state.upgrade' },
  { status: CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED, key: 'epochs.cmp.state.not' },
  { status: CompletionStatus.COMPLETION_STATUS_ATTENDED, key: 'epochs.cmp.state.attended' },
  { status: CompletionStatus.COMPLETION_STATUS_WORK_MISSING, key: 'epochs.cmp.state.missing' },
  { status: CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED, key: 'epochs.cmp.state.removal' },
];

/** The word of a saved status, *Offen* for none. */
export function stateKeyOf(status: CompletionStatus): I18nKey {
  return STATUS_CHOICES.find((c) => c.status === status)?.key ?? 'epochs.cmp.state.open';
}

/** One upgrade as typed: the day as an ISO text and the percent as text, both empty for none. */
export interface UpgradeDraft {
  on: string;
  pct: string;
}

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
  /** The upgrades in their order, also those with an error that the server did not save. */
  upgrades: UpgradeDraft[];
  /** The rating of each learning goal in the module's order. */
  levels: GoalLevel[];
  /** Typed and not confirmed by the server yet, or an error is outstanding: a live reload does not replace the typed values. */
  dirty: boolean;
  /** Counts the changes made on the screen, so an answer to an older save does not replace what was typed since. */
  rev: number;
  sheet: boolean;
  /** The version of the saved sheet these values started from (slice 2F.10): a save on an older one is refused. */
  base: bigint;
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
    upgrades: row.upgrades.map((u) => ({ on: isoOf(u.on), pct: u.percent === undefined ? '' : String(u.percent) })),
    levels: row.goals.map((g: GoalRating) => g.level),
    dirty: false,
    rev: 0,
    sheet,
    base: row.rowVersion,
  };
}

/** The draft of a sheet that is taken back: nothing in it, like a row that was never saved; it keeps the version it takes back. */
export function clearedDraft(row: CompletionRow, was: Draft, pass?: number): Draft {
  const empty: CompletionRow = {
    ...row,
    status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED,
    comment: '',
    testsPercent: undefined,
    assignmentsPercent: undefined,
    assessedOn: undefined,
    requiredPercent: undefined,
    upgrades: [],
    goals: row.goals.map((g) => ({ ...g, level: GoalLevel.GOAL_LEVEL_UNSPECIFIED })),
  };
  return { ...draftOf(empty, was.sheet, pass), dirty: true, rev: was.rev + 1, base: was.base };
}

/** Whether a draft holds more than its status: what is typed goes with the sheet, so the teacher is asked before it is taken back. */
export function holdsMore(d: Draft, row: CompletionRow, pass?: number): boolean {
  return !sameSheet({ ...clearedDraft(row, d, pass), status: d.status }, d);
}

/** Whether two drafts hold the same sheet, whatever the spaces, the screen or the version. */
export function sameSheet(a: Draft, b: Draft): boolean {
  const values = (d: Draft) => {
    const levels = [...d.levels];
    while (levels.at(-1) === GoalLevel.GOAL_LEVEL_UNSPECIFIED) levels.pop();
    const upgrades = d.upgrades.map((u) => [u.on, u.pct.trim()]);
    return JSON.stringify([
      d.status,
      d.comment.trim(),
      d.tests.trim(),
      d.tasks.trim(),
      d.assessed,
      d.required.trim(),
      upgrades,
      levels,
    ]);
  };
  return values(a) === values(b);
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

/** The entry the screen sends for a row: what is typed, with a percent that is not a number replaced by the saved one (it is shown as an error, nothing is cleared). */
export function entryOf(
  studentId: string,
  d: Draft,
  saved: CompletionRow | undefined,
): { entry: CompletionEntry; bad: string[] } {
  const bad: string[] = [];
  const pick = (text: string, field: string, was: number | undefined): number | undefined => {
    const v = percentOf(text);
    if (v !== undefined && Number.isNaN(v)) {
      bad.push(field);
      return was;
    }
    return v;
  };
  const upgrades: Upgrade[] = d.upgrades.map((u, i) => {
    const v = percentOf(u.pct);
    if (v !== undefined && Number.isNaN(v)) bad.push(`upgrade_percent:${i}:range`);
    return { on: dayOf(u.on), percent: v !== undefined && Number.isNaN(v) ? saved?.upgrades[i]?.percent : v };
  });
  return {
    bad,
    entry: {
      studentId,
      status: d.status,
      comment: d.comment,
      testsPercent: pick(d.tests, 'tests_percent', saved?.testsPercent),
      assignmentsPercent: pick(d.tasks, 'assignments_percent', saved?.assignmentsPercent),
      assessedOn: dayOf(d.assessed),
      requiredPercent: pick(d.required, 'required_percent', saved?.requiredPercent),
      goalLevels: d.levels,
      upgrades,
      rowVersion: d.base,
      // *Status wählen* on a saved sheet takes it back.
      clear: d.status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED,
    },
  };
}

/**
 * The sheet of an offering after the answer of a save. Several rows are saved side by side and every answer holds all rows, so an older
 * answer may come last: a row never goes back behind the version already shown. Only the sheet this answer took back (`cleared`) has no
 * version any more.
 */
export function forward(
  shown: GetCompletionsResponse | undefined,
  answer: GetCompletionsResponse | undefined,
  cleared = '',
): GetCompletionsResponse | undefined {
  if (!shown || !answer) return answer;
  const newer = new Map(shown.rows.map((r) => [r.studentId, r]));
  return {
    ...answer,
    rows: answer.rows.map((r) => {
      const now = newer.get(r.studentId);
      return now && r.studentId !== cleared && now.rowVersion > r.rowVersion ? now : r;
    }),
  };
}
