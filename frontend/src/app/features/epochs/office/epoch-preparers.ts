import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  linkedSignal,
  output,
  signal,
} from '@angular/core';
import { EpochPreparer } from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { EpochCopiesApi } from './epoch-copies.api';

/**
 * *Wer Epochen vorbereitet* (issue 559; REQ-CUST-ACAD-105; board Epochs): the school admin names the persons who may make an epoch, enter its dates,
 * copy once and undo their own copy. Each change is saved at once.
 */
@Component({
  selector: 'sk-epoch-preparers',
  imports: [Button, Icon],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="pr-t" data-e2e="preparers">
      <div>
        <h2 class="sk-h3 sk-m0" id="pr-t">{{ i18n.t('epochs.prepare.title') }}</h2>
        <div class="sk-help">{{ i18n.t('epochs.prepare.help') }}</div>
      </div>
      <ul class="sk-list">
        @for (p of shown(); track p.userId) {
          <li data-e2e="preparers.row">
            <span class="sk-list-main" data-e2e="preparers.name">{{ p.name }}</span>
            <button
              skButton
              variant="ghost"
              type="button"
              [disabled]="saving()"
              [attr.aria-label]="i18n.t('epochs.prepare.remove', { name: p.name })"
              (click)="save(without(p.userId))"
              data-e2e="preparers.remove"
            >
              <sk-icon name="close" />
            </button>
          </li>
        } @empty {
          <li class="sk-sm sk-muted" data-e2e="preparers.none">{{ i18n.t('epochs.prepare.none') }}</li>
        }
      </ul>
      <label class="sk-label" for="pr-add">{{ i18n.t('epochs.prepare.add') }}</label>
      <select
        #choice
        id="pr-add"
        class="sk-input"
        [disabled]="saving()"
        (change)="save([...ids(), value($event)]); choice.value = ''"
        data-e2e="preparers.add"
      >
        <option value="">{{ i18n.t('epochs.prepare.choose') }}</option>
        @for (c of open(); track c.userId) {
          <option [value]="c.userId">{{ c.name }}</option>
        }
      </select>
      <div class="sk-xs sk-muted" role="status" data-e2e="preparers.status">
        @if (saved()) {
          {{ i18n.t('epochs.timetable.setting.saved') }}
        }
      </div>
      @if (failed()) {
        <div class="sk-error" role="alert" data-e2e="preparers.failed">
          {{ i18n.t('epochs.timetable.setting.failed') }}
        </div>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EpochPreparers {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EpochCopiesApi);
  readonly preparers = input.required<readonly EpochPreparer[]>();
  readonly candidates = input.required<readonly EpochPreparer[]>();
  readonly changed = output<void>();
  protected readonly value = value;
  protected readonly shown = linkedSignal(() => this.preparers());
  protected readonly ids = computed(() => this.shown().map((p) => p.userId));
  protected readonly open = computed(() => this.candidates().filter((c) => !this.ids().includes(c.userId)));
  protected readonly saving = signal(false);
  protected readonly saved = signal(false);
  protected readonly failed = signal(false);

  protected without(id: string): string[] {
    return this.ids().filter((x) => x !== id);
  }

  protected async save(ids: string[]): Promise<void> {
    if (this.saving() || ids.includes('')) return;
    this.saving.set(true);
    this.saved.set(false);
    this.failed.set(false);
    try {
      this.shown.set(await this.api.savePreparers(ids));
      this.saved.set(true);
      this.changed.emit();
    } catch (error) {
      console.warn('who prepares the epochs was not saved', error);
      this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}
