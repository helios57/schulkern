import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import { GoalLevel, SelfReflection, YesNo } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { BackLink } from '../../../core/back-link';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { LEVELS, levelKey } from './my-completions';
import { MyCompletionsApi } from './my-completions.api';
import { PlanApi } from './plan.api';

const QUESTIONS: readonly I18nKey[] = ['plan.rf.q.1', 'plan.rf.q.2', 'plan.rf.q.3'];

/**
 * The self-reflection of one module (board SelfReflection, slice 2F.3; REQ-CUST-ACAD-020; UJ-15.S27, E12, E15): the student, or a
 * guardian of a child without a login, rates the learning goals on three levels and answers three questions before the assessment;
 * every change is saved as it is made (no timer: one save runs at a time and the next one carries the latest text). Once the
 * completion is recorded the first part is read-only and the review (two yes/no questions and one short answer) opens. A module without
 * learning goals shows only the questions. Teachers, coaches and guardians who may not fill it in read it. Live.
 */
@Component({
  selector: 'sk-my-reflection-page',
  imports: [Chip, Field, Icon, Input, RouterLink, BackLink],
  templateUrl: './my-reflection.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyReflectionPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MyCompletionsApi);
  protected readonly plan = inject(PlanApi);
  private readonly route = inject(ActivatedRoute);

  protected readonly id = toSignal(this.route.paramMap.pipe(map((p) => p.get('enrolment') ?? '')), {
    initialValue: '',
  });
  protected readonly data = signal<SelfReflection | undefined>(undefined);
  protected readonly failed = signal(false);
  /** The status line: nothing saved yet in this visit, saved, or a save that failed. */
  protected readonly saveState = signal<'idle' | 'saving' | 'saved' | 'failed'>('idle');

  // What is on the screen; the server's state fills it unless a save is running or waits.
  protected readonly levels = signal<GoalLevel[]>([]);
  protected readonly answers = signal<string[]>(['', '', '']);
  protected readonly estimate = signal(YesNo.YES_NO_UNSPECIFIED);
  protected readonly prepared = signal(YesNo.YES_NO_UNSPECIFIED);
  protected readonly next = signal('');

  protected readonly levelChoices = LEVELS;
  protected readonly yes = YesNo.YES_NO_YES;
  protected readonly no = YesNo.YES_NO_NO;
  protected readonly questions = QUESTIONS;
  private saving = false;
  private again = false;
  /** Changed on the screen and not saved yet: the server's state never overwrites it. */
  private dirty = false;
  /** Moves with every change on the screen and every finished save: a load that began before it holds an older state. */
  private version = 0;
  /** A load was dropped as older than the screen: it may hold another person's newer change, so it runs again once nothing is pending. */
  private reloadWanted = false;
  /** Counts the reads: only the answer of the newest one is shown, whichever comes in last. */
  private reads = 0;

  protected readonly canEdit = computed(() => !!this.data()?.canEdit);
  protected readonly recorded = computed(() => !!this.data()?.recorded);
  /** The first part (ratings and answers) is open until the completion is recorded. */
  protected readonly firstOpen = computed(() => this.canEdit() && !this.recorded());
  protected readonly reviewOpen = computed(() => this.canEdit() && this.recorded());
  protected readonly goals = computed(() => this.data()?.goals ?? []);
  protected readonly child = computed(() => this.plan.children().find((c) => c.studentId === this.plan.child()));
  protected readonly over = computed(() => this.i18n.t('plan.rf.over', { n: this.data()?.epochNumber ?? '' }));
  protected readonly meta = computed(() => {
    const d = this.data();
    if (!d) return '';
    return [
      d.topic ? this.i18n.t('plan.rf.meta.topic', { topic: d.topic }) : '',
      d.assessedOn ? this.i18n.t('plan.rf.meta.assessed', { date: date(d.assessedOn, true) }) : '',
      d.teachers,
    ]
      .filter((p) => p)
      .join(' · ');
  });
  protected readonly intro = computed(() => {
    if (!this.canEdit()) return this.i18n.t('plan.rf.intro.read', { first: this.data()?.firstName ?? '' });
    return this.i18n.t(this.recorded() ? 'plan.rf.intro.after' : 'plan.rf.intro.before');
  });
  protected readonly status = computed(() => {
    if (!this.canEdit()) return this.i18n.t('plan.rf.status.read');
    return this.i18n.t(`plan.rf.status.${this.saveState()}`);
  });
  protected readonly mineKey = computed<I18nKey>(() => (this.canEdit() ? 'plan.rf.mine' : 'plan.rf.mine.other'));

  constructor() {
    const student = this.route.snapshot.queryParamMap.get('student') ?? '';
    if (student) this.plan.child.set(student);
    effect(() => {
      this.id();
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected level(i: number): GoalLevel {
    return this.levels()[i] ?? GoalLevel.GOAL_LEVEL_UNSPECIFIED;
  }

  protected levelText(l: GoalLevel): string {
    return this.i18n.t(levelKey(l));
  }

  protected answerText(i: number): string {
    return this.answers()[i] ?? '';
  }

  protected value(event: Event): string {
    return (event.target as HTMLTextAreaElement).value;
  }

  /** Rates a goal; choosing the level again clears it (a goal may stay unrated). */
  protected rate(i: number, l: GoalLevel): void {
    if (!this.firstOpen()) return;
    const levels = [...this.levels()];
    while (levels.length < this.goals().length) levels.push(GoalLevel.GOAL_LEVEL_UNSPECIFIED);
    levels[i] = levels[i] === l ? GoalLevel.GOAL_LEVEL_UNSPECIFIED : l;
    this.levels.set(levels);
    this.touch();
  }

  protected answer(i: number, text: string): void {
    if (!this.firstOpen()) return;
    this.answers.update((a) => a.map((v, j) => (j === i ? text : v)));
    this.touch();
  }

  protected setEstimate(v: YesNo): void {
    if (!this.reviewOpen()) return;
    this.estimate.set(this.estimate() === v ? YesNo.YES_NO_UNSPECIFIED : v);
    this.touch();
  }

  protected setPrepared(v: YesNo): void {
    if (!this.reviewOpen()) return;
    this.prepared.set(this.prepared() === v ? YesNo.YES_NO_UNSPECIFIED : v);
    this.touch();
  }

  protected setNext(text: string): void {
    if (!this.reviewOpen()) return;
    this.next.set(text);
    this.touch();
  }

  private touch(): void {
    this.dirty = true;
    this.version++;
    void this.flush();
  }

  /** Saves what is on the screen; while a save runs, a change only asks for one more with the latest state. */
  private async flush(): Promise<void> {
    if (this.saving) {
      this.again = true;
      return;
    }
    this.saving = true;
    try {
      do {
        this.again = false;
        this.saveState.set('saving');
        try {
          const saved = await this.api.save(this.id(), this.levels(), this.answers(), {
            estimateRight: this.estimate(),
            preparationGood: this.prepared(),
            next: this.next(),
          });
          this.version++;
          if (!this.again) {
            this.dirty = false;
            this.data.set(saved);
          }
          this.saveState.set('saved');
        } catch (e) {
          console.warn('the self-reflection did not save', e);
          this.saveState.set('failed');
          this.again = false;
          // The completion was recorded meanwhile: the first part is read-only, so what was typed is dropped and the page loads
          // again. Any other failure (offline, a restart) keeps what is typed; the next change or reload saves it again.
          if (
            e instanceof GrpcError &&
            e.code === GrpcStatus.FAILED_PRECONDITION &&
            e.message === 'reflection_locked'
          ) {
            this.dirty = false;
            this.saving = false;
            this.saveState.set('idle');
            await this.load();
          }
        }
      } while (this.again);
    } finally {
      this.saving = false;
    }
    this.reloadIfIdle();
  }

  private reloadIfIdle(): void {
    if (!this.reloadWanted || this.saving || this.dirty) return;
    this.reloadWanted = false;
    void this.load();
  }

  private async load(): Promise<void> {
    const read = ++this.reads;
    try {
      await this.plan.ensureChildren();
      const seen = this.version;
      const r = await this.api.reflection(this.id());
      if (read !== this.reads) return;
      // A change or a save finished while the call ran: the answer is older than the screen, and filling it in would drop typed
      // text (and the next save would write the old state back). The save's own answer, or the next event, carries the newer state.
      if (seen !== this.version) {
        this.reloadWanted = true;
        this.reloadIfIdle();
        return;
      }
      this.data.set(r);
      // A change that is typed or in flight is not overwritten by the server's older state.
      if (!this.saving && !this.dirty) this.fill(r);
      else {
        // Not filled in: it may hold another person's change, so it is read again once nothing is pending.
        this.reloadWanted = true;
        if (!this.saving) void this.flush();
      }
      this.failed.set(false);
    } catch (e) {
      if (read !== this.reads) return;
      console.warn('the self-reflection did not load', e);
      this.failed.set(true);
    }
  }

  private fill(r: SelfReflection): void {
    const levels = r.goals.map((g) => g.selfLevel);
    this.levels.set(levels);
    this.answers.set([0, 1, 2].map((i) => r.answers[i] ?? ''));
    this.estimate.set(r.review?.estimateRight ?? YesNo.YES_NO_UNSPECIFIED);
    this.prepared.set(r.review?.preparationGood ?? YesNo.YES_NO_UNSPECIFIED);
    this.next.set(r.review?.next ?? '');
  }
}
