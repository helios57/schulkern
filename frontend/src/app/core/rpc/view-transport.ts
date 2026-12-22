import { inject } from '@angular/core';
import { NG_GO_RPC_CLIENT, NgGoRpcClientApi } from 'nggorpc';
import { SessionStore } from './session.store';

type Transport = ReturnType<NgGoRpcClientApi['createTransport']>;

/**
 * A transport whose requests say in which of her views a person with several roles calls (the field `view` of the request; UJ-11.S5):
 * the coach of her own child acts as the coach in the one and as a guardian in the other. A message without the field leaves it
 * out, and the server never gives a right for it.
 */
export function viewTransport(): Pick<Transport, 'request'> {
  const transport = inject(NG_GO_RPC_CLIENT).createTransport();
  const session = inject(SessionStore, { optional: true });
  const request = ((...[service, method, message, ...rest]: Parameters<Transport['request']>) => {
    const several = (session?.roles().length ?? 0) > 1;
    return transport.request(
      service,
      method,
      several ? { ...(message as object), view: session!.view() } : message,
      ...rest,
    );
  }) as Transport['request'];
  return { request };
}
