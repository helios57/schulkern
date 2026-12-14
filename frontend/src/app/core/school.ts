import { Injectable, signal } from '@angular/core';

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
      };
      if (typeof school.name === 'string') this.name.set(school.name);
      this.shortName.set(typeof school.short_name === 'string' ? school.short_name : this.name());
      this.privacyUrl.set(https(school.privacy_url));
      const providers = Array.isArray(school.providers) ? (school.providers as unknown[]) : [];
      this.providers.set((['MICROSOFT', 'GOOGLE'] as const).filter((p) => providers.includes(p)));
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
