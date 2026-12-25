import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { Notification } from '../../../gen/schulkern/account/v1/account';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { onConnection } from '../lazy-card';
import { NavigationNote } from '../navigation-note';
import { SessionStore } from '../rpc/session.store';
import { WayBack } from '../way-back';
import { NotificationStore, whenText } from './notifications.store';

/** The server's words for an entry that is not hers, that is gone or that she may no longer see. */
const GONE: readonly GrpcStatus[] = [GrpcStatus.NOT_FOUND, GrpcStatus.PERMISSION_DENIED, GrpcStatus.INVALID_ARGUMENT];

/**
 * One entry (/notifications/<id>, board Notifications, issue 509; UJ-11.S70, E70): the whole text with who did it and when, and one button that says
 * where it leads. Opening it marks it read. An entry of another person, one that does not exist or one about a subject the person may no longer see
 * (a removed guardian link, UJ-11.E14) answers as not found, also when that happens while it is open: nothing of its text stays.
 */
@Component({
  selector: 'sk-notification-open-page',
  imports: [BackLink, Button, Icon, RouterLink],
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
    } @else {
      <a
        sk-back
        skButton
        variant="ghost"
        class="sk-btn--flush sk-self-start"
        routerLink="/notifications"
        data-e2e="notice.back"
        >{{ i18n.t('notifications.title') }}</a
      >
      @if (entry(); as n) {
        <article class="sk-card sk-vstack sk-measure" data-e2e="notice">
          <span class="sk-list-meta" data-e2e="notice.topic">{{ n.topic }}</span>
          <h1 class="sk-h2 sk-m0 sk-wrap-anywhere" data-e2e="notice.what">{{ n.what }}</h1>
          @if (n.message) {
            <p class="sk-m0 sk-wrap-anywhere" data-e2e="notice.message">
              {{ i18n.t('notifications.message', { message: n.message }) }}
            </p>
          }
          <span class="sk-list-meta sk-num"
            ><span data-e2e="notice.by">{{ n.by }}</span> · <span data-e2e="notice.when">{{ time() }}</span></span
          >
          @if (n.button) {
            <a
              skButton
              variant="primary"
              class="sk-self-start"
              [href]="n.link"
              (click)="go($event, n)"
              data-e2e="notice.go"
              >{{ n.button }}<sk-icon name="chevron"
            /></a>
          }
        </article>
      } @else {
        <p class="sk-sm sk-muted" role="status" data-e2e="notifications.opening">
          {{ i18n.t('notifications.opening') }}
        </p>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotificationOpenPage {
  protected readonly i18n = inject(I18n);
  private readonly store = inject(NotificationStore);
  private readonly navigation = inject(NavigationNote);
  private readonly session = inject(SessionStore);
  private readonly wayBack = inject(WayBack);
  private readonly params = toSignal(inject(ActivatedRoute).paramMap);
  private readonly id = computed(() => this.params()?.get('id') ?? '');
  protected readonly entry = signal<Notification | null>(null);
  protected readonly missing = signal(false);
  protected readonly time = computed(() => {
    const n = this.entry();
    return n ? whenText(this.i18n, n, this.session.me()?.today) : '';
  });

  constructor() {
    onConnection(() => {
      this.backs++;
      if (this.lost) void this.open(this.id());
    });
    // The entry, and again in another language.
    effect(() => {
      const id = this.id();
      this.i18n.locale();
      untracked(() => void this.open(id));
    });
    // The list was read again: whoever may not see the entry any more has lost it there. One the list does not hold, because it is gone or older than what
    // the list loads, is asked for: the server decides.
    let read = this.store.reads();
    effect(() => {
      const reads = this.store.reads();
      if (reads === read) return;
      read = reads;
      untracked(() => {
        const id = this.id();
        if (!this.missing() && !this.store.items().some((n) => n.id === id)) void this.open(id);
      });
    });
  }

  /** The entry could not be asked for: it is asked for again with the connection. */
  private lost = false;
  private backs = 0;
  private latest = 0;
  private async open(id: string): Promise<void> {
    const call = ++this.latest;
    const backs = this.backs;
    this.lost = false;
    if (this.entry()?.id !== id) this.entry.set(null);
    this.missing.set(false);
    try {
      const entry = await this.store.open(id);
      if (call === this.latest) this.entry.set(entry);
    } catch (error) {
      if (call !== this.latest) return;
      console.warn('the notification did not open', error);
      if (!(error instanceof GrpcError && GONE.includes(error.code))) {
        // Nobody has said that it is gone: what stands there stays. The connection may be back already while this answer was still on its way.
        if (this.backs !== backs) return void this.open(id);
        this.lost = true;
        return;
      }
      this.entry.set(null);
      this.missing.set(true);
    }
  }

  /** The entry belongs to one of her views: the page it leads to opens there (UJ-11.E50), and its arrow leads back to the list. */
  protected go(event: MouseEvent, entry: Notification): void {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    this.wayBack.pass('/notifications', this.i18n.t('shell.back.notices'));
    if (this.session.roles().includes(entry.view)) this.session.choose(entry.view);
    void this.navigation.goTo(entry.link || '/');
  }
}
