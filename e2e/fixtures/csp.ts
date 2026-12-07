import type { BrowserContext, Page } from '@playwright/test';

/** One Content-Security-Policy violation or uncaught error a page reported. */
export interface PageProblem {
  kind: 'csp' | 'error';
  message: string;
}

/**
 * What the pages of a test reported: of every page in every browser context the fixtures hand out
 * (`page`, `context`, `newPage`). The check at the end of every test fails on any report. There is
 * no allowlist: the policy is strict and stays strict (AGENTS.md §5).
 */
export class Watch {
  private readonly reports: PageProblem[] = [];
  private readonly onPurpose: RegExp[] = [];
  private readonly provokedReports: PageProblem[] = [];

  /** Called by the watcher. */
  report(problem: PageProblem): void {
    if (this.onPurpose.some((pattern) => pattern.test(problem.message))) this.provokedReports.push(problem);
    else this.reports.push(problem);
  }

  /** The reports so far that fail the test. */
  seen(): readonly PageProblem[] {
    return [...this.reports];
  }

  /** The check that runs at the end of every test: throws when a page reported something. */
  check(): void {
    if (this.reports.length === 0) return;
    const list = this.reports.map((problem) => `  ${problem.kind}: ${problem.message}`).join('\n');
    throw new Error(`a page reported CSP violations or uncaught errors:\n${list}`);
  }

  /**
   * Only for a test of the policy or of the watcher itself, which provokes a report on purpose:
   * the reports whose message matches no longer fail the test, the ones already seen and the ones
   * that still arrive (a violation is reported by an event and by a console message, at different
   * moments). The test asserts provoked() afterwards.
   */
  provoke(pattern: RegExp): void {
    this.onPurpose.push(pattern);
    for (const problem of this.reports.splice(0)) this.report(problem);
  }

  /** The reports that matched a provoke() pattern. */
  provoked(): readonly PageProblem[] {
    return [...this.provokedReports];
  }
}

/**
 * Watches every page of a browser context, also the ones opened later, for CSP violations and
 * uncaught errors. Ported from lernja-e2e/lib/fixtures/csp-watcher.ts (console and pageerror
 * sinks, there per page); added: the browser's own `securitypolicyviolation` event, which also
 * fires for violations that print nothing; and the errors Angular catches: the app installs
 * Angular's global error listeners (app.config.ts), which take an uncaught error or rejection away
 * from the browser (no `pageerror`) and print it as console.error('ERROR', error).
 *
 * Other console errors are not failures: the browser prints one for every refused request and
 * socket, which a denial step provokes on purpose and asserts in the page.
 */
export async function watchContext(context: BrowserContext, watch: Watch): Promise<void> {
  const isCsp = (text: string) => /content[ -]security[ -]policy/i.test(text);

  context.on('console', (message) => {
    if (message.type() !== 'error') return;
    const text = message.text();
    if (isCsp(text)) watch.report({ kind: 'csp', message: text });
    else if (/^ERROR\b/.test(text)) watch.report({ kind: 'error', message: text });
  });
  const watchPage = (page: Page) =>
    page.on('pageerror', (error) => {
      watch.report({ kind: isCsp(error.message) ? 'csp' : 'error', message: error.message });
    });
  context.pages().forEach(watchPage);
  context.on('page', watchPage);

  await context.exposeBinding('__skCspViolation', (_source, message: string) => {
    watch.report({ kind: 'csp', message });
  });
  await context.addInitScript(() => {
    document.addEventListener('securitypolicyviolation', (event) => {
      const report = `${event.effectiveDirective} blocked ${event.blockedURI || 'inline'} on ${event.documentURI}`;
      (window as unknown as { __skCspViolation(message: string): void }).__skCspViolation(report);
    });
  });
}
