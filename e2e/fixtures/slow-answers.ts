import type { Page } from '@playwright/test';

/**
 * A page whose connection is slow for a while: between hold() and release() everything the server sends waits, in order, while
 * what the page sends still arrives. So a click meets a change the page has not heard of yet. Call it before the page loads.
 */
export async function slowAnswers(page: Page): Promise<{ hold(): void; release(): void }> {
  let held = false;
  let waiting: (() => void)[] = [];
  await page.routeWebSocket(/\/rpc$/, (ws) => {
    const server = ws.connectToServer();
    server.onMessage((message) => {
      if (held) waiting.push(() => ws.send(message));
      else ws.send(message);
    });
  });
  return {
    hold: () => {
      held = true;
    },
    release: () => {
      held = false;
      const now = waiting;
      waiting = [];
      now.forEach((send) => send());
    },
  };
}
