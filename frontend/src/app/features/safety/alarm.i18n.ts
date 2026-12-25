import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/alarm.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/alarm.json'),
  'it-CH': () => import('../../../i18n/it-CH/alarm.json'),
  en: () => import('../../../i18n/en/alarm.json'),
};

/** The texts of the assembly point: one lazy chunk per locale, loaded with its pages. */
export const alarmDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
