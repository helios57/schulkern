import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type {
  GetWeekPlansResponse,
  WeekPlan,
  WeekPlanArea,
  WeekPlanTask,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { checked, numericDate, value } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MAX_TEXT } from './draft';
import { WeekPicture } from './picture';
import { WeekPrint } from './print-card';
import { ReflectionCard } from './reflection-card';
import { TableDrafts } from './table-drafts';
import { WeekTable } from './task-table';
import { WeekPlansApi, reasonOf } from './weekplans.api';

/** The plan with a task changed. */
function changed(plan: WeekPlan, taskId: string, change: (t: WeekPlanTask) => WeekPlanTask): WeekPlan {
  const each = (list: WeekPlanTask[]) => list.map((t) => (t.id === taskId ? change(t) : t));
  return { ...plan, areas: plan.areas.map((a) => ({ ...a, tasks: each(a.tasks) })), loose: each(plan.loose) };
}

/**
 * The week plan of a child (boards WeekTaskPlan, WeekTaskPlanPhone; REQ-CUST-ACAD-096, -097; UJ-15.S90, S91, UJ-16.S102): to read for everybody who may, to
 * tick off for the child and whoever makes her plans. The child adds tasks of her own. Older plans are leafed through. As a family's page it asks for the own
 * children; at the school the address names the child. Who may what is the server's answer, asked again with every change.
 */
@Component({
  selector: 'sk-week-plan-child-page',
  imports: [
    BackLink,
    Button,
    Chip,
    Field,
    Icon,
    Input,
    LeaveQuestion,
    ReflectionCard,
    RouterLink,
    WeekPicture,
    WeekPrint,
    WeekTable,
  ],
  templateUrl: './child.page.html',
  providers: [Leave, TableDrafts],
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekPlanChildPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly maxText = MAX_TEXT;

  /** The child of the address; empty on the page of a family. */
  protected readonly student = this.route.snapshot.paramMap.get('student') ?? '';
  private readonly query = toSignal(this.route.queryParamMap, { initialValue: this.route.snapshot.queryParamMap });
  private readonly asked = computed(() => this.student || (this.query().get('child') ?? ''));
  private readonly planId = computed(() => this.query().get('plan') ?? '');

  protected readonly data = signal<GetWeekPlansResponse | undefined>(undefined);
  protected readonly plan = computed(() => this.data()?.plan);
  protected readonly failed = signal(false);
  /** She may not read the plans of this child (any more). */
  protected readonly denied = signal(false);
  protected readonly problem = signal('');
  protected readonly busy = signal(false);
  protected readonly note = signal('');
  /** The area whose line for an own task is open, and what is typed there. */
  protected readonly adding = signal('');
  protected readonly text = signal('');
  /** The own task that is changed. */
  protected readonly editing = signal('');
  /** What it said when she opened it, and what it says now: she may have changed it on another device. */
  private readonly opened = signal('');
  private readonly edited = computed(() =>
    this.areas()
      .flatMap((a) => a.tasks)
      .find((t) => t.id === this.editing()),
  );
  protected readonly changedTo = computed(() => {
    const now = this.edited()?.text;
    return now !== undefined && now !== this.opened() ? now : undefined;
  });
  /** What she typed for a task or an area that is gone, or that she may not write in any more: it stays in sight to be copied. */
  protected readonly homeless = computed(() => {
    const has = this.adding() ? this.data()?.canAdd && this.areas().some((a) => a.id === this.adding()) : this.edited();
    return (this.adding() || this.editing()) && !has ? this.text().trim() : '';
  });
  /** *Entwurf löschen* was clicked. */
  protected readonly removing = signal(false);
  protected readonly printing = signal(false);
  protected readonly printed = computed(() => (this.plan() ? [this.plan()!.id] : []));
  /** Whoever makes her plans prints an empty form too. */
  protected readonly forms = computed(() => (this.data()?.canEdit ? [this.data()!.studentId] : []));
  protected readonly hasReleased = computed(() => !!this.data()?.plans.some((p) => p.released));
  private readonly document = inject(DOCUMENT);

  protected readonly at = computed(() => {
    const d = this.data();
    return d ? d.plans.findIndex((p) => p.id === d.plan?.id) : -1;
  });
  protected readonly newer = computed(() => (this.at() > 0 ? this.data()?.plans[this.at() - 1] : undefined));
  protected readonly older = computed(() => (this.at() >= 0 ? this.data()?.plans[this.at() + 1] : undefined));
  protected readonly areas = computed<readonly WeekPlanArea[]>(() => {
    const p = this.plan();
    if (!p) return [];
    return p.loose.length > 0 ? [...p.areas, { id: '', name: '', tasks: p.loose }] : p.areas;
  });
  protected readonly progress = computed(() => {
    const tasks = this.areas().flatMap((a) => a.tasks);
    return { done: tasks.filter((t) => t.done).length, n: tasks.length };
  });

  protected readonly drafts = inject(TableDrafts);

  constructor() {
    this.drafts.after = () => this.load();
    this.leave.watch({
      dirty: this.drafts.dirty,
      discard: () => this.drafts.forget(),
      settles: () => this.drafts.settles(),
    });
    this.leave.watch({
      dirty: () => this.ticks().size > 0,
      discard: () => this.ticks.set(new Set()),
      settles: () => Promise.all(this.ticks()).then((all) => all.every(Boolean)),
    });
    // Back again: the plan as it is now first, then what could not be saved meanwhile.
    let seen = this.api.connects();
    effect(() => {
      const now = this.api.connects();
      if (now === seen) return;
      seen = now;
      this.drafts.connected();
      untracked(() => void this.load());
    });
    effect(() => {
      this.api.changes();
      this.asked();
      this.planId();
      untracked(() => void this.load());
    });
    inject(Leave).watch({
      dirty: () => (this.adding() !== '' || this.editing() !== '') && this.text().trim() !== '',
      discard: () => this.stop(),
    });
  }

  protected days(p: Pick<WeekPlan, 'firstDay' | 'lastDay'>): string {
    return this.i18n.t('weekplans.days', { first: numericDate(p.firstDay), last: numericDate(p.lastDay) });
  }

  private latest = 0;
  /** The ticks that are under way, each with whether it was saved: no older answer takes them off the screen again. */
  private readonly ticks = signal<ReadonlySet<Promise<boolean>>>(new Set());
  protected async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.child(this.asked(), this.planId());
      if (call !== this.latest || untracked(this.ticks).size > 0) return;
      this.data.set(answer);
      this.drafts.read(answer.plan, answer.canTick);
      this.failed.set(false);
      this.denied.set(false);
    } catch (error) {
      if (call !== this.latest) return;
      if (reasonOf(error) === 'student' || reasonOf(error) === 'plan') {
        this.data.set(undefined);
        this.denied.set(true);
      } else this.failed.set(true);
    }
  }

  protected async choose(params: { child?: string; plan?: string }): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    this.note.set('');
    await this.router.navigate([], { relativeTo: this.route, queryParams: params, queryParamsHandling: 'replace' });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  protected async tick(taskId: string, stepId: string, event: Event): Promise<void> {
    const done = checked(event);
    this.problem.set('');
    this.data.update((d) =>
      d?.plan
        ? {
            ...d,
            plan: changed(d.plan, taskId, (t) =>
              stepId ? { ...t, steps: t.steps.map((s) => (s.id === stepId ? { ...s, done } : s)) } : { ...t, done },
            ),
          }
        : d,
    );
    const sent = this.api.tick(taskId, stepId, done).then(
      () => true,
      (error: unknown) => {
        this.refused(error);
        return false;
      },
    );
    this.ticks.update((all) => new Set(all).add(sent));
    await sent;
    this.ticks.update((all) => new Set([...all].filter((t) => t !== sent)));
    if (this.ticks().size === 0) await this.load();
  }

  protected open(area: string, task?: WeekPlanTask): void {
    this.problem.set('');
    this.adding.set(task ? '' : area);
    this.editing.set(task?.id ?? '');
    this.text.set(task?.text ?? '');
    this.opened.set(task?.text ?? '');
  }

  protected stop(): void {
    this.adding.set('');
    this.editing.set('');
    this.text.set('');
  }

  /** She has copied the words that have no field any more. */
  protected drop(): void {
    this.drafts.forget(this.drafts.homeless());
    if (this.homeless()) this.stop();
  }

  protected saveOwn(event: Event): Promise<void> {
    event.preventDefault();
    const typed = this.text();
    const text = typed.trim();
    const plan = this.plan();
    if (!text || !plan) return Promise.resolve();
    const [task, area] = [this.editing(), this.adding()];
    return this.act(async () => {
      const id = await this.api.saveOwn(plan.id, task, area, this.edited()?.text ?? '', text);
      if (this.text() === typed) return this.stop();
      // She typed on while it was saved: that is a change of the saved task.
      await this.load();
      this.adding.set('');
      this.editing.set(id);
      this.opened.set(text);
    });
  }

  protected removeOwn(task: WeekPlanTask): Promise<void> {
    return this.act(async () => {
      await this.api.removeOwn(task.id);
      this.stop();
    });
  }

  /** All her released plans as one file. */
  protected keep(): Promise<void> {
    return this.act(async () => saveFile(this.document, await this.api.all(this.data()!.studentId)));
  }

  protected date(d: LocalDate): string {
    return numericDate(d);
  }

  protected release(plan: WeekPlan): Promise<void> {
    return this.act(async () => {
      await this.api.release(plan.id, plan.rowVersion);
      this.note.set(this.i18n.t('weekplans.released'));
    });
  }

  protected remove(plan: WeekPlan): Promise<void> {
    return this.act(async () => {
      await this.api.remove(plan.id, plan.rowVersion);
      this.removing.set(false);
      this.note.set(this.i18n.t('weekplans.removed'));
      await this.router.navigate([], { relativeTo: this.route, queryParams: {}, replaceUrl: true });
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    this.note.set('');
    try {
      await run();
      await this.load();
    } catch (error) {
      this.refused(error);
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }

  private refused(error: unknown): void {
    console.warn('the change of the week plan was refused', error);
    const reason = reasonOf(error);
    this.problem.set(
      this.i18n.t(
        reason === 'stale' || reason === 'task' || reason === 'plan'
          ? 'weekplans.error.changed'
          : reason === 'full'
            ? 'weekplans.error.full'
            : reason === 'level_off'
              ? 'weekplans.error.off'
              : 'weekplans.error.save',
      ),
    );
  }
}
