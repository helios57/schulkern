import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/missing.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/missing.json'),
  'it-CH': () => import('../../../i18n/it-CH/missing.json'),
  en: () => import('../../../i18n/en/missing.json'),
};

/** The texts of a child who is missing: one lazy chunk per locale, loaded with the red bar and its pages. */
export const missingDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
