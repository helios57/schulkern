import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CalendarKind } from '../../../gen/schulkern/account/v1/calendar';
import {
  CalendarChild,
  CalendarEntry,
  ChildCalendarServiceDefinition,
  GetChildCalendarResponse,
} from '../../../gen/schulkern/comm/v1/calendar';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { CalendarExport } from '../../core/account/calendar-export';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { monthYear, numericDate } from '../../core/people/labels';
import { EventStream } from '../../core/rpc/events';
import { SessionStore } from '../../core/rpc/session.store';
import { CHILDREN_EVENT } from '../../core/shell/children-event';
import { Button } from '../../ui/button';
import { Icon, IconName } from '../../ui/icon';
import { AGENDA_DAYS, CalendarDay, MOST_DAYS, Mode, daysOf, month, monday, plus, rangeOf, same } from './calendar-days';
import { weekday } from './labels';
import { PostTabs } from './post-tabs';

/** The word and the sign of a kind of entry; one that a feature brings and nobody knows here has the calendar's sign and no word. */
const KINDS: Readonly<Record<string, { key: I18nKey; icon: IconName }>> = {
  lesson: { key: 'comm.cal.kind.lesson', icon: 'clock' },
  module: { key: 'comm.cal.kind.module', icon: 'overview' },
  meal: { key: 'comm.cal.kind.meal', icon: 'meal' },
  event: { key: 'comm.cal.kind.event', icon: 'calendar' },
  conference: { key: 'comm.cal.kind.conference', icon: 'message' },
  holiday: { key: 'comm.cal.kind.holiday', icon: 'home' },
  date: { key: 'comm.cal.kind.date', icon: 'calendar' },
};

/** An answer with the days and the view it is for. */
interface Shown {
  at: string;
  who: string;
  mode: Mode;
  month: number;
  from: LocalDate;
  until: LocalDate;
  data: GetChildCalendarResponse;
}

/**
 * *Kalender* (board ChildCalendar; REQ-CUST-COMM-008; UJ-04.S4): what every enabled feature knows about the days of a child, as agenda, week
 * and month, live.
 */
@Component({
  selector: 'sk-child-calendar-page',
  imports: [Button, CalendarExport, Icon, NgTemplateOutlet, PostTabs],
  templateUrl: './child-calendar.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildCalendarPage {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ChildCalendarServiceDefinition;

  protected readonly modes: readonly { mode: Mode; key: I18nKey }[] = [
    { mode: 'agenda', key: 'comm.cal.agenda' },
    { mode: 'week', key: 'comm.cal.week' },
    { mode: 'month', key: 'comm.cal.month' },
  ];
  /** On a phone the agenda comes first. */
  protected readonly mode = signal<Mode>(matchMedia('(max-width: 899px)').matches ? 'agenda' : 'week');
  private readonly moved = signal<LocalDate | undefined>(undefined);
  protected readonly agendaDays = signal(AGENDA_DAYS);
  private readonly child = signal('');
  protected readonly today = computed(() => this.session.me()?.today);
  private readonly anchor = computed(() => this.moved() ?? this.today());
  protected readonly range = computed(() => {
    const anchor = this.anchor();
    return anchor && rangeOf(this.mode(), anchor, this.agendaDays());
  });
  /** Whose calendar is asked for: her view and the child. */
  private readonly who = computed(() => `${this.session.view()} ${this.child()}`);
  /** What an answer is for. */
  private readonly asked = computed(() => {
    const r = this.range();
    return r && `${this.who()} ${this.mode()} ${numericDate(r.from)} ${numericDate(r.until)}`;
  });
  private readonly loaded = signal<Shown | undefined>(undefined);
  protected readonly failed = signal(false);
  /**
   * What the page shows: the answer for these days, or, until it comes, the days before with their own headings. Another child or view never
   * shows anything of the one before, and a failed call no other days than those that were asked for.
   */
  protected readonly shown = computed(() => {
    const l = this.loaded();
    return l && (l.at === this.asked() || (l.who === this.who() && !this.failed())) ? l : undefined;
  });
  /** The children stay while another one is read. */
  protected readonly children = signal<readonly CalendarChild[]>([]);
  protected readonly childId = computed(() => this.child() || (this.children()[0]?.id ?? ''));
  protected readonly name = computed(() => this.children().find((c) => c.id === this.childId())?.firstName ?? '');
  protected readonly own = computed(() => this.session.view() === Role.ROLE_STUDENT_OS);
  protected readonly exportKind = computed(() =>
    this.own() ? CalendarKind.CALENDAR_KIND_STUDENT : CalendarKind.CALENDAR_KIND_FAMILY,
  );
  private readonly days = computed((): CalendarDay[] => {
    const l = this.shown();
    return l ? daysOf(l.from, l.until, l.data.entries) : [];
  });
  /** Monday to Friday, and a day of the weekend with something on it. */
  protected readonly week = computed(() => this.days().filter((d, i) => i < 5 || d.entries.length > 0));
  protected readonly agenda = computed(() => this.days().filter((d) => d.entries.length > 0));
  protected readonly weeks = computed(() => {
    const days = this.days();
    return Array.from({ length: days.length / 7 }, (_, i) => days.slice(i * 7, i * 7 + 7));
  });
  protected readonly heads = computed(
    () => this.weeks()[0]?.map((d) => weekday(d.day, this.i18n.locale()).slice(0, 2)) ?? [],
  );
  private readonly picked = signal<LocalDate | undefined>(undefined);
  /** The day whose entries stand beside the month: the chosen one, today, or the first of the month. */
  protected readonly day = computed(() => {
    const [days, want, today] = [this.days(), this.picked(), this.today()];
    const month = days.filter((x) => !this.faint(x));
    const at = (d: LocalDate | undefined) => d && month.find((x) => same(x.day, d));
    return at(want) ?? at(today) ?? month[0];
  });
  protected readonly more = computed(() => this.agendaDays() < MOST_DAYS);
  protected readonly span = computed(() => {
    const r = this.range();
    if (!r) return '';
    if (this.mode() === 'month') return monthYear(this.i18n.locale(), this.anchor()!);
    if (this.mode() === 'agenda') return this.i18n.t('comm.cal.from', { day: numericDate(r.from) });
    return `${numericDate(r.from).slice(0, 6)}–${numericDate(plus(r.from, 4))}`;
  });

  /** The call under way; the answer to another one is not taken. */
  private latest = 0;
  private busy = false;
  private again = false;
  /** How many days stood there when more were asked for; -1 otherwise. */
  private before = -1;
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const subs = [
      events?.all.subscribe(({ type }) => {
        if (type === CHILDREN_EVENT || this.loaded()?.data.live.includes(type)) this.refresh();
      }),
      events?.snapshots.subscribe(() => this.refresh()),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
    effect(() => {
      if (this.asked()) untracked(() => void this.load());
    });
  }

  /** Something may have changed: many events in a row are one more call after the one under way. */
  private refresh(): void {
    if (this.busy) this.again = true;
    else void this.load();
  }

  protected async load(): Promise<void> {
    const range = this.range()!;
    const on = { at: this.asked()!, who: this.who(), mode: this.mode(), month: this.anchor()!.month, ...range };
    const call = ++this.latest;
    [this.busy, this.again] = [true, false];
    const request = { studentId: this.child(), ...range, view: this.session.view() };
    try {
      const data = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.getChildCalendar, request),
      );
      if (call !== this.latest) return;
      this.loaded.set({ ...on, data });
      this.children.set(data.children);
      this.failed.set(false);
      this.focusNew();
    } catch (error) {
      if (call !== this.latest) return;
      this.failed.set(true);
      if (error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED) {
        // The child is not hers any more: nothing of it stays, and the page goes on with those that are.
        this.loaded.set(undefined);
        this.children.set([]);
        this.child.set('');
      }
    } finally {
      if (call === this.latest) {
        this.busy = false;
        if (this.again) void this.load();
      }
    }
  }

  /** After *Weitere Tage laden* the keyboard and a screen reader go on at the first new day, because the button goes with the last days. */
  private focusNew(): void {
    const before = this.before;
    this.before = -1;
    if (before < 0) return;
    const dates = () => this.host.nativeElement.querySelectorAll<HTMLElement>('[data-e2e="calendar.date"]');
    afterNextRender(() => dates()[before]?.focus(), { injector: this.injector });
  }

  protected show(mode: Mode): void {
    this.mode.set(mode);
  }

  protected choose(child: string): void {
    this.child.set(child);
  }

  protected move(step: 1 | -1): void {
    const at = this.anchor()!;
    const by = {
      agenda: () => plus(at, step * AGENDA_DAYS),
      week: () => plus(monday(at), step * 7),
      month: () => month(at, step),
    };
    this.moved.set(by[this.mode()]());
    this.agendaDays.set(AGENDA_DAYS);
  }

  protected now(): void {
    this.moved.set(undefined);
    this.picked.set(undefined);
    this.agendaDays.set(AGENDA_DAYS);
  }

  protected pick(d: CalendarDay): void {
    // A day of the month before or after leads there.
    if (this.faint(d)) this.moved.set(d.day);
    this.picked.set(d.day);
  }

  protected load28(): void {
    this.before = this.agenda().length;
    this.agendaDays.update((n) => Math.min(n + AGENDA_DAYS, MOST_DAYS));
  }

  /** "Dienstag, 06.10.2026". */
  protected long(d: LocalDate): string {
    return `${weekday(d, this.i18n.locale())}, ${numericDate(d)}`;
  }

  protected isToday(d: LocalDate): boolean {
    const today = this.today();
    return !!today && same(d, today);
  }

  protected time(e: CalendarEntry): string {
    return e.startsAt ? `${e.startsAt}–${e.endsAt}` : '';
  }

  protected line(...parts: readonly string[]): string {
    return parts.filter(Boolean).join(' · ');
  }

  protected kind(e: CalendarEntry): string {
    const key = KINDS[e.kind]?.key;
    const word = key ? this.i18n.t(key) : '';
    return word === e.title ? '' : word;
  }

  protected icon(e: CalendarEntry): IconName {
    return KINDS[e.kind]?.icon ?? 'calendar';
  }

  protected label(d: CalendarDay): string {
    return this.i18n.t(d.entries.length === 1 ? 'comm.cal.day.one' : 'comm.cal.day', {
      day: this.long(d.day),
      n: d.entries.length,
    });
  }

  protected faint(d: CalendarDay): boolean {
    return d.day.month !== this.shown()?.month;
  }

  protected pressed(d: CalendarDay): boolean {
    const day = this.day();
    return !!day && same(day.day, d.day);
  }
}
