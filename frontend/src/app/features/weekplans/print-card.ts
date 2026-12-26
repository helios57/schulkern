import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { WeekPlanPaper } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n } from '../../core/i18n/i18n';
import { checked } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { MAX_AT_ONCE, WeekPlansApi } from './weekplans.api';

/**
 * *Drucken* of the week plans (boards WeekTasks, WeekTaskPlan; REQ-CUST-ACAD-099; UJ-16.S107): large or compact, filled or empty, with or without the look
 * back. An empty form is there for whoever makes the plans. A hidden look back is on no paper; only whoever can know of one reads that here.
 */
@Component({
  selector: 'sk-week-print',
  imports: [Button, Icon],
  template: `
    <form class="sk-card sk-form sk-wp-lead" aria-labelledby="wp-t-print" (submit)="print($event)" data-e2e="weekprint">
      <h2 class="sk-h3 sk-m0" id="wp-t-print">{{ i18n.t('weekplans.print') }}</h2>
      <fieldset class="sk-wp-set">
        <legend class="sk-vh">{{ i18n.t('weekplans.print.size') }}</legend>
        <label class="sk-check">
          <input
            type="radio"
            name="wp-paper"
            [checked]="!compact()"
            (change)="compact.set(false)"
            data-e2e="weekprint.large"
          />
          {{ i18n.t('weekplans.print.large') }}
        </label>
        <label class="sk-check">
          <input
            type="radio"
            name="wp-paper"
            [checked]="compact()"
            (change)="compact.set(true)"
            data-e2e="weekprint.compact"
          />
          {{ i18n.t('weekplans.print.compact') }}
        </label>
      </fieldset>
      @if (forms().length > 0) {
        <label class="sk-check">
          <input
            type="checkbox"
            [checked]="blank()"
            [disabled]="plans().length === 0"
            (change)="wantsEmpty.set(checked($event))"
            data-e2e="weekprint.empty"
          />
          {{ i18n.t('weekplans.print.empty') }}
        </label>
      }
      <label class="sk-check">
        <input
          type="checkbox"
          [checked]="reflection()"
          (change)="reflection.set(checked($event))"
          data-e2e="weekprint.reflection"
        />
        {{ i18n.t('weekplans.print.reflection') }}
      </label>
      @if (knowsHidden()) {
        <p class="sk-help sk-m0" data-e2e="weekprint.hidden">{{ i18n.t('weekplans.print.hidden') }}</p>
      }
      <div class="sk-actions">
        <button
          skButton
          variant="primary"
          type="submit"
          [disabled]="busy() || chosen().length === 0 || chosen().length > most"
          data-e2e="weekprint.go"
        >
          <sk-icon name="download" />{{ i18n.t('weekplans.print.go', { n: chosen().length }) }}
        </button>
        <button skButton (click)="closed.emit()" data-e2e="weekprint.close">{{ i18n.t('weekplans.cancel') }}</button>
      </div>
      @if (chosen().length > most) {
        <p class="sk-sm sk-m0" role="status" data-e2e="weekprint.many">
          {{ i18n.t('weekplans.atOnce', { max: most, n: chosen().length }) }}
        </p>
      }
      @if (failed()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="weekprint.failed">{{ i18n.t('weekplans.print.failed') }}</p>
      }
    </form>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekPrint {
  /** The plans to print. */
  readonly plans = input.required<readonly string[]>();
  /** The children an empty form can be for. */
  readonly forms = input<readonly string[]>([]);
  readonly knowsHidden = input(false);
  readonly closed = output<void>();
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  private readonly document = inject(DOCUMENT);
  protected readonly checked = checked;
  protected readonly most = MAX_AT_ONCE;
  protected readonly compact = signal(false);
  protected readonly wantsEmpty = signal(false);
  protected readonly blank = computed(
    () => this.forms().length > 0 && (this.wantsEmpty() || this.plans().length === 0),
  );
  protected readonly reflection = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly chosen = computed(() => (this.blank() ? this.forms() : this.plans()));

  protected async print(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      const paper = this.compact() ? WeekPlanPaper.WEEK_PLAN_PAPER_COMPACT : WeekPlanPaper.WEEK_PLAN_PAPER_LARGE;
      saveFile(this.document, await this.api.print([...this.chosen()], this.blank(), paper, this.reflection()));
    } catch (error) {
      console.warn('the week plans were not printed', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
