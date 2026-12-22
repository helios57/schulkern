import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition, ListSessionsResponse } from '../../../gen/schulkern/account/v1/account';
import { StepUp } from '../auth/step-up';

/** The own devices and sessions (AccountService, slice 1C.3; UJ-11.S1, S9, S12). */
@Injectable()
export class AccountApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = AccountServiceDefinition;
  private readonly stepUp = inject(StepUp);

  sessions(): Promise<ListSessionsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listSessions, {}));
  }

  /** Abmelden: one of the own sessions ends; its socket closes with 1008. */
  async endSession(sessionId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.endSession, {
        idempotencyKey: crypto.randomUUID(),
        sessionId,
      }),
    );
  }

  /** Entfernen of a passkey (slice 5C.1, UJ-11.S18): a sensitive action, with the step-up when it is owed. */
  async removePasskey(passkeyId: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), passkeyId };
    await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.removePasskey, request)),
      'shell.stepUp.action.passkeyRemove',
    );
  }

  /**
   * Überall abmelden: every own session ends, this one too. With a second factor it is a sensitive
   * action: the step-up prompt opens first and the same request is sent again (UJ-11.S12).
   */
  async endAllSessions(): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID() };
    await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.endAllSessions, request)),
      'shell.stepUp.action.signOutAll',
    );
  }
}
