import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/weekplans.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/weekplans.json'),
  'it-CH': () => import('../../../i18n/it-CH/weekplans.json'),
  en: () => import('../../../i18n/en/weekplans.json'),
};

/** The texts of the feature weekplans: one lazy chunk per locale, loaded with its pages. */
export const weekplansDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
