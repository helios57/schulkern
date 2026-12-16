import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition, SeriesEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';

/**
 * *Aus der Reihe abmelden* (board CoachPlans, slice 2D.23; UJ-16.S38, E31; REQ-CUST-ACAD-047): the coach ends a student's
 * enrolments in a whole-year series from an epoch on, with a required reason; *Für diese Epoche abmelden* (slice 2D.24;
 * UJ-16.S39) ends only the epoch of the plan that is open, for example for a camp. The panel names the epochs that end and
 * those that stay before it saves; nothing else on the plan changes (a confirmed plan stays confirmed).
 */
@Component({
  selector: 'sk-series-removal',
  imports: [Button],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!opened()) {
      <div class="sk-actions">
        <button
          skButton
          type="button"
          class="sk-self-start"
          (click)="open(false)"
          [attr.aria-label]="i18n.t('epochs.series.one.label', { title: title() })"
          data-e2e="coach.series.openOne"
        >
          {{ i18n.t('epochs.series.one') }}
        </button>
        <button
          skButton
          type="button"
          class="sk-self-start"
          (click)="open(true)"
          [attr.aria-label]="i18n.t('epochs.series.open.label', { title: title() })"
          data-e2e="coach.series.open"
        >
          {{ i18n.t('epochs.series.open') }}
        </button>
      </div>
    } @else {
      <section
        class="sk-card sk-vstack sk-vstack--tight"
        [attr.aria-label]="i18n.t('epochs.series.title', { title: title() })"
        data-e2e="coach.series"
      >
        <h3 class="sk-h3 sk-m0">
          {{ i18n.t(fromOn() ? 'epochs.series.title' : 'epochs.series.one.title', { title: title() }) }}
        </h3>
        @if (fromOn()) {
          <div class="sk-field">
            <label class="sk-label" [for]="'cs-from-' + offeringId()">{{ i18n.t('epochs.series.from.label') }}</label>
            <select
              class="sk-input"
              [id]="'cs-from-' + offeringId()"
              (change)="from.set(+value($event))"
              data-e2e="coach.series.from"
            >
              @for (h of choices(); track h.epochNumber) {
                <option [value]="h.epochNumber" [selected]="h.epochNumber === start()">
                  {{ i18n.t('epochs.series.from', { n: h.epochNumber }) }}
                </option>
              }
            </select>
          </div>
        }
        <div class="sk-sm" data-e2e="coach.series.ending">
          {{ i18n.t('epochs.series.ending', { list: list(ending()) }) }}
        </div>
        @if (staying().length > 0) {
          <div class="sk-sm sk-muted" data-e2e="coach.series.staying">
            {{ i18n.t('epochs.series.staying', { list: list(staying()) }) }}
          </div>
        }
        <div class="sk-field">
          <label class="sk-label" [for]="'cs-reason-' + offeringId()">{{ i18n.t('epochs.series.reason') }}</label>
          <textarea
            class="sk-input"
            rows="2"
            maxlength="500"
            [id]="'cs-reason-' + offeringId()"
            [attr.aria-invalid]="reasonMissing()"
            [value]="reason()"
            (input)="setReason($event)"
            data-e2e="coach.series.reason"
          ></textarea>
          @if (reasonMissing()) {
            <div class="sk-error" role="alert" data-e2e="coach.series.error">
              {{ i18n.t('epochs.series.reason.missing') }}
            </div>
          }
          @if (failed()) {
            <div class="sk-error" role="alert" data-e2e="coach.series.failed">{{ i18n.t('epochs.series.failed') }}</div>
          }
        </div>
        <div class="sk-actions">
          <button
            skButton
            variant="primary"
            type="button"
            [disabled]="busy()"
            (click)="confirm()"
            data-e2e="coach.series.confirm"
          >
            {{ i18n.t('epochs.series.confirm') }}
          </button>
          <button skButton type="button" [disabled]="busy()" (click)="opened.set(false)" data-e2e="coach.series.cancel">
            {{ i18n.t('epochs.series.cancel') }}
          </button>
        </div>
      </section>
    }
  `,
})
export class SeriesRemoval {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanServiceDefinition;

  /** The student and any offering of her whole-year series. */
  readonly studentId = input.required<string>();
  readonly offeringId = input.required<string>();
  readonly title = input('');
  /** The number of the epoch of the plan that is open: the choice starts there. */
  readonly epochNumber = input(0);
  /** The series ended some of her enrolments. */
  readonly removed = output<void>();

  protected readonly opened = signal(false);
  /** The panel ends the epochs from the chosen one on (*Aus der Reihe abmelden*), else the epoch of the open plan alone. */
  protected readonly fromOn = signal(true);
  private readonly held = signal<readonly SeriesEnrolment[]>([]);
  protected readonly from = signal(0);
  protected readonly reason = signal('');
  protected readonly busy = signal(false);
  protected readonly reasonMissing = signal(false);
  protected readonly failed = signal(false);

  /** The epochs that can be chosen: her enrolments in an epoch that has not ended. */
  protected readonly choices = computed(() => this.held().filter((h) => !h.ended));
  protected readonly start = computed(() => {
    const own = this.choices().find((h) => h.epochNumber === this.epochNumber());
    return this.from() || own?.epochNumber || this.choices()[0]?.epochNumber || 0;
  });
  protected readonly ending = computed(() =>
    this.held()
      .filter((h) => (this.fromOn() ? h.epochNumber >= this.start() : h.epochNumber === this.start()))
      .map((h) => h.epochNumber),
  );
  protected readonly staying = computed(() =>
    this.held()
      .filter((h) => (this.fromOn() ? h.epochNumber < this.start() : h.epochNumber !== this.start()))
      .map((h) => h.epochNumber),
  );

  protected list(numbers: readonly number[]): string {
    return numbers.join(', ');
  }

  protected value(event: Event): string {
    return (event.target as HTMLSelectElement).value;
  }

  protected setReason(event: Event): void {
    this.reason.set((event.target as HTMLTextAreaElement).value);
    this.reasonMissing.set(false);
  }

  protected async open(fromOn: boolean): Promise<void> {
    try {
      const got = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.getSeriesEnrolments, {
          studentId: this.studentId(),
          offeringId: this.offeringId(),
        }),
      );
      this.held.set(got.enrolments);
      this.fromOn.set(fromOn);
      this.from.set(fromOn ? 0 : this.epochNumber());
      this.opened.set(true);
    } catch (error) {
      console.warn('the series did not load', error);
    }
  }

  protected async confirm(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await firstValueFrom(
        this.transport.request(this.service, this.service.methods.removeFromSeries, {
          idempotencyKey: crypto.randomUUID(),
          studentId: this.studentId(),
          offeringId: this.offeringId(),
          fromEpochNumber: this.start(),
          onlyThisEpoch: !this.fromOn(),
          reason: this.reason(),
        }),
      );
      this.opened.set(false);
      this.reason.set('');
      this.removed.emit();
    } catch (error) {
      if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT && error.message === 'reason') {
        this.reasonMissing.set(true);
      } else {
        console.warn('the removal failed', error);
        this.failed.set(true);
      }
    } finally {
      this.busy.set(false);
    }
  }
}
