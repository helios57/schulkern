import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../../i18n/de-CH/reflection.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/reflection.json'),
  'it-CH': () => import('../../../../i18n/it-CH/reflection.json'),
  en: () => import('../../../../i18n/en/reflection.json'),
};

/**
 * The texts of the weekly and epoch reflection (slice 2F.11): the built-in statements, answers and questions and the labels of the
 * reflection page, the coach's plan and the settings. The text of a built-in key never changes once it is rolled out: another wording
 * gets another key, because an answer keeps the wording it was given to (DATA-MODEL §4, reflection_catalogs).
 */
export const reflectionDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
