import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/auth.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/auth.json'),
  'it-CH': () => import('../../../i18n/it-CH/auth.json'),
  en: () => import('../../../i18n/en/auth.json'),
};

/** The texts of the sign-in pages: one lazy chunk per locale. */
export const authDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
