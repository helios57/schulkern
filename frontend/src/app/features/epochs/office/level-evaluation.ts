import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { LevelEvaluation, LevelEvaluationMode } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { EvaluationApi } from '../evaluation/evaluation.api';

/** The three evaluations with their word, in the order of the choice. */
const MODES: readonly { mode: LevelEvaluationMode; key: I18nKey }[] = [
  { mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET, key: 'epochs.ev.sheet' },
  { mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK, key: 'epochs.ev.feedback' },
  { mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT, key: 'epochs.ev.year' },
];

/**
 * *Auswertung* of each level next to its workload bands (board SettingsSchool, slice 2F.12; REQ-CUST-ACAD-051; UJ-17.S89): a choice per
 * level and one *Speichern* for what was changed. A level the school set nothing for reads *Abschlussblatt*.
 */
@Component({
  selector: 'sk-level-evaluation',
  imports: [Button, Field, Input],
  providers: [EvaluationApi],
  templateUrl: './level-evaluation.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LevelEvaluationPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EvaluationApi);

  protected readonly modes = MODES;
  protected readonly levels = signal<readonly LevelEvaluation[]>([]);
  /** What was chosen and not saved yet, by level. */
  protected readonly drafts = signal<ReadonlyMap<string, LevelEvaluationMode>>(new Map());
  protected readonly failed = signal<'load' | 'save' | ''>('');
  protected readonly saving = signal(false);
  protected readonly savedAt = signal('');
  protected readonly changed = computed(() =>
    this.levels().filter((l) => (this.drafts().get(l.levelId) ?? l.mode) !== l.mode),
  );
  private key = crypto.randomUUID();

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      this.levels.set(await this.api.levels());
      if (this.failed() === 'load') this.failed.set('');
    } catch (error) {
      console.warn('the evaluations did not load', error);
      this.failed.set('load');
    }
  }

  protected modeOf(l: LevelEvaluation): LevelEvaluationMode {
    return this.drafts().get(l.levelId) ?? l.mode;
  }

  protected choose(l: LevelEvaluation, event: Event): void {
    const mode = Number(value(event)) as LevelEvaluationMode;
    this.drafts.update((d) => new Map(d).set(l.levelId, mode));
    this.savedAt.set('');
  }

  protected cancel(): void {
    this.drafts.set(new Map());
    this.failed.set('');
  }

  protected async save(): Promise<void> {
    if (this.saving() || this.changed().length === 0) return;
    this.saving.set(true);
    try {
      const saved = await this.api.saveLevels(
        this.key,
        this.changed().map((l) => ({ ...l, mode: this.modeOf(l) })),
      );
      this.levels.set(saved.levels);
      this.drafts.set(new Map());
      this.savedAt.set(saved.savedAt ? zurichTime(saved.savedAt.toISOString()) : '');
      this.failed.set('');
    } catch (error) {
      console.warn('the evaluations were not saved', error);
      this.failed.set('save');
    } finally {
      this.key = crypto.randomUUID();
      this.saving.set(false);
    }
  }
}
