import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { GetSurveyFormResponse, SurveyFormOffering, SurveyKind } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { numericDate, value } from '../../../core/people/labels';
import { SaveNote } from '../../../core/settings/save-note';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { Draft, EMPTY, KIND_KEY, answersOf, commentError, textIn } from './surveys';
import { SurveysApi } from './surveys.api';

/** What the server says when an answer cannot be taken, and what the page says then. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  answered: 'survey.answer.e.answered',
  closed: 'survey.answer.e.closed',
  not_open: 'survey.answer.e.closed',
  not_asked: 'survey.answer.e.notasked',
};

/**
 * The form of a survey (board SurveyAnswer; UJ-19.S15, E13, E14): the offerings of the student with a rating from 1 to 5 or none and a
 * comment, and the question about the surroundings. It says before sending what anonymous means here, also where only a few can answer. What
 * is typed stays through every live event and every refusal; it is never kept outside the page.
 */
@Component({
  selector: 'sk-survey-answer-page',
  imports: [Button, Field, Icon, Input, RouterLink, SaveNote],
  templateUrl: './answer.page.html',
  host: { class: 'sk-page sk-sv-answer' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyAnswerPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly ratings = [1, 2, 3, 4, 5] as const;

  private readonly route = inject(ActivatedRoute);

  /** The survey and the student of the address. */
  private readonly survey = signal('');
  private readonly student = signal('');

  protected readonly form = signal<GetSurveyFormResponse | undefined>(undefined);
  /** Why there is no form: the survey is over, answered, or did not load. */
  protected readonly refused = signal<I18nKey | ''>('');
  protected readonly sent = signal(false);
  protected readonly sending = signal(false);
  protected readonly tried = signal(false);
  protected readonly problem = signal<I18nKey | ''>('');
  private readonly drafts = signal<ReadonlyMap<string, Draft>>(new Map());
  protected readonly surroundings = signal('');
  /** The survey on the coaching: one rating per statement (0 while it is open) and a comment. */
  protected readonly coach = computed(() => this.form()?.survey?.kind === SurveyKind.SURVEY_KIND_COACH);
  protected readonly agreed = signal<readonly number[]>([]);
  protected readonly coachComment = signal('');
  /** The command of the last send: the same answers again are the same command, also when its answer was lost on the way. */
  private command = { key: '', answers: '' };

  protected readonly title = computed(() => {
    const kind = this.form()?.survey?.kind;
    return kind === undefined ? this.i18n.t('survey.title') : this.i18n.t(KIND_KEY[kind]);
  });
  protected readonly over = computed(() => {
    const s = this.form()?.survey;
    if (!s) return '';
    const text = [
      this.i18n.t('survey.epoch', { n: s.epochNumber }),
      this.i18n.t('survey.until', { date: numericDate(s.closesOn) }),
    ];
    return (s.studentName ? [this.i18n.t('survey.mine.for', { name: s.studentName }), ...text] : text).join(' · ');
  });
  protected readonly questions = computed(() => {
    const q = this.form()?.questions;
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
  protected readonly count = computed(() => {
    if (this.coach())
      return this.i18n.t('survey.answer.count', {
        n: this.agreed().filter((r) => r > 0).length,
        m: this.agreed().length,
      });
    const list = this.form()?.offerings ?? [];
    return this.i18n.t('survey.answer.count', {
      n: list.filter((o) => this.draft(o.offeringId).rating > 0).length,
      m: list.length,
    });
  });
  protected readonly wrongEntry = computed(() =>
    this.coach()
      ? this.agreed().some((r) => r === 0)
      : (this.form()?.offerings.some((o) => commentError(this.draft(o.offeringId))) ?? false),
  );
  /** What stands at the button when nothing was sent. */
  protected readonly note = computed(() => {
    if (this.tried() && this.wrongEntry()) return this.i18n.t('survey.answer.e.entry');
    const problem = this.problem();
    return problem ? this.i18n.t(problem) : '';
  });

  constructor() {
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.survey.set(params.get('survey') ?? '');
      this.student.set(params.get('student') ?? '');
      void this.load();
    });
    // Somebody else may have answered for the student meanwhile, or the survey closed: the form stays as it is and says so at the button.
    effect(() => {
      if (this.api.changes() > 0) untracked(() => void this.recheck());
    });
  }

  private async load(): Promise<void> {
    this.form.set(undefined);
    this.refused.set('');
    this.sent.set(false);
    this.tried.set(false);
    this.problem.set('');
    this.drafts.set(new Map());
    this.surroundings.set('');
    this.coachComment.set('');
    try {
      const form = await this.api.form(this.survey(), this.student());
      this.agreed.set((form.questions?.statements ?? []).map(() => 0));
      if (form.survey?.answered) this.sent.set(true);
      this.form.set(form);
    } catch (error) {
      console.warn('the form of the survey did not load', error);
      this.refused.set(this.why(error) || 'survey.answer.e.load');
    }
  }

  private async recheck(): Promise<void> {
    if (!this.form() || this.sent() || this.sending()) return;
    try {
      const form = await this.api.form(this.survey(), this.student());
      if (form.survey?.answered && !this.sending() && !this.sent()) this.problem.set('survey.answer.e.answered');
    } catch (error) {
      const why = this.why(error);
      if (why && !this.sent()) this.problem.set(why);
    }
  }

  private why(error: unknown): I18nKey | '' {
    return error instanceof GrpcError ? (REFUSED[error.message] ?? '') : '';
  }

  protected draft(offeringId: string): Draft {
    return this.drafts().get(offeringId) ?? EMPTY;
  }

  private change(offeringId: string, change: Partial<Draft>): void {
    this.drafts.update((all) => new Map(all).set(offeringId, { ...this.draft(offeringId), ...change }));
    if (this.problem() === 'survey.answer.e.empty') this.problem.set('');
  }

  /** Sets a rating; the same one again leaves the offering open. */
  protected rate(offeringId: string, rating: number): void {
    this.change(offeringId, { rating: this.draft(offeringId).rating === rating ? 0 : rating });
  }

  protected comment(offeringId: string, comment: string): void {
    this.change(offeringId, { comment });
  }

  protected error(offeringId: string): string | undefined {
    const e = this.tried() ? commentError(this.draft(offeringId)) : undefined;
    return e && this.i18n.t('survey.answer.comment.rate');
  }

  /** Rates a statement; the same rating again takes it back. */
  protected agree(i: number, rating: number): void {
    this.agreed.update((all) => all.map((r, n) => (n === i ? (r === rating ? 0 : rating) : r)));
  }

  protected smallCoach(f: GetSurveyFormResponse): string {
    if (f.smallGroup === 0) return '';
    return f.smallGroup === 1
      ? this.i18n.t('survey.answer.coach.small.one')
      : this.i18n.t('survey.answer.coach.small.many', { n: f.smallGroup });
  }

  protected small(o: SurveyFormOffering): string {
    if (o.smallGroup === 0) return '';
    return o.smallGroup === 1
      ? this.i18n.t('survey.answer.small.one')
      : this.i18n.t('survey.answer.small.many', { n: o.smallGroup });
  }

  protected async send(): Promise<void> {
    const form = this.form();
    if (!form || this.sending()) return;
    this.tried.set(true);
    this.problem.set('');
    if (this.wrongEntry()) return;
    const offerings = answersOf(form.offerings, this.drafts());
    const surroundings = this.surroundings().trim();
    if (!this.coach() && offerings.length === 0 && !surroundings) {
      this.problem.set('survey.answer.e.empty');
      return;
    }
    const coach = this.coach()
      ? { coachUserId: form.coachUserId, statementRatings: [...this.agreed()], comment: this.coachComment().trim() }
      : { coachUserId: '', statementRatings: [], comment: '' };
    const answers = JSON.stringify([offerings, surroundings, coach]);
    if (this.command.answers !== answers) this.command = { key: crypto.randomUUID(), answers };
    this.sending.set(true);
    try {
      await this.api.answer({
        idempotencyKey: this.command.key,
        surveyId: this.survey(),
        studentId: this.student(),
        offerings,
        surroundings,
        ...coach,
      });
      this.sent.set(true);
      this.drafts.set(new Map());
      this.surroundings.set('');
      this.agreed.set([]);
      this.coachComment.set('');
      this.command = { key: '', answers: '' };
      afterNextRender(() => this.host.nativeElement.querySelector<HTMLElement>('[data-e2e="survey.sent"]')?.focus(), {
        injector: this.injector,
      });
    } catch (error) {
      console.warn('the answer was not sent', error instanceof GrpcError ? error.code : 'offline');
      if (error instanceof GrpcError && error.message === 'offering') await this.again('survey.answer.e.offering');
      else if (error instanceof GrpcError && error.message === 'coach') await this.again('survey.answer.e.coach');
      else this.problem.set(this.why(error) || 'survey.answer.e.send');
    } finally {
      this.sending.set(false);
    }
  }

  /** The offerings or the coach of the student changed since the form was opened: it shows the new ones and keeps every draft that still fits. */
  private async again(why: I18nKey): Promise<void> {
    try {
      this.form.set(await this.api.form(this.survey(), this.student()));
      this.problem.set(why);
    } catch (error) {
      this.problem.set(this.why(error) || 'survey.answer.e.send');
    }
  }
}
