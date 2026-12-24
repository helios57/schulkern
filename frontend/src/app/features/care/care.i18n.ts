import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/care.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/care.json'),
  'it-CH': () => import('../../../i18n/it-CH/care.json'),
  en: () => import('../../../i18n/en/care.json'),
};

/** The texts of the feature care: one lazy chunk per locale, loaded with its pages. */
export const careDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
