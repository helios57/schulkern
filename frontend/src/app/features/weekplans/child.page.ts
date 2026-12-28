import {
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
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
import { Leave, LeaveQuestion, TypedForm } from '../../core/leave';
import { checked, numericDate, value } from '../../core/people/labels';
import { Turns } from '../../core/rpc/turns';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MAX_TEXT } from './draft';
import { OwnForm } from './own-form';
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
  /** The own task she writes or changes. */
  protected readonly form = signal<OwnForm | undefined>(undefined);
  private readonly ownTasks = computed(() =>
    this.areas()
      .flatMap((a) => a.tasks)
      .filter((t) => t.own),
  );
  /** The task of the form as the plan has it now. */
  private readonly edited = computed(() => this.ownTasks().find((t) => t.id === this.form()?.task()));
  /** What another device of hers wrote there meanwhile. */
  protected readonly changedTo = computed(() => {
    const [f, now] = [this.form(), this.edited()?.text];
    return !f || now === undefined || now === f.base() || f.sent.has(now) ? undefined : now;
  });
  /** What she typed in the form and the server does not have. */
  private readonly typed = computed(() => {
    const f = this.form();
    const text = f?.text().trim() ?? '';
    return !f || text === f.base() || text === this.edited()?.text ? '' : text;
  });
  /** What she typed for a task or an area that is gone, or that she may not write in any more: it stays in sight to be copied. */
  protected readonly homeless = computed(() => {
    const f = this.form();
    const has = f?.task() ? this.edited() : this.areas().some((a) => a.id === f?.area);
    return this.data()?.canAdd && has ? '' : this.typed();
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
    this.leave.watch(this.own);
    afterRenderEffect(() => {
      const field: HTMLInputElement | undefined = this.field()?.nativeElement;
      const at = this.cursor;
      if (!field || !at || field === at.field) return;
      this.cursor = undefined;
      field.focus();
      field.setSelectionRange(at.start, at.end);
    });
  }

  protected days(p: Pick<WeekPlan, 'firstDay' | 'lastDay'>): string {
    return this.i18n.t('weekplans.days', { first: numericDate(p.firstDay), last: numericDate(p.lastDay) });
  }

  private latest = 0;
  /** The ticks that are under way, each with whether it was saved: no older answer takes them off the screen again. */
  private readonly ticks = signal<ReadonlySet<Promise<boolean>>>(new Set());
  /** Reads the plan again; the answer of the server, or undefined when there was none. */
  protected async load(): Promise<GetWeekPlansResponse | undefined> {
    const call = ++this.latest;
    try {
      const answer = await this.api.child(this.asked(), this.planId());
      if (call !== this.latest || untracked(this.ticks).size > 0) return answer;
      this.data.set(answer);
      this.drafts.read(answer.plan, answer.canTick);
      this.failed.set(false);
      this.denied.set(false);
      return answer;
    } catch (error) {
      if (call !== this.latest) return undefined;
      if (reasonOf(error) === 'student' || reasonOf(error) === 'plan') {
        this.data.set(undefined);
        this.drafts.read(undefined, false);
        this.denied.set(true);
      } else this.failed.set(true);
      return undefined;
    }
  }

  protected async choose(params: { child?: string; plan?: string }): Promise<void> {
    if (!(await this.leave.mayLeave())) return;
    this.form.set(undefined);
    this.note.set('');
    await this.router.navigate([], { relativeTo: this.route, queryParams: params, queryParamsHandling: 'replace' });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  /** The ticks go out one after the other: of several clicks on one task the last one holds. */
  private readonly inTurn = new Turns();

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
    const sent = this.inTurn
      .run(() => this.api.tick(taskId, stepId, done))
      .then(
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

  /** The form as something that asks before its words are lost. */
  private readonly own: TypedForm = {
    dirty: () => this.form()?.sending() !== undefined || this.typed() !== '',
    discard: () => this.form.set(undefined),
    settles: () => {
      const f = this.form();
      return f?.sending() === f?.text() ? f?.answer : undefined;
    },
  };

  /** The last click that opens or closes the form counts. */
  private turn = 0;
  /** Puts another form in the place of the open one, or none; asks first when words would be lost. */
  private async replace(next?: () => OwnForm | undefined): Promise<void> {
    const turn = ++this.turn;
    if (!(await this.leave.mayLeave([this.own])) || turn !== this.turn) return;
    this.problem.set('');
    this.cursor = undefined;
    this.form.set(next?.());
  }

  protected open(area: string, task?: WeekPlanTask): Promise<void> {
    // What the form knows is what stands there when it opens: a save it waited for is among it.
    return this.replace(() => {
      const plan = this.plan();
      const known = new Set([...this.ownTasks().map((t) => t.id), ...this.saved]);
      return plan && new OwnForm(plan.id, area, known, this.ownTasks().find((t) => t.id === task?.id) ?? task);
    });
  }

  protected close(): Promise<void> {
    return this.replace();
  }

  /** She has copied the words that have no field any more. */
  protected drop(): void {
    this.drafts.forget(this.drafts.homeless());
    if (this.homeless()) this.form.set(undefined);
  }

  protected async saveOwn(event: Event): Promise<void> {
    event.preventDefault();
    const f = this.form();
    if (!f || !f.text().trim() || f.sending() !== undefined) return;
    this.problem.set('');
    this.note.set('');
    f.answer = this.sendOwn(f);
    await f.answer;
  }

  /** The own tasks this page saved, also while the plan is not read again yet. */
  private readonly saved = new Set<string>();
  private readonly field = viewChild('own', { read: ElementRef<HTMLInputElement> });
  /** Where she was typing in the field of a new task that became a saved one: the field that takes its place gets the focus back. */
  private cursor: { field: HTMLInputElement; start: number | null; end: number | null } | undefined;

  /** The form of a new task is the one of a saved task from now on; its field is built anew at the place of the task. */
  private becomes(f: OwnForm, id: string): void {
    const field: HTMLInputElement | undefined = this.field()?.nativeElement;
    if (!f.task() && this.form() === f && field && field === this.document.activeElement)
      this.cursor = { field, start: field.selectionStart, end: field.selectionEnd };
    f.task.set(id);
  }

  /** Sends the form and says whether it was saved. The answer changes this form alone, and what is said on the page only while it is open. */
  private async sendOwn(f: OwnForm): Promise<boolean> {
    const typed = f.text();
    const text = typed.trim();
    f.sending.set(typed);
    const open = () => this.form() === f;
    if (!f.task() && f.sent.size > 0) {
      // The answer to the new task was lost: only the plan as it is now says whether it is there. If it is, from now on she changes it.
      const now = await this.load();
      const area = now?.plan?.areas.find((a) => a.id === f.area);
      const there = area?.tasks.find((t) => t.own && !f.known.has(t.id) && f.sent.has(t.text));
      if (!now) {
        if (open()) this.problem.set(this.i18n.t('weekplans.error.save'));
        f.sending.set(undefined);
        return false;
      }
      if (there) {
        f.base.set(there.text);
        this.becomes(f, there.id);
      }
    }
    f.sent.add(text);
    const own = { planId: f.plan, taskId: f.task(), areaId: f.area, before: this.edited()?.text ?? f.base(), text };
    try {
      const id = await this.api.saveOwn(own, f.commands);
      this.saved.add(id);
      if (open() && f.text() === typed) {
        this.form.set(undefined);
        void this.load();
        return true;
      }
      // She typed on while it was saved: that is a change of the saved task.
      await this.load();
      f.base.set(text);
      this.becomes(f, id);
      return true;
    } catch (error) {
      await this.load();
      const now = this.edited()?.text;
      // Only her own save before stood there, whose answer was lost.
      if (open() && reasonOf(error) === 'stale' && now !== undefined && now !== own.before && f.sent.has(now)) {
        f.base.set(now);
        return await this.sendOwn(f);
      }
      if (open()) this.refused(error);
      return false;
    } finally {
      if (f.sending() === typed) f.sending.set(undefined);
    }
  }

  protected removeOwn(task: WeekPlanTask): Promise<void> {
    return this.act(async () => {
      await this.api.removeOwn(task.id);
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
