import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../../i18n/de-CH/modules.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/modules.json'),
  'it-CH': () => import('../../../../i18n/it-CH/modules.json'),
  en: () => import('../../../../i18n/en/modules.json'),
};

/** The texts of the module catalog: one lazy chunk per locale, loaded with its routes. */
export const modulesDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
