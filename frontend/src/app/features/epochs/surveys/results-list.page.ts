import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { SurveyResultsEntry, SurveyState } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { numericDate } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { KIND_KEY } from './surveys';
import { SurveysApi } from './surveys.api';

/** *Ergebnisse der Befragungen* (board SurveyResults, state *Liste*; UJ-19.S16, E15): the closed surveys; an open one says that its results come later. */
@Component({
  selector: 'sk-survey-results-list-page',
  imports: [Button, Icon, RouterLink, BackLink],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1 sk-m0" data-e2e="survey.results.head">{{ i18n.t('survey.results.title') }}</h1>
      @if (admin()) {
        <a sk-back skButton variant="ghost" routerLink="/surveys">{{ i18n.t('survey.title') }}</a>
      }
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="survey.results.failed">
        <sk-icon name="alert" />{{ i18n.t('survey.failed') }}
      </p>
    }
    @if (surveys(); as list) {
      <ul class="sk-list">
        @for (s of list; track s.surveyId) {
          <li data-e2e="survey.results.item">
            <span class="sk-list-main">
              <span class="sk-list-title">{{
                i18n.t('survey.name', { kind: i18n.t(kind(s)), n: s.epochNumber })
              }}</span>
              <span class="sk-list-meta"
                >{{ s.yearName }} · {{ i18n.t('survey.last', { date: date(s.closesOn) }) }}</span
              >
              @if (!closed(s)) {
                <span class="sk-list-meta" data-e2e="survey.results.early">{{ i18n.t('survey.results.early') }}</span>
              }
            </span>
            @if (closed(s)) {
              <a
                class="sk-btn"
                [routerLink]="['/surveys/results', s.surveyId]"
                [attr.aria-label]="label(s)"
                data-e2e="survey.results.open"
                >{{ i18n.t('survey.admin.results') }}</a
              >
            }
          </li>
        } @empty {
          <li class="sk-sm sk-muted" data-e2e="survey.results.none">{{ i18n.t('survey.results.none') }}</li>
        }
      </ul>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyResultsListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly surveys = signal<readonly SurveyResultsEntry[] | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly date = numericDate;

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected kind(s: SurveyResultsEntry) {
    return KIND_KEY[s.kind];
  }

  protected closed(s: SurveyResultsEntry): boolean {
    return s.state === SurveyState.SURVEY_STATE_CLOSED;
  }

  protected label(s: SurveyResultsEntry): string {
    return `${this.i18n.t('survey.admin.results')}: ${this.i18n.t('survey.name', { kind: this.i18n.t(this.kind(s)), n: s.epochNumber })}`;
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      this.surveys.set(await this.api.resultsList());
      this.failed.set(false);
    } catch (error) {
      console.warn('the results did not load', error);
      this.failed.set(true);
    }
  }
}
