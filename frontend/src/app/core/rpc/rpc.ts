import {
  EnvironmentInjector,
  EnvironmentProviders,
  inject,
  makeEnvironmentProviders,
  provideEnvironmentInitializer,
} from '@angular/core';
import { AuthenticationError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { provideNgGoRpcMultiTab } from 'nggorpc/multi-tab';
import { callQueue } from './call-queue';
import { sendView } from './view';

/** The constant subprotocol the server echoes (REALTIME-AND-TRANSPORT §1). */
export const SUBPROTOCOL = 'nggorpc.v1';
/** The subprotocol that carries the single-use ticket: nggorpc.ticket.<ticket>. */
export const TICKET_PREFIX = 'nggorpc.ticket.';
/** Tabs of this origin share one socket over this channel (REALTIME-AND-TRANSPORT §4). */
export const RPC_CHANNEL = 'schulkern-rpc';

const post = (path: string) => fetch(path, { method: 'POST', credentials: 'same-origin', cache: 'no-store' });

/**
 * The subprotocols of one connection attempt: a fresh 30-second ticket from POST /auth/ws-ticket
 * (REQ-TECH-SEC-003). When the session cookie has run out, the refresh cookie renews it once. No
 * session (401) or no right to a socket (403) ends in auth_failed instead of a retry; any other
 * failure is retried with the client's backoff. The ticket is never logged (nggorpc keeps the
 * offered values to itself). A page holds either a person's data or a tablet's view: when the browser's session has become the other one
 * (a person's short session on a shared tablet ended, slice 3A.5), the ticket is not used and the page is signed out.
 */
export async function ticketSubprotocols(tablet = false): Promise<readonly string[]> {
  let response = await post('/auth/ws-ticket');
  if (response.status === 401 && (await post('/auth/refresh')).ok) response = await post('/auth/ws-ticket');
  if (response.status === 401) throw new AuthenticationError('no session');
  if (response.status === 403) throw new AuthenticationError('forbidden', GrpcStatus.PERMISSION_DENIED);
  if (!response.ok) throw new Error(`the ticket endpoint answered ${response.status}`);
  const { ticket, device } = (await response.json()) as { ticket: string; device?: string };
  if (Boolean(device) !== tablet) throw new AuthenticationError('another session');
  return [SUBPROTOCOL, TICKET_PREFIX + ticket];
}

/** The socket of the page's own origin: ws:// next to http://, wss:// next to https://. */
export function socketUrl(location: Pick<Location, 'protocol' | 'host'>): string {
  return `${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/rpc`;
}

/**
 * One NgGoRPC client per browser (REQ-TECH-RPC-004): the leader tab holds the socket, the others
 * proxy through a BroadcastChannel. A close with 1008 (a revoked session) ends in auth_failed in
 * every tab, without reconnecting. Its requests say the view of a person with several roles (sendView). tablet is true for the view of a
 * paired device.
 */
export function provideRpc(tablet = false): EnvironmentProviders {
  return makeEnvironmentProviders([
    provideNgGoRpcMultiTab(
      { pingInterval: 20000, subprotocols: () => ticketSubprotocols(tablet), interceptors: [callQueue()] },
      // A person's tabs and the tablet's view never share a socket: each has the identity its ticket was for.
      { channelName: tablet ? RPC_CHANNEL + '-tablet' : RPC_CHANNEL },
    ),
    provideEnvironmentInitializer(() => sendView(inject(NG_GO_RPC_CLIENT), inject(EnvironmentInjector))),
  ]);
}
