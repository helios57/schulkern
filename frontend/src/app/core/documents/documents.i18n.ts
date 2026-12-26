import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/documents.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/documents.json'),
  'it-CH': () => import('../../../i18n/it-CH/documents.json'),
  en: () => import('../../../i18n/en/documents.json'),
};

/** The texts of the documents of the school (slice 9B.47). */
export const documentsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
