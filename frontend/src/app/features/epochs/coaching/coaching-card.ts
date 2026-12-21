import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { CardMode, cardLine } from './coaching';

/**
 * The card *Coaching* of a window in a week view (slice 2F.9d; REQ-CUST-ACAD-054; boards MyWeek, Planner, CoachPlans,
 * TeacherWeek): the coach, the repetition and the note, in the coaching style (no subject or Art colour), with no weekly
 * hours. An overlap carries the mark *Überschneidung*; an appointment saved over its warnings carries the badge *Ausnahme*.
 */
@Component({
  selector: 'sk-coaching-card',
  imports: [Chip, Icon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div
      class="sk-slot sk-pl-slot sk-pl-coaching"
      [class.sk-pl-coaching--overlap]="appointment().overlap"
      data-e2e="coaching.card"
      [attr.data-appointment]="appointment().id"
    >
      <span class="sk-strong" lang="de" data-e2e="coaching.card.text">{{ line() }}</span>
      @if (appointment().overlap) {
        <span skChip tone="warn" class="sk-pl-chip" data-e2e="coaching.card.overlap"
          ><sk-icon name="alert" />{{ i18n.t('plan.coaching.mark.overlap') }}</span
        >
      }
      @if (appointment().overrideReason) {
        <span
          skChip
          tone="accent"
          class="sk-pl-chip"
          [attr.title]="i18n.t('plan.coaching.badge.override.label', { reason: appointment().overrideReason })"
          data-e2e="coaching.card.override"
          >{{ i18n.t('plan.coaching.badge.override') }}</span
        >
      }
    </div>
  `,
})
export class CoachingCard {
  protected readonly i18n = inject(I18n);
  readonly appointment = input.required<CoachingAppointment>();
  readonly mode = input<CardMode>('family');
  protected readonly line = computed(() => cardLine(this.i18n, this.appointment(), this.mode()));
}
