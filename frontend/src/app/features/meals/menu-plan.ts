import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Allergen, MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import { MenuDish, MenuWeek } from '../../../gen/schulkern/meals/v1/menu';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { MENUS, addDays, weekdayName, weekdayOf } from './labels';

/** The names of the allergen groups of the LIV by their number, from the dictionaries. */
const NAMES: Readonly<Partial<Record<number, I18nKey>>> = {
  1: 'meals.allergen.1',
  2: 'meals.allergen.2',
  3: 'meals.allergen.3',
  4: 'meals.allergen.4',
  5: 'meals.allergen.5',
  6: 'meals.allergen.6',
  7: 'meals.allergen.7',
  8: 'meals.allergen.8',
  9: 'meals.allergen.9',
  10: 'meals.allergen.10',
  11: 'meals.allergen.11',
  12: 'meals.allergen.12',
  13: 'meals.allergen.13',
  14: 'meals.allergen.14',
};

/** The groups a dish can declare, in the order of the ordinance. */
export const ALLERGENS: readonly Allergen[] = Object.keys(NAMES).map(Number);

/** The name of a group; one without a name reads as its number, so a declaration never disappears. */
export function allergenName(i18n: I18n, a: Allergen): string {
  const key = NAMES[a];
  return key ? i18n.t(key) : String(a);
}

/**
 * What a dish declares: "Enthält: Erdnüsse, Sellerie", "Enthält: keine der aufgeführten Gruppen", or *Allergene nicht angegeben*. A missing
 * declaration never reads like a dish without allergens.
 */
export function allergensText(i18n: I18n, d: { declared: boolean; allergens: readonly Allergen[] }): string {
  if (!d.declared) return i18n.t('meals.menuplan.undeclared');
  const names = d.allergens.map((a) => allergenName(i18n, a)).join(', ');
  return i18n.t('meals.menuplan.contains', { names: names || i18n.t('meals.menuplan.noneListed') });
}

/** "16.11.–20.11.2026": the Monday and the Friday of a week. */
export function weekTitle(monday: LocalDate | undefined): string {
  if (!monday) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(monday.day)}.${pad(monday.month)}.–${numericDate(addDays(monday, 4))}`;
}

export function dayTitle(i18n: I18n, day: LocalDate): string {
  return `${weekdayName(i18n, weekdayOf(day))}, ${numericDate(day)}`;
}

/** The days of a week with a dish per menu line, the empty ones filled in: what the form edits and the plan shows. */
export function grid(week: MenuWeek): { day: LocalDate; id: string; dishes: MenuDish[] }[] {
  return week.days.map((day) => ({
    day,
    id: numericDate(day),
    dishes: MENUS.map((menu) => dishOf(week.dishes, day, menu)),
  }));
}

export function dishOf(dishes: readonly MenuDish[], day: LocalDate, menu: MealMenu): MenuDish {
  const id = numericDate(day);
  return (
    dishes.find((d) => numericDate(d.day) === id && d.menu === menu) ?? {
      day,
      menu,
      dish: '',
      declared: false,
      allergens: [],
    }
  );
}

/** The dishes with one changed. */
export function withDish(dishes: readonly MenuDish[], changed: MenuDish): MenuDish[] {
  const same = (d: MenuDish) => numericDate(d.day) === numericDate(changed.day) && d.menu === changed.menu;
  return [...dishes.filter((d) => !same(d)), changed];
}

/** A dish after a group was ticked or unticked: without any group it is no longer declared, *Keine der aufgeführten Gruppen* says so itself. */
export function toggleAllergen(d: MenuDish, a: Allergen): MenuDish {
  const allergens = d.allergens.includes(a)
    ? d.allergens.filter((x) => x !== a)
    : [...d.allergens, a].sort((x, y) => x - y);
  return { ...d, allergens, declared: allergens.length > 0 };
}

/** *Keine der aufgeführten Gruppen* ticked or unticked. */
export function toggleNone(d: MenuDish): MenuDish {
  return { ...d, allergens: [], declared: !(d.declared && d.allergens.length === 0) };
}
