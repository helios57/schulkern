import { BackLink } from '../../../core/back-link';
import { EnrolmentRules } from './enrolment-rules';
import { EpochCopiesApi } from './epoch-copies.api';
import { EpochPreparers } from './epoch-preparers';
import { EpochCopy, ListEpochCopiesResponse } from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { SessionStore } from '../../../core/rpc/session.store';
import { PlacePrioritySetting } from './place-priority';
import { PlanOverviewSetting } from './plan-overview-setting';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { Epoch, EpochState, EpochYear, LeftOutOffering } from '../../../../gen/schulkern/epochs/v1/catalog';
import { zurichTime } from '../../../core/format/zurich-time';
import { EventStream } from '../../../core/rpc/events';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { DateDots } from '../../../ui/date-input';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { EpochsApi } from '../epochs.api';
import {
  EpochDraft,
  STATE_LOOK,
  checkDraft,
  dayMonth,
  draftOf,
  emptyDraft,
  epochToPrepare,
  outsideYear,
  rangeText,
  windowTooEarly,
} from './epochs';
import { StudyTimeName } from '../timetable/study-time-name';
import { TimetableSetting } from '../timetable/timetable-setting';

/** The live event of a change of the date of the year planning (scope school; slice 2D.21). */
const YEAR_EVENT = 'schulkern.epochs.v1.YearPlanningChanged';

/** The status line below the form: a text and its parameters. */
interface StatusLine {
  key: I18nKey;
  params?: Readonly<Record<string, string>>;
}

/**
 * The epochs of the school year (board Epochs, slice 2A.1; UJ-17.S29, E14, E15): the list with the
 * state that follows from the dates on the server's clock, and the form of the chosen epoch. An end
 * before the start and a closing week outside the epoch are refused; an overlap with another epoch
 * warns, and the school admin saves it only with a reason (EPOCHS_OVERLAP, ADR-23), which marks the
 * epoch and goes to the audit trail. *Verwerfen* drops unsaved input. A person the school admin named (issue 559) has the list, the form and
 * the copy, without the settings: the days until an offering is released, one copy of an epoch into another, and the undo of her own.
 */
@Component({
  selector: 'sk-epochs-page',
  imports: [
    DateDots,
    RouterLink,
    Button,
    Chip,
    Field,
    Icon,
    Input,
    EnrolmentRules,
    EpochPreparers,
    PlanOverviewSetting,
    PlacePrioritySetting,
    StudyTimeName,
    TimetableSetting,
    BackLink,
  ],
  templateUrl: './epochs.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EpochsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EpochsApi);
  private readonly copiesApi = inject(EpochCopiesApi);
  private readonly session = inject(SessionStore);
  private readonly asked = inject(ActivatedRoute).snapshot.queryParamMap.get('epoch');

  protected readonly value = value;
  protected readonly numeric = numericDate;
  protected readonly rangeText = rangeText;
  protected outside(e: Epoch): boolean {
    return outsideYear(e, this.yearFirst(), this.yearLast());
  }
  /** Only in the next school year: its window must open after the last day of the year of today. */
  protected tooEarly(e: Epoch): boolean {
    return (
      !!this.years().find((y) => y.id === this.listedYear())?.next &&
      windowTooEarly(e, this.years().find((y) => !y.next)?.lastDay)
    );
  }
  protected readonly look = STATE_LOOK;

  protected readonly epochs = signal<readonly Epoch[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  /** The school year the listed epochs belong to (the list follows the choice once it is loaded). */
  private readonly listedYear = signal('');
  private readonly yearFirst = signal<LocalDate | undefined>(undefined);
  private readonly yearLast = signal<LocalDate | undefined>(undefined);
  /** The school years to choose from (the one that holds today and the next one); one means no choice. */
  protected readonly years = signal<readonly EpochYear[]>([]);
  /** The school year shown and saved to: "" for the one that holds today. */
  protected readonly yearId = signal('');
  protected readonly hasNext = computed(() => this.years().some((y) => y.next));
  /** The server's refusal of the dates of an epoch of a school year: next to the first day or to the window. */
  protected readonly yearError = signal<'outside_year' | 'window_before_year' | null>(null);
  /** The last day of the school year that holds today, as the window of the next year must open after it. */
  protected readonly currentLast = computed(() => numericDate(this.years().find((y) => !y.next)?.lastDay));
  protected readonly yearRange = computed(() => rangeText(this.yearFirst(), this.yearLast()));
  /** The date *Einschreibung für das ganze Schuljahr ab* saved for the school year shown (slice 2D.21); unset without one. */
  protected readonly planningFrom = signal<LocalDate | undefined>(undefined);
  /** The date in its field, as typed (dd.MM.yyyy). */
  protected readonly planningDraft = signal('');
  protected readonly planningStatus = signal<StatusLine | null>(null);
  protected readonly planningError = signal<'date' | 'year_planning_date' | null>(null);
  protected readonly planningSaving = signal(false);
  private planningKey = crypto.randomUUID();
  /** "2026/27"; "" without a school year. */
  protected readonly year = computed(() => {
    const a = this.yearFirst();
    const b = this.yearLast();
    return a && b ? `${a.year}/${String(b.year % 100).padStart(2, '0')}` : '';
  });

  /** The epoch in the form: its ID, or "" for a new one. */
  protected readonly selected = signal('');
  protected readonly draft = signal<EpochDraft>(emptyDraft());
  protected readonly reason = signal('');
  /** The message of the notice when the dates of an epoch with released offerings change (slice 2D.2). */
  protected readonly message = signal('');
  /** The saved epoch in the form has released offerings: a change of its dates tells students, parents and teachers. */
  protected readonly tells = computed(
    () => (this.epochs().find((e) => e.id === this.selected())?.releasedCount ?? 0) > 0,
  );
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly status = signal<StatusLine | null>(null);
  /** One key per opened form: a repeated click or a retry after a lost answer saves once. */
  private key = crypto.randomUUID();

  /** *Angebote aus Epoche kopieren* (slice 2A.7): the epochs with offerings, latest first. */
  protected readonly sources = computed(() =>
    this.epochs()
      .filter((e) => e.id !== this.selected() && e.offeringCount > 0)
      .reverse(),
  );
  protected readonly copySource = signal('');
  protected readonly source = computed(
    () => this.sources().find((e) => e.id === this.copySource()) ?? this.sources()[0],
  );
  protected readonly copying = signal(false);
  /** Who copied into which epoch, and who prepares epochs (issue 559); null until it is loaded. */
  protected readonly copies = signal<ListEpochCopiesResponse | null>(null);
  /** The school admin has the settings and saves an overlap with a reason; who only prepares epochs does not. */
  protected readonly admin = computed(() => this.copies()?.admin ?? false);
  /** The copy that filled the epoch in the form. */
  protected readonly copied = computed(() => this.copies()?.copies.find((c) => c.epochId === this.selected()));
  protected readonly copiedText = computed(() => {
    const c = this.copied();
    if (!c) return '';
    const today = numericDate(this.session.me()?.today);
    const date = numericDate(c.copiedOn);
    return this.i18n.t(date === today ? 'epochs.copy.alreadyToday' : 'epochs.copy.already', {
      from: c.sourceNumber,
      name: c.copiedByName || this.i18n.t('epochs.copy.somebody'),
      date,
      time: c.copiedAt,
    });
  });
  /** *Angebote mit Einschreibungen kopieren*. */
  protected readonly withEnrolments = signal(false);
  /** The copy the question *Kopie rückgängig machen* was asked about: the undo names what the person saw, not what came in since. */
  protected readonly undoing = signal<EpochCopy | null>(null);
  /** Neither the school admin nor named: the page is not for her. */
  protected readonly denied = signal(false);
  /** A released offering keeps the days from whoever only prepares epochs. */
  protected readonly locked = computed(() => !!this.copies() && !this.admin() && this.tells());
  protected readonly copyStatus = signal<StatusLine | null>(null);
  /** What the last copy left out (UJ-17.E97): "Holzwerkstatt III · G1 (Lukas Meier)". */
  protected readonly copyLeft = signal<readonly string[]>([]);
  /** The copies without a lead teacher: theirs does not teach any more. */
  protected readonly copyNoLead = signal<readonly string[]>([]);

  protected readonly check = computed(() => checkDraft(this.draft(), this.epochs(), this.selected()));
  /** The number of the epoch in the form (the next one for a new epoch). */
  protected readonly number = computed(
    () => this.epochs().find((e) => e.id === this.selected())?.number ?? this.epochs().length + 1,
  );
  protected readonly isNew = computed(() => !this.epochs().some((e) => e.id === this.selected()));
  /** The released special days that the server found outside the new dates; empty until a save was held back. */
  protected readonly specialOutside = signal<readonly string[]>([]);
  protected readonly needsReason = computed(() => !!this.check().overlap || this.specialOutside().length > 0);
  protected readonly errReason = computed(() => this.tried() && this.needsReason() && !this.reason().trim());
  /** The banner's sentence about the overlap. */
  protected readonly overlapText = computed(() => {
    const o = this.check().overlap;
    if (!o) return '';
    const d = this.draft();
    return this.i18n.t('epochs.warn.text', {
      self: String(this.number()),
      selfRange: rangeText(parseDate(d.start), parseDate(d.end)),
      other: String(o.number),
      otherRange: o.range,
      from: dayMonth(o.from),
      to: numericDate(o.to),
    });
  });

  /** The four states and the mark between the window and the start, as the legend explains them. */
  protected readonly legend: readonly { key: I18nKey; text: I18nKey; look: (typeof STATE_LOOK)[EpochState] }[] = [
    { key: 'epochs.state.planned', text: 'epochs.legend.planned', look: STATE_LOOK[EpochState.EPOCH_STATE_PLANNED] },
    { key: 'epochs.state.open', text: 'epochs.legend.open', look: STATE_LOOK[EpochState.EPOCH_STATE_ENROLMENT_OPEN] },
    { key: 'epochs.state.closed', text: 'epochs.legend.closed', look: STATE_LOOK[EpochState.EPOCH_STATE_PLANNED] },
    { key: 'epochs.state.running', text: 'epochs.legend.running', look: STATE_LOOK[EpochState.EPOCH_STATE_RUNNING] },
    { key: 'epochs.state.done', text: 'epochs.legend.done', look: STATE_LOOK[EpochState.EPOCH_STATE_DONE] },
  ];

  constructor() {
    void this.load(true);
    effect(() => {
      this.copiesApi.changes();
      untracked(() => void this.loadCopies());
    });
    // A change of the date by another window of the school admin shows here at once (slice 2D.21).
    const live = inject(EventStream, { optional: true })
      ?.of(YEAR_EVENT)
      .subscribe(() => void this.load(false));
    inject(DestroyRef).onDestroy(() => live?.unsubscribe());
  }

  /**
   * Copies the offerings of the chosen source into the epoch of the form as drafts (UJ-17.S30); a new
   * epoch must be saved first (UJ-17.E16).
   */
  protected async copy(): Promise<void> {
    if (this.copying()) return;
    const withEnrolments = this.withEnrolments() && !!this.copies()?.enrolmentsPossible;
    this.copyLeft.set([]);
    this.copyNoLead.set([]);
    if (this.isNew()) {
      this.copyStatus.set({ key: 'epochs.copy.saveFirst' });
      return;
    }
    const src = this.source();
    if (!src) {
      this.copyStatus.set({ key: 'epochs.copy.noSource' });
      return;
    }
    this.copying.set(true);
    try {
      const answer = await this.api.copyEpochOfferings(crypto.randomUUID(), src.id, this.selected(), withEnrolments);
      await Promise.all([this.load(false), this.loadCopies()]);
      this.copyStatus.set({
        key: answer.copied === 1 ? 'epochs.copy.done.one' : 'epochs.copy.done',
        params: { n: String(answer.copied), from: String(src.number), to: String(this.number()) },
      });
      this.copyTaken.set(withEnrolments ? { n: answer.taken, out: answer.notTaken } : null);
      const row = (o: LeftOutOffering) =>
        [o.moduleTitle, o.groupLabel].filter((x) => x).join(' · ') +
        (o.teacherNames.length > 0 ? ` (${o.teacherNames.join(', ')})` : '');
      this.copyLeft.set(answer.leftOut.map(row));
      this.copyNoLead.set(answer.withoutLead.map(row));
    } catch (error) {
      console.warn('copying the offerings failed', error);
      const refused = error instanceof GrpcError ? error.message : '';
      // Somebody else copied at the same moment: the card says who and when.
      if (refused === 'copied') await Promise.all([this.load(false), this.loadCopies()]);
      this.copyStatus.set(
        refused === 'copied'
          ? null
          : { key: refused === 'other_year' ? 'epochs.copy.otherYear' : 'epochs.copy.failed' },
      );
    } finally {
      this.copying.set(false);
    }
  }

  /** What the last copy took along. */
  protected readonly copyTaken = signal<{ n: number; out: number } | null>(null);

  protected async loadCopies(): Promise<void> {
    try {
      this.copies.set(await this.copiesApi.list());
      this.denied.set(false);
    } catch (error) {
      if (error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED) {
        this.copies.set(null);
        this.denied.set(true);
        return;
      }
      console.warn('the copies did not load', error);
      this.failed.set(true);
    }
  }

  /** *Kopie rückgängig machen*: the drafts of the copy and the children taken along go, and the epoch can be copied into again. */
  protected async undo(): Promise<void> {
    const seen = this.undoing();
    if (this.copying() || !seen) return;
    this.copying.set(true);
    this.copyTaken.set(null);
    this.copyLeft.set([]);
    this.copyNoLead.set([]);
    try {
      const { removed } = await this.copiesApi.undo(crypto.randomUUID(), seen);
      this.copyStatus.set({
        key: removed === 1 ? 'epochs.copy.undone.one' : 'epochs.copy.undone',
        params: { n: String(removed) },
      });
    } catch (error) {
      console.warn('the copy was not taken back', error);
      const stale = error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
      this.copyStatus.set({ key: stale ? 'epochs.copy.undo.stale' : 'epochs.copy.undo.failed' });
    } finally {
      await Promise.all([this.load(false), this.loadCopies()]);
      this.undoing.set(null);
      this.copying.set(false);
    }
  }

  /** Shows the epochs of the current or of the next school year (slice 2D.26). */
  protected async chooseYear(next: boolean): Promise<void> {
    const id = this.years().find((y) => y.next === next)?.id ?? '';
    if (id === this.yearId() || (!next && this.yearId() === '')) return;
    this.yearId.set(next ? id : '');
    this.planningDraft.set('');
    this.planningStatus.set(null);
    this.planningError.set(null);
    await this.load(true);
  }

  private async load(pickFirst: boolean): Promise<void> {
    try {
      const answer = await this.api.listEpochs(this.yearId());
      this.years.set(answer.years);
      this.epochs.set(answer.epochs);
      this.listedYear.set(answer.yearId);
      this.yearFirst.set(answer.yearFirstDay);
      this.yearLast.set(answer.yearLastDay);
      this.planningFrom.set(answer.yearPlanningFrom);
      // The field follows the saved date unless the admin is typing another one.
      if (this.planningDraft() === '' || this.planningDraft() === numericDate(this.planningFromWas)) {
        this.planningDraft.set(numericDate(answer.yearPlanningFrom));
      }
      this.planningFromWas = answer.yearPlanningFrom;
      // ?epoch=<id> (the catalog's *Angebote aus Epoche kopieren*) opens that epoch, else the next one to prepare.
      const asked = answer.epochs.find((e) => e.id === this.asked);
      const first = asked ?? epochToPrepare(answer.epochs);
      if (pickFirst) {
        if (first) this.pick(first);
        else this.add();
      }
      this.failed.set(false);
    } catch (error) {
      console.warn('the epochs did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  private planningFromWas: LocalDate | undefined;

  /** Saves the date of the year planning; an empty field clears it (UJ-17.S82, E63). */
  protected async savePlanning(clear = false): Promise<void> {
    if (this.planningSaving()) return;
    const typed = clear ? '' : this.planningDraft().trim();
    const date = typed ? parseDate(typed) : undefined;
    if (typed && !date) {
      this.planningError.set('date');
      this.planningStatus.set(null);
      return;
    }
    this.planningSaving.set(true);
    try {
      const answer = await this.api.setYearPlanningDate(this.planningKey, this.yearId(), date);
      this.planningKey = crypto.randomUUID();
      this.planningError.set(null);
      await this.load(false);
      this.planningDraft.set(numericDate(answer.yearPlanningFrom));
      this.planningStatus.set({
        key: answer.yearPlanningFrom ? 'epochs.year.plan.saved' : 'epochs.year.plan.cleared',
        params: { time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' },
      });
    } catch (error) {
      console.warn('saving the year planning failed', error);
      const invalid = error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT;
      this.planningError.set(invalid && error.message === 'year_planning_date' ? 'year_planning_date' : null);
      this.planningStatus.set(invalid ? null : { key: 'epochs.year.plan.failed' });
      if (invalid && error.message !== 'year_planning_date') this.planningError.set('date');
      this.planningKey = crypto.randomUUID();
    } finally {
      this.planningSaving.set(false);
    }
  }

  /** *Bearbeiten* and *Neue Epoche*: the form stands below the list and the settings, so the page goes there. */
  protected show(e?: Epoch): void {
    if (e) this.pick(e);
    else this.add();
    const title = this.formTitle()?.nativeElement;
    title?.scrollIntoView({ block: 'start' });
    title?.focus({ preventScroll: true });
  }

  private readonly formTitle = viewChild<ElementRef<HTMLElement>>('formTitle');

  /** Opens the form of a saved epoch. */
  protected pick(e: Epoch): void {
    this.selected.set(e.id);
    this.draft.set(draftOf(e));
    this.fresh();
  }

  /** Opens the form of a new epoch. */
  protected add(): void {
    this.selected.set('');
    this.draft.set(emptyDraft());
    this.fresh();
  }

  private fresh(): void {
    this.copyStatus.set(null);
    this.copyLeft.set([]);
    this.copyNoLead.set([]);
    this.copyTaken.set(null);
    this.undoing.set(null);
    this.copySource.set('');
    this.reason.set('');
    this.specialOutside.set([]);
    this.message.set('');
    this.tried.set(false);
    this.status.set(null);
    this.yearError.set(null);
    this.key = crypto.randomUUID();
  }

  protected set(field: keyof EpochDraft, text: string): void {
    this.draft.update((d) => ({ ...d, [field]: text }));
    this.specialOutside.set([]);
    this.yearError.set(null);
    this.tried.set(false);
    this.status.set(null);
  }

  /** Verwerfen: the form shows the saved epoch again. */
  protected reset(): void {
    const saved = this.epochs().find((e) => e.id === this.selected());
    if (saved) this.pick(saved);
    else this.add();
    this.status.set({ key: 'epochs.status.reset' });
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    this.tried.set(true);
    const c = this.check();
    const d = this.draft();
    if (!d.start.trim() || !d.end.trim()) {
      this.status.set({ key: 'epochs.status.missingEnds' });
      return;
    }
    if (!c.dates) {
      this.status.set({ key: 'epochs.status.fix' });
      return;
    }
    if (c.overlap && !this.admin()) {
      this.status.set({ key: 'epochs.prepare.overlap' });
      return;
    }
    if (this.needsReason() && !this.reason().trim()) {
      this.status.set(null);
      return;
    }
    this.saving.set(true);
    try {
      const answer = await this.api.saveEpoch({
        idempotencyKey: this.key,
        id: this.selected(),
        yearId: this.yearId(),
        dates: c.dates,
        overrideReason: this.needsReason() ? this.reason().trim() : '',
        message: this.tells() ? this.message().trim() : '',
      });
      if (!answer.epoch) {
        // The server found an overlap the list did not show yet, or a special day outside the dates: the banner asks for the reason.
        this.specialOutside.set(answer.specialDays);
        await this.load(false);
        this.status.set(null);
        return;
      }
      const time = answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '';
      await this.load(false);
      this.pick(answer.epoch);
      this.status.set({
        key: answer.epoch.overridden ? 'epochs.status.savedOverride' : 'epochs.status.saved',
        params: { time },
      });
    } catch (error) {
      console.warn('saving the epoch failed', error);
      const invalid = error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT;
      this.yearError.set(
        invalid && (error.message === 'outside_year' || error.message === 'window_before_year') ? error.message : null,
      );
      const refused = error instanceof GrpcError ? error.message : '';
      this.status.set({
        key: invalid
          ? 'epochs.status.fix'
          : refused === 'epoch'
            ? 'epochs.status.same'
            : refused === 'overlap'
              ? 'epochs.prepare.overlap'
              : refused === 'released'
                ? 'epochs.prepare.locked'
                : 'epochs.status.failed',
      });
    } finally {
      this.saving.set(false);
    }
  }
}
