import { DOCUMENT, Injectable, inject, signal } from '@angular/core';
import { DEFAULT_LOCALE, LOCALES, Locale } from './i18n/i18n';

/**
 * The school's own labels of the grades by grade (slice 1D.16; REQ-CUST-GOV-028): a grade without one shows
 * the built-in label of the reader's language. WhoAmI and the live settings change fill it; the screens
 * read it through gradeText().
 */
export const ownGradeLabels = signal<ReadonlyMap<number, string>>(new Map());

/** Takes the own grade labels of WhoAmI or of a live settings change. */
export function setOwnGradeLabels(list: readonly { grade: number; label: string }[]): void {
  ownGradeLabels.set(new Map(list.map((l) => [l.grade, l.label])));
}

/** What /school.json tells about a test build (absent in production): the Testversion chip, the demo. */
export interface TestBuild {
  /** The build ID, e.g. "3f2a91c". */
  build: string;
  /** A demo instance (SCHULKERN_DEMO=1): visitors pick a profile on /demo instead of signing in. */
  demo: boolean;
  /** The tutorial videos the demo start page links (SCHULKERN_DEMO_VIDEOS_URL); empty without. */
  videosUrl: string;
}

/** A sign-in provider of the login page (slice 1C.4). */
export type Provider = 'MICROSOFT' | 'GOOGLE';

/** The school's name, short name and privacy notice as a live settings change carries them (slice 1B.1). */
export interface SchoolNames {
  name: string;
  shortName: string;
  privacyUrl: string;
}

/**
 * What the server tells everyone about the school (GET /school.json): its name on every page, the
 * short name in the header and on the login page, the privacy notice the login page links. A signed-in
 * shell applies the live changes of the settings (apply()).
 */
@Injectable({ providedIn: 'root' })
export class School {
  /** The school's name; empty until load() has answered. */
  readonly name = signal('');
  /** The short name (header, login page); empty until load() has answered. */
  readonly shortName = signal('');
  /** The privacy notice's https address; empty for none. */
  readonly privacyUrl = signal('');
  /** The test build, or null in production (and until load() has answered). */
  readonly testing = signal<TestBuild | null>(null);
  /** The sign-in providers the login page offers (configured and switched on), the school account first. */
  readonly providers = signal<readonly Provider[]>([]);
  /** The address of the logo, new with every change of the theme; empty while the school has none (slice 5A.1). */
  readonly logo = signal('');
  /** The languages the school offers, and its default one (slice 5A.3); all of them until load() has answered. */
  readonly locales = signal<readonly Locale[]>(LOCALES);
  readonly defaultLocale = signal<Locale>(DEFAULT_LOCALE);
  /** The scheme a new account starts with (slice 5A.2). */
  readonly defaultScheme = signal<'device' | 'light' | 'dark'>('device');
  private readonly document = inject(DOCUMENT);
  /** The version of the theme the page shows; null until load() has answered. */
  private themeVersion: number | null = null;

  /** Loads the name before the first render. A server that does not answer leaves it empty. */
  async load(): Promise<void> {
    try {
      const response = await fetch('/school.json', { cache: 'no-cache' });
      if (!response.ok) return;
      const school = (await response.json()) as {
        name?: unknown;
        short_name?: unknown;
        privacy_url?: unknown;
        testing?: { build?: unknown; demo?: unknown; videos_url?: unknown };
        providers?: unknown;
        theme_version?: unknown;
        logo?: unknown;
        default_scheme?: unknown;
        languages?: unknown;
        default_language?: unknown;
      };
      if (typeof school.name === 'string') this.name.set(school.name);
      this.shortName.set(typeof school.short_name === 'string' ? school.short_name : this.name());
      this.privacyUrl.set(https(school.privacy_url));
      const providers = Array.isArray(school.providers) ? (school.providers as unknown[]) : [];
      this.providers.set((['MICROSOFT', 'GOOGLE'] as const).filter((p) => providers.includes(p)));
      if (typeof school.theme_version === 'number') this.applyTheme(school.theme_version, school.logo === true);
      this.applyLanguages(school.languages, school.default_language);
      const scheme = (['light', 'dark'] as const).find((s) => s === school.default_scheme);
      this.defaultScheme.set(scheme ?? 'device');
      const testing = school.testing;
      if (testing && typeof testing.build === 'string') {
        const videos = typeof testing.videos_url === 'string' ? testing.videos_url : '';
        this.testing.set({
          build: testing.build,
          demo: testing.demo === true,
          // Only an absolute https address becomes a link (the server checks it at start too).
          videosUrl: videos.startsWith('https://') ? videos : '',
        });
      }
    } catch (error) {
      console.warn('The school could not be loaded', error);
    }
  }

  /**
   * Takes a version of the school theme: at the start (the page has just loaded /theme.css), after a gap, and from the live
   * change (SchoolThemeChanged, UJ-11.S7). A newer one than the page shows loads the stylesheet again: the new link takes
   * the place of the old one once it has arrived, so the page never stands without a theme and never reloads.
   */
  applyTheme(version: number, hasLogo: boolean): void {
    if (this.themeVersion !== null && version <= this.themeVersion) return;
    const first = this.themeVersion === null;
    this.themeVersion = version;
    this.logo.set(hasLogo ? `/logo.png?v=${version}` : '');
    if (first) return;
    const head = this.document.head;
    const next = this.document.createElement('link');
    next.rel = 'stylesheet';
    next.href = `theme.css?v=${version}`;
    next.onload = () => {
      // Only the links before this one: a change that came meanwhile has its own behind it.
      for (const link of [...head.querySelectorAll<HTMLLinkElement>('link[href^="theme.css"]')]) {
        if (link === next) break;
        link.remove();
      }
    };
    next.onerror = () => next.remove();
    const links = head.querySelectorAll('link[href^="theme.css"]');
    links[links.length - 1]?.after(next);
  }

  /** Takes the offered languages from /school.json or a live settings change; an answer without them changes nothing. */
  applyLanguages(offered: unknown, fallback: unknown): void {
    const locales = LOCALES.filter((l) => Array.isArray(offered) && (offered as unknown[]).includes(l));
    if (locales.length === 0) return;
    this.locales.set(locales);
    this.defaultLocale.set(locales.find((l) => l === fallback) ?? locales[0]!);
  }

  /** Takes the school's names from a live settings change. */
  apply(names: SchoolNames): void {
    this.name.set(names.name);
    this.shortName.set(names.shortName);
    this.privacyUrl.set(https(names.privacyUrl));
  }
}

/** Only an absolute https address becomes a link (the server checks it too). */
function https(value: unknown): string {
  return typeof value === 'string' && value.startsWith('https://') ? value : '';
}
