import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { Icon, IconName } from '../../ui/icon';
import { HalfDayState, weekRows } from './half-days';

const LOOK: Readonly<Record<HalfDayState, { icon: IconName; word: I18nKey }>> = {
  on: { icon: 'check', word: 'schedules.state.on' },
  new: { icon: 'plus', word: 'schedules.state.new' },
  gone: { icon: 'close', word: 'schedules.state.gone' },
  off: { icon: 'minus', word: 'schedules.state.off' },
};

/** A week in half-days (boards Schedule and ScheduleDecision): mornings, middays and afternoons, Monday to Friday, each with an icon and a word. */
@Component({
  selector: 'sk-half-week',
  imports: [Icon],
  host: { class: 'sk-hd-week' },
  template: `
    @for (row of rows(); track row.label) {
      <div class="sk-xs sk-muted sk-strong">{{ i18n.t(row.label) }}</div>
      <ul [attr.aria-label]="i18n.t(row.label)" class="sk-hd-row">
        @for (c of row.cells; track c.index) {
          <li
            class="sk-slot sk-hd-cell"
            [class.sk-slot--pending]="c.state === 'new'"
            [class.sk-slot--warn]="c.state === 'gone'"
            [class.sk-slot--free]="c.state === 'off'"
            [attr.data-e2e]="row.midday ? 'halfdays.noon' : 'halfdays.cell'"
            [attr.data-index]="c.index"
            [attr.data-state]="c.state"
          >
            <span>{{ i18n.t(c.day) }}</span><sk-icon [name]="look[c.state].icon" /><span class="sk-vh">{{
              i18n.t(look[c.state].word)
            }}</span>
          </li>
        }
      </ul>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HalfWeek {
  protected readonly i18n = inject(I18n);
  protected readonly look = LOOK;
  /** The week as `weekText` makes it. */
  readonly before = input.required<string>();
  /** The week after a change; the same week without one. */
  readonly after = input<string>();
  /** Shows the middays. */
  readonly midday = input(false);
  protected readonly rows = computed(() => weekRows(this.before(), this.after() ?? this.before(), this.midday()));
}
