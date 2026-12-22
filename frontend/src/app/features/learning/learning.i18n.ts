import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/learning.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/learning.json'),
  'it-CH': () => import('../../../i18n/it-CH/learning.json'),
  en: () => import('../../../i18n/en/learning.json'),
};

/** The texts of the feature learning (milestone 6B): one lazy chunk per locale, loaded with its pages. */
export const learningDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
