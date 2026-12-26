import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/permissions.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/permissions.json'),
  'it-CH': () => import('../../../i18n/it-CH/permissions.json'),
  en: () => import('../../../i18n/en/permissions.json'),
};

/** The texts of what the families allow (slice 9B.20). */
export const permissionsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
