import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/letters.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/letters.json'),
  'it-CH': () => import('../../../i18n/it-CH/letters.json'),
  en: () => import('../../../i18n/en/letters.json'),
};

/** The texts of the letters of the school (slice 9B.49). */
export const lettersDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
