import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/safety.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/safety.json'),
  'it-CH': () => import('../../../i18n/it-CH/safety.json'),
  en: () => import('../../../i18n/en/safety.json'),
};

/** The texts of the feature safety: one lazy chunk per locale, loaded with its pages. */
export const safetyDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
