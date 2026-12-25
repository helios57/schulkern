import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/schoolyear.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/schoolyear.json'),
  'it-CH': () => import('../../../i18n/it-CH/schoolyear.json'),
  en: () => import('../../../i18n/en/schoolyear.json'),
};

/** The texts of the next school year in preparation (slice 11A.2a): one lazy chunk per locale. */
export const schoolYearDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
