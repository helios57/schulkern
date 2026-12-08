import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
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
          {{ i18n.t('shell.notifications.notFound.title') }}
        </h1>
        <div>{{ i18n.t('shell.notifications.notFound.text') }}</div>
        <a routerLink="/notifications" data-e2e="notifications.notFound.back">{{
          i18n.t('shell.notifications.back')
        }}</a>
      </div>
    } @else {
      <p class="sk-sm sk-muted" role="status" data-e2e="notifications.opening">
        {{ i18n.t('shell.notifications.opening') }}
      </p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotificationOpenPage {
  protected readonly i18n = inject(I18n);
  private readonly store = inject(NotificationStore);
  private readonly router = inject(Router);
  protected readonly missing = signal(false);

  constructor() {
    const params = inject(ActivatedRoute).paramMap.subscribe((p) => void this.open(p.get('id') ?? ''));
    inject(DestroyRef).onDestroy(() => params.unsubscribe());
  }

  private async open(id: string): Promise<void> {
    this.missing.set(false);
    try {
      const entry = await this.store.open(id);
      await this.router.navigateByUrl(entry.link || '/', { replaceUrl: true });
    } catch (error) {
      console.warn('the notification did not open', error);
      this.missing.set(true);
    }
  }
}
