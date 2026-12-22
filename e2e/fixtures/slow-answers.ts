import type { Page, WebSocketRoute } from '@playwright/test';

/**
 * A page whose connection is slow for a while: between hold() and release() everything the server sends waits, in order, while
 * what the page sends still arrives. So a click meets a change the page has not heard of yet. Call it before the page loads.
 */
export function slowAnswers(page: Page): Promise<{ hold(): void; release(): void }> {
  return slow(page, 'answers');
}

/**
 * The other way round: between hold() and release() everything the page sends waits, while it still hears what others change. So a save
 * reaches the server after another person's, however fast the test runs. Call it before the page loads.
 */
export function slowRequests(page: Page): Promise<{ hold(): void; release(): void }> {
  return slow(page, 'requests');
}

async function slow(page: Page, what: 'answers' | 'requests'): Promise<{ hold(): void; release(): void }> {
  let held = false;
  let waiting: (() => void)[] = [];
  await page.routeWebSocket(/\/rpc$/, (ws) => {
    const server = ws.connectToServer();
    const pass = (send: () => void, side: typeof what) => {
      if (held && side === what) waiting.push(send);
      else send();
    };
    server.onMessage((message) => pass(() => ws.send(message), 'answers'));
    ws.onMessage((message) => pass(() => server.send(message), 'requests'));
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

/**
 * A page that loses its connection: between drop() and restore() its socket is closed and no new one opens, so what it sends fails there
 * and then. Call it before the page loads.
 */
export async function lostConnection(page: Page): Promise<{ drop(): Promise<void>; restore(): void }> {
  let down = false;
  const open = new Set<WebSocketRoute>();
  await page.routeWebSocket(/\/rpc$/, (ws) => {
    if (down) return void ws.close({ code: 1001, reason: 'no connection' });
    const server = ws.connectToServer();
    open.add(ws);
    ws.onClose((code, reason) => {
      open.delete(ws);
      void server.close(code === undefined ? {} : { code, reason });
    });
  });
  return {
    drop: async () => {
      down = true;
      await Promise.all([...open].map((ws) => ws.close({ code: 1001, reason: 'no connection' })));
      open.clear();
    },
    restore: () => {
      down = false;
    },
  };
}
