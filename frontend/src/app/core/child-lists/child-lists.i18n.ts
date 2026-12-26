import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/childlists.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/childlists.json'),
  'it-CH': () => import('../../../i18n/it-CH/childlists.json'),
  en: () => import('../../../i18n/en/childlists.json'),
};

/** The texts of the lists the team puts together (slice 9B.21). */
export const childListsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
