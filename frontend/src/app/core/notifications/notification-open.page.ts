import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { SessionStore } from '../rpc/session.store';
import { NotificationStore } from './notifications.store';

/**
 * The address of one entry (/notifications/<id>): opening it marks it read and goes on to its
 * subject. An entry of another person, one that does not exist or one about a subject the person may
 * no longer see (a removed guardian link, UJ-11.E14) answers as not found.
 */
@Component({
  selector: 'sk-notification-open-page',
  imports: [RouterLink, Icon],
  template: `
    @if (missing()) {
      <div class="sk-empty sk-card sk-measure" data-e2e="notifications.notFound">
        <sk-icon name="bell" />
        <h1 class="sk-h3 sk-m0" data-e2e="notifications.notFound.title">
          {{ i18n.t('notifications.notFound.title') }}
        </h1>
        <div>{{ i18n.t('notifications.notFound.text') }}</div>
        <a routerLink="/notifications" data-e2e="notifications.notFound.back">{{ i18n.t('notifications.back') }}</a>
      </div>
    } @else if (closed()) {
      <a routerLink="/notifications" data-e2e="notifications.closed.back">{{ i18n.t('notifications.back') }}</a>
    } @else {
      <p class="sk-sm sk-muted" role="status" data-e2e="notifications.opening">
        {{ i18n.t('notifications.opening') }}
      </p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotificationOpenPage {
  protected readonly i18n = inject(I18n);
  private readonly store = inject(NotificationStore);
  private readonly navigation = inject(NavigationNote);
  private readonly session = inject(SessionStore);
  protected readonly missing = signal(false);
  /** Its page did not open; the frame says why. */
  protected readonly closed = signal(false);

  constructor() {
    const params = inject(ActivatedRoute).paramMap.subscribe((p) => void this.open(p.get('id') ?? ''));
    inject(DestroyRef).onDestroy(() => params.unsubscribe());
  }

  private async open(id: string): Promise<void> {
    this.missing.set(false);
    this.closed.set(false);
    try {
      const entry = await this.store.open(id);
      // The entry belongs to one of her views: the page it leads to opens there (UJ-11.E50).
      if (this.session.roles().includes(entry.view)) this.session.choose(entry.view);
      this.closed.set(!(await this.navigation.goTo(entry.link || '/', { replaceUrl: true })));
    } catch (error) {
      console.warn('the notification did not open', error);
      this.missing.set(true);
    }
  }
}
