import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { SurveysApi } from './surveys.api';

/**
 * The comments of one card of the results (board SurveyResults; UJ-19.S16): loaded when the reader opens them, a hundred at a time, so a survey
 * of any size can be read. The order is random; it is chosen once per opening, so the next hundred fit to the first.
 */
@Component({
  selector: 'sk-survey-comments',
  imports: [Button, Icon],
  template: `
    @if (count() > 0 && list() === undefined) {
      <button skButton class="sk-self-start" [disabled]="busy()" (click)="load()" data-e2e="survey.comments.show">
        {{ show() }}
      </button>
    }
    @if (list(); as comments) {
      <ul class="sk-sv-comments">
        @for (c of comments; track $index) {
          <li class="sk-sm sk-wrap-anywhere" data-e2e="survey.results.comment">{{ c }}</li>
        }
      </ul>
      <p class="sk-xs sk-muted sk-m0">{{ i18n.t('survey.results.comments.order') }}</p>
      @if (comments.length < total()) {
        <button skButton class="sk-self-start" [disabled]="busy()" (click)="load()" data-e2e="survey.comments.more">
          {{ i18n.t('survey.results.comments.more', { n: total() - comments.length }) }}
        </button>
      }
    }
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="survey.comments.failed">
        <sk-icon name="alert" />{{ i18n.t('survey.results.comments.failed') }}
      </p>
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyComments {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  readonly surveyId = input.required<string>();
  readonly offeringId = input('');
  readonly coachUserId = input('');
  /** How many there are. */
  readonly count = input.required<number>();

  protected readonly list = signal<readonly string[] | undefined>(undefined);
  protected readonly total = signal(0);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly shuffle = BigInt(crypto.getRandomValues(new Uint32Array(1))[0]!);
  protected readonly show = computed(() =>
    this.count() === 1
      ? this.i18n.t('survey.results.comments.one')
      : this.i18n.t('survey.results.comments.many', { n: this.count() }),
  );

  protected async load(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    const have = this.list() ?? [];
    try {
      const page = await this.api.comments({
        surveyId: this.surveyId(),
        offeringId: this.offeringId(),
        coachUserId: this.coachUserId(),
        shuffle: this.shuffle,
        offset: have.length,
      });
      this.list.set([...have, ...page.comments]);
      this.total.set(page.total);
    } catch (error) {
      console.warn('the comments did not load', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
