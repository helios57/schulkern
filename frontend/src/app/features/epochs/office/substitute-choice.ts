import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal, output } from '@angular/core';
import type { TeamColleague, TeamDuty } from '../../../../gen/schulkern/epochs/v1/teamday';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';

/** Who stands in for one offering or coaching of the day: whoever is there and not assigned comes first, and everybody of the team can be chosen. */
@Component({
  selector: 'sk-substitute-choice',
  imports: [Button],
  template: `
    <div class="sk-field">
      <label class="sk-label" [for]="id()">{{ i18n.t('epochs.td.choose', { what: what() }) }}</label>
      <div class="sk-cluster">
        <select class="sk-input sk-grow sk-min0" [id]="id()" (change)="chosen.set(value($event))" data-e2e="td.sub">
          <option value="" [selected]="!chosen()">{{ i18n.t('epochs.td.nobody') }}</option>
          @if (free().length > 0) {
            <optgroup [label]="i18n.t('epochs.td.group.free')">
              @for (p of free(); track p.id) {
                <option [value]="p.id" [selected]="p.id === chosen()">{{ p.name }}</option>
              }
            </optgroup>
          }
          <optgroup [label]="i18n.t('epochs.td.group.all')">
            @for (p of others(); track p.id) {
              <option [value]="p.id" [selected]="p.id === chosen()">{{ p.name }}</option>
            }
          </optgroup>
        </select>
        <button
          skButton
          [disabled]="busy() || chosen() === duty().substituteId"
          (click)="entered.emit(chosen())"
          data-e2e="td.sub.save"
        >
          {{ i18n.t('epochs.td.enter') }}
        </button>
      </div>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SubstituteChoice {
  protected readonly i18n = inject(I18n);
  protected readonly value = value;
  readonly duty = input.required<TeamDuty>();
  /** The place on the page, so an ID stands once. */
  readonly at = input.required<string>();
  readonly what = input.required<string>();
  readonly free = input<readonly TeamColleague[]>([]);
  readonly all = input.required<readonly TeamColleague[]>();
  readonly busy = input(false);
  readonly entered = output<string>();
  protected readonly id = computed(() => `td-sub-${this.at()}-${this.duty().id}`);
  protected readonly others = computed(() => this.all().filter((p) => !this.free().some((f) => f.id === p.id)));
  private readonly stored = computed(() => this.duty().substituteId);
  /** What somebody chose, until the stored one changes; the page may read again meanwhile. */
  protected readonly chosen = linkedSignal(() => this.stored());
}
