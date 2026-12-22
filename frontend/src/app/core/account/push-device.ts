import { Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  AccountServiceDefinition,
  GetPushResponse,
  PushSubscription as Wire,
} from '../../../gen/schulkern/account/v1/account';
import { PageOwner } from '../page-owner';
import { knownPush, rememberPush } from './push-known';

/** Why this device cannot get pushes: the browser has none, the app is not on the home screen, or the person said no to the browser. */
export type PushHurdle = 'none' | 'homeScreen' | 'denied';

/** The browser functions the switch uses; a test replaces them where a browser cannot be brought into the state. */
@Injectable({ providedIn: 'root' })
export class PushBrowser {
  /** What stands in the way, or undefined. */
  hurdle(): PushHurdle | undefined {
    if ('serviceWorker' in navigator && 'PushManager' in window && typeof Notification === 'function')
      return Notification.permission === 'denied' ? 'denied' : undefined;
    // iPhone and iPad have it only in an app on the home screen. An iPad calls itself a Mac, and no Mac has a touch screen.
    const apple =
      /iPhone|iPad/.test(navigator.userAgent) ||
      (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
    return apple && !matchMedia('(display-mode: standalone)').matches ? 'homeScreen' : 'none';
  }

  /** Whether the person has said yes to the browser before. */
  allowed(): boolean {
    return this.hurdle() === undefined && Notification.permission === 'granted';
  }

  /** Asks the person and subscribes this device; undefined when she says no or closes the question. */
  async subscribe(publicKey: Uint8Array): Promise<PushSubscription | undefined> {
    // At once in the click: Safari asks only then.
    if ((await Notification.requestPermission()) !== 'granted') return undefined;
    // One for another key (another installation at this address) is of no use here.
    await this.unsubscribe();
    return this.again(publicKey);
  }

  /** Subscribes without a question, where she has said yes before. */
  async again(publicKey: Uint8Array): Promise<PushSubscription> {
    await navigator.serviceWorker.register('/push-worker.js', { updateViaCache: 'none' });
    const worker = await navigator.serviceWorker.ready;
    return worker.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: new Uint8Array(publicKey),
    });
  }

  /** What the browser holds now. */
  async current(): Promise<PushSubscription | undefined> {
    const worker = await navigator.serviceWorker?.getRegistration('/');
    return (await worker?.pushManager?.getSubscription()) ?? undefined;
  }

  async unsubscribe(): Promise<void> {
    await (await this.current())?.unsubscribe();
  }
}

const wire = (sub: PushSubscription): Wire => {
  const bytes = (name: PushEncryptionKeyName) => new Uint8Array(sub.getKey(name)!);
  return { endpoint: sub.endpoint, p256dh: bytes('p256dh'), auth: bytes('auth') };
};

/** *Push auf diesem Gerät* (slice 8A.5; REQ-CUST-COMM-012): whether this device gets pushes, and the way there and back. */
@Injectable()
export class PushDevice {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly browser = inject(PushBrowser);
  private readonly owner = inject(PageOwner);
  private readonly service = AccountServiceDefinition;
  private readonly state = signal<GetPushResponse | undefined>(undefined);
  /** The school has push; without it the switch does not show. */
  readonly offered = signal(false);
  readonly on = signal(false);
  /** The push service took nothing more for this device, so the server switched it off. */
  readonly refused = signal(false);
  readonly hurdle = signal<PushHurdle | undefined>(undefined);

  async load(): Promise<void> {
    this.show(await this.get());
    this.hurdle.set(this.browser.hurdle());
  }

  private async endpoint(): Promise<string> {
    return knownPush().endpoint || ((await this.browser.current())?.endpoint ?? '');
  }

  private async get(): Promise<GetPushResponse> {
    const request = { endpoint: await this.endpoint() };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getPush, request));
  }

  private show(state: GetPushResponse): void {
    this.state.set(state);
    this.offered.set(state.publicKey.length > 0);
    this.on.set(state.on);
    this.refused.set(state.refused);
  }

  /**
   * At the start of the app: the pushes of this device go on under the session of today, also when the browser has changed or lost its
   * subscription. Those of somebody else, and what the server ended meanwhile, end in the browser too. Without pushes nothing is asked.
   */
  async renew(): Promise<void> {
    let now = await this.browser.current();
    const known = knownPush().endpoint || now?.endpoint;
    if (!known) return;
    if (!now && this.browser.allowed()) {
      const { on, publicKey } = await this.get();
      if (on) now = await this.browser.again(publicKey);
    }
    const { push } = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.renewPush, {
        endpoint: known,
        subscription: now && wire(now),
      }),
    );
    if (push!.on) rememberPush(now!.endpoint, this.owner.account);
    // One the push service refused keeps its address, so that the switch can say why it is off.
    else await this.forget(push!.refused ? known : '');
  }

  /** Switches it on; false when the person did not say yes to the browser. */
  async switchOn(): Promise<boolean> {
    const known = knownPush().endpoint;
    const got = await this.browser.subscribe(this.state()!.publicKey);
    this.hurdle.set(this.browser.hurdle());
    if (!got) return false;
    await this.set(wire(got), known);
    rememberPush(got.endpoint, this.owner.account);
    return true;
  }

  async switchOff(): Promise<void> {
    await this.set(undefined, await this.endpoint());
    await this.forget();
  }

  /**
   * She signs out: nothing is pushed to this device any more, also while the request waits for a network. A tab that stayed open while somebody
   * else signed in leaves the pushes of that person alone.
   */
  async signedOut(): Promise<void> {
    const { endpoint, account } = knownPush();
    if (endpoint && account === this.owner.account) await this.forget();
  }

  /** The server sends nothing any more (switched off, signed out): the browser's own subscription is tidied up. */
  async forget(known = ''): Promise<void> {
    rememberPush(known, this.owner.account);
    try {
      await this.browser.unsubscribe();
    } catch (error) {
      console.warn('the browser kept its subscription', error);
    }
  }

  private async set(subscription: Wire | undefined, endpoint: string): Promise<void> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setPush, { subscription, endpoint }),
    );
    this.show(answer.push!);
  }
}
