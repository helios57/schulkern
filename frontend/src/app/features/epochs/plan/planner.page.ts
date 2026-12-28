import { SpecialChoice, SpecialSlot } from '../special/special-slot';
import { OwnText } from './own-text';
import { PlanTexts } from './plan-texts';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { WhoEnrols } from './who-enrols';
import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { CoachingCard } from '../coaching/coaching-card';
import { coachingFeed, overlappedOfferings, placedIn } from '../coaching/coaching';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  Enrolment,
  EnrolmentStatus,
  GridUnlocks,
  Plan,
  PlanState,
  RemoveEnrolmentsResponse,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { SessionStore } from '../../../core/rpc/session.store';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { kindName } from '../teacher/labels';
import { DAYS, artLabel, colourOf, date, dayOfDate, slotText } from '../teacher/offering-labels';
import { EnrolSheet } from './enrol-sheet';
import { GridUnlockPanel } from './grid-unlock';
import { goesLine, warningLines, withoutReplaced } from './warnings';
import {
  Cell,
  PlanModel,
  Swap,
  Undo,
  WEEKDAYS,
  bound,
  confirmedHint,
  epochOver,
  gridLines,
  isOwnTime,
  offeringTitle,
  planConfirmed,
  rivals,
  takesEnrolments,
  swapOf,
  undoOf,
  tenths,
  trialChip,
  waitsToOpen,
  weekdayOf,
} from './plan';
import { NoFixedBlock, noFixedTenths } from './nofixed-block';
import { EpochChoice } from './epoch-choice';
import { SchoolGrids } from './school-grids';
import { HalfDaysHint } from './half-days-hint';
import { PlanApi } from './plan.api';
import { UndoToast } from './undo-toast';

/** The long names of the weekdays 1–5. */
const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/** A choice of a cell as the card shows it. */
interface Option {
  offering: Offering;
  title: string;
  /** The way to the offering page (not for *Blockzeit*). */
  info: boolean;
  /** The weekday and the real time: "Mi 08:15–09:45". */
  when: string;
  meta: string;
  limit: string;
  topic: string;
  on: boolean;
  chip: { key: I18nKey; tone: 'accent' | 'warn' | 'ok'; title?: string } | undefined;
  /** The offerings the student waits on the waitlist of while this one holds her place (UJ-02.S16). */
  waitlist: string;
  /** The other choices (and self modules) of the window when it holds more than one (UJ-15.E14); "" otherwise. */
  doubled: string;
  /** "eingetragen von Andrea Brunner": staff entered the choice for the student (slice 2C.3). */
  entered: string;
  /** "Angenommen von Lukas Meier: «…»": a warning of the choice was accepted (slice 2C.3). */
  decided: string;
}

/**
 * The week planner (board Planner, slice 2B.1; UJ-15.S1, S3, S4, S24, UJ-14.S11): one radio group per
 * time window with every released offering that starts in it and *Frei lassen* as the last choice, one
 * choice per window. Choosing another offering swaps the choice in one step, choosing the chosen one
 * again or *Frei lassen* removes it. An offering over two windows covers the second. Below 900 px one
 * weekday shows at a time, picked with the day tabs. Outside the enrolment window the planner only
 * shows the offerings and says when choosing opens.
 */
@Component({
  selector: 'sk-planner-page',
  imports: [
    Chip,
    CoachingCard,
    EnrolSheet,
    EpochChoice,
    GridUnlockPanel,
    HalfDaysHint,
    Icon,
    NoFixedBlock,
    RouterLink,
    SpecialSlot,
    UndoToast,
    WhoEnrols,
    OwnText,
  ],
  providers: [PlanTexts, SpecialChoice],
  templateUrl: './planner.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlannerPage {
  /** The colour an option carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  /** Which week is on the screen: a special day stands in place of the usual one (issue 562). */
  protected readonly special = inject(SpecialChoice);
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(PlanApi);
  protected readonly session = inject(SessionStore);
  /** A student named in the address (`?student=`): staff act for her (slice 2C.3). */
  private readonly studentParam = inject(ActivatedRoute).snapshot.queryParamMap.get('student') ?? '';
  /** An epoch named in the address (`?epoch=`, *Für … einschreiben* of the coach's chosen epoch, slice 2D.19); else the
   * epoch being planned. */
  private readonly epochParam = inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '';

  protected readonly days = WEEKDAYS;
  protected readonly model = signal<PlanModel | undefined>(undefined);
  /** The coaching appointments of the student on the screen (slice 2F.9d): cards in the windows, a mark on a clashing pick. */
  private readonly coachingApi = inject(CoachingAppointmentsApi);
  private readonly coaching = coachingFeed(this.coachingApi, () => {
    const epochId = this.model()?.grid.epoch?.id;
    return epochId ? { studentId: this.api.child(), epochId } : null;
  });
  protected readonly overlapped = computed(() => overlappedOfferings(this.coaching.list()));

  /** The appointments that stand in a window of a weekday. */
  protected coachingIn(weekday: number, cell: Cell) {
    return placedIn(this.coaching.list(), weekday, cell.window.startsAt, cell.window.endsAt);
  }
  protected readonly failed = signal(false);
  protected readonly notStudent = signal(false);
  protected readonly error = signal(false);
  /** A removal found the window closed meanwhile: nothing was removed (slice 2D.27). */
  protected readonly closedNow = signal(false);
  /** A removal from a confirmed plan left it, or would leave it, below the minimum workload. */
  protected readonly low = signal('');
  protected readonly busy = signal(false);
  /** A pick into a window another choice holds waits in the sheet *Trotzdem einschreiben*. */
  protected readonly sheet = signal<{ offering: Offering; lines: string[]; swap: Swap } | undefined>(undefined);
  /** What the last removal or swap took out of the plan, which the toast offers to bring back (UJ-15.S25). */
  protected readonly removed = signal<Undo | undefined>(undefined);
  /** The whole-year series that *Frei lassen* or a tap on the chosen one left in place: the page says why. */
  protected readonly kept = signal('');
  /** What she did on the page of an offering that led here (`PlanApi.arrival`). */
  protected readonly arrived = signal('');
  /** The weekday the phone shows: today's, else Monday. */
  protected readonly day = signal(this.today());

  /** The caller may change this plan: the student herself, or a guardian of a child without a login (slice 2B.7). */
  protected readonly canAct = signal(true);
  /** Who enrols the student besides the staff, by the rule of her level (issue 423), and the account of her coach. */
  protected readonly enrolledBy = signal(EnrolledBy.ENROLLED_BY_UNSPECIFIED);
  protected readonly coachId = signal('');
  /** Only the coach enrols her: the family hears of the plan when it is confirmed, not of each entry. */
  protected readonly quiet = computed(
    () =>
      this.enrolledBy() === EnrolledBy.ENROLLED_BY_COACH && this.model()?.plan.state !== PlanState.PLAN_STATE_CONFIRMED,
  );
  /** The name of the coach, who confirms the plan. */
  protected readonly coach = signal('');
  /** The name of the student whose plan staff change (empty for her own plan or a guardian's child). */
  protected readonly behalfName = signal('');
  /** Staff who decide accept their own entry with a warning in the same step. */
  protected readonly decides = signal(false);
  /** Staff act for the student in the school year that holds today (slice 2D.19): an earlier year's plan takes no pick. */
  protected readonly currentYear = signal(false);
  /** The grids unlocked for the student and, for staff who act for her, the choice (slice 2D.13). */
  protected readonly gridUnlocks = signal<GridUnlocks | undefined>(undefined);
  protected readonly behalfFirst = computed(() => this.behalfName().split(' ')[0] ?? '');
  protected readonly behalfParams = computed(() => (this.api.behalf() ? { student: this.api.behalf() } : null));
  protected readonly searchParams = computed(() => ({
    ...this.api.lastSearch,
    ...(this.api.behalf() ? { student: this.api.behalf() } : {}),
  }));
  /** What happens with an entry that carries a warning, in the sheet: accepted at once, or waiting for a decision. */
  protected readonly sheetIntro = computed(() =>
    this.behalfName()
      ? this.i18n.t(this.decides() ? 'plan.sheet.behalf.decides' : 'plan.sheet.behalf.waits', {
          first: this.behalfFirst(),
        })
      : '',
  );
  protected readonly state = PlanState;

  protected readonly epoch = computed(() => this.model()?.grid.epoch);
  private readonly schoolGrids = inject(SchoolGrids);
  /** *Zeitraster: Mittelstufe Spielhausen*, from two grids on. */
  protected readonly gridCaption = computed(() => {
    const name = this.model()?.grid.gridName ?? '';
    return name && this.schoolGrids.many() ? this.i18n.t('plan.grid.caption', { name }) : '';
  });
  /** Choosing is possible: the enrolment window of the epoch is open and the plan is the caller's to change. */
  protected readonly windowOpen = computed(() => takesEnrolments(this.epoch()));
  /** The epochs of the school year for the epoch choice (slice 2D.21). */
  protected readonly epochs = computed(() => this.model()?.grid.epochs ?? []);
  protected readonly canPick = computed(() => this.canAct() && this.windowOpen() && !this.binding());
  /**
   * Staff who decide (the coach, her deputy, the school admin) still pick for the student after the window closed, also in
   * an epoch of the school year that has ended (REQ-CUST-ACAD-040: the coach's actions, no other stop): the closed window is
   * a warning in the sheet before saving, and they accept their own entry with a comment (UJ-16.S35). Removing stays with
   * the window.
   */
  protected readonly lateStaff = computed(() => {
    const e = this.epoch();
    return (
      !!e &&
      !!this.behalfName() &&
      this.decides() &&
      this.currentYear() &&
      this.canAct() &&
      !this.binding() &&
      (e.state === EpochState.EPOCH_STATE_RUNNING ||
        e.state === EpochState.EPOCH_STATE_DONE ||
        (e.state === EpochState.EPOCH_STATE_PLANNED && e.enrolmentClosed))
    );
  });
  /** The coach confirmed the plan: the student and her guardians only read it (slice 2D.6; UJ-15.S37). */
  protected readonly binding = computed(() => bound(this.model()?.plan, this.behalfName()));
  /** The way forward on a confirmed plan: ask the coach (the guardian's text names the child). */
  protected readonly boundHint = computed(() => {
    return this.binding() && this.canAct() && !epochOver(this.epoch()) ? confirmedHint(this.i18n, this.selected()) : '';
  });
  /** The child a guardian looks at, with the link she has to her. */
  protected readonly selected = computed(() => this.api.children().find((c) => c.studentId === this.api.child()));
  /** Whose plan it is when it is not the reader's own: the student staff act for, or the child of a guardian. */
  protected readonly whose = computed(() => this.behalfName() || (this.selected()?.firstName ?? ''));
  /** The plan is read-only for the caller: another person's plan (a guardian of a child with a login, an info-only link). */
  protected readonly readOnly = computed(() => !this.canAct());
  /** *Plan einreichen* is offered: a draft with an enrolment, while choosing is possible. */
  protected readonly canSubmit = computed(() => {
    const m = this.model();
    return (
      this.canPick() &&
      m?.plan.state === PlanState.PLAN_STATE_DRAFT &&
      m.plan.enrolments.some((e) => e.status !== EnrolmentStatus.ENROLMENT_STATUS_CANCELLED)
    );
  });
  /** "am 07.10.2026, 14:05" of a submitted plan, and who confirms it. */
  protected readonly submittedText = computed(() => {
    const p = this.model()?.plan;
    if (!p?.submittedOn) return '';
    const params = { date: date(p.submittedOn, true), time: p.submittedAt, coach: this.coach() };
    return this.i18n.t(this.coach() ? 'plan.submitted.text' : 'plan.submitted.text.nocoach', params);
  });
  /** "Lukas Meier hat den Plan zurückgegeben: «…»": the note of whoever sent a plan back (the coach or the school admin) (slice 2C.1). */
  protected readonly returnedText = computed(() => {
    const p = this.model()?.plan;
    if (!p?.returned) return '';
    return this.i18n.t(p.returnedByName ? 'plan.returned.text' : 'plan.returned.text.nocoach', {
      coach: p.returnedByName,
      note: p.coachNote,
    });
  });
  /** "Lukas Meier: «…»": the optional note of the coach who confirmed the plan. */
  protected readonly confirmNote = computed(() => {
    const p = this.model()?.plan;
    if (p?.state !== PlanState.PLAN_STATE_CONFIRMED || !p.coachNote) return '';
    return this.i18n.t('plan.confirmed.note', { coach: this.coach(), note: p.coachNote });
  });
  /** The window has not opened yet, and the year planning has not opened the epoch either. */
  protected readonly pre = computed(() => waitsToOpen(this.epoch()));
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  /** "Epoche 2 · 26.10.–18.12.2026". */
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
    // 14.12.–18.12. is written 14.–18.12. within one month.
    const short = d.closingFirstDay.month === d.closingLastDay.month ? `${from.slice(0, 3)}–${to}` : `${from}–${to}`;
    return this.i18n.t('plan.over.closing', { range: short });
  });
  /** "Einschreiben bis Fr, 09.10., 18:00", "Einschreiben ab Mo, 28.09.", or that it is closed. */
  protected readonly window = computed(() => {
    const e = this.epoch();
    const d = e?.dates;
    if (!e || !d) return '';
    if (this.windowOpen())
      return this.i18n.t('plan.over.until', this.when(d.enrolmentLastDay, d.enrolmentClosesAt, false));
    if (this.pre()) return this.i18n.t('plan.over.from', this.when(e.enrolmentFrom ?? d.enrolmentFirstDay, '', true));
    return this.i18n.t('plan.over.closed');
  });

  protected readonly standRight = computed(() => {
    const m = this.model();
    if (!m) return '';
    return this.i18n.t(m.plan.targetIndividual ? 'plan.target.own' : 'plan.target', {
      min: tenths(m.plan.targetMinTenths, this.decimal()),
      max: tenths(m.plan.targetMaxTenths, this.decimal()),
      n: m.modules,
    });
  });
  protected readonly ws = computed(() => tenths(this.model()?.plan.totalTenths ?? 0, this.decimal()));
  /** *+ 1 WS Schnuppern* next to the total: the trials count no WS yet (slice 2F.8; REQ-CUST-ACAD-021); empty without a trial. */
  protected readonly trialWs = computed(() => {
    const n = this.model()?.plan.trialTenths ?? 0;
    return n > 0 ? this.i18n.t('plan.trialWs', { n: tenths(n, this.decimal()) }) : '';
  });
  /** *davon 2 WS ohne feste Zeit* next to the total (REQ-CUST-ACAD-053); empty when none of the counted WS is without a time. */
  protected readonly nofixedWs = computed(() => {
    const m = this.model();
    const n = m ? noFixedTenths(m) : 0;
    return n > 0 ? this.i18n.t('plan.nofixedWs', { n: tenths(n, this.decimal()) }) : '';
  });
  protected readonly hint = computed(() => {
    const m = this.model();
    if (!m) return '';
    const parts = [
      m.missingTenths > 0
        ? this.i18n.t('plan.hint.missing', { n: tenths(m.missingTenths, this.decimal()) })
        : this.i18n.t('plan.hint.reached'),
    ];
    if (m.requested > 0)
      parts.push(
        this.i18n.t(m.requested === 1 ? 'plan.hint.requested.one' : 'plan.hint.requested.many', { n: m.requested }),
      );
    if (m.pendingTenths > 0)
      parts.push(this.i18n.t('plan.hint.pending', { n: tenths(m.pendingTenths, this.decimal()) }));
    return parts.join(' ');
  });

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('planner.epoch', this.wanted);
    wayBack.keep('planner.day', this.day);
    this.api.actFor(this.studentParam);
    inject(PlanTexts).follow(
      () => {
        const epochId = this.model()?.grid.epoch?.id;
        return epochId ? { studentId: this.api.child(), epochId } : null;
      },
      // A pick or a removal of her own adds or takes a field before the live event comes.
      () => [this.api.changes(), this.model()?.plan],
    );
    // The toast of a removal goes for good once the plan is bound or the window closed: a plan sent back or a
    // window opened again later shows no old *Rückgängig* (slice 2D.8).
    effect(() => {
      if (!this.canPick()) untracked(() => this.removed.set(undefined));
    });
    effect(() => {
      this.api.changes();
      // An appointment may need, or leave, an extra window of the week.
      this.coachingApi.appointments();
      untracked(() => void this.load());
    });
  }

  private today(): number {
    const d = this.session.me()?.today;
    return (d && weekdayOf(d.year, d.month, d.day)) || 1;
  }

  private when(
    d: { year: number; month: number; day: number } | undefined,
    time: string,
    withYear: boolean,
  ): Record<string, string> {
    return { day: d ? this.i18n.t(dayOfDate(d)) : '', date: date(d, withYear), time };
  }

  /** The epoch choice (slice 2D.21): the plan and the grid of another epoch of the school year. */
  protected async chooseEpoch(id: string): Promise<void> {
    // The one asked for last, whose plan may still be on its way: back to the one on the screen is a choice too.
    if (id === (this.wanted() ?? this.epoch()?.id)) return;
    this.leave();
    this.wanted.set(id);
    await this.load();
  }

  /** Another child or another epoch: what the page said about the last one goes with it. */
  private leave(): void {
    this.place++;
    this.removed.set(undefined);
    this.arrived.set('');
    this.kept.set('');
    this.sheet.set(undefined);
    this.closedNow.set(false);
    this.low.set('');
    this.error.set(false);
    this.refused.set([]);
  }

  /** The epoch the epoch choice asked for; undefined for the one the page opened with. */
  private readonly wanted = signal<string | undefined>(undefined);
  /** Counts the plans shown: a change that ends after the page went to another child or epoch says nothing about the new one. */
  private place = 0;
  /** Counts the loads: only the answer of the last one is shown. */
  private loads = 0;

  private async load(): Promise<void> {
    const mine = ++this.loads;
    try {
      // A reload keeps the epoch on the screen: the window of the epoch to plan moves on when one closes.
      const grid = await this.api.grid(this.wanted() ?? this.model()?.grid.epoch?.id ?? this.epochParam);
      const answer = await this.api.plan(grid.epoch?.id ?? '');
      if (mine !== this.loads) return;
      this.canAct.set(answer.canAct);
      this.enrolledBy.set(answer.enrolledBy);
      this.coachId.set(answer.coachUserId);
      this.coach.set(answer.coachName);
      this.behalfName.set(answer.onBehalf ? answer.studentName : '');
      this.decides.set(answer.decides);
      this.currentYear.set(answer.currentYear);
      this.gridUnlocks.set(answer.gridUnlocks);
      if (answer.plan) this.model.set(new PlanModel(grid, answer.plan));
      this.arrive(grid.epoch?.id ?? '');
      this.notStudent.set(false);
      this.failed.set(false);
    } catch (e) {
      if (mine !== this.loads) return;
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.notStudent.set(true);
      else this.failed.set(true);
    }
  }

  /** Takes what the page of an offering handed over, once and only for the child and the epoch it is about. */
  private arrive(epochId: string): void {
    const it = this.api.arrival;
    this.api.arrival = undefined;
    if (!it || it.studentId !== this.api.child() || it.epochId !== epochId) return;
    this.arrived.set(it.text);
    this.removed.set(it.undo);
    if (it.weekday > 0) this.day.set(it.weekday);
  }

  /** A grid was unlocked or taken back: the planner loads again, and with it the offerings of that grid. */
  protected async gridUnlocksSaved(): Promise<void> {
    await this.load();
  }

  /** The child switcher: another child's plan. */
  protected selectChild(studentId: string): void {
    if (studentId === this.api.child()) return;
    this.api.child.set(studentId);
    this.leave();
    this.wanted.set(undefined);
    this.model.set(undefined);
    void this.load();
  }

  /** *Plan einreichen*: sends the draft to the coach. */
  protected async submit(): Promise<void> {
    const m = this.model();
    if (!m || !this.canSubmit() || this.busy()) return;
    this.busy.set(true);
    try {
      const answer = await this.api.submit(crypto.randomUUID(), m.grid.epoch?.id ?? '');
      if (answer.plan) this.model.set(new PlanModel(m.grid, answer.plan));
      this.removed.set(undefined);
      this.error.set(false);
    } catch {
      this.error.set(true);
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }

  protected selectDay(weekday: number): void {
    this.day.set(weekday);
  }

  protected tabLabel(weekday: number): string {
    return this.i18n.t(DAYS[weekday - 1]);
  }

  protected dayNames(weekday: number): string {
    return this.i18n.t(LONG_DAYS[weekday - 1]);
  }

  /** The cells of every weekday by row: the grid places them with --c and --r. */
  protected readonly cells = computed(() => {
    const m = this.model();
    if (!m) return [];
    const line = gridLines([...m.grid.windows, ...m.grid.extraWindows]);
    return WEEKDAYS.flatMap((weekday) =>
      m.cells(weekday).map((cell) => ({ weekday, cell, line: line(cell.window), options: cell.options.length })),
    );
  });

  /** The name of a window's radio group: "Dienstag 11:00". */
  protected cellLabel(weekday: number, cell: Cell): string {
    return `${this.dayNames(weekday)} ${cell.window.startsAt}`;
  }

  protected options(cell: Cell): Option[] {
    return cell.options.map((o) => this.option(o, cell));
  }

  private option(o: Offering, cell: Cell): Option {
    const f = o.fields;
    const long = (f?.lastWindow ?? 0) > (f?.firstWindow ?? 0);
    const study = o.moduleKind === ModuleKind.MODULE_KIND_STUDY_TIME;
    const lead = [
      ...(isOwnTime(o) ? [this.i18n.t('plan.own', { start: o.startsAt, end: o.endsAt })] : []),
      ...(long ? [this.i18n.t('plan.until', { time: o.endsAt })] : []),
      ...(study || o.workloadTenths === 0
        ? []
        : [this.i18n.t('plan.ws', { n: tenths(o.workloadTenths, this.decimal()) })]),
    ];
    const name = kindName(this.i18n, o.moduleKind);
    const kind = artLabel(o, study ? this.i18n.t('plan.kind.studyTime', { name }) : name);
    const held = cell.held.find((h) => h.offering.id === o.id);
    const on = !!held;
    const waiting = cell.waiting.find((h) => h.offering.id === o.id);
    return {
      offering: o,
      title: offeringTitle(o),
      info: !study,
      when: slotText(this.i18n, o),
      meta: [...lead, kind].join(' · '),
      limit:
        (f?.maxParticipants ?? 0) > 0
          ? this.i18n.t('plan.limit', { max: f?.maxParticipants ?? 0, n: o.requested })
          : '',
      topic: f?.topic ? this.i18n.t('plan.topic', { topic: f.topic }) : '',
      on,
      chip: this.chipOf(held?.enrolment, !!waiting, o),
      waitlist: on
        ? rivals({ ...cell, held: cell.waiting }, o)
            .held.map((w) => offeringTitle(w.offering))
            .join(', ')
        : '',
      doubled: on ? this.othersOf(cell, o) : '',
      entered: held?.enrolment.enteredByName
        ? this.i18n.t('plan.enteredBy', { name: held.enrolment.enteredByName })
        : '',
      decided: held?.enrolment.decidedByName
        ? this.i18n.t('plan.decidedBy', {
            name: held.enrolment.decidedByName,
            note: held.enrolment.decisionComment ? `: «${held.enrolment.decisionComment}»` : '',
          })
        : '',
    };
  }

  /** "Theater, Kurzfilm": the other choices and self modules that one of the window clashes with there; "" for none. */
  protected othersOf(cell: Cell, of: { id: string; startsAt: string; endsAt: string }): string {
    const { held, selfs } = rivals(cell, of);
    return [...held.map((h) => offeringTitle(h.offering)), ...selfs.map((m) => m.fields?.title ?? '')].join(', ');
  }

  /** The state chip of a choice: asked, waiting for a decision, the draw's result or the waitlist. */
  private chipOf(en: Enrolment | undefined, waitlisted: boolean, o: Offering): Option['chip'] {
    if (waitlisted) return { key: 'plan.waitlisted', tone: 'warn' };
    const trial = trialChip(en);
    if (trial) return trial;
    switch (en?.status) {
      case EnrolmentStatus.ENROLMENT_STATUS_REQUESTED:
        return { key: 'plan.asked', tone: 'accent' };
      case EnrolmentStatus.ENROLMENT_STATUS_PENDING:
        return { key: 'plan.waiting', tone: 'warn' };
      case EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED:
        return { key: 'plan.waitlisted', tone: 'warn' };
      case EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED:
        if (en.movedByDraw) return { key: 'plan.moved', tone: 'ok', title: offeringTitle(o) };
        return en.drawn ? { key: 'plan.confirmed', tone: 'ok' } : undefined;
      default:
        return undefined;
    }
  }

  /**
   * Picks the offering for the cell, or removes it when it is a chosen one. A cell with one choice swaps it (in an extra window only a
   * choice whose time overlaps). The sheet asks first when the pick clashes with something that stays, or takes more out of the plan
   * than the one choice of the cell (UJ-15.E14, E20, E63, E64).
   */
  protected pick(cell: Cell, o: Offering): Promise<void> {
    // A second click on the same offering before the first was saved is a double click, not a removal; after another one it counts.
    const place = this.place;
    const last = this.asked.at(-1);
    if (last?.id === o.id && last.place === place) return Promise.resolve();
    if (this.asked.length === 0) this.refused.set([]);
    const mine = { id: o.id, place };
    this.asked = [...this.asked, mine];
    // The grid she picked in: the one of another epoch may come while the pick waits.
    const epoch = this.epoch()?.id;
    this.turn = this.turn
      .then(() => {
        if (place !== this.place) return true;
        // The pick before asks something first, or the week is another one by now: this one was not saved, and the page says so.
        return !this.sheet() && epoch === this.epoch()?.id ? this.choose(cell, o) : false;
      })
      .catch((error: unknown) => {
        console.warn('the pick was not saved', error);
        return false;
      })
      .then((saved) => {
        this.asked = this.asked.filter((a) => a !== mine);
        if (!saved && place === this.place) this.refused.update((all) => [...all, offeringTitle(o)]);
      });
    return this.turn;
  }

  /** Picks are saved one after the other: whoever goes through the week quickly loses none. */
  private turn: Promise<void> = Promise.resolve();
  private asked: readonly { readonly id: string; readonly place: number }[] = [];
  /** The picks that were not saved: they stay named while the ones after them are. */
  protected readonly refused = signal<readonly string[]>([]);

  /** False when it was refused. */
  private async choose(from: Cell, o: Offering): Promise<boolean> {
    const m = this.model();
    if (!m || !(this.canPick() || this.lateStaff()) || this.busy()) return true;
    // The pick before may have changed the window: it is judged as it is now.
    const { weekday, startsAt } = from.window;
    const cell = m.cells(weekday).find((c) => c.window.startsAt === startsAt) ?? from;
    const own = cell.held.find((h) => h.offering.id === o.id);
    // One epoch of a whole-year series is never removed alone: the way forward is the coach or the offering's teacher (the hint is on the card).
    if (own) {
      if (own.offering.series?.wholeYear) {
        this.kept.set(offeringTitle(own.offering));
        return true;
      }
      return this.canPick() ? this.drop([own]) : true;
    }
    const swap = swapOf(m.cells(o.fields?.weekday ?? 0), cell, o, !this.canPick());
    const lines = swap.held.length + swap.selfs.length > 0 ? [this.clashLine(swap.held, swap.selfs)] : [];
    // Staff see the warnings of the pick before it is saved: with a rule or a closed window the sheet asks
    // for the comment first (UJ-16.S25); the student's own pick is saved at once and waits for a decision.
    if (this.behalfName()) {
      const place = this.place;
      const info = await this.api.offeringInfo(o.id);
      // Another child or epoch meanwhile: the pick was not for this one.
      if (place !== this.place) return true;
      const left = withoutReplaced(
        info.warnings,
        info.clashWith,
        swap.goes.map((h) => h.enrolment.id),
      );
      const more = lines.length > 0 ? left.warnings.filter((w) => w !== 'CLASH') : left.warnings;
      lines.push(...warningLines(this.i18n, more, info.rules, left.clashes));
    }
    if (lines.length > 0 || swap.goes.some((h) => h !== swap.replaces)) {
      this.sheet.set({ offering: o, lines, swap });
      return true;
    }
    return this.save(o, swap, '');
  }

  /** Saves the pick; the toast offers to bring back what the server took out for it. */
  private async save(o: Offering, swap: Swap, note: string): Promise<boolean> {
    const student = this.api.child();
    const title = this.titles();
    return this.change(async () => {
      const got = await this.api.enrol(crypto.randomUUID(), o.id, swap.replaces?.enrolment.id ?? '', note);
      return { plan: got.plan, undo: undoOf(student, got.removalId, got.removedEnrolmentIds.map(title)) };
    });
  }

  /** The module titles of the plan on the screen by enrolment. */
  private titles(): (enrolmentId: string) => string {
    const m = this.model();
    const by = new Map(m?.grid.offerings.map((o) => [o.id, offeringTitle(o)]));
    return (id) => by.get(m?.plan.enrolments.find((e) => e.id === id)?.offeringId ?? '') ?? '';
  }

  /** "Wird dafür entfernt: Malen": what the pick of the sheet takes out of the plan. */
  protected goesOf(swap: Swap): string {
    return goesLine(
      this.i18n,
      swap.goes.map((h) => offeringTitle(h.offering)),
    );
  }

  /** "Zeitfenster schon belegt: Schulgarten (Do 13:30–14:30), …": the choices a pick would clash with. */
  private clashLine(held: Cell['held'], selfs: readonly SelfModule[] = []): string {
    const items = [
      ...held.map((h) =>
        this.i18n.t('plan.clash.item', {
          title: offeringTitle(h.offering),
          day: this.i18n.t(DAYS[(h.offering.fields?.weekday ?? 1) - 1]),
          start: h.offering.startsAt,
          end: h.offering.endsAt,
        }),
      ),
      ...selfs.map((m) =>
        this.i18n.t('plan.clash.item', {
          title: m.fields?.title ?? '',
          day: this.i18n.t(DAYS[(m.fields?.weekday ?? 1) - 1]),
          start: m.startsAt,
          end: m.endsAt,
        }),
      ),
    ];
    return `${this.i18n.t('plan.search.clash')} ${items.join(', ')}`;
  }

  /** *Trotzdem einschreiben* in the sheet. */
  protected async confirm(note: string): Promise<void> {
    const pending = this.sheet();
    if (!pending || this.busy()) return;
    await this.save(pending.offering, pending.swap, note);
    this.sheet.set(undefined);
  }

  protected title(o: Offering): string {
    return offeringTitle(o);
  }

  /** "Selbstmodul · 2 WS": the line of a self module in its window or under *Ohne feste Zeit*. */
  protected selfMeta(m: SelfModule): string {
    const ws = this.i18n.t('plan.ws', { n: tenths(m.fields?.workloadTenths ?? 0, this.decimal()) });
    return [
      m.typeLabel || this.i18n.t('plan.self.tag'),
      ws,
      ...(m.fields?.weekday ? [m.startsAt + '–' + m.endsAt] : []),
    ].join(' · ');
  }

  /** Whoever of the family enrols proposes a self module; where only the coach enrols, she records it. */
  protected readonly canPropose = computed(
    () =>
      this.canAct() &&
      !this.binding() &&
      (!this.behalfName() || (this.decides() && this.enrolledBy() === EnrolledBy.ENROLLED_BY_COACH)),
  );
  protected readonly proposeParams = computed(() => {
    const student = this.api.behalf() || this.api.child();
    return student ? { student, epoch: this.api.behalf() ? (this.epoch()?.id ?? '') : null } : null;
  });

  /** *Frei lassen*: removes every choice of the cell, but never one epoch of a whole-year series. */
  protected async free(cell: Cell): Promise<void> {
    if (!this.canPick() || this.busy() || cell.held.length === 0) return;
    const stay = cell.held.filter((h) => h.offering.series?.wholeYear);
    const go = cell.held.filter((h) => !stay.includes(h));
    if (go.length > 0) await this.drop(go);
    this.kept.set(stay.map((h) => offeringTitle(h.offering)).join(', '));
  }

  /** *Entfernen* on a choice without a fixed time: the same withdrawal and *Rückgängig* as *Frei lassen*. */
  protected async remove(n: { enrolment: Enrolment; offering: Offering }): Promise<void> {
    if (!this.canPick() || this.busy()) return;
    await this.drop([n]);
  }

  /** The removal leaves a confirmed plan below the minimum: done as a hint for the coach, held back for the school admin, who gives a reason. */
  private lowText(got: RemoveEnrolmentsResponse): string {
    if (!got.warnings.includes('WORKLOAD_LOW') || got.warnings.includes('WINDOW_CLOSED')) return '';
    return this.i18n.t(got.removedEnrolmentIds.length > 0 ? 'plan.low.done' : 'plan.low.held', {
      ws: tenths(got.totalTenths, this.decimal()),
      min: tenths(got.minTenths, this.decimal()),
    });
  }

  private async drop(held: Cell['held']): Promise<boolean> {
    const student = this.api.child();
    const title = this.titles();
    return this.change(async () => {
      const got = await this.api.removeEnrolments(
        crypto.randomUUID(),
        held.map((h) => h.enrolment.id),
      );
      return {
        plan: got.plan,
        // The window closed meanwhile: nothing was removed.
        closed: got.warnings.includes('WINDOW_CLOSED'),
        low: this.lowText(got),
        undo: undoOf(student, got.removalId, got.removedEnrolmentIds.map(title)),
      };
    });
  }

  /** *Rückgängig*: the server brings back what went, as it was; the toast says what could not come back. */
  protected async undo(): Promise<void> {
    const gone = this.removed();
    if (!gone || !this.canPick() || this.busy()) return;
    await this.change(async () => {
      const got = await this.api.undo(gone);
      return { plan: got.plan, undo: got.left };
    });
  }

  /** One change of the plan: the answer counts only while the page still shows the child and the epoch it was made for. False when it was refused. */
  private async change(
    call: () => Promise<{ plan: Plan | undefined; undo?: Undo; closed?: boolean; low?: string }>,
  ): Promise<boolean> {
    const m = this.model();
    if (!m) return true;
    const place = this.place;
    if (this.asked.length === 0) this.refused.set([]);
    this.busy.set(true);
    // A pick that waited for this one says nothing about what the one before met.
    if (this.asked.length <= 1) this.closedNow.set(false);
    this.low.set('');
    this.kept.set('');
    this.arrived.set('');
    try {
      const got = await call();
      if (place !== this.place) return true;
      if (got.plan) this.model.set(new PlanModel(m.grid, got.plan));
      this.removed.set(got.undo);
      if (got.closed) this.closedNow.set(true);
      this.low.set(got.low ?? '');
      this.error.set(false);
      return true;
    } catch (e) {
      if (place !== this.place) return true;
      // The coach confirmed the plan meanwhile: the reload shows it with the hint, which is the answer.
      this.error.set(!planConfirmed(e));
      await this.load();
      return planConfirmed(e);
    } finally {
      this.busy.set(false);
    }
  }
}
