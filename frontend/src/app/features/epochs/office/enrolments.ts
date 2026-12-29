import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';

/** The state of a limited offering in the overview: after the draw, before it, too few, or enough. */
export interface PlacesState {
  key: I18nKey;
  params: Record<string, number>;
  tone: ChipTone;
  icon: IconName;
  /** The meter's numbers: confirmed after the draw, else the requests, against the maximum. */
  count: number;
  max: number;
}

export function placesState(o: Offering): PlacesState {
  const limit = o.fields?.maxParticipants ?? 0;
  const min = o.fields?.minParticipants ?? 0;
  // The meter of an offering with only a minimum runs against the minimum (slice 2D.3: *3 / 6*).
  const max = limit > 0 ? limit : min;
  // A draw run decided the places. A limited offering whose requests fit them is settled at the close without
  // a draw and reads as enough for all.
  if (o.drawn && o.lottery) {
    return {
      key: 'epochs.enrol.state.drawn',
      params: { n: o.enrolled, w: o.waitlisted },
      tone: 'ok',
      icon: 'check',
      count: o.enrolled,
      max,
    };
  }
  const asked = o.enrolled + o.requested;
  if (limit > 0 && o.requested > limit) {
    return { key: 'epochs.catalog.hint.draw', params: {}, tone: 'accent', icon: 'clock', count: asked, max };
  }
  if (min > 0 && asked < min) {
    return { key: 'epochs.catalog.hint.low', params: {}, tone: 'warn', icon: 'alert', count: asked, max };
  }
  return { key: 'epochs.enrol.state.enough', params: {}, tone: 'ok', icon: 'check', count: asked, max };
}

/** The meter's width in percent, at most 100. */
export function percent(count: number, max: number): number {
  return max > 0 ? Math.min(100, Math.round((100 * count) / max)) : 0;
}

/** "1 Regel" / "3 Regeln"; empty for none. */
export function rulesText(i18n: I18n, n: number): string {
  if (n <= 0) return '';
  return i18n.t(n === 1 ? 'epochs.catalog.rules' : 'epochs.catalog.rules.many', { n });
}

/** An offering below its minimum (*Unter Mindestgrösse*): the overview offers to cancel it (UJ-17.S40). */
export function underFilled(o: Offering): boolean {
  return placesState(o).key === 'epochs.catalog.hint.low';
}

/** What a cancel does, as the confirmation lists it (UJ-17.S40): the enrolments, the window, who is told. */
export function cancelConsequences(i18n: I18n, enrolments: number, slot: string, teachers: string): string[] {
  const lines: string[] = [];
  if (enrolments > 0) {
    lines.push(
      enrolments === 1 ? i18n.t('epochs.cancel.enrolments.one') : i18n.t('epochs.cancel.enrolments', { n: enrolments }),
      i18n.t('epochs.cancel.window', { slot }),
      i18n.t('epochs.cancel.told', { teachers }),
    );
  } else {
    lines.push(i18n.t('epochs.cancel.toldTeachers', { teachers }));
  }
  lines.push(i18n.t('epochs.cancel.visible'));
  return lines;
}
