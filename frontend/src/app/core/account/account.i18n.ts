import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/account.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/account.json'),
  'it-CH': () => import('../../../i18n/it-CH/account.json'),
  en: () => import('../../../i18n/en/account.json'),
};

/** The texts of the account pages: one lazy chunk per locale, loaded with the page. */
export const accountDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
