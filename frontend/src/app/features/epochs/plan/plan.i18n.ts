import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../../i18n/de-CH/plan.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/plan.json'),
  'it-CH': () => import('../../../../i18n/it-CH/plan.json'),
  en: () => import('../../../../i18n/en/plan.json'),
};

/** The texts of the student's plan: one lazy chunk per locale, loaded with its routes. */
export const planDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
