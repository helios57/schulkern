import { ChangeDetectionStrategy, Component, computed, inject, input, model } from '@angular/core';
import { I18n } from '../../core/i18n/i18n';
import { toggled, weekRows } from './half-days';

let nextId = 0;

/** The ten half-days as switches of 44 px, mornings and afternoons (boards Schedule and SettingsSchool). */
@Component({
  selector: 'sk-half-pick',
  host: { class: 'sk-hd-pick' },
  template: `
    @for (row of rows(); track row.label; let i = $index) {
      <div class="sk-label sk-m0" [id]="id + i">{{ i18n.t(row.label) }}</div>
      <div class="sk-seg sk-hd-seg" role="group" [attr.aria-labelledby]="(labelledBy() + ' ' + id + i).trim()">
        @for (c of row.cells; track c.index) {
          <button
            type="button"
            [attr.aria-pressed]="week()[c.index] === '1'"
            (click)="week.set(flip(c.index))"
            data-e2e="halfdays.toggle"
            [attr.data-index]="c.index"
          >
            {{ i18n.t(c.day) }}
          </button>
        }
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HalfPick {
  protected readonly i18n = inject(I18n);
  protected readonly id = `sk-hd-${nextId++}-`;
  readonly week = model.required<string>();
  /** The ID of a text that says whose half-days these are. */
  readonly labelledBy = input('');
  protected readonly rows = computed(() => weekRows(this.week()));

  protected flip(index: number): string {
    return toggled(this.week(), index);
  }
}
