import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import { WEEKDAYS, weekdayName } from '../format/weekdays';
import { I18n } from '../i18n/i18n';

/** The weekdays of a setting, Monday to Friday, as checkboxes: `<sk-weekday-pick legend="Fährt am" [days]="d.days" (picked)="…" />`. */
@Component({
  selector: 'sk-weekday-pick',
  template: `
    <fieldset class="sk-dl-set" [attr.aria-describedby]="error() ? id + '-error' : null">
      <legend class="sk-label">{{ legend() }}</legend>
      <div class="sk-dl-week">
        @for (day of weekdays; track day) {
          <label class="sk-check">
            <input
              type="checkbox"
              [attr.aria-label]="name(day)"
              [checked]="days().includes(day)"
              (change)="toggle(day)"
              [attr.data-e2e]="testId() + '.day-' + day"
            />
            {{ short(day) }}
          </label>
        }
      </div>
      @if (error(); as text) {
        <span class="sk-error" [id]="id + '-error'" role="alert">{{ text }}</span>
      }
    </fieldset>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekdayPick {
  private static next = 0;
  private readonly i18n = inject(I18n);
  protected readonly weekdays = WEEKDAYS;
  protected readonly id = `sk-weekdays-${WeekdayPick.next++}`;
  readonly legend = input.required<string>();
  readonly days = input.required<readonly number[]>();
  readonly error = input('');
  /** The start of the test selectors: `<testId>.day-1`. */
  readonly testId = input.required<string>();
  readonly picked = output<number[]>();

  protected name(day: number): string {
    return weekdayName(day, this.i18n.locale());
  }

  protected short(day: number): string {
    return weekdayName(day, this.i18n.locale(), 'short');
  }

  protected toggle(day: number): void {
    this.picked.emit(WEEKDAYS.filter((d) => (d === day) !== this.days().includes(d)));
  }
}
