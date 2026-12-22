import { Dictionary, DictionaryLoader, Locale } from '../i18n/i18n';

const loaders: Record<Locale, () => Promise<{ default: Dictionary }>> = {
  'de-CH': () => import('../../../i18n/de-CH/notifications.json'),
  'fr-CH': () => import('../../../i18n/fr-CH/notifications.json'),
  'it-CH': () => import('../../../i18n/it-CH/notifications.json'),
  en: () => import('../../../i18n/en/notifications.json'),
};

/** The texts of the notification list: one lazy chunk per locale, loaded with its routes (the bell's are in shell.json). */
export const notificationsDictionary: DictionaryLoader = (locale) => loaders[locale]().then((m) => m.default);
