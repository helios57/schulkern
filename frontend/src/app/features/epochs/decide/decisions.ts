import { signal } from '@angular/core';
import { EnrolmentStatus, PendingEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import type { I18n } from '../../../core/i18n/i18n';
import { warningLines } from '../plan/warnings';

/**
 * The decision cards of a page: the enrolments waiting for a decision, plus the ones decided on this page,
 * which stay as they were decided (the card reads *Angenommen* with the comment) until the page is left. A
 * live reload hands the new list of waiting ones to `merge`.
 */
export class DecisionList {
  readonly items = signal<PendingEnrolment[]>([]);

  /** The waiting ones, as the server lists them now. */
  merge(waiting: readonly PendingEnrolment[]): void {
    const old = this.items();
    const byId = new Map(waiting.map((w) => [w.enrolmentId, w]));
    const kept = old.flatMap((o) => {
      const now = byId.get(o.enrolmentId);
      byId.delete(o.enrolmentId);
      if (now) return [now];
      return isWaiting(o) ? [] : [o];
    });
    this.items.set([...kept, ...byId.values()]);
  }

  /** An enrolment as decided: its card stays and shows the decision. */
  decided(item: PendingEnrolment): void {
    this.items.update((list) => list.map((i) => (i.enrolmentId === item.enrolmentId ? item : i)));
  }

  /** How many are still waiting. */
  waiting(): number {
    return this.items().filter(isWaiting).length;
  }
}

export function isWaiting(i: PendingEnrolment): boolean {
  return i.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING;
}

/** The lines of what the enrolment ran into: an unmet rule, *Nur nach Absprache*, a clash, a closed window, a trial. */
export function whyLines(i18n: I18n, i: PendingEnrolment): string[] {
  const lines = warningLines(
    i18n,
    i.warnings.filter((w) => w !== 'CLASH' && w !== 'TRIAL'),
    i.rules,
    [],
  );
  if (i.warnings.includes('CLASH')) lines.push(i18n.t('epochs.decide.clash'));
  if (i.warnings.includes('TRIAL')) lines.push(i18n.t('epochs.decide.trialLine'));
  return lines;
}

/** The first name of a person. */
export function firstName(name: string): string {
  return name.split(' ')[0] ?? name;
}
