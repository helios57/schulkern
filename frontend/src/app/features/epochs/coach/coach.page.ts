import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Coachee, GetCoacheePlanResponse, ListCoacheesResponse } from '../../../../gen/schulkern/epochs/v1/coach';
import { EnrolmentStatus, PlanState } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { DAYS, date } from '../teacher/offering-labels';
import { PlanModel, WEEKDAYS, offeringTitle, tenths } from '../plan/plan';
import { DecideApi } from '../decide/decide.api';
import { DecisionCard } from '../decide/decision-card';
import { DecisionList } from '../decide/decisions';
import { CoachApi } from './coach.api';
import { RowState, bandLabel, bandText, counts, freeWindows, initials, rowState, standing } from './coach';

/** The long names of the weekdays 1–5 (the plan dictionary). */
const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/**
 * The coach's plans (board CoachPlans, slice 2C.1; UJ-16.S2, S3, S4, E4): the coachees with the state of
 * their plan and the workload against the band, and one plan as a week with the actions *Plan bestätigen*
 * (pinned; below the school's minimum only with a reason), *Zurückgeben* with a note and the band of the
 * school's three. On a phone the list and the plan are two views with *Alle Coachees* between them. Live.
 */
@Component({
  selector: 'sk-coach-page',
  imports: [Chip, DecisionCard, Icon, RouterLink],
  templateUrl: './coach.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CoachApi);
  private readonly decide = inject(DecideApi);
  /** An epoch named in the address (`?epoch=`): until an epoch choice is drawn, the way to look at another one. */
  private readonly epochParam = inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '';
  /** A student named in the address (`?student=`, the link of a decision notice) opens her plan at once. */
  private readonly studentParam = inject(ActivatedRoute).snapshot.queryParamMap.get('student') ?? '';
  /** The enrolments of the open plan that wait for her decision, and the ones she decided here (slice 2C.2). */
  protected readonly waitingList = new DecisionList();

  protected readonly days = WEEKDAYS;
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

  protected readonly state = PlanState;
  protected readonly en = EnrolmentStatus;
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));
  protected readonly coachees = computed(() => this.list()?.coachees ?? []);
  protected readonly counts = computed(() => counts(this.coachees()));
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
  protected readonly firstName = computed(() => this.detail()?.firstName ?? '');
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
  protected readonly canConfirm = computed(() => this.inState().submitted);
  /** The coach may send the plan back: it is submitted or confirmed. */
  protected readonly canReturn = computed(() => this.inState().submitted || this.inState().confirmed);
  /** The plan is within its band: the hint is no warning. */
  protected readonly inBand = computed(() => {
    const d = this.detail();
    return !!d && d.hasPlan && standing(d).kind === 'in';
  });
  protected readonly hasPlanView = computed(() => !!this.detail()?.hasPlan);
  protected readonly bands = computed(() =>
    (this.detail()?.bands ?? []).map((b) => ({
      index: b.index,
      label: bandLabel(b, this.decimal()),
      on: b.index === this.detail()?.band,
    })),
  );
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
          : this.i18n.t('epochs.coach.hint.in', {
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
    // The plans, or an offering, changed somewhere: the list and the open plan follow.
    effect(() => {
      this.api.changes();
      void untracked(() => this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      this.list.set(await this.api.list(this.list()?.epoch?.id ?? this.epochParam));
      if (this.selected()) await this.loadDetail();
      this.failed.set(false);
    } catch (e) {
      console.warn('the coachees did not load', e);
      this.failed.set(true);
    }
  }

  private async loadDetail(): Promise<void> {
    const epoch = this.list()?.epoch?.id ?? '';
    const [detail, waiting] = await Promise.all([
      this.api.plan(this.selected(), epoch),
      this.decide.pending(epoch, '', this.selected()),
    ]);
    this.detail.set(detail);
    this.waitingList.merge(waiting);
  }

  protected rowState(c: Coachee): RowState {
    return rowState(c);
  }

  protected rowWs(c: Coachee): string {
    return this.i18n.t('epochs.coach.row.ws', {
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
    this.detail.set(undefined);
    this.waitingList.items.set([]);
    try {
      await this.loadDetail();
      this.error.set(false);
    } catch {
      this.error.set(true);
    }
  }

  /** *Alle Coachees*: back to the list on a phone. */
  protected back(): void {
    this.selected.set('');
    this.detail.set(undefined);
    this.waitingList.items.set([]);
  }

  /** Keeps the decided card on the page; the plan and the list load again. */
  protected decided(item: Parameters<DecisionList['decided']>[0]): void {
    this.waitingList.decided(item);
  }

  protected dayName(weekday: number): string {
    return this.i18n.t(LONG_DAYS[weekday - 1]);
  }

  protected title(o: Parameters<typeof offeringTitle>[0]): string {
    return offeringTitle(o);
  }

  /** "Theater": the other choices that hold the same window (a double booking, slice 2D.2). */
  protected others(
    held: readonly { offering: Parameters<typeof offeringTitle>[0] & { id: string } }[],
    id: string,
  ): string {
    return held
      .filter((h) => h.offering.id !== id)
      .map((h) => offeringTitle(h.offering))
      .join(', ');
  }

  /** "Lesetagebuch (1 WS), …": the choices without a fixed time. */
  protected nofixed(m: PlanModel): string {
    return [
      ...m.noFixedTime.map((n) => offeringTitle(n.offering)),
      ...m.selfNoFixed.map((s) => s.fields?.title ?? ''),
    ].join(', ');
  }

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

  /** A band of the school's three. */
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
