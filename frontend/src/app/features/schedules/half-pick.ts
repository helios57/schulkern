import { ChangeDetectionStrategy, Component, computed, inject, input, model } from '@angular/core';
import { I18n } from '../../core/i18n/i18n';
import { middayOf, thereAtMidday, toggled, weekRows } from './half-days';

let nextId = 0;

/** What a switch of the middays says to somebody who does not see the others. */
const LABEL = {
  included: 'schedules.midday.included',
  free: 'schedules.halfDay.midday',
  none: 'schedules.midday.none',
} as const;

/**
 * The ten half-days as switches of 44 px, mornings and afternoons (boards Schedule and SettingsSchool), and between them the middays of a school that
 * has one: with both half-days of a day the midday is included, with one it is a switch, with none it does not exist (REQ-CUST-ACAD-003).
 */
@Component({
  selector: 'sk-half-pick',
  host: { class: 'sk-hd-pick' },
  template: `
    @for (row of rows(); track row.label; let i = $index) {
      <div class="sk-label sk-m0" [id]="id + i">{{ i18n.t(row.label) }}</div>
      <div class="sk-seg sk-hd-seg" role="group" [attr.aria-labelledby]="(labelledBy() + ' ' + id + i).trim()">
        @for (c of row.cells; track c.index; let day = $index) {
          @if (row.midday) {
            <button
              type="button"
              [attr.aria-pressed]="there(day)"
              [attr.aria-disabled]="how(day) !== 'free' || null"
              [attr.aria-label]="i18n.t(LABEL[how(day)], { day: i18n.t(c.day) })"
              (click)="how(day) === 'free' && week.set(flip(c.index))"
              data-e2e="halfdays.midday"
              [attr.data-day]="day"
            >
              {{ i18n.t(c.day) }}
            </button>
          } @else {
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
  /** Shows the middays. */
  readonly midday = input(false);
  protected readonly rows = computed(() => weekRows(this.week(), undefined, this.midday()));
  protected readonly LABEL = LABEL;

  protected how(day: number) {
    return middayOf(this.week(), day);
  }
  protected there(day: number): boolean {
    return thereAtMidday(this.week(), day);
  }

  protected flip(index: number): string {
    return toggled(this.week(), index);
  }
}
