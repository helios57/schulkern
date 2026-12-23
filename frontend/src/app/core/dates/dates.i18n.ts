import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/dates.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/dates.json'),
  'it-CH': () => import('../../../i18n/it-CH/dates.json'),
  en: () => import('../../../i18n/en/dates.json'),
};

/** The texts of the dates of the school year: one lazy chunk per locale, loaded with the pages that show them. */
export const datesDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
