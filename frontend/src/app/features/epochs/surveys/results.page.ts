import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { map } from 'rxjs';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import {
  CoachResult,
  GetSurveyResultsResponse,
  SurveyFileFormat,
  SurveyKind,
} from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { numericDate } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { saveFile } from '../exports/save-file';
import { SurveyComments } from './comments';
import { SurveyScoreView } from './score';
import { KIND_KEY, textIn } from './surveys';
import { SurveysApi } from './surveys.api';

/**
 * The results of a closed survey (board SurveyResults; UJ-19.S16, E15): a teacher reads her own offerings that have answers, the school
 * admin every offering, the comments on the surroundings and the files. No name, no time; the comments come in random order.
 */
@Component({
  selector: 'sk-survey-results-page',
  imports: [Button, Icon, RouterLink, SurveyComments, SurveyScoreView, BackLink],
  templateUrl: './results.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyResultsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  private readonly document = inject(DOCUMENT);
  private readonly session = inject(SessionStore);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('survey') ?? '')), {
    initialValue: '',
  });
  protected readonly formats = SurveyFileFormat;
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly data = signal<GetSurveyResultsResponse | undefined>(undefined);
  protected readonly early = signal(false);
  protected readonly failed = signal(false);
  protected readonly fileFailed = signal(false);
  protected readonly busy = signal(false);

  protected readonly title = computed(() => {
    const s = this.data()?.survey;
    return s
      ? this.i18n.t('survey.name', { kind: this.i18n.t(KIND_KEY[s.kind]), n: s.epochNumber })
      : this.i18n.t('survey.results.title');
  });
  protected readonly over = computed(() => {
    const s = this.data()?.survey;
    return s ? `${s.yearName} · ${this.i18n.t('survey.last', { date: numericDate(s.closesOn) })}` : '';
  });
  protected readonly coach = computed(() => this.data()?.survey?.kind === SurveyKind.SURVEY_KIND_COACH);
  protected readonly answered = computed(() => {
    const d = this.data();
    return this.i18n.t('survey.admin.answered', { n: d?.answered ?? 0, m: d?.asked ?? 0 });
  });
  protected readonly questions = computed(() => {
    const q = this.data()?.questions;
    const locale = this.i18n.locale();
    return {
      offering: textIn(q?.offering, locale),
      surroundings: this.coach() ? '' : textIn(q?.surroundings, locale),
      statements: (q?.statements ?? []).map((t) => textIn(t, locale)),
      scale: this.i18n.t('survey.answer.scale', {
        low: textIn(this.coach() ? q?.agreeLow : q?.scaleLow, locale),
        high: textIn(this.coach() ? q?.agreeHigh : q?.scaleHigh, locale),
      }),
    };
  });

  constructor() {
    effect(() => {
      this.id();
      // The survey closes while the page is open: its results appear.
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    // A closed survey never changes: a second read would only close the comments under the reader.
    if (!this.id() || this.data()?.survey?.surveyId === this.id()) return;
    try {
      this.data.set(await this.api.results(this.id()));
      this.early.set(false);
      this.failed.set(false);
    } catch (error) {
      const early = error instanceof GrpcError && error.message === 'not_closed';
      this.early.set(early);
      this.failed.set(!early);
      if (!early) console.warn('the results did not load', error);
    }
  }

  protected coachCount(c: CoachResult): string {
    return this.i18n.t('survey.admin.answered', { n: c.answered, m: c.asked });
  }

  protected async download(format: SurveyFileFormat): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.fileFailed.set(false);
    try {
      saveFile(this.document, await this.api.file(this.id(), format));
    } catch (error) {
      console.warn('the file was not made', error);
      this.fileFailed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
