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
import {
  BusDirection,
  BusRider,
  BusRoute,
  OverSeats,
  RideWeek,
  SchoolYear,
} from '../../../gen/schulkern/bus/v1/routes';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { WEEKDAYS, weekdayName } from '../../core/format/weekdays';
import { Leave, LeaveQuestion } from '../../core/leave';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { checked, numericDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { newestOf } from '../../core/rpc/live-api';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { BusApi } from './bus.api';
import { iso, whenText } from './days';
import { overLine, rideLines } from './ride-text';
import {
  RiderDraft,
  cell,
  changed,
  checkDays,
  choices,
  draftRides,
  everyDay,
  laterWeeks,
  moveTo,
  mustChoose,
  openOn,
  riderDraft,
  tablesOn,
  timed,
  unserved,
  weekOn,
  yearEnd,
} from './rider-form';

/**
 * *Schulbus* in the daily area of the office (board BusRiders; slice 6C.0, UJ-03.S71, E71): every child with her rides, and the week of one
 * child from a day on. What is entered for later stays and
 * is named, and a full trip asks for a reason.
 */
@Component({
  selector: 'sk-bus-riders',
  imports: [Button, Chip, DailyTabs, DateDots, EffectLine, Field, Icon, Input, LeaveQuestion, PeopleSearch, SaveNote],
  providers: [Leave],
  templateUrl: './riders.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BusRidersPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(BusApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly weekdays = WEEKDAYS;
  protected readonly ways: readonly { direction: BusDirection; id: string; key: I18nKey }[] = [
    { direction: BusDirection.BUS_DIRECTION_OUT, id: 'out', key: 'bus.way.Out' },
    { direction: BusDirection.BUS_DIRECTION_HOME, id: 'home', key: 'bus.way.Home' },
  ];
  protected readonly choices = choices;
  protected readonly unserved = unserved;
  protected readonly cell = cell;

  protected readonly riders = signal<readonly BusRider[] | undefined>(undefined);
  protected readonly routes = signal<readonly BusRoute[]>([]);
  private readonly years = signal<readonly SchoolYear[]>([]);
  protected readonly failed = signal(false);
  protected readonly search = new ListSearch();
  /**
   * Which children the list shows: 'riding', 'all', 'site' (a line of another site), 'lastYear' (who rode last school year and has
   * nothing entered for this one), or the ID of a line. */
  protected readonly filter = signal('riding');
  protected readonly form = new EditState<RiderDraft>();
  protected readonly over = signal<readonly OverSeats[]>([]);
  /** Which full trips the reason in the form is for, as the server named them. */
  private overKey = '';
  protected readonly saved = signal('');
  /** The first day of a later week that she wants to open although the form is changed. */
  protected readonly leaving = signal<LocalDate | undefined>(undefined);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  /** Why a statement on the list was not saved. */
  protected readonly notTaken = signal('');

  private readonly today = computed(() => this.session.me()?.today ?? { year: 1970, month: 1, day: 1 });
  protected readonly shown = computed(() => {
    const f = this.filter();
    return this.search
      .find(this.riders() ?? [], (r) => [r.studentName, r.className])
      .filter(
        (r) =>
          // Whoever searches looks for a child, also one who does not ride yet.
          f === 'all' ||
          (f === 'riding'
            ? r.plans.length > 0 || this.search.on()
            : f === 'lastYear'
              ? r.lastYear !== undefined
              : r.plans.some((p) => p.rides.some((x) => (f === 'site' ? x.otherSite : x.routeId === f)))),
      );
  });
  /** How many children ride a line that serves another site than the one of their class. */
  protected readonly otherSite = computed(
    () => (this.riders() ?? []).filter((r) => r.plans.some((p) => p.rides.some((x) => x.otherSite))).length,
  );
  /** How many children rode at the end of the last school year and have nothing entered for this one. */
  protected readonly lastYear = computed(() => (this.riders() ?? []).filter((r) => r.lastYear).length);
  private readonly lines = computed(() => new Set(this.routes().map((r) => r.id)));
  /** The timetables of the lines on the first day of the form. */
  protected readonly tables = computed(() => {
    const d = this.form.draft();
    return tablesOn(this.routes(), (d && checkDays(d, this.today()).from) || this.today());
  });
  /** Her weeks as they are entered. */
  private readonly weeks = computed(
    () => this.riders()?.find((r) => r.studentId === this.form.draft()?.id)?.weeks ?? [],
  );
  /** The week that the form replaces from its first day on. */
  protected readonly replaced = computed(() => {
    const d = this.form.draft();
    const from = d && checkDays(d, this.today()).from;
    const week = from && weekOn(this.weeks(), from);
    return week ? this.week(week) : '';
  });
  /** The end of the school year, when the last day that was typed lies behind it: the week ends with the year. */
  private readonly cutTo = computed(() => {
    const d = this.form.draft();
    const { from, last } = d ? checkDays(d, this.today()) : { from: undefined, last: undefined };
    const end = from && yearEnd(this.years(), from);
    return end && last && iso(last) > iso(end) ? end : undefined;
  });
  protected readonly cut = computed(() => {
    const end = this.cutTo();
    return end ? this.i18n.t('bus.field.last.cut', { last: numericDate(end) }) : '';
  });
  /** Whether a stop of last year must be chosen anew, because no line serves it any more. */
  protected gone(weekday: number, direction: BusDirection): boolean {
    const d = this.form.draft();
    const from = d && checkDays(d, this.today()).from;
    return !!d && !!from && mustChoose(d, this.routes(), from, weekday, direction);
  }
  protected readonly anyGone = computed(() =>
    WEEKDAYS.some((day) => this.ways.some((w) => this.gone(day, w.direction))),
  );
  /** What stays behind the week of the form. */
  protected readonly later = computed(() => {
    const d = this.form.draft();
    const { from, last, errors } = d ? checkDays(d, this.today()) : { from: undefined, last: undefined, errors: {} };
    if (!d || !from || errors.last) return { again: false, weeks: [] };
    return {
      again: last !== undefined,
      weeks: laterWeeks(this.weeks(), from, this.cutTo() ?? last).map((w) => ({
        from: w.fromDay!,
        text: this.week(w),
      })),
    };
  });
  /** What an empty last day means: to the next week that is entered, else to the end of the school year. */
  protected readonly lastHelp = computed(() => {
    const d = this.form.draft();
    const from = (d && checkDays(d, this.today()).from) || this.today();
    if (this.cut()) return this.cut();
    const next = d?.endLater ? undefined : laterWeeks(this.weeks(), from)[0];
    if (next) return this.i18n.t('bus.field.last.next', { from: numericDate(next.fromDay) });
    const last = yearEnd(this.years(), from);
    return last ? this.i18n.t('bus.field.last.year', { last: numericDate(last) }) : this.i18n.t('bus.field.last.help');
  });
  protected readonly errors = computed(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? checkDays(d, this.today()).errors : {};
  });
  protected readonly reasonMissing = computed(
    () => this.over().length > 0 && this.form.tried() && this.form.draft()?.reason.trim() === '',
  );
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    const errors = this.errors();
    if (errors.from || errors.last || (this.form.tried() && this.anyGone())) return this.i18n.t('bus.error.entry');
    if (this.form.refusal() === 'stop_not_served') return this.i18n.t('bus.error.notServed');
    if (this.form.refusal() === 'not_enrolled') return this.i18n.t('bus.error.notEnrolled');
    if (this.form.refusal() === 'student') return this.i18n.t('bus.error.somebodyElse');
    return this.form.refusal() ? this.i18n.t('bus.error.save') : '';
  });

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private readonly loads = newestOf();

  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const [riders, routes] = await Promise.all([this.api.riders(), this.api.routes()]);
      if (!newest()) return;
      this.riders.set(riders.riders);
      this.years.set(riders.years);
      this.routes.set(routes.routes);
      this.failed.set(false);
    } catch (error) {
      console.warn('the riders did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected text(key: I18nKey | undefined): string {
    return key ? this.i18n.t(key) : '';
  }

  protected dayName(day: number): string {
    return weekdayName(day, this.i18n.locale());
  }

  /** "Ab 06.02.2027: Mo hin 07:20 ab Hofmatt (Route Nord)": a week as it was entered, with the times of its first day. */
  protected week(w: RideWeek): string {
    const day = w.open ? { fromDay: w.fromDay } : w;
    const rides = timed(w.rides, tablesOn(this.routes(), w.fromDay ?? this.today()));
    return `${whenText(this.i18n, day, this.today())} ${rideLines(this.i18n, rides, this.lines()).join('; ')}`.trim();
  }

  /** Each stretch of a child's rides: when it holds and what she rides then. */
  protected plans(r: BusRider): { when: string; lines: string[]; over: boolean; site: boolean }[] {
    return r.plans.map((p) => ({
      when: whenText(this.i18n, p.open ? { fromDay: p.fromDay } : p, this.today()),
      // In the holidays the trips stand still; the times are those of the timetable.
      lines: rideLines(
        this.i18n,
        p.noSchool ? timed(p.rides, tablesOn(this.routes(), p.fromDay ?? this.today())) : p.rides,
        this.lines(),
      ),
      over: p.rides.some((x) => x.overrideReason !== ''),
      site: p.rides.some((x) => x.otherSite),
    }));
  }

  protected open(r: BusRider): void {
    this.leaving.set(undefined);
    this.saved.set('');
    this.notTaken.set('');
    this.full();
    this.form.open(riderDraft(r, this.today()));
  }

  /** Another first day: the week that holds then comes into the form, while nothing is changed in it. */
  protected begin(from: string): void {
    const rider = this.riders()?.find((r) => r.studentId === this.form.draft()!.id);
    this.full();
    this.form.set(moveTo(this.form.draft()!, rider, from));
  }

  /** One of the weeks that are entered for later, as it is; what is changed in the form goes only after a second click. */
  protected openWeek(from: LocalDate, sure = false): void {
    const d = this.form.draft()!;
    if (changed(d) && !sure) {
      this.leaving.set(from);
      return;
    }
    const rider = this.riders()?.find((r) => r.studentId === d.id);
    this.full();
    this.leaving.set(undefined);
    if (rider) this.form.open({ ...openOn(rider, from), message: d.message });
    // The form begins above: the focus brings its first field into view, on a phone too.
    this.focus('[data-e2e="bus.rider.from"]');
  }

  protected stay(): void {
    this.leaving.set(undefined);
    this.focus('[data-e2e="bus.rider.later.open"]');
  }

  private focus(selector: string): void {
    afterNextRender(() => this.host.querySelector<HTMLElement>(selector)?.focus(), { injector: this.injector });
  }

  /** Who rode last year does not ride any more: the office is not asked again this year, and nothing changes for anybody. */
  protected async stop(r: BusRider): Promise<void> {
    if (r.weeks.length > 0) {
      // There are rides now: she decides about them in the form, with an empty week.
      this.open(r);
      this.clear();
      return;
    }
    this.saved.set('');
    this.notTaken.set('');
    try {
      await this.api.setRides({
        idempotencyKey: crypto.randomUUID(),
        studentId: r.studentId,
        fromDay: r.lastYear!.fromDay,
        lastDay: undefined,
        rides: [],
        version: r.version,
        overrideReason: '',
        message: '',
        endLater: false,
        overKey: '',
      });
      this.saved.set(this.i18n.t('bus.riders.lastYear.stopped', { name: r.studentName }));
    } catch (error) {
      console.warn('the rider was not settled', error);
      const named = error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED;
      this.notTaken.set(this.i18n.t(named ? 'bus.error.somebodyElse' : 'bus.error.save'));
    }
    await this.load();
  }

  /** The trips that are too full; a reason that was given for others goes. */
  private full(trips: readonly OverSeats[] = [], key = ''): void {
    if (key !== this.overKey && this.form.draft()?.reason) this.form.set({ reason: '' });
    this.over.set(trips);
    this.overKey = key;
  }

  protected close(): void {
    this.full();
    this.form.close();
  }

  protected set(patch: Partial<RiderDraft>): void {
    this.form.set(patch);
  }

  protected pick(weekday: number, direction: BusDirection, stopId: string): void {
    this.full();
    this.form.set({ stops: { ...this.form.draft()!.stops, [cell(weekday, direction)]: stopId } });
  }

  protected copy(weekday: number): void {
    this.full();
    this.form.set({ stops: everyDay(this.form.draft()!, this.tables(), weekday) });
  }

  protected clear(): void {
    this.full();
    this.form.set({ stops: {} });
  }

  protected overLine(o: OverSeats): string {
    return overLine(this.i18n, o);
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    if (!draft) return;
    const { from, last, errors } = checkDays(draft, this.today());
    if (!from || errors.from || errors.last || this.anyGone() || this.reasonMissing()) return;
    const cut = this.cut();
    const done = await this.form.run(async (d, keyOf) => {
      const request = {
        studentId: d.id,
        fromDay: from,
        lastDay: last,
        rides: draftRides(d, this.tables()),
        version: d.version,
        overrideReason: d.reason.trim(),
        message: d.message.trim(),
        endLater: d.endLater && this.later().weeks.length > 0,
        overKey: this.overKey,
      };
      const answer = await this.api.setRides({ ...request, idempotencyKey: keyOf(request) });
      this.full(answer.rider ? [] : answer.overSeats, answer.overKey);
    });
    if (!done) return;
    if (this.over().length > 0) {
      this.form.tried.set(false);
      return;
    }
    this.form.close();
    this.saved.set(`${this.i18n.t('bus.riders.saved', { name: draft.name })} ${cut}`.trim());
    await this.load();
  }

  protected reload(): Promise<void> {
    const id = this.form.draft()?.id;
    return this.form.stale.reload(async () => {
      const answer = await this.api.riders();
      this.riders.set(answer.riders);
      const now = answer.riders.find((r) => r.studentId === id);
      if (now) this.open(now);
      else this.close();
    });
  }
}
