import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/stepUp.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/stepUp.json'),
  'it-CH': () => import('../../../i18n/it-CH/stepUp.json'),
  en: () => import('../../../i18n/en/stepUp.json'),
};

/** The texts of the step-up prompt: one lazy chunk per locale, loaded with the sheet. */
export const stepUpDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
