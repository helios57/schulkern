import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import type {
  WeekPlanOption,
  GetWeekPlanStartResponse,
  OpenWeekPlanTask,
  WeekPlanReflection,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { BackLink } from '../../core/back-link';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { injectOwnNavigation } from '../../core/own-navigation';
import { checked, numericDate, parseDate, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import {
  AreaDraft,
  MAX_AREAS,
  MAX_STEPS,
  MAX_TASKS,
  MAX_TEXT,
  PlanDraft,
  TaskDraft,
  areasOf,
  draftOf,
  fromPrevious,
  fromTemplate,
  newArea,
  newStep,
  newTask,
  saysOf,
  taskDraft,
  up,
  withTask,
  withoutDecided,
  wrongIn,
} from './draft';
import { WeekExtras } from './extras';
import { WeekPlansApi, dayOf, reasonOf } from './weekplans.api';

const REFUSED: Readonly<Record<string, I18nKey>> = {
  table_filled: 'weekplans.error.tableFilled',
  picture: 'weekplans.error.picture',
  days_taken: 'weekplans.error.taken',
  level_off: 'weekplans.error.off',
  student: 'weekplans.denied',
  plan: 'weekplans.error.changed',
};

/**
 * The form of a week plan (boards WeekTaskForm, WeekTaskFormPhone; REQ-CUST-ACAD-096; UJ-16.S102): a new one begins with the template of the level or
 * like the plan before, whose open tasks the coach takes over or leaves out one by one; the goal the child set in her coaching can become a task. It is
 * saved as a whole, as a draft or released. The form keeps the version it was opened with; what the child ticks and adds meanwhile stays hers.
 */
@Component({
  selector: 'sk-week-plan-form-page',
  imports: [BackLink, Button, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote, WeekExtras],
  templateUrl: './form.page.html',
  providers: [Leave],
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekPlanFormPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  private readonly leave = inject(Leave);
  private readonly go = injectOwnNavigation();
  private readonly route = inject(ActivatedRoute).snapshot;
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly max = { areas: MAX_AREAS, tasks: MAX_TASKS, steps: MAX_STEPS, text: MAX_TEXT };

  /** The pictures of the school to choose from. */
  protected readonly collection = signal<readonly WeekPlanOption[]>([]);

  protected readonly student = this.route.paramMap.get('student') ?? '';
  private readonly planId = this.route.queryParamMap.get('plan') ?? '';
  /** The week she chose on the overview. */
  private readonly week = dayOf(this.route.queryParamMap.get('week'));
  protected readonly start = signal<GetWeekPlanStartResponse | undefined>(undefined);
  protected readonly failed = signal<I18nKey | undefined>(undefined);
  protected readonly draft = signal<PlanDraft | undefined>(undefined);
  private before = '';
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  /** The tasks whose details are open, by key. */
  protected readonly details = signal<ReadonlySet<number>>(new Set());
  protected readonly stale = new StaleSave();
  private readonly problem = signal<I18nKey | undefined>(undefined);
  protected readonly wrong = computed(() => {
    const d = this.draft();
    return d && this.tried() ? wrongIn(d) : undefined;
  });
  protected readonly refusal = computed(() => {
    const key = this.stale.text() ?? this.problem() ?? (this.wrong() ? 'weekplans.error.form' : undefined);
    return key ? this.i18n.t(key) : '';
  });
  /** The open tasks of the plans before that wait for her decision: a task she takes out of the plan again waits again. */
  protected readonly open = computed<readonly OpenWeekPlanTask[]>(() => {
    const d = this.draft();
    const taken = (d?.areas ?? []).flatMap((a) => a.tasks.map((t) => t.takenFrom));
    const decided = new Set([...(d?.leftOut ?? []), ...taken]);
    return (this.start()?.open ?? []).filter((o) => !decided.has(o.task!.id));
  });
  /** How many of them she left out in this form. */
  protected readonly left = computed(
    () => (this.start()?.open ?? []).filter((o) => this.draft()?.leftOut.includes(o.task!.id)).length,
  );
  /** The look back of the plan before, when there is something in it. */
  protected readonly lookBack = computed<WeekPlanReflection | undefined>(() => {
    const r = this.start()?.previous?.reflection;
    return r && r.insights + r.progress + r.challenges ? r : undefined;
  });

  constructor() {
    this.leave.watch({
      dirty: () => !!this.draft() && saysOf(this.draft()!) !== this.before,
      discard: () => this.draft.set(undefined),
    });
    let latest = 0;
    effect(() => {
      this.api.changes(); // the collection follows live; what she typed stays
      const call = ++latest;
      untracked(() =>
        this.api.pictures().then(
          (list) => call === latest && this.collection.set(list),
          (error: unknown) => console.warn('the pictures of the school did not load', error),
        ),
      );
    });
    void this.load().catch((error: unknown) => {
      console.warn('the form of the week plan did not load', error);
      this.failed.set(REFUSED[reasonOf(error)] ?? 'weekplans.failed');
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private async load(): Promise<void> {
    const start = await this.api.start(this.student, this.planId, this.week);
    this.start.set(start);
    this.failed.set(undefined);
    this.tried.set(false);
    this.problem.set(undefined);
    if (start.plan) this.begin(draftOf(start.plan, start.leftOut));
    else if (!start.previous) this.begin(fromTemplate(start));
    else this.draft.set(undefined); // she chooses first
  }

  /** A new plan is not typed yet, but it is nowhere else: leaving it untouched asks nothing. */
  private begin(draft: PlanDraft): void {
    this.before = saysOf(draft);
    this.draft.set(draft);
  }

  protected useTemplate(): void {
    this.begin(fromTemplate(this.start()!));
  }

  protected usePrevious(): void {
    this.begin(fromPrevious(this.start()!));
  }

  protected previousDays(): string {
    const p = this.start()?.previous;
    return this.i18n.t('weekplans.days', { first: numericDate(p?.firstDay), last: numericDate(p?.lastDay) });
  }

  protected set(change: Partial<PlanDraft>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected setArea(key: number, change: Partial<AreaDraft>): void {
    this.set({ areas: this.draft()!.areas.map((a) => (a.key === key ? { ...a, ...change } : a)) });
  }

  protected addArea(): void {
    this.set({ areas: [...this.draft()!.areas, newArea()] });
  }

  protected removeArea(key: number): void {
    this.set({ areas: this.draft()!.areas.filter((a) => a.key !== key) });
  }

  protected areaUp(at: number): void {
    this.set({ areas: up(this.draft()!.areas, at) });
  }

  protected setTask(area: AreaDraft, key: number, change: Partial<TaskDraft>): void {
    this.setArea(area.key, { tasks: area.tasks.map((t) => (t.key === key ? { ...t, ...change } : t)) });
  }

  protected addTask(area: AreaDraft): void {
    this.setArea(area.key, { tasks: [...area.tasks, newTask()] });
  }

  protected removeTask(area: AreaDraft, key: number): void {
    this.setArea(area.key, { tasks: area.tasks.filter((t) => t.key !== key) });
  }

  protected taskUp(area: AreaDraft, at: number): void {
    this.setArea(area.key, { tasks: up(area.tasks, at) });
  }

  protected toggle(key: number): void {
    const next = new Set(this.details());
    if (!next.delete(key)) next.add(key);
    this.details.set(next);
  }

  /** What a closed task has besides its text. */
  protected more(t: TaskDraft): string {
    const parts: string[] = [];
    if (t.important) parts.push(this.i18n.t('weekplans.important'));
    if (t.steps.length > 0) parts.push(this.i18n.t('weekplans.steps.n', { n: t.steps.length }));
    if (t.goal) parts.push(this.i18n.t('weekplans.goal'));
    if (t.material) parts.push(this.i18n.t('weekplans.material'));
    if (t.link) parts.push(this.i18n.t('weekplans.link'));
    if (t.pictureId) parts.push(this.i18n.t('weekplans.picture'));
    if (t.columns.length > 0) parts.push(this.i18n.t('weekplans.table'));
    return parts.join(' · ');
  }

  protected setStep(area: AreaDraft, t: TaskDraft, key: number, text: string): void {
    this.setTask(area, t.key, { steps: t.steps.map((s) => (s.key === key ? { ...s, text } : s)) });
  }

  protected addStep(area: AreaDraft, t: TaskDraft): void {
    this.setTask(area, t.key, { steps: [...t.steps, newStep()] });
  }

  protected removeStep(area: AreaDraft, t: TaskDraft, key: number): void {
    this.setTask(area, t.key, { steps: t.steps.filter((s) => s.key !== key) });
  }

  /** The area an open task stood in, and whether the child wrote it. */
  protected whereOf(o: OpenWeekPlanTask): string {
    const days = this.i18n.t('weekplans.days', { first: numericDate(o.firstDay), last: numericDate(o.lastDay) });
    return [o.area, o.task!.own ? this.i18n.t('weekplans.own.child') : '', days].filter(Boolean).join(' · ');
  }

  protected take(o: OpenWeekPlanTask): void {
    this.draft.update((d) => d && withTask(d, o.area, taskDraft(o.task!, 'taken')));
  }

  protected leaveOut(o: OpenWeekPlanTask): void {
    this.set({ leftOut: [...this.draft()!.leftOut, o.task!.id] });
  }

  protected askAgain(): void {
    const ids = new Set((this.start()?.open ?? []).map((o) => o.task!.id));
    this.set({ leftOut: this.draft()!.leftOut.filter((id) => !ids.has(id)) });
  }

  protected takeGoal(goal: string): void {
    this.draft.update((d) => d && withTask(d, '', newTask(goal.slice(0, MAX_TEXT))));
  }

  protected goalTaken(goal: string): boolean {
    return !!this.draft()?.areas.some((a) => a.tasks.some((t) => t.text === goal.slice(0, MAX_TEXT)));
  }

  protected async save(event: Event, release: boolean): Promise<void> {
    event.preventDefault();
    const d = this.draft();
    if (!d || this.saving()) return;
    this.tried.set(true);
    this.problem.set(undefined);
    this.stale.clear();
    if (wrongIn(d)) return;
    this.saving.set(true);
    try {
      const answer = await this.api.save({
        studentId: this.student,
        planId: this.planId,
        rowVersion: this.start()?.plan?.rowVersion ?? 0n,
        firstDay: parseDate(d.first),
        lastDay: parseDate(d.last),
        areas: areasOf(d),
        leftOut: [...d.leftOut],
        release,
      });
      // What is typed while it was saved is not in it: the page asks before those words go.
      this.before = saysOf(d);
      await this.go(() => ({
        commands: ['/week-plans/child', this.student],
        extras: { queryParams: { plan: answer.planId }, replaceUrl: true },
      }));
    } catch (error) {
      console.warn('the week plan was not saved', error);
      if (!this.stale.refused(error)) this.problem.set(REFUSED[reasonOf(error)] ?? 'weekplans.error.save');
    } finally {
      this.saving.set(false);
    }
  }

  /**
   * *Neuen Stand laden*. When somebody saved this very plan, her form begins anew. When only an open task was decided meanwhile, what she typed stays and that
   * task goes out of it; one she has rewritten stays as a task of its own.
   */
  protected renew(): Promise<void> {
    return this.stale.reload(async () => {
      const [draft, before] = [this.draft(), this.start()];
      const start = await this.api.start(this.student, this.planId, this.week);
      if (!draft || start.plan?.rowVersion !== before?.plan?.rowVersion) return this.load();
      this.start.set(start);
      this.draft.set(withoutDecided(draft, before?.open ?? [], start.open));
    });
  }
}
