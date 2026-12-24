import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/visits.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/visits.json'),
  'it-CH': () => import('../../../i18n/it-CH/visits.json'),
  en: () => import('../../../i18n/en/visits.json'),
};

/** The texts of the announced visits: one lazy chunk per locale, loaded with their pages. */
export const visitsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
