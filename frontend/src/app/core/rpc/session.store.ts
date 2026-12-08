import { DOCUMENT, DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { injectConnection } from 'nggorpc/signals';
import { firstValueFrom } from 'rxjs';
import { Role, SessionServiceDefinition, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { School } from '../school';
import { socketUrl } from './rpc';

/**
 * Who is signed in, as the server says over the socket (SessionService.WhoAmI): name, roles,
 * features, today on the server's clock, appearance. The shell builds its menus from it. Provided
 * with the signed-in shell's routes, next to the RPC client.
 */
@Injectable()
export class SessionStore {
  private readonly client = inject(NG_GO_RPC_CLIENT);
  private readonly transport = this.client.createTransport();
  private readonly router = inject(Router);
  private readonly location = inject(DOCUMENT).location;
  private readonly school = inject(School);

  /** The connection state of the shared socket (connecting, connected, reconnecting, auth_failed …). */
  readonly connection = injectConnection(this.client);
  /** The answer of WhoAmI; null until it arrived. */
  readonly me = signal<WhoAmIResponse | null>(null);
  /** The role whose view is shown, for a person with several (the role switcher). */
  private readonly chosen = signal<Role | null>(null);

  readonly roles = computed(() => this.me()?.roles ?? []);
  /** The features enabled on the server (SCHULKERN_FEATURES); their routes load lazily (features.ts). */
  readonly features = computed(() => this.me()?.features ?? []);
  readonly view = computed(() => {
    const chosen = this.chosen();
    return chosen !== null && this.roles().includes(chosen) ? chosen : (this.roles()[0] ?? Role.ROLE_UNSPECIFIED);
  });
  readonly name = computed(() => {
    const me = this.me();
    return me ? `${me.firstName} ${me.lastName}` : '';
  });

  constructor() {
    // A revoked session (1008) or a refused ticket: every tab leaves for the login page (the demo
    // start page on a demo instance).
    const failures = this.client.authFailure$.subscribe(() => {
      this.me.set(null);
      void this.router.navigateByUrl(this.school.testing()?.demo ? '/demo' : '/login');
    });
    inject(DestroyRef).onDestroy(() => failures.unsubscribe());
  }

  /** Switches to the view of another of the person's roles. */
  choose(role: Role): void {
    this.chosen.set(role);
  }

  /**
   * Opens the socket (also the way out of auth_failed after a new sign-in) and asks WhoAmI.
   * Resolves false when the server does not answer with a session.
   */
  async start(): Promise<boolean> {
    const state = this.client.connectionState();
    if (
      state !== ConnectionState.Connected &&
      state !== ConnectionState.Connecting &&
      state !== ConnectionState.Reconnecting
    ) {
      this.client.connect(socketUrl(this.location));
    }
    try {
      const me = await firstValueFrom(
        this.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      );
      this.me.set(me);
      return true;
    } catch (error) {
      console.warn('WhoAmI did not answer', error);
      this.me.set(null);
      return false;
    }
  }
}
