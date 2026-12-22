import type { LanguageSettings, SettingsReach } from '../../../gen/schulkern/core/v1/settings';
import { LOCALES, Locale } from '../i18n/i18n';

/** The choice of the form: the offered languages and the default one, which is always offered. */
export interface LanguageDraft {
  offered: readonly Locale[];
  def: Locale;
}

/** The saved choice as the form opens with it; all languages while the server names none. */
export function draftOfLanguages(saved: LanguageSettings | undefined): LanguageDraft {
  const offered = LOCALES.filter((l) => saved?.offered.includes(l));
  if (offered.length === 0) return { offered: LOCALES, def: LOCALES[0] };
  return { offered, def: offered.find((l) => l === saved?.defaultLanguage) ?? offered[0]! };
}

/**
 * Ticks or unticks a language. The default language stays: unticking it is refused with the reason, 'last' when no other
 * language is offered (UJ-17.E9), else 'default' (another default has to be chosen first).
 */
export function toggled(draft: LanguageDraft, locale: Locale, on: boolean): LanguageDraft | 'last' | 'default' {
  if (!on && locale === draft.def) return draft.offered.length === 1 ? 'last' : 'default';
  return { ...draft, offered: LOCALES.filter((l) => (l === locale ? on : draft.offered.includes(l))) };
}

/** Another default language; it is offered from then on. */
export function withDefault(draft: LanguageDraft, def: Locale): LanguageDraft {
  return { def, offered: LOCALES.filter((l) => l === def || draft.offered.includes(l)) };
}

/** Whom the choice reaches: the languages it switches off, and how many people use them now (UJ-17.E22). */
export function switchedOff(
  saved: LanguageDraft,
  draft: LanguageDraft,
  reach: SettingsReach | undefined,
): { languages: readonly Locale[]; people: number } {
  const uses = (l: Locale) => reach?.languages.find((x) => x.language === l)?.people ?? 0;
  const languages = saved.offered.filter((l) => !draft.offered.includes(l) && uses(l) > 0);
  return { languages, people: languages.reduce((sum, l) => sum + uses(l), 0) };
}

/** Whether the school offers the same languages with the same default in both states of the settings. */
export function sameLanguages(a: LanguageSettings | undefined, b: LanguageSettings | undefined): boolean {
  const [x, y] = [draftOfLanguages(a), draftOfLanguages(b)];
  return x.def === y.def && x.offered.length === y.offered.length && x.offered.every((l) => y.offered.includes(l));
}
