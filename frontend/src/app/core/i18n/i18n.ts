import { DOCUMENT, Injectable, computed, inject, signal } from '@angular/core';
import type { I18nKey } from './keys';

export type { I18nKey };

/** The four locales of v1 (ADR-15); de-CH is the default. */
export const LOCALES = ['de-CH', 'fr-CH', 'it-CH', 'en'] as const;
export type Locale = (typeof LOCALES)[number];
export const DEFAULT_LOCALE: Locale = 'de-CH';

/** One feature's texts in one locale: a flat map of key to text. */
export type Dictionary = Readonly<Record<string, string>>;
/** Loads a feature's dictionary for a locale (a lazy chunk per feature and locale). */
export type DictionaryLoader = (locale: Locale) => Promise<Dictionary>;

/** Picks the first supported locale from the browser's list: exact match, then by language. */
export function pickLocale(preferred: readonly string[]): Locale {
  for (const tag of preferred) {
    const exact = LOCALES.find((l) => l.toLowerCase() === tag.toLowerCase());
    if (exact) return exact;
    const language = tag.toLowerCase().split('-')[0];
    const byLanguage = LOCALES.find((l) => l.toLowerCase().split('-')[0] === language);
    if (byLanguage) return byLanguage;
  }
  return DEFAULT_LOCALE;
}

/**
 * The translation service: signal-based, with one dictionary per feature and locale that is loaded
 * with the feature (no @angular/localize; the locale can change at runtime). A key is
 * "<feature>.<key>", e.g. "shell.start.title", and is typed: only keys of the de-CH dictionaries
 * compile (keys.ts). "{name}" placeholders are filled from params.
 */
@Injectable({ providedIn: 'root' })
export class I18n {
  private readonly document = inject(DOCUMENT);
  private readonly loaders = new Map<string, DictionaryLoader>();
  private readonly state = signal<{ locale: Locale; features: Readonly<Record<string, Dictionary>> }>({
    locale: pickLocale(this.document.defaultView?.navigator.languages ?? []),
    features: {},
  });

  /** The current locale. */
  readonly locale = computed(() => this.state().locale);

  constructor() {
    this.document.documentElement.lang = this.state().locale;
  }

  /** Registers a feature's loader and loads its texts for the current locale. */
  async register(feature: string, loader: DictionaryLoader): Promise<void> {
    this.loaders.set(feature, loader);
    const locale = this.state().locale;
    const dictionary = await loader(locale);
    // The locale may have changed while loading; use() then loads this feature itself.
    if (this.state().locale === locale) {
      this.state.update((s) => ({ locale: s.locale, features: { ...s.features, [feature]: dictionary } }));
    }
  }

  /** Switches the locale: loads every registered feature first, then swaps all texts at once. */
  async use(locale: Locale): Promise<void> {
    const entries = await Promise.all(
      [...this.loaders].map(async ([feature, loader]) => [feature, await loader(locale)] as const),
    );
    this.state.set({ locale, features: Object.fromEntries(entries) });
    this.document.documentElement.lang = locale;
  }

  /** The text for a key in the current locale. Reads a signal, so templates follow a locale change. */
  t(key: I18nKey, params?: Readonly<Record<string, string | number>>): string {
    const dot = key.indexOf('.');
    const text = this.state().features[key.slice(0, dot)]?.[key.slice(dot + 1)];
    if (text === undefined) return key;
    if (!params) return text;
    return text.replace(/\{(\w+)\}/g, (placeholder, name: string) =>
      name in params ? String(params[name]) : placeholder,
    );
  }
}
