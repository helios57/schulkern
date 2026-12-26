import { NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { focusAfterRender } from '../focus';
import { CalendarKind } from '../../../gen/schulkern/account/v1/calendar';
import type { ListSchoolDatesResponse, SchoolDate, SchoolPlace } from '../../../gen/schulkern/core/v1/dates';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CalendarExport } from '../account/calendar-export';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { PlaceChoice, PlaceFilter } from '../lists/place-filter';
import { checked, monthYear, value } from '../people/labels';
import { officeView } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { lazyCard } from '../lazy-card';
import { DateForm } from './date-form';
import { DateTeam } from './date-team';
import { DatesApi } from './dates.api';
import { daysText, holdsFor, movedDays, order, placesText, timeText } from './words';

/** The dates of one month. */
interface Month {
  readonly key: string;
  readonly name: string;
  readonly dates: readonly SchoolDate[];
}

/**
 * *Termine* (boards Dates, DateForm; REQ-CUST-COMM-020, -021, -030; UJ-17.S142 to S147, S183, S184): the dates of the school year in the order of time, for everyone those
 * that concern her. The school admin adds and moves them, copies them into the next school year and releases the drafts.
 */
@Component({
  selector: 'sk-dates-page',
  imports: [
    Button,
    CalendarExport,
    Chip,
    DateForm,
    DateTeam,
    Field,
    Icon,
    Input,
    LeaveQuestion,
    NgComponentOutlet,
    PlaceFilter,
    RouterLink,
    SaveNote,
  ],
  providers: [Leave],
  templateUrl: './dates.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DatesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  private readonly session = inject(SessionStore);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly state = signal<ListSchoolDatesResponse | null>(null);
  protected readonly failed = signal(false);
  /** The year of the address (`?year=`), from where the drafts were made, and the one she picks: the way to the calendar file leads there also while it loads. */
  protected readonly yearId = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('year') ?? '');
  protected readonly choice = signal<PlaceChoice>({ siteId: '', levelId: '' });
  /** The dates that are over are shown too. */
  protected readonly past = signal(false);
  /** Only the dates where she herself is there (UJ-17.S184). */
  protected readonly onlyMine = signal(false);
  /** The date in the form; a new one has no ID. */
  protected readonly draft = signal<SchoolDate | undefined>(undefined);
  /** The date whose removal is asked about. */
  protected readonly removing = signal<SchoolDate | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  private readonly problem = signal('');
  protected readonly stale = new StaleSave();
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });

  protected readonly office = computed(() => officeView(this.session.view()));
  protected readonly family = computed(
    () => this.session.view() === Role.ROLE_GUARDIAN || this.session.view() === Role.ROLE_STUDENT_OS,
  );
  protected readonly year = computed(() => this.state()?.years.find((y) => y.id === this.state()?.yearId));
  /** The school admin's view of a year that is not over: she can change its dates. */
  protected readonly editable = computed(
    () => this.session.view() === Role.ROLE_SCHOOL_ADMIN && this.year()?.over === false,
  );
  /** Why all dates cannot be copied: the next school year is missing, or it is over too. */
  protected readonly noCopy = computed(() => {
    const s = this.state();
    if (!s || s.hasNextYear) return undefined;
    return s.years[0]?.id === s.yearId ? 'missing' : 'over';
  });
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly calendarKind = computed(() =>
    this.session.view() === Role.ROLE_GUARDIAN
      ? CalendarKind.CALENDAR_KIND_FAMILY
      : this.session.view() === Role.ROLE_STUDENT_OS
        ? CalendarKind.CALENDAR_KIND_STUDENT
        : CalendarKind.CALENDAR_KIND_TEACHER,
  );
  /** Who of the staff reads a year in preparation: the dates of it are there early for her, or she is of the office. */
  protected readonly early = lazyCard(
    () => import('./early-part').then((m) => m.EarlyPart),
    () => this.year()?.inPreparation === true && !this.admin(),
  );
  protected readonly earlyInputs = computed(() => ({
    yearId: this.year()?.id ?? '',
    yearName: this.year()?.name ?? '',
    entries: (this.state()?.dates ?? [])
      .filter((d) => !d.draft)
      .map((d) => {
        const days = daysText(this.i18n, d);
        return { id: d.id, about: `${days}: ${d.title}`, line: `${d.title}, ${days}` };
      }),
  }));
  private readonly today = computed(() => order(this.session.me()?.today));
  /** Every level is at every site: the school says for each date where it holds. */
  protected readonly pairs = computed(() =>
    (this.state()?.sites ?? []).flatMap((s) => this.state()!.levels.map((l) => ({ siteId: s.id, levelId: l.id }))),
  );
  protected readonly drafts = computed(() => this.state()?.dates.filter((d) => d.draft) ?? []);
  private readonly chosen = computed(
    () =>
      this.state()?.dates.filter(
        (d) => this.family() || (holdsFor(d.places, this.choice()) && (!this.onlyMine() || this.isMine(d))),
      ) ?? [],
  );
  private readonly isMine = (d: SchoolDate) => d.team.some((m) => m.userId === this.session.me()?.userId);
  private readonly isOver = (d: SchoolDate) => order(d.lastDay) < this.today();
  protected readonly overCount = computed(() => (this.year()?.over ? 0 : this.chosen().filter(this.isOver).length));
  protected readonly months = computed<Month[]>(() => {
    const all = this.past() || this.overCount() === 0;
    const months = new Map<string, { name: string; dates: SchoolDate[] }>();
    for (const d of this.chosen()) {
      if (!all && this.isOver(d)) continue;
      const day = d.firstDay!;
      const key = `${day.year}-${day.month}`;
      if (!months.has(key)) months.set(key, { name: monthYear(this.i18n.locale(), day), dates: [] });
      months.get(key)!.dates.push(d);
    }
    return [...months].map(([key, m]) => ({ key, ...m }));
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.session.view();
      this.yearId();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const answer = await this.api.list(this.yearId()).catch((error: unknown) => {
      // The year is not there for her (any more): the dates of today's, which the changed signal loads.
      if (call !== this.latest || !this.yearId() || !(error instanceof GrpcError)) throw error;
      if (error.code !== GrpcStatus.NOT_FOUND) throw error;
      return undefined;
    });
    if (call !== this.latest) return;
    if (!answer) {
      this.draft.set(undefined);
      this.removing.set(undefined);
      return this.yearId.set('');
    }
    this.state.set(answer);
    this.failed.set(false);
  }

  protected kindOf(d: SchoolDate): string {
    return this.state()?.kinds.find((k) => k.id === d.kindId)?.name ?? this.i18n.t('dates.dayOff');
  }

  protected days(d: SchoolDate): string {
    return daysText(this.i18n, d);
  }

  protected moved(d: SchoolDate): string {
    return movedDays(d);
  }

  /** The holiday that a draft of the calendar file changes. */
  protected changes(d: SchoolDate): SchoolDate | undefined {
    return d.replaces ? this.state()?.dates.find((x) => x.id === d.replaces) : undefined;
  }

  protected whenWhere(d: SchoolDate): string {
    return [timeText(this.i18n, d), d.place].filter(Boolean).join(' · ');
  }

  protected where(d: SchoolDate): string {
    if (this.family()) return d.children.join(', ');
    return placesText(this.i18n, d.places, this.state()!.sites, this.state()!.levels);
  }

  protected pickYear(id: string): void {
    this.quiet();
    this.draft.set(undefined);
    this.removing.set(undefined);
    this.yearId.set(id);
  }

  private quiet(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.clear();
  }

  protected add(): void {
    this.open({
      id: '',
      rowVersion: 0n,
      kindId: '',
      title: '',
      firstDay: undefined,
      lastDay: undefined,
      startsAt: '',
      endsAt: '',
      place: '',
      note: '',
      places: [],
      teamOnly: false,
      draft: false,
      dayOff: false,
      children: [],
      movedFrom: undefined,
      movedFromLast: undefined,
      replaces: '',
      outdated: false,
      together: false,
      team: [],
    });
  }

  /** A date like this one on another day, for a second evening of conferences; who is there is said anew. */
  protected another(d: SchoolDate): void {
    this.open({
      ...d,
      id: '',
      rowVersion: 0n,
      firstDay: undefined,
      lastDay: undefined,
      movedFrom: undefined,
      team: [],
    });
  }

  protected open(d: SchoolDate): void {
    this.quiet();
    this.removing.set(undefined);
    this.draft.set(d);
    this.focus('[data-e2e="date.form"] select');
  }

  protected close(saved: string): void {
    const id = this.draft()?.id;
    this.draft.set(undefined);
    this.saved.set(saved);
    if (!saved) this.focus(id ? `[data-id="${id}"] [data-e2e="date.edit"]` : '[data-e2e="dates.add"]');
    void this.load().catch(() => this.failed.set(true));
  }

  protected ask(d: SchoolDate | undefined): void {
    const id = d?.id ?? this.removing()?.id;
    this.quiet();
    this.removing.set(d);
    this.focus(`[data-id="${id}"] [data-e2e="${d ? 'date.remove.cancel' : 'date.remove'}"]`);
  }

  /** Who is there was changed on a date. */
  protected teamChanged({ told, left }: { told: number; left: string }): void {
    this.quiet();
    if (told > 0 || left)
      this.saved.set(((left && this.i18n.t('dates.there.left', { names: left })) + this.told(told)).trim());
    void this.load().catch(() => this.failed.set(true));
  }

  private focus(selector: string): void {
    focusAfterRender(this.injector, this.host, selector);
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  /** "3 Personen haben eine Mitteilung erhalten." after a move or a removal; nothing when nobody had to be told. */
  protected told(n: number): string {
    return n === 0 ? '' : ' ' + this.i18n.t(n === 1 ? 'dates.told.one' : 'dates.told.many', { n });
  }

  /** What the question before a removal says: of a draft and of a school year in preparation nobody hears. */
  protected askKey(d: SchoolDate): I18nKey {
    if (d.draft) return 'dates.remove.draft';
    return this.year()?.inPreparation ? 'dates.remove.quiet' : 'dates.remove.ask';
  }

  protected remove(d: SchoolDate): Promise<void> {
    return this.act(async () => {
      const told = await this.api.remove(d);
      this.removing.set(undefined);
      this.saved.set(this.i18n.t('dates.removed', { title: d.title }) + this.told(told));
    });
  }

  /** Copies one date, or all of the year, into the next school year as drafts. */
  protected copy(d?: SchoolDate): Promise<void> {
    return this.act(async () => {
      const answer = await this.api.copy(this.state()!.yearId, d?.id ?? '');
      const year = this.state()!.years.find((y) => y.id === answer.nextYearId)?.name ?? '';
      const key =
        answer.copied === 0 ? 'dates.copied.none' : answer.copied === 1 ? 'dates.copied.one' : 'dates.copied.many';
      if (!d) this.yearId.set(answer.nextYearId);
      this.saved.set(this.i18n.t(key, { n: answer.copied, year }));
    });
  }

  /** The drafts that are released together: one whose holiday was changed since waits until somebody chooses. */
  protected readonly releasable = computed(() => this.drafts().filter((d) => !d.outdated));

  /** Releases drafts; `over`: also one whose holiday was changed since. */
  protected release(list: readonly SchoolDate[], over = false): Promise<void> {
    return this.act(async () => {
      const { released: n, told } = await this.api.release(
        this.state()!.yearId,
        list.map((d) => d.id),
        over ? list.map((d) => d.id) : [],
      );
      this.saved.set(this.i18n.t(n === 1 ? 'dates.released.one' : 'dates.released.many', { n }) + this.told(told));
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.quiet();
    try {
      await run();
      await this.load();
    } catch (error) {
      console.warn('the dates were not changed', error);
      if (this.stale.refused(error)) return;
      const many =
        error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION && error.message === 'too_many';
      this.problem.set(this.i18n.t(many ? 'dates.error.many' : 'dates.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    await this.stale.reload(() => this.load());
    if (!this.stale.is()) this.removing.set(this.state()?.dates.find((d) => d.id === this.removing()?.id));
  }

  /** The form asks for the date as it is now, after somebody else saved it. */
  protected async again(): Promise<void> {
    const id = this.draft()?.id;
    await this.load();
    this.draft.set(this.state()?.dates.find((d) => d.id === id));
  }

  protected narrowed(places: SchoolPlace): void {
    this.choice.set(places);
  }
}
