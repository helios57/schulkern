import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { Leave, LeaveQuestion } from '../leave';
import { I18n } from '../i18n/i18n';
import { StaffChanges } from './staff-changes';

/** *Mein Einsatz* (board StaffPlan; UJ-09.S81): the own week of a member of the staff, her days and absences. */
@Component({
  selector: 'sk-my-staff-week-page',
  imports: [LeaveQuestion, StaffChanges],
  providers: [Leave],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1">{{ i18n.t('staff.mine') }}</h1>
    </header>
    <sk-leave />
    <sk-staff-changes />
    <p class="sk-xs sk-muted sk-m0">{{ i18n.t('staff.mine.note') }}</p>
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyStaffWeekPage {
  protected readonly i18n = inject(I18n);
  private readonly leave = inject(Leave);

  /** Asks before something typed is lost. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }
}
