import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/family.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/family.json'),
  'it-CH': () => import('../../../i18n/it-CH/family.json'),
  en: () => import('../../../i18n/en/family.json'),
};

/** The texts about who may do what for a child: her guardians' start page, the pickup list and whom the child is not handed over to (slice 9B.2). */
export const familyDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
