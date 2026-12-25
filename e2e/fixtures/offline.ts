import type { Page, WebSocketRoute } from '@playwright/test';

/**
 * A device that loses the network and finds it again. The browser's own offline mode leaves a socket that is open alone, so it is cut here, as a
 * dead network does; without a network the page gets no ticket for another one. Call it before the page loads.
 */
export async function losesNetwork(page: Page): Promise<{
  lose(): Promise<void>;
  /** Only the server is gone for a moment: the socket breaks, the page asks for another at once, and the device never says a word. */
  breakSocket(): Promise<void>;
  /** The network goes right after a message with the text has come: whatever the server answers from then on is lost. */
  loseAfter(text: string): Promise<void>;
  find(): Promise<void>;
}> {
  let open: { page: WebSocketRoute; server: WebSocketRoute }[] = [];
  let last: { text: string; came: () => void } | undefined;
  let silent = false;
  await page.routeWebSocket(/\/rpc$/, (ws) => {
    const server = ws.connectToServer();
    open.push({ page: ws, server });
    server.onMessage((message) => {
      if (silent) return;
      ws.send(message);
      if (last && message.toString('latin1').includes(last.text)) {
        silent = true;
        last.came();
      }
    });
  });
  const breakSocket = async () => {
    const cut = open;
    open = [];
    await Promise.all(cut.flatMap((s) => [s.server.close({ code: 1001 }), s.page.close({ code: 1001 })]));
    [last, silent] = [undefined, false];
  };
  const lose = async () => {
    await page.context().setOffline(true);
    await breakSocket();
  };
  return {
    lose,
    breakSocket,
    loseAfter: (text) => new Promise<void>((came) => (last = { text, came })).then(lose),
    find: () => page.context().setOffline(false),
  };
}
