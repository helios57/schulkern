import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/feedback.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/feedback.json'),
  'it-CH': () => import('../../../i18n/it-CH/feedback.json'),
  en: () => import('../../../i18n/en/feedback.json'),
};

/** The texts of the feedback sheet: one lazy chunk per locale, loaded with the sheet. */
export const feedbackDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
