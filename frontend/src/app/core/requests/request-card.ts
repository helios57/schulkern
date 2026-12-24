import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, output, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { OverrideRequest, OverrideStatus } from '../../../gen/schulkern/core/v1/override';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { zurichDay } from '../people/labels';
import {
  absentText,
  answerText,
  effectText,
  factsText,
  freeText,
  isOpen,
  kindText,
  ownerText,
  silent,
  warningText,
  whatText,
} from './request';
import { RequestsApi } from './requests.api';

/**
 * One request to the owner of a soft rule (boards Requests, RequestsPhone, CoachPlans, TeacherModule; slice 2D.4;
 * UJ-15.E2, UJ-16.S24, UJ-17.S45, S46, E21): who asks, for whom, what, the warnings and the owner, and, for the one who
 * may decide it, the reason and *Annehmen* / *Zurückweisen*. Both need a reason. A request that is decided reads the
 * decision.
 */
@Component({
  selector: 'sk-request',
  imports: [Chip, Icon],
  templateUrl: './request-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RequestCard {
  protected readonly i18n = inject(I18n);
  private readonly gone = inject(DestroyRef);
  private readonly api = inject(RequestsApi);

  readonly request = input.required<OverrideRequest>();
  /** The detail adds what the request changes. */
  readonly detail = input(false);
  /** The request as decided; the list reloads. */
  readonly decided = output<OverrideRequest>();

  protected readonly reason = signal('');
  protected readonly missing = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected readonly open = computed(() => isOpen(this.request()));
  protected readonly approved = computed(() => this.request().status === OverrideStatus.OVERRIDE_STATUS_APPROVED);
  protected readonly what = computed(() => whatText(this.i18n, this.request()));
  protected readonly kind = computed(() => kindText(this.i18n, this.request()));
  protected readonly effect = computed(() => effectText(this.i18n, this.request()));
  protected readonly answers = computed(() => this.request().answers.map((a) => answerText(this.i18n, a)));
  protected readonly facts = computed(() => factsText(this.i18n, this.request()));
  protected readonly absent = computed(() => absentText(this.i18n, this.request()));
  protected readonly free = computed(() => freeText(this.i18n, this.request()));
  protected readonly silent = computed(() => silent(this.request()));
  protected readonly warnings = computed(() => this.request().warnings.map((w) => warningText(this.i18n, w)));
  protected readonly owner = computed(() =>
    this.i18n.t('requests.owner.label', {
      owner: ownerText(this.i18n, this.request().ownerRole, this.request().ownerNames),
    }),
  );
  protected readonly when = computed(() => zurichDay(this.request().decidedAt));
  /** The decision line: a request that closed itself says so (ReasonSuperseded) instead of quoting a reason. */
  protected readonly decision = computed(() => {
    const r = this.request();
    return this.i18n.t(r.decisionReason === 'superseded' ? 'requests.superseded' : 'requests.decidedBy', {
      name: r.deciderName,
      when: this.when(),
      reason: r.decisionReason,
    });
  });

  protected typed(event: Event): void {
    this.reason.set((event.target as HTMLTextAreaElement).value);
    this.missing.set(false);
  }

  protected async decide(approve: boolean): Promise<void> {
    if (this.busy() || !this.open()) return;
    const reason = this.reason().trim();
    if (!reason) {
      this.missing.set(true);
      return;
    }
    this.busy.set(true);
    try {
      const done = await this.api.decide(crypto.randomUUID(), this.request().id, approve, reason);
      this.error.set('');
      // A live change may have taken the card meanwhile: then nobody listens any more.
      if (done && !this.gone.destroyed) this.decided.emit(done);
    } catch (e) {
      this.error.set(this.i18n.t(errorKey(e)));
    } finally {
      this.busy.set(false);
    }
  }
}

/** The text of a decision that did not go through: it says why, and the request stays open. */
function errorKey(
  e: unknown,
): 'requests.error' | 'requests.error.gone' | 'requests.error.decided' | 'requests.error.denied' {
  if (!(e instanceof GrpcError)) return 'requests.error';
  if (e.code === GrpcStatus.PERMISSION_DENIED) return 'requests.error.denied';
  if (e.code === GrpcStatus.FAILED_PRECONDITION && e.message === 'decided') return 'requests.error.decided';
  if (e.code === GrpcStatus.NOT_FOUND || e.code === GrpcStatus.FAILED_PRECONDITION) return 'requests.error.gone';
  return 'requests.error';
}
