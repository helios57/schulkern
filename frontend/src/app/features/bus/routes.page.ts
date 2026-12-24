import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  AffectedRider,
  BusDriver,
  BusRoute,
  BusSite,
  BusTimetable,
  KnownStop,
  OverSeats,
} from '../../../gen/schulkern/bus/v1/routes';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { weekdayList } from '../../core/format/weekdays';
import { Leave, LeaveQuestion } from '../../core/leave';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { checked, numericDate, parseDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { newestOf } from '../../core/rpc/live-api';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { WeekdayPick } from '../../core/settings/weekday-pick';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BusApi } from './bus.api';
import { iso, whenText } from './days';
import { changeLine, overLine } from './ride-text';
import { RouteDraft, StopDraft, checkRoute, knownAs, laterOf, moved, routeDraft, withStop } from './route-form';

/**
 * *Schulbus* in the settings (board BusRoutes; slice 6C.0, UJ-03.S70, E70): the lines with their stops and times, each timetable
 * from a day on. A change that touches children who ride names them first, and the second click saves exactly that.
 */
@Component({
  selector: 'sk-bus-routes',
  imports: [Button, DateDots, EffectLine, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote, WeekdayPick],
  providers: [Leave],
  templateUrl: './routes.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BusRoutesPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(BusApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly routes = signal<readonly BusRoute[] | undefined>(undefined);
  protected readonly drivers = signal<readonly BusDriver[]>([]);
  protected readonly sites = signal<readonly BusSite[]>([]);
  protected readonly failed = signal(false);
  protected readonly form = new EditState<RouteDraft>();
  /** The children a save or a removal touches and the trips that get too full, with the key that confirms them. */
  protected readonly affected = signal<{
    riders: readonly AffectedRider[];
    over: readonly OverSeats[];
    key: string;
    remove: boolean;
  } | null>(null);
  /** The day from which the line no longer runs, as typed, while the page asks whether it really ends. */
  protected readonly ending = signal<string | null>(null);
  protected readonly today = computed(() => this.session.me()?.today ?? { year: 1970, month: 1, day: 1 });
  protected readonly saved = signal('');

  /** Every stop the open line has or had. */
  protected readonly known = computed(
    (): readonly KnownStop[] => this.routes()?.find((r) => r.id === this.form.draft()?.id)?.knownStops ?? [],
  );

  protected readonly errors = computed(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? checkRoute(d, this.today(), this.known()).errors : { stopName: {}, stopTime: {} };
  });
  protected readonly nameError = computed(() =>
    this.form.refusal() === 'name_taken' ? this.i18n.t('bus.error.nameTaken') : this.text(this.errors().name),
  );
  /** What is entered for later than the form: it stays unless the school admin replaces it. */
  private readonly behind = computed((): ReturnType<typeof laterOf> => {
    const d = this.form.draft();
    const line = this.routes()?.find((r) => r.id === d?.id);
    return d ? laterOf(d, line) : { from: [] };
  });
  /** Another timetable that was prepared for the same day goes when this one is saved. */
  protected readonly replaced = computed(() => {
    const day = this.behind().replaced;
    return day ? this.i18n.t('bus.later.replaced', { from: numericDate(day) }) : '';
  });
  protected readonly later = computed(() => {
    const later = this.behind();
    return [
      ...later.from.map((day) => this.i18n.t('bus.later.from', { from: numericDate(day) })),
      ...(later.last ? [this.i18n.t('bus.later.last', { last: numericDate(later.last) })] : []),
    ];
  });
  /** What stands at the button when nothing was saved. */
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    const d = this.form.draft();
    if (this.nameError() || (d && this.form.tried() && !checkRoute(d, this.today(), this.known()).route))
      return this.i18n.t('settings.error.entry');
    if (this.form.refusal() === 'student') return this.i18n.t('bus.error.somebodyElse');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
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
      const answer = await this.api.routes();
      if (!newest()) return;
      this.routes.set(answer.routes);
      this.drivers.set(answer.drivers);
      this.sites.set(answer.sites);
      this.failed.set(false);
    } catch (error) {
      console.warn('the lines did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected text(key: I18nKey | undefined): string {
    return key ? this.i18n.t(key) : '';
  }

  /** "Hin Mo, Di, Mi, Do, Fr, an der Schule 07:50" */
  protected ways(r: BusTimetable): string[] {
    const days = (list: number[]) => weekdayList(list, this.i18n.locale());
    return [
      ...(r.outWeekdays.length
        ? [this.i18n.t('bus.routes.out', { days: days(r.outWeekdays), time: r.arrivesAt })]
        : []),
      ...(r.homeWeekdays.length
        ? [this.i18n.t('bus.routes.home', { days: days(r.homeWeekdays), time: r.departsAt })]
        : []),
    ];
  }

  /** "Ab 01.02.2027:", or nothing for the timetable that holds without an end. */
  protected when(t: BusTimetable): string {
    return whenText(this.i18n, t, this.today());
  }

  protected isNow(t: BusTimetable): boolean {
    return !t.fromDay || iso(t.fromDay) <= iso(this.today());
  }

  /** An end that moves to a later day gives rides back; only an earlier one takes them. */
  protected losing(riders: readonly AffectedRider[]): boolean {
    return riders.some((r) => r.changes.some((c) => c.stopAfter === ''));
  }

  protected over(o: OverSeats): string {
    return overLine(this.i18n, o);
  }

  protected facts(r: BusRoute): string {
    const t = this.i18n;
    const site = this.sites().find((s) => s.id === r.siteId)?.name;
    return [
      ...(this.sites().length > 0 ? [site ?? t.t('bus.allSites')] : []),
      t.t(r.riders === 1 ? 'bus.routes.riders.one' : 'bus.routes.riders.other', { n: r.riders }),
      r.seats ? t.t('bus.routes.seats', { n: r.seats }) : t.t('bus.routes.noSeats'),
      r.driverName ? t.t('bus.routes.driver', { name: r.driverName }) : t.t('bus.routes.noDriver'),
    ].join(' · ');
  }

  protected changes(a: AffectedRider): string {
    return a.changes.map((c) => changeLine(this.i18n, c, this.today())).join('; ');
  }

  protected edit(r?: BusRoute, t?: BusTimetable): void {
    this.saved.set('');
    this.affected.set(null);
    this.ending.set(null);
    const draft = routeDraft(this.today(), r, t);
    this.form.open(r ? draft : { ...draft, stops: withStop([]) });
  }

  protected close(): void {
    this.affected.set(null);
    this.ending.set(null);
    this.form.close();
  }

  protected set(patch: Partial<RouteDraft>): void {
    this.affected.set(null);
    this.form.set(patch);
  }

  protected setStop(at: number, patch: Partial<StopDraft>): void {
    this.set({ stops: this.form.draft()!.stops.map((s, i) => (i === at ? { ...s, ...patch } : s)) });
  }

  /** The stop that the line has or had under the name of a new one. */
  protected knownAs(s: StopDraft): KnownStop | undefined {
    return knownAs(this.form.draft()!, s, this.known());
  }

  protected knownText(k: KnownStop): string {
    return k.lastDay
      ? this.i18n.t('bus.stop.known.until', { name: k.name, last: numericDate(k.lastDay) })
      : this.i18n.t('bus.stop.known', { name: k.name });
  }

  protected addStop(): void {
    this.set({ stops: withStop(this.form.draft()!.stops) });
  }

  protected move(at: number, by: -1 | 1): void {
    this.set({ stops: moved(this.form.draft()!.stops, at, by) });
  }

  protected removeStop(at: number): void {
    this.set({ stops: this.form.draft()!.stops.filter((_, i) => i !== at) });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    const route = draft && checkRoute(draft, this.today(), this.known()).route;
    if (!route) return;
    const key = this.confirmed(false);
    const done = await this.form.run(async (_, keyOf) => {
      const request = {
        route,
        affectedKey: key,
        openedDay: draft.opened,
        endLater: draft.endLater,
      };
      const answer = await this.api.save({ ...request, idempotencyKey: keyOf(request) });
      this.affected.set(
        answer.route
          ? null
          : { riders: answer.affected, over: answer.overSeats, key: answer.affectedKey, remove: false },
      );
    });
    if (done && !this.affected()) await this.finish('bus.routes.saved');
  }

  /** *Linie beenden*: asks first, from which day on. */
  protected askEnd(): void {
    this.affected.set(null);
    this.ending.set(numericDate(this.today()));
  }

  protected setEnd(text: string): void {
    this.affected.set(null);
    this.ending.set(text);
    this.form.set({});
  }

  protected readonly endDay = computed((): LocalDate | undefined => {
    const day = parseDate(this.ending() ?? '');
    return day && iso(day) >= iso(this.today()) ? day : undefined;
  });

  protected async remove(): Promise<void> {
    const fromDay = this.endDay();
    if (!fromDay) return;
    const route = this.routes()?.find((r) => r.id === this.form.draft()?.id);
    if (!route) return;
    const key = this.confirmed(true);
    // The version the form was opened with, so a line somebody else changed meanwhile is not removed unread.
    const opened = { ...route, version: this.form.draft()!.version };
    const done = await this.form.run(async (_, keyOf) => {
      const request = {
        routeId: opened.id,
        version: opened.version,
        affectedKey: key,
        fromDay,
      };
      const answer = await this.api.remove({ ...request, idempotencyKey: keyOf(request) });
      this.affected.set(
        answer.removed
          ? null
          : { riders: answer.affected, over: answer.overSeats, key: answer.affectedKey, remove: true },
      );
    });
    if (done && !this.affected()) await this.finish('bus.routes.removed');
  }

  private confirmed(remove: boolean): string {
    const a = this.affected();
    return a && a.remove === remove ? a.key : '';
  }

  private async finish(key: I18nKey): Promise<void> {
    this.close();
    this.saved.set(this.i18n.t(key));
    await this.load();
  }

  /** *Neuen Stand laden*: the line as somebody else saved it; one that is gone closes the form. */
  protected reload(): Promise<void> {
    const { id, opened } = this.form.draft() ?? {};
    return this.form.stale.reload(async () => {
      const answer = await this.api.routes();
      this.routes.set(answer.routes);
      const now = answer.routes.find((r) => r.id === id);
      const table = now?.timetables.find((t) => opened && t.fromDay && iso(t.fromDay) === iso(opened));
      if (now) this.edit(now, table);
      else this.close();
    });
  }
}
