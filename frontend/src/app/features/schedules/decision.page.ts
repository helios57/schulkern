import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ScheduleProblem, ScheduleRequest, ScheduleRequestState } from '../../../gen/schulkern/schedules/v1/schedules';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, value, zurichDateTime } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { HalfWeek } from './half-week';
import { addDays, changeText, count, countText, warningText } from './half-days';
import { requestChip } from './schedule.page';
import { SchedulesApi } from './schedules.api';

/**
 * The school admin's requests for other half-days (boards ScheduleDecision, ScheduleDecisionPhone; slice 5B.1; UJ-02.S1, E1): the open
 * ones with the week before and after, the effects and the rules they do not follow, *Bewilligen* or, over a rule, *Trotzdem
 * bewilligen* with a reason, and *Entschieden* with the mark *Ausnahme*. Live.
 */
@Component({
  selector: 'sk-schedule-decision-page',
  imports: [Button, Chip, HalfWeek, Icon, RouterLink],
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
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  private readonly picked = signal('');
  /** The request on the page: the picked one while it is open, else the oldest. */
  protected readonly current = computed(() => this.open().find((r) => r.id === this.picked()) ?? this.open()[0]);

  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly busy = signal(false);
  protected readonly sendFailed = signal(false);
  /** What the last decision did. */
  protected readonly done = signal('');

  protected readonly warnings = computed(
    () => this.current()?.preview?.warnings.map((w) => warningText(this.i18n, w)) ?? [],
  );
  /** The day does not lie in the student's enrollment any more: there is nothing to approve. */
  protected readonly gone = computed(
    () => this.current()?.preview?.problem === ScheduleProblem.SCHEDULE_PROBLEM_NOT_ENROLLED,
  );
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
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.requests();
      if (call !== this.latest) return;
      this.open.set(answer.open);
      this.decided.set(answer.decided);
      this.loaded.set(true);
      this.failed.set(false);
    } catch (error) {
      console.warn('the requests did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected pick(r: ScheduleRequest): void {
    this.picked.set(r.id);
    this.clear();
    this.done.set('');
  }

  private clear(): void {
    this.reason.set('');
    this.reasonMissing.set(false);
    this.sendFailed.set(false);
  }

  protected typed(event: Event): void {
    this.reason.set(value(event));
    this.reasonMissing.set(false);
  }

  protected async approve(r: ScheduleRequest): Promise<void> {
    if (this.busy()) return;
    if (this.warnings().length > 0 && !this.reason().trim()) {
      this.reasonMissing.set(true);
      return;
    }
    await this.decide(r, async () => {
      await this.api.approve(crypto.randomUUID(), r.id, r.preview?.scheduleVersion ?? 0n, this.reason().trim());
      const day = r.effectiveFrom!;
      return this.i18n.t('schedules.decide.approved', {
        name: r.studentFirstName,
        date: numericDate(day),
        last: numericDate(addDays(day, -1)),
      });
    });
  }

  /** Runs a decision: the lists load again, and the page says what was done and who was told. */
  private async decide(r: ScheduleRequest, run: () => Promise<string>): Promise<void> {
    const names = this.toldNames();
    this.busy.set(true);
    this.sendFailed.set(false);
    try {
      const text = await run();
      this.clear();
      this.picked.set('');
      this.done.set(names ? `${text} ${this.i18n.t('schedules.decide.informed', { names })}` : text);
    } catch (error) {
      console.warn('the decision was not stored', error);
      this.sendFailed.set(true);
      this.picked.set(r.id);
    } finally {
      this.busy.set(false);
      await this.load();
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
    const [before, after] = r.preview?.before ? [r.preview.before, r.preview.after] : [r.before, r.after];
    return `${count(before)} → ${countText(this.i18n, count(after))} · ${changeText(this.i18n, before, after)}`;
  }
  protected short(r: ScheduleRequest): string {
    return `${count(r.before)} → ${count(r.after)}: ${changeText(this.i18n, r.before, r.after)}`;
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
