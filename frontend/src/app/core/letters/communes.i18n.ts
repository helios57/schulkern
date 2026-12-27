import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/communes.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/communes.json'),
  'it-CH': () => import('../../../i18n/it-CH/communes.json'),
  en: () => import('../../../i18n/en/communes.json'),
};

/** The texts of the communes and the confirmations for them (slice 9B.50). */
export const communesDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
