import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
  WritableSignal,
} from '@angular/core';
import { DateDots } from '../../../ui/date-input';
import {
  CompletionEntryError,
  CompletionRow,
  CompletionStatus,
  GetCompletionsResponse,
  GoalLevel,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { I18n } from '../../../core/i18n/i18n';
import type { I18nKey } from '../../../core/i18n/keys';
import { Chip } from '../../../ui/chip';
import { EffectLine } from '../../../ui/effect-line';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { date } from './offering-labels';
import { CompletionApi } from './completion.api';
import {
  forward,
  Draft,
  LEVELS,
  STATUS_CHOICES,
  carryLevels,
  clearedDraft,
  draftOf,
  entryOf,
  holdsMore,
  recorded,
  sameSheet,
  stateKeyOf,
} from './completion';
import { GoalsEditor } from './goals-editor';

/**
 * The tab *Abschluss* of an offering (board TeacherModule, slices 2F.1, 2F.9; UJ-16.S11, S21, S50, S51, E7, E11, E40): per participant
 * one of six statuses and, behind *Abschlussblatt*, the dates, percents, upgrades, ratings and the comment. Every value is saved as it
 * is entered, without a save button, and the row says *Gespeichert*; a value outside its limits shows its field error and is not
 * saved, while the other values stay saved. Saving tells nobody. *Bitte abmelden* waits for the comment and is saved when the comment
 * field is left, because it asks the coach. Saved rows come back live; what is typed and not confirmed stays.
 */
@Component({
  selector: 'sk-completion-panel',
  imports: [DateDots, Chip, EffectLine, Field, GoalsEditor, Icon, Input, PeopleSearch],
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
  /** The participants whose last value is saved and nothing was typed since: the row says *Gespeichert*. */
  protected readonly savedRows = signal<ReadonlySet<string>>(new Set());
  /** *Bitte abmelden* chosen and not saved yet: it is saved when the comment field is left. */
  protected readonly holding = signal<ReadonlySet<string>>(new Set());
  /** *Status wählen* chosen on a sheet that holds more than its status: she is asked first, because the rest goes with it. */
  protected readonly clearing = signal<ReadonlySet<string>>(new Set());
  /** The status each of them had on the screen, saved or not: *Behalten* puts it back. */
  private readonly before = new Map<string, CompletionStatus>();
  /** The participant whose individual learning goals are being edited (slice 2F.5); empty for none. */
  protected readonly editing = signal('');
  protected readonly st = CompletionStatus;
  protected readonly choices = STATUS_CHOICES;
  protected readonly levels = LEVELS;
  protected readonly passMark = computed(() => this.data()?.passPercent);
  /** The saves of each participant run one after the other, so a value typed during a save is sent after it. */
  private readonly queue = new Map<string, Promise<void>>();
  /** The participants whose last save did not go through: the row says so until it is sent again. */
  protected readonly unsent = signal<ReadonlySet<string>>(new Set());
  /** The sheets sent without an answer, per participant: one of them may be on the server. */
  private readonly unanswered = new Map<string, Draft[]>();
  /** Moves with every change typed on the screen and every save that was answered: a read that began before it is older than the screen. */
  private version = 0;

  protected readonly rows = computed(() => this.data()?.rows ?? []);
  protected readonly search = new ListSearch();
  protected readonly found = computed(() => this.search.find(this.rows(), (r) => [r.name, r.className]));
  /** Whom the search finds, and every row that is not saved yet or whose goals are being edited: a search never takes away what is typed. */
  protected readonly shown = computed(() => {
    const found = new Set(this.found());
    const open = (id: string) =>
      id === this.editing() ||
      this.holding().has(id) ||
      this.clearing().has(id) ||
      this.unsent().has(id) ||
      !!this.errors()[id] ||
      !!this.drafts()[id]?.dirty;
    return this.rows().filter((r) => found.has(r) || open(r.studentId));
  });
  protected readonly canRecord = computed(() => this.data()?.canRecord ?? false);
  protected readonly progress = computed(() =>
    this.i18n.t('epochs.cmp.progress', { n: recorded(this.rows()), total: this.rows().length }),
  );
  protected readonly closing = computed(() => {
    const d = this.data()?.epoch?.dates;
    return d ? `${date(d.closingFirstDay, false)}–${date(d.closingLastDay, true)}` : '';
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.offeringId();
      void untracked(() => this.load());
    });
    // The connection is back: what could not be saved is sent once.
    effect(() => {
      this.api.connects();
      untracked(() => this.unsent().forEach((id) => void this.save(id)));
    });
  }

  private async load(): Promise<void> {
    const seen = this.version;
    try {
      const d = await this.api.get(this.offeringId());
      // A change or a save finished while this read was on its way: the answer is older than the screen. Read again, never show older values.
      if (seen !== this.version) return this.load();
      this.data.set(d);
      this.merge(d.rows);
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    }
  }

  /** The saved rows replace the drafts that were not typed since; what is typed and not confirmed stays. */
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
        upgrades: [],
        levels: [],
        dirty: false,
        rev: 0,
        sheet: false,
        base: 0n,
      }
    );
  }

  /** Changes a draft; a change of a value (`edit`) marks it as typed and takes the *Gespeichert* of the row away. */
  private patch(id: string, p: Partial<Draft>, edit = true): void {
    const d = this.draft(id);
    this.drafts.update((all) => ({
      ...all,
      [id]: { ...d, ...p, rev: edit ? d.rev + 1 : d.rev, dirty: edit || d.dirty },
    }));
    if (edit) this.version++;
    if (edit) this.savedRows.update((s) => new Set([...s].filter((x) => x !== id)));
  }

  private saved(id: string): CompletionRow | undefined {
    return this.data()?.rows.find((r) => r.studentId === id);
  }

  /**
   * The choice of a status: saved at once, except *Bitte abmelden* without a comment, which waits for the comment. Back to *Status wählen*
   * takes the sheet back, at once when it holds only the status.
   */
  protected chooseStatus(id: string, ev: Event): void {
    const status = Number((ev.target as HTMLSelectElement).value) as CompletionStatus;
    this.without(this.holding, id);
    this.without(this.clearing, id);
    if (status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED) return this.takeBack(id);
    this.give(id, status);
  }

  /** Puts a status on the sheet and saves it; *Bitte abmelden* without a comment waits for it. */
  private give(id: string, status: CompletionStatus): void {
    const removal = status === CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED;
    this.patch(id, { status, sheet: this.draft(id).sheet || removal });
    this.clear(id);
    const asking = this.saved(id)?.status !== status && this.draft(id).comment.trim() === '';
    if (removal && asking) this.holding.update((h) => new Set(h).add(id));
    else void this.save(id);
  }

  private without(set: WritableSignal<ReadonlySet<string>>, id: string): void {
    set.update((s) => (s.has(id) ? new Set([...s].filter((x) => x !== id)) : s));
  }

  private takeBack(id: string): void {
    const row = this.saved(id);
    if (!row) return;
    const was = this.draft(id);
    const more = holdsMore(was, row, this.data()?.passPercent);
    this.patch(id, { status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED });
    if (!more) return this.empty(row);
    this.before.set(id, was.status);
    this.clearing.update((s) => new Set(s).add(id));
  }

  /** *Blatt leeren*: the participant is open again; nobody is told. */
  protected empty(r: CompletionRow): void {
    const id = r.studentId;
    this.without(this.clearing, id);
    this.clear(id);
    this.patch(id, clearedDraft(r, this.draft(id), this.data()?.passPercent));
    void this.save(id);
  }

  /** *Behalten*: the sheet stays as it was on the screen, also what could not be saved yet. */
  protected keepSheet(r: CompletionRow): void {
    this.without(this.clearing, r.studentId);
    this.give(r.studentId, this.before.get(r.studentId) ?? r.status);
  }

  /** A value of the sheet was entered (`change`: the field was left or its choice made): it is saved. */
  protected typed(id: string, field: 'comment' | 'tests' | 'tasks' | 'assessed' | 'required', ev: Event): void {
    this.patch(id, { [field]: (ev.target as HTMLInputElement).value });
    this.clear(id);
    this.without(this.holding, id);
    void this.save(id);
  }

  /** The comment field was left without a change while *Bitte abmelden* waits: it is saved now. */
  protected left(id: string): void {
    if (!this.holding().has(id)) return;
    this.without(this.holding, id);
    void this.save(id);
  }

  protected addUpgrade(id: string): void {
    this.patch(id, { upgrades: [...this.draft(id).upgrades, { on: '', pct: '' }] });
    this.clear(id);
    void this.save(id);
  }

  protected removeUpgrade(id: string, i: number): void {
    this.patch(id, { upgrades: this.draft(id).upgrades.filter((_, k) => k !== i) });
    this.clear(id);
    void this.save(id);
  }

  protected typedUpgrade(id: string, i: number, field: 'on' | 'pct', ev: Event): void {
    const value = (ev.target as HTMLInputElement).value;
    this.patch(id, { upgrades: this.draft(id).upgrades.map((u, k) => (k === i ? { ...u, [field]: value } : u)) });
    this.clear(id);
    void this.save(id);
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

  /** Another person saved this sheet while it was being filled in: nothing was overwritten, and the person decides. */
  protected stale(id: string): boolean {
    return (this.errors()[id] ?? []).includes('sheet');
  }

  /** Who saved it, for the message. */
  protected staleText(r: CompletionRow): string {
    // A sheet that was taken back names nobody.
    if (!r.recordedByName) return this.i18n.t('epochs.cmp.stale.unnamed');
    return this.i18n.t('epochs.cmp.stale', { name: r.recordedByName });
  }

  /** What is typed replaces the saved sheet. */
  protected keep(r: CompletionRow): void {
    this.patch(r.studentId, { base: r.rowVersion });
    this.clear(r.studentId);
    void this.save(r.studentId);
  }

  /** The saved sheet replaces what is typed. */
  protected take(r: CompletionRow): void {
    this.version++;
    this.clear(r.studentId);
    this.drafts.update((all) => ({
      ...all,
      [r.studentId]: draftOf(r, this.draft(r.studentId).sheet, this.data()?.passPercent),
    }));
  }

  protected toggle(id: string): void {
    this.patch(id, { sheet: !this.draft(id).sheet }, false);
  }

  private clear(id: string): void {
    this.errors.update((all) => Object.fromEntries(Object.entries(all).filter(([k]) => k !== id)));
  }

  protected levelKey(l: GoalLevel): I18nKey {
    return l === GoalLevel.GOAL_LEVEL_VERY_GOOD
      ? 'epochs.cmp.level.verygood'
      : l === GoalLevel.GOAL_LEVEL_GOOD
        ? 'epochs.cmp.level.good'
        : 'epochs.cmp.level.practising';
  }

  /** Rates a goal; choosing the level again clears it (a goal may stay unrated). The rating is saved at once. */
  protected rate(id: string, goal: number, level: GoalLevel): void {
    const levels = [...this.draft(id).levels];
    while (levels.length <= goal) levels.push(GoalLevel.GOAL_LEVEL_UNSPECIFIED);
    levels[goal] = levels[goal] === level ? GoalLevel.GOAL_LEVEL_UNSPECIFIED : level;
    this.patch(id, { levels });
    this.clear(id);
    void this.save(id);
  }

  protected level(id: string, goal: number): GoalLevel {
    return this.draft(id).levels[goal] ?? GoalLevel.GOAL_LEVEL_UNSPECIFIED;
  }

  /** The word of a row's saved state: *Offen* for none. */
  protected stateText(r: CompletionRow): string {
    return this.i18n.t(stateKeyOf(r.status));
  }

  /** The text of one field's error of a row, empty for none; an error is `field`, `field:code` or, for an upgrade, `field:index:code`. */
  protected fieldError(id: string, field: string): string {
    const found = (this.errors()[id] ?? []).find((e) => e === field || e.startsWith(`${field}:`));
    if (!found) return '';
    const key = ERROR_KEYS[found] ?? ERROR_KEYS[field] ?? 'epochs.cmp.error.student';
    return this.i18n.t(key);
  }

  /** The error of the upgrade at a position, for its date or its percent. */
  protected upgradeError(id: string, i: number, field: 'upgrade_on' | 'upgrade_percent'): string {
    const found = (this.errors()[id] ?? []).find((e) => e.startsWith(`${field}:${i}:`));
    if (!found) return '';
    const code = found.split(':')[2];
    return this.i18n.t(UPGRADE_ERRORS[`${field}:${code}`] ?? 'epochs.cmp.error.upgrade_on');
  }

  protected assessedError(id: string): string {
    return this.fieldError(id, 'assessed_on');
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

  protected commentError(id: string): string {
    return this.fieldError(id, 'comment');
  }

  protected upgradesError(id: string): string {
    return this.fieldError(id, 'upgrades');
  }

  protected upgradeOnError(id: string, i: number): string {
    return this.upgradeError(id, i, 'upgrade_on');
  }

  protected upgradePctError(id: string, i: number): string {
    return this.upgradeError(id, i, 'upgrade_percent');
  }

  /** The row sends its values; the saves of one participant run in turn, and the answer replaces the draft only when nothing was typed meanwhile. */
  private save(id: string): Promise<void> {
    const next = (this.queue.get(id) ?? Promise.resolve()).then(() => this.send(id));
    this.queue.set(id, next);
    return next;
  }

  /** The draft of a row without a sheet that was changed and changed back. */
  private unsaid(id: string): void {
    const row = this.saved(id);
    if (row) this.take(row);
  }

  private async send(id: string): Promise<void> {
    const d = this.draft(id);
    const clearing = d.status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED;
    if (clearing) {
      if (this.clearing().has(id)) return;
      // Nothing is saved and no save is without an answer: there is nothing to take back.
      if (!this.saved(id)?.status && !this.unanswered.has(id)) return this.unsaid(id);
    }
    const { entry, bad } = entryOf(id, d, this.saved(id));
    try {
      const out = await this.api.record(this.offeringId(), [entry]);
      this.version++;
      const answered = forward(this.data(), out.completions, clearing && !out.errors.length ? id : '');
      this.data.set(answered);
      const row = out.completions?.rows.find((r) => r.studentId === id);
      const sent = this.unanswered.get(id) ?? [];
      this.unanswered.delete(id);
      this.unsent.update((s) => new Set([...s].filter((x) => x !== id)));
      if (row && out.errors.some((e) => e.studentId === id && e.code === 'stale')) {
        // The teacher's own earlier save arrived, only its answer was lost: she goes on from it.
        const held = draftOf(row, false, this.data()?.passPercent);
        if (sent.some((x) => sameSheet(x, held))) {
          this.patch(id, { base: row.rowVersion }, false);
          return this.send(id);
        }
      }
      const problems = [...bad, ...out.errors.filter((e) => e.studentId === id).map(errorKey)];
      this.errors.update((all) => {
        const rest = Object.fromEntries(Object.entries(all).filter(([k]) => k !== id));
        return problems.length > 0 ? { ...rest, [id]: problems } : rest;
      });
      const unchanged = this.draft(id).rev === d.rev;
      // The values that fit are saved, so what is still typed starts from this sheet; a refused sheet keeps its older start.
      if (row && !problems.includes('sheet')) this.patch(id, { base: row.rowVersion }, false);
      if (problems.length === 0 && unchanged && row) {
        this.drafts.update((all) => ({ ...all, [id]: draftOf(row, this.draft(id).sheet, this.data()?.passPercent) }));
        this.savedRows.update((s) => new Set(s).add(id));
      } else if (problems.length > 0) {
        // The row keeps what was typed and opens its sheet, so the error is in view; the other values are saved.
        this.patch(id, { sheet: true }, false);
      }
      this.merge(answered?.rows ?? []);
      this.failed.set(false);
      // An emptied row has no version to compare: what somebody else wrote into it meanwhile is read again.
      if (clearing) void this.load();
    } catch {
      this.unanswered.set(id, [...(this.unanswered.get(id) ?? []), d]);
      this.unsent.update((s) => new Set(s).add(id));
      this.failed.set(true);
    }
  }
}

/** The text of the field error of an entry, by the field the server or the screen names. */
const ERROR_KEYS: Record<string, I18nKey> = {
  tests_percent: 'epochs.cmp.error.tests_percent',
  assignments_percent: 'epochs.cmp.error.assignments_percent',
  required_percent: 'epochs.cmp.error.required_percent',
  assessed_on: 'epochs.cmp.error.assessed_on',
  goal_levels: 'epochs.cmp.error.goal_levels',
  comment: 'epochs.cmp.error.comment',
  student: 'epochs.cmp.error.student',
  upgrades: 'epochs.cmp.error.upgrades',
};

/** The text of an upgrade's error by field and code. */
const UPGRADE_ERRORS: Record<string, I18nKey> = {
  'upgrade_on:before_assessment': 'epochs.cmp.error.upgrade_before',
  'upgrade_on:invalid': 'epochs.cmp.error.upgrade_on',
  'upgrade_percent:range': 'epochs.cmp.error.upgrade_percent',
};

/** The key of the error of an entry: the field, and for an upgrade the field, its position and the code. */
function errorKey(e: CompletionEntryError): string {
  return e.field === 'upgrade_on' || e.field === 'upgrade_percent' ? `${e.field}:${e.index}:${e.code}` : e.field;
}
