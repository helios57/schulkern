import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { CardMode, cardLine, elsewhereLines, exceptionsOf } from './coaching';

/**
 * The card *Coaching* of a window in a week view (slice 2F.9d; REQ-CUST-ACAD-054; boards MyWeek, Planner, CoachPlans,
 * TeacherWeek): the coach, the repetition and the note, in the coaching style or the colour the grid has for coaching, with no weekly
 * hours. An overlap in the epoch of the week carries the mark *Überschneidung*, one in another epoch is named; an appointment that is an exception
 * for a child carries the badge *Ausnahme* with the cause.
 */
@Component({
  selector: 'sk-coaching-card',
  imports: [Chip, Icon, NgTemplateOutlet, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (link(); as params) {
      <a
        class="sk-slot sk-pl-slot sk-pl-coaching sk-pl-open"
        [class.sk-pl-coaching--overlap]="appointment().overlap"
        routerLink="/coachees"
        [queryParams]="params"
        data-e2e="coaching.card"
        [attr.data-appointment]="appointment().id"
        [attr.data-colour]="appointment().colour || null"
        ><ng-container [ngTemplateOutlet]="body"
      /></a>
    } @else {
      <div
        class="sk-slot sk-pl-slot sk-pl-coaching"
        [class.sk-pl-coaching--overlap]="appointment().overlap"
        data-e2e="coaching.card"
        [attr.data-appointment]="appointment().id"
        [attr.data-colour]="appointment().colour || null"
      >
        <ng-container [ngTemplateOutlet]="body" />
      </div>
    }
    <ng-template #body>
      <span class="sk-strong" lang="de" data-e2e="coaching.card.text">{{ line() }}</span>
      @if (appointment().overlap) {
        <span skChip tone="warn" class="sk-pl-chip" data-e2e="coaching.card.overlap"
          ><sk-icon name="alert" />{{ i18n.t('plan.coaching.mark.overlap') }}</span
        >
      }
      @for (line of elsewhere(); track line) {
        <span class="sk-xs" data-e2e="coaching.card.elsewhere">{{ line }}</span>
      }
      @for (x of exceptions(); track $index) {
        <span
          skChip
          tone="accent"
          class="sk-pl-chip"
          [attr.title]="x.reason || null"
          data-e2e="coaching.card.override"
          >{{ x.text }}</span
        >
      }
    </ng-template>
  `,
})
export class CoachingCard {
  protected readonly i18n = inject(I18n);
  readonly appointment = input.required<CoachingAppointment>();
  readonly mode = input<CardMode>('family');
  /** The card stands in an extra window, whose time may be a longer one: it names its own time also for a window of a grid. */
  readonly timed = input(false);
  /** Where the card leads in *Coachees* (the coach's own week, UJ-16.S72); a card without it is no link. */
  readonly link = input<Record<string, string>>();
  protected readonly exceptions = computed(() => exceptionsOf(this.i18n, this.appointment(), this.mode()));
  protected readonly elsewhere = computed(() => elsewhereLines(this.i18n, this.appointment()));
  protected readonly line = computed(() => cardLine(this.i18n, this.appointment(), this.mode(), this.timed()));
}
