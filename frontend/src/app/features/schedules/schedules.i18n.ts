import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/schedules.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/schedules.json'),
  'it-CH': () => import('../../../i18n/it-CH/schedules.json'),
  en: () => import('../../../i18n/en/schedules.json'),
};

/** The texts of the feature schedules (milestone 5B): one lazy chunk per locale, loaded with its pages. */
export const schedulesDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
