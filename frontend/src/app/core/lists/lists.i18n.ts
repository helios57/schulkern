import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/lists.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/lists.json'),
  'it-CH': () => import('../../../i18n/it-CH/lists.json'),
  en: () => import('../../../i18n/en/lists.json'),
};

/** The texts of the school's lists and of their filter: one lazy chunk per locale, loaded with the pages that show them. */
export const listsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
