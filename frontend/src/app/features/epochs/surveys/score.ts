import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { SurveyScore } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { averageText, starRows } from './surveys';

/** The ratings of one offering in sum (board SurveyResults): "10 Antworten · Durchschnitt 4,5" and how many gave 5 to 1. */
@Component({
  selector: 'sk-survey-score',
  template: `
    <p class="sk-m0 sk-strong sk-num" data-e2e="survey.score">{{ sum() }}</p>
    @if (score() && score()!.answers > 0) {
      <ul
        class="sk-sv-dist"
        [attr.aria-label]="i18n.t('survey.results.distribution', { title: title() })"
        data-e2e="survey.distribution"
      >
        @for (r of rows(); track r.star) {
          <li>
            <span class="sk-sm sk-num sk-sv-dist-n" data-e2e="survey.star">{{
              i18n.t('survey.results.star', { r: r.star, n: r.n })
            }}</span>
            <span class="sk-bar sk-bar--sm" aria-hidden="true"
              ><span class="sk-bar-track"><span class="sk-bar-fill" [style.width.%]="r.share"></span></span
            ></span>
          </li>
        }
      </ul>
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyScoreView {
  protected readonly i18n = inject(I18n);
  readonly score = input.required<SurveyScore | undefined>();
  /** What was rated, for the label of the distribution. */
  readonly title = input.required<string>();
  protected readonly rows = computed(() => starRows(this.score()));
  protected readonly sum = computed(() => {
    const s = this.score();
    const n = s?.answers ?? 0;
    if (!s || n === 0) return this.i18n.t('survey.results.answers.none');
    const average = averageText(s.averageHundredths, this.i18n.locale());
    return n === 1
      ? this.i18n.t('survey.results.answers.one', { average })
      : this.i18n.t('survey.results.answers', { n, average });
  });
}
