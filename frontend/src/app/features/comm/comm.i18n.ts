import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/comm.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/comm.json'),
  'it-CH': () => import('../../../i18n/it-CH/comm.json'),
  en: () => import('../../../i18n/en/comm.json'),
};

/** The texts of the communication: one lazy chunk per locale, loaded with its routes. */
export const commDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);

const rounds: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/rounds.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/rounds.json'),
  'it-CH': () => import('../../../i18n/it-CH/rounds.json'),
  en: () => import('../../../i18n/en/rounds.json'),
};

/** The texts of the rounds of conferences, loaded with the pages of the conferences. */
export const roundsDictionary: DictionaryLoader = (locale) => rounds[locale]().then((m) => m.default);
