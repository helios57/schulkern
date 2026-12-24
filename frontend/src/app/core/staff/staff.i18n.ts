import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/staff.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/staff.json'),
  'it-CH': () => import('../../../i18n/it-CH/staff.json'),
  en: () => import('../../../i18n/en/staff.json'),
};

/** The texts of the staff plan: one lazy chunk per locale, loaded with its pages. */
export const staffDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
