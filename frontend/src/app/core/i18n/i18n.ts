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

/**
 * The key of the local mirror of the person's appearance and language (core/appearance; public/boot.js
 * reads it before the first paint).
 */
export const MIRROR_KEY = 'sk.prefs';

/** The language of the local mirror, if it holds one: what this device last showed. */
export function mirroredLocale(view: Window | null): Locale | undefined {
  try {
    const raw: unknown = JSON.parse(view?.localStorage.getItem(MIRROR_KEY) ?? '{}');
    const locale = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>)['locale'] : undefined;
    return LOCALES.find((l) => l === locale);
  } catch {
    return undefined;
  }
}

/** The keys of the name of the *Modulform Blockzeit*: of the epochs, and of the audit trail in core. */
const STUDY_TIME: readonly string[] = ['modules.kind.studyTime', 'people.trail.kind.studyTime'];

/**
 * The translation service: signal-based, with one dictionary per feature and locale that is loaded
 * with the feature (no @angular/localize; the locale can change at runtime). A key is
 * "<feature>.<key>", e.g. "shell.nav.start", and is typed: only keys of the de-CH dictionaries
 * compile (keys.ts). "{name}" placeholders are filled from params.
 */
@Injectable({ providedIn: 'root' })
export class I18n {
  private readonly document = inject(DOCUMENT);
  private readonly loaders = new Map<string, DictionaryLoader>();
  /** Counts the calls of use(); a call that is no longer the latest drops its result. */
  private generation = 0;
  private readonly state = signal<{ locale: Locale; features: Readonly<Record<string, Dictionary>> }>({
    // The language this device showed last; the school's default language follows at the start (Appearance.begin).
    locale: mirroredLocale(this.document.defaultView) ?? DEFAULT_LOCALE,
    features: {},
  });

  /** The current locale. */
  readonly locale = computed(() => this.state().locale);

  constructor() {
    this.document.documentElement.lang = this.state().locale;
  }

  /**
   * Registers a feature's loader and loads its texts for the locale that is current when the
   * loading finishes: if the locale changed meanwhile, the texts are loaded again for the new one.
   */
  async register(feature: string, loader: DictionaryLoader): Promise<void> {
    this.loaders.set(feature, loader);
    for (;;) {
      const locale = this.state().locale;
      const dictionary = await loader(locale);
      // Registered again with another loader while this one was loading: that call takes over.
      if (this.loaders.get(feature) !== loader) return;
      if (this.state().locale === locale) {
        this.state.update((s) => ({ locale: s.locale, features: { ...s.features, [feature]: dictionary } }));
        return;
      }
    }
  }

  /**
   * Switches the locale: loads every registered feature first, also those that register while it
   * loads, then swaps all texts at once. Of two switches that overlap the later call wins,
   * whichever loads faster; the earlier one resolves without changing anything.
   */
  async use(locale: Locale): Promise<void> {
    const generation = ++this.generation;
    const loaded = new Map<string, Dictionary>();
    for (;;) {
      const missing = [...this.loaders].filter(([feature]) => !loaded.has(feature));
      if (missing.length === 0) break;
      const entries = await Promise.all(
        missing.map(async ([feature, loader]) => [feature, await loader(locale)] as const),
      );
      if (generation !== this.generation) return;
      for (const [feature, dictionary] of entries) loaded.set(feature, dictionary);
    }
    this.state.set({ locale, features: Object.fromEntries(loaded) });
    this.document.documentElement.lang = locale;
  }

  /** The school's own names (REQ-CUST-GOV-066, REQ-CUST-ACAD-039), by the key of the built-in name; the same in every language. */
  private readonly own = signal<ReadonlyMap<string, string>>(new Map());

  /** Sets the school's own names: wherever a role is named (*shell.role.…*), its own name stands instead of the built-in one. */
  setRoleNames(names: readonly { role: string; name: string }[]): void {
    this.own.update(
      (own) =>
        new Map([
          ...[...own].filter(([key]) => STUDY_TIME.includes(key)),
          ...names.map((n) => [`shell.role.${n.role}`, n.name] as const),
        ]),
    );
  }

  /** Sets the school's own name of the *Modulform Blockzeit*; empty is the built-in one. */
  setStudyTimeName(name: string): void {
    this.own.update((own) => {
      const next = new Map(own);
      for (const key of STUDY_TIME) {
        if (name) next.set(key, name);
        else next.delete(key);
      }
      return next;
    });
  }

  /** The text for a key in the current locale. Reads a signal, so templates follow a locale change. */
  t(key: I18nKey, params?: Readonly<Record<string, string | number>>): string {
    return this.own().get(key) ?? this.builtin(key, params);
  }

  /** The text of the dictionary, whatever the school calls it. */
  builtin(key: I18nKey, params?: Readonly<Record<string, string | number>>): string {
    const dot = key.indexOf('.');
    const text = this.state().features[key.slice(0, dot)]?.[key.slice(dot + 1)];
    if (text === undefined) return key;
    if (!params) return text;
    return text.replace(/\{(\w+)\}/g, (placeholder, name: string) =>
      name in params ? String(params[name]) : placeholder,
    );
  }
}
