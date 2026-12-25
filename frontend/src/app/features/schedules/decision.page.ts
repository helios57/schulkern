import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  ListScheduleRequestsResponse,
  ScheduleProblem,
  ScheduleRequest,
  ScheduleRequestState,
} from '../../../gen/schulkern/schedules/v1/schedules';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, value, zurichDateTime } from '../../core/people/labels';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { HalfWeek } from './half-week';
import { addDays, changeText, count, countText, laterText, onlyMidday, warningText, weekText } from './half-days';
import { requestChip } from './schedule.page';
import { SchedulesApi } from './schedules.api';

/** What is typed on the page, with the request it belongs to: it never goes to another one. */
interface Draft {
  request: string;
  reason: string;
  /** *Ablehnen* was chosen: the page asks for the reason that the family reads. */
  rejecting: boolean;
  missing: boolean;
}
const EMPTY: Draft = { request: '', reason: '', rejecting: false, missing: false };

/**
 * The school admin's requests for other half-days (boards ScheduleDecision, ScheduleDecisionPhone; slice 5B.1; UJ-02.S1, E1): the open
 * ones with the week before and after, the effects and the rules they do not follow, *Bewilligen* or, over a rule, *Trotzdem
 * bewilligen* with a reason, and *Entschieden* with the mark *Ausnahme*. Live: a request that somebody else decides or withdraws stays
 * on the page, without its form (UJ-02.S14, E38).
 */
@Component({
  selector: 'sk-schedule-decision-page',
  imports: [BackLink, Button, Chip, HalfWeek, Icon, PeopleSearch, RouterLink],
  templateUrl: './decision.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ScheduleDecisionPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchedulesApi);
  protected readonly value = value;
  protected readonly numericDate = numericDate;

  protected readonly open = signal<readonly ScheduleRequest[]>([]);
  protected readonly decided = signal<readonly ScheduleRequest[]>([]);
  protected readonly search = new ListSearch();
  private readonly found = (list: readonly ScheduleRequest[]) =>
    this.search.find(list, (x) => [x.studentName, x.requestedByName]);
  protected readonly shownOpen = computed(() => this.found(this.open()));
  protected readonly shownDecided = computed(() => this.found(this.decided()));
  protected readonly hasMidday = signal(false);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  /** The request on the page: the oldest open one or the one she chose. It stays when somebody else decides it. */
  protected readonly current = signal<ScheduleRequest | undefined>(undefined);
  /** Who decided or withdrew the request on the page, and how: there is nothing to decide any more. */
  protected readonly settled = signal('');

  private readonly draft = signal<Draft>(EMPTY);
  /** The form of the request on the page. */
  protected readonly form = computed(() => this.formOf(this.current()?.id));
  protected readonly busy = signal(false);
  protected readonly sendFailed = signal(false);
  /** The timetable changed since the request came onto the page (UJ-02.E32): who approved what, and whether a decision was refused. */
  protected readonly stale = signal('');
  /** The request whose last decision the server refused: it is decided already, or its timetable changed. The page says so with what a
   *  load brings, however late that comes, until she turns to another request or decides again. */
  private refused = '';
  /** What the last decision did. */
  protected readonly done = signal('');

  protected readonly warnings = computed(
    () => this.current()?.preview?.warnings.map((w) => warningText(this.i18n, w)) ?? [],
  );
  /** The day does not lie in the student's enrollment any more: there is nothing to approve. */
  protected readonly gone = computed(
    () => this.current()?.preview?.problem === ScheduleProblem.SCHEDULE_PROBLEM_NOT_ENROLLED,
  );
  /** The first day is over: an approval changes weeks that have passed. */
  protected readonly past = computed(() => !this.settled() && !!this.current()?.preview?.inPast);
  /** The guardians with custody, the class teacher and the coach, who are told. */
  private readonly toldNames = computed(() => {
    const r = this.current();
    return [...(r?.familyNames ?? []), ...(r?.staffNames ?? [])].join(', ');
  });
  protected readonly told = computed(() =>
    this.toldNames() ? this.i18n.t('schedules.decide.told', { names: this.toldNames() }) : '',
  );

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    // A page that was left open shows the day of today when she comes back to it: a first day may be over by now.
    const document = inject(DOCUMENT);
    const back = () => {
      if (document.visibilityState === 'visible') void this.load();
    };
    document.addEventListener('visibilitychange', back);
    inject(DestroyRef).onDestroy(() => document.removeEventListener('visibilitychange', back));
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.requests();
      // While a decision runs the page stays as it is; it loads again afterwards.
      if (call !== this.latest || this.busy()) return;
      this.follow(answer);
      this.open.set(answer.open);
      this.decided.set(answer.decided);
      this.hasMidday.set(answer.hasMidday);
      this.loaded.set(true);
      this.failed.set(false);
    } catch (error) {
      console.warn('the requests did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  /** The request on the page after a load: still open, or decided by somebody else; without one the oldest comes onto the page. */
  private follow(answer: ListScheduleRequestsResponse): void {
    const shown = this.current();
    const now = answer.open.find((r) => r.id === shown?.id);
    const end = answer.decided.find((r) => r.id === shown?.id);
    if (now) {
      if (now.preview?.scheduleVersion !== shown?.preview?.scheduleVersion) {
        this.sendFailed.set(false);
        this.stale.set(this.staleText(now, answer.decided, this.refused === now.id));
      }
      this.current.set(now);
    } else if (end) {
      if (!this.settled()) {
        this.clear();
        this.done.set('');
        this.settled.set(this.settledText(end));
      }
      this.current.set(end);
    } else {
      this.turnTo(answer.open[0]);
    }
  }

  /** "Andrea Brunner hat das Gesuch für Leo Keller um 14:05 abgelehnt. Es ist nichts mehr zu entscheiden." */
  private settledText(r: ScheduleRequest): string {
    const key =
      r.state === ScheduleRequestState.SCHEDULE_REQUEST_STATE_WITHDRAWN
        ? 'schedules.decide.pulled'
        : r.state === ScheduleRequestState.SCHEDULE_REQUEST_STATE_REJECTED
          ? 'schedules.decide.settled.rejected'
          : 'schedules.decide.settled.approved';
    const time = r.decidedAt ? zurichTime(r.decidedAt.toISOString()) : '';
    const text = this.i18n.t(key, { name: r.decidedByName, child: r.studentName, time });
    return this.refused === r.id ? `${text} ${this.i18n.t('schedules.decide.stale.refused')}` : text;
  }

  /** "Die Halbtage von Mael haben sich inzwischen geändert. Karin Tobler hat um 14:05 das Gesuch von Reto Wyss bewilligt. …". */
  private staleText(r: ScheduleRequest, decided: readonly ScheduleRequest[], refused: boolean): string {
    const last = decided.find(
      (d) => d.studentId === r.studentId && d.state === ScheduleRequestState.SCHEDULE_REQUEST_STATE_APPROVED,
    );
    return [
      this.i18n.t('schedules.decide.stale', { name: r.studentFirstName }),
      last &&
        this.i18n.t('schedules.decide.stale.by', {
          name: last.decidedByName,
          time: last.decidedAt ? zurichTime(last.decidedAt.toISOString()) : '',
          guardian: last.requestedByName,
        }),
      refused && this.i18n.t('schedules.decide.stale.refused'),
      this.i18n.t('schedules.decide.stale.more'),
    ]
      .filter(Boolean)
      .join(' ');
  }

  protected pick(r: ScheduleRequest): void {
    // The answer of a decision that is on its way belongs to the request on the page.
    if (this.busy()) return;
    this.turnTo(r);
    this.done.set('');
  }

  private turnTo(r: ScheduleRequest | undefined): void {
    this.clear();
    this.refused = '';
    this.settled.set('');
    this.current.set(r);
  }

  private clear(): void {
    this.draft.set(EMPTY);
    this.sendFailed.set(false);
    this.stale.set('');
  }

  private formOf(request: string | undefined): Draft {
    const d = this.draft();
    return request && d.request === request ? d : { ...EMPTY, request: request ?? '' };
  }

  protected typed(r: ScheduleRequest, event: Event): void {
    this.draft.set({ ...this.formOf(r.id), reason: value(event), missing: false });
  }

  /** *Ablehnen* and *Zurück*: the reason of the one is not the reason of the other. */
  protected askReject(r: ScheduleRequest, on: boolean): void {
    this.draft.set({ ...EMPTY, request: r.id, rejecting: on });
  }

  /** The reason typed for this request; undefined, and the page says so, while a needed one is missing. */
  private reasonFor(r: ScheduleRequest, needed: boolean): string | undefined {
    const form = this.formOf(r.id);
    const reason = form.reason.trim();
    if (reason || !needed) return reason;
    this.draft.set({ ...form, missing: true });
    return undefined;
  }

  protected async approve(r: ScheduleRequest): Promise<void> {
    const reason = this.busy() ? undefined : this.reasonFor(r, (r.preview?.warnings.length ?? 0) > 0);
    if (reason === undefined) return;
    await this.decide(r, async () => {
      await this.api.approve(crypto.randomUUID(), r.id, r.preview?.scheduleVersion ?? 0n, reason);
      const day = r.preview?.changesFrom ?? r.effectiveFrom!;
      return this.i18n.t('schedules.decide.approved', {
        name: r.studentFirstName,
        date: numericDate(day),
        last: numericDate(addDays(day, -1)),
      });
    });
  }

  protected async reject(r: ScheduleRequest): Promise<void> {
    const reason = this.busy() ? undefined : this.reasonFor(r, true);
    if (reason === undefined) return;
    await this.decide(r, async () => {
      await this.api.reject(crypto.randomUUID(), r.id, reason);
      return this.i18n.t('schedules.decide.rejected', { name: r.studentFirstName });
    });
  }

  /** Runs a decision: the lists load again, and the page says what was done and who was told. */
  private async decide(r: ScheduleRequest, run: () => Promise<string>): Promise<void> {
    const names = this.toldNames();
    this.busy.set(true);
    this.sendFailed.set(false);
    this.stale.set('');
    this.refused = '';
    try {
      const text = await run();
      this.turnTo(undefined);
      this.done.set(names ? `${text} ${this.i18n.t('schedules.decide.informed', { names })}` : text);
    } catch (error) {
      console.warn('the decision was not stored', error);
      const code = error instanceof GrpcError ? error.code : undefined;
      // Nothing is stored: the timetable changed since the preview, a rule did, or somebody else was faster. The load says which.
      if (code === GrpcStatus.ABORTED || code === GrpcStatus.FAILED_PRECONDITION) this.refused = r.id;
      else this.sendFailed.set(true);
    } finally {
      this.busy.set(false);
      await this.load();
      if (this.refused === r.id && !this.stale() && !this.settled()) this.sendFailed.set(true);
    }
  }

  protected title(r: ScheduleRequest): string {
    return [r.studentName, r.className].filter(Boolean).join(', ');
  }
  protected meta(r: ScheduleRequest): string {
    return this.i18n.t('schedules.decide.meta', { date: numericDate(r.effectiveFrom), name: r.requestedByName });
  }
  protected over(r: ScheduleRequest): string {
    return this.i18n.t('schedules.decide.by', { name: r.requestedByName, when: zurichDateTime(r.requestedAt) });
  }
  /** The change on the timetable of now; the wished one while the day lies outside the enrollment. */
  protected change(r: ScheduleRequest): string {
    if (this.pointless(r)) return this.i18n.t('schedules.midday.off');
    const [before, after] = this.weeks(r);
    return `${count(before)} → ${countText(this.i18n, count(after))} · ${laterText(this.i18n, changeText(this.i18n, before, after, this.hasMidday()), r.effectiveFrom, r.preview?.changesFrom)}`;
  }
  protected short(r: ScheduleRequest): string {
    if (this.pointless(r)) return this.i18n.t('schedules.midday.off');
    const [before, after] = [weekText(r.before, r.beforeMiddays), weekText(r.after, r.afterMiddays)];
    return `${count(before)} → ${count(after)}: ${changeText(this.i18n, before, after, this.hasMidday())}`;
  }
  /** Only the midday was asked for, and the school has none any more: there is nothing to approve. */
  protected pointless(r: ScheduleRequest): boolean {
    return !this.hasMidday() && onlyMidday(r);
  }
  /** The weeks on the timetable of now; the wished ones while the day lies outside the enrollment. */
  protected weeks(r: ScheduleRequest): [string, string] {
    const p = r.preview?.before ? r.preview : r;
    return [weekText(p.before, p.beforeMiddays), weekText(p.after, p.afterMiddays)];
  }
  protected quoted(text: string): string {
    return `«${text}»`;
  }
  protected when(at: Date | undefined): string {
    return zurichDateTime(at);
  }
  protected chip(r: ScheduleRequest) {
    return requestChip(r.state);
  }
  protected reasonOf(r: ScheduleRequest): string {
    return (
      (r.state === ScheduleRequestState.SCHEDULE_REQUEST_STATE_REJECTED ? r.rejectReason : r.overrideReason) || '–'
    );
  }
}
