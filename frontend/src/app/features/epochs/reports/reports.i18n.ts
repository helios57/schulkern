import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../../i18n/de-CH/reports.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/reports.json'),
  'it-CH': () => import('../../../../i18n/it-CH/reports.json'),
  en: () => import('../../../../i18n/en/reports.json'),
};

/** The texts of the reports and statistics (milestone 2G): one lazy chunk per locale, loaded with their routes. */
export const reportsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
