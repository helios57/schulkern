import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/chores.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/chores.json'),
  'it-CH': () => import('../../../i18n/it-CH/chores.json'),
  en: () => import('../../../i18n/en/chores.json'),
};

/** The texts of the chore lists: one lazy chunk per locale, loaded with their pages. */
export const choresDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
