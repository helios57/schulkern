import { MealBillingMode, MealPeriod, MealSettings, MealWeekdaysBy } from '../../../gen/schulkern/meals/v1/meals';
import { checkDraft, draftOf, parseChf, toggled } from './settings-form';

const settings = MealSettings.fromPartial({
  priceRappen: 950n,
  staffPriceRappen: 475n,
  cutoff: '08:00',
  periods: [MealPeriod.MEAL_PERIOD_YEAR],
  costCentre: 'Verpflegung',
  sites: [{ siteId: 's', name: 'Lernwil', weekdays: [1, 2] }],
  version: 3n,
  weekdaysBy: MealWeekdaysBy.MEAL_WEEKDAYS_BY_FAMILY,
  billing: { mode: MealBillingMode.MEAL_BILLING_MODE_PER_MEAL },
});

describe('the lunch settings form', () => {
  it('reads francs as typed', () => {
    expect(['9.50', ' 9,5 ', '9', '0', '9.52', '-1', 'x', ''].map(parseChf)).toEqual([
      950n,
      950n,
      900n,
      0n,
      undefined,
      undefined,
      undefined,
      undefined,
    ]);
  });

  it('saves what it opened with, with the version it was opened at', () => {
    expect(checkDraft(draftOf(settings))).toEqual({ settings, errors: {} });
    expect(checkDraft({ ...draftOf(settings), cutoff: '7:30' }).settings?.cutoff).toBe('07:30');
  });

  it('names every wrong field and saves nothing', () => {
    const wrong = { ...draftOf(settings), price: 'x', staffPrice: '', cutoff: '25:00', periods: [], costCentre: ' ' };
    expect(checkDraft(wrong)).toEqual({
      errors: {
        price: 'meals.set.error.price',
        staffPrice: 'meals.set.error.price',
        cutoff: 'meals.set.error.cutoff',
        periods: 'meals.set.error.periods',
        costCentre: 'meals.set.error.costCentre',
      },
    });
  });

  it('asks for every amount of the flat rate, and keeps the month of a planned change', () => {
    const rates = [0, 1, 2, 3, 4, 5].map((weekdays) => ({
      weekdays,
      priceRappen: BigInt(weekdays * 125_000),
      staffPriceRappen: 0n,
    }));
    const flat = MealSettings.fromPartial({
      ...settings,
      billing: {
        mode: MealBillingMode.MEAL_BILLING_MODE_FLAT,
        rates,
        validFrom: { year: 2027, month: 2, day: 1 },
      },
    });
    const draft = draftOf(flat);
    const saved = checkDraft(draft);
    expect(saved.settings?.billing?.rates).toEqual(rates);
    expect(saved.billingFrom).toEqual({ year: 2027, month: 2, day: 1 });
    const missing = draft.rates.map((r, n) => (n === 3 ? { ...r, staff: '' } : r));
    expect(checkDraft({ ...draft, rates: missing }).errors).toEqual({ rates: 'meals.set.error.rates' });
    // Per meal nobody looks at the amounts.
    const perMeal = { ...draft, rates: missing, mode: MealBillingMode.MEAL_BILLING_MODE_PER_MEAL };
    expect(checkDraft(perMeal).settings?.billing?.rates).toEqual([]);
  });

  it('adds and removes a weekday in order', () => {
    expect([toggled([1, 4], 2), toggled([1, 2, 4], 2)]).toEqual([
      [1, 2, 4],
      [1, 4],
    ]);
  });
});
