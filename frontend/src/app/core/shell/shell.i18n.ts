import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/shell.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/shell.json'),
  'it-CH': () => import('../../../i18n/it-CH/shell.json'),
  en: () => import('../../../i18n/en/shell.json'),
};

/** The shell's texts: one lazy chunk per locale. */
export const shellDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
