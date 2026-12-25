import { DestroyRef, Injectable, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition, Notification } from '../../../gen/schulkern/account/v1/account';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';

/** The live change of the person's notification list (a new entry or a read state; scope user:<id>). */
export const NOTIFICATIONS_CHANGED = 'schulkern.account.v1.NotificationsChanged';

/**
 * The person's notification list (slice 1A.9; board Notifications): the bell's unread count in the
 * shell and the entries of /notifications, newest first, with their texts rendered by the server in
 * the current language (AccountService.ListNotifications). It loads at the start, again on every
 * NotificationsChanged event and after a snapshot, and when the language changes. The answer of the
 * last request wins. Provided with the signed-in shell.
 */
@Injectable()
export class NotificationStore {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly i18n = inject(I18n);
  readonly items = signal<readonly Notification[]>([]);
  readonly unread = signal(0);
  /** The list has been loaded once. */
  readonly loaded = signal(false);
  /** How often the list was read: an open page of an entry that is not in it asks again then. */
  readonly reads = signal(0);
  private latest = 0;
  /** How many requests of the list are on their way. */
  private loading = 0;

  constructor() {
    const events = inject(EventStream, { optional: true });
    const live = events?.of(NOTIFICATIONS_CHANGED).subscribe(() => void this.load());
    const snapshots = events?.snapshots.subscribe(() => void this.load());
    inject(DestroyRef).onDestroy(() => {
      live?.unsubscribe();
      snapshots?.unsubscribe();
    });
    // The first load, and again in the new language.
    effect(() => {
      this.i18n.locale();
      untracked(() => void this.load());
    });
  }

  /** Loads the list; an answer that an answer of a later request overtook is dropped. */
  async load(): Promise<void> {
    const call = ++this.latest;
    this.loading++;
    try {
      const answer = await firstValueFrom(
        this.transport.request(AccountServiceDefinition, AccountServiceDefinition.methods.listNotifications, {
          limit: 0,
          locale: this.i18n.locale(),
        }),
      );
      if (call !== this.latest) return;
      this.items.set(answer.notifications);
      this.unread.set(answer.unread);
      this.loaded.set(true);
      this.reads.update((n) => n + 1);
    } catch (error) {
      console.warn('the notification list did not load', error);
    } finally {
      this.loading--;
    }
  }

  /**
   * Opens an entry: marks it read and returns it with its link. Throws the server's answer for an
   * entry that is not the person's or that she may no longer see.
   */
  async open(id: string): Promise<Notification> {
    const answer = await firstValueFrom(
      this.transport.request(AccountServiceDefinition, AccountServiceDefinition.methods.markNotificationsRead, {
        ids: [id],
        all: false,
        locale: this.i18n.locale(),
      }),
    );
    const entry = answer.marked[0];
    if (!entry) throw new GrpcError(GrpcStatus.NOT_FOUND, 'the server marked nothing');
    this.apply([id], answer.unread);
    return entry;
  }

  /** Marks every listed entry read. */
  async readAll(): Promise<void> {
    const answer = await firstValueFrom(
      this.transport.request(AccountServiceDefinition, AccountServiceDefinition.methods.markNotificationsRead, {
        ids: [],
        all: true,
        locale: this.i18n.locale(),
      }),
    );
    this.apply(
      this.items().map((n) => n.id),
      answer.unread,
    );
  }

  private apply(ids: readonly string[], unread: number): void {
    // A list on its way was read before this, so its answer is dropped, and the list is asked for again.
    const dropped = this.loading > 0;
    ++this.latest;
    this.items.update((items) => markRead(items, ids));
    this.unread.set(unread);
    if (dropped) void this.load();
  }
}

/** The entries with the given ones read; the others as they are. */
export function markRead(items: readonly Notification[], ids: readonly string[]): readonly Notification[] {
  const read = new Set(ids);
  return items.map((n) => (read.has(n.id) && !n.read ? { ...n, read: true } : n));
}

/** When an entry was made, as the list says it: today, yesterday or on a day (Europe/Zurich). */
export interface When {
  day: 'today' | 'yesterday' | 'other';
  /** dd.MM.yyyy */
  date: string;
  /** HH:mm */
  time: string;
}

const ZURICH = new Intl.DateTimeFormat('de-CH', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
  timeZone: 'Europe/Zurich',
});

/** The day and time of an instant in Zurich, against today on the server's clock (WhoAmI.today). */
export function when(at: Date, today: LocalDate | undefined): When {
  const parts = Object.fromEntries(ZURICH.formatToParts(at).map((p) => [p.type, p.value]));
  const date = `${parts['day']}.${parts['month']}.${parts['year']}`;
  const time = `${parts['hour']}:${parts['minute']}`;
  if (!today) return { day: 'other', date, time };
  const day = Date.UTC(Number(parts['year']), Number(parts['month']) - 1, Number(parts['day']));
  const diff = Math.round((Date.UTC(today.year, today.month - 1, today.day) - day) / 86_400_000);
  return { day: diff === 0 ? 'today' : diff === 1 ? 'yesterday' : 'other', date, time };
}

/** The time of an entry in the reader's language: "Heute, 14:05". */
export function whenText(i18n: I18n, n: Notification, today: LocalDate | undefined): string {
  const w = when(n.createdAt ?? new Date(0), today);
  if (w.day === 'today') return i18n.t('notifications.today', { time: w.time });
  if (w.day === 'yesterday') return i18n.t('notifications.yesterday', { time: w.time });
  return i18n.t('notifications.at', { date: w.date, time: w.time });
}
