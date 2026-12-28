import { SpecialChoice, SpecialSlot } from '../special/special-slot';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { CalendarKind } from '../../../../gen/schulkern/account/v1/calendar';
import { StudentOption } from '../../../../gen/schulkern/epochs/v1/catalog';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { GetTeacherWeekResponse } from '../../../../gen/schulkern/epochs/v1/teacher';
import { CalendarExport } from '../../../core/account/calendar-export';
import { longDate } from '../../../core/format/local-date';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { value } from '../../../core/people/labels';
import { ReportSlot } from '../../../core/people/report-slot';
import { SessionStore } from '../../../core/rpc/session.store';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { OverrideRequest, OwnerRole } from '../../../../gen/schulkern/core/v1/override';
import { RequestsApi } from '../../../core/requests/requests.api';
import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { CoachingCard } from '../coaching/coaching-card';
import { coachingFeed } from '../coaching/coaching';
import { DecisionCard } from '../decide/decision-card';
import { DecisionList } from '../decide/decisions';
import { WEEKDAYS, isOwnTime, offeringTitle, tenths } from '../plan/plan';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { colourOf, date, slotText } from './offering-labels';
import { kindName } from './labels';
import { TeacherApi } from './teacher.api';
import { peopleText, weekCells } from './week';

const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/**
 * The teacher's start page (board TeacherWeek, slice 2C.2; UJ-16.S1, S8): her offerings and coachees of
 * the epoch, what waits for her (plans to confirm, enrolments to decide, with the decision cards), the
 * timetable by time window and the list of her offerings. Live. *Epochenplan ansehen* finds any student by name and
 * opens her week plan read-only (slice 2D.9; UJ-16.S31).
 */
@Component({
  selector: 'sk-teacher-week-page',
  imports: [CalendarExport, Chip, CoachingCard, DecisionCard, Icon, ReportSlot, RouterLink, SpecialSlot],
  providers: [SpecialChoice],
  templateUrl: './week.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeacherWeekPage {
  /** The colour an offering carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  /** The built-in label of an offering's kind, for an Art without a label of its own. */
  protected kindText(o: Offering): string {
    return kindName(this.i18n, o.moduleKind);
  }
  /** Which week is on the screen: a special day stands in place of the usual one (issue 562). */
  protected readonly special = inject(SpecialChoice);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TeacherApi);
  private readonly requests = inject(RequestsApi);
  /** The open requests the teacher owns (slice 2D.4; UJ-16.S24). */
  private readonly openRequests = signal<OverrideRequest[]>([]);
  private readonly session = inject(SessionStore);
  /** Her own coaching appointments (slice 2F.9d; UJ-16.S56): the cards of *Start*. */
  private readonly coachingApi = inject(CoachingAppointmentsApi);
  private readonly coaching = coachingFeed(this.coachingApi, () => {
    const userId = this.session.me()?.userId;
    const epochId = this.week()?.epoch?.id;
    return userId && epochId ? { coachUserId: userId, epochId } : null;
  });

  protected readonly value = value;
  protected readonly days = WEEKDAYS;
  /** The section *Kalender exportieren* holds the teacher's own calendar (slice 2E.2). */
  protected readonly calendarKind = CalendarKind.CALENDAR_KIND_TEACHER;
  protected readonly week = signal<GetTeacherWeekResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly decisions = new DecisionList();
  /** *Epochenplan ansehen*: the text typed and the students it finds. */
  protected readonly query = signal('');
  protected readonly hits = signal<StudentOption[]>([]);
  /** The search did not answer; shown instead of «nobody found». */
  protected readonly findFailed = signal(false);
  /** The grid the teacher switched to; empty until she does (the server draws the one most of her offerings use). */
  protected readonly chosenGrid = signal('');
  private asked = 0;
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  protected readonly today = computed(() => {
    const today = this.session.me()?.today;
    return today ? longDate(today, this.i18n.locale()) : '';
  });
  protected readonly over = computed(() => {
    const e = this.week()?.epoch;
    return e
      ? this.i18n.t('epochs.week.over', {
          n: e.number,
          from: date(e.dates?.firstDay, false),
          to: date(e.dates?.lastDay, true),
        })
      : '';
  });
  protected readonly offerings = computed(() => this.week()?.offerings ?? []);
  protected readonly counts = computed(() => {
    const n = this.offerings().length;
    const c = this.week()?.coachees ?? 0;
    return {
      offerings: this.i18n.t(n === 1 ? 'epochs.week.offerings.one' : 'epochs.week.offerings.many', { n }),
      coachees: this.i18n.t(c === 1 ? 'epochs.week.coachees.one' : 'epochs.week.coachees.many', { n: c }),
    };
  });
  /** *Zu erledigen*: the plans to confirm and the enrolments waiting for a decision. */
  protected readonly todos = computed(() => {
    const out: {
      key: string;
      e2e: string;
      n: number;
      title: string;
      sub: string;
      link: string;
      query?: Record<string, string>;
    }[] = [];
    const all = this.week()?.plansToConfirm ?? [];
    const plans = all.filter((p) => !p.deputyFor);
    if (plans.length > 0)
      out.push({
        key: 'plans',
        e2e: 'plans',
        n: plans.length,
        title: this.i18n.t(plans.length === 1 ? 'epochs.week.todo.plans.one' : 'epochs.week.todo.plans.many', {
          n: plans.length,
        }),
        sub: plans.map((p) => p.name).join(', '),
        link: '/coachees',
      });
    // The plans of the coachees of a coach she stands in for (slice 2D.19): one row per coach, *Vertretung für …*.
    const coaches = [...new Set(all.filter((p) => p.deputyFor).map((p) => p.deputyFor))];
    for (const coach of coaches) {
      const held = all.filter((p) => p.deputyFor === coach);
      out.push({
        key: `deputy-${coach}`,
        e2e: 'deputy',
        n: held.length,
        title: this.i18n.t('epochs.week.todo.deputyPlans', { names: held.map((p) => p.name).join(', ') }),
        sub: this.i18n.t('epochs.week.deputyFor', { coach }),
        link: '/coachees',
      });
    }
    // The requests to the owner of a rule (slice 2D.4): a place over the maximum of her offering, a removal after the window
    // of her coachee; each leads to where she decides it.
    for (const role of [OwnerRole.OWNER_ROLE_TEACHER, OwnerRole.OWNER_ROLE_COACH]) {
      const mine = this.openRequests().filter((r) => r.ownerRole === role);
      if (mine.length === 0) continue;
      out.push({
        key: `requests-${role}`,
        e2e: 'requests',
        n: mine.length,
        title: this.i18n.t(mine.length === 1 ? 'requests.todo.one' : 'requests.todo.other', { n: mine.length }),
        sub: '',
        link: role === OwnerRole.OWNER_ROLE_TEACHER ? `/modules/offering/${mine[0].targetId}` : '/coachees',
      });
    }
    const waiting = this.decisions.waiting();
    if (waiting > 0)
      out.push({
        key: 'decisions',
        e2e: 'decisions',
        n: waiting,
        title: this.i18n.t(waiting === 1 ? 'epochs.week.todo.decisions.one' : 'epochs.week.todo.decisions.many', {
          n: waiting,
        }),
        sub: '',
        link: '',
      });
    // The completions of an offering whose closing week has begun (slice 2F.2; UJ-16.S11): one row for each, leading to its tab.
    for (const c of this.week()?.completionsToRecord ?? [])
      out.push({
        key: `cmp-${c.offeringId}`,
        e2e: 'completions',
        n: c.open,
        title: this.i18n.t('epochs.week.todo.completions'),
        sub: this.i18n.t('epochs.week.todo.completions.sub', { title: c.title, n: c.open }),
        link: `/modules/offering/${c.offeringId}`,
        query: { tab: 'completion' },
      });
    // What a teacher marked *Bitte abmelden* in her coachees (slice 2F.9; UJ-16.S50): one row, *Abmelden (n)*, to the first plan.
    const removals = this.week()?.removalsToDo ?? [];
    if (removals.length > 0)
      out.push({
        key: 'removals',
        e2e: 'removals',
        n: removals.length,
        title: this.i18n.t('epochs.week.todo.removals', { n: removals.length }),
        sub: this.i18n.t('epochs.week.todo.removals.sub', {
          names: [...new Set(removals.map((r) => r.name))].join(', '),
        }),
        link: '/coachees',
        query: { student: removals[0].studentId, epoch: removals[0].epochId },
      });
    // A self-module proposal waits for the coach (slice 2D.1; UJ-02.S3): one row for each, with the way to its review.
    for (const p of this.week()?.selfModules ?? [])
      out.push({
        key: `self-${p.selfModule?.id}`,
        e2e: 'self',
        n: 1,
        title: this.i18n.t('epochs.week.todo.self'),
        sub: [
          p.studentName,
          p.selfModule?.fields?.title ?? '',
          this.i18n.t('plan.ws', { n: tenths(p.selfModule?.fields?.workloadTenths ?? 0, this.decimal()) }),
        ].join(' · '),
        link: `/coachees/self-modules/${p.selfModule?.id}`,
      });
    return out;
  });
  protected readonly rows = computed(() =>
    this.offerings().map((o) => ({
      o,
      title: offeringTitle(o),
      when: slotText(this.i18n, o),
      ws: o.workloadTenths > 0 ? this.i18n.t('plan.ws', { n: tenths(o.workloadTenths, this.decimal()) }) : '–',
      people: peopleText(o, this.i18n),
    })),
  );

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('week.grid', this.chosenGrid);
    effect(() => {
      this.api.changes();
      // An appointment may need, or leave, an extra window of the week.
      this.coachingApi.appointments();
      void untracked(() => this.load());
    });
    effect(() => {
      this.requests.changes();
      untracked(() =>
        this.requests.list().then(
          (open) => this.openRequests.set(open),
          (error: unknown) => console.warn('the requests did not load', error),
        ),
      );
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      const week = await this.api.week(this.week()?.epoch?.id ?? '', this.chosenGrid());
      this.week.set(week);
      this.decisions.merge(week.pending);
      this.failed.set(false);
    } catch (e) {
      console.warn('the teacher week did not load', e);
      this.failed.set(true);
    }
  }

  private readonly windows = computed(() => [...(this.week()?.windows ?? []), ...(this.week()?.extraWindows ?? [])]);

  protected cells(day: number) {
    return weekCells(this.windows(), this.offerings(), day, this.coaching.list());
  }

  /** The block *Ohne feste Zeit* above the timetable (REQ-CUST-ACAD-053): her offerings that hold no time window. */
  protected readonly noFixed = computed(() => this.rows().filter((r) => r.o.fields?.noFixedTime));

  /** Where a coaching card leads: the first student's plan in *Coachees* with the appointment open (UJ-16.S72). */
  protected coachingLink(a: CoachingAppointment): Record<string, string> {
    return { student: a.studentIds[0] ?? '', epoch: this.week()?.epoch?.id ?? '', appointment: a.id };
  }

  /** *Zeitraster*: draws another grid of the school. */
  protected async pickGrid(id: string): Promise<void> {
    this.chosenGrid.set(id);
    await this.load();
  }

  protected dayName(day: number): string {
    return this.i18n.t(LONG_DAYS[day - 1]);
  }

  protected title(o: Offering): string {
    return offeringTitle(o);
  }

  protected meta(o: Offering): string {
    return [
      isOwnTime(o) ? `${o.startsAt}–${o.endsAt}` : '',
      // Without a time only the grid tells the cards of one module apart.
      o.fields?.noFixedTime && (this.week()?.grids.length ?? 0) > 1 ? o.gridName : '',
      o.roomName,
      (o.fields?.maxParticipants ?? 0) > 0
        ? peopleText(o, this.i18n)
        : this.i18n.t('epochs.week.people.n', { n: o.enrolled }),
    ]
      .filter(Boolean)
      .join(' · ');
  }

  /** Keeps the decided card on the page. */
  protected decided(item: Parameters<DecisionList['decided']>[0]): void {
    this.decisions.decided(item);
  }

  /** Looks the typed text up; an answer to an older text is dropped. */
  protected async find(e: Event): Promise<void> {
    const text = (e.target as HTMLInputElement).value;
    this.query.set(text);
    const ask = ++this.asked;
    this.findFailed.set(false);
    if (!text.trim()) {
      this.hits.set([]);
      return;
    }
    try {
      const found = await this.api.findStudents(text);
      if (ask === this.asked) this.hits.set(found);
    } catch (err) {
      console.warn('the search did not answer', err);
      if (ask === this.asked) {
        this.hits.set([]);
        this.findFailed.set(true);
      }
    }
  }
}
