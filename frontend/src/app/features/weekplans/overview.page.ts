import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type {
  ListWeekPlansResponse,
  WeekPlanChoice,
  WeekPlanRow,
  WeekPlanSummary,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { PlaceChoice, PlaceFilter } from '../../core/lists/place-filter';
import { checked, numericDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MAX_TEXT } from './draft';
import { WeekPlansApi, reasonOf } from './weekplans.api';

/** The day so many days later, as the address holds it. */
export function isoOf(day: LocalDate, later = 0): string {
  return new Date(Date.UTC(day.year, day.month - 1, day.day + later)).toISOString().slice(0, 10);
}

/** A day of the address; undefined for none. */
export function dayOf(iso: string | null): LocalDate | undefined {
  const [, year, month, day] = /^(\d{4})-(\d\d)-(\d\d)$/.exec(iso ?? '') ?? [];
  return year ? { year: +year, month: +month!, day: +day! } : undefined;
}

/**
 * *Wochenplan* of the team (boards WeekTasks, WeekTasksPhone; REQ-CUST-ACAD-095, -098; UJ-16.S101, S104): the children by site, level and coach with the
 * plan of one week, first the own coachees and this week. Whoever makes the plans sees where one is missing, and gives one task to several children.
 */
@Component({
  selector: 'sk-week-plans-page',
  imports: [Button, Chip, Field, Icon, Input, LeaveQuestion, PlaceFilter, RouterLink],
  templateUrl: './overview.page.html',
  providers: [Leave],
  host: { class: 'sk-page', '[attr.data-kept]': 'kept()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekPlansPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly maxText = MAX_TEXT;
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  private readonly query = toSignal(this.route.queryParamMap, { initialValue: this.route.snapshot.queryParamMap });
  private readonly week = computed(() => this.query().get('week') ?? '');
  /** What she chose on this page; before that the server says what she chose last. */
  private readonly picked = signal<WeekPlanChoice | undefined>(undefined);
  protected readonly data = signal<ListWeekPlansResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly notKept = signal(false);
  /** Her last choice is stored. */
  protected readonly kept = signal(false);
  protected readonly choice = computed(
    () => this.picked() ?? this.data()?.choice ?? { siteId: '', levelId: '', coachUserId: '' },
  );
  /** The levels come from the server for the chosen site already. */
  protected readonly pairs = computed<PlaceChoice[]>(() =>
    (this.data()?.levels ?? []).map((l) => ({ siteId: this.choice().siteId, levelId: l.id })),
  );
  protected readonly missing = computed(() => (this.data()?.rows ?? []).filter((r) => r.missing).length);

  /** The children who get a task together, by plan. */
  private readonly ticked = signal<ReadonlySet<string>>(new Set());
  protected readonly chosen = computed(() =>
    (this.data()?.rows ?? []).filter((r) => r.canEdit && r.plan && this.ticked().has(r.plan.id)),
  );
  protected readonly choosable = computed(() => (this.data()?.rows ?? []).filter((r) => r.canEdit && r.plan));
  protected readonly task = signal<{ area: string; text: string; important: boolean } | undefined>(undefined);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly added = signal('');
  protected readonly problem = signal('');

  constructor() {
    effect(() => {
      this.api.changes();
      this.week();
      untracked(() => void this.load());
    });
    this.leave.watch({
      dirty: () => !!this.task()?.text.trim() || !!this.task()?.area.trim(),
      discard: () => this.task.set(undefined),
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.list(dayOf(this.week()), this.picked());
      if (call !== this.latest) return;
      this.data.set(answer);
      this.failed.set(false);
    } catch (error) {
      console.warn('the week plans did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected title(d: ListWeekPlansResponse): string {
    return this.i18n.t('weekplans.week', { first: numericDate(d.firstDay), last: numericDate(d.lastDay) });
  }

  protected days(p: WeekPlanSummary): string {
    return this.i18n.t('weekplans.days', { first: numericDate(p.firstDay), last: numericDate(p.lastDay) });
  }

  protected whoOf(r: WeekPlanRow): string {
    return [r.className, r.coachName].filter(Boolean).join(' · ');
  }

  protected until(r: WeekPlanRow): string {
    return this.i18n.t('weekplans.lastUntil', { date: numericDate(r.lastUntil) });
  }

  protected toWeek(later: number | undefined): Promise<boolean> {
    const first = this.data()?.firstDay;
    const week = later === undefined || !first ? null : isoOf(first, later);
    return this.router.navigate([], { relativeTo: this.route, queryParams: { week } });
  }

  protected async pick(change: Partial<WeekPlanChoice>): Promise<void> {
    const choice = { ...this.choice(), ...change };
    this.picked.set(choice);
    this.notKept.set(false);
    this.kept.set(false);
    void this.load();
    try {
      await this.api.choose(choice);
      if (this.picked() === choice) this.kept.set(true);
    } catch (error) {
      console.warn('the choice was not kept', error);
      this.notKept.set(true);
    }
  }

  protected isChosen(r: WeekPlanRow): boolean {
    return !!r.plan && this.ticked().has(r.plan.id);
  }

  protected toggle(planId: string): void {
    const next = new Set(this.ticked());
    if (!next.delete(planId)) next.add(planId);
    this.ticked.set(next);
  }

  protected toggleAll(): void {
    const all = this.choosable().map((r) => r.plan!.id);
    this.ticked.set(new Set(this.chosen().length === all.length ? [] : all));
  }

  protected openTask(): void {
    this.tried.set(false);
    this.added.set('');
    this.problem.set('');
    this.task.set({ area: '', text: '', important: false });
  }

  protected set(change: Partial<{ area: string; text: string; important: boolean }>): void {
    this.task.update((t) => t && { ...t, ...change });
  }

  protected async addTask(event: Event): Promise<void> {
    event.preventDefault();
    const t = this.task();
    const plans = this.chosen().map((r) => r.plan!.id);
    if (!t || this.busy() || plans.length === 0) return;
    this.tried.set(true);
    if (!t.area.trim() || !t.text.trim()) return;
    this.busy.set(true);
    this.problem.set('');
    try {
      const n = await this.api.addToMany(plans, t.area.trim(), {
        id: '',
        text: t.text.trim(),
        important: t.important,
        goal: '',
        material: '',
        link: '',
        steps: [],
        takenFrom: '',
      });
      this.task.set(undefined);
      this.ticked.set(new Set());
      this.added.set(this.i18n.t(n === 1 ? 'weekplans.many.added.one' : 'weekplans.many.added', { n }));
      await this.load();
    } catch (error) {
      console.warn('the task was not added', error);
      const full = reasonOf(error) === 'full';
      this.problem.set(this.i18n.t(full ? 'weekplans.error.full' : 'weekplans.error.save'));
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }
}
