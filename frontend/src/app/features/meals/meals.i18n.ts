import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/meals.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/meals.json'),
  'it-CH': () => import('../../../i18n/it-CH/meals.json'),
  en: () => import('../../../i18n/en/meals.json'),
};

/** The texts of the meals feature: one lazy chunk per locale, loaded with its routes. */
export const mealsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
