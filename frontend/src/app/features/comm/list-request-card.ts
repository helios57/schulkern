import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { ListRequest } from '../../../gen/schulkern/comm/v1/list_requests';
import { StepUpCancelled, StepUp, needsStepUp } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts, onConnection } from '../../core/lazy-card';
import { numericDate, parseDate, value, zurichDateTime } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { commDictionary } from './comm.i18n';
import { isStale, refusal } from './labels';
import { ListRequestsApi, Seen } from './list-requests.api';

const MAX_HINT_DAYS = 30;

/**
 * *Eltern fragen* below a list with own fields (board ChildListRequest; slice 9B.22; REQ-CUST-GOV-094; UJ-17.S213, E214 to E216): how many families the questions reach
 * before they go out, and afterwards who is missing, the reminder, the last day, and the children who came to the list since. The server decides who may do it.
 */
@Component({
  selector: 'sk-list-request-card',
  imports: [Button, Chip, DateDots, Field, Icon, Input],
  providers: [ListRequestsApi],
  templateUrl: './list-request-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ListRequestCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListRequestsApi);
  private readonly stepUp = inject(StepUp);
  readonly listId = input.required<string>();
  readonly siteId = input.required<string>();
  readonly levelId = input.required<string>();
  readonly openingId = input.required<string>();
  protected readonly ready = cardTexts(['comm', commDictionary]);
  protected readonly value = value;
  protected readonly date = numericDate;
  protected readonly at = zurichDateTime;
  protected readonly request = signal<ListRequest | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly problem = signal('');
  protected readonly done = signal('');
  /** What is typed; undefined for what holds. */
  private readonly typedDay = signal<string | undefined>(undefined);
  private readonly typedHint = signal<string | undefined>(undefined);
  protected readonly editing = signal(false);
  protected readonly withdrawing = signal(false);
  /** The request as it was when she began: a change by somebody else meanwhile is not overwritten. */
  private seen: Seen | undefined;
  protected readonly day = computed(() => this.typedDay() ?? numericDate(this.request()?.answerUntil));
  protected readonly hint = computed(() => this.typedHint() ?? `${this.request()?.hintDays ?? 3}`);
  protected readonly sent = computed(() => !!this.request()?.announcementId);
  private readonly asked = computed(() => ({
    listId: this.listId(),
    siteId: this.siteId(),
    levelId: this.levelId(),
    openingId: this.openingId(),
  }));
  private loads = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      this.asked();
      untracked(() => void this.load());
    });
    effect(() => {
      this.listId();
      untracked(() => {
        this.close();
        this.done.set('');
        this.request.set(undefined);
      });
    });
    onConnection(() => void this.load());
  }

  private async load(): Promise<void> {
    const call = ++this.loads;
    try {
      const request = await this.api.get(this.asked());
      if (call !== this.loads) return;
      this.request.set(request);
      this.failed.set(false);
    } catch (error) {
      // Without the second factor the list itself is not there either, and the page asks for it.
      if (call !== this.loads || needsStepUp(error)) return;
      console.warn('the request of the list did not load', error);
      this.failed.set(true);
    }
  }

  protected typeDay(text: string): void {
    this.typedDay.set(text);
  }

  protected typeHint(text: string): void {
    this.typedHint.set(text);
  }

  protected begin(what: 'editing' | 'withdrawing'): void {
    this.seen = this.request();
    this[what].set(true);
  }

  protected close(): void {
    this.typedDay.set(undefined);
    this.typedHint.set(undefined);
    this.editing.set(false);
    this.withdrawing.set(false);
    this.problem.set('');
  }

  /** What is typed, or nothing and why. */
  private typed() {
    const day = parseDate(this.day());
    const hint = /^\d{1,2}$/.test(this.hint().trim()) ? Number(this.hint()) : -1;
    if (!day) this.problem.set(this.i18n.t('comm.error.answerUntil'));
    else if (hint < 0 || hint > MAX_HINT_DAYS) this.problem.set(this.i18n.t('comm.request.hint.wrong'));
    else return { day, hint };
    return undefined;
  }

  protected send(): Promise<void> {
    return this.run(async () => {
      const typed = this.typed();
      if (!typed) return;
      this.request.set(await this.stepUp.run(() => this.api.send(this.asked(), typed.day, typed.hint), 'comm.request'));
      this.close();
      this.done.set(this.i18n.t('comm.request.sent'));
    });
  }

  protected extend(): Promise<void> {
    return this.run(async () => {
      this.request.set(await this.stepUp.run(() => this.api.extend(this.asked()), 'comm.request'));
      this.done.set(this.i18n.t('comm.request.extended'));
    });
  }

  protected change(): Promise<void> {
    return this.run(async () => {
      const typed = this.typed();
      if (!typed) return;
      await this.api.change(this.seen!, typed.day, typed.hint);
      await this.load();
      this.close();
      this.done.set(this.i18n.t('comm.request.changed'));
    });
  }

  protected remind(): Promise<void> {
    return this.run(async () => {
      const { reminded } = await this.stepUp.run(() => this.api.remind(this.request()!), 'comm.request');
      await this.load();
      this.done.set(this.i18n.t('comm.request.reminded', { n: reminded }));
    });
  }

  protected cancel(): Promise<void> {
    return this.run(async () => {
      await this.api.cancel(this.seen!);
      await this.load();
      this.close();
      this.done.set(this.i18n.t('comm.request.withdrawn'));
    });
  }

  private async run(what: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    this.done.set('');
    try {
      await what();
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the request of the list was not handled', error);
      this.problem.set(isStale(error) ? this.i18n.t('comm.request.stale') : refusal(this.i18n, error));
      if (isStale(error)) {
        // She sees what holds now, beside what she typed, and says it again.
        await this.load();
        this.seen = this.request();
      }
    } finally {
      this.busy.set(false);
    }
  }
}
