import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/settings.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/settings.json'),
  'it-CH': () => import('../../../i18n/it-CH/settings.json'),
  en: () => import('../../../i18n/en/settings.json'),
};

/** The texts of the school settings: one lazy chunk per locale, loaded with the page. */
export const settingsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
