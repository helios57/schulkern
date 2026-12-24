import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { MySurvey } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { SurveyList } from './survey-list';
import { openOnes } from './surveys';
import { SurveysApi } from './surveys.api';
import { surveyDictionary } from './surveys.i18n';

/**
 * The to-do *Befragung offen* on *Meine Woche* (board MyWeek; UJ-19.S14): the surveys the student, or the guardian for her children, has not
 * answered. Nothing is shown without one; a failed load leaves the week as it is.
 */
@Component({
  selector: 'sk-survey-todo',
  imports: [SurveyList],
  template: `
    @if (ready() && open().length > 0) {
      <section class="sk-card sk-vstack" aria-labelledby="sv-todo" data-e2e="survey.todo">
        <h2 class="sk-h3 sk-m0" id="sv-todo">{{ i18n.t('survey.todo.title') }}</h2>
        <sk-survey-list [surveys]="open()" />
      </section>
    }
  `,
  providers: [SurveysApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyTodo {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  private readonly surveys = signal<readonly MySurvey[]>([]);
  protected readonly ready = signal(false);
  protected readonly open = computed(() => openOnes(this.surveys()));

  constructor() {
    void this.i18n.register('survey', surveyDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      this.surveys.set(await this.api.mine());
    } catch (error) {
      console.warn('the open surveys did not load', error);
    }
  }
}
