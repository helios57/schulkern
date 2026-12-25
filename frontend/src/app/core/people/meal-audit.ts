import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';

/** The entries of the lunch in the audit trail (feature meals, slice 3A.1): the change in words, for the trail and the dashboard. */

const DAYS: readonly I18nKey[] = [
  'people.trail.offering.day.1',
  'people.trail.offering.day.2',
  'people.trail.offering.day.3',
  'people.trail.offering.day.4',
  'people.trail.offering.day.5',
];

const MENUS: Readonly<Record<string, I18nKey>> = {
  STANDARD: 'people.trail.meal.menu.standard',
  VEGETARIAN: 'people.trail.meal.menu.vegetarian',
  VEGAN: 'people.trail.meal.menu.vegan',
};

const PERIODS: Readonly<Record<string, I18nKey>> = {
  YEAR: 'people.trail.meal.period.year',
  UNTIL_CHRISTMAS: 'people.trail.meal.period.christmas',
  UNTIL_EASTER: 'people.trail.meal.period.easter',
  MONTH: 'people.trail.meal.period.month',
  QUARTER: 'people.trail.meal.period.quarter',
};

/** The pairs of a stored value: "days=2,4; menu=VEGETARIAN" (the trail stores codes, never texts). */
export function pairs(value: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of value.split('; ')) {
    const at = part.indexOf('=');
    if (at > 0) out[part.slice(0, at)] = part.slice(at + 1);
  }
  return out;
}

/** "2026-11-12" as "12.11.2026". */
const day = (iso: string) => iso.split('-').reverse().join('.');

/** An amount of Rappen: "−CHF 9.50". */
function chf(rappen: string): string {
  const n = Number(rappen);
  const abs = Math.abs(n);
  return `${n < 0 ? '−' : ''}CHF ${Math.floor(abs / 100)}.${String(abs % 100).padStart(2, '0')}`;
}

/** A subscription in words: "Di, Do, vegetarisch, pro Monat". */
function plan(i18n: Pick<I18n, 't'>, p: Record<string, string>): string {
  const days = (p['days'] ?? '')
    .split(',')
    .map((d) => DAYS[Number(d) - 1])
    .filter((k) => k !== undefined)
    .map((k) => i18n.t(k));
  const menu = MENUS[p['menu'] ?? ''];
  const period = PERIODS[p['period'] ?? ''];
  return [...days, ...(menu ? [i18n.t(menu)] : []), ...(period ? [i18n.t(period)] : [])].join(', ');
}

/** The change of an entry of the lunch; undefined for an entry of anything else. */
export function mealChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'before' | 'after'>,
): string | undefined {
  switch (entry.action) {
    case 'MEAL_WAIVED':
      // A month at the flat rate: "2027-02".
      if (entry.before.length === 7)
        return i18n.t('people.trail.change.mealMonthWaived', { month: day(entry.before), amount: chf(entry.after) });
      return i18n.t('people.trail.change.mealWaived', { day: day(entry.before), amount: chf(entry.after) });
    case 'MEAL_LINES_EXPORTED': {
      const p = pairs(entry.after);
      return i18n.t('people.trail.change.mealLinesExported', {
        month: (p['month'] ?? '').split('-').reverse().join('.'),
        rows: p['rows'] ?? '',
        missing: p['missing'] ?? '',
      });
    }
    case 'MEAL_DAY_CANCELLED':
      return i18n.t('people.trail.change.mealDayCancelled', { day: day(entry.after) });
    case 'MEAL_GUEST_CANCELLED':
      return i18n.t('people.trail.change.mealGuestCancelled', { day: day(entry.after) });
    case 'MEAL_DAY_ADDED':
      return i18n.t('people.trail.change.mealDayAdded', { day: day(entry.after) });
    case 'MEAL_SUBSCRIPTION_ENDED':
      if (!entry.after) return i18n.t('people.trail.change.mealWithdrawn', { before: plan(i18n, pairs(entry.before)) });
      if (entry.after === 'open')
        return i18n.t('people.trail.change.mealGoesOn', { before: plan(i18n, pairs(entry.before)) });
      return i18n.t('people.trail.change.mealEnded', {
        day: day(entry.after),
        before: plan(i18n, pairs(entry.before)),
      });
    case 'MEAL_REDUCTION_SET':
      if (entry.before === entry.after)
        return i18n.t('people.trail.change.mealReductionReason', { percent: entry.after });
      return i18n.t('people.trail.change.mealReduced', { before: entry.before, after: entry.after });
    case 'MEAL_SUBSCRIBED': {
      const p = pairs(entry.after);
      return i18n.t('people.trail.change.mealSubscribed', { from: day(p['from'] ?? ''), plan: plan(i18n, p) });
    }
    // The weekly lunch of a member of the staff, entered by the office (slice 7B.6): the weekdays, none is the end of it.
    case 'STAFF_LUNCH_SAVED': {
      const p = pairs(entry.after);
      return i18n.t('people.trail.change.mealChanged', {
        from: day(p['from'] ?? ''),
        plan: plan(i18n, p) || '–',
        before: plan(i18n, { days: entry.before }) || '–',
      });
    }
    case 'MEAL_SUBSCRIPTION_CHANGED': {
      const p = pairs(entry.after);
      return i18n.t('people.trail.change.mealChanged', {
        from: day(p['from'] ?? ''),
        plan: plan(i18n, p),
        before: plan(i18n, pairs(entry.before)),
      });
    }
  }
  return undefined;
}
