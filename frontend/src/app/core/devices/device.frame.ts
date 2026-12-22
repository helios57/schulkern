import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, inject } from '@angular/core';
import { ActivatedRoute, NavigationEnd, Router, RouterLink, RouterOutlet } from '@angular/router';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { OfflineReady } from '../shell/offline-ready';

/**
 * The frame of a paired tablet (board Kitchen, *Gekoppeltes Tablet*; slice 3A.5, UJ-11.S6): its one view without navigation, its own
 * appearance, and the way to a personal sign-in, which is a new page load (a person's area never shares the page with the tablet's).
 */
@Component({
  selector: 'sk-device-frame',
  imports: [Button, Icon, RouterLink, RouterOutlet],
  template: `
    <div class="sk-app sk-app--bare sk-dv-app">
      <header class="sk-dv-bar">
        <div class="sk-logo"><sk-icon name="logo" /></div>
        <span class="sk-strong sk-dv-name">
          <span data-e2e="device.school">{{ school.shortName() }}</span> ·
          <span data-e2e="device.name">{{ session.me()?.firstName }}</span>
        </span>
        <a skButton variant="ghost" [type]="null" routerLink="/" data-e2e="device.view">{{ i18n.t('devices.view') }}</a>
        <a skButton variant="ghost" [type]="null" routerLink="/appearance" data-e2e="device.appearance">{{
          i18n.t('devices.appearance')
        }}</a>
        <a skButton [type]="null" href="/login" data-e2e="device.login">
          <sk-icon name="unlock" />{{ i18n.t('devices.personal') }}
        </a>
      </header>
      @if (lost()) {
        <div class="sk-banner sk-dv-note" role="status" data-e2e="device.lost">
          <sk-icon name="alert" /><span>{{ i18n.t('shell.connection.lost') }}</span>
        </div>
      }
      @if (notOpened(); as why) {
        <div class="sk-banner sk-dv-note" role="alert" data-e2e="device.notOpened">
          <sk-icon name="alert" /><span>{{
            i18n.t(why === 'offline' ? 'shell.notOpened.offline' : 'shell.notOpened.failed')
          }}</span>
        </div>
      }
      <main class="sk-main" data-e2e="shell.main">
        @if (session.me()) {
          <router-outlet />
        } @else {
          <div class="sk-page">
            <p class="sk-error" role="alert" data-e2e="device.noAnswer">
              <sk-icon name="alert" />{{ i18n.t('devices.noAnswer') }}
            </p>
            <div class="sk-actions">
              <button skButton variant="primary" (click)="again()" data-e2e="device.again">
                {{ i18n.t('devices.again') }}
              </button>
            </div>
          </div>
        }
      </main>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DeviceFrame {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly session = inject(SessionStore);
  private readonly location = inject(DOCUMENT).location;
  protected again(): void {
    this.location.reload();
  }
  protected readonly lost = this.session.lost;
  /** Why the page of the tablet that was asked for did not open. */
  protected readonly notOpened = inject(NavigationNote).note;

  constructor() {
    const ready = inject(OfflineReady);
    const pages = inject(ActivatedRoute).routeConfig?.children ?? [];
    const opened = inject(Router).events.subscribe((event) => {
      if (event instanceof NavigationEnd) void ready.load(pages);
    });
    inject(DestroyRef).onDestroy(() => opened.unsubscribe());
  }
}
