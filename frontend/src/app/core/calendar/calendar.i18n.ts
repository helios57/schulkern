import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/calendar.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/calendar.json'),
  'it-CH': () => import('../../../i18n/it-CH/calendar.json'),
  en: () => import('../../../i18n/en/calendar.json'),
};

/** The texts of the notification list: one lazy chunk per locale, loaded with its routes (the bell's are in shell.json). */
export const calendarDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
