import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/absences.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/absences.json'),
  'it-CH': () => import('../../../i18n/it-CH/absences.json'),
  en: () => import('../../../i18n/en/absences.json'),
};

/** The texts of the feature absences: one lazy chunk per locale, loaded with its pages. */
export const absencesDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
