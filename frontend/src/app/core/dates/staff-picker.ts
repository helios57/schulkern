import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import type { DateStaff } from '../../../gen/schulkern/core/v1/dates';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';

/** Members of the team to tick, with the search of every list with people: who is there on a date, and who has the dates of the next year early. */
@Component({
  selector: 'sk-staff-picker',
  imports: [PeopleSearch],
  template: `
    <fieldset class="sk-dt-set">
      <legend class="sk-label">{{ legend() }}</legend>
      <sk-people-search
        [search]="search"
        by="names"
        [shown]="shown().length"
        [of]="staff().length"
        name="staff.search"
      />
      <div class="sk-dt-people">
        @for (p of shown(); track p.userId) {
          <label class="sk-check"
            ><input
              type="checkbox"
              [checked]="chosen().includes(p.userId)"
              (change)="toggle(p.userId)"
              data-e2e="staff.person"
            />{{ p.name }}</label
          >
        }
      </div>
    </fieldset>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffPicker {
  protected readonly i18n = inject(I18n);
  readonly legend = input.required<string>();
  readonly staff = input.required<readonly DateStaff[]>();
  /** The IDs of the accounts that are ticked. */
  readonly chosen = input.required<readonly string[]>();
  readonly picked = output<string[]>();
  protected readonly search = new ListSearch();
  protected readonly shown = computed(() => this.search.find(this.staff(), (p) => [p.name]));

  protected toggle(id: string): void {
    const had = this.chosen();
    this.picked.emit(had.includes(id) ? had.filter((x) => x !== id) : [...had, id]);
  }
}
