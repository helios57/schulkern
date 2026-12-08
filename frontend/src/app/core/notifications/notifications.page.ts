import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Notification } from '../../../gen/schulkern/account/v1/account';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { NotificationStore, when } from './notifications.store';

/**
 * Mitteilungen (board Notifications; UJ-11.S17, E13, E14, E18): what others changed or decided
 * about the person's things, newest first, read entries kept. Each entry names what changed (before
 * → after), who did it, the optional message and the time; opening it (its address
 * /notifications/<id>) marks it read and goes on to its subject. The list follows live.
 */
@Component({
  selector: 'sk-notifications-page',
  imports: [RouterLink, Button, Chip, Icon],
  templateUrl: './notifications.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotificationsPage {
  protected readonly i18n = inject(I18n);
  protected readonly store = inject(NotificationStore);
  private readonly session = inject(SessionStore);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);

  protected readonly unreadLabel = computed(() => {
    const n = this.store.unread();
    if (n === 0) return this.i18n.t('shell.notifications.allRead');
    return n === 1
      ? this.i18n.t('shell.notifications.unread.one')
      : this.i18n.t('shell.notifications.unread.many', { count: n });
  });

  protected time(n: Notification): string {
    const w = when(n.createdAt ?? new Date(0), this.session.me()?.today);
    if (w.day === 'today') return this.i18n.t('shell.notifications.today', { time: w.time });
    if (w.day === 'yesterday') return this.i18n.t('shell.notifications.yesterday', { time: w.time });
    return this.i18n.t('shell.notifications.at', { date: w.date, time: w.time });
  }

  protected async readAll(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.store.readAll();
    } catch (error) {
      console.warn('marking the notifications read failed', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
