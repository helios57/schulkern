import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MySurvey } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { numericDate } from '../../../core/people/labels';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { KIND_KEY } from './surveys';

/** The open surveys of a student or of a guardian's children (boards SurveyAnswer and MyWeek): what is sent says *Abgeschickt*. */
@Component({
  selector: 'sk-survey-list',
  imports: [Chip, Icon, RouterLink],
  template: `
    <ul class="sk-list">
      @for (s of surveys(); track s.surveyId + s.studentId) {
        <li data-e2e="survey.mine.item">
          <span class="sk-list-main">
            <span class="sk-list-title" data-e2e="survey.mine.title"
              >{{ i18n.t(kind(s)) }}
              @if (s.studentName) {
                {{ i18n.t('survey.mine.for', { name: s.studentName }) }}
              }
            </span>
            <span class="sk-list-meta" data-e2e="survey.mine.meta"
              >{{ i18n.t('survey.epoch', { n: s.epochNumber }) }} ·
              {{ i18n.t('survey.until', { date: date(s.closesOn) }) }}</span
            >
          </span>
          @if (s.answered) {
            <span skChip tone="ok" data-e2e="survey.mine.sent"
              ><sk-icon name="check" />{{ i18n.t('survey.sent') }}</span
            >
          } @else {
            <a
              class="sk-btn sk-btn--primary"
              [routerLink]="['/surveys/answer', s.surveyId, s.studentId]"
              [attr.aria-label]="label(s)"
              data-e2e="survey.mine.answer"
              >{{ i18n.t('survey.mine.answer') }}</a
            >
          }
        </li>
      }
    </ul>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyList {
  protected readonly i18n = inject(I18n);
  readonly surveys = input.required<readonly MySurvey[]>();
  protected readonly date = numericDate;

  protected kind(s: MySurvey) {
    return KIND_KEY[s.kind];
  }

  protected label(s: MySurvey): string {
    const name = s.studentName ? ` ${this.i18n.t('survey.mine.for', { name: s.studentName })}` : '';
    return `${this.i18n.t('survey.mine.answer')}: ${this.i18n.t(this.kind(s))}${name}`;
  }
}
