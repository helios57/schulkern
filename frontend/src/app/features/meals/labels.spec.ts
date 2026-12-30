import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  MealDay,
  MealDayState,
  MealLine,
  MealLineKind,
  MealMenu,
  MealRules,
  MealSubscription,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18n } from '../../core/i18n/i18n';
import {
  addDays,
  chf,
  dayMeta,
  dayText,
  duration,
  errorText,
  lineDetail,
  lineTitle,
  perWeek,
  servedText,
  siteName,
  weekdayOf,
} from './labels';

const i18n = {
  t: (key: string, params?: object) => key.replace('meals.', '') + (params ? JSON.stringify(params) : ''),
  locale: () => 'de-CH',
} as unknown as I18n;

const day = (d: number, month = 11) => ({ year: 2026, month, day: d });
const line = (kind: MealLineKind, o: Partial<MealLine> = {}) =>
  MealLine.fromPartial({ kind, day: day(3), amountRappen: 7500n, ...o });

describe('the texts of the lunch', () => {
  it('writes amounts in francs, a credit with a minus', () => {
    expect([chf(6650n), chf(-950n), chf(5), chf(0)]).toEqual(['CHF 66.50', '−CHF 9.50', 'CHF 0.05', 'CHF 0.00']);
  });

  it('knows the weekday of a day and the day after a month', () => {
    expect([weekdayOf(day(2)), weekdayOf(day(8)), dayText(i18n, day(12))]).toEqual([1, 7, 'short.4 12.11.2026']);
    expect([addDays(day(30), 1), addDays(day(1), -1)]).toEqual([day(1, 12), day(31, 10)]);
    expect([perWeek(i18n, 1), perWeek(i18n, 2)]).toEqual(['perWeek.one{"n":1}', 'perWeek.many{"n":2}']);
  });

  it('names a line by what is billed, and says what it is about', () => {
    const K = MealLineKind;
    const lines = [
      line(K.MEAL_LINE_KIND_SUBSCRIPTION, { flatWeekdays: 2 }),
      line(K.MEAL_LINE_KIND_SUBSCRIPTION, { flatWeekdays: 1 }),
      line(K.MEAL_LINE_KIND_GOODWILL, { flatWeekdays: 2, amountRappen: -7500n }),
      line(K.MEAL_LINE_KIND_SINGLE, { day: day(12) }),
      line(K.MEAL_LINE_KIND_ADJUSTMENT, { day: day(12), amountRappen: -950n }),
    ];
    expect(lines.map((l) => [lineTitle(i18n, l), lineDetail(i18n, l)])).toEqual([
      ['line.flat{"month":"November 2026"}', 'flatDays.many{"n":2}'],
      ['line.flat{"month":"November 2026"}', 'flatDays.one{"n":1}'],
      ['line.goodwill', 'November 2026'],
      ['line.single', 'short.4 12.11.2026'],
      ['line.fewer', 'short.4 12.11.2026'],
    ]);
  });

  it('says when a meal was cancelled, with the date when it was another day', () => {
    const at = (iso: string) =>
      MealDay.fromPartial({
        day: day(12),
        menu: MealMenu.MEAL_MENU_VEGETARIAN,
        state: MealDayState.MEAL_DAY_STATE_CANCELLED,
        cancelledAt: new Date(iso),
      });
    expect(dayMeta(i18n, at('2026-11-12T07:30:00Z'))).toBe('days.cancelledAt{"time":"08:30"}');
    expect(dayMeta(i18n, at('2026-11-10T06:40:00Z'))).toBe('days.cancelledOn{"date":"10.11.2026","time":"07:40"}');
    expect(dayMeta(i18n, { ...at('2026-11-12T07:30:00Z'), state: MealDayState.MEAL_DAY_STATE_ON })).toBe(
      'menu.vegetarian',
    );
    const extra = { ...at('2026-11-12T07:30:00Z'), state: MealDayState.MEAL_DAY_STATE_ON, extra: true };
    expect(dayMeta(i18n, extra)).toBe('days.extra · menu.vegetarian');
  });

  it('names the weekdays a site serves, and no site where the school has one', () => {
    const rules = (sites: object[]) => MealRules.fromPartial({ sites });
    const two = rules([
      { siteId: 'a', name: 'Lernwil', weekdays: [1, 2, 5] },
      { siteId: 'b', name: 'Spielhausen', weekdays: [] },
    ]);
    expect(servedText(i18n, two, 'a')).toBe('served.site{"site":"Lernwil","days":"on.1, on.2 und on.5"}');
    expect(servedText(i18n, two, 'b')).toBe('served.none');
    expect(servedText(i18n, rules([{ siteId: '', name: '', weekdays: [4] }]), '')).toBe('served{"days":"on.4"}');
    expect([siteName(two.sites, 'b'), siteName(two.sites.slice(0, 1), 'a')]).toEqual(['Spielhausen', '']);
  });

  it('says how long a subscription runs', () => {
    const s = MealSubscription.fromPartial({ firstDay: day(3), lastDay: day(18, 12) });
    expect(duration(i18n, s)).toBe('kv.duration.ends{"from":"03.11.2026","to":"18.12.2026"}');
    expect(duration(i18n, { ...s, lastDay: undefined })).toBe('kv.duration.open{"from":"03.11.2026"}');
  });

  it('turns a refusal into words and anything else into the general text', () => {
    expect(errorText(i18n, new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'first_day_past'))).toBe(
      'error.first_day_past',
    );
    expect(errorText(i18n, new Error('x'))).toBe('error.failed');
  });
});
