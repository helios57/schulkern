import { GrpcError } from 'nggorpc';
import { ConferenceRow, ConferenceStatus } from '../../../gen/schulkern/comm/v1/conference_rounds';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import type { ChipTone } from '../../ui/chip';

/** The states of a conference, in the order of the filter. */
export const STATUSES: readonly ConferenceStatus[] = [1, 2, 3, 4, 5, 6, 7];

const STATE_KEYS: Readonly<Record<number, I18nKey>> = {
  0: 'rounds.state.0',
  1: 'rounds.state.1',
  2: 'rounds.state.2',
  3: 'rounds.state.3',
  4: 'rounds.state.4',
  5: 'rounds.state.5',
  6: 'rounds.state.6',
  7: 'rounds.state.7',
};

export const statusKey = (s: ConferenceStatus): I18nKey => STATE_KEYS[s] ?? 'rounds.state.0';

/** Colour is never the only sign: the chip says the state in words. */
export const statusTone = (s: ConferenceStatus): ChipTone =>
  s === ConferenceStatus.CONFERENCE_STATUS_BOOKED || s === ConferenceStatus.CONFERENCE_STATUS_ASSIGNED
    ? 'ok'
    : s === ConferenceStatus.CONFERENCE_STATUS_OTHER
      ? 'warn'
      : 'neutral';

/** A heading of the list with its conferences. */
export interface RowGroup {
  readonly name: string;
  readonly rows: readonly ConferenceRow[];
}

/** The list by whole team, or by every person of it (only one when she is chosen), each in the order of time the server gives. */
export function rowGroups(rows: readonly ConferenceRow[], byPerson: boolean, userId: string): RowGroup[] {
  const out = new Map<string, ConferenceRow[]>();
  const put = (name: string, row: ConferenceRow) => out.set(name, [...(out.get(name) ?? []), row]);
  for (const row of rows) {
    if (!byPerson || row.team.length === 0) put(row.team.map((m) => m.name).join(', '), row);
    else for (const m of row.team) if (!userId || m.userId === userId) put(m.name, row);
  }
  return [...out].map(([name, list]) => ({ name, rows: list })).sort((a, b) => a.name.localeCompare(b.name));
}

const REFUSED: Readonly<Record<string, I18nKey>> = {
  stale: 'rounds.error.stale',
  guardians: 'rounds.error.stale', // the parents come apart now
  busy: 'rounds.error.busy',
  taken: 'rounds.error.taken',
  team: 'rounds.error.team',
  opened: 'rounds.error.opened',
  held: 'rounds.error.held',
  apart: 'rounds.error.apart',
  booked: 'rounds.error.booked',
  answer: 'rounds.error.answer',
  times: 'rounds.error.times',
  day: 'rounds.error.times',
  past: 'rounds.error.past',
  name: 'rounds.error.name',
  groups: 'rounds.error.groups',
  starts: 'rounds.error.starts',
  minutes: 'rounds.error.minutes',
  deadline_days: 'rounds.error.days',
  remind_days: 'rounds.error.days',
  date_id: 'rounds.error.date',
  deadline: 'rounds.error.deadline',
  texts: 'rounds.error.texts',
};

/** Why the server refused, in the words of the rounds. */
export function roundRefusal(i18n: I18n, error: unknown): string {
  const key = error instanceof GrpcError ? REFUSED[error.message] : undefined;
  return i18n.t(key ?? 'rounds.error');
}
