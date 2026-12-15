import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/requests.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/requests.json'),
  'it-CH': () => import('../../../i18n/it-CH/requests.json'),
  en: () => import('../../../i18n/en/requests.json'),
};

/** The texts of the requests to the owners of soft rules (slice 2D.4): one lazy chunk per locale. */
export const requestsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
