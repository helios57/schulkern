import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { Epoch, EpochState, OfferingEffect } from '../../../../gen/schulkern/epochs/v1/catalog';
import { DroppedWeek, Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';

/** The short names of the weekdays 1–5 (Mo … Fr). */
export const DAYS: readonly I18nKey[] = [
  'modules.day.1',
  'modules.day.2',
  'modules.day.3',
  'modules.day.4',
  'modules.day.5',
];

/** The short name of the weekday of a date, also of a weekend: an enrolment window may end on a Sunday. */
export function dayOfDate(d: LocalDate): I18nKey {
  const all: readonly I18nKey[] = ['modules.day.7', ...DAYS, 'modules.day.6'];
  return all[new Date(Date.UTC(d.year, d.month - 1, d.day)).getUTCDay()]!;
}

/** "26.10." or "26.10.2026". */
export function date(d: LocalDate | undefined, withYear: boolean): string {
  if (!d) return '';
  const two = (n: number) => String(n).padStart(2, '0');
  return `${two(d.day)}.${two(d.month)}.` + (withYear ? String(d.year) : '');
}

/** "Epoche 2 · 26.10.–18.12.2026". */
export function epochLabel(i18n: I18n, e: Epoch): string {
  return i18n.t('modules.offer.epochOption', {
    n: e.number,
    from: date(e.dates?.firstDay, false),
    to: date(e.dates?.lastDay, true),
  });
}

/** The enrolment window of an epoch as the released card says it: "offen bis 09.10.2026, 18:00", "ab 30.11.2026". */
export function windowText(i18n: I18n, e: Epoch | undefined): string {
  if (!e) return '';
  if (e.state === EpochState.EPOCH_STATE_ENROLMENT_OPEN || e.yearPlanningOpen)
    return i18n.t('modules.offer.window.open', {
      day: date(e.dates?.enrolmentLastDay, true),
      time: e.dates?.enrolmentClosesAt ?? '',
    });
  if (e.state === EpochState.EPOCH_STATE_PLANNED && !e.enrolmentClosed)
    return i18n.t('modules.offer.window.from', { day: date(e.enrolmentFrom ?? e.dates?.enrolmentFirstDay, true) });
  return i18n.t('modules.offer.window.closed');
}

/**
 * The epoch a teacher offers in next: the first whose enrolment window is open or still to come, else
 * the first that has not ended.
 */
export function nextEpoch(epochs: readonly Epoch[]): Epoch | undefined {
  return (
    epochs.find(
      (e) =>
        e.state === EpochState.EPOCH_STATE_ENROLMENT_OPEN ||
        (e.state === EpochState.EPOCH_STATE_PLANNED && !e.enrolmentClosed),
    ) ?? epochs.find((e) => e.state !== EpochState.EPOCH_STATE_DONE)
  );
}

/** "Do 14:45–15:45", or "Ohne feste Zeit". */
export function slotText(i18n: I18n, o: Offering): string {
  const f = o.fields;
  if (!f || f.noFixedTime || f.weekday < 1) return i18n.t('modules.offer.noFixedTime');
  return `${i18n.t(DAYS[f.weekday - 1])} ${o.startsAt}–${o.endsAt}`;
}

/** "mindestens 6, höchstens 12", "höchstens 6", "mindestens 6", or "offen" without either. */
export function seatsText(i18n: I18n, o: Offering): string {
  const max = o.fields?.maxParticipants ?? 0;
  const min = o.fields?.minParticipants ?? 0;
  const parts = [
    ...(min > 0 ? [i18n.t('modules.offer.seats.min', { n: min })] : []),
    ...(max > 0 ? [i18n.t('modules.offer.seats.max', { n: max })] : []),
  ];
  return parts.length > 0 ? parts.join(', ') : i18n.t('modules.offer.seats.open');
}

/** The time line of an offering's block: "G1 · Do 13:30–15:45", without a group "Do 13:30–15:45". */
export function summaryText(i18n: I18n, o: Offering, withGrid = false): string {
  const group = o.fields?.groupLabel ?? '';
  const f = o.fields;
  // From two grids on the grid name follows the time: "Do 08:15-09:45 · Mittelstufe Spielhausen" (slice 2D.10).
  const grid = withGrid && o.gridName && f && !f.noFixedTime && f.weekday >= 1 ? [o.gridName] : [];
  return [...(group ? [group] : []), slotText(i18n, o), ...grid].join(' · ');
}

/** The room, or "kein Raum". */
export function roomText(i18n: I18n, o: Offering): string {
  return o.roomName || i18n.t('modules.offer.room.none');
}

/** "26.–30.10." for the Monday and Friday of a school week ("2026-10-26", "2026-10-30"); "28.12.–01.01." across a month. */
export function weekDates(monday: string, friday: string): string {
  const [, m1, d1] = monday.split('-');
  const [, m2, d2] = friday.split('-');
  return m1 === m2 ? `${d1}.–${d2}.${m2}.` : `${d1}.${m1}.–${d2}.${m2}.`;
}

/** The hint of a copy: "Epoche 3 hat 7 Wochen: Woche 8 («Lernkontrolle») wurde nicht übernommen."; "" when every week fitted. */
export function droppedWeeks(i18n: I18n, epoch: number, target: number, dropped: readonly DroppedWeek[]): string {
  if (dropped.length === 0) return '';
  const named = dropped.map((d) => (d.topic ? `${d.position} («${d.topic}»)` : String(d.position))).join(', ');
  return i18n.t(dropped.length === 1 ? 'modules.offer.weeksDropped.one' : 'modules.offer.weeksDropped.many', {
    epoch,
    n: target,
    week: named,
  });
}

/**
 * The line before a change of a released offering is saved (slice 2D.2; UJ-14.E12): who is told and how many plans
 * get a double-booked window, or that nobody is told. "" without enrolments.
 */
export function effectText(i18n: I18n, effect: OfferingEffect | undefined, o: Offering): string {
  if (!effect || effect.enrolments === 0) return '';
  const one = effect.enrolments === 1;
  if (!effect.notifies)
    return i18n.t(one ? 'modules.offer.effect.quiet.one' : 'modules.offer.effect.quiet.many', {
      n: effect.enrolments,
      slot: slotText(i18n, o),
      room: roomText(i18n, o),
    });
  const told = i18n.t(one ? 'modules.offer.effect.one' : 'modules.offer.effect.many', { n: effect.enrolments });
  if (effect.clashPlans === 0) return told;
  const clash = i18n.t(effect.clashPlans === 1 ? 'modules.offer.effect.clash.one' : 'modules.offer.effect.clash.many', {
    n: effect.clashPlans,
  });
  return `${told} ${clash}`;
}

/**
 * What an offering shows where its kind shows (slice 2D.11; REQ-CUST-ACAD-039): the label of its *Art*, else the
 * kind's built-in one (`fallback`, which each screen words as it did before).
 */
export function artLabel(o: Pick<Offering, 'typeLabel'>, fallback: string): string {
  return o.typeLabel || fallback;
}

/** The colour 1–12 of the palette an offering carries: its *Art*'s, else its subject's; 0 for none. */
export function colourOf(o: Pick<Offering, 'typeColour' | 'subjectColour'>): number {
  return o.typeColour || o.subjectColour || 0;
}
