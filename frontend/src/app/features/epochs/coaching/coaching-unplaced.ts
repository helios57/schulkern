import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import { CardMode } from './coaching';
import { CoachingCard } from './coaching-card';

/**
 * The block *Coaching ohne Zeitfenster* above a week grid (slice 2F.9d): the appointments that overlap no window of the drawn
 * grid, for example an own time in a gap, drawn with the same card. Nothing shows without such an appointment.
 */
@Component({
  selector: 'sk-coaching-unplaced',
  imports: [CoachingCard],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (appointments().length > 0) {
      <section
        class="sk-card sk-vstack sk-vstack--tight"
        aria-labelledby="coaching-unplaced-t"
        data-e2e="coaching.unplaced"
      >
        <h3 class="sk-h3 sk-m0" id="coaching-unplaced-t">{{ i18n.t('plan.coaching.unplaced') }}</h3>
        @for (a of appointments(); track a.id) {
          <sk-coaching-card [appointment]="a" [mode]="mode()" />
        }
      </section>
    }
  `,
})
export class CoachingUnplaced {
  protected readonly i18n = inject(I18n);
  readonly appointments = input.required<readonly CoachingAppointment[]>();
  readonly mode = input<CardMode>('family');
}
