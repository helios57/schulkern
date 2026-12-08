import { Injectable, signal } from '@angular/core';

/** What /school.json tells about a test build (absent in production): the Testversion chip, the demo. */
export interface TestBuild {
  /** The build ID, e.g. "3f2a91c". */
  build: string;
  /** A demo instance (SCHULKERN_DEMO=1): visitors pick a profile on /demo instead of signing in. */
  demo: boolean;
  /** The tutorial videos the demo start page links (SCHULKERN_DEMO_VIDEOS_URL); empty without. */
  videosUrl: string;
}

/** What the server tells everyone about the school (GET /school.json): its name on every page. */
@Injectable({ providedIn: 'root' })
export class School {
  /** The school's name; empty until load() has answered. */
  readonly name = signal('');
  /** The test build, or null in production (and until load() has answered). */
  readonly testing = signal<TestBuild | null>(null);

  /** Loads the name before the first render. A server that does not answer leaves it empty. */
  async load(): Promise<void> {
    try {
      const response = await fetch('/school.json', { cache: 'no-cache' });
      if (!response.ok) return;
      const school = (await response.json()) as {
        name?: unknown;
        testing?: { build?: unknown; demo?: unknown; videos_url?: unknown };
      };
      if (typeof school.name === 'string') this.name.set(school.name);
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
}
