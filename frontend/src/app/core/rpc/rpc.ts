import {
  DestroyRef,
  EnvironmentInjector,
  EnvironmentProviders,
  inject,
  makeEnvironmentProviders,
  provideEnvironmentInitializer,
} from '@angular/core';
import { AuthenticationError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { MultiTabRpcClient } from 'nggorpc/multi-tab';
import { AuthService } from '../auth/auth.service';
import { PageOwner } from '../page-owner';
import { LostReads, MAX_STREAMS, callQueue } from './call-queue';
import { sendView } from './view';

/** The constant subprotocol the server echoes (REALTIME-AND-TRANSPORT §1). */
export const SUBPROTOCOL = 'nggorpc.v1';
/** The subprotocol that carries the single-use ticket: nggorpc.ticket.<ticket>. */
export const TICKET_PREFIX = 'nggorpc.ticket.';
/** The tabs of one account share one socket over this channel and the account's ID (REALTIME-AND-TRANSPORT §4). */
export const RPC_CHANNEL = 'schulkern-rpc';

/**
 * The subprotocols of one connection attempt: a fresh 30-second ticket from POST /auth/ws-ticket
 * (REQ-TECH-SEC-003). When the session cookie has run out, the refresh cookie renews it once. No
 * session (401) or no right to a socket (403) ends in auth_failed instead of a retry; any other
 * failure is retried with the client's backoff. The ticket is never logged (nggorpc keeps the
 * offered values to itself). A page holds either a person's data or a tablet's view: when the browser's session has become the other one
 * (a person's short session on a shared tablet ended, slice 3A.5), the ticket is not used and the page is signed out. A ticket says whose it
 * is: when the cookies belong to another person by now, the page is loaded anew for her and this never answers (PageOwner).
 */
export async function ticketSubprotocols(
  owner: Pick<PageOwner, 'fetch' | 'mine'>,
  tablet = false,
): Promise<readonly string[]> {
  const post = (path: string) => owner.fetch(path, { method: 'POST' });
  let response = await post('/auth/ws-ticket');
  if (response.status === 401) {
    const refresh = await post('/auth/refresh');
    if (refresh.ok) response = await post('/auth/ws-ticket');
    // The server is there but cannot answer now: that says nothing about the session.
    else if (refresh.status !== 401 && refresh.status !== 403)
      throw new Error(`the refresh answered ${refresh.status}`);
  }
  if (response.status === 401) throw new AuthenticationError('no session');
  if (response.status === 403) throw new AuthenticationError('forbidden', GrpcStatus.PERMISSION_DENIED);
  if (!response.ok) throw new Error(`the ticket endpoint answered ${response.status}`);
  const { ticket, device, user } = (await response.json()) as { ticket: string; device?: string; user?: string };
  if (Boolean(device) !== tablet) throw new AuthenticationError('another session');
  await owner.mine(user);
  return [SUBPROTOCOL, TICKET_PREFIX + ticket];
}

/** The socket of the page's own origin: ws:// next to http://, wss:// next to https://. */
export function socketUrl(location: Pick<Location, 'protocol' | 'host'>): string {
  return `${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/rpc`;
}

/**
 * One NgGoRPC client per browser (REQ-TECH-RPC-004): the leader tab holds the socket, the others
 * proxy through a BroadcastChannel. A close with 1008 (a revoked session) ends in auth_failed in
 * every tab, without reconnecting. Tabs of different people never share a socket: each account has its own channel. Its requests say the view of a person with several roles (sendView). tablet is true for the view of a
 * paired device.
 */
export function provideRpc(tablet = false): EnvironmentProviders {
  const lostReads = new LostReads();
  return makeEnvironmentProviders([
    { provide: LostReads, useValue: lostReads },
    {
      provide: MultiTabRpcClient,
      useFactory: () => {
        const owner = inject(PageOwner);
        // The guard of the area has asked who is signed in (sessionIn); a tablet's view has no person.
        const account = tablet ? '' : (inject(AuthService).person()?.id ?? '');
        owner.claim(account);
        const client = new MultiTabRpcClient(
          {
            pingInterval: 20000,
            subprotocols: () => ticketSubprotocols(owner, tablet),
            interceptors: [callQueue(MAX_STREAMS - 1, lostReads)],
          },
          { channelName: `${RPC_CHANNEL}-${tablet ? 'tablet' : account}` },
        );
        inject(DestroyRef).onDestroy(() => client.destroy());
        return client;
      },
    },
    { provide: NG_GO_RPC_CLIENT, useExisting: MultiTabRpcClient },
    provideEnvironmentInitializer(() => sendView(inject(NG_GO_RPC_CLIENT), inject(EnvironmentInjector))),
  ]);
}
