import {
  CompletionStatus,
  CompletionTotals,
  GoalLevel,
  MyCompletion,
  Upgrade,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { I18nKey } from '../../../core/i18n/i18n';
import { tenths } from './plan';

/** What a tile of *Meine Abschlüsse* shows: WS completed of WS enrolled and modules completed of modules (slice 2F.3; UJ-15.S20, UJ-02.S7). */
export interface TileView {
  /** A tile without a module reads *–*. */
  empty: boolean;
  done: string;
  enrolled: string;
  /** The meter, 0–100. */
  percent: number;
  modulesDone: number;
  modules: number;
}

/** The tile of some totals; `decimal` is the locale's decimal separator. */
export function tileOf(t: CompletionTotals | undefined, decimal: string): TileView {
  const enrolled = t?.enrolledTenths ?? 0;
  const done = t?.completedTenths ?? 0;
  return {
    empty: !t || t.modules === 0,
    done: tenths(done, decimal),
    enrolled: tenths(enrolled, decimal),
    percent: enrolled > 0 ? Math.min(100, Math.round((100 * done) / enrolled)) : 0,
    modulesDone: t?.completedModules ?? 0,
    modules: t?.modules ?? 0,
  };
}

/** *Tests · Aufträge*: `45 % · 60 %`, a missing one reads *–*, none at all reads *–*. */
export function percentText(tests: number | undefined, tasks: number | undefined): string {
  if (tests === undefined && tasks === undefined) return '–';
  const one = (v: number | undefined) => (v === undefined ? '–' : `${v} %`);
  return `${one(tests)} · ${one(tasks)}`;
}

/** The state of a row as a key of the dictionary: the five statuses the family sees, else *Offen* (also *Bitte abmelden*, which the server never sends). */
export function stateKey(r: MyCompletion): I18nKey {
  switch (r.status) {
    case CompletionStatus.COMPLETION_STATUS_COMPLETED:
      return 'plan.cp.state.done';
    case CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE:
      return 'plan.cp.state.upgrade';
    case CompletionStatus.COMPLETION_STATUS_ATTENDED:
      return 'plan.cp.state.attended';
    case CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED:
      return 'plan.cp.state.not';
    case CompletionStatus.COMPLETION_STATUS_WORK_MISSING:
      return 'plan.cp.state.missing';
    default:
      return 'plan.cp.state.open';
  }
}

/** The WS of these statuses count as completed: *Abgeschlossen*, *Abgeschlossen mit Upgrade* and *Besucht*. */
export function countsAsDone(s: CompletionStatus): boolean {
  return (
    s === CompletionStatus.COMPLETION_STATUS_COMPLETED ||
    s === CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE ||
    s === CompletionStatus.COMPLETION_STATUS_ATTENDED
  );
}

/** The tone of the chip of a row: ok for a completed module, danger for *Nicht abgeschlossen*, warn for *LK oder Produkt fehlt*, else neutral. */
export function stateTone(s: CompletionStatus): 'ok' | 'danger' | 'warn' | 'neutral' {
  if (countsAsDone(s)) return 'ok';
  if (s === CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED) return 'danger';
  if (s === CompletionStatus.COMPLETION_STATUS_WORK_MISSING) return 'warn';
  return 'neutral';
}

/** *08.01.2027 · 80 %* of an upgrade: each part that is set, *–* for an upgrade with neither. */
export function upgradeText(u: Upgrade, day: (d: LocalDate) => string): string {
  const parts = [u.on ? day(u.on) : '', u.percent === undefined ? '' : `${u.percent} %`].filter((p) => p !== '');
  return parts.length > 0 ? parts.join(' · ') : '–';
}

/** The three levels of a goal, worst first, as the buttons of the self-reflection list them. */
export const LEVELS: readonly GoalLevel[] = [
  GoalLevel.GOAL_LEVEL_PRACTISING,
  GoalLevel.GOAL_LEVEL_GOOD,
  GoalLevel.GOAL_LEVEL_VERY_GOOD,
];

/** The word of a level, *noch nichts gewählt* for none. */
export function levelKey(l: GoalLevel): I18nKey {
  switch (l) {
    case GoalLevel.GOAL_LEVEL_PRACTISING:
      return 'plan.rf.level.1';
    case GoalLevel.GOAL_LEVEL_GOOD:
      return 'plan.rf.level.2';
    case GoalLevel.GOAL_LEVEL_VERY_GOOD:
      return 'plan.rf.level.3';
    default:
      return 'plan.rf.level.0';
  }
}

/** *85 % von verlangten 60 %*: a percent against the one required of the student; without a required percent only the percent. */
export function againstRequired(
  percent: number | undefined,
  required: number | undefined,
  of: (p: number, r: number) => string,
): string {
  if (percent === undefined) return '–';
  return required === undefined ? `${percent} %` : of(percent, required);
}
