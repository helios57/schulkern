import { EnvironmentInjector, isDevMode } from '@angular/core';
import { GrpcError, GrpcStatus, NgGoRpcClientApi } from 'nggorpc';
import { Observable, catchError, throwError } from 'rxjs';
import { SessionStore } from './session.store';

/** Transport.request without its type parameters. */
type Send = (
  service: { fullName: string },
  method: { name: string; requestType: { create(base: object): object } },
  message: { view?: number },
  ...rest: unknown[]
) => Observable<unknown>;

/** The server refused a view the person does not hold (any more; session.ErrView). */
const notHeld = (error: unknown): boolean =>
  error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED && error.message === 'view';

/**
 * Makes every transport of the client say in which of her views a person with several roles calls (the field `view` of the request;
 * UJ-11.S5): the coach of her own child acts as the coach in the one and as a guardian in the other. No API has to think of it: a
 * request that has the field gets it, and a Go test (backend/internal/app/views_test.go) sees to it that every call one person could
 * make in two capacities has it. In development a field the message does not have is an error; the encoder would drop it silently.
 * When the server refuses the view, the page asks again who she is.
 */
export function sendView(client: NgGoRpcClientApi, injector: EnvironmentInjector): void {
  const create = client.createTransport.bind(client);
  client.createTransport = () => {
    const transport = create();
    const request = transport.request.bind(transport) as unknown as Send;
    const send: Send = (service, method, message, ...rest) => {
      const fields = method.requestType.create({});
      if (isDevMode())
        for (const name of Object.keys(message))
          if (!(name in fields))
            throw new Error(`${service.fullName}/${method.name}: the request has no field ${name}`);
      const session = 'view' in fields ? injector.get(SessionStore, null) : null;
      const several = (session?.roles().length ?? 0) > 1;
      const said = several && !message.view ? { ...message, view: session!.view() } : message;
      return request(service, method, said, ...rest).pipe(
        catchError((error: unknown) => {
          if (notHeld(error)) void session?.refresh();
          return throwError(() => error);
        }),
      );
    };
    transport.request = send as unknown as typeof transport.request;
    return transport;
  };
}
