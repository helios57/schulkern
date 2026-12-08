import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/epochs.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/epochs.json'),
  'it-CH': () => import('../../../i18n/it-CH/epochs.json'),
  en: () => import('../../../i18n/en/epochs.json'),
};

/** The texts of the epochs feature: one lazy chunk per locale, loaded with its routes. */
export const epochsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
