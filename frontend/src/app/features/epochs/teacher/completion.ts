import { CompletionRow, CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';

/** What the teacher has typed for one participant: the same fields as the saved completion, the percents as text. */
export interface Draft {
  status: CompletionStatus;
  comment: string;
  tests: string;
  tasks: string;
  /** Typed since the last save: it is sent with the next save. */
  dirty: boolean;
  sheet: boolean;
}

/** The draft of a saved row. */
export function draftOf(row: CompletionRow, sheet = false): Draft {
  return {
    status: row.status,
    comment: row.comment,
    tests: row.testsPercent === undefined ? '' : String(row.testsPercent),
    tasks: row.assignmentsPercent === undefined ? '' : String(row.assignmentsPercent),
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
