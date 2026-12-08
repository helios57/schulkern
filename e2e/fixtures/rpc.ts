import type { APIRequestContext } from '@playwright/test';
import { ConnectionState, NgGoRpcClient, type WebSocketRpcTransport } from 'nggorpc';

/**
 * The raw RPC client of the denial steps (AGENTS.md §6.8): the NgGoRPC client of the app, run in
 * the Node test process without Angular, with a ticket fetched through a browser context's cookies
 * (context.request shares them). Calls go through the generated service definitions of
 * frontend/src/gen, so a test calls an RPC the way the app does and sees the server's status.
 *
 *   const rpc = await rawRpc(page.request, server.url);
 *   const me = await firstValueFrom(rpc.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}));
 *   rpc.close();
 */
export interface RawRpc {
  readonly client: NgGoRpcClient;
  readonly transport: WebSocketRpcTransport;
  /** Disconnects; the server's leak check expects every socket closed at the end of the test. */
  close(): void;
}

/** POST /auth/ws-ticket with the context's cookies: the subprotocols of one connection attempt. */
export async function ticketFor(request: APIRequestContext): Promise<string> {
  const response = await request.post('/auth/ws-ticket');
  if (!response.ok()) throw new Error(`POST /auth/ws-ticket: ${response.status()}`);
  return ((await response.json()) as { ticket: string }).ticket;
}

/** Opens a socket to the app at `url` (http://127.0.0.1:…) as the person the cookies belong to. */
export async function rawRpc(request: APIRequestContext, url: string): Promise<RawRpc> {
  const client = new NgGoRpcClient({
    // No reconnect storm in a test: a refused ticket is an answer, not a reason to retry.
    maxReconnectDelay: 1000,
    subprotocols: async () => ['nggorpc.v1', `nggorpc.ticket.${await ticketFor(request)}`],
  });
  client.connect(url.replace(/^http/, 'ws') + '/rpc');
  return {
    client,
    transport: client.createTransport(),
    close: () => {
      if (client.connectionState() !== ConnectionState.Disconnected) client.disconnect();
    },
  };
}
