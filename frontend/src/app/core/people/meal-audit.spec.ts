import { mealChange, pairs } from './meal-audit';

const i18n = {
  t: (key: string, params?: object) => key.replace('people.trail.', '') + (params ? JSON.stringify(params) : ''),
};

describe('mealChange', () => {
  it('names the month that is taken back, and the weekly lunch of the staff', () => {
    expect(mealChange(i18n, { action: 'MEAL_WAIVED', before: '2027-02', after: '-7500' })).toBe(
      'change.mealMonthWaived{"month":"02.2027","amount":"−CHF 75.00"}',
    );
    expect(mealChange(i18n, { action: 'MEAL_GUEST_CANCELLED', before: '', after: '2026-11-17' })).toBe(
      'change.mealGuestCancelled{"day":"17.11.2026"}',
    );
    const staff = (before: string, after: string) => mealChange(i18n, { action: 'STAFF_LUNCH_SAVED', before, after });
    expect(staff('', 'days=2,4; from=2027-01-12')).toBe(
      'change.mealChanged{"from":"12.01.2027","plan":"offering.day.2, offering.day.4","before":"–"}',
    );
    expect(staff('2', 'days=; from=2027-02-01')).toBe(
      'change.mealChanged{"from":"01.02.2027","plan":"–","before":"offering.day.2"}',
    );
  });

  it('writes a subscription in words', () => {
    const after = 'days=2,4; menu=VEGETARIAN; from=2026-11-17';
    expect(mealChange(i18n, { action: 'MEAL_SUBSCRIBED', before: '', after })).toBe(
      'change.mealSubscribed{"from":"17.11.2026","plan":"offering.day.2, offering.day.4, meal.menu.vegetarian"}',
    );
    expect(mealChange(i18n, { action: 'MEAL_SUBSCRIPTION_CHANGED', before: 'days=1; menu=VEGAN', after })).toBe(
      'change.mealChanged{"from":"17.11.2026","plan":"offering.day.2, offering.day.4, meal.menu.vegetarian","before":"offering.day.1, meal.menu.vegan"}',
    );
    expect(pairs('x')).toEqual({});
  });

  it('counts the lines of an export', () => {
    expect(
      mealChange(i18n, { action: 'MEAL_LINES_EXPORTED', before: '', after: 'month=2026-11; rows=5; missing=1' }),
    ).toBe('change.mealLinesExported{"month":"11.2026","rows":"5","missing":"1"}');
  });

  it('names the end', () => {
    expect(mealChange(i18n, { action: 'MEAL_SUBSCRIPTION_ENDED', before: 'days=2', after: '2026-11-19' })).toBe(
      'change.mealEnded{"day":"19.11.2026","before":"offering.day.2"}',
    );
    expect(mealChange(i18n, { action: 'MEAL_SUBSCRIPTION_ENDED', before: 'days=2', after: 'open' })).toBe(
      'change.mealGoesOn{"before":"offering.day.2"}',
    );
  });

  it('leaves every other entry alone', () => {
    expect(mealChange(i18n, { action: 'ROLES_CHANGED', before: '', after: '' })).toBeUndefined();
  });
});
