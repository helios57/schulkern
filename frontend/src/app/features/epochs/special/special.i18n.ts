import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../../i18n/de-CH/special.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/special.json'),
  'it-CH': () => import('../../../../i18n/it-CH/special.json'),
  en: () => import('../../../../i18n/en/special.json'),
};

/** The texts of the special days: one lazy chunk per locale, loaded with their pages and with the week that shows one. */
export const specialDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
