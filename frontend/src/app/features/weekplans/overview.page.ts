import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type {
  ListWeekPlansResponse,
  WeekPlanChoice,
  WeekPlanRow,
  WeekPlanSummary,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { PeopleSearch } from '../../core/lists/people-search';
import { PlaceChoice, PlaceFilter } from '../../core/lists/place-filter';
import { ListSearch } from '../../core/lists/search';
import { checked, numericDate, value } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { SessionStore } from '../../core/rpc/session.store';
import { Turns } from '../../core/rpc/turns';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MAX_TEXT } from './draft';
import { WeekPrint } from './print-card';
import { MAX_AT_ONCE, WeekPlansApi, dayOf, isoOf, reasonOf } from './weekplans.api';

/**
 * *Wochenplan* of the team (boards WeekTasks, WeekTasksPhone; REQ-CUST-ACAD-095, -098; UJ-16.S101, S104): the children by site, level and coach with the
 * plan of one week, first the own coachees and this week. Whoever makes the plans sees where one is missing, and gives one task to several children.
 */
@Component({
  selector: 'sk-week-plans-page',
  imports: [Button, Chip, Field, Icon, Input, LeaveQuestion, PeopleSearch, PlaceFilter, RouterLink, WeekPrint],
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
  protected readonly most = MAX_AT_ONCE;
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  private readonly query = toSignal(this.route.queryParamMap, { initialValue: this.route.snapshot.queryParamMap });
  protected readonly week = computed(() => this.query().get('week') ?? '');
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
  protected readonly search = new ListSearch();
  /** The rows that the search leaves; the numbers, the task for several children and the paper follow them. */
  protected readonly rows = computed(() =>
    this.search.find(this.data()?.rows ?? [], (r) => [r.name, r.className, r.coachName]),
  );
  protected readonly missing = computed(() => this.rows().filter((r) => r.missing).length);

  /**
   * The chosen children: whoever has a plan is printed, whoever's plans she makes gets a task or an empty form. Only those on the screen: who is ticked
   * and hidden by the search stays ticked and gets nothing.
   */
  private readonly ticked = signal<ReadonlySet<string>>(new Set());
  protected readonly choosable = computed(() => this.rows().filter((r) => r.canEdit || r.plan));
  protected readonly chosen = computed(() => this.choosable().filter((r) => this.ticked().has(r.studentId)));
  protected readonly makes = computed(() => (this.data()?.rows ?? []).some((r) => r.canEdit));
  /** The card stays while the search hides everybody: a task that is being typed is not lost. */
  protected readonly many = computed(() => (this.data()?.rows ?? []).some((r) => r.canEdit || r.plan));
  /** Those of them who get a task: the ones whose plans she makes, with a plan in this week. */
  protected readonly adding = computed(() => this.chosen().filter((r) => r.canEdit && r.plan));
  protected readonly printing = signal(false);
  protected readonly plans = computed(() => this.chosen().flatMap((r) => (r.plan ? [r.plan.id] : [])));
  protected readonly forms = computed(() => this.chosen().flatMap((r) => (r.canEdit ? [r.studentId] : [])));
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

  /** The week on the screen, for the form of a new plan: also while she has not leafed. */
  protected weekShown(d: ListWeekPlansResponse): string {
    return isoOf(d.firstDay!, 0);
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

  /** The choices are kept one after the other: the last one is what she finds next time. */
  private readonly inTurn = new Turns();
  private readonly choices = new LastChoice();

  protected async pick(change: Partial<WeekPlanChoice>): Promise<void> {
    const choice = { ...this.choice(), ...change };
    this.picked.set(choice);
    this.notKept.set(false);
    this.kept.set(false);
    void this.load();
    const saved = await this.choices.save(
      'choice',
      () => this.inTurn.run(() => this.api.choose(choice)),
      () => this.notKept.set(true),
    );
    if (saved && this.picked() === choice) this.kept.set(true);
  }

  protected isChosen(r: WeekPlanRow): boolean {
    return this.ticked().has(r.studentId);
  }

  protected toggle(studentId: string): void {
    const next = new Set(this.ticked());
    if (!next.delete(studentId)) next.add(studentId);
    this.ticked.set(next);
  }

  protected toggleAll(): void {
    const off = this.chosen().length === this.choosable().length;
    const next = new Set(this.ticked());
    for (const r of this.choosable())
      if (off) next.delete(r.studentId);
      else next.add(r.studentId);
    this.ticked.set(next);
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
    const plans = this.adding().map((r) => r.plan!.id);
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
        pictureId: '',
        table: undefined,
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
