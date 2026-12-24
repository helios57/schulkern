import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/attendance.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/attendance.json'),
  'it-CH': () => import('../../../i18n/it-CH/attendance.json'),
  en: () => import('../../../i18n/en/attendance.json'),
};

/** The texts of the attendance list: one lazy chunk per locale, loaded with its page. */
export const attendanceDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
