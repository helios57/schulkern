import { OwnText } from './own-text';
import { PlanTexts } from './plan-texts';
import { SpecialChoice, SpecialSlot } from '../special/special-slot';
import { TextWeek } from './text-week';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { PlanState } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { longDate } from '../../../core/format/local-date';
import { ChildStanding } from '../../../core/family/child-standing';
import { numericDate } from '../../../core/people/labels';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { chosenChild } from '../../../core/shell/children-event';
import { WayBack } from '../../../core/way-back';
import { SessionStore } from '../../../core/rpc/session.store';
import { CalendarKind } from '../../../../gen/schulkern/account/v1/calendar';
import { CalendarExport } from '../../../core/account/calendar-export';
import { Button } from '../../../ui/button';
import { PrintButton } from '../exports/print-button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { colourOf, date, slotText } from '../teacher/offering-labels';
import { kindName } from '../teacher/labels';
import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { CoachingCard } from '../coaching/coaching-card';
import { coachingFeed, overlappedOfferings, placedIn } from '../coaching/coaching';
import { PlanModel, WEEKDAYS, WindowCard, inOrder, offeringTitle, tenths, weekdayOf } from './plan';
import { SchoolGrids } from './school-grids';
import { MyGoalField } from './my-goal';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { SurveyTodo } from '../surveys/survey-todo';
import { NoFixedBlock, noFixedTenths } from './nofixed-block';
import { PlanApi } from './plan.api';
import { stateKey } from './self-module';
import {
  WEEK_STATE_KEY,
  WeekCell,
  WeekSlot,
  WeekState,
  dayModules,
  defaultEpoch,
  openEpochs,
  openItems,
  runsOn,
  weekLayout,
} from './week';

const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/**
 * *Meine Woche* (board MyWeek, slice 2C.4; UJ-01.S13, UJ-02.E6, UJ-15.S15, UJ-17.S27, S54, E38): the
 * timetable of a student, or of the child a guardian looks at, by time window: modules in the colour of
 * their subject, fixed blocks, free windows and what still waits for a decision, a place or the draw.
 * *Als Nächstes* lists the modules of today that have not started yet; below 900 px the grid is a list by day. An information-only
 * guardian reads only: the planner actions and the tabs *Abschlüsse* and *Auswertung* are gone. Live.
 */
@Component({
  selector: 'sk-my-week-page',
  imports: [
    Button,
    CalendarExport,
    Chip,
    CoachingCard,
    Icon,
    ChildStanding,
    MyGoalField,
    NoFixedBlock,
    PrintButton,
    RouterLink,
    SpecialSlot,
    SurveyTodo,
    OwnText,
    TextWeek,
  ],
  templateUrl: './week.page.html',
  host: { class: 'sk-page' },
  providers: [EvaluationApi, PlanTexts, SpecialChoice],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyWeekPage {
  /** The colour a module carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  /** The built-in label of an offering's kind, for an Art without a label of its own. */
  protected kindText(o: Offering): string {
    return kindName(this.i18n, o.moduleKind);
  }
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(PlanApi);
  /** *Epochenplan als PDF* of the epoch on the screen (slice 2E.5; UJ-15.S31). */
  protected readonly makeWeekPlan = () => this.api.weekPlanPdf(this.epoch()?.id ?? '', this.texts.weekDate());
  /** What the student wrote into her plan, of the week that is shown (issue 426). */
  private readonly texts = inject(PlanTexts);
  private readonly session = inject(SessionStore);
  /** The child's half-days have their own page while the feature schedules is on (milestone 5B; UJ-02.S38). */
  protected readonly halfDays = computed(
    () => this.session.features().includes('schedules') && !!this.child()?.seesTimetable,
  );
  /** The coaching appointments of the child on the screen, or of the student herself (slice 2F.9d; UJ-15.S49). */
  private readonly coachingApi = inject(CoachingAppointmentsApi);
  private readonly coaching = coachingFeed(this.coachingApi, () => {
    const epochId = this.model()?.grid.epoch?.id;
    return epochId ? { studentId: this.api.child(), epochId } : null;
  });
  /** The offerings of the enrolments that an appointment overlaps: their cards carry the mark *Überschneidung*. */
  protected readonly overlapped = computed(() => overlappedOfferings(this.coaching.list()));

  /** The appointments that stand in a cell of a weekday: a module over two windows reaches to its end. */
  protected coachingIn(day: number, c: WeekCell) {
    const end =
      c.span > 1 && c.cell.chosen && c.cell.chosen.endsAt > c.cell.window.endsAt
        ? c.cell.chosen.endsAt
        : c.cell.window.endsAt;
    return placedIn(this.coaching.list(), day, c.cell.window.startsAt, end);
  }

  /** Which week is on the screen: a special day stands in place of the usual one (issue 562). */
  protected readonly special = inject(SpecialChoice);

  protected readonly days = WEEKDAYS;
  protected readonly model = signal<PlanModel | undefined>(undefined);
  protected readonly epochs = signal<readonly Epoch[]>([]);
  protected readonly failed = signal(false);
  protected readonly coach = signal('');
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  /** The number of the epoch in the address, 0 for none. */
  private wanted: number;
  /** The epoch on the screen: the one the person picked, else the running one. */
  private readonly picked = signal('');
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  /** The calendar of the section *Kalender exportieren*: a guardian's is the family's, a student's her own (slice 2E.2). */
  protected readonly calendarKind = computed(() =>
    this.api.children().length > 0 ? CalendarKind.CALENDAR_KIND_FAMILY : CalendarKind.CALENDAR_KIND_STUDENT,
  );
  protected readonly epoch = computed(() => this.model()?.grid.epoch);
  private readonly schoolGrids = inject(SchoolGrids);
  /** *Zeitraster: Mittelstufe Spielhausen*, from two grids on. */
  protected readonly gridCaption = computed(() => {
    const name = this.model()?.grid.gridName ?? '';
    return name && this.schoolGrids.many() ? this.i18n.t('plan.grid.caption', { name }) : '';
  });
  protected readonly choices = computed(() => openEpochs(this.epochs()));
  protected readonly kidDay = numericDate;
  /** The child a guardian looks at, with the link she has to her. */
  protected readonly child = computed(() => this.api.children().find((c) => c.studentId === this.api.child()));
  /** A guardian who may only read (*Nur Information*) sees no planner actions and no tabs (UJ-17.S54). */
  protected readonly full = computed(() => !this.child()?.infoOnly);
  /** The feature health is on and the child is in her custody, or it is the student's own week: the page leads to *Gesundheit und Notfall* (UJ-06.S1, S61). */
  protected readonly health = computed(
    () =>
      (!!this.child()?.custody || this.session.view() === Role.ROLE_STUDENT_OS) &&
      this.session.features().includes('health'),
  );
  /** The caller may change the plan (the rule of the student's level, issue 423): only then the page leads on to the planner. */
  protected readonly canPlan = signal(false);
  protected readonly title = computed(() =>
    this.child()
      ? this.i18n.t('plan.week.title.child', { first: this.child()!.firstName })
      : this.i18n.t('plan.week.title'),
  );
  protected readonly over = computed(() => {
    const e = this.epoch();
    return e
      ? this.i18n.t('plan.over.epoch', {
          n: e.number,
          from: date(e.dates?.firstDay, false),
          to: date(e.dates?.lastDay, true),
        })
      : '';
  });
  /** "Abschlusswoche 14.–18.12." */
  protected readonly closing = computed(() => {
    const d = this.epoch()?.dates;
    if (!d?.closingFirstDay || !d.closingLastDay) return '';
    const from = date(d.closingFirstDay, false);
    const to = date(d.closingLastDay, false);
    const short = d.closingFirstDay.month === d.closingLastDay.month ? `${from.slice(0, 3)}–${to}` : `${from}–${to}`;
    return this.i18n.t('plan.over.closing', { range: short });
  });
  protected readonly stateChip = computed(() => {
    const p = this.model()?.plan;
    if (p?.state === PlanState.PLAN_STATE_CONFIRMED)
      return {
        tone: 'ok' as const,
        icon: 'check' as const,
        text: this.i18n.t('plan.week.confirmed', { coach: this.coach() }),
      };
    if (p?.state === PlanState.PLAN_STATE_SUBMITTED)
      return { tone: 'accent' as const, icon: 'clock' as const, text: this.i18n.t('plan.week.submitted') };
    return { tone: 'primary' as const, icon: 'edit' as const, text: this.i18n.t('plan.week.draft') };
  });
  protected readonly summary = computed(() => {
    const m = this.model();
    if (!m) return '';
    const text = this.i18n.t(m.modules === 1 ? 'plan.week.summary.one' : 'plan.week.summary.many', {
      n: m.modules,
      ws: tenths(m.plan.totalTenths, this.decimal()),
    });
    const free = noFixedTenths(m);
    return free > 0 ? `${text}${this.i18n.t('plan.nofixedWs.more', { n: tenths(free, this.decimal()) })}` : text;
  });
  protected readonly today = computed(() => {
    const d = this.session.me()?.today;
    return d ? longDate(d, this.i18n.locale()) : '';
  });
  /** Today's confirmed modules that have not started yet, only for the epoch that runs today (*Als Nächstes*). */
  protected readonly next = computed(() => {
    const m = this.model();
    const d = this.session.me()?.today;
    const wd = d ? weekdayOf(d.year, d.month, d.day) : 0;
    if (!m || !wd || !runsOn(m.grid.epoch, d)) return [];
    // What a special day of others changes today: dropped is not next, and whoever stands in is named (issue 562).
    const changed = this.special
      .changes()
      .filter((x) => x.date?.year === d?.year && x.date?.month === d?.month && x.date?.day === d?.day);
    const own = dayModules(m, wd)
      .map((o) => ({ o, change: changed.find((x) => x.lessonId === o.id) }))
      .filter(({ change }) => !change || change.substituteName)
      .map(({ o, change }) => ({
        key: o.id,
        title: offeringTitle(o),
        time: o.startsAt,
        meta: [this.meta(o, true), change ? this.i18n.t('plan.week.substitute', { name: change.substituteName }) : '']
          .filter(Boolean)
          .join(' · '),
      }));
    // An approved self module with a window today (slice 2D.1).
    const selfs = m.selfModules
      .filter((s) => s.fields?.weekday === wd)
      .map((s) => ({
        key: s.id,
        title: s.fields?.title ?? '',
        time: s.startsAt,
        meta: [this.i18n.t('plan.until', { time: s.endsAt }), this.i18n.t('plan.self.tag')].join(' · '),
      }));
    // Only what has not started yet: the grid carries the time of day on the server's clock (UJ-15.S16).
    return [...own, ...selfs]
      .filter((x) => !m.grid.now || x.time >= m.grid.now)
      .sort((a, b) => a.time.localeCompare(b.time));
  });
  protected readonly runningToday = computed(() => runsOn(this.epoch(), this.session.me()?.today));
  protected readonly nothingToday = computed(() =>
    this.child()
      ? this.i18n.t('plan.week.today.none.child', { first: this.child()!.firstName })
      : this.i18n.t('plan.week.today.none'),
  );
  protected readonly open = computed(() => {
    const m = this.model();
    if (!m) return [];
    const items = openItems(m).map(({ offering, enrolment, state }) => ({
      id: enrolment.id,
      state,
      title: offeringTitle(offering),
      meta: [
        slotText(this.i18n, offering),
        ...(state === 'waitlisted' && enrolment.waitlistPosition > 0
          ? [this.i18n.t('plan.week.position', { n: enrolment.waitlistPosition })]
          : []),
      ].join(' · '),
      chip: this.i18n.t(state === 'pending' ? 'plan.waiting' : WEEK_STATE_KEY[state]),
    }));
    // A self module the coach has not approved yet (slice 2D.1): proposed, or sent back for a revision.
    const selfs = m.selfPending.map((s) => ({
      id: s.id,
      state: 'self' as const,
      title: s.fields?.title ?? '',
      meta: this.selfMeta(s),
      chip: this.i18n.t(stateKey(s)),
    }));
    return [...items, ...selfs];
  });

  private readonly evaluation = inject(EvaluationApi);
  /** False for a student on a feedback level, who has no *Abschlüsse* (slice 2F.12; REQ-CUST-ACAD-051). */
  protected readonly hasCompletions = signal(true);

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('myWeek.epoch', this.picked);
    // A link to the week of a child (*Zur Woche von Leo*) opens with that child.
    const query = this.route.snapshot.queryParamMap;
    const student = query.get('student') ?? '';
    if (student) this.api.child.set(student);
    this.wanted = Number(query.get('epoch') ?? 0);
    this.texts.follow(
      () => {
        const epochId = this.model()?.grid.epoch?.id;
        return epochId ? { studentId: this.api.child(), epochId } : null;
      },
      () => this.api.changes(),
    );
    effect(() => {
      this.api.changes();
      // An appointment may need, or leave, an extra window of the week.
      this.coachingApi.appointments();
      untracked(() => void this.load());
    });
    effect(() => {
      this.evaluation.changes();
      const child = this.api.child();
      // A guardian is asked about once it is known which child the page is of; a student asks for herself without one.
      if (!child && this.session.view() === Role.ROLE_GUARDIAN) return;
      if (this.full()) untracked(() => void this.loadEvaluation(child));
    });
  }

  private async loadEvaluation(child: string): Promise<void> {
    try {
      const has = await this.evaluation.hasCompletions(child);
      if (child === this.api.child()) this.hasCompletions.set(has);
    } catch (e) {
      console.warn('the evaluation did not load', e);
    }
  }

  /** Counts the loads: only the answer of the last one is shown, so never the week of the epoch or the child she left. */
  private loads = 0;

  /** The week of this child is not for this guardian: she only collects her, or the school tells by phone where she is (slice 9B.2). */
  protected readonly noWeek = computed(() => !!this.child() && !this.child()!.seesTimetable);

  private async load(): Promise<void> {
    const mine = ++this.loads;
    try {
      await this.api.ensureChildren();
      if (mine !== this.loads) return;
      if (this.noWeek()) {
        this.model.set(undefined);
        this.failed.set(false);
        return;
      }
      let grid = await this.api.grid(this.picked() || this.model()?.grid.epoch?.id || '');
      if (mine !== this.loads) return;
      this.epochs.set(grid.epochs);
      // The first look opens on the running epoch.
      if (!this.picked() && !this.model()) {
        // A notice about the plan of an epoch opens it.
        const start = openEpochs(grid.epochs).find((e) => e.number === this.wanted) ?? defaultEpoch(grid.epochs);
        if (start && start.id !== grid.epoch?.id) grid = await this.api.grid(start.id);
      }
      const answer = await this.api.plan(grid.epoch?.id ?? '');
      if (mine !== this.loads) return;
      this.coach.set(answer.coachName);
      this.canPlan.set(answer.canAct);
      if (answer.plan) this.model.set(new PlanModel(grid, answer.plan));
      this.failed.set(false);
    } catch (e) {
      if (mine !== this.loads) return;
      console.warn('my week did not load', e);
      this.failed.set(true);
    }
  }

  protected pickEpoch(id: string): void {
    if (id === this.epoch()?.id) return;
    this.picked.set(id);
    this.model.set(undefined);
    void this.load();
  }

  protected selectChild(studentId: string): void {
    if (studentId === this.api.child()) return;
    this.api.child.set(studentId);
    this.wanted = 0;
    chosenChild(this.router, this.route, studentId);
    this.picked.set('');
    this.model.set(undefined);
    void this.load();
  }

  protected cells(day: number) {
    return this.week()[day - 1] ?? [];
  }

  private readonly week = computed(() => {
    const m = this.model();
    if (!m) return [];
    const list = this.coaching.list();
    return weekLayout(m, (w) => placedIn(list, w.weekday, w.startsAt, w.endsAt).length > 0).map((cells, i) =>
      cells.map((c) => ({
        ...c,
        cards: inOrder<WindowCard<WeekSlot>>(c.cell.extra, [
          ...c.slots.map((s) => ({ key: s.offering.id, startsAt: s.offering.startsAt, module: s })),
          ...c.cell.selfs.map((s) => ({ key: s.id, startsAt: s.startsAt, self: s })),
          ...this.coachingIn(i + 1, c).map((a) => ({ key: a.id, startsAt: a.startsAt, talk: a })),
        ]),
      })),
    );
  });

  protected dayName(day: number): string {
    return this.i18n.t(LONG_DAYS[day - 1]);
  }

  protected title0(o: Offering): string {
    return offeringTitle(o);
  }

  protected stateText(state: WeekState): string {
    return state ? this.i18n.t(WEEK_STATE_KEY[state]) : '';
  }

  /** "Thema: Vogelhaus · Werkraum · Lukas Meier", with "bis 15:45" after the topic for *Als Nächstes*. */
  protected meta(o: Offering, until = false): string {
    return [
      ...(o.fields?.topic ? [this.i18n.t('plan.topic', { topic: o.fields.topic })] : []),
      ...(until && o.endsAt ? [this.i18n.t('plan.until', { time: o.endsAt })] : []),
      o.roomName,
      o.teacherNames.join(', '),
    ]
      .filter(Boolean)
      .join(' · ');
  }

  /** "Selbstmodul · 1,5 WS · 11:00–12:00": the line of a self module. */
  protected selfMeta(s: SelfModule): string {
    const ws = this.i18n.t('plan.ws', { n: tenths(s.fields?.workloadTenths ?? 0, this.decimal()) });
    return [
      s.typeLabel || this.i18n.t('plan.self.tag'),
      ws,
      ...(s.fields?.weekday ? [`${s.startsAt}–${s.endsAt}`] : []),
    ].join(' · ');
  }

  protected wsText(o: Offering): string {
    return o.workloadTenths > 0 ? this.i18n.t('plan.ws', { n: tenths(o.workloadTenths, this.decimal()) }) : '';
  }
}
