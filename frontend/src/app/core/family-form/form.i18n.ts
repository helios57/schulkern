import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/form.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/form.json'),
  'it-CH': () => import('../../../i18n/it-CH/form.json'),
  en: () => import('../../../i18n/en/form.json'),
};

/** The texts of the form of the families (slice 9B.18). */
export const formDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
