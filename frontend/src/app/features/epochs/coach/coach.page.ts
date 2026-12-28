import { SpecialChoice, SpecialSlot } from '../special/special-slot';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { OwnText } from '../plan/own-text';
import { PlanTexts } from '../plan/plan-texts';
import { TextWeek } from '../plan/text-week';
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
import { focusAfterRender } from '../../../core/focus';
import { NgTemplateOutlet } from '@angular/common';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  Coachee,
  DeputyCoachees,
  EpochChoice,
  GetCoacheePlanResponse,
  ListCoacheesResponse,
} from '../../../../gen/schulkern/epochs/v1/coach';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Enrolment, EnrolmentStatus, PlanState } from '../../../../gen/schulkern/epochs/v1/plans';
import { injectOwnNavigation } from '../../../core/own-navigation';
import { OwnDeputies } from '../../../core/people/own-deputies';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { PrintButton } from '../exports/print-button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { StudentLevelPanel } from '../../../core/people/student-level';
import { GridUnlockPanel } from '../plan/grid-unlock';
import { GridUnlockSeveralPanel, UnlockStudent } from '../plan/grid-unlock-several';
import { DAYS, artLabel, colourOf, date } from '../teacher/offering-labels';
import { kindName } from '../teacher/labels';
import { value } from '../../../core/people/labels';
import { SchoolGrids } from '../plan/school-grids';
import {
  Cell,
  PlanModel,
  WEEKDAYS,
  WindowCard,
  gridLines,
  holds,
  inOrder,
  offeringTitle,
  ownTimes,
  rivals,
  tenths,
} from '../plan/plan';
import { NoFixedBlock, noFixedTenths } from '../plan/nofixed-block';
import { DecideApi } from '../decide/decide.api';
import { DecisionCard } from '../decide/decision-card';
import { DecisionList } from '../decide/decisions';
import { formatWs, parseWs } from '../../../core/settings/bands';
import { RequestList } from '../../../core/requests/request-list';
import { RequestsApi } from '../../../core/requests/requests.api';
import { WayBack } from '../../../core/way-back';
import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { CoachingUnplaced } from '../coaching/coaching-unplaced';
import { CoachingCard } from '../coaching/coaching-card';
import { CoachingSection } from '../coaching/coaching-section';
import { coachingFeed, overlappedOfferings, placedIn } from '../coaching/coaching';
import { CoachingForm } from '../coaching/coaching-form';
import { HalfDaysHint } from '../plan/half-days-hint';
import { CoachApi } from './coach.api';
import { CompletionProgressCard } from './completion-progress';
import { PlanNotes } from './plan-notes';
import { SeriesRemoval } from './series-removal';
import { StudentFeedbackCard } from './student-feedback';
import {
  RowState,
  bandLabel,
  bandText,
  counts,
  freeWindows,
  initials,
  notYet,
  canRemove,
  planOrRead,
  rowState,
  standing,
  yearLabel,
} from './coach';

/** The long names of the weekdays 1–5 (the plan dictionary). */
const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/**
 * The coach's plans (board CoachPlans, slice 2C.1; UJ-16.S2, S3, S4, E4): the coachees with the state of
 * their plan and the workload against the band, and one plan as a week with the actions *Plan bestätigen*
 * (pinned; below the school's minimum only with a reason), *Zurückgeben* with a note and the band of the
 * school's three. On a phone the list and the plan are two views with *Alle Coachees* between them. Live.
 *
 * Slice 2D.9 (UJ-16.S30, S31, E21, E22; REQ-CUST-ACAD-040, -041): the epoch choice lists every epoch of every
 * school year; the chosen epoch and student stay in the address. A plan of an earlier school year, and the plan
 * of a student the teacher does not coach (*Epochenplan ansehen*, *Epochenplan*), show read-only: the same view
 * without actions, one day at a time with the day tabs on a phone.
 */
@Component({
  selector: 'sk-coach-page',
  imports: [
    Button,
    Chip,
    CoachingCard,
    CoachingForm,
    CoachingSection,
    CoachingUnplaced,
    CompletionProgressCard,
    DecisionCard,
    Field,
    GridUnlockPanel,
    GridUnlockSeveralPanel,
    HalfDaysHint,
    Icon,
    Input,
    NgTemplateOutlet,
    NoFixedBlock,
    OwnDeputies,
    OwnText,
    PeopleSearch,
    PlanNotes,
    PrintButton,
    RequestList,
    RouterLink,
    SeriesRemoval,
    SpecialSlot,
    StudentFeedbackCard,
    StudentLevelPanel,
    TextWeek,
  ],
  templateUrl: './coach.page.html',
  host: { class: 'sk-page' },
  providers: [PlanTexts, SpecialChoice],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachPage {
  /** Which week is on the screen: a special day stands in place of the usual one (issue 562). */
  protected readonly special = inject(SpecialChoice);
  /** The colour a choice carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  /** The built-in label of an offering's kind, for an Art without a label of its own. */
  protected kindText(o: Offering): string {
    return kindName(this.i18n, o.moduleKind);
  }
  protected readonly i18n = inject(I18n);
  protected readonly value = value;
  /** *Wochenübersicht als PDF* of the epoch on the screen and *Epochenplan als PDF* of the coachee on the screen (slice 2E.5). */
  protected readonly makeOverview = () =>
    this.api.weekOverviewPdf(
      this.list()?.epoch?.id ?? this.epochId(),
      '',
      this.search.printed(this.found().map((c) => c.studentId)),
    );
  protected readonly makeWeekPlan = () =>
    this.api.weekPlanPdf(this.selected(), this.planEpoch(), this.texts.weekDate());
  /** The epoch of the plan on the page, or of the one that is on its way: the list beside it may still be the one of the epoch before. */
  protected readonly planEpoch = computed((): string => this.detail()?.grid?.epoch?.id ?? this.epochId());
  /** What the coachee wrote into her plan, of the week that is shown (issue 426). */
  private readonly texts = inject(PlanTexts);
  private readonly api = inject(CoachApi);
  /** The coaching appointments of the selected child (slice 2F.9d): the cards of the week and the list below the notes. */
  private readonly coachingApi = inject(CoachingAppointmentsApi);
  private readonly wayBack = inject(WayBack);
  protected readonly coaching = coachingFeed(this.coachingApi, () => {
    const studentId = this.selected();
    return studentId ? { studentId, epochId: this.planEpoch() } : null;
  });
  /** The offerings of the child's enrolments that an appointment overlaps: their cards carry the mark *Überschneidung*. */
  protected readonly overlapped = computed(() => overlappedOfferings(this.coaching.list()));
  private readonly decide = inject(DecideApi);
  private readonly requests = inject(RequestsApi);
  /** The open requests to the coach per student (slice 2D.4): *1 Anfrage offen* in the list. */
  private readonly asked = signal<ReadonlyMap<string, number>>(new Map());
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly go = injectOwnNavigation();
  private readonly route = inject(ActivatedRoute);
  /** The epoch named in the address (`?epoch=`): the epoch choice writes it, so a reload keeps it. */
  protected readonly epochId = signal(this.route.snapshot.queryParamMap.get('epoch') ?? '');
  /** A student named in the address (`?student=`, the link of a decision notice, *Epochenplan*) opens her plan at once. */
  private readonly studentParam = this.route.snapshot.queryParamMap.get('student') ?? '';
  /** An appointment named in the address (`?appointment=`, a card *Coaching* of the coach's own week): its form opens (UJ-16.S72). */
  protected readonly appointmentParam = signal(this.route.snapshot.queryParamMap.get('appointment') ?? '');

  /** The form of the appointment opened: it opens once, not again with another child, a new load or a reload. */
  protected appointmentOpened(): void {
    this.appointmentParam.set('');
    this.address();
  }

  /** She opened the appointment from the timetable of *Start*: it is there again, where she left it (UJ-16.S92). */
  protected backToWeek(): void {
    this.wayBack.back('/');
  }

  /** The enrolments of the open plan that wait for her decision, and the ones she decided here (slice 2C.2). */
  protected readonly waitingList = new DecisionList();

  protected readonly days = WEEKDAYS;

  /** The appointments of the child that stand in a window of a weekday. */
  protected coachingIn(day: number, w: { startsAt: string; endsAt: string }) {
    return placedIn(this.coaching.list(), day, w.startsAt, w.endsAt);
  }
  protected readonly list = signal<ListCoacheesResponse | undefined>(undefined);
  protected readonly selected = signal(this.studentParam);
  protected readonly detail = signal<GetCoacheePlanResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  /** What the last action did, as a key of the status line. */
  protected readonly done = signal<I18nKey | ''>('');
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly note = signal('');
  protected readonly noteMissing = signal(false);
  /** The weekday the read-only view shows on a phone (the day tabs). */
  protected readonly tab = signal(1);
  protected readonly search = new ListSearch();

  protected readonly state = PlanState;
  protected readonly en = EnrolmentStatus;
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));
  protected readonly all = computed(() => this.list()?.coachees ?? []);
  /** *ohne Coaching*: only the coachees whose grid takes coaching appointments and who have none yet (slice 2F.9e). */
  protected readonly withoutCoaching = signal(false);
  protected readonly missing = computed(() => this.all().filter((c) => c.coachingMissing).length);
  /** The coachees the list shows: the filter *ohne Coaching* applies, but a ticked one stays in sight while *Auswählen* is on. */
  protected readonly coachees = computed(() => {
    const found = new Set(this.found().map((c) => c.studentId));
    return this.all().filter(
      (c) => this.ticked(c) || (found.has(c.studentId) && (!this.withoutCoaching() || c.coachingMissing)),
    );
  });
  private readonly found = computed(() => this.search.find(this.all(), (c) => [c.name, c.className]));
  /** The coaches she stands in for today with their coachees (slice 2D.19): *In Stellvertretung für … · bis …*. */
  protected readonly deputyFor = computed(() => this.list()?.deputyFor ?? []);
  private readonly foundOfDeputies = computed(() =>
    this.deputyFor().map((d) => ({ d, coachees: this.search.find(d.coachees, (c) => [c.name, c.className]) })),
  );
  /** The lists of the deputies: as in her own, a ticked coachee stays in sight while *Auswählen* is on. */
  protected readonly shownDeputies = computed(() =>
    this.foundOfDeputies()
      .map(({ d, coachees }) => ({ ...d, coachees: d.coachees.filter((c) => coachees.includes(c) || this.ticked(c)) }))
      .filter((d) => d.coachees.length > 0 || !this.search.on()),
  );
  private readonly ticked = (c: Coachee) => this.selecting() && this.picked().has(c.studentId);
  private readonly size = (own: readonly unknown[], others: readonly { coachees: readonly unknown[] }[]) =>
    others.reduce((n, d) => n + d.coachees.length, own.length);
  /** The search finds none of her own coachees: the overview, which holds these, would be empty. */
  protected readonly nobodyOfHers = computed(() => this.search.on() && this.found().length === 0);
  protected readonly shown = computed(() => this.size(this.found(), this.foundOfDeputies()));
  protected readonly of = computed(() => this.size(this.all(), this.deputyFor()));
  protected readonly epochs = computed(() => this.list()?.epochs ?? []);
  /** True while the open plan is the coach's view (GetCoacheePlan), also read-only for a past school year; false for a teacher who only reads. */
  protected readonly asCoach = signal(false);
  /** The plan takes no action: an earlier school year, or a student the caller does not coach. */
  protected readonly readOnly = computed(() => !!this.detail()?.readOnly);
  /** The epoch of the list has not opened its window yet: *Noch kein Plan*. */
  protected readonly notYet = computed(() => notYet(this.list()?.epoch));
  protected readonly counts = computed(() => counts([...this.found()]));
  /** *Auswählen*: the coachees carry a box, and the chosen ones get another level unlocked in one step (slice 2D.18). */
  protected readonly selecting = signal(false);
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly unlocking = signal(false);
  /** The coachees ticked, in the order of the lists: her own, then those of the coaches she stands in for; each with her coach
   * (empty for the caller). */
  private readonly pickedCoachees = computed(() =>
    [
      ...this.all().map((c) => ({ c, coach: '' })),
      ...this.deputyFor().flatMap((d) => d.coachees.map((c) => ({ c, coach: d.coachUserId }))),
    ].filter((x) => this.picked().has(x.c.studentId)),
  );
  protected readonly pickedStudents = computed<UnlockStudent[]>(() =>
    this.pickedCoachees().map(({ c }) => ({ id: c.studentId, name: c.name, className: c.className })),
  );
  /** Unlocking is for the current school year only. */
  protected readonly canSelect = computed(() => {
    const id = this.list()?.epoch?.id;
    const some = this.all().length > 0 || this.deputyFor().some((d) => d.coachees.length > 0);
    return some && !!this.epochs().find((c) => c.epoch?.id === id)?.currentYear;
  });
  protected readonly over = computed(() => {
    const e = this.list()?.epoch;
    return e
      ? this.i18n.t('epochs.coach.over', {
          n: e.number,
          from: date(e.dates?.firstDay, false),
          to: date(e.dates?.lastDay, true),
        })
      : '';
  });
  protected readonly model = computed(() => {
    const d = this.detail();
    return d?.grid && d.plan ? new PlanModel(d.grid, d.plan) : undefined;
  });
  /** The cells of the child's week by weekday with their line of the grid; an extra window only when it holds something. */
  private readonly week = computed(() => {
    const m = this.model();
    if (!m) return [];
    const days = WEEKDAYS.map((day) =>
      m.cells(day).filter((c) => !c.extra || holds(c) || this.coachingIn(day, c.window).length > 0),
    );
    const line = gridLines([...m.grid.windows, ...days.flat().map((c) => c.window)]);
    return days.map((cells) =>
      cells.map((c) => ({
        ...c,
        line: line(c.window),
        cards: inOrder<WindowCard<Cell['held'][number]>>(c.extra, [
          ...c.selfs.map((s) => ({ key: s.id, startsAt: s.startsAt, self: s })),
          ...c.held.map((h) => ({ key: h.enrolment.id, startsAt: h.offering.startsAt, module: h })),
          ...this.coachingIn(c.window.weekday, c.window).map((a) => ({ key: a.id, startsAt: a.startsAt, talk: a })),
        ]),
      })),
    );
  });
  protected cells(day: number) {
    return this.week()[day - 1] ?? [];
  }
  private readonly schoolGrids = inject(SchoolGrids);
  /** *Zeitraster: Mittelstufe Spielhausen* of the child's week, from two grids on. */
  protected readonly gridCaption = computed(() => {
    const name = this.detail()?.grid?.gridName ?? '';
    return name && this.schoolGrids.many() ? this.i18n.t('plan.grid.caption', { name }) : '';
  });
  /** A level changed or reset, or a grid unlocked or taken back: the coachee's plan loads again (the live event of the plan follows). */
  protected async levelSaved(): Promise<void> {
    try {
      await this.loadDetail();
    } catch {
      this.error.set(true);
    }
  }

  protected readonly firstName = computed(() => this.detail()?.firstName ?? '');
  /** The enrolment whose *Ausschreiben* waits for the confirmation (its ID). */
  protected readonly removing = signal('');
  /** The hint after a removal that left the plan below the minimum (WORKLOAD_LOW, slice 2F.8): the removal is done. */
  protected readonly lowHint = signal('');
  /** The request of a teacher (*Bitte abmelden*) on an enrolment of the plan that is open, if there is one (slice 2F.9). */
  protected askedOf(enrolmentId: string) {
    return this.detail()?.removalRequests.find((r) => r.enrolmentId === enrolmentId);
  }

  /** Whether an enrolment of the plan offers its removal (slices 2F.8, 2F.10). */
  protected removable(h: { enrolment: Enrolment; offering: Offering }): boolean {
    return canRemove({
      readOnly: this.readOnly(),
      asCoach: this.asCoach(),
      asked: !!this.askedOf(h.enrolment.id),
      planConfirmed: this.detail()?.plan?.state === PlanState.PLAN_STATE_CONFIRMED,
      trial: h.enrolment.trial,
      wholeYear: !!h.offering.series?.wholeYear,
    });
  }

  /** The modules without a fixed time that a teacher reported: they have no cell in the week, so the block above it offers *Abmelden*. */
  protected readonly reportedNoFixed = computed(() => {
    const asked = new Set((this.detail()?.removalRequests ?? []).map((r) => r.enrolmentId));
    return (this.model()?.noFixedTime ?? []).filter((n) => asked.has(n.enrolment.id));
  });

  /** *Definitiv einschreiben* on a trial, or, after the confirmation, *Ausschreiben* of a trial or an enrolment (slice 2F.8). */
  protected async decideEnrolment(enrolmentId: string, convert: boolean): Promise<void> {
    const d = this.detail();
    if (!d || this.busy() || (this.readOnly() && (convert || !this.askedOf(enrolmentId)))) return;
    this.busy.set(true);
    this.lowHint.set('');
    try {
      if (convert) await this.api.convertTrial(crypto.randomUUID(), d.studentId, enrolmentId);
      else {
        const got = await this.api.withdraw(crypto.randomUUID(), d.studentId, enrolmentId);
        if (got.warnings.includes('WORKLOAD_LOW')) {
          this.lowHint.set(
            this.i18n.t('epochs.coach.low', {
              name: d.firstName,
              ws: tenths(got.totalTenths, this.decimal()),
              min: tenths(got.minTenths, this.decimal()),
            }),
          );
        }
      }
      this.error.set(false);
      this.removing.set('');
    } catch {
      this.error.set(true);
    } finally {
      this.busy.set(false);
    }
    await this.load();
  }
  protected readonly inState = computed(() => {
    const p = this.detail()?.plan;
    return {
      submitted: p?.state === PlanState.PLAN_STATE_SUBMITTED,
      confirmed: p?.state === PlanState.PLAN_STATE_CONFIRMED,
    };
  });
  protected readonly low = computed(() => {
    const d = this.detail();
    return !!d && d.hasPlan && standing(d).kind === 'low';
  });
  /** The coach may confirm: the plan is submitted. */
  protected readonly canConfirm = computed(() => !this.readOnly() && this.inState().submitted);
  /** The coach may send the plan back: it is submitted or confirmed. */
  protected readonly canReturn = computed(
    () => !this.readOnly() && (this.inState().submitted || this.inState().confirmed),
  );
  /** "OS 8/9 · Coach Simon Hunziker". */
  protected readonly classLine = computed(() => {
    const d = this.detail();
    if (!d) return '';
    return d.coachName ? this.i18n.t('epochs.coach.class', { class: d.className, coach: d.coachName }) : d.className;
  });
  /** "Ziel 22–24": the band of a read-only plan. */
  protected readonly bandLine = computed(() => {
    const p = this.detail()?.plan;
    return p
      ? this.i18n.t(p.targetIndividual ? 'epochs.coach.band.read.own' : 'epochs.coach.band.read', {
          band: bandText(p.targetMinTenths, p.targetMaxTenths, this.decimal()),
        })
      : '';
  });
  /** The epoch of the plan is over: it keeps its target (wish 475). */
  protected readonly epochOver = computed(() => this.detail()?.grid?.epoch?.state === EpochState.EPOCH_STATE_DONE);
  /** The individual target of the school year before, while she has none of this year. */
  protected readonly lastTarget = computed(() => {
    const t = this.detail()?.lastYearTarget;
    return t
      ? this.i18n.t('epochs.coach.band.last', {
          name: this.firstName(),
          band: bandText(t.fromTenths, t.toTenths, this.decimal()),
        })
      : '';
  });
  /** The plan is within its band: the hint is no warning. */
  protected readonly inBand = computed(() => {
    const d = this.detail();
    return !!d && d.hasPlan && standing(d).kind === 'in';
  });
  protected readonly hasPlanView = computed(() => !!this.detail()?.hasPlan);
  /** *Eigene Vorgabe*: the form is open, the typed range, and whether it was tried or the server refused it. */
  protected readonly ownOpen = signal(false);
  protected readonly ownFrom = signal('');
  protected readonly ownTo = signal('');
  protected readonly ownTried = signal(false);
  protected readonly ownRefused = signal(false);
  protected readonly ownRange = computed(() => {
    const from = parseWs(this.ownFrom());
    const to = parseWs(this.ownTo());
    return from !== undefined && to !== undefined && to >= from ? { from, to } : undefined;
  });
  protected readonly ownError = computed(() => (this.ownTried() && !this.ownRange()) || this.ownRefused());
  protected readonly ownOn = computed(() => this.ownOpen() || !!this.detail()?.plan?.targetIndividual);
  protected readonly bands = computed(() =>
    (this.detail()?.bands ?? []).map((b) => ({
      index: b.index,
      label: bandLabel(b, this.decimal()),
      on: !this.detail()?.plan?.targetIndividual && b.index === this.detail()?.band,
    })),
  );
  /** *davon 1 WS ohne feste Zeit* next to the total (REQ-CUST-ACAD-053); empty when none of the counted WS is without a time. */
  protected readonly nofixedWs = computed(() => {
    const m = this.model();
    const n = m ? noFixedTenths(m) : 0;
    return n > 0 ? this.i18n.t('plan.nofixedWs', { n: tenths(n, this.decimal()) }) : '';
  });
  protected readonly ws = computed(() => tenths(this.detail()?.plan?.totalTenths ?? 0, this.decimal()));
  protected readonly hint = computed(() => {
    const d = this.detail();
    if (!d?.plan) return '';
    const s = standing(d);
    const ws = tenths(d.plan.totalTenths, this.decimal());
    const base =
      s.kind === 'low'
        ? this.i18n.t('epochs.coach.hint.low', {
            ws,
            n: tenths(s.missing, this.decimal()),
            min: tenths(d.minimumTenths, this.decimal()),
          })
        : s.kind === 'under'
          ? this.i18n.t('epochs.coach.hint.under', { ws, n: tenths(s.missing, this.decimal()) })
          : this.i18n.t(d.plan.targetIndividual ? 'epochs.coach.hint.in.own' : 'epochs.coach.hint.in', {
              ws,
              band: bandText(d.plan.targetMinTenths, d.plan.targetMaxTenths, this.decimal()),
            });
    return base;
  });
  protected readonly freeList = computed(() => {
    const m = this.model();
    return m && this.hasPlanView() && standing(this.detail()!).kind !== 'in'
      ? freeWindows(m, (d) => this.i18n.t(DAYS[d - 1])).join(', ')
      : '';
  });
  protected readonly status = computed(() => {
    const done = this.done();
    if (done) return this.i18n.t(done);
    const p = this.detail()?.plan;
    if (!p) return '';
    if (p.state === PlanState.PLAN_STATE_SUBMITTED && p.submittedOn)
      return this.i18n.t('epochs.coach.status.submitted', { date: date(p.submittedOn, false), time: p.submittedAt });
    if (p.state === PlanState.PLAN_STATE_CONFIRMED) return this.i18n.t('epochs.coach.status.confirmed');
    return p.returned
      ? this.i18n.t('epochs.coach.returned.note', { note: p.coachNote })
      : this.i18n.t('epochs.coach.status.draft');
  });

  constructor() {
    this.texts.follow(
      () => {
        const d = this.detail();
        const epochId = d?.grid?.epoch?.id;
        return d && epochId ? { studentId: d.studentId, epochId } : null;
      },
      () => this.api.changes(),
    );
    // Another coachee or epoch: the form of the individual target closes.
    effect(() => {
      this.selected();
      this.epochId();
      untracked(() => {
        this.ownOpen.set(false);
        this.ownRefused.set(false);
      });
    });
    // The plans, an offering or an appointment (an extra window of the week) changed somewhere: the list and the open plan follow.
    effect(() => {
      this.api.changes();
      this.coachingApi.appointments();
      void untracked(() => this.load());
    });
    // A request was made or decided: the counts of the list follow.
    effect(() => {
      this.requests.changes();
      untracked(() =>
        this.requests.list().then(
          (open) => {
            const counts = new Map<string, number>();
            for (const r of open) counts.set(r.studentId, (counts.get(r.studentId) ?? 0) + 1);
            this.asked.set(counts);
          },
          (error: unknown) => console.warn('the requests did not load', error),
        ),
      );
    });
  }

  /** "In Stellvertretung für Lukas Meier · bis 13.11.2026". */
  protected deputyTitle(d: DeputyCoachees): string {
    const l = d.lastDay;
    const last = l ? `${String(l.day).padStart(2, '0')}.${String(l.month).padStart(2, '0')}.${l.year}` : '';
    return this.i18n.t('epochs.coach.deputy.title', { coach: d.coachName, last });
  }

  /** The open requests about a coachee that her coach decides. */
  protected requestsOf(c: Coachee): number {
    return this.asked().get(c.studentId) ?? 0;
  }

  /** One load of the list at a time, plus one follow-up: an older answer never lands after a newer one (issue 181). */
  private readonly loads = new SingleFlight(() => this.fetchList());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async fetchList(): Promise<void> {
    try {
      const list = await this.api.list(this.epochId());
      this.list.set(list);
      if (!this.epochId() && list.epoch) {
        // The epoch being planned goes into the address, so a reload shows the same.
        this.epochId.set(list.epoch.id);
        this.address();
      }
      if (this.selected()) await this.loadDetail();
      this.failed.set(false);
    } catch (e) {
      console.warn('the coachees did not load', e);
      this.failed.set(true);
    }
  }

  /**
   * The plan of the selected student: the coach's view for the coach of today and the school admin, else the
   * read-only view every teacher has (slice 2D.9). Decisions wait only on a plan the caller acts on. The epoch is the chosen one, also while
   * its list is still on the way, and only the newest load counts: an answer for another epoch or student never takes its place (false).
   */
  private async loadDetail(): Promise<boolean> {
    const call = ++this.newest;
    const epoch = this.epochId();
    const student = this.selected();
    try {
      let coach = true;
      const detail = await planOrRead(
        () => this.api.plan(student, epoch),
        () => {
          coach = false;
          return this.api.readPlan(student, epoch);
        },
      );
      const waiting = detail && !detail.readOnly ? await this.decide.pending(epoch, '', student) : [];
      if (call !== this.newest) return false;
      this.asCoach.set(coach);
      this.detail.set(detail);
      this.waitingList.merge(waiting);
      return true;
    } catch (e) {
      if (call === this.newest) throw e;
      return false;
    }
  }

  private newest = 0;
  /** No plan on the page: an answer still on its way is for one that was left. */
  private clearDetail(): void {
    this.newest++;
    this.detail.set(undefined);
    this.waitingList.items.set([]);
  }

  /** Writes the epoch and the student into the address without a new history entry. */
  private address(): void {
    void this.go(() => ({
      commands: [],
      extras: {
        relativeTo: this.route,
        queryParams: { epoch: this.epochId() || null, student: this.selected() || null },
        replaceUrl: true,
      },
    }));
  }

  /** "Epoche 1 · 2026/27 · vorbei". */
  protected epochOption(c: EpochChoice): string {
    const n = c.epoch?.number ?? 0;
    const year = yearLabel(c);
    return c.epoch?.state === EpochState.EPOCH_STATE_DONE
      ? this.i18n.t('epochs.coach.epoch.over', { n, year })
      : this.i18n.t('epochs.coach.epoch.option', { n, year });
  }

  /** The epoch choice: the list and the open plan load for the epoch. */
  protected async chooseEpoch(e: Event): Promise<void> {
    const id = (e.target as HTMLSelectElement).value;
    if (!id || id === this.epochId()) return;
    this.epochId.set(id);
    this.clearDetail();
    this.done.set('');
    this.address();
    await this.load();
  }

  protected startSelecting(): void {
    this.coachedMany.set(0);
    this.selecting.set(true);
    this.picked.set(new Set());
    this.unlocking.set(false);
  }

  protected stopSelecting(): void {
    this.coachingMany.set(false);
    this.selecting.set(false);
    this.unlocking.set(false);
    this.picked.set(new Set());
  }

  protected toggle(c: Coachee): void {
    const next = new Set(this.picked());
    if (next.has(c.studentId)) next.delete(c.studentId);
    else next.add(c.studentId);
    this.picked.set(next);
  }

  /** The one grid of the ticked coachees; empty for none or for several (no *Coaching eintragen*, `coaching_mixed_grids`). */
  protected readonly pickedGrid = computed(() => {
    const grids = new Set(this.pickedCoachees().map(({ c }) => c.gridId));
    return grids.size === 1 ? [...grids][0] : '';
  });
  /** The ticked coachees have several coaches (her own and those of a coach she stands in for): an appointment has one coach. */
  protected readonly mixedCoaches = computed(() => new Set(this.pickedCoachees().map((x) => x.coach)).size > 1);
  /** *Coaching eintragen (n)*: one grid, whose *Coaching-Termine* are on, and one coach. */
  protected readonly canCoachMany = computed(
    () => !!this.pickedGrid() && !this.mixedCoaches() && this.pickedCoachees().every(({ c }) => c.coachingEnabled),
  );
  protected readonly pickedIds = computed(() => this.pickedStudents().map((s) => s.id));
  protected readonly pickedNames = computed(() => this.pickedStudents().map((s) => s.name));
  protected readonly mixedGrids = computed(() => this.picked().size > 1 && !this.pickedGrid());
  /** The dialog *Coaching eintragen* for the ticked coachees is open. */
  protected readonly coachingMany = signal(false);

  /** For how many coachees a coaching was entered last, said above the list until the next choice. */
  protected readonly coachedMany = signal(0);

  /**
   * The coaching appointment was saved: back to all coachees. The filter *ohne Coaching* goes too: under it those who have one now are gone, and
   * after the last of them the list was empty.
   */
  protected readonly leaveCoaching = (): void => {
    const n = this.picked().size;
    this.stopSelecting();
    this.withoutCoaching.set(false);
    this.coachedMany.set(n);
    focusAfterRender(this.injector, this.host, '[data-e2e="coach.coachingMany.done"]');
  };

  /** The closing of the panel of several students: back to the list. */
  protected readonly leaveUnlock = (): void => this.stopSelecting();

  protected rowState(c: Coachee): RowState {
    return rowState(c);
  }

  /** *Ohne Plan*, or *Noch kein Plan* in an epoch whose window has not opened. */
  protected noneKey(): I18nKey {
    return this.notYet() ? 'epochs.coach.state.notYet' : 'epochs.coach.state.none';
  }

  protected rowWs(c: Coachee): string {
    return this.i18n.t(c.targetIndividual ? 'epochs.coach.row.ws.own' : 'epochs.coach.row.ws', {
      ws: tenths(c.totalTenths, this.decimal()),
      band: bandText(c.targetMinTenths, c.targetMaxTenths, this.decimal()),
    });
  }

  protected rowPercent(c: Coachee): number {
    return c.targetMaxTenths > 0 ? Math.min(100, Math.round((100 * c.totalTenths) / c.targetMaxTenths)) : 0;
  }

  protected decisions(c: Coachee): string {
    return this.i18n.t(c.openDecisions === 1 ? 'epochs.coach.row.decisions.one' : 'epochs.coach.row.decisions.many', {
      n: c.openDecisions,
    });
  }

  protected initials(name: string): string {
    return initials(name);
  }

  /** Opens a coachee's plan (the second view on a phone). */
  protected async pick(c: Coachee): Promise<void> {
    this.selected.set(c.studentId);
    this.reason.set('');
    this.note.set('');
    this.reasonMissing.set(false);
    this.noteMissing.set(false);
    this.done.set('');
    this.clearDetail();
    this.address();
    try {
      if (await this.loadDetail()) this.error.set(false);
    } catch {
      this.error.set(true);
    }
  }

  /** *Alle Coachees*: back to the list on a phone. */
  protected back(): void {
    this.selected.set('');
    this.clearDetail();
    this.address();
  }

  /** A day tab of the read-only view on a phone. */
  protected selectDay(weekday: number): void {
    this.tab.set(weekday);
  }

  /** "Lernzeit · 08:30–09:30 · Raum 2 · Petra Lang": the kind, time, room and teachers of a choice. */
  protected choiceMeta(o: Offering): string {
    return [
      artLabel(o, kindName(this.i18n, o.moduleKind)),
      o.startsAt && `${o.startsAt}–${o.endsAt}`,
      o.roomName,
      o.teacherNames.join(', '),
    ]
      .filter(Boolean)
      .join(' · ');
  }

  /** A self module of the plan: its state as a word. */
  protected selfState(m: SelfModule): string {
    switch (m.state) {
      case SelfModuleState.SELF_MODULE_STATE_APPROVED:
        return this.i18n.t('epochs.coach.self.approved');
      case SelfModuleState.SELF_MODULE_STATE_PROPOSED:
        return this.i18n.t('epochs.coach.self.proposed');
      default:
        return this.i18n.t('epochs.coach.self.revision');
    }
  }

  /** Keeps the decided card on the page; the plan and the list load again. */
  protected decided(item: Parameters<DecisionList['decided']>[0]): void {
    this.waitingList.decided(item);
  }

  /** "Mo": a day tab of the read-only view. */
  protected dayShort(weekday: number): string {
    return this.i18n.t(DAYS[weekday - 1]);
  }

  protected dayName(weekday: number): string {
    return this.i18n.t(LONG_DAYS[weekday - 1]);
  }

  protected title(o: Parameters<typeof offeringTitle>[0]): string {
    return offeringTitle(o);
  }

  /** The titles of the other choices a choice of the window clashes with there (UJ-15.E14); "" for none. */
  protected others(cell: Cell, o: Offering): string {
    return rivals(cell, o)
      .held.map((h) => offeringTitle(h.offering))
      .join(', ');
  }

  protected readonly ownTimes = ownTimes;

  protected setReason(e: Event): void {
    this.reason.set((e.target as HTMLInputElement).value);
    this.reasonMissing.set(false);
  }

  protected setNote(e: Event): void {
    this.note.set((e.target as HTMLTextAreaElement).value);
    this.noteMissing.set(false);
  }

  /** *Plan bestätigen* / *Trotzdem bestätigen*: a plan below the minimum needs the reason. */
  protected async confirm(): Promise<void> {
    const d = this.detail();
    if (!d || !this.canConfirm() || this.busy()) return;
    const reason = this.reason().trim();
    if (this.low() && !reason) {
      this.reasonMissing.set(true);
      return;
    }
    await this.act(
      async () => {
        await this.api.confirm(
          crypto.randomUUID(),
          d.studentId,
          d.grid?.epoch?.id ?? '',
          this.low() ? reason : '',
          this.note().trim(),
        );
        this.note.set('');
        this.done.set(this.low() ? 'epochs.coach.status.override' : 'epochs.coach.status.confirmed');
      },
      (e) => e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION && e.message.includes('workload_low'),
    );
  }

  /** *Zurückgeben an …*: the note goes to the student and her parents. */
  protected async sendBack(): Promise<void> {
    const d = this.detail();
    if (!d || !this.canReturn() || this.busy()) return;
    const note = this.note().trim();
    if (!note) {
      this.noteMissing.set(true);
      return;
    }
    await this.act(async () => {
      await this.api.returnPlan(crypto.randomUUID(), d.studentId, d.grid?.epoch?.id ?? '', note);
      this.note.set('');
      this.done.set('epochs.coach.status.returned');
    });
  }

  /** *Eigene Vorgabe* (slice 2D.25): the form of the individual target, prefilled with the plan's target. */
  protected openOwn(): void {
    const p = this.detail()?.plan;
    const lo = p?.targetIndividual ? p.targetMinTenths : 0;
    const hi = p?.targetIndividual ? p.targetMaxTenths : 0;
    this.ownFrom.set(lo ? formatWs(lo, this.i18n.locale()) : '');
    this.ownTo.set(hi ? formatWs(hi, this.i18n.locale()) : '');
    this.ownTried.set(false);
    this.ownOpen.set(true);
  }

  /** *Vorgabe speichern*: from above 0 and not above to, else the error next to the fields and nothing is sent. */
  protected async saveOwn(): Promise<void> {
    const d = this.detail();
    this.ownTried.set(true);
    const range = this.ownRange();
    if (!d || !range || this.busy()) return;
    await this.act(async () => {
      try {
        await this.api.setTarget(crypto.randomUUID(), d.studentId, d.grid?.epoch?.id ?? '', range.from, range.to);
      } catch (e) {
        // The server judged the range too: the same error next to the fields.
        if (e instanceof GrpcError && e.code === GrpcStatus.INVALID_ARGUMENT) {
          this.ownRefused.set(true);
          return;
        }
        throw e;
      }
      this.ownRefused.set(false);
      this.ownOpen.set(false);
      this.done.set('epochs.coach.status.band');
    });
  }

  /** *Wieder übernehmen*: the individual target of the school year before, from this epoch on. */
  protected async takeLast(): Promise<void> {
    const d = this.detail();
    const t = d?.lastYearTarget;
    if (!d || !t || this.busy()) return;
    await this.act(async () => {
      await this.api.setTarget(crypto.randomUUID(), d.studentId, d.grid?.epoch?.id ?? '', t.fromTenths, t.toTenths);
      this.ownOpen.set(false);
      this.done.set('epochs.coach.status.band');
    });
  }

  /** A band of the level of the student. */
  protected async setBand(index: number): Promise<void> {
    const d = this.detail();
    if (!d || this.busy() || d.band === index) return;
    await this.act(async () => {
      await this.api.setBand(crypto.randomUUID(), d.studentId, d.grid?.epoch?.id ?? '', index);
      this.done.set('epochs.coach.status.band');
    });
  }

  private async act(call: () => Promise<void>, expected: (e: unknown) => boolean = () => false): Promise<void> {
    this.busy.set(true);
    try {
      await call();
      this.error.set(false);
      this.reason.set('');
    } catch (e) {
      if (expected(e)) this.reasonMissing.set(true);
      else this.error.set(true);
    } finally {
      this.busy.set(false);
    }
    // The decision is saved or refused: both lists load again.
    await this.load();
  }
}
