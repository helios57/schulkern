import { appendFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import type { CDPSession, Page, TestInfo } from '@playwright/test';

/**
 * Profiling of a journey run (AGENTS.md §10 "Profile every slice"). It is on when ci/profile.sh sets
 * SCHULKERN_PROFILE_DIR; a normal run records nothing. Output in that folder:
 *
 *   pprof/<pid>.{cpu,heap,allocs}.pprof   written by each schulkern-e2e process
 *   rss.tsv                               idle resident memory of each server process
 *   screens.tsv                           per shot(step, board): transferred bytes, requests, timings
 *   traces/<test>.json                    Chromium performance trace (open in chrome://tracing or Perfetto)
 */
export const PROFILE_DIR = process.env['SCHULKERN_PROFILE_DIR'] ?? '';

const append = (file: string, header: string, row: (string | number)[]) => {
  mkdirSync(PROFILE_DIR, { recursive: true });
  const path = join(PROFILE_DIR, file);
  try {
    appendFileSync(path, header + '\n', { flag: 'ax' });
  } catch {
    // the header is already there
  }
  appendFileSync(path, row.join('\t') + '\n');
};

export function recordIdleRss(database: string, bytes: number): void {
  if (PROFILE_DIR) append('rss.tsv', 'database\tidle_rss_bytes', [database, bytes]);
}

interface Counter {
  cdp: CDPSession;
  requests: number;
  transferred: number;
}
const counters = new WeakMap<Page, Counter>();

/** Starts counting transferred bytes and tracing for a page; returns the function that ends both. */
export async function profilePage(page: Page, testInfo: TestInfo): Promise<() => Promise<void>> {
  if (!PROFILE_DIR) return async () => {};
  const browser = page.context().browser();
  if (!browser || browser.browserType().name() !== 'chromium') return async () => {};

  const cdp = await page.context().newCDPSession(page);
  const counter: Counter = { cdp, requests: 0, transferred: 0 };
  counters.set(page, counter);
  await cdp.send('Network.enable');
  await cdp.send('Performance.enable');
  // encodedDataLength is what travelled over the wire: headers and the compressed body.
  cdp.on('Network.loadingFinished', (event) => {
    counter.requests++;
    counter.transferred += event.encodedDataLength;
  });

  const traces = join(PROFILE_DIR, 'traces');
  mkdirSync(traces, { recursive: true });
  const name = testInfo.titlePath
    .slice(1)
    .join(' ')
    .replace(/[^\w.-]+/g, '_')
    .slice(0, 120);
  await browser.startTracing(page, { path: join(traces, `${name}.json`) });
  return async () => {
    await browser.stopTracing();
  };
}

/** One row per screen a step reaches (called by shot()). */
export async function recordScreen(page: Page, step: string, board: string): Promise<void> {
  const counter = counters.get(page);
  if (!counter) return;
  const timing = await page.evaluate(() => {
    const [nav] = performance.getEntriesByType('navigation') as PerformanceNavigationTiming[];
    const paint = performance.getEntriesByName('first-contentful-paint')[0];
    return {
      domContentLoaded: Math.round(nav?.domContentLoadedEventEnd ?? 0),
      load: Math.round(nav?.loadEventEnd ?? 0),
      firstContentfulPaint: Math.round(paint?.startTime ?? 0),
    };
  });
  const { metrics } = await counter.cdp.send('Performance.getMetrics');
  const metric = (name: string) => metrics.find((m) => m.name === name)?.value ?? 0;
  append(
    'screens.tsv',
    'step\tboard\ttransferred_bytes\trequests\tdom_content_loaded_ms\tload_ms\tfirst_contentful_paint_ms\tscript_ms\tlayout_ms\tjs_heap_bytes',
    [
      step,
      board,
      Math.round(counter.transferred),
      counter.requests,
      timing.domContentLoaded,
      timing.load,
      timing.firstContentfulPaint,
      Math.round(metric('ScriptDuration') * 1000),
      Math.round(metric('LayoutDuration') * 1000),
      Math.round(metric('JSHeapUsedSize')),
    ],
  );
}
