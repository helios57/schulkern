import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import type { BrowserContext, Page, TestInfo } from '@playwright/test';

// Not from harness.ts: playwright.config.ts imports this file, and the harness defines the test object.
const REPO = join(dirname(fileURLToPath(import.meta.url)), '..', '..');

/**
 * How-to videos of the user journeys (PLAN V1, OPERATIONS-AND-DEPLOYMENT §4.10). ci/videos.sh runs
 * the tagged journey tests once per locale in the Playwright project `video` (playwright.config.ts),
 * which exists only while SCHULKERN_VIDEO_LOCALE is set. The project is no gate: it never runs in
 * ci/gates.sh, and its results judge nothing.
 *
 * Every browser context of a test records a video (contextOptions.recordVideo; newPage() passes it
 * on), and the Recorder below notes when each page opened, which page has the focus (the one that
 * was opened, navigated or shot last) and every shot(step, board), with timestamps. It writes that
 * as recording.json into the test's output folder; ci/videos.mjs cuts the page videos along the
 * focus, joins the tests of a journey into one file and writes the WebVTT subtitles from the shots.
 *
 * Pacing. This file is the one place of e2e/ that waits on purpose, and only in the video project:
 * the browser runs with slowMo (VIDEO_SLOW_MO_MS, playwright.config.ts) and hold() keeps each screen
 * that shot() reached on view for VIDEO_HOLD_MS. eslint.config.mjs allows page.waitForTimeout in this
 * file alone; every spec and every other fixture stays without fixed waits (AGENTS.md §6.1).
 */

/** The locale of a video run; '' in every other run (then the project `video` does not exist). */
export const VIDEO_LOCALE = process.env['SCHULKERN_VIDEO_LOCALE'] ?? '';
/** The name of the project. */
export const VIDEO_PROJECT = 'video';
/** Delay of every browser action in the video project, so a viewer can follow. */
export const VIDEO_SLOW_MO_MS = 300;
/** How long a screen that shot() reached stays on view. */
export const VIDEO_HOLD_MS = 1500;
/** The size of the recorded videos: the desktop viewport of core-only. */
export const VIDEO_SIZE = { width: 1280, height: 800 } as const;
/** Where the raw page videos go (below the project's output folder, which Playwright empties per run). */
export const VIDEO_OUTPUT_DIR = join(REPO, 'e2e', 'video-results', VIDEO_LOCALE || 'none');

/**
 * The assertions of the specs name the German texts. In another locale they would end the test at
 * the first text, and the video with it; there they are soft (fixtures/index.ts): the test goes on,
 * and a failed text costs the "live" time of 2 s in the video. In de-CH they stay hard.
 */
export const SOFT_TEXTS = VIDEO_LOCALE !== '' && VIDEO_LOCALE !== 'de-CH';

interface PageEntry {
  id: number;
  opened: number;
  page: Page;
}

type Event =
  { t: number; kind: 'focus'; page: number } | { t: number; kind: 'shot'; page: number; step: string; board: string };

/** What one test of the video project recorded; ci/videos.mjs reads it. */
export class Recorder {
  readonly on: boolean;
  private readonly started = Date.now();
  private readonly pages: PageEntry[] = [];
  private readonly events: Event[] = [];

  constructor(private readonly testInfo: TestInfo) {
    this.on = testInfo.project.name === VIDEO_PROJECT;
  }

  /** Notes every page the context opens, and every navigation of its main frame. */
  watch(context: BrowserContext): void {
    if (!this.on) return;
    context.on('page', (page) => {
      const entry = { id: this.pages.length, opened: Date.now(), page };
      this.pages.push(entry);
      // A page takes the focus only once it shows something: axe opens blank helper pages per shot.
      page.on('framenavigated', (frame) => {
        if (frame === page.mainFrame() && frame.url() !== 'about:blank') {
          this.events.push({ t: Date.now(), kind: 'focus', page: entry.id });
        }
      });
    });
  }

  /** Called by shot() once the screen is checked: the subtitle names the step and the board. */
  async shot(page: Page, step: string, board: string): Promise<void> {
    if (!this.on) return;
    const entry = this.pages.find((p) => p.page === page);
    if (!entry) return;
    this.events.push({ t: Date.now(), kind: 'shot', page: entry.id, step, board });
    await page.bringToFront();
    // The one fixed wait of e2e/, in the video project only (see above).
    await page.waitForTimeout(VIDEO_HOLD_MS);
  }

  /** After every context of the test is closed, so each page video is complete on disk. */
  async write(): Promise<void> {
    if (!this.on) return;
    const ended = Date.now();
    const pages = [];
    for (const entry of this.pages) {
      const video = entry.page.video();
      pages.push({ id: entry.id, opened: entry.opened, video: video ? relative(REPO, await video.path()) : null });
    }
    const tags = [...this.testInfo.title.matchAll(/@(UJ-\d{2}\.[SE]\d+)/g)].map((m) => m[1]);
    const recording = {
      title: this.testInfo.title.replace(/\s*@\S+/g, '').trim(),
      file: relative(REPO, this.testInfo.file),
      line: this.testInfo.line,
      steps: tags,
      locale: VIDEO_LOCALE,
      status: this.testInfo.status,
      started: this.started,
      ended,
      pages,
      events: this.events,
    };
    mkdirSync(this.testInfo.outputDir, { recursive: true });
    writeFileSync(join(this.testInfo.outputDir, 'recording.json'), JSON.stringify(recording, null, 2) + '\n');
  }
}
