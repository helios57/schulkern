import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/bus.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/bus.json'),
  'it-CH': () => import('../../../i18n/it-CH/bus.json'),
  en: () => import('../../../i18n/en/bus.json'),
};

/** The texts of the feature bus: one lazy chunk per locale, loaded with its pages. */
export const busDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
