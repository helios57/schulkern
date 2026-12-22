import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { CoachingCard } from '../coaching/coaching-card';
import { coachingFeed, overlappedOfferings, placedIn } from '../coaching/coaching';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Enrolment, EnrolmentStatus, GridUnlocks, PlanState } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { kindName } from '../teacher/labels';
import { DAYS, artLabel, colourOf, date, slotText } from '../teacher/offering-labels';
import { EnrolSheet } from './enrol-sheet';
import { GridUnlockPanel } from './grid-unlock';
import { warningLines, withoutReplaced } from './warnings';
import {
  Cell,
  PlanModel,
  Restore,
  WEEKDAYS,
  bound,
  confirmedHint,
  epochOver,
  gridLines,
  isOwnTime,
  offeringTitle,
  planConfirmed,
  restoreOf,
  rivals,
  takesEnrolments,
  undoable,
  tenths,
  trialChip,
  waitsToOpen,
  weekdayOf,
} from './plan';
import { NoFixedBlock, noFixedTenths } from './nofixed-block';
import { EpochChoice } from './epoch-choice';
import { SchoolGrids } from './school-grids';
import { PlanApi } from './plan.api';
import { UndoToast } from './undo-toast';

/** The long names of the weekdays 1–5. */
const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/** A choice of a cell as the card shows it. */
interface Option {
  offering: Offering;
  title: string;
  /** The way to the offering page (not for *Lernzeit*). */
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
  imports: [Chip, CoachingCard, EnrolSheet, EpochChoice, GridUnlockPanel, Icon, NoFixedBlock, RouterLink, UndoToast],
  templateUrl: './planner.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlannerPage {
  /** The colour an option carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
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
  protected readonly busy = signal(false);
  /** A pick into a window another choice holds waits in the sheet *Trotzdem einschreiben*. */
  protected readonly sheet = signal<{ offering: Offering; lines: string[]; replace: string } | undefined>(undefined);
  /** The choice just removed, which the toast offers to bring back (UJ-15.S25). */
  protected readonly removed = signal<readonly ({ id: string; title: string } & Restore)[]>([]);
  protected readonly removedTitle = computed(() =>
    this.removed()
      .map((r) => r.title)
      .join(', '),
  );
  /** The whole-year series that *Frei lassen* or a tap on the chosen one left in place: the page says why. */
  protected readonly kept = signal('');
  /** The weekday the phone shows: today's, else Monday. */
  protected readonly day = signal(this.today());

  /** The caller may change this plan: the student herself, or a guardian of a child without a login (slice 2B.7). */
  protected readonly canAct = signal(true);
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
    this.api.actFor(this.studentParam);
    // The toast of a removal goes for good once the plan is bound or the window closed: a plan sent back or a
    // window opened again later shows no old *Rückgängig* (slice 2D.8).
    effect(() => {
      if (!this.canPick()) untracked(() => this.removed.set([]));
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
    const wd = d ? weekdayOf(d.year, d.month, d.day) : 0;
    return { day: wd ? this.i18n.t(DAYS[wd - 1]) : '', date: date(d, withYear), time };
  }

  /** The epoch choice (slice 2D.21): the plan and the grid of another epoch of the school year. */
  protected async chooseEpoch(id: string): Promise<void> {
    if (id === this.epoch()?.id) return;
    this.removed.set([]);
    await this.load(id);
  }

  private async load(epochId?: string): Promise<void> {
    try {
      // A reload keeps the epoch on the screen: the window of the epoch to plan moves on when one closes.
      const grid = await this.api.grid(epochId ?? this.model()?.grid.epoch?.id ?? this.epochParam);
      const answer = await this.api.plan(grid.epoch?.id ?? '');
      this.canAct.set(answer.canAct);
      this.coach.set(answer.coachName);
      this.behalfName.set(answer.onBehalf ? answer.studentName : '');
      this.decides.set(answer.decides);
      this.currentYear.set(answer.currentYear);
      this.gridUnlocks.set(answer.gridUnlocks);
      if (answer.plan) this.model.set(new PlanModel(grid, answer.plan));
      this.notStudent.set(false);
      this.failed.set(false);
    } catch (e) {
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.notStudent.set(true);
      else this.failed.set(true);
    }
  }

  /** A grid was unlocked or taken back: the planner loads again, and with it the offerings of that grid. */
  protected async gridUnlocksSaved(): Promise<void> {
    await this.load();
  }

  /** The child switcher: another child's plan. */
  protected selectChild(studentId: string): void {
    if (studentId === this.api.child()) return;
    this.api.child.set(studentId);
    this.model.set(undefined);
    this.removed.set([]);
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
      this.removed.set([]);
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
    const kind = artLabel(o, study ? this.i18n.t('plan.kind.studyTime') : kindName(this.i18n, o.moduleKind));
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
   * Picks the offering for the cell, or removes it when it is a chosen one. A cell with one choice swaps
   * it (in an extra window only a choice whose time overlaps); a cell that holds more than one is double-booked, so the pick replaces neither and waits in the
   * sheet with the warning (UJ-15.E14).
   */
  protected async pick(cell: Cell, o: Offering): Promise<void> {
    if (!(this.canPick() || this.lateStaff()) || this.busy()) return;
    const own = cell.held.find((h) => h.offering.id === o.id);
    // One epoch of a whole-year series is never removed alone: the way forward is the coach or the offering's teacher (the hint is on the card).
    if (own) {
      if (own.offering.series?.wholeYear) return this.kept.set(offeringTitle(own.offering));
      return this.canPick() ? this.drop([own]) : undefined;
    }
    // An approved self module holds its window too (UJ-15.S21): the pick replaces neither.
    const { held, selfs } = rivals(cell, o);
    // Neither is one epoch of a whole-year series: a pick never ends it.
    if (held.length > 1 || selfs.length > 0 || held[0]?.offering.series?.wholeYear) {
      this.sheet.set({ offering: o, lines: [this.clashLine(held, selfs)], replace: '' });
      return;
    }
    const replace = held[0]?.enrolment.id ?? '';
    // An own time can overlap choices of other windows the swap does not free: warn before the tap (UJ-15.E20).
    if (isOwnTime(o)) {
      const swapped = new Set(held.map((h) => h.offering.id));
      const clashing = new Map<string, Cell['held'][number]>();
      for (const c of this.model()?.cells(o.fields?.weekday ?? 0) ?? [])
        for (const h of c.held)
          if (
            h.offering.id !== o.id &&
            !swapped.has(h.offering.id) &&
            h.offering.startsAt < o.endsAt &&
            o.startsAt < h.offering.endsAt
          )
            clashing.set(h.offering.id, h);
      if (clashing.size > 0) {
        this.sheet.set({
          offering: o,
          lines: [this.clashLine([...clashing.values()])],
          replace,
        });
        return;
      }
    }
    // Staff see the warnings of the pick before it is saved: with a rule or a closed window the sheet asks
    // for the comment first (UJ-16.S25); the student's own pick is saved at once and waits for a decision.
    if (this.behalfName()) {
      const info = await this.api.offeringInfo(o.id);
      // The choice the pick replaces is no clash: the save swaps it out in the same step.
      const left = withoutReplaced(info.warnings, info.clashWith, replace);
      const lines = warningLines(this.i18n, left.warnings, info.rules, left.clashes);
      if (lines.length > 0) {
        this.sheet.set({ offering: o, lines, replace });
        return;
      }
    }
    await this.change(async () => {
      const answer = await this.api.enrol(crypto.randomUUID(), o.id, replace);
      this.removed.set([]);
      return answer.plan;
    });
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
    await this.change(async () => {
      const answer = await this.api.enrol(crypto.randomUUID(), pending.offering.id, pending.replace, note);
      this.removed.set([]);
      return answer.plan;
    });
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

  /** The caller may propose a self module: the student, or a guardian for a child without a login. */
  protected readonly canPropose = computed(() => this.canAct() && !this.behalfName() && !this.binding());
  protected readonly proposeParams = computed(() => (this.api.child() ? { student: this.api.child() } : null));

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

  private async drop(held: Cell['held']): Promise<void> {
    await this.change(async () => {
      let plan: import('../../../../gen/schulkern/epochs/v1/plans').Plan | undefined;
      this.removed.set([]);
      for (const h of held) {
        const got = await this.api.withdraw(crypto.randomUUID(), h.enrolment.id);
        plan = got.plan;
        if (got.warnings.length > 0) {
          // The window closed meanwhile: nothing of this one, nor of the next, was removed.
          this.closedNow.set(true);
          break;
        }
        // Each one counts once it is gone: when a later one fails, the toast still brings back the earlier ones.
        const r = restoreOf(h.enrolment);
        if (undoable(this.api.behalf(), r))
          this.removed.update((list) => [...list, { id: h.offering.id, title: offeringTitle(h.offering), ...r }]);
      }
      return plan;
    });
  }

  /** *Rückgängig*: picks every removed offering again; what one failure leaves out stays in the toast. */
  protected async undo(): Promise<void> {
    if (this.removed().length === 0 || !this.canPick() || this.busy()) return;
    await this.change(async () => {
      let plan: import('../../../../gen/schulkern/epochs/v1/plans').Plan | undefined;
      for (const gone of this.removed()) {
        plan = (await this.api.restore(crypto.randomUUID(), gone.id, gone)).plan;
        this.removed.update((list) => list.filter((r) => r.id !== gone.id));
      }
      return plan;
    });
  }

  private async change(
    call: () => Promise<import('../../../../gen/schulkern/epochs/v1/plans').Plan | undefined>,
  ): Promise<void> {
    const m = this.model();
    if (!m) return;
    this.busy.set(true);
    this.closedNow.set(false);
    this.kept.set('');
    try {
      const plan = await call();
      if (plan) this.model.set(new PlanModel(m.grid, plan));
      this.error.set(false);
    } catch (e) {
      // The coach confirmed the plan meanwhile: the reload shows it with the hint, which is the answer.
      this.error.set(!planConfirmed(e));
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }
}
