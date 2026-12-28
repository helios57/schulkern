import { Allergen, MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import { MenuDish, MenuWeek } from '../../../gen/schulkern/meals/v1/menu';
import { TestBed } from '@angular/core/testing';
import { I18n, LOCALES } from '../../core/i18n/i18n';
import { mealsDictionary } from './meals.i18n';
import {
  ALLERGENS,
  allergenName,
  allergensText,
  dayTitle,
  grid,
  toggleAllergen,
  toggleNone,
  weekTitle,
  withDish,
} from './menu-plan';

const i18n = {
  t: (key: string, params?: object) => key.replace('meals.', '') + (params ? JSON.stringify(params) : ''),
  locale: () => 'de-CH',
} as unknown as I18n;
const day = (d: number) => ({ year: 2026, month: 11, day: d });
const curry = MenuDish.fromPartial({ day: day(17), menu: MealMenu.MEAL_MENU_VEGETARIAN, dish: 'Curry' });

describe('the weekly menu', () => {
  it('tells a missing declaration apart from a dish without allergens', () => {
    expect(allergensText(i18n, curry)).toBe('menuplan.undeclared');
    expect(allergensText(i18n, { declared: true, allergens: [] })).toBe(
      'menuplan.contains{"names":"menuplan.noneListed"}',
    );
    const two = [Allergen.ALLERGEN_GROUP_5, Allergen.ALLERGEN_GROUP_9];
    expect(allergensText(i18n, { declared: true, allergens: two })).toBe(
      'menuplan.contains{"names":"allergen.5, allergen.9"}',
    );
    expect([ALLERGENS[0], allergenName(i18n, 14), allergenName(i18n, 0)]).toEqual([1, 'allergen.14', '0']);
  });

  it('declares a dish with a group or with none of them, and takes it back', () => {
    const one = toggleAllergen(toggleAllergen(curry, 9), 5);
    expect([one.allergens, one.declared]).toEqual([[5, 9], true]);
    const none = toggleNone(one);
    expect([none.allergens, none.declared]).toEqual([[], true]);
    expect(toggleNone(none).declared).toBe(false);
    expect(toggleAllergen(toggleAllergen(curry, 9), 9).declared).toBe(false);
  });

  it('shows every day with its three menu lines', () => {
    const week = MenuWeek.fromPartial({ monday: day(16), days: [day(16), day(17)], dishes: [curry] });
    const rows = grid(week);
    expect(rows.map((r) => r.dishes.map((d) => d.dish))).toEqual([
      ['', '', ''],
      ['', 'Curry', ''],
    ]);
    expect(withDish([curry], { ...curry, dish: 'Risotto' }).map((d) => d.dish)).toEqual(['Risotto']);
    expect([weekTitle(week.monday), weekTitle(undefined)]).toEqual(['16.11.–20.11.2026', '']);
    expect(dayTitle(i18n, day(17))).toBe('day.2, 17.11.2026');
  });
});

it('offers all 14 groups of the ordinance, each with a name of its own, in every language', async () => {
  const real = TestBed.inject(I18n);
  for (const locale of LOCALES) {
    await real.use(locale);
    await real.register('meals', mealsDictionary);
    const names = ALLERGENS.map((a) => allergenName(real, a));
    expect(names.filter((name) => name.includes('meals.') || /^\d*$/.test(name))).toEqual([]);
    expect(new Set(names).size).toBe(14);
  }
});
