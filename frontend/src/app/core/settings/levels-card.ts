import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { GradeCount, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { GRADES, builtinGradeText, gradePick, value } from '../people/labels';
import {
  LabelDraft,
  LevelDraft,
  MAX_GRADE_LABEL,
  MAX_LEVEL_NAME,
  checkLabels,
  checkLevels,
  harmosLabels,
  labelDrafts,
  labelRequest,
  levelDrafts,
  levelInUse,
  levelRequest,
  newLevel,
} from './levels';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';

/**
 * The school's levels (*Stufen*) with their grades and the own labels of the 13 grades (slice 1D.16;
 * REQ-CUST-GOV-028; UJ-17.S71, S74, S77, E46, E52), a card of the school settings (board SettingsSchool).
 * Read first, edited after *Bearbeiten*; both lists are saved together. A grade that no level holds is
 * a warning after saving, never a refusal. The form checks the rules of the server itself and shows every
 * refusal next to its field.
 */
@Component({
  selector: 'sk-levels-card',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './levels-card.html',
  host: { id: 'levels' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LevelsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  protected readonly value = value;
  protected readonly grades = GRADES;
  protected readonly maxName = MAX_LEVEL_NAME;
  protected readonly maxLabel = MAX_GRADE_LABEL;

  protected readonly settings = this.api.settings;
  protected readonly editing = signal(false);
  protected readonly levels = signal<readonly LevelDraft[]>([]);
  protected readonly labels = signal<readonly LabelDraft[]>([]);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly saved = signal<string | null>(null);
  /** *Speichern* was clicked while an entry of the form is wrong: said at the button, the entry may be far above. */
  protected readonly refused = computed(
    () => this.editing() && this.tried() && (!this.valid() || !!this.entryRefused()),
  );
  /** Somebody else saved the levels since the form opened: the form stays as typed until *Neuen Stand laden*. */
  protected readonly stale = signal(false);
  protected readonly reloadFailed = signal(false);
  /** The grades no level holds after the last save, with their current students. */
  protected readonly without = signal<readonly GradeCount[]>([]);
  /** A refusal of the server the form could not foresee (a stored list changed meanwhile). */
  private readonly server = signal<Refusal | null>(null);
  private key = '';
  private opened: SchoolSettings | null = null;

  /** The server's refusal of one entry, shown next to it. */
  private readonly entryRefused = computed(() => {
    const s = this.server();
    return s && (s.levelKey !== undefined || s.grade !== undefined) ? s : null;
  });
  protected readonly savedText = computed(() => {
    const time = this.saved();
    return time === null ? '' : this.i18n.t('settings.saved', { time });
  });
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    if (this.stale()) return this.i18n.t(this.reloadFailed() ? 'settings.error.reload' : 'settings.error.stale');
    if (this.refused()) return this.i18n.t('settings.error.entry');
    return this.editing() ? this.formError() : '';
  });
  /** A refusal without an entry of its own. */
  protected readonly formError = computed(() => {
    const s = this.server();
    return s && s.levelKey === undefined && s.grade === undefined ? this.i18n.t(s.key, s.params) : '';
  });
  protected readonly levelIssues = computed(() => checkLevels(this.levels()));
  protected readonly labelIssues = computed(() => checkLabels(this.labels()));
  protected readonly valid = computed(
    () => Object.keys(this.levelIssues()).length === 0 && Object.keys(this.labelIssues()).length === 0,
  );
  protected readonly savedLevels = computed(() => this.settings()?.levels ?? []);
  /** The saved own labels by grade: what a read card shows. */
  protected readonly savedOwn = computed(
    () => new Map((this.settings()?.gradeLabels ?? []).map((l) => [l.grade, l.label])),
  );

  /** "3 · 1. Klasse bis 8 · 6. Klasse", or one grade alone. */
  protected range(from: number, to: number): string {
    return from === to
      ? gradePick(this.i18n, from)
      : this.i18n.t('settings.levels.range', { from: gradePick(this.i18n, from), to: gradePick(this.i18n, to) });
  }

  protected pick(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  protected builtin(grade: number): string {
    const t = builtinGradeText(grade);
    return this.i18n.t(t.key, t.params);
  }

  /** The grade as the draft names it: its draft label, else the built-in one. */
  private draftPick(grade: number): string {
    const own = this.labels().find((l) => l.grade === grade)?.own;
    return `${grade} · ${own !== null && own !== undefined ? own.trim() : this.builtin(grade)}`;
  }

  protected nameError(l: LevelDraft): string | undefined {
    const issue = this.levelIssues()[l.key]?.name;
    if (this.tried() && issue)
      return this.i18n.t(
        issue === 'empty'
          ? 'settings.levels.error.name'
          : issue === 'long'
            ? 'settings.levels.error.long'
            : 'settings.levels.error.duplicate',
      );
    const server = this.server();
    return server?.levelKey === l.key && server.at === 'name' ? this.i18n.t(server.key, server.params) : undefined;
  }

  protected rangeError(l: LevelDraft): string | undefined {
    const range = this.levelIssues()[l.key]?.range;
    const server = this.server();
    if (server?.levelKey === l.key && server.at === 'range') return this.i18n.t(server.key, server.params);
    if (!this.tried() || !range) return undefined;
    if (range.kind === 'invalid') return this.i18n.t('settings.levels.error.range');
    return this.i18n.t('settings.levels.error.overlap', {
      name: range.other.name.trim(),
      grade: gradePick(this.i18n, range.grade),
    });
  }

  protected labelError(grade: number): string | undefined {
    const issue = this.labelIssues()[grade];
    if (this.tried() && issue) {
      if (issue.kind === 'empty') return this.i18n.t('settings.levels.error.labelEmpty');
      if (issue.kind === 'long') return this.i18n.t('settings.levels.error.labelLong');
      return this.i18n.t('settings.levels.error.labelTaken', { grade: this.draftPick(issue.other) });
    }
    const server = this.server();
    return server?.grade === grade ? this.i18n.t(server.key, server.params) : undefined;
  }

  protected own(grade: number): string | null {
    return this.labels().find((l) => l.grade === grade)?.own ?? null;
  }

  /** The warning after a save: "4 Schülerinnen und Schüler der Klassenstufe 2 · Kindergarten gehören zu keiner Stufe." */
  protected readonly warning = computed(() => {
    const list = this.without();
    if (list.length === 0) return '';
    const n = list.reduce((sum, g) => sum + g.students, 0);
    const students = this.i18n.t(n === 1 ? 'settings.levels.students.one' : 'settings.levels.students.other', { n });
    const names = list.map((g) => gradePick(this.i18n, g.grade));
    const grades =
      names.length === 1
        ? names[0]!
        : `${names.slice(0, -1).join(', ')} ${this.i18n.t('settings.levels.and')} ${names[names.length - 1]}`;
    return this.i18n.t(names.length === 1 ? 'settings.levels.warning.one' : 'settings.levels.warning.many', {
      students,
      grades,
    });
  });

  protected open(): void {
    const s = this.settings();
    if (!s) return;
    this.key = crypto.randomUUID();
    this.opened = s;
    this.levels.set(levelDrafts(s.levels));
    this.labels.set(labelDrafts(s.gradeLabels));
    this.tried.set(false);
    this.server.set(null);
    this.saved.set(null);
    this.stale.set(false);
    this.reloadFailed.set(false);
    this.without.set([]);
    this.editing.set(true);
  }

  /** Drops what was typed and opens the form on the new state; without an answer everything stays. */
  protected async reload(): Promise<void> {
    try {
      await this.api.load();
      this.open();
    } catch (error) {
      console.warn('the new settings did not load', error);
      this.reloadFailed.set(true);
    }
  }

  protected cancel(): void {
    this.editing.set(false);
    this.stale.set(false);
    this.server.set(null);
  }

  protected setLevel(key: number, patch: Partial<LevelDraft>): void {
    this.levels.update((rows) => rows.map((l) => (l.key === key ? { ...l, ...patch } : l)));
    this.server.set(null);
  }

  protected addLevel(): void {
    this.levels.update((rows) => [...rows, newLevel(rows)]);
  }

  protected removeLevel(key: number): void {
    this.levels.update((rows) => rows.filter((l) => l.key !== key));
  }

  /** The own label of a grade: a typed one, or null for *Standard*. */
  protected setLabel(grade: number, own: string | null): void {
    this.labels.update((rows) => rows.map((l) => (l.grade === grade ? { grade, own } : l)));
    this.server.set(null);
  }

  protected harmos(): void {
    this.labels.update((rows) => harmosLabels(rows));
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    this.server.set(null);
    if (!this.valid() || this.saving()) return;
    this.saving.set(true);
    this.stale.set(false);
    try {
      const answer = await this.api.save(
        {
          idempotencyKey: this.key,
          section: {
            $case: 'levels',
            levels: { levels: levelRequest(this.levels()), gradeLabels: labelRequest(this.labels()) },
          },
        },
        this.opened,
      );
      this.without.set(answer.withoutLevel);
      this.editing.set(false);
      this.saved.set(answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '');
    } catch (error) {
      console.warn('saving the levels failed', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        this.reloadFailed.set(false);
        this.stale.set(true);
      } else {
        this.server.set(this.refusal(error));
      }
    } finally {
      this.saving.set(false);
    }
  }

  /**
   * What the server refused, by entry: the form checks the same rules, so this is the rare case (a list
   * that changed meanwhile). Each reason has its own text, at the entry it names.
   */
  private refusal(error: unknown): Refusal {
    const fallback: Refusal = { key: 'settings.error.save' };
    if (error instanceof GrpcError && error.message === 'someone_else') return { key: 'settings.error.someoneElse' };
    if (!(error instanceof GrpcError) || error.code !== GrpcStatus.INVALID_ARGUMENT) return fallback;
    if (error.message.startsWith('level_used:'))
      return { key: 'settings.levels.error.used', params: { name: error.message.slice('level_used:'.length) } };
    if (error.message.startsWith('level_in_plan:')) {
      return { key: 'settings.levels.error.inPlan', params: { name: error.message.slice('level_in_plan:'.length) } };
    }
    const inUse = levelInUse(error.message);
    if (inUse) {
      if (inUse.grids === 0) {
        return {
          key: inUse.students === 1 ? 'settings.levels.error.inUseStudentOne' : 'settings.levels.error.inUseStudents',
          params: { name: inUse.name, n: inUse.students },
        };
      }
      return {
        key: inUse.grids === 1 ? 'settings.levels.error.inUseOne' : 'settings.levels.error.inUse',
        params: { name: inUse.name, n: inUse.grids },
      };
    }
    const [what, a, b, c] = error.message.split(':');
    const sorted = [...this.levels()].sort((x, y) => x.from - y.from);
    const row = a !== undefined ? sorted[Number(a)] : undefined;
    const other = b !== undefined ? sorted[Number(b)] : undefined;
    switch (what) {
      case 'level_name':
        return row ? { levelKey: row.key, at: 'name', key: 'settings.levels.error.name' } : fallback;
      case 'level_duplicate':
        return row ? { levelKey: row.key, at: 'name', key: 'settings.levels.error.duplicate' } : fallback;
      case 'level_range':
        return row ? { levelKey: row.key, at: 'range', key: 'settings.levels.error.range' } : fallback;
      case 'level_overlap':
        return row && other
          ? {
              levelKey: row.key,
              at: 'range',
              key: 'settings.levels.error.overlap',
              params: { name: other.name.trim(), grade: gradePick(this.i18n, Number(c)) },
            }
          : fallback;
      case 'grade_label_empty':
        return { grade: Number(a), key: 'settings.levels.error.labelEmpty' };
      case 'grade_label_long':
        return { grade: Number(a), key: 'settings.levels.error.labelLong' };
      case 'grade_label_taken':
        return {
          grade: Number(a),
          key: 'settings.levels.error.labelTaken',
          params: { grade: this.draftPick(Number(b)) },
        };
      default:
        return fallback;
    }
  }
}

/** A refusal of the server as the card shows it: at an entry, with the text's parameters. */
interface Refusal {
  levelKey?: number;
  at?: 'name' | 'range';
  grade?: number;
  key: I18nKey;
  params?: Readonly<Record<string, string | number>>;
}
