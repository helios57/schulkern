import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter, map } from 'rxjs';
import { ListThreadsResponse, Recipient, ThreadRow } from '../../../gen/schulkern/comm/v1/messages';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { WayBack } from '../../core/way-back';
import { numericDate, zurichDay } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { withName } from './message-labels';
import { MessagesApi } from './messages.api';
import { PostTabs } from './post-tabs';

/** How many conversations the list shows more at a time. */
const PAGE = 50;

/** /post/messages itself: the list alone, with no conversation beside it. */
@Component({ selector: 'sk-no-thread', template: '', changeDetection: ChangeDetectionStrategy.OnPush })
export class NoThread {}

/**
 * *Nachrichten* (board Messages; UJ-04.S2): the conversations of the person, the newest first, with the open one beside the list on a desktop
 * and in its place on a phone.
 */
@Component({
  selector: 'sk-messages-page',
  imports: [Button, Chip, Icon, PostTabs, RouterLink, RouterLinkActive, RouterOutlet],
  templateUrl: './messages.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MessagesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MessagesApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);

  protected readonly data = signal<ListThreadsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly loading = signal(false);
  private readonly limit = signal(PAGE);
  private readonly address = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );
  /** A conversation or the form for a new one is open. */
  protected readonly open = computed(() => /^\/post\/messages\/./.test(this.address()));
  protected readonly writing = computed(() => /^\/post\/messages\/new\b/.test(this.address()));
  /** A student writes for herself. */
  protected readonly own = computed(() => this.session.view() === Role.ROLE_STUDENT_OS);
  protected readonly withName = (r: ThreadRow) => withName(this.i18n, r);

  constructor() {
    inject(WayBack).keep('messages.limit', this.limit);
    let latest = 0;
    let shown = this.session.view();
    effect(() => {
      this.api.changes();
      const [view, limit] = [this.session.view(), this.limit()];
      const call = ++latest;
      untracked(() => {
        if (view !== shown) this.data.set(undefined);
        shown = view;
        void this.load(view, limit, () => call === latest);
      });
    });
  }

  private async load(view: ReturnType<SessionStore['view']>, limit: number, current: () => boolean): Promise<void> {
    try {
      const data = await this.api.list(view, limit);
      if (!current()) return;
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (!current()) return;
      this.failed.set(true);
    }
    this.loading.set(false);
  }

  protected more(): void {
    this.loading.set(true);
    this.limit.update((n) => n + PAGE);
  }

  /** "17:45" today, else "22.09.2026". */
  protected when(r: ThreadRow): string {
    const day = zurichDay(r.at);
    return day === numericDate(this.session.me()?.today) ? zurichTime(r.at!.toISOString()) : day;
  }

  protected last(r: ThreadRow): string {
    if (r.lastOwn) return this.i18n.t('comm.msg.last.own', { text: r.last });
    return r.lastAuthor ? `${r.lastAuthor}: ${r.last}` : r.last;
  }

  protected deputy(a: Recipient): string {
    return this.i18n.t('comm.msg.deputy', { name: a.name, day: numericDate(a.awayUntil) });
  }

  protected duty(d: Recipient): string {
    return this.i18n.t('comm.msg.onDuty', { name: d.name, time: zurichTime(d.dutyUntil!.toISOString()) });
  }
}
