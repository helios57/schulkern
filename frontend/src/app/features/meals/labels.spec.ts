import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  MealDay,
  MealDayState,
  MealLine,
  MealLineKind,
  MealMenu,
  MealPeriod,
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
  lineCalculation,
  lineReduction,
  lineTitle,
  parsePercent,
  percent,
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
const line = (o: Partial<MealLine>) =>
  MealLine.fromPartial({
    kind: MealLineKind.MEAL_LINE_KIND_SUBSCRIPTION,
    period: MealPeriod.MEAL_PERIOD_UNTIL_CHRISTMAS,
    weekdays: [2],
    firstDay: day(3),
    lastDay: day(15, 12),
    quantity: 7,
    unitRappen: 950n,
    amountRappen: 6650n,
    ...o,
  });

describe('the texts of the lunch', () => {
  it('writes amounts in francs, a credit with a minus', () => {
    expect([chf(6650n), chf(-950n), chf(5), chf(0)]).toEqual(['CHF 66.50', '−CHF 9.50', 'CHF 0.05', 'CHF 0.00']);
  });

  it('knows the weekday of a day and the day after a month', () => {
    expect([weekdayOf(day(2)), weekdayOf(day(8)), dayText(i18n, day(12))]).toEqual([1, 7, 'short.4 12.11.2026']);
    expect([addDays(day(30), 1), addDays(day(1), -1)]).toEqual([day(1, 12), day(31, 10)]);
    expect([perWeek(i18n, 1), perWeek(i18n, 2)]).toEqual(['perWeek.one{"n":1}', 'perWeek.many{"n":2}']);
  });

  it('names a line by its period and shows the calculation', () => {
    const month = line({ period: MealPeriod.MEAL_PERIOD_MONTH, weekdays: [2, 4] });
    expect(lineTitle(i18n, line({}))).toBe('line.christmas{"day":"day.2"}');
    expect(lineTitle(i18n, line({ period: MealPeriod.MEAL_PERIOD_UNTIL_EASTER }))).toBe('line.easter{"day":"day.2"}');
    expect(lineTitle(i18n, line({ period: MealPeriod.MEAL_PERIOD_YEAR }))).toBe('line.year{"day":"day.2"}');
    expect(lineTitle(i18n, month)).toBe('line.month{"month":"November 2026"}');
    expect(lineTitle(i18n, line({ period: MealPeriod.MEAL_PERIOD_QUARTER }))).toBe('line.quarter{"n":4,"year":2026}');
    expect(lineCalculation(i18n, line({}))).toBe('03.11.2026–15.12.2026 · 7 × CHF 9.50');
    expect(lineCalculation(i18n, month)).toBe('day.2, day.4 · 7 × CHF 9.50');
    const credit = line({
      kind: MealLineKind.MEAL_LINE_KIND_GOODWILL,
      firstDay: day(12),
      lastDay: day(12),
      quantity: 1,
      unitRappen: -950n,
      amountRappen: -950n,
    });
    expect([lineTitle(i18n, credit), lineCalculation(i18n, credit)]).toEqual([
      'line.goodwill',
      'short.4 12.11.2026 · 1 × CHF 9.50',
    ]);
    const adjusted = (amountRappen: bigint) =>
      lineTitle(i18n, line({ kind: MealLineKind.MEAL_LINE_KIND_ADJUSTMENT, amountRappen }));
    expect([adjusted(-950n), adjusted(950n)]).toEqual(['line.fewer', 'line.more']);
    expect(lineTitle(i18n, line({ kind: MealLineKind.MEAL_LINE_KIND_SINGLE }))).toBe('line.single');
    expect(lineTitle(i18n, line({ text: 'Mittagstisch November 2026' }))).toBe('Mittagstisch November 2026');
  });

  it('shows a part of the month, its reduction and the credit of an end', () => {
    const part = line({
      period: MealPeriod.MEAL_PERIOD_MONTH,
      quantity: 4,
      quantityFull: 8,
      amountRappen: 3345n,
      discountHundredths: 1200,
      discountRappen: -455n,
    });
    expect(lineCalculation(i18n, part)).toBe('line.part{"n":4,"m":8} · 4 × CHF 9.50 = CHF 38.00');
    expect(lineReduction(i18n, part)).toBe('reduction{"percent":"12 %"} (−CHF 4.55)');
    expect(lineReduction(i18n, line({}))).toBe('');
    const end = line({
      kind: MealLineKind.MEAL_LINE_KIND_ADJUSTMENT,
      quantity: 2,
      quantityFull: 8,
      unitRappen: -950n,
      amountRappen: -1900n,
      endsOn: day(19),
    });
    expect([lineTitle(i18n, end), lineCalculation(i18n, end)]).toEqual([
      'line.ends{"day":"19.11.2026"}',
      'line.part{"n":6,"m":8} · 2 × −CHF 9.50',
    ]);
  });

  it('reads a percentage from 0 to 100', () => {
    expect(['12', '7,5', '100 %', '', '120', '-1', 'x'].map(parsePercent)).toEqual([
      1200,
      750,
      10000,
      0,
      undefined,
      undefined,
      undefined,
    ]);
    expect([percent(1200), percent(750)]).toEqual(['12 %', '7.5 %']);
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
