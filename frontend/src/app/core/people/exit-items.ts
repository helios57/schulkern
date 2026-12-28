import { HandoverItem } from '../../../gen/schulkern/core/v1/staff';
import { I18n, I18nKey } from '../i18n/i18n';

/** The text of what goes over, for one and for more; a kind without one is left out. */
const ITEM_KEYS: Readonly<Record<string, [I18nKey, I18nKey]>> = {
  coachees: ['people.exit.item.coachee', 'people.exit.item.coachees'],
  offerings: ['people.exit.item.offering', 'people.exit.item.offerings'],
  sheets: ['people.exit.item.sheet', 'people.exit.item.sheets'],
  modules: ['people.exit.item.module', 'people.exit.item.modules'],
  special_offerings: ['people.exit.item.special', 'people.exit.item.specials'],
  deputies: ['people.exit.item.deputy', 'people.exit.item.deputies'],
};

/** "Klassenleitung 3./4. Klasse", "10 Coachees": what goes to the successor, in the server's order. */
export function itemText(i18n: Pick<I18n, 't'>, item: HandoverItem): string {
  if (item.kind === 'classes') return i18n.t('people.exit.item.classes', { names: item.names.join(', ') });
  const keys = ITEM_KEYS[item.kind];
  const text = keys ? i18n.t(keys[item.count === 1 ? 0 : 1], { n: item.count }) : '';
  return item.kind === 'sheets' && item.names.length > 0 ? `${text} (${item.names.join(', ')})` : text;
}

/** The items in one line: "Klassenleitung 3./4. Klasse · 10 Coachees". */
export function itemsText(i18n: Pick<I18n, 't'>, items: readonly HandoverItem[]): string {
  return items
    .map((item) => itemText(i18n, item))
    .filter((text) => text !== '')
    .join(' · ');
}
