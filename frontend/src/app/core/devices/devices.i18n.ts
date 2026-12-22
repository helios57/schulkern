import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/devices.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/devices.json'),
  'it-CH': () => import('../../../i18n/it-CH/devices.json'),
  en: () => import('../../../i18n/en/devices.json'),
};

/** The texts of the shared tablets (slice 3A.5): one lazy chunk per locale. */
export const devicesDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
