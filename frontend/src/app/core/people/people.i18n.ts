import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/people.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/people.json'),
  'it-CH': () => import('../../../i18n/it-CH/people.json'),
  en: () => import('../../../i18n/en/people.json'),
};

/** The texts of the office's people area: one lazy chunk per locale, loaded with the area. */
export const peopleDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
