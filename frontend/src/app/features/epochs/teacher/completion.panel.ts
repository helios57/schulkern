import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  CompletionEntry,
  CompletionEntryError,
  CompletionRow,
  CompletionStatus,
  GetCompletionsResponse,
  GoalLevel,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import type { I18nKey } from '../../../core/i18n/keys';
import { Chip } from '../../../ui/chip';
import { EffectLine } from '../../../ui/effect-line';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { date } from './offering-labels';
import { CompletionApi } from './completion.api';
import { Draft, LEVELS, carryLevels, dayOf, draftOf, percentOf, recorded } from './completion';
import { GoalsEditor } from './goals-editor';

/**
 * The tab *Abschluss* of an offering (board TeacherModule, slice 2F.1; UJ-16.E6, E7): per participant *Ja* or *Nein*, and behind
 * *Abschlussblatt* the comment and the percents of the tests and the assignments. Saved rows come back live; what is typed stays until
 * it is saved. After the closing week the reason field shows and is required, never blocking.
 */
@Component({
  selector: 'sk-completion-panel',
  imports: [Chip, EffectLine, Field, GoalsEditor, Icon, Input],
  providers: [CompletionApi],
  templateUrl: './completion.panel.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CompletionPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CompletionApi);

  readonly offeringId = input.required<string>();

  protected readonly data = signal<GetCompletionsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly drafts = signal<Record<string, Draft>>({});
  protected readonly errors = signal<Record<string, readonly string[]>>({});
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly saving = signal(false);
  /** The participant whose individual learning goals are being edited (slice 2F.5); empty for none. */
  protected readonly editing = signal('');
  protected readonly savedNote = signal(false);
  protected readonly st = CompletionStatus;
  protected readonly levels = LEVELS;
  protected readonly passMark = computed(() => this.data()?.passPercent);

  protected readonly rows = computed(() => this.data()?.rows ?? []);
  protected readonly canRecord = computed(() => this.data()?.canRecord ?? false);
  protected readonly progress = computed(() =>
    this.i18n.t('epochs.cmp.progress', { n: recorded(this.rows()), total: this.rows().length }),
  );
  protected readonly closing = computed(() => {
    const d = this.data()?.epoch?.dates;
    return d ? `${date(d.closingFirstDay, false)}–${date(d.closingLastDay, true)}` : '';
  });
  protected readonly unsaved = computed(() => Object.values(this.drafts()).some((d) => d.dirty));
  protected readonly status = computed(() =>
    this.unsaved() ? this.i18n.t('epochs.cmp.unsaved') : this.savedNote() ? this.i18n.t('epochs.cmp.saved') : '',
  );

  constructor() {
    effect(() => {
      this.api.changes();
      this.offeringId();
      void untracked(() => this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      const d = await this.api.get(this.offeringId());
      this.data.set(d);
      this.merge(d.rows);
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    }
  }

  /** The saved rows replace the drafts that were not typed since; what is typed stays. */
  private merge(rows: readonly CompletionRow[]): void {
    const now = this.drafts();
    const next: Record<string, Draft> = {};
    for (const r of rows) {
      const kept = now[r.studentId];
      next[r.studentId] = kept?.dirty ? kept : draftOf(r, kept?.sheet ?? false, this.data()?.passPercent);
    }
    this.drafts.set(next);
  }

  protected draft(id: string): Draft {
    return (
      this.drafts()[id] ?? {
        status: 0,
        comment: '',
        tests: '',
        tasks: '',
        assessed: '',
        required: '',
        retakeOn: '',
        retakePct: '',
        levels: [],
        dirty: false,
        sheet: false,
      }
    );
  }

  private patch(id: string, p: Partial<Draft>): void {
    this.drafts.update((all) => ({ ...all, [id]: { ...this.draft(id), ...p } }));
    this.savedNote.set(false);
  }

  protected setStatus(id: string, status: CompletionStatus): void {
    this.patch(id, { status, dirty: true });
    this.clear(id);
  }

  protected typed(
    id: string,
    field: 'comment' | 'tests' | 'tasks' | 'assessed' | 'required' | 'retakeOn' | 'retakePct',
    ev: Event,
  ): void {
    this.patch(id, { [field]: (ev.target as HTMLInputElement).value, dirty: true });
    this.clear(id);
  }

  /** The goals of a participant were saved: the row and the sheet show them, and the ratings typed for a goal worded the same stay. */
  protected goalsSaved(id: string, saved: CompletionRow): void {
    const was = this.data()?.rows.find((r) => r.studentId === id);
    this.data.update((d) => d && { ...d, rows: d.rows.map((r) => (r.studentId === id ? saved : r)) });
    const draft = this.draft(id);
    this.drafts.update((all) => ({
      ...all,
      [id]: draft.dirty
        ? {
            ...draft,
            levels: carryLevels(
              draft.levels,
              (was?.goals ?? []).map((g) => g.text),
              saved.goals.map((g) => g.text),
            ),
          }
        : draftOf(saved, draft.sheet, this.data()?.passPercent),
    }));
  }

  protected toggle(id: string): void {
    this.patch(id, { sheet: !this.draft(id).sheet });
  }

  private clear(id: string): void {
    this.errors.update((all) => Object.fromEntries(Object.entries(all).filter(([k]) => k !== id)));
  }

  protected typedReason(ev: Event): void {
    this.reason.set((ev.target as HTMLInputElement).value);
    this.reasonMissing.set(false);
  }

  protected levelKey(l: GoalLevel): I18nKey {
    return l === GoalLevel.GOAL_LEVEL_VERY_GOOD
      ? 'epochs.cmp.level.verygood'
      : l === GoalLevel.GOAL_LEVEL_GOOD
        ? 'epochs.cmp.level.good'
        : 'epochs.cmp.level.practising';
  }

  /** Rates a goal; choosing the level again clears it (a goal may stay unrated). */
  protected rate(id: string, goal: number, level: GoalLevel): void {
    const levels = [...this.draft(id).levels];
    while (levels.length <= goal) levels.push(GoalLevel.GOAL_LEVEL_UNSPECIFIED);
    levels[goal] = levels[goal] === level ? GoalLevel.GOAL_LEVEL_UNSPECIFIED : level;
    this.patch(id, { levels, dirty: true });
    this.clear(id);
  }

  protected level(id: string, goal: number): GoalLevel {
    return this.draft(id).levels[goal] ?? GoalLevel.GOAL_LEVEL_UNSPECIFIED;
  }

  /** The label of a row's state: *Offen*, *Abgeschlossen* or *Nicht abgeschlossen*, from what is saved. */
  protected stateText(r: CompletionRow): string {
    if (r.status === CompletionStatus.COMPLETION_STATUS_COMPLETED) return this.i18n.t('epochs.cmp.state.done');
    if (r.status === CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED) return this.i18n.t('epochs.cmp.state.not');
    return this.i18n.t('epochs.cmp.state.open');
  }

  /** The text of one field's error of a row, empty for none; an error is `field` or `field:code`. */
  protected fieldError(id: string, field: string): string {
    const found = (this.errors()[id] ?? []).find((e) => e === field || e.startsWith(`${field}:`));
    return found ? this.i18n.t(ERROR_KEYS[found] ?? ERROR_KEYS[field] ?? 'epochs.cmp.error.student') : '';
  }

  protected testsError(id: string): string {
    return this.fieldError(id, 'tests_percent');
  }

  protected tasksError(id: string): string {
    return this.fieldError(id, 'assignments_percent');
  }

  protected requiredError(id: string): string {
    return this.fieldError(id, 'required_percent');
  }

  protected retakePctError(id: string): string {
    return this.fieldError(id, 'retake_percent');
  }

  protected retakeOnError(id: string): string {
    return this.fieldError(id, 'retake_on');
  }

  protected assessedError(id: string): string {
    return this.fieldError(id, 'assessed_on');
  }

  protected commentError(id: string): string {
    return this.fieldError(id, 'comment');
  }

  protected hasError(id: string, field: string): boolean {
    return (this.errors()[id] ?? []).includes(field);
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    const entries: CompletionEntry[] = [];
    const local: Record<string, string[]> = {};
    for (const [id, d] of Object.entries(this.drafts())) {
      if (!d.dirty) continue;
      const tests = percentOf(d.tests);
      const tasks = percentOf(d.tasks);
      const required = percentOf(d.required);
      const retakePct = percentOf(d.retakePct);
      const bad: string[] = [];
      if (required !== undefined && Number.isNaN(required)) bad.push('required_percent');
      if (retakePct !== undefined && Number.isNaN(retakePct)) bad.push('retake_percent');
      if (d.status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED) bad.push('status');
      if (tests !== undefined && Number.isNaN(tests)) bad.push('tests_percent');
      if (tasks !== undefined && Number.isNaN(tasks)) bad.push('assignments_percent');
      if (bad.length > 0) {
        local[id] = bad;
        continue;
      }
      entries.push({
        studentId: id,
        status: d.status,
        comment: d.comment,
        testsPercent: tests,
        assignmentsPercent: tasks,
        assessedOn: dayOf(d.assessed),
        requiredPercent: required,
        retakeOn: dayOf(d.retakeOn),
        retakePercent: retakePct,
        goalLevels: d.levels,
      });
    }
    this.errors.set(local);
    if (entries.length === 0) return;
    this.saving.set(true);
    try {
      const out = await this.api.record(this.offeringId(), entries, this.reason());
      this.data.set(out.completions);
      const failed = new Map<string, string[]>();
      for (const e of out.errors) failed.set(e.studentId, [...(failed.get(e.studentId) ?? []), field(e)]);
      for (const e of entries) {
        if (!failed.has(e.studentId)) this.patch(e.studentId, { dirty: false });
      }
      this.merge(out.completions?.rows ?? []);
      // A row with a field error opens its sheet, so the error is in view.
      for (const id of failed.keys()) this.patch(id, { sheet: true });
      this.errors.set({ ...local, ...Object.fromEntries(failed) });
      this.reasonMissing.set(false);
      this.savedNote.set(failed.size === 0);
      this.failed.set(false);
    } catch (e) {
      if (e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION) this.reasonMissing.set(true);
      else this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}

/** The text of the field error of an entry, by the field the server or the screen names. */
const ERROR_KEYS: Record<string, I18nKey> = {
  status: 'epochs.cmp.error.status',
  tests_percent: 'epochs.cmp.error.tests_percent',
  assignments_percent: 'epochs.cmp.error.assignments_percent',
  required_percent: 'epochs.cmp.error.required_percent',
  retake_percent: 'epochs.cmp.error.retake_percent',
  assessed_on: 'epochs.cmp.error.assessed_on',
  retake_on: 'epochs.cmp.error.retake_on',
  'retake_on:before_assessment': 'epochs.cmp.error.retake_before',
  'retake_on:missing': 'epochs.cmp.error.retake_missing',
  goal_levels: 'epochs.cmp.error.goal_levels',
  comment: 'epochs.cmp.error.comment',
  student: 'epochs.cmp.error.student',
};

/** The key of the field error of an entry. */
function field(e: CompletionEntryError): string {
  return e.field === 'retake_on' ? `retake_on:${e.code}` : e.field;
}
