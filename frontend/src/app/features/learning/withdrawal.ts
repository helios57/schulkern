import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { YearReport } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { checked } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { LearningApi } from './learning.api';

/**
 * *Frühere Version zurückziehen* while a finished report is corrected (board YearReport; slice 9B.52; REQ-CUST-ACAD-075; UJ-02.S129): it happens when the
 * correction is finished, and until then it can be unchosen.
 */
@Component({
  selector: 'sk-yr-withdrawal',
  imports: [Icon, SavedChoice],
  template: `
    <label class="sk-check">
      <input
        type="checkbox"
        [skSaved]="report().withdrawsEarlier"
        #box="skSaved"
        aria-describedby="yr-wd-h"
        (change)="box.until(choose($event))"
        data-e2e="yr.withdraw"
      /><span>{{ i18n.t('learning.withdraw') }}</span>
    </label>
    <p class="sk-help sk-m0" id="yr-wd-h">{{ i18n.t('learning.withdraw.help') }}</p>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="yr.withdraw.failed">
        <sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}
      </p>
    }
  `,
  host: { class: 'sk-card sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Withdrawal {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);

  readonly held = input.required<Held<YearReport>>();
  readonly report = input.required<YearReport>();
  protected readonly failed = signal(false);
  private readonly choices = new LastChoice();

  protected choose(event: Event): Promise<unknown> {
    const withdraws = checked(event);
    this.failed.set(false);
    const { studentId, academicYearId } = this.report();
    return this.choices.save(
      'withdraws',
      () => this.held().act(() => this.api.withdraw(studentId, academicYearId, withdraws)),
      () => this.failed.set(true),
    );
  }
}
