import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  AnswerSurveyRequest,
  GetSurveyFormResponse,
  SurveyFormOffering,
  SurveyKind,
} from '../../../../gen/schulkern/epochs/v1/surveys';
import { focusAfterRender } from '../../../core/focus';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { numericDate, value } from '../../../core/people/labels';
import { SaveNote } from '../../../core/settings/save-note';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { Draft, EMPTY, KIND_KEY, MAX_COMMENT, answersOf, commentError, length, textIn } from './surveys';
import { SurveysApi } from './surveys.api';

/** The answers of the server that settle a send: nothing was stored. After any other failure nobody knows whether it arrived. */
const SETTLED: readonly number[] = [
  GrpcStatus.ALREADY_EXISTS,
  GrpcStatus.FAILED_PRECONDITION,
  GrpcStatus.INVALID_ARGUMENT,
  GrpcStatus.PERMISSION_DENIED,
  GrpcStatus.NOT_FOUND,
];
const settled = (error: unknown) => error instanceof GrpcError && SETTLED.includes(error.code);

/** What the server says when an answer cannot be taken, and what the page says then. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  answered: 'survey.answer.e.answered',
  closed: 'survey.answer.e.closed',
  not_open: 'survey.answer.e.closed',
  student: 'survey.answer.e.student',
  comment: 'survey.answer.e.entry',
  rating: 'survey.answer.e.entry',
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
  /** The sends whose answer never came: each may be stored. The same command again says so without storing anything twice. */
  private lost: { request: AnswerSurveyRequest; answers: string }[] = [];
  /** The coach the ratings on the page are about: the one of the form, until he changes while somebody fills it in. */
  private readonly about = signal({ id: '', name: '' });
  /** The coach changed: whether the ratings count for the new one is asked, and nothing can be sent before that. */
  protected readonly moved = computed(() => {
    const form = this.form();
    return this.coach() && form && form.coachUserId !== this.about().id
      ? { from: this.about().name, to: form.coachName }
      : undefined;
  });
  /** The first name of the child somebody answers for, else empty. */
  protected readonly child = computed(() => this.form()?.survey?.studentName ?? '');
  /** What the page says once there is an answer: hers just now, her first one, or that one was there already. */
  protected readonly done = signal<'sent' | 'first' | 'given'>('sent');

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
  /** What the form promises, line by line: who reads what and when, and what the school learns besides (UJ-19.S15). */
  protected readonly promises = computed<readonly string[]>(() => [
    this.i18n.t('survey.answer.guess'),
    this.i18n.t('survey.answer.content'),
    !this.coach()
      ? this.i18n.t('survey.answer.reads.offering')
      : this.child()
        ? this.i18n.t('survey.answer.reads.child', { child: this.child() })
        : this.i18n.t('survey.answer.reads.coach'),
    this.i18n.t(this.form()?.schoolSeesWho ? 'survey.answer.who' : 'survey.answer.count.only'),
  ]);
  protected readonly doneText = computed(() => {
    const name = this.child();
    if (this.done() === 'given')
      return name ? this.i18n.t('survey.answer.given.child', { name }) : this.i18n.t('survey.answer.given.own');
    return this.i18n.t(this.done() === 'first' ? 'survey.answer.sent.first' : 'survey.answer.sent');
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
      ? this.agreed().some((r) => r === 0) || length(this.coachComment()) > MAX_COMMENT
      : length(this.surroundings()) > MAX_COMMENT ||
        (this.form()?.offerings ?? []).some(({ offeringId }) => {
          const d = this.draft(offeringId);
          return commentError(d) !== undefined || length(d.comment) > MAX_COMMENT;
        }),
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
    this.lost = [];
    const [survey, student] = [this.survey(), this.student()];
    // The form of the one she left never opens in the name of the next.
    const left = () => survey !== this.survey() || student !== this.student();
    try {
      const form = await this.api.form(survey, student);
      if (left()) return;
      this.agreed.set((form.questions?.statements ?? []).map(() => 0));
      this.about.set({ id: form.coachUserId, name: form.coachName });
      if (form.survey?.answered) {
        this.done.set('given');
        this.sent.set(true);
      }
      this.form.set(form);
    } catch (error) {
      if (left()) return;
      console.warn('the form of the survey did not load', error);
      const why = this.why(error);
      this.refused.set(why === 'survey.answer.e.closed' ? 'survey.answer.e.over' : why || 'survey.answer.e.load');
    }
  }

  private async recheck(): Promise<void> {
    if (!this.form() || this.sent() || this.sending()) return;
    let why: I18nKey | '' = '';
    try {
      const form = await this.api.form(this.survey(), this.student());
      if (form.survey?.answered) why = 'survey.answer.e.answered';
    } catch (error) {
      why = this.why(error);
    }
    if (why && !this.sending() && !this.sent()) await this.refuse(why);
  }

  /**
   * Says why nothing can be sent. If earlier sends got no answer, their commands ask first whether one of them had arrived: where the student
   * has an answer or the survey is over they can store nothing new, so the page never says "somebody else" about her own answers.
   */
  private async refuse(why: I18nKey): Promise<void> {
    if (why === 'survey.answer.e.answered' || why === 'survey.answer.e.closed') {
      for (const send of [...this.lost]) {
        try {
          await this.api.answer(send.request);
          this.finish(send.answers === this.answers() ? 'sent' : 'first');
          return;
        } catch (error) {
          if (!settled(error)) {
            this.problem.set('survey.answer.e.lost');
            return;
          }
          this.lost = this.lost.filter((l) => l !== send);
        }
      }
    }
    this.problem.set(why);
  }

  /** The answers are stored: nothing of them stays on the page. */
  private finish(done: 'sent' | 'first'): void {
    this.done.set(done);
    this.sent.set(true);
    this.lost = [];
    this.drafts.set(new Map());
    this.surroundings.set('');
    this.agreed.set([]);
    this.coachComment.set('');
    this.command = { key: '', answers: '' };
    this.focus('survey.sent');
  }

  /** What the form would send now. */
  private answering(): Omit<AnswerSurveyRequest, 'idempotencyKey' | 'surveyId' | 'studentId'> {
    const form = this.form();
    if (this.coach())
      return {
        offerings: [],
        surroundings: '',
        coachUserId: form?.coachUserId ?? '',
        statementRatings: [...this.agreed()],
        comment: this.coachComment().trim(),
      };
    return {
      offerings: answersOf(form?.offerings ?? [], this.drafts()),
      surroundings: this.surroundings().trim(),
      coachUserId: '',
      statementRatings: [],
      comment: '',
    };
  }

  private answers(): string {
    return JSON.stringify(this.answering());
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
    const d = this.draft(offeringId);
    return (
      this.tooLong(d.comment) ??
      (this.tried() && commentError(d) ? this.i18n.t('survey.answer.comment.rate') : undefined)
    );
  }

  /** "Höchstens 500 Zeichen.", as soon as a text is longer (UJ-19.E31). */
  protected tooLong(text: string): string | undefined {
    return length(text) > MAX_COMMENT ? this.i18n.t('survey.answer.e.long', { n: MAX_COMMENT }) : undefined;
  }

  /** Rates a statement; the same rating again takes it back. */
  protected agree(i: number, rating: number): void {
    this.agreed.update((all) => all.map((r, n) => (n === i ? (r === rating ? 0 : rating) : r)));
  }

  protected smallCoach(f: GetSurveyFormResponse): string {
    if (f.smallGroup === 0) return '';
    if (f.smallGroup === 1 && this.child())
      return this.i18n.t('survey.answer.coach.small.child', { child: this.child() });
    return f.smallGroup === 1
      ? this.i18n.t('survey.answer.coach.small.one')
      : this.i18n.t('survey.answer.coach.small.many', { n: f.smallGroup });
  }

  protected small(o: SurveyFormOffering): string {
    if (o.smallGroup === 0) return '';
    if (o.smallGroup === 1 && this.child()) return this.i18n.t('survey.answer.small.child', { child: this.child() });
    return o.smallGroup === 1
      ? this.i18n.t('survey.answer.small.one')
      : this.i18n.t('survey.answer.small.many', { n: o.smallGroup });
  }

  protected async send(): Promise<void> {
    const form = this.form();
    if (!form || this.sending() || this.moved()) return;
    this.tried.set(true);
    this.problem.set('');
    if (this.wrongEntry()) return;
    const what = this.answering();
    if (!this.coach() && what.offerings.length === 0 && !what.surroundings) {
      this.problem.set('survey.answer.e.empty');
      return;
    }
    const answers = JSON.stringify(what);
    if (this.command.answers !== answers) this.command = { key: crypto.randomUUID(), answers };
    const request = {
      idempotencyKey: this.command.key,
      surveyId: this.survey(),
      studentId: this.student(),
      ...what,
    };
    this.sending.set(true);
    try {
      await this.api.answer(request);
      this.finish('sent');
    } catch (error) {
      console.warn('the answer was not sent', error instanceof GrpcError ? error.code : 'offline');
      if (!settled(error)) {
        if (!this.lost.some((l) => l.request.idempotencyKey === request.idempotencyKey))
          this.lost.push({ request, answers });
        this.problem.set('survey.answer.e.lost');
      } else if (error instanceof GrpcError && error.message === 'offering') {
        await this.again('survey.answer.e.offering');
      } else if (error instanceof GrpcError && error.message === 'coach') {
        await this.again('survey.answer.e.coach');
      } else {
        await this.refuse(this.why(error) || 'survey.answer.e.send');
      }
    } finally {
      this.sending.set(false);
    }
  }

  /**
   * The offerings or the coach of the student changed since the form was opened: it shows the new ones and keeps every draft of an offering
   * that still fits. Ratings about a coach stay on the page, too, but she decides whether they count for the new one (`moved`).
   */
  private async again(why: I18nKey): Promise<void> {
    try {
      this.form.set(await this.api.form(this.survey(), this.student()));
      this.problem.set(why);
      if (this.moved()) this.focus('survey.moved');
    } catch (error) {
      this.problem.set(this.why(error) || 'survey.answer.e.send');
    }
  }

  /** What is on the page counts for the new coach, or the form starts anew for him. */
  protected decide(keep: boolean): void {
    const form = this.form();
    this.about.set({ id: form?.coachUserId ?? '', name: form?.coachName ?? '' });
    this.problem.set('');
    if (!keep) {
      this.tried.set(false);
      this.agreed.update((all) => all.map(() => 0));
      this.coachComment.set('');
    }
    this.focus(keep ? 'survey.send' : 'survey.coach');
  }

  private focus(id: string): void {
    focusAfterRender(this.injector, this.host.nativeElement, `[data-e2e="${id}"]`);
  }
}
