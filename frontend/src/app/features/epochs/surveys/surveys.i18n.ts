import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../../i18n/de-CH/survey.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/survey.json'),
  'it-CH': () => import('../../../../i18n/it-CH/survey.json'),
  en: () => import('../../../../i18n/en/survey.json'),
};

/** The texts of the surveys (slice 2H.1): one lazy chunk per locale. */
export const surveyDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
