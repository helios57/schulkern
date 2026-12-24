import { ChangeDetectionStrategy, Component, computed, inject, input, viewChild } from '@angular/core';
import { ReportChoice, ReportFilter } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { PlaceChoice, PlaceFilter, shownChoice } from '../../../core/lists/place-filter';
import { value } from '../../../core/people/labels';
import { Field, Input } from '../../../ui/field';
import { ReportsApi } from './reports.api';

const NOTHING: ReportChoice = { siteId: '', levelId: '', coachUserId: '' };

/**
 * The filter of the evaluations (issue 470; UJ-17.S151; board CoachReports): the one of the school's lists, the site first, then the levels there, and in the
 * view of the whole school the coaches there. What is chosen is kept for the person.
 */
@Component({
  selector: 'sk-report-filter',
  imports: [Field, Input, PlaceFilter],
  template: `
    <sk-place-filter
      [sites]="filter().sites"
      [levels]="filter().levels"
      [pairs]="pairs()"
      [choice]="choice()"
      (picked)="pickPlace($event)"
      data-e2e="cr.filter"
      [attr.data-kept]="api.kept() || null"
    >
      @if (withCoach() && filter().coaches.length > 0) {
        <sk-field class="sk-place-pick" [label]="i18n.t('reports.filter.coach')">
          <select skInput (change)="pickCoach(value($event))" data-e2e="cr.filter.coach">
            <option value="" [selected]="choice().coachUserId === ''">{{ i18n.t('reports.filter.allCoaches') }}</option>
            @for (c of filter().coaches; track c.id) {
              <option [value]="c.id" [selected]="choice().coachUserId === c.id">{{ c.name }}</option>
            }
          </select>
        </sk-field>
      }
    </sk-place-filter>
    @if (api.notKept()) {
      <p class="sk-sm sk-muted sk-m0" role="status" data-e2e="cr.filter.notKept">
        {{ i18n.t('lists.notKept') }}
      </p>
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportFilterBar {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(ReportsApi);
  protected readonly value = value;
  readonly filter = input.required<ReportFilter>();
  /** The choice the shown answer was asked for: a newer one is still on its way. */
  readonly asked = input.required<ReportChoice | undefined>();
  readonly withCoach = input(false);
  /** Asked before the site or the level changes: the list may lose the row in which somebody is typing. */
  readonly mayNarrow = input<() => Promise<boolean>>(() => Promise.resolve(true));
  private readonly places = viewChild.required(PlaceFilter);

  /** What somebody chose, whole: a part that does not apply here stays in it, and a change of another part keeps it. */
  private readonly chosen = computed(() => this.api.choice() ?? this.filter().asked ?? NOTHING);
  /** What the fields show: what applies, and a choice whose answer is on its way as it was made. */
  protected readonly choice = computed(() => {
    const newest = this.api.choice();
    return newest && newest !== this.asked() ? newest : (this.filter().choice ?? NOTHING);
  });
  /** The levels are those of the chosen site already. */
  protected readonly pairs = computed<PlaceChoice[]>(() =>
    this.filter().levels.map((l) => ({ siteId: this.choice().siteId, levelId: l.id })),
  );

  /** Another site or level keeps the rest; the server drops a part that nobody has there. */
  protected async pickPlace(place: PlaceChoice): Promise<void> {
    if (!(await this.mayNarrow()())) return this.places().restore();
    const shown = shownChoice(this.choice(), this.filter().sites, this.filter().levels, this.pairs());
    this.api.narrow(
      place.siteId === shown.siteId
        ? { ...this.chosen(), levelId: place.levelId }
        : { ...this.chosen(), siteId: place.siteId },
    );
  }

  protected pickCoach(coachUserId: string): void {
    this.api.narrow({ ...this.chosen(), coachUserId });
  }
}
