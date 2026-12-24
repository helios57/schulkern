import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { MySurvey } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { Icon } from '../../../ui/icon';
import { SurveyList } from './survey-list';
import { SurveysApi } from './surveys.api';

/** *Befragungen* of a student or a guardian (board SurveyAnswer, state *Liste*; UJ-19.S15): the open surveys, one entry per child. */
@Component({
  selector: 'sk-my-surveys-page',
  imports: [Icon, SurveyList],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <h1 class="sk-h1 sk-m0" data-e2e="survey.mine.head">{{ i18n.t('survey.mine.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0">{{ i18n.t('survey.mine.lead') }}</p>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="survey.mine.failed">
        <sk-icon name="alert" />{{ i18n.t('survey.failed') }}
      </p>
    }
    @if (surveys(); as list) {
      @if (list.length > 0) {
        <sk-survey-list [surveys]="list" />
      } @else {
        <p class="sk-empty sk-m0" data-e2e="survey.mine.none">{{ i18n.t('survey.mine.none') }}</p>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MySurveysPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  protected readonly surveys = signal<readonly MySurvey[] | undefined>(undefined);
  protected readonly failed = signal(false);

  constructor() {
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
      this.failed.set(false);
    } catch (error) {
      console.warn('the surveys did not load', error);
      this.failed.set(true);
    }
  }
}
