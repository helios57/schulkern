import type { Page } from '@playwright/test';

/** One Content-Security-Policy violation or uncaught error a page reported. */
export interface PageProblem {
  kind: 'csp' | 'error';
  message: string;
}

/**
 * Watches a page for CSP violations and uncaught errors. Ported from
 * lernja-e2e/lib/fixtures/csp-watcher.ts (console and pageerror sinks); added: the browser's own
 * `securitypolicyviolation` event, which also fires for violations that print nothing. There is no
 * allowlist: the policy is strict and stays strict (AGENTS.md §5).
 */
export async function watchPage(page: Page, problems: PageProblem[]): Promise<void> {
  const isCsp = (text: string) => /content[ -]security[ -]policy/i.test(text);

  page.on('console', (message) => {
    if (message.type() === 'error' && isCsp(message.text())) problems.push({ kind: 'csp', message: message.text() });
  });
  page.on('pageerror', (error) => {
    problems.push({ kind: isCsp(error.message) ? 'csp' : 'error', message: error.message });
  });

  await page.exposeBinding('__skCspViolation', (_source, message: string) => {
    problems.push({ kind: 'csp', message });
  });
  await page.addInitScript(() => {
    document.addEventListener('securitypolicyviolation', (event) => {
      const report = `${event.effectiveDirective} blocked ${event.blockedURI || 'inline'} on ${event.documentURI}`;
      (window as unknown as { __skCspViolation(message: string): void }).__skCspViolation(report);
    });
  });
}
