import type { Page } from '@playwright/test';

/** Clicks an entry of the navigation (`shell.nav.<id>`); on the phone it opens *Mehr* first when the entry stands behind it. */
export async function openEntry(page: Page, id: string): Promise<void> {
  const entry = page.getByTestId(`shell.nav.${id}`);
  await entry.waitFor({ state: 'attached' });
  if (!(await entry.isVisible())) await page.getByTestId('shell.more').click();
  await entry.click();
}

/**
 * Waits until parts of the app have arrived that nobody has asked for yet (core/shell/offline-ready.ts): for each text the file that holds it. Call it
 * before the page loads.
 */
export async function loadedAhead(page: Page, ...texts: string[]): Promise<void> {
  await Promise.all(
    texts.map((text) =>
      page.waitForResponse(
        async (r) => r.ok() && /\.(js|css)$/.test(new URL(r.url()).pathname) && (await r.text()).includes(text),
      ),
    ),
  );
}
