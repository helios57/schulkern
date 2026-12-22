import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/health.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/health.json'),
  'it-CH': () => import('../../../i18n/it-CH/health.json'),
  en: () => import('../../../i18n/en/health.json'),
};

/** The texts of the feature health (milestone 6A): one lazy chunk per locale, loaded with its pages. */
export const healthDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
