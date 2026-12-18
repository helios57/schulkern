import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { PlanReflections } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { Autosave } from './autosave';
import { MyGoalField } from './my-goal';
import { PlanApi } from './plan.api';
import { PlanNotesApi } from './plan-notes.api';
import { epochKey, initialWeek, weekKey, weekRange } from './plan-notes';

const WEEK_QUESTIONS: readonly I18nKey[] = ['plan.nt.q.w.1', 'plan.nt.q.w.2', 'plan.nt.q.w.3'];
const EPOCH_QUESTIONS: readonly I18nKey[] = ['plan.nt.q.e.1', 'plan.nt.q.e.2', 'plan.nt.q.e.3'];

/**
 * The weekly and epoch reflection (board SelfReflection, slice 2F.4; REQ-CUST-ACAD-024; UJ-15.S32, E17): the student, or a guardian of a
 * child without a login, answers three questions for each school week of the epoch and three for the whole epoch, saved as typed. An
 * earlier empty week can still be written; once the epoch is over everything is read-only. Coach, guardians, teachers and the school
 * admin read; nobody is told. Live.
 */
@Component({
  selector: 'sk-reflections-page',
  imports: [Chip, Field, Icon, Input, MyGoalField, RouterLink],
  providers: [PlanNotesApi],
  templateUrl: './reflections.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReflectionsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanNotesApi);
  protected readonly plan = inject(PlanApi);
  private readonly route = inject(ActivatedRoute);
  private readonly session = inject(SessionStore);

  protected readonly data = signal<PlanReflections | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly denied = signal(false);
  /** The epoch the person picked; empty for the one that runs today. */
  private readonly picked = signal('');
  protected readonly tab = signal<'weeks' | 'epoch'>('weeks');
  /** The Monday of the week on the screen, as `weekKey`. */
  protected readonly week = signal('');
  /** What is on the screen by `weekKey` or `epochKey`; the server's state fills it unless a save is pending. */
  protected readonly drafts = signal<Readonly<Record<string, string[]>>>({});
  private readonly saves = new Map<string, Autosave>();
  private readonly saveStates = signal(0);

  protected readonly epochKey = epochKey;
  protected readonly weekQuestions = WEEK_QUESTIONS;
  protected readonly epochQuestions = EPOCH_QUESTIONS;
  protected readonly canEdit = computed(() => !!this.data()?.canEdit);
  protected readonly weeks = computed(() => this.data()?.weeks ?? []);
  protected readonly shown = computed(() => this.weeks().find((w) => weekKey(w.weekStart) === this.week()));
  protected readonly child = computed(() => this.plan.children().find((c) => c.studentId === this.plan.child()));
  protected readonly title = computed(() =>
    this.child()
      ? this.i18n.t('plan.nt.title.child', { first: this.child()!.firstName })
      : this.i18n.t('plan.nt.title'),
  );
  protected readonly over = computed(() => this.i18n.t('plan.nt.over', { n: this.data()?.epochNumber ?? '' }));
  protected readonly intro = computed(() => {
    const d = this.data();
    if (!d) return '';
    if (d.over) return this.i18n.t('plan.nt.intro.over');
    return this.i18n.t(d.canEdit ? 'plan.nt.intro' : 'plan.nt.intro.read', { first: d.firstName });
  });
  /** The status line under the field on the screen. */
  protected readonly status = computed(() => {
    this.saveStates();
    if (!this.canEdit()) return this.i18n.t(this.data()?.over ? 'plan.nt.status.over' : 'plan.nt.status.read');
    const key = this.tab() === 'weeks' ? weekKey(this.shown()?.weekStart) : epochKey;
    return this.i18n.t(`plan.nt.status.${this.saves.get(key)?.state() ?? 'idle'}`);
  });

  constructor() {
    const student = this.route.snapshot.queryParamMap.get('student') ?? '';
    if (student) this.plan.child.set(student);
    const epoch = this.route.snapshot.queryParamMap.get('epoch') ?? '';
    if (epoch) this.picked.set(epoch);
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected rangeOf(w: { weekStart?: LocalDate; weekEnd?: LocalDate }): string {
    return weekRange(w.weekStart, w.weekEnd);
  }

  protected key(w: { weekStart?: LocalDate }): string {
    return weekKey(w.weekStart);
  }

  protected draft(key: string, i: number): string {
    return this.drafts()[key]?.[i] ?? '';
  }

  protected value(event: Event): string {
    return (event.target as HTMLTextAreaElement).value;
  }

  protected selectWeek(w: { weekStart?: LocalDate }): void {
    this.week.set(weekKey(w.weekStart));
  }

  protected pickEpoch(id: string): void {
    if (id === this.data()?.epochId) return;
    this.picked.set(id);
    this.data.set(undefined);
    this.drafts.set({});
    this.week.set('');
    void this.load();
  }

  protected answer(key: string, i: number, text: string): void {
    if (!this.canEdit()) return;
    const cur = [...(this.drafts()[key] ?? ['', '', ''])];
    cur[i] = text;
    this.drafts.update((d) => ({ ...d, [key]: cur }));
    this.saveFor(key).touch();
  }

  private saveFor(key: string): Autosave {
    let s = this.saves.get(key);
    if (!s) {
      s = new Autosave(
        async () => {
          const d = this.data();
          if (!d) return;
          const start = key === epochKey ? undefined : d.weeks.find((w) => weekKey(w.weekStart) === key)?.weekStart;
          this.data.set(await this.api.saveReflection(this.plan.child(), d.epochId, start, this.drafts()[key] ?? []));
        },
        ['epoch_over'],
        () => this.reloadAfterLock(),
        () => this.reloadIfIdle(),
      );
      this.saves.set(key, s);
      // The status line reads the state of the field on the screen: it looks again now that the field has one.
      this.saveStates.update((n) => n + 1);
    }
    return s;
  }

  private async reloadAfterLock(): Promise<void> {
    this.drafts.set({});
    await this.load();
  }

  private versions(): number {
    return [...this.saves.values()].reduce((n, s) => n + s.version, 0);
  }

  /** One page-level flag: a load that was dropped or not filled in is read again once, when no entry is typed or in flight. */
  private reloadWanted = false;

  private wantReload(): void {
    this.reloadWanted = true;
    // Every pending entry reports when its save has finished; the page reads once, when the last one is idle.
    for (const s of this.saves.values()) if (s.pending) s.wantReload();
    this.reloadIfIdle();
  }

  private reloadIfIdle(): void {
    if (!this.reloadWanted || this.pending()) return;
    this.reloadWanted = false;
    void this.load();
  }

  private pending(): boolean {
    return [...this.saves.values()].some((s) => s.pending);
  }

  private async load(): Promise<void> {
    try {
      await this.plan.ensureChildren();
      const seen = this.versions();
      const epoch = this.picked();
      const r = await this.api.reflections(this.plan.child(), this.picked());
      // A change or a save finished meanwhile: this answer is older than the screen.
      // Another epoch was picked meanwhile: its own load answers.
      if (epoch !== this.picked()) return;
      if (seen !== this.versions()) {
        this.wantReload();
        return;
      }
      this.denied.set(false);
      this.data.set(r);
      this.fill(r);
      // An entry that is typed or in flight was not filled in: it is read again once its save has finished.
      if (this.pending()) this.wantReload();
      if (!this.week()) this.week.set(initialWeek(r.weeks, this.session.me()?.today));
      for (const s of this.saves.values()) if (s.pending && !s.running) void s.flush();
      this.failed.set(false);
    } catch (e) {
      console.warn('the reflections did not load', e);
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.denied.set(true);
      else this.failed.set(true);
    }
  }

  /** The server's state fills every entry that is not typed or in flight. */
  private fill(r: PlanReflections): void {
    const next: Record<string, string[]> = { ...this.drafts() };
    const set = (key: string, answers: string[]) => {
      if (!this.saves.get(key)?.pending) next[key] = [0, 1, 2].map((i) => answers[i] ?? '');
    };
    for (const w of r.weeks) set(weekKey(w.weekStart), w.answers);
    set(epochKey, r.epochAnswers);
    this.drafts.set(next);
  }
}
