import { Dictionary, DictionaryLoader, Locale } from '../../../core/i18n/i18n';

type Loaders = Record<Locale, () => Promise<{ default: Dictionary }>>;

const plan: Loaders = {
  'de-CH': () => import('../../../../i18n/de-CH/plan.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/plan.json'),
  'it-CH': () => import('../../../../i18n/it-CH/plan.json'),
  en: () => import('../../../../i18n/en/plan.json'),
};

const modules: Loaders = {
  'de-CH': () => import('../../../../i18n/de-CH/modules.json'),
  'fr-CH': () => import('../../../../i18n/fr-CH/modules.json'),
  'it-CH': () => import('../../../../i18n/it-CH/modules.json'),
  en: () => import('../../../../i18n/en/modules.json'),
};

/** The texts of the student's plan: one lazy chunk per locale, loaded with its routes. */
export const planDictionary: DictionaryLoader = (locale) => plan[locale]().then((m) => m.default);

/**
 * The texts of the module catalog, likewise. They stand beside those of the plan because nearly every page takes both: a module of its own would be
 * one more file of *Meine Woche* (REQ-TECH-SYS-004).
 */
export const modulesDictionary: DictionaryLoader = (locale) => modules[locale]().then((m) => m.default);
