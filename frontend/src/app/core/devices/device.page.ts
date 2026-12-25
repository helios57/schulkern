import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { AuthService } from '../auth/auth.service';
import { SignIn } from '../auth/sign-in';
import { I18n } from '../i18n/i18n';
import { School } from '../school';

/** How often the tablet asks whether its code was confirmed. */
export const ASK_MS = 500;

/**
 * *Gerät koppeln* on the device itself (/device, board DevicePairing; slice 3A.5, UJ-11.S6, E26, E27): it shows a code, and once the
 * school admin has confirmed it, the view opens by itself. The page is open to everyone and shows nothing of the school but its name.
 */
@Component({
  selector: 'sk-device-page',
  imports: [Button, Icon, RouterLink],
  templateUrl: './device.page.html',
  host: { class: 'sk-dv-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DevicePage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly auth = inject(AuthService);
  private readonly signIn = inject(SignIn);
  private readonly location = inject(DOCUMENT).location;
  /** The device was paired before: revoked, or too long without use. */
  protected readonly ended = signal(inject(ActivatedRoute).snapshot.queryParamMap.has('ended'));
  protected readonly code = signal('');
  protected readonly until = signal('');
  protected readonly state = signal<'loading' | 'code' | 'signedIn' | 'expired' | 'failed'>('loading');
  /** Who is signed in in this browser: she signs out before the device can be paired. */
  protected readonly person = signal('');
  /** Asks for the code on the screen every few seconds; a new code or the end of the page stops it. */
  private asking: ReturnType<typeof setTimeout> | undefined;
  private turn = 0;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.stop());
    void this.renew();
  }

  private stop(): void {
    this.turn++;
    clearTimeout(this.asking);
  }

  private ask(): void {
    this.stop();
    const turn = this.turn;
    this.asking = setTimeout(() => {
      void this.signIn.deviceState().then((state) => {
        if (turn !== this.turn) return;
        if (state === 'waiting') this.ask();
        // A new page load: what this tab held of a person before is gone.
        if (state === 'paired') this.location.assign('/');
        if (state === 'none') this.state.set('expired');
        if (state === 'signedIn') void this.renew();
      });
    }, ASK_MS);
  }

  protected async signOut(): Promise<void> {
    try {
      await this.auth.signOut();
    } catch (error) {
      console.warn('not signed out', error);
    }
    // Without the answer she is still signed in, and the page says so again.
    await this.renew();
  }

  protected async renew(): Promise<void> {
    try {
      const answer = await this.signIn.deviceCode();
      if ('paired' in answer) {
        // Paired already (a bookmark, Back): the view, not a new code.
        this.location.assign('/');
        return;
      }
      if ('signedIn' in answer) {
        this.person.set(answer.signedIn);
        this.state.set('signedIn');
        return;
      }
      this.code.set(answer.code);
      this.until.set(answer.expiresAt.slice(11, 16));
      this.state.set('code');
      this.ask();
    } catch (error) {
      console.warn('no device code', error);
      this.state.set('failed');
    }
  }
}
