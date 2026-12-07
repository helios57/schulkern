/**
 * "Live" means: a second browser context shows a change within 2 s without a reload
 * (AGENTS.md §6.3). This is the one place where a wait is set: playwright.config.ts takes it as
 * the timeout of every assertion, and no test passes a `timeout` or `intervals` of its own
 * (eslint.config.mjs). An assertion that needs longer points at something slow, not at a number
 * to raise.
 */
export const LIVE_MS = 2_000;
