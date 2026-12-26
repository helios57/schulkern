import { Dictionary, DictionaryLoader, Locale } from '../../core/i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/roll.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/roll.json'),
  'it-CH': () => import('../../../i18n/it-CH/roll.json'),
  en: () => import('../../../i18n/en/roll.json'),
};

/** The texts of the check-in, its overview and its settings: one lazy chunk per locale. */
export const rollDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
